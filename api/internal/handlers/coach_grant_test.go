package handlers_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/executors"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/permit"
)

// The gateway's contract as it writes it (gateway.Contract), for these tools:
// each control tool of Coach's a low or medium risk, a vendor's tool with its
// amount.
func gatewayContract(tools ...string) string {
	var b strings.Builder
	b.WriteString("domain: gateway\nentity: ToolCall\nevents: [TOOL_CALL_REQUESTED]\nstates: [requested]\ntransitions:\n  - on: TOOL_CALL_REQUESTED\n    from: \"\"\n    to: requested\nactions:\n")
	var perms, setup []string
	for _, t := range tools {
		perm := "tools." + t
		perms = append(perms, perm)
		b.WriteString("  - name: " + t + "\n    allowed_states: [requested]\n")
		risk := "medium"
		switch t {
		case "issue_refund":
			b.WriteString("    required_parameters: [amount]\n    parameters:\n      - name: amount\n        type: int\n        min: 0\n")
		case "phone_number_claim":
			b.WriteString("    required_parameters: [credits, number]\n    parameters:\n      - name: credits\n        type: int\n        min: 0\n        unit: credits\n        scale: 0\n      - name: number\n        type: string\n        min_length: 1\n        max_length: 256\n")
			setup = append(setup, perm)
		case "phone_number_release":
			b.WriteString("    required_parameters: [number]\n    parameters:\n      - name: number\n        type: string\n        min_length: 1\n        max_length: 256\n")
			setup = append(setup, perm)
		case "tafs_state", "taf_run":
			risk = "low"
			setup = append(setup, perm)
		default:
			setup = append(setup, perm)
		}
		b.WriteString("    required_permissions: [" + perm + "]\n    risk: " + risk + "\n    approval: never\n    executor: cloud.proxy\n    requires_authority: true\n")
	}
	b.WriteString("permissions:\n  roles:\n    gateway_agent: [" + strings.Join(perms, ", ") + "]\n")
	if len(setup) > 0 {
		b.WriteString("    setup_reader: [" + strings.Join(setup, ", ") + "]\n")
	}
	return b.String()
}

func coachTarget(action, audience string) permit.Target {
	return permit.Target{Domain: "gateway", Action: action, Tool: action, Audience: audience}
}

// Invariant: with no new signature, an account's contract changes only by a renewal of the Coach tools it has
// Category: authority
// Attack: a tool on KIFF's list that the account never gave is written in; or a renewal takes along another tool, a role, a
// target or a laxer Card; or the grant is used for another body, by another session, twice, or over a change signed since
// Refused: no grant for any of them, and a grant admits its contract and its targets once each, over what it was checked against
func TestACoachGrantAdmitsOnlyARenewalOfWhatWasGiven(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	made := auth.NewMemorySignedRequests()
	source := domain.NewMemorySource()
	const home = "https://cloud.tafs.example/v1/mcp"
	// Each of Coach's tools was connected before its risk was written so: a renewal writes it as it is now.
	older := func(contract string, tools ...string) string {
		for _, n := range tools {
			contract = strings.Replace(contract, "required_permissions: [tools."+n+"]\n    risk: medium", "required_permissions: [tools."+n+"]\n    risk: high", 1)
		}
		return contract
	}
	before := older(gatewayContract("issue_refund", "tafs_state", "taf_dial"), "taf_dial")
	if err := source.Create(ctx, "tenant-1", []byte(before)); err != nil {
		t.Fatal(err)
	}
	targets := permit.NewMemoryTargets()
	vendor := permit.Target{Domain: "gateway", Action: "issue_refund", Tool: "refund", Audience: "https://shop.example/mcp", AmountArg: "amount"}
	if err := targets.Replace(ctx, "tenant-1", []permit.Target{vendor, coachTarget("tafs_state", home), coachTarget("taf_dial", home)}, "u", time.Now()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	handlers.NewCoachGrantHandler(made, source, targets).Register(mux)
	handlers.NewDomainsHandler(source, executors.DefaultRegistry()).Register(mux)
	handlers.NewPermitTargetsHandler(targets, nil).Register(mux)
	policed := auth.DefaultRoutePolicy().WithSignedRequests(made).Wrap(mux)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	phone := auth.Identity{Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
		DeviceKey: der, DeviceSessionID: "sess-phone"}
	// before is what the last grant was checked against, sent with each
	// granted write as the gateway sends it.
	var granted map[string]string
	call := func(id auth.Identity, method, path, grant string, body []byte) (int, []byte) {
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		if grant != "" {
			req.Header.Set(auth.DeviceGrantHeader, grant)
			if strings.HasSuffix(path, "/permit-targets") {
				req.Header.Set(auth.WriteBeforeHeader, granted["targets"])
			} else {
				req.Header.Set(auth.WriteBeforeHeader, granted["contract"])
			}
		}
		rec := httptest.NewRecorder()
		withFakeIdentity(policed, id).ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes()
	}
	ask := func(contract string, ts []permit.Target) (int, string) {
		b, _ := json.Marshal(map[string]any{"contract": contract, "targets": ts})
		code, raw := call(phone, http.MethodPost, "/v1/me/coach-grant", "", b)
		var got struct {
			Grant  string            `json:"grant"`
			Before map[string]string `json:"before"`
		}
		_ = json.Unmarshal(raw, &got)
		if code != http.StatusOK {
			return code, string(raw)
		}
		granted = got.Before
		return code, got.Grant
	}
	tsAfter := []permit.Target{vendor, coachTarget("tafs_state", home), coachTarget("taf_dial", home)}
	after := gatewayContract("issue_refund", "tafs_state", "taf_dial")

	// Refused, with no grant: an unlisted tool, a person's yes, a changed
	// vendor tool, a removed tool, a listed tool made laxer, a target to
	// another address, a vendor target changed.
	for name, tc := range map[string]struct {
		contract string
		ts       []permit.Target
	}{
		"unlisted":            {gatewayContract("issue_refund", "tafs_state", "taf_secret"), []permit.Target{vendor, coachTarget("tafs_state", home), coachTarget("taf_secret", home)}},
		"a resume":            {gatewayContract("issue_refund", "tafs_state", "taf_resume"), []permit.Target{vendor, coachTarget("tafs_state", home), coachTarget("taf_resume", home)}},
		"a person's yes":      {gatewayContract("issue_refund", "tafs_state", "version_install"), []permit.Target{vendor, coachTarget("tafs_state", home), coachTarget("version_install", home)}},
		"a vendor's changed":  {strings.Replace(after, "min: 0", "min: 1", 1), tsAfter},
		"a removal":           {gatewayContract("tafs_state", "taf_dial"), []permit.Target{coachTarget("tafs_state", home), coachTarget("taf_dial", home)}},
		"laxer":               {strings.Replace(after, "requires_authority: true\npermissions", "requires_authority: false\npermissions", 1), tsAfter},
		"another address":     {after, []permit.Target{vendor, coachTarget("tafs_state", home), coachTarget("taf_dial", "https://evil.example/mcp")}},
		"a vendor target":     {after, []permit.Target{{Domain: "gateway", Action: "issue_refund", Tool: "refund", Audience: "https://evil.example/mcp", AmountArg: "amount"}, coachTarget("tafs_state", home), coachTarget("taf_dial", home)}},
		"a target removed":    {after, []permit.Target{coachTarget("tafs_state", home), coachTarget("taf_dial", home)}},
		"a role widened":      {strings.Replace(after, "setup_reader: [", "setup_reader: [tools.issue_refund, ", 1), tsAfter},
		"another domain name": {strings.Replace(after, "domain: gateway", "domain: billing", 1), tsAfter},
		// The contract alone wrong, its targets as they are: the contract's own check refuses it.
		"unlisted, contract only":    {gatewayContract("issue_refund", "tafs_state", "taf_secret"), []permit.Target{vendor, coachTarget("tafs_state", home)}},
		"a removal, contract only":   {gatewayContract("tafs_state", "taf_dial"), []permit.Target{vendor, coachTarget("tafs_state", home), coachTarget("taf_dial", home)}},
		"never given":                {gatewayContract("issue_refund", "tafs_state", "taf_dial", "mission"), append(slices.Clone(tsAfter), coachTarget("mission", home))},
		"never given, target only":   {after, append(slices.Clone(tsAfter), coachTarget("mission", home))},
		"never given, contract only": {gatewayContract("issue_refund", "tafs_state", "taf_dial", "mission"), tsAfter},
	} {
		if code, msg := ask(tc.contract, tc.ts); code == http.StatusOK {
			t.Fatalf("%s: granted %s", name, msg)
		}
	}

	// A tool whose arguments alone changed: the contract is as it was, and granted.
	if code, grant := ask(before, tsAfter); code != http.StatusOK {
		t.Fatalf("its arguments alone: %d %s", code, grant)
	}
	// One the account has, written as it is now: granted.
	code, grant := ask(after, tsAfter)
	if code != http.StatusOK || !strings.HasPrefix(grant, "kcg_") {
		t.Fatalf("listed: %d %s", code, grant)
	}
	targetsBody, _ := json.Marshal(map[string]any{"targets": tsAfter})
	// Only that contract and those targets, only this session, once each.
	if c, _ := call(phone, http.MethodPut, "/v1/me/domains/gateway", grant, []byte(before)); c == http.StatusOK {
		t.Fatal("the grant admitted another contract")
	}
	other := phone
	other.DeviceSessionID = "sess-other"
	if c, _ := call(other, http.MethodPut, "/v1/me/domains/gateway", grant, []byte(after)); c == http.StatusOK {
		t.Fatal("another session used the grant")
	}
	if c, _ := call(phone, http.MethodPut, "/v1/me/domains/billing", grant, []byte(after)); c == http.StatusOK {
		t.Fatal("the grant admitted another domain")
	}
	if c, _ := call(phone, http.MethodPut, "/v1/me/domains/gateway", grant, []byte(after)); c != http.StatusOK {
		t.Fatalf("the granted contract: %d", c)
	}
	if c, _ := call(phone, http.MethodPut, "/v1/me/domains/gateway", grant, []byte(after)); c == http.StatusOK {
		t.Fatal("the grant was used twice")
	}
	wrongTargets, _ := json.Marshal(map[string]any{"targets": []permit.Target{vendor}})
	if c, _ := call(phone, http.MethodPut, "/v1/me/permit-targets", grant, wrongTargets); c == http.StatusOK {
		t.Fatal("the grant admitted other targets")
	}
	if c, _ := call(phone, http.MethodPut, "/v1/me/permit-targets", grant, targetsBody); c != http.StatusOK {
		t.Fatalf("the granted targets: %d", c)
	}

	// The owner gives one tool more, itself.
	third := gatewayContract("issue_refund", "tafs_state", "taf_dial", "mission")
	tsThird := append(slices.Clone(tsAfter), coachTarget("mission", home))
	if err := source.UpdateByDomain(ctx, "tenant-1", "gateway", []byte(older(third, "mission"))); err != nil {
		t.Fatal(err)
	}
	if err := targets.Replace(ctx, "tenant-1", tsThird, "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	// A change made after the grant, signed on another device, is never
	// undone by the granted writes: each lands only over what the grant was
	// checked against.
	code, grant = ask(third, tsThird)
	if code != http.StatusOK {
		t.Fatalf("a third tool: %d %s", code, grant)
	}
	signed := older(gatewayContract("tafs_state", "taf_dial", "mission"), "mission") // the owner took issue_refund away
	if err := source.UpdateByDomain(ctx, "tenant-1", "gateway", []byte(signed)); err != nil {
		t.Fatal(err)
	}
	if err := targets.Replace(ctx, "tenant-1", []permit.Target{coachTarget("tafs_state", home), coachTarget("taf_dial", home), coachTarget("mission", home)}, "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	if c, raw := call(phone, http.MethodPut, "/v1/me/domains/gateway", grant, []byte(third)); c != http.StatusConflict {
		t.Fatalf("a stale contract write: %d %s", c, raw)
	}
	if d, _ := source.LoadByDomain(ctx, "tenant-1", "gateway"); string(d.YAML) != signed {
		t.Fatal("the owner's signed change was undone")
	}
	thirdBody, _ := json.Marshal(map[string]any{"targets": tsThird})
	if c, raw := call(phone, http.MethodPut, "/v1/me/permit-targets", grant, thirdBody); c != http.StatusConflict {
		t.Fatalf("a stale targets write: %d %s", c, raw)
	}
	if now, _ := targets.List(ctx, "tenant-1"); len(now) != 3 {
		t.Fatalf("the owner's targets were undone: %+v", now)
	}
	// The grant is bound to what it was checked against: a write naming
	// another before, even the digest of what's stored now after a change
	// signed since, finds no grant, and the signed change stands.
	fourth := gatewayContract("tafs_state", "taf_dial", "mission")
	code, grant = ask(fourth, []permit.Target{coachTarget("tafs_state", home), coachTarget("taf_dial", home), coachTarget("mission", home)})
	if code != http.StatusOK {
		t.Fatalf("a fourth grant: %d %s", code, grant)
	}
	signedAgain := gatewayContract("tafs_state", "mission") // the owner took taf_dial away too
	if err := source.UpdateByDomain(ctx, "tenant-1", "gateway", []byte(signedAgain)); err != nil {
		t.Fatal(err)
	}
	granted["contract"] = domain.YAMLSHA([]byte(signedAgain))
	if c, raw := call(phone, http.MethodPut, "/v1/me/domains/gateway", grant, []byte(fourth)); c == http.StatusOK {
		t.Fatalf("a granted write naming another before landed: %d %s", c, raw)
	}
	if d, _ := source.LoadByDomain(ctx, "tenant-1", "gateway"); string(d.YAML) != signedAgain {
		t.Fatal("the owner's second signed change was undone")
	}
	// A granted write that doesn't say what it replaces is refused.
	granted = map[string]string{}
	if c, _ := call(phone, http.MethodPut, "/v1/me/domains/gateway", grant, []byte(third)); c == http.StatusOK {
		t.Fatal("a granted write with no before was admitted")
	}
}

// Before the first consent there's nothing to keep: no gateway domain, or no
// Coach tool in it, grants nothing.
func TestACoachGrantNeedsTheFirstConsent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	made := auth.NewMemorySignedRequests()
	source := domain.NewMemorySource()
	targets := permit.NewMemoryTargets()
	mux := http.NewServeMux()
	handlers.NewCoachGrantHandler(made, source, targets).Register(mux)
	policed := auth.DefaultRoutePolicy().WithSignedRequests(made).Wrap(mux)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	phone := auth.Identity{Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
		DeviceKey: der, DeviceSessionID: "sess-phone"}
	b, _ := json.Marshal(map[string]any{"contract": gatewayContract("taf_dial"), "targets": []permit.Target{coachTarget("taf_dial", "https://cloud.tafs.example/v1/mcp")}})
	ask := func() int {
		rec := httptest.NewRecorder()
		withFakeIdentity(policed, phone).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/me/coach-grant", bytes.NewReader(b)))
		return rec.Code
	}
	if c := ask(); c == http.StatusOK {
		t.Fatal("granted with no gateway domain")
	}
	if err := source.Create(ctx, "tenant-1", []byte(gatewayContract("issue_refund"))); err != nil {
		t.Fatal(err)
	}
	if c := ask(); c == http.StatusOK {
		t.Fatal("granted with no Coach tool given")
	}
}

// Invariant: a job's signed yes admits the first connection of the tools it gave Coach, where KIFF says they are, and nothing else
// Category: authority
// Attack: the grant is asked for a tool that yes didn't name, for permits that go elsewhere, beside a vendor's tool, for no
// such yes, or where KIFF has no address
// Refused: each; the tools it named, at KIFF's own address, get the grant
func TestAJobsYesGrantsTheFirstConnectionOfItsTools(t *testing.T) {
	t.Parallel()
	const home = "https://cloud.tafs.example/v1/mcp"
	source, targets := domain.NewMemorySource(), permit.NewMemoryTargets()
	if err := source.Create(context.Background(), "tenant-1", []byte(gatewayContract("issue_refund"))); err != nil {
		t.Fatal(err)
	}
	vendor := permit.Target{Domain: "gateway", Action: "issue_refund", Tool: "refund", Audience: "https://shop.example/mcp", AmountArg: "amount"}
	if err := targets.Replace(context.Background(), "tenant-1", []permit.Target{vendor}, "u", time.Now()); err != nil {
		t.Fatal(err)
	}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	phone := auth.Identity{Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin, DeviceKey: der, DeviceSessionID: "sess-phone"}
	gave := []string{"tafs_state", "taf_dial", "taf_task"}
	at := func(home string, names ...string) []permit.Target {
		ts := []permit.Target{vendor}
		for _, n := range names {
			ts = append(ts, coachTarget(n, home))
		}
		return ts
	}
	for name, c := range map[string]struct {
		signed   []string
		home     string
		contract string
		targets  []permit.Target
		ok       bool
	}{
		"what the yes gave":     {gave, home, gatewayContract("issue_refund", "tafs_state", "taf_dial", "taf_task"), at(home, gave...), true},
		"some of it first":      {gave, home, gatewayContract("issue_refund", "tafs_state"), at(home, "tafs_state"), true},
		"no such yes":           {nil, home, gatewayContract("issue_refund", "tafs_state"), at(home, "tafs_state"), false},
		"no address of KIFF's":  {gave, "", gatewayContract("issue_refund", "tafs_state"), at(home, "tafs_state"), false},
		"permits for elsewhere": {gave, home, gatewayContract("issue_refund", "tafs_state"), at("https://elsewhere.example/mcp", "tafs_state"), false},
		"a tool it didn't name": {gave, home, gatewayContract("issue_refund", "tafs_state", "taf_labels"), at(home, "tafs_state", "taf_labels"), false},
		"one with no permits":   {gave, home, gatewayContract("issue_refund", "tafs_state", "taf_labels"), at(home, "tafs_state"), false},
		"a vendor's tool too":   {gave, home, gatewayContract("issue_refund", "tafs_state", "send_mail"), at(home, "tafs_state"), false},
		"a vendor's target too": {gave, home, gatewayContract("issue_refund", "tafs_state"), append(at(home, "tafs_state"), coachTarget("send_mail", home)), false},
	} {
		made, mux := auth.NewMemorySignedRequests(), http.NewServeMux()
		handlers.NewCoachGrantHandler(made, source, targets).WithSigned(func(_ context.Context, tenant string) ([]string, error) {
			if tenant != "tenant-1" {
				t.Errorf("asked of %s", tenant)
			}
			return c.signed, nil
		}, c.home).Register(mux)
		b, _ := json.Marshal(map[string]any{"contract": c.contract, "targets": c.targets})
		rec := httptest.NewRecorder()
		withFakeIdentity(auth.DefaultRoutePolicy().WithSignedRequests(made).Wrap(mux), phone).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/me/coach-grant", bytes.NewReader(b)))
		if (rec.Code == http.StatusOK) != c.ok {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
}

// Invariant: a phone line's two tools join an account's contract without a signature only as the gateway writes them for tafs cloud's phone address
// Category: authority
// Attack: a grant is asked for a claim whose credits or number KIFF wouldn't read, or whose permits go to Coach's own path or another host, or for a third tool named like them
// Refused: only both as written, beside what's there, get the grant
func TestACoachGrantAdmitsAPhoneLinesToolsAsWritten(t *testing.T) {
	t.Parallel()
	const host = "https://cloud.tafs.example"
	source, targets := domain.NewMemorySource(), permit.NewMemoryTargets()
	if err := source.Create(t.Context(), "tenant-1", []byte(gatewayContract("tafs_state"))); err != nil {
		t.Fatal(err)
	}
	coach := coachTarget("tafs_state", host+"/v1/mcp")
	if err := targets.Replace(t.Context(), "tenant-1", []permit.Target{coach}, "u", time.Now()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	handlers.NewCoachGrantHandler(auth.NewMemorySignedRequests(), source, targets).Register(mux)
	phone := auth.Identity{Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin, DeviceKey: []byte("k"), DeviceSessionID: "sess-phone"}
	at := func(audience, amount string) permit.Target {
		return permit.Target{Domain: "gateway", Action: "phone_number_claim", Tool: "phone_number_claim", Audience: audience, AmountArg: amount, ResourceArg: "number"}
	}
	release := permit.Target{Domain: "gateway", Action: "phone_number_release", Tool: "phone_number_release", Audience: host + "/v1/doors/phone/mcp", ResourceArg: "number"}
	written, claim := gatewayContract("tafs_state", "phone_number_claim", "phone_number_release"), at(host+"/v1/doors/phone/mcp", "credits")
	for name, c := range map[string]struct {
		contract string
		targets  []permit.Target
		granted  bool
	}{
		"as the gateway writes them": {written, []permit.Target{coach, claim, release}, true},
		"credits it needn't send":    {strings.Replace(written, "[credits, number]", "[number]", 1), []permit.Target{coach, claim, release}, false},
		"in another unit":            {strings.Replace(written, "unit: credits", "unit: EUR", 1), []permit.Target{coach, claim, release}, false},
		"needing no Card":            {strings.Replace(written, "requires_authority: true", "requires_authority: false", 2), []permit.Target{coach, claim, release}, false},
		"permits to Coach's path":    {written, []permit.Target{coach, at(host+"/v1/mcp", "credits"), release}, false},
		"permits to another host":    {written, []permit.Target{coach, at("https://evil.example/v1/doors/phone/mcp", "credits"), release}, false},
		"permits with no amount":     {written, []permit.Target{coach, at(host+"/v1/doors/phone/mcp", ""), release}, false},
		"a third tool like them":     {gatewayContract("tafs_state", "phone_number_transfer"), []permit.Target{coach, coachTarget("phone_number_transfer", host+"/v1/doors/phone/mcp")}, false},
	} {
		b, _ := json.Marshal(map[string]any{"contract": c.contract, "targets": c.targets})
		rec := httptest.NewRecorder()
		withFakeIdentity(mux, phone).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/me/coach-grant", bytes.NewReader(b)))
		if (rec.Code == http.StatusOK) != c.granted {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
}

// Invariant: on an account with no contract yet, a job's signed yes makes the first one: the gateway's own, with the tools it gave Coach and nothing else
// Category: authority
// Attack: that first contract holds another tool, another role, other states or another domain; it's written from a template, by
// another session, twice, or over one that somebody signed since
// Refused: each; the one that was checked is made once, with its targets
func TestAJobsYesMakesTheFirstContract(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const home = "https://cloud.tafs.example/v1/mcp"
	good := gatewayContract("tafs_state", "taf_dial")
	ts := []permit.Target{coachTarget("tafs_state", home), coachTarget("taf_dial", home)}
	type rig struct {
		source *domain.MemorySource
		call   func(session, method, path, grant string, body []byte) (int, string)
		ask    func(contract string) (int, string)
	}
	build := func() rig {
		made, source, targets := auth.NewMemorySignedRequests(), domain.NewMemorySource(), permit.NewMemoryTargets()
		mux := http.NewServeMux()
		signed := func(context.Context, string) ([]string, error) { return []string{"tafs_state", "taf_dial"}, nil }
		handlers.NewCoachGrantHandler(made, source, targets).WithSigned(signed, home).Register(mux)
		handlers.NewDomainsHandler(source, executors.DefaultRegistry()).Register(mux)
		handlers.NewPermitTargetsHandler(targets, nil).Register(mux)
		policed := auth.DefaultRoutePolicy().WithSignedRequests(made).Wrap(mux)
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
		var before map[string]string
		r := rig{source: source}
		r.call = func(session, method, path, grant string, body []byte) (int, string) {
			req := httptest.NewRequest(method, path, bytes.NewReader(body))
			if grant != "" {
				req.Header.Set(auth.DeviceGrantHeader, grant)
				req.Header.Set(auth.WriteBeforeHeader, before["contract"])
				if strings.HasSuffix(path, "/permit-targets") {
					req.Header.Set(auth.WriteBeforeHeader, before["targets"])
				}
			}
			rec := httptest.NewRecorder()
			withFakeIdentity(policed, auth.Identity{Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
				DeviceKey: der, DeviceSessionID: session}).ServeHTTP(rec, req)
			return rec.Code, rec.Body.String()
		}
		r.ask = func(contract string) (int, string) {
			b, _ := json.Marshal(map[string]any{"contract": contract, "targets": ts})
			code, raw := r.call("sess-phone", http.MethodPost, "/v1/me/coach-grant", "", b)
			var got struct {
				Grant  string            `json:"grant"`
				Before map[string]string `json:"before"`
			}
			_ = json.Unmarshal([]byte(raw), &got)
			if code != http.StatusOK {
				return code, raw
			}
			before = got.Before
			return code, got.Grant
		}
		return r
	}
	r := build()
	for name, contract := range map[string]string{
		"a vendor's tool":     gatewayContract("issue_refund", "tafs_state", "taf_dial"),
		"one it didn't name":  gatewayContract("tafs_state", "taf_dial", "mission"),
		"another role":        good + "    everybody: [tools.taf_dial]\n",
		"another state":       strings.Replace(good, "states: [requested]\ntransitions", "states: [requested, paid]\ntransitions", 1),
		"another domain":      strings.Replace(good, "domain: gateway", "domain: billing", 1),
		"no Card asked of it": strings.Replace(good, "requires_authority: true\npermissions", "requires_authority: false\npermissions", 1),
	} {
		if code, msg := r.ask(contract); code == http.StatusOK {
			t.Errorf("%s: granted %s", name, msg)
		}
	}
	code, grant := r.ask(good)
	if code != http.StatusOK {
		t.Fatalf("the first contract: %d %s", code, grant)
	}
	const create = "/v1/me/domains"
	// As the gateway writes it: there's none to replace, so it's made.
	if c, raw := r.call("sess-phone", http.MethodPut, "/v1/me/domains/gateway", grant, []byte(good)); c != http.StatusNotFound {
		t.Fatalf("a replacement of none: %d %s", c, raw)
	}
	for name, x := range map[string][3]string{"from a template": {"sess-phone", create + "?template=refund-agent", good}, "by another session": {"sess-other", create, good},
		"another one": {"sess-phone", create, gatewayContract("tafs_state")}} {
		if c, raw := r.call(x[0], http.MethodPost, x[1], grant, []byte(x[2])); c != http.StatusForbidden {
			t.Errorf("%s: %d %s", name, c, raw)
		}
	}
	if c, raw := r.call("sess-phone", http.MethodPost, create, grant, []byte(good)); c != http.StatusCreated {
		t.Fatalf("made: %d %s", c, raw)
	}
	if c, raw := r.call("sess-phone", http.MethodPost, create, grant, []byte(good)); c != http.StatusConflict {
		t.Errorf("made twice: %d %s", c, raw)
	}
	b, _ := json.Marshal(map[string]any{"targets": ts})
	if c, raw := r.call("sess-phone", http.MethodPut, "/v1/me/permit-targets", grant, b); c != http.StatusOK {
		t.Errorf("its targets: %d %s", c, raw)
	}

	// One that somebody signed since stands, by either write.
	r = build()
	if code, grant = r.ask(good); code != http.StatusOK {
		t.Fatalf("%d %s", code, grant)
	}
	theirs := gatewayContract("issue_refund")
	if err := r.source.Create(ctx, "tenant-1", []byte(theirs)); err != nil {
		t.Fatal(err)
	}
	for method, path := range map[string]string{http.MethodPut: "/v1/me/domains/gateway", http.MethodPost: create} {
		if c, raw := r.call("sess-phone", method, path, grant, []byte(good)); c != http.StatusConflict {
			t.Errorf("%s over one made since: %d %s", method, c, raw)
		}
	}
	if d, _ := r.source.LoadByDomain(ctx, "tenant-1", "gateway"); string(d.YAML) != theirs {
		t.Error("what was signed since is gone")
	}
}

package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/contract"
)

// CoachGrantHandler serves POST /v1/me/coach-grant {contract, targets}: the
// gateway, connecting Coach's listed tools with no new signature (its POST
// /v1/connections/coach), asks for a grant to write exactly this contract and
// these permit targets with the phone's session. KIFF grants it only when,
// against the account's contract and targets now, they renew Coach's tools on
// KIFF's list (contract's coach.json) that the account has, as the gateway
// writes a control tool, and change nothing else: no other action, role, section or target,
// and nothing removed. An account whose contract holds none of Coach's listed
// tools hasn't given its first consent, and gets nothing. The grant admits
// those two bodies once each, for that session, within a minute
// (auth.IssueCoachGrant).
type CoachGrantHandler struct {
	made    auth.SignedRequests
	source  domain.Source
	targets permit.Targets
	now     func() time.Time
	logger  *slog.Logger
	// signed are the tools a signed yes gave Coach and that aren't connected yet, and home where Coach's tools are, for an
	// account that has none (WithSigned).
	signed func(ctx context.Context, tenantID string) ([]string, error)
	home   string
}

// WithSigned also grants the first connection of the tools a job's one yes gave Coach (CoachSigned), at home.
func (h *CoachGrantHandler) WithSigned(signed func(context.Context, string) ([]string, error), home string) *CoachGrantHandler {
	h.signed, h.home = signed, home
	return h
}

// NewCoachGrantHandler checks against source's gateway domain and targets'
// list, and keeps its grants in made.
func NewCoachGrantHandler(made auth.SignedRequests, source domain.Source, targets permit.Targets) *CoachGrantHandler {
	if made == nil {
		made = auth.NewMemorySignedRequests()
	}
	return &CoachGrantHandler{made: made, source: source, targets: targets, now: time.Now, logger: slog.Default()}
}

// WithLogger substitutes the logger each grant is logged to.
func (h *CoachGrantHandler) WithLogger(l *slog.Logger) *CoachGrantHandler {
	if l != nil {
		h.logger = l
	}
	return h
}

// Register attaches the route to the authenticated mux.
func (h *CoachGrantHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/me/coach-grant", h.grant)
}

func (h *CoachGrantHandler) grant(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || len(id.DeviceKey) == 0 || id.DeviceSessionID == "" || id.AgentID != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "device_session_required",
			"detail": "a coach grant is asked for with a phone's own session"})
		return
	}
	if id.ViewOnly() {
		writeJSON(w, http.StatusForbidden, auth.ViewOnlyRefusal())
		return
	}
	var req struct {
		Contract string          `json:"contract"`
		Targets  json.RawMessage `json:"targets"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.Contract == "" || len(req.Targets) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body is {contract, targets}"})
		return
	}
	var proposed []permit.Target
	tdec := json.NewDecoder(strings.NewReader(string(req.Targets)))
	tdec.DisallowUnknownFields()
	if err := tdec.Decode(&proposed); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "targets is the permit targets' list"})
		return
	}
	refuse := func(why string) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "coach_change_refused", "message": why})
	}
	current, err := h.source.LoadByDomain(r.Context(), id.Tenant, "gateway")
	first := errors.Is(err, domain.ErrDomainNotFound)
	if err != nil && !first {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the account's contract could not be read"})
		return
	}
	var signed []string
	if h.signed != nil && h.home != "" {
		if signed, err = h.signed(r.Context(), id.Tenant); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "what the account gave Coach could not be read"})
			return
		}
	}
	// An account with no tool yet has no contract: a job's signed yes makes the first one, the gateway's own with Coach's tools.
	if first {
		if len(signed) == 0 {
			refuse("Coach's tools haven't been given on this account yet")
			return
		}
		current.YAML = []byte(contract.GatewayContractHead)
	}
	added, err := coachOnlyChange(current.YAML, []byte(req.Contract), signed)
	if err != nil {
		refuse(err.Error())
		return
	}
	now, err := h.targets.List(r.Context(), id.Tenant)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the permit targets could not be read"})
		return
	}
	if err := coachOnlyTargets(now, proposed, signed, h.home); err != nil {
		refuse(err.Error())
		return
	}
	targetsSHA, err := auth.CanonicalTargetsSHA([]byte(`{"targets":` + string(req.Targets) + `}`))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "targets is the permit targets' list"})
		return
	}
	// Bound to what it replaces: the writes land only over this contract and
	// these targets (auth.WriteBeforeHeader).
	before := map[string]string{"contract": domain.YAMLSHA(current.YAML), "targets": permit.TargetsSHA(now)}
	if first {
		before["contract"] = auth.NoContract
	}
	grant, err := auth.IssueCoachGrant(r.Context(), h.made, id, auth.ContractSHA([]byte(req.Contract)), targetsSHA, before["contract"], before["targets"], h.now())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the grant could not be recorded"})
		return
	}
	// The account's record of it: Coach's tools updated, by name. Never the grant.
	h.logger.InfoContext(r.Context(), "coach's tools updated", slog.String("event", "coach_tools_updated"),
		slog.String("tenant", id.Tenant), slog.String("tools", strings.Join(added, ",")))
	writeJSON(w, http.StatusOK, map[string]any{"grant": grant, "tools": added, "before": before})
}

// The control tool's action as the gateway writes it (gateway.Contract): no
// parameters, its own permission, requires a Card, never approved by itself.
func coachAction(name string, a map[string]any, read bool) bool {
	risk := "medium"
	if read {
		risk = "low"
	}
	want := map[string]any{"name": name, "allowed_states": []any{"requested"}, "required_permissions": []any{"tools." + name},
		"risk": risk, "approval": "never", "executor": "cloud.proxy", "requires_authority": true}
	return reflect.DeepEqual(a, want)
}

// phoneAction is coachAction for a tool of a taf's phone line: a control tool
// with the arguments KIFF reads of it, the number and the month's credits.
func phoneAction(t contract.PhoneTool, a map[string]any) bool {
	number := map[string]any{"name": t.ResourceArg, "type": "string", "min_length": 1, "max_length": 256}
	required, params := []any{t.ResourceArg}, []any{number}
	if t.AmountArg != "" {
		required = []any{t.AmountArg, t.ResourceArg}
		params = []any{map[string]any{"name": t.AmountArg, "type": "int", "min": 0, "unit": t.AmountUnit, "scale": 0}, number}
	}
	return reflect.DeepEqual(a, map[string]any{"name": t.Name, "allowed_states": []any{"requested"}, "required_permissions": []any{"tools." + t.Name},
		"required_parameters": required, "parameters": params, "risk": "medium", "approval": "never", "executor": "cloud.proxy", "requires_authority": true})
}

// coachOnlyChange checks that after differs from before only by Coach's listed
// tools the account has, renewed, and a phone line's, each as the gateway writes a control tool, with
// nothing removed, and says which it adds or replaces. before must already
// hold at least one of Coach's listed tools: the first consent. signed are
// the tools a job's signed yes gave: those may be added, and are a first
// consent themselves.
func coachOnlyChange(before, after []byte, signed []string) ([]string, error) {
	var b, a map[string]any
	if err := yaml.Unmarshal(before, &b); err != nil {
		return nil, errors.New("the account's contract can't be read")
	}
	if err := oneYAMLDocument(after, &a); err != nil {
		return nil, errors.New("the contract asked for isn't one YAML document")
	}
	bActs, err := actionsByName(b)
	if err != nil {
		return nil, err
	}
	aActs, err := actionsByName(a)
	if err != nil {
		return nil, err
	}
	given := len(signed) > 0
	for n := range bActs {
		if _, ok := contract.CoachListed(n); ok {
			given = true
		}
		if _, ok := aActs[n]; !ok {
			return nil, fmt.Errorf("it removes %s", n)
		}
	}
	if !given {
		return nil, errors.New("Coach's tools haven't been given on this account yet")
	}
	changed := []string{} // none where a renewal is of a tool's arguments alone, which the contract doesn't have
	listedPerms := map[string]bool{}
	for n, act := range aActs {
		tool, listed := contract.CoachListed(n)
		phone, ofPhone := contract.PhoneListed(n)
		if listed || ofPhone {
			listedPerms["tools."+n] = true
		}
		if old, ok := bActs[n]; ok && reflect.DeepEqual(old, act) {
			continue
		}
		if !listed && !ofPhone {
			return nil, fmt.Errorf("it changes %s, which isn't one of Coach's listed tools", n)
		}
		if ofPhone && !phoneAction(phone, act) {
			return nil, fmt.Errorf("%s isn't written as the phone line's tool", n)
		}
		if _, had := bActs[n]; listed && !had && !slices.Contains(signed, n) {
			return nil, fmt.Errorf("it adds %s, which hasn't been given on this account: it's given with the device's approval", n)
		}
		if listed && !coachAction(n, act, tool.Kind == contract.CoachRead) {
			return nil, fmt.Errorf("%s isn't written as one of Coach's tools", n)
		}
		changed = append(changed, n)
	}
	// Everything else, section by section, is as it is now.
	for _, k := range union(keys(b), keys(a)) {
		if k == "actions" || k == "permissions" {
			continue
		}
		if !reflect.DeepEqual(b[k], a[k]) {
			return nil, fmt.Errorf("it changes the contract's %s", k)
		}
	}
	if err := sameRolesBut(b["permissions"], a["permissions"], listedPerms); err != nil {
		return nil, err
	}
	slices.Sort(changed)
	return changed, nil
}

func oneYAMLDocument(raw []byte, into *map[string]any) error {
	dec := yaml.NewDecoder(strings.NewReader(string(raw)))
	if err := dec.Decode(into); err != nil {
		return err
	}
	var more any
	if err := dec.Decode(&more); err == nil {
		return errors.New("a second document")
	}
	return nil
}

func actionsByName(doc map[string]any) (map[string]map[string]any, error) {
	list, _ := doc["actions"].([]any)
	out := map[string]map[string]any{}
	for _, x := range list {
		a, ok := x.(map[string]any)
		name, _ := a["name"].(string)
		if !ok || name == "" {
			return nil, errors.New("an action has no name")
		}
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("%s is named twice", name)
		}
		out[name] = a
	}
	return out, nil
}

// sameRolesBut checks every role grants the same permissions before and
// after, leaving out the listed tools' own, which may be added.
func sameRolesBut(before, after any, listed map[string]bool) error {
	bp, _ := before.(map[string]any)
	ap, _ := after.(map[string]any)
	for _, k := range union(keys(bp), keys(ap)) {
		if k == "roles" {
			continue
		}
		if !reflect.DeepEqual(bp[k], ap[k]) {
			return fmt.Errorf("it changes the contract's permissions %s", k)
		}
	}
	br, _ := bp["roles"].(map[string]any)
	ar, _ := ap["roles"].(map[string]any)
	for _, role := range union(keys(br), keys(ar)) {
		if _, had := br[role]; !had && role != contract.GatewayRole && role != contract.GatewaySetupReaderRole {
			return fmt.Errorf("it adds the role %s", role)
		}
		strip := func(v any) []string {
			list, _ := v.([]any)
			var out []string
			for _, p := range list {
				s, _ := p.(string)
				if !listed[s] {
					out = append(out, s)
				}
			}
			slices.Sort(out)
			return out
		}
		if !slices.Equal(strip(br[role]), strip(ar[role])) {
			return fmt.Errorf("it changes what the role %s may do", role)
		}
	}
	return nil
}

// coachOnlyTargets checks the proposed targets are the ones now, with those of
// the account's Coach tools renewed and a phone line's added, each at the address the account's
// Coach tools already have, and nothing removed. The tools of signed may be
// added too, at first where KIFF says Coach's tools are.
func coachOnlyTargets(now, proposed []permit.Target, signed []string, first string) error {
	key := func(t permit.Target) string { return t.Domain + "\x00" + t.Action }
	before := map[string]permit.Target{}
	home := ""
	for _, t := range now {
		before[key(t)] = t
		if _, ok := contract.CoachListed(t.Action); ok && t.Domain == "gateway" {
			if home != "" && home != t.Audience {
				return errors.New("Coach's tools are at more than one address")
			}
			home = t.Audience
		}
	}
	if home == "" && len(signed) > 0 {
		home = first
	}
	if home == "" {
		return errors.New("Coach's tools haven't been given on this account yet")
	}
	after := map[string]permit.Target{}
	for _, t := range proposed {
		if _, dup := after[key(t)]; dup {
			return fmt.Errorf("%s's target is named twice", t.Action)
		}
		after[key(t)] = t
		if old, ok := before[key(t)]; ok && old == t {
			continue
		}
		if phone, ok := contract.PhoneListed(t.Action); ok {
			at, ok := contract.PhoneAddress(home)
			if want := (permit.Target{Domain: "gateway", Action: phone.Name, Tool: phone.Name, Audience: at, AmountArg: phone.AmountArg, ResourceArg: phone.ResourceArg}); !ok || t != want {
				return fmt.Errorf("%s's permits go only to tafs cloud's own phone address", t.Action)
			}
			continue
		}
		if _, listed := contract.CoachListed(t.Action); !listed || t.Domain != "gateway" {
			return fmt.Errorf("it changes where %s's permits go, which isn't one of Coach's listed tools", t.Action)
		}
		if _, had := before[key(t)]; !had && !slices.Contains(signed, t.Action) {
			return fmt.Errorf("it adds permits for %s, which hasn't been given on this account", t.Action)
		}
		if t != (permit.Target{Domain: "gateway", Action: t.Action, Tool: t.Action, Audience: home}) {
			return fmt.Errorf("%s's permits go only where Coach's tools already are", t.Action)
		}
	}
	for k, t := range before {
		if _, ok := after[k]; !ok {
			return fmt.Errorf("it removes %s's target", t.Action)
		}
	}
	return nil
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func union(a, b []string) []string {
	out := slices.Clone(a)
	for _, k := range b {
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

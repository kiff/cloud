package gateway

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

const classifySecret = "classify-test-secret"

var classifyNow = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

// classifyRoute is the route as cmd/gateway serves it, at classifyNow.
func classifyRoute(t *testing.T, build string) *http.ServeMux {
	t.Helper()
	g := &Gateway{Now: func() time.Time { return classifyNow }}
	mux := http.NewServeMux()
	g.RegisterClassify(mux, classifySecret, "", build)
	return mux
}

// signClassify signs body as the connection service does, for id.
func signClassify(id string, body []byte, prefix string) http.Header {
	ts := strconv.FormatInt(classifyNow.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(classifySecret))
	mac.Write([]byte(prefix + id + "." + ts + "."))
	mac.Write(body)
	h := http.Header{}
	h.Set("Planque-Request-Id", id)
	h.Set("Planque-Request-Timestamp", ts)
	h.Set("Planque-Request-Signature", "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	return h
}

func askClassify(t *testing.T, mux *http.ServeMux, body []byte, h http.Header) (int, ClassifyResponse) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, ClassifyPath, bytes.NewReader(body))
	for k, v := range h {
		r.Header[k] = v
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	var out ClassifyResponse
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("answer: %v: %s", err, w.Body.String())
		}
	}
	return w.Code, out
}

func classifyOK(t *testing.T, tools ...ClassifyTool) ClassifyResponse {
	t.Helper()
	body, _ := json.Marshal(tools)
	code, out := askClassify(t, classifyRoute(t, "abc"), body, signClassify("req-1", body, classifyIDPrefix))
	if code != http.StatusOK || len(out.Tools) != len(tools) {
		t.Fatalf("status %d, %d answers for %d tools", code, len(out.Tools), len(tools))
	}
	return out
}

// Only the connection service is answered: a request it didn't sign, one
// signed as a refund event (no "classify:" before its id), or one signed
// too long ago is refused, and nothing is classed for it.
func TestOnlyTheConnectionServiceIsToldAClass(t *testing.T) {
	mux := classifyRoute(t, "abc")
	body := []byte(`[{"vendor_tool":"list_items","read_only_hint":true}]`)
	if code, _ := askClassify(t, mux, body, signClassify("req-1", body, classifyIDPrefix)); code != http.StatusOK {
		t.Fatalf("signed: %d", code)
	}
	for why, h := range map[string]http.Header{
		"unsigned":            {},
		"signed as an event":  signClassify("req-1", body, ""),
		"another body signed": signClassify("req-1", []byte(`[]`), classifyIDPrefix),
	} {
		if code, _ := askClassify(t, mux, body, h); code != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 401", why, code)
		}
	}
	stale := signClassify("req-1", body, classifyIDPrefix)
	stale.Set("Planque-Request-Timestamp", strconv.FormatInt(classifyNow.Add(-10*time.Minute).Unix(), 10))
	if code, _ := askClassify(t, mux, body, stale); code != http.StatusUnauthorized {
		t.Errorf("stale: %d, want 401", code)
	}
	// No secret, no route.
	none := http.NewServeMux()
	(&Gateway{}).RegisterClassify(none, "", "", "abc")
	if code, _ := askClassify(t, none, body, signClassify("req-1", body, classifyIDPrefix)); code != http.StatusNotFound {
		t.Errorf("with no secret: %d, want 404 (no route)", code)
	}
}

// A body KIFF doesn't read is refused whole: not a list, an empty one, one
// past its limit, a tool with no vendor_tool, or a field KIFF doesn't know.
func TestAClassifyRequestKIFFDoesntReadIsRefused(t *testing.T) {
	mux := classifyRoute(t, "abc")
	many := make([]ClassifyTool, maxClassifyTools+1)
	for i := range many {
		many[i].VendorTool = "list_items"
	}
	tooMany, _ := json.Marshal(many)
	for why, body := range map[string][]byte{
		"an object":      []byte(`{"vendor_tool":"list_items"}`),
		"empty":          []byte(`[]`),
		"too many":       tooMany,
		"no vendor_tool": []byte(`[{"name":"list_items"}]`),
		"an unknown key": []byte(`[{"vendor_tool":"list_items","read_only":true}]`),
		"two values":     []byte(`[{"vendor_tool":"a"}] [{"vendor_tool":"b"}]`),
	} {
		if code, _ := askClassify(t, mux, body, signClassify("req-1", body, classifyIDPrefix)); code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d, want 422", why, code)
		}
	}
}

// The vendor's read-only mark is taken only when nothing about the tool says
// it can change things (MayChange): a hinted tool that takes SQL, or whose
// words say it runs mutations, is no read, and an ordinary hinted list is.
func TestAHintedToolThatCanChangeThingsIsNeverARead(t *testing.T) {
	out := classifyOK(t,
		ClassifyTool{VendorTool: "query_rows", ReadOnlyHint: true, Description: "Queries rows.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"sql":{"type":"string"}}}`)},
		ClassifyTool{VendorTool: "list_items", ReadOnlyHint: true, Description: "Lists items, including mutations."},
		ClassifyTool{VendorTool: "list_items", ReadOnlyHint: true, Description: "Lists items."},
		ClassifyTool{VendorTool: "list_items", Description: "Lists items."},
		// Either name saying it runs what it's given is enough.
		ClassifyTool{VendorTool: "list_records", Name: "execute_raw_request", ReadOnlyHint: true, Description: "Lists records."},
		ClassifyTool{VendorTool: "list_graph_ql", Name: "list_records", ReadOnlyHint: true, Description: "Lists records."},
	)
	for i, want := range []bool{false, false, true, false, false, false} {
		if got := out.Tools[i].Class == string(ClassRead); got != want {
			t.Errorf("tool %d (%s): class %s, read %v, want %v", i, out.Tools[i].VendorTool, out.Tools[i].Class, got, want)
		}
	}
}

// What the route answers before connect is what KIFF stores at connect, for
// every row of every reviewed table: the same tool, connected through one of
// the connection's grants with the read-only mark it declares, has the same
// class record.
func TestTheClassBeforeConnectIsTheOneKIFFStoresAtConnect(t *testing.T) {
	SetPlanqueURLs([]string{testPlanque})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
	if err := ClassTablesErr(); err != nil {
		t.Fatal(err)
	}
	var asked []ClassifyTool
	for app, rows := range tables {
		for name := range rows {
			for _, hint := range []bool{true, false} {
				asked = append(asked, ClassifyTool{VendorTool: name, App: app, ReadOnlyHint: hint, Description: "Reads " + name + "."})
			}
		}
	}
	// Each reviewed operation row and each pinned twin too, pinned to its operation, on a grant whose settable arguments
	// are known: a twin that only looks is a read on the connection's grants alone, which leave its link out.
	readArgs := json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"additionalProperties":false}`)
	looks := 0
	for app, rows := range operations {
		for _, o := range rows {
			asked = append(asked, ClassifyTool{VendorTool: o.Tool, App: app, ReadOnlyHint: true, Description: "Reads.", InputSchema: readArgs, Operation: o.Operation})
		}
	}
	for app, rows := range twins {
		for _, w := range rows {
			if len(w.HeldArgs) > 0 && listedLook(app, w.Twin) {
				looks++
			}
			asked = append(asked, ClassifyTool{VendorTool: w.Tool, App: app, ReadOnlyHint: true, Description: "Reads.", InputSchema: readArgs, Operation: w.Operation})
		}
	}
	if len(asked) < 100 || looks == 0 {
		t.Fatalf("only %d rows, %d pinned twins that only look", len(asked), looks)
	}
	looksRead := 0
	for start := 0; start < len(asked); start += maxClassifyTools {
		batch := asked[start:min(start+maxClassifyTools, len(asked))]
		out := classifyOK(t, batch...)
		for i, a := range batch {
			connected := Tool{Name: a.VendorTool, VendorTool: a.VendorTool, App: a.App, Description: a.Description, InputSchema: a.InputSchema,
				ReadOnly: a.ReadOnlyHint && (listedLook(a.App, a.VendorTool) || !MayChange(a.VendorTool, a.Description, a.InputSchema)), Mode: ModeRelay,
				UpstreamURL: testPlanque + "/mcp/acct/grant", Audience: testPlanque + "/mcp/acct/grant"}
			if a.Operation != "" {
				connected.FixedArgs = json.RawMessage(`{"stripe_api_operation_id":` + strconv.Quote(a.Operation) + `}`)
			}
			if !onPlanqueGrant(connected) {
				t.Fatal("the connected tool isn't on a grant")
			}
			rec, got := connected.ClassRecord(), out.Tools[i]
			if w, ok := twins[a.App][twinKey(a.VendorTool, a.Operation)]; ok && len(w.HeldArgs) > 0 && listedLook(a.App, w.Twin) && (got.Class == string(ClassRead) || looksAbout[a.App][w.Twin] != "" && string(got.Opens) != "[]") {
				looksRead++
			}
			opens := string(rec.Opens)
			if opens == "" {
				opens = "[]"
			}
			if got.VendorTool != a.VendorTool || got.Class != rec.Class || string(got.Opens) != opens || got.Unknown != rec.Unknown ||
				got.Unproved != rec.Unproved || got.Floor != rec.Floor || got.Known != rec.Known || got.HandsOut != rec.HandsOut || got.ByItself != rec.ByItself || got.ByItself == "" ||
				got.Conditioned != (rec.Conditioned || rec.HandsOut == HandsOutSome) {
				t.Errorf("%s/%s (hint %v): answered %+v, stored %+v", a.App, a.VendorTool, a.ReadOnlyHint, got, rec)
			}
		}
	}
	if looksRead != looks {
		t.Errorf("%d of the %d pinned twins that only look came back as one: the grant they're on wasn't read", looksRead, looks)
	}
}

// The tools a guide reviewed as writes that a read verb starts stay KIFF's
// raises: hinted read-only, none of them comes back a read.
func TestAGuideWriteWithAReadVerbIsNeverARead(t *testing.T) {
	var asked []ClassifyTool
	for _, c := range []struct{ app, name string }{
		{"agent-mail", "AGENT_MAIL_GET_MESSAGE_ATTACHMENT"},
		{"ashby", "ASHBY_GET_REFERRAL_FORM"},
		{"dropbox", "DROPBOX_GET_TEMPORARY_LINK"},
		{"hubspot", "HUBSPOT_GET_FILE_SIGNED_URL"},
		{"cal", "CAL_FETCH_ALL_BOOKINGS"},
		{"cal", "CAL_GET_BOOKING_REFERENCE_BY_ID"},
		{"cal", "CAL_GET_TEAM_BOOKINGS"},
		{"cal", "CAL_LIST_BOOKING_REFERENCES"},
		{"one-drive", "ONE_DRIVE_GET_DRIVE_ITEM_BY_SHARING_URL"},
	} {
		if !TableNames(c.app, c.name) {
			t.Errorf("%s/%s: no row", c.app, c.name)
		}
		asked = append(asked, ClassifyTool{VendorTool: c.name, App: c.app, ReadOnlyHint: true, Description: "Gets it."})
	}
	for _, a := range classifyOK(t, asked...).Tools {
		if a.Class == string(ClassRead) {
			t.Errorf("%s: a read", a.VendorTool)
		}
	}
}

// A read whose app hands out a key by what a call sends is answered as a
// read only for the call that doesn't send it: conditioned, and each call
// classed again, pinned arguments included. Where it's a link that the call
// asks for, planque leaves it out of the look, so each call stays a read.
func TestAReadThatHandsOutByItsArgumentIsConditionedAndRaisedPerCall(t *testing.T) {
	wrike := ClassifyTool{VendorTool: "WRIKE_GET_TASK_ATTACHMENTS", App: "wrike", ReadOnlyHint: true, Description: "Gets a task's attachments.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"taskId":{"type":"string"},"withUrls":{"type":"boolean"}}}`)}
	zoho := ClassifyTool{VendorTool: "ZOHO_BOOKS_GET_ESTIMATE", App: "zoho-books", ReadOnlyHint: true, Description: "Gets an estimate.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"estimate_id":{"type":"string"},"accept":{"type":"string"}}}`)}
	secrets := ClassifyTool{VendorTool: "STRIPE_LIST_APPS_SECRETS", App: "stripe", ReadOnlyHint: true, Description: "Lists the app's secrets.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"scope_type":{"type":"string"}}}`)}
	for i, a := range classifyOK(t, wrike, zoho, secrets).Tools {
		want, conditioned := HandsOutNone, false
		if i == 2 {
			want, conditioned = HandsOutSome, true
		}
		if a.Class != string(ClassRead) || a.Floor != string(ClassRead) || a.Conditioned != conditioned || a.HandsOut != want {
			t.Errorf("%s: %+v, want a read that hands out on %s of its calls", a.VendorTool, a, want)
		}
	}
	for _, c := range []struct {
		why    string
		tool   ClassifyTool
		args   map[string]any
		pinned string
		raised bool
	}{
		{"Wrike withUrls true, a boolean", wrike, map[string]any{"taskId": "T1", "withUrls": true}, "", false},
		{"Wrike with no withUrls", wrike, map[string]any{"taskId": "T1"}, "", false},
		{"Wrike withUrls pinned", wrike, map[string]any{"taskId": "T1"}, `{"withUrls":true}`, false},
		{"Zoho accept PDF", zoho, map[string]any{"estimate_id": "E1", "accept": "PDF"}, "", false},
		{"Zoho accept json", zoho, map[string]any{"estimate_id": "E1", "accept": "json"}, "", false},
		{"Stripe's secrets, their plaintext asked for", secrets, map[string]any{"scope_type": "account", "expand": []any{"data.payload"}}, "", true},
		{"Stripe's secrets without it", secrets, map[string]any{"scope_type": "account"}, "", false},
		{"Stripe's secrets, their plaintext pinned", secrets, map[string]any{"scope_type": "account"}, `{"expand":["data.payload"]}`, true},
		{"Zoho accept pdf pinned", zoho, map[string]any{"estimate_id": "E1"}, `{"accept":"pdf"}`, false},
	} {
		tool := c.tool.tool()
		if c.pinned != "" {
			tool.FixedArgs = json.RawMessage(c.pinned)
		}
		args, err := tool.withFixed(c.args)
		if err != nil {
			t.Fatalf("%s: %v", c.why, err)
		}
		got, _ := tool.CallClass(args)
		if raised := got != ClassRead; raised != c.raised {
			t.Errorf("%s: %s, raised %v, want %v", c.why, got, raised, c.raised)
		}
	}
}

// classes_version changes with what classes a tool: a table's bytes, a
// table added, and the rules' build; the same tables and build give the same
// version.
func TestTheClassesVersionChangesWithTheTablesAndTheRules(t *testing.T) {
	base := fstest.MapFS{"classes/a.json": {Data: []byte(`{"app":"a"}`)}, "classes/b.json": {Data: []byte(`{"app":"b"}`)}}
	d := tablesDigest(base)
	if d == "" || d != tablesDigest(base) {
		t.Fatalf("digest %q isn't stable", d)
	}
	for why, f := range map[string]fstest.MapFS{
		"a table's bytes": {"classes/a.json": {Data: []byte(`{"app":"a","tools":[]}`)}, "classes/b.json": base["classes/b.json"]},
		"a table added":   {"classes/a.json": base["classes/a.json"], "classes/b.json": base["classes/b.json"], "classes/c.json": {Data: []byte(`{}`)}},
		"a table renamed": {"classes/a.json": base["classes/a.json"], "classes/c.json": base["classes/b.json"]},
	} {
		if tablesDigest(f) == d {
			t.Errorf("%s: same digest", why)
		}
	}
	if ClassesVersion("abc") != ClassesVersion("abc") || ClassesVersion("abc") == ClassesVersion("abd") {
		t.Error("the version doesn't follow the rules' build")
	}
	out := classifyOK(t, ClassifyTool{VendorTool: "list_items"})
	if out.ClassesVersion != ClassesVersion("abc") || len(out.ClassesVersion) != 32 || strings.Trim(out.ClassesVersion, "0123456789abcdef") != "" {
		t.Errorf("answered version %q", out.ClassesVersion)
	}
}

// The connection service's own signature vector (computed apart, with
// another HMAC library): the same secret, id, timestamp and body give the
// same signature here, so the two sides sign one way.
func TestTheConnectionsClassifySignatureVectorIsOneKIFFTakes(t *testing.T) {
	body := []byte(`[{"vendor_tool":"list_rows"}]`)
	const sig = "v1,+2YneCBCEPNtg3wf1GluL1rCCVIhuji3TEnUtUWzajI="
	if !signedByConnection("secret", classifyIDPrefix+"req-1", "1700000000", sig, body, time.Unix(1700000000, 0)) {
		t.Fatal("the connection's vector isn't a signature KIFF takes")
	}
	if signedByConnection("secret", "req-1", "1700000000", sig, body, time.Unix(1700000000, 0)) {
		t.Fatal("the vector verifies without classify:")
	}
}

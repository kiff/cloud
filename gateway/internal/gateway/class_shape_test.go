package gateway

import (
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// KIFF reads each response in the shared contract (testdata/
// access-responses.json, pinned by hash in both repositories) as planque
// does: it never says a response hands out nothing where the contract says it
// hands out access.
func TestKIFFReadsTheSharedResponsesAsPlanqueDoes(t *testing.T) {
	b, err := os.ReadFile("testdata/access-responses.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []struct {
			Case     string          `json:"case"`
			Response json.RawMessage `json:"response"`
			Access   bool            `json:"access"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(b, &f); err != nil || len(f.Cases) == 0 {
		t.Fatalf("contract: %v", err)
	}
	for _, c := range f.Cases {
		if got := shapeHandsOutAccess(c.Response); got != c.Access {
			t.Errorf("%s: KIFF reads access %v, the contract says %v", c.Case, got, c.Access)
		}
	}
}

// KIFF's lists hold every name planque's do (testdata/planque-access-lists.json,
// copied from planque's AccessByResponse), so KIFF never holds fewer; and its
// own holders are the ones the cases batches found.
func TestKIFFsShapeListsHoldPlanquesNames(t *testing.T) {
	b, err := os.ReadFile("testdata/planque-access-lists.json")
	if err != nil {
		t.Fatal(err)
	}
	var pq struct {
		Credential []string `json:"credentialProps"`
		Expiry     []string `json:"expiryProps"`
		Scope      []string `json:"scopeProps"`
		Link       []string `json:"linkProps"`
		Bookmarks  []string `json:"bookmarks"`
	}
	if err := json.Unmarshal(b, &pq); err != nil || len(pq.Credential) == 0 {
		t.Fatalf("planque's lists: %v", err)
	}
	for _, l := range []struct {
		name string
		pq   []string
		kiff map[string]bool
	}{{"credential", pq.Credential, accessCredentialProps}, {"expiry", pq.Expiry, accessExpiryProps}, {"scope", pq.Scope, accessScopeProps}, {"link", pq.Link, accessLinkProps}} {
		for _, n := range l.pq {
			if !l.kiff[n] {
				t.Errorf("planque's %s name %q isn't KIFF's", l.name, n)
			}
		}
	}
	// A bookmark only lowers (a page token is no credential): KIFF's are
	// never more than planque's.
	for _, n := range accessBookmarks {
		if !slices.Contains(pq.Bookmarks, n) {
			t.Errorf("KIFF's bookmark %q isn't planque's: it would read a token planque holds as none", n)
		}
	}
	for _, n := range []string{"downloadurl", "publicurl", "starturl", "signedurl"} {
		if !accessHolders[n] {
			t.Errorf("the holder %q is missing", n)
		}
	}
}

func shapedRead(schema string) Tool {
	t := Tool{Name: "ACME_GET_FILE", VendorTool: "ACME_GET_FILE", App: "acme", ReadOnly: true}
	if schema != "" {
		t.OutputSchema = json.RawMessage(schema)
	}
	return t
}

// Test 2 (design/class-by-kind.md): a read-only get_ tool whose output schema
// names a link beside its expiry is no read: it's irreversible, never
// reviewed, and asks every call. So is one whose schema names a holder link
// alone, or Figma's images map, or a credential.
func TestAReadWhoseOutputHandsOutAccessAsksEveryCall(t *testing.T) {
	if c, _ := shapedRead("").ClassBy(); c != ClassRead {
		t.Fatalf("ACME_GET_FILE with no schema: %s, want read", c)
	}
	for _, s := range []string{
		`{"type":"object","properties":{"download_url":{"type":"string"},"expires_at":{"type":"string"}}}`,
		`{"type":"object","properties":{"data":{"type":"object","properties":{"link":{"type":"string","format":"uri"},"expires_in":{"type":"integer"}}}}}`,
		`{"type":"object","properties":{"start_url":{"type":"string"}}}`,
		`{"type":"object","properties":{"public_url":{"type":"string"}}}`,
		`{"type":"object","properties":{"images":{"type":"object","additionalProperties":{"type":"string"}}}}`,
		`{"type":"object","properties":{"api_key":{"type":"string"}}}`,
		`{"type":"array","items":{"type":"object","properties":{"token":{"type":"string"},"scopes":{"type":"array"}}}}`,
		`"unread"`,
	} {
		tl := shapedRead(s)
		c, by := tl.ClassBy()
		if c != ClassIrreversible || tl.classReviewed(c) || !tl.handsOut() {
			t.Errorf("%s: %s by %q, reviewed %v, hands out %v; want irreversible, unreviewed, asking", s, c, by, tl.classReviewed(c), tl.handsOut())
		}
		if f := tl.ClassFloor(c, by); f != ClassIrreversible {
			t.Errorf("%s: floor %s, want irreversible: a Card can't sign it lower", s, f)
		}
		p, err := tl.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if p[OwnerAskParam] != OwnerAskEachCall {
			t.Errorf("%s: params %v, want each_call", s, p)
		}
	}
}

// The schema only raises: an output schema that names nothing that carries
// access classes exactly as no schema does, and a link with nothing beside it
// (an issue's html_url) or a page token is no access.
func TestAnOutputSchemaThatNamesNothingChangesNothing(t *testing.T) {
	none, _ := shapedRead("").ClassBy()
	for _, s := range []string{
		`null`, `{}`, `{"type":"object"}`,
		`{"type":"object","properties":{"name":{"type":"string"},"size":{"type":"integer"}}}`,
		`{"type":"object","properties":{"html_url":{"type":"string","format":"uri"}}}`,
		`{"type":"object","properties":{"next_page_token":{"type":"string"},"items":{"type":"array"}}}`,
		`{"type":"object","properties":{"images":{"type":"array","items":{"type":"object","properties":{"id":{"type":"string"}}}}}}`,
	} {
		tl := shapedRead(s)
		if c, by := tl.ClassBy(); c != none || tl.handsOut() {
			t.Errorf("%s: %s by %q, hands out %v; want %s as with no schema", s, c, by, tl.handsOut(), none)
		}
	}
	// A write keeps its class too, and a schema never lowers one.
	w := Tool{Name: "ACME_DELETE_FILE", VendorTool: "ACME_DELETE_FILE", App: "acme", OutputSchema: json.RawMessage(`{"type":"object"}`)}
	if c, _ := w.ClassBy(); c != ClassDelete {
		t.Errorf("ACME_DELETE_FILE with an empty schema: %s, want delete", c)
	}
}

// The class record says whether review says what the tool does: a reviewed
// row does, a tool held as unknown or guessed from its name doesn't, and a
// read raised by its shape isn't made known by it.
func TestTheClassRecordSaysWhetherReviewKnowsTheTool(t *testing.T) {
	for _, c := range []struct {
		tool  Tool
		known bool
	}{
		{Tool{Name: "ZOOM_GET_A_MEETING", VendorTool: "ZOOM_GET_A_MEETING", App: "zoom", ReadOnly: true}, true},
		{Tool{Name: "ACME_UPDATE_NOTE", VendorTool: "ACME_UPDATE_NOTE", App: "acme"}, false},
		{Tool{Name: "ACME_PING_SERVER", VendorTool: "ACME_PING_SERVER", App: "acme", ReadOnly: true}, false},
		{shapedRead(`{"type":"object","properties":{"start_url":{"type":"string"}}}`), false},
		{Tool{Name: "ACME_WIPE", VendorTool: "ACME_WIPE", App: "acme", DestructiveHint: true}, true},
		{Tool{Name: "SLACK_DOWNLOAD_SLACK_FILE", VendorTool: "SLACK_DOWNLOAD_SLACK_FILE", App: "slack", ReadOnly: true}, true},
	} {
		if got := c.tool.ClassRecord().Known; got != c.known {
			t.Errorf("%s: known %v, want %v", c.tool.Name, got, c.known)
		}
	}
	if strings.TrimSpace(string(shapedRead("").OutputSchema)) != "" {
		t.Fatal("a tool with no schema carries one")
	}
}

// "At any depth" is every depth: a credential inside a map's values, a
// patterned property, a tuple, prefixItems or a conditional branch is held.
func TestTheShapeWalkFollowsEverySchemaThatHoldsASchema(t *testing.T) {
	tok := `{"type":"object","properties":{"access_token":{"type":"string"}}}`
	for _, s := range []string{
		`{"type":"object","properties":{"files":{"type":"object","additionalProperties":` + tok + `}}}`,
		`{"type":"object","additionalProperties":{"type":"object","properties":{"download_url":{"type":"string"}}}}`,
		`{"type":"object","patternProperties":{"^f_":` + tok + `}}`,
		`{"type":"array","items":[{"type":"string"},` + tok + `]}`,
		`{"type":"array","prefixItems":[{"type":"string"},` + tok + `]}`,
		`{"type":"object","if":{"properties":{"kind":{"const":"a"}}},"then":` + tok + `}`,
		`{"type":"object","if":{"properties":{"kind":{"const":"a"}}},"then":{},"else":` + tok + `}`,
		`{"type":"object","dependentSchemas":{"kind":` + tok + `}}`,
		`{"type":"object","dependencies":{"kind":` + tok + `,"other":["kind"]}}`,
		`{"type":"array","contains":` + tok + `}`,
		`{"type":"object","unevaluatedProperties":` + tok + `}`,
	} {
		if !shapeHandsOutAccess(json.RawMessage(s)) {
			t.Errorf("not held: %s", s)
		}
	}
	// The same places holding nothing that lets anyone in hold nothing.
	plain := `{"type":"object","properties":{"name":{"type":"string"}}}`
	for _, s := range []string{
		`{"type":"object","additionalProperties":` + plain + `}`,
		`{"type":"array","items":[{"type":"string"},` + plain + `]}`,
		`{"type":"object","if":{"properties":{"kind":{"const":"a"}}},"then":` + plain + `,"else":` + plain + `}`,
	} {
		if shapeHandsOutAccess(json.RawMessage(s)) {
			t.Errorf("held with nothing in it: %s", s)
		}
	}
}

// A class the output schema raised isn't known: review gave a reviewed read
// row's read, and the shape gave its irreversible. A reviewed row that itself
// says irreversible stays known whatever the shape says.
func TestAClassTheShapeRaisedIsNotKnown(t *testing.T) {
	stripe := Tool{Name: "STRIPE_GET_ACCOUNT", VendorTool: "STRIPE_GET_ACCOUNT", App: "stripe", ReadOnly: true,
		OutputSchema: json.RawMessage(`{"type":"object","properties":{"access_token":{"type":"string"}}}`)}
	if tc, ok := tableClass("stripe", "STRIPE_GET_ACCOUNT"); !ok || tc != ClassRead {
		t.Fatalf("STRIPE_GET_ACCOUNT's reviewed row: %s %v, want read", tc, ok)
	}
	if r := stripe.ClassRecord(); r.Class != string(ClassIrreversible) || r.Known {
		t.Errorf("STRIPE_GET_ACCOUNT raised by its shape: %+v, want irreversible and not known", r)
	}
	zoom := Tool{Name: "ZOOM_GET_A_MEETING", VendorTool: "ZOOM_GET_A_MEETING", App: "zoom", ReadOnly: true,
		OutputSchema: json.RawMessage(`{"type":"object","properties":{"start_url":{"type":"string"}}}`)}
	if r := zoom.ClassRecord(); r.Class != string(ClassIrreversible) || !r.Known {
		t.Errorf("ZOOM_GET_A_MEETING, reviewed irreversible with its start_url: %+v, want known", r)
	}
}

// The walk has the bounds planque's has: past 500 schemas visited, or past
// 32 schemas read for one property, what's left isn't read, and what wasn't
// read is held as handing out access. Within them, a schema naming nothing
// changes nothing.
func TestAnOutputSchemaPastTheWalksBoundsIsHeld(t *testing.T) {
	wide := func(n int) json.RawMessage {
		props := map[string]any{}
		for i := range n {
			props["field"+strconv.Itoa(i)] = map[string]any{"type": "string"}
		}
		b, _ := json.Marshal(map[string]any{"type": "object", "properties": props})
		return b
	}
	alts := func(n int) json.RawMessage {
		var as []any
		for i := range n {
			as = append(as, map[string]any{"type": "string", "description": "form " + strconv.Itoa(i)})
		}
		b, _ := json.Marshal(map[string]any{"type": "object", "properties": map[string]any{
			"value": map[string]any{"anyOf": as},
		}})
		return b
	}
	for _, c := range []struct {
		name   string
		schema json.RawMessage
		held   bool
	}{
		{"400 fields", wide(400), false},
		{"600 fields", wide(600), true},
		{"20 forms of one field", alts(20), false},
		{"40 forms of one field", alts(40), true},
	} {
		if got := shapeHandsOutAccess(c.schema); got != c.held {
			t.Errorf("%s: held %v, want %v", c.name, got, c.held)
		}
	}
}

// The shape only raises a read. A money tool whose answer names a credential
// (Stripe's PaymentIntent answers its client_secret) stays money, floored at
// money, and asks every call; a delete whose answer names a holder link stays
// a delete.
func TestAMoneyToolWhoseOutputHandsOutAccessStaysMoney(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},"client_secret":{"type":"string"}}}`)
	m := Tool{Name: "STRIPE_CREATE_PAYMENT_INTENT", VendorTool: "STRIPE_CREATE_PAYMENT_INTENT", App: "stripe", OutputSchema: schema}
	c, by := m.ClassBy()
	if c != ClassMoney {
		t.Errorf("class %s, want money", c)
	}
	if f := m.ClassFloor(c, by); f != ClassMoney {
		t.Errorf("floor %s, want money", f)
	}
	if !m.handsOut() {
		t.Error("a money tool that hands out access doesn't ask every call")
	}
	d := Tool{Name: "ACME_DELETE_FILE", VendorTool: "ACME_DELETE_FILE", App: "acme", OutputSchema: json.RawMessage(`{"type":"object","properties":{"download_url":{"type":"string"}}}`)}
	if c, _ := d.ClassBy(); c != ClassDelete {
		t.Errorf("a delete with a holder link: %s, want delete", c)
	}
}

// A reviewed read row on a tool the rules hold only as unknown leaves it held
// as unknown, so the record says review doesn't know it. No embedded table has
// such a row now, so the test brings its own.
func TestAReadRowOnAToolHeldAsUnknownIsNotKnown(t *testing.T) {
	if err := withTables(t, map[string]string{"acme.json": table("acme", `{"name": "ACME_PING_SERVER", "class": "read", "kind": "read"}`)}); err != nil {
		t.Fatal(err)
	}
	tool := Tool{Name: "ACME_PING_SERVER", VendorTool: "ACME_PING_SERVER", App: "acme", ReadOnly: true}
	if c, by := tool.ClassBy(); c != ClassIrreversible || by != ClassByUnknown {
		t.Fatalf("%s by %q, want irreversible by unknown", c, by)
	}
	if tool.ClassRecord().Known {
		t.Error("a read row on a tool held as unknown made it known")
	}
}

// Invariant: a look held only because its answer's shape names a link runs where that link is left out of every look's
// answer, and nowhere else
// Category: authority
// Attack: a taf asks before each look at a calendar, a file or an order, for a link its answer no longer holds; or, opened too
// wide, a look runs whose answer comes whole, or holds a key
// Refused: opened only for a tool the rules class a read, on one of planque's own grants, with links alone in its shape; a key, a
// token that lasts, a schema not read whole, a reviewed row that hands out a link, another relay, a server KIFF verifies, a
// tool that acts and one its vendor doesn't mark read-only all stay held
func TestALookWhoseLinksAreLeftOutRuns(t *testing.T) {
	SetPlanqueURLs([]string{testPlanque})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
	on := func(tl Tool) Tool {
		tl.Mode, tl.UpstreamURL = ModeRelay, testPlanque+"/mcp/t1/grt_1"
		tl.Audience = tl.UpstreamURL
		return tl
	}
	links := []string{
		`{"type":"object","properties":{"download_url":{"type":"string"},"expires_at":{"type":"string"}}}`,
		`{"type":"object","properties":{"start_url":{"type":"string"}}}`,
		`{"type":"object","properties":{"images":{"type":"object","additionalProperties":{"type":"string"}}}}`,
		// A file's own permissions: a person's photo beside the day their access ends.
		`{"type":"object","properties":{"files":{"type":"array","items":{"$ref":"#/$defs/File"}}},"$defs":{"File":{"type":"object","properties":{"name":{"type":"string"},"permissions":{"type":"array","items":{"type":"object","properties":{"photoLink":{"type":"string"},"expirationTime":{"type":"string"}}}}}}}}`,
	}
	for _, s := range links {
		tl := on(shapedRead(s))
		c, by := tl.ClassBy()
		r := tl.ClassRecord()
		if c != ClassRead || tl.handsOut() || r.Class != string(ClassRead) || r.HandsOut != HandsOutNone {
			t.Errorf("%s: %s by %q, asks %v, recorded %+v; want a read that runs", s, c, by, tl.handsOut(), r)
		}
		if p, err := tl.params(map[string]any{}); err != nil || p[OwnerAskParam] != nil || p[EachCallWhyParam] != nil {
			t.Errorf("%s: params %v %v, want no ask", s, p, err)
		}
		// Asked before it's connected, it reads the same.
		ask := shapedRead(s)
		ask.asked = true
		if c, _ := ask.ClassBy(); c != ClassRead {
			t.Errorf("%s: asked before it's connected: %s", s, c)
		}
	}
	link := links[0]
	other := on(shapedRead(link))
	other.UpstreamURL = "https://relay.example/mcp/t1/grt_1"
	other.Audience = other.UpstreamURL
	verified := on(shapedRead(link))
	verified.Mode = ModeVerify
	unmarked := on(shapedRead(link))
	unmarked.ReadOnly = false
	acts := on(Tool{Name: "ACME_SHARE_FILE", VendorTool: "ACME_SHARE_FILE", App: "acme", ReadOnly: true, OutputSchema: json.RawMessage(link)})
	row := on(Tool{Name: "SLACK_DOWNLOAD_SLACK_FILE", VendorTool: "SLACK_DOWNLOAD_SLACK_FILE", App: "slack", ReadOnly: true, OutputSchema: json.RawMessage(link)})
	for name, tl := range map[string]Tool{
		"not planque's":                       shapedRead(link),
		"another relay":                       other,
		"a server KIFF verifies":              verified,
		"not marked read-only":                unmarked,
		"a tool that acts":                    acts,
		"a row that hands out a link":         row,
		"a key":                               on(shapedRead(`{"type":"object","properties":{"api_key":{"type":"string"}}}`)),
		"a secret the schema marks":           on(shapedRead(`{"type":"object","properties":{"code":{"type":"string","format":"password"}}}`)),
		"a token that lasts":                  on(shapedRead(`{"type":"object","properties":{"token":{"type":"string"},"expires_at":{"type":"string"}}}`)),
		"a key after a link":                  on(shapedRead(`{"type":"object","properties":{"download_url":{"type":"string"},"owner":{"type":"object","properties":{"password":{"type":"string"}}}}}`)),
		"a link beside a token, both lasting": on(shapedRead(`{"type":"object","properties":{"url":{"type":"string"},"token":{"type":"string"},"expires_at":{"type":"string"}}}`)),
		"a schema not kept":                   on(shapedRead(`"unread"`)),
		"a part the schema doesn't hold":      on(shapedRead(`{"type":"object","properties":{"start_url":{"type":"string"},"file":{"$ref":"#/$defs/File"}}}`)),
	} {
		if c, _ := tl.ClassBy(); c == ClassRead || !tl.handsOut() {
			t.Errorf("%s: %s, asks %v; want it held, each call asked", name, c, tl.handsOut())
		}
	}
}

// Invariant: a look whose call can be raised above a read keeps the ask for its links: planque reads as a look only what KIFF
// signed as one
// Category: authority
// Attack: a reviewed condition raises one call of a read, or a tool pins a vendor's own operation; its permit then says it
// changes something, and a link alone in a field stays in the answer
// Refused: neither has its links counted as left out
func TestALookOneCallCanRaiseKeepsItsAsk(t *testing.T) {
	SetPlanqueURLs([]string{testPlanque})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
	if err := withTables(t, map[string]string{"acme.json": table("acme", `{"name": "ACME_GET_FILE", "class": "read", "kind": "read", "condition": {"argument": "mode", "equals": "open", "then": "write", "else": "read"}}`)}); err != nil {
		t.Fatal(err)
	}
	tl := shapedRead(`{"type":"object","properties":{"start_url":{"type":"string"}}}`)
	tl.Mode, tl.UpstreamURL = ModeRelay, testPlanque+"/mcp/t1/grt_1"
	tl.Audience = tl.UpstreamURL
	if !tl.Conditioned() || !tl.handsOut() {
		t.Errorf("conditioned %v, asks %v; want both", tl.Conditioned(), tl.handsOut())
	}
	pinned := shapedRead(`{"type":"object","properties":{"start_url":{"type":"string"}}}`)
	pinned.Name, pinned.VendorTool, pinned.Mode, pinned.UpstreamURL, pinned.Audience = "ACME_LIST_THINGS", "ACME_LIST_THINGS", tl.Mode, tl.UpstreamURL, tl.Audience
	pinned.FixedArgs = json.RawMessage(`{"stripe_api_operation_id":"GetThings"}`)
	if pinned.pinnedOperation() == "" || !pinned.handsOut() {
		t.Errorf("pins %q, asks %v; want an operation pinned, and asked", pinned.pinnedOperation(), pinned.handsOut())
	}
}

// Invariant: a rule about a link holds no look whose links are left out of its answer, and holds everything else as before
// Category: authority
// Attack: an app's one rule about a file's download link marks each of its reads, a mail read too, as one that may hand out: its
// person reads that the taf can't read their mail, and a look that asks for the link is refused; or, opened too wide, a rule
// about a key stops holding, or a call that makes a link runs
// Refused: only a rule that says link, only on a look on planque's own grants
func TestARuleAboutALinkHoldsNoLookWhoseLinksAreLeftOut(t *testing.T) {
	SetPlanqueURLs([]string{testPlanque})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
	rules := func(what string) string {
		return `{"app": "acme", "tools": [{"name": "ACME_GET_FILE", "class": "read", "kind": "read"}, {"name": "ACME_LIST_MAIL", "class": "read", "kind": "read"}, {"name": "ACME_ADD_FILE", "class": "write", "kind": "write"}],
			"hands_out_when": [{"arguments": ["select"], "names": ["secretField"], "hands_out": "` + what + `", "why": "Its answer then carries it."}],
			"hands_out_unless": [{"tools": ["ACME_GET_FILE"], "select": ["select"], "expand": ["expand"], "names": ["secretField"], "hands_out": "` + what + `", "why": "Its answer may carry it."}]}`
	}
	asks := map[string]any{"select": "id,secretField"}
	for _, c := range []struct {
		what, name string
		planque    bool
		want       string
	}{
		{HandsOutLink, "ACME_LIST_MAIL", true, HandsOutNone},
		{HandsOutLink, "ACME_GET_FILE", true, HandsOutNone},
		{HandsOutLink, "ACME_LIST_MAIL", false, HandsOutSome},
		{HandsOutLink, "ACME_GET_FILE", false, HandsOutSome},
		{HandsOutLink, "ACME_ADD_FILE", true, HandsOutSome},
		{HandsOutCredential, "ACME_LIST_MAIL", true, HandsOutSome},
		{HandsOutCredential, "ACME_GET_FILE", true, HandsOutSome},
	} {
		if err := withTables(t, map[string]string{"acme.json": rules(c.what)}); err != nil {
			t.Fatal(err)
		}
		tl := Tool{Name: c.name, VendorTool: c.name, App: "acme", ReadOnly: c.name != "ACME_ADD_FILE", Mode: ModeRelay, UpstreamURL: "https://relay.example/mcp/t1/grt_1"}
		if c.planque {
			tl.UpstreamURL = testPlanque + "/mcp/t1/grt_1"
		}
		tl.Audience = tl.UpstreamURL
		p, err := tl.params(asks)
		if err != nil {
			t.Fatal(err)
		}
		if got := tl.HandsOutCalls(); got != c.want || (p[OwnerAskParam] != nil) != (c.want != HandsOutNone) || tl.handsOutOnCall(asks) != (c.want != HandsOutNone) {
			t.Errorf("a %s, %s, planque's %v: %s, asks %v; want %s", c.what, c.name, c.planque, got, p[OwnerAskParam], c.want)
		}
		if class, _ := tl.CallClass(asks); c.want == HandsOutNone && class != ClassRead {
			t.Errorf("%s: a call that asks for the link is %s; planque leaves it out of a look alone", c.name, class)
		}
	}
}

package profile

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden vectors in testdata/valid/*.expected.json and testdata/valid/v2/")

// expected is a golden vector: what KIFF answers for a profile. planque,
// tafs and both apps test against the same files.
type expected struct {
	ProfileSHA256 string `json:"profile_sha256"`
	Words         Words  `json:"words"`
	WordsSHA256   string `json:"words_sha256"`
}

// goldenDirs is where each words version's golden vectors are: v1 beside
// the profiles, as always; v2 in v2/, with the same names.
var goldenDirs = map[string]string{WordsVersion: "testdata/valid", WordsVersion2: "testdata/valid/v2"}

func TestGoldenVectors(t *testing.T) {
	files, _ := filepath.Glob("testdata/valid/*.json")
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, ".expected.json") {
			continue
		}
		n++
		for _, version := range WordsVersions {
			t.Run(version+"/"+filepath.Base(f), func(t *testing.T) {
				raw, err := os.ReadFile(f)
				if err != nil {
					t.Fatal(err)
				}
				p, err := Parse(raw)
				if err != nil {
					t.Fatalf("a valid vector is refused: %v", err)
				}
				words, ok := RenderVersion(p, version, "")
				if !ok {
					t.Fatalf("%s isn't rendered", version)
				}
				got := expected{Words: words}
				if got.ProfileSHA256, err = Digest(raw); err != nil {
					t.Fatal(err)
				}
				if got.WordsSHA256, err = WordsDigest(got.Words); err != nil {
					t.Fatal(err)
				}
				out, _ := json.MarshalIndent(got, "", "  ")
				out = append(out, '\n')
				golden := filepath.Join(goldenDirs[version], strings.TrimSuffix(filepath.Base(f), ".json")+".expected.json")
				if *update {
					if err := os.WriteFile(golden, out, 0o644); err != nil {
						t.Fatal(err)
					}
					return
				}
				want, err := os.ReadFile(golden)
				if err != nil {
					t.Fatalf("no golden vector (go test -run TestGoldenVectors -update): %v", err)
				}
				if !bytes.Equal(out, want) {
					t.Errorf("%s changed. Words an owner signed must render the same: a new text is a new WordsVersion.\ngot:\n%s", golden, out)
				}
			})
		}
	}
	if n < 5 {
		t.Fatalf("only %d valid vectors", n)
	}
}

// A pay that a Card may let by says so where its connection is signed, and one signed without that mark reads as it did.
func TestAPaysLineSaysThatItsCardMayBuy(t *testing.T) {
	line := func(vector string) string {
		raw, err := os.ReadFile(filepath.Join("testdata/valid", vector))
		if err != nil {
			t.Fatal(err)
		}
		p, err := Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, l := range Render(p).Lines {
			if strings.HasPrefix(l.Text, "Pay a checkout: ") && strings.Contains(l.Text, "waits for your approval") {
				out = append(out, l.Text)
			}
		}
		return strings.Join(out, " | ")
	}
	if got, want := line("browser-pay-by-its-card.json"), "Pay a checkout: each purchase waits for your approval, unless the Card you signed for this taf lets it buy by itself, up to the figure on it."; got != want {
		t.Errorf("with the mark: %q", got)
	}
	if got, want := line("browser-pay.json"), "Pay a checkout: every call waits for your approval, whatever a Card allows."; got != want {
		t.Errorf("without it: %q", got)
	}
}

func TestInvalidVectorsAreRefused(t *testing.T) {
	want := map[string]string{
		"no-effect-drafted.json":                    "floor rule 1",
		"no-effect-5xx.json":                        "503 can't mean nothing happened",
		"mcp-pinned.json":                           "can't be pinned",
		"money-without-amount.json":                 "says where its amount is",
		"unknown-field.json":                        `unknown field "releases_on"`,
		"check-by-a-write.json":                     "only a read can check",
		"array-in-call-path.json":                   "names only",
		"outside-on-a-write.json":                   "resource.outside is only for a sends operation, or a draft",
		"outside-false-on-a-write.json":             "resource.outside is only for a sends operation, or a draft",
		"card-may-buy-on-another-write.json":        "card_may_buy is only on the reviewed browser entry's pay",
		"card-may-buy-on-a-pay-that-isnt-held.json": "card_may_buy is only on the reviewed browser entry's pay",
		"ask-each-call-on-a-read.json":              "a read has no effect, amount, verify_read, marker, status_read, no_effect, claim or ask_each_call",
		"only-nobody.json":                          "resource.only is the addresses",
		"only-on-a-draft.json":                      "resource.only is the addresses",
		"only-on-one-that-stays-inside.json":        "resource.only is the addresses",
		"only-a-name-beside-the-address.json":       "resource.only is the addresses",
	}
	files, _ := filepath.Glob("testdata/invalid/*.json")
	for _, f := range files {
		if want[filepath.Base(f)] == "" {
			t.Errorf("%s is held to nothing: say why it's refused", f)
		}
	}
	for name, msg := range want {
		raw, err := os.ReadFile(filepath.Join("testdata/invalid", name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Parse(raw); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: got %v, want an error containing %q", name, err, msg)
		}
	}
}

// The digest is over the profile's JCS form: key order and whitespace
// don't change it, a value does.
func TestDigestIgnoresLayoutNotValues(t *testing.T) {
	a := []byte(`{"v":"kiff.profile.v1","vendor":"Notion","transport":"mcp","pin":{"kind":"none"},"source":"drafted","test_proven":false,"operations":[{"tool":"s","title":"Search","kind":"read"}]}`)
	b := []byte("{\n \"vendor\": \"Notion\", \"v\": \"kiff.profile.v1\", \"pin\": {\"kind\": \"none\"}, \"transport\": \"mcp\",\n \"test_proven\": false, \"source\": \"drafted\", \"operations\": [{\"kind\": \"read\", \"title\": \"Search\", \"tool\": \"s\"}]}")
	c := bytes.Replace(a, []byte(`"Search"`), []byte(`"Search pages"`), 1)
	da, _ := Digest(a)
	db, _ := Digest(b)
	dc, _ := Digest(c)
	if da != db || da == dc || len(da) != 64 {
		t.Fatalf("digests: %s %s %s", da, db, dc)
	}
}

// kiff/tafs#498: an operation may say where the owner looks at the vendor's
// record of its resource (record_url, reviewed catalog only) and which read
// gives the resource's own name (label_read); the id is path-escaped into the
// address, and an id a browser would read as a step up gives no link.
func TestRecordURLAndLabelRead(t *testing.T) {
	raw, err := os.ReadFile("testdata/valid/stripe-refunds.json")
	if err != nil {
		t.Fatal(err)
	}
	with := func(changes map[string]any, source string) error {
		var p map[string]any
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		if source != "" {
			p["source"] = source
			delete(p, "catalog_entry")
		}
		for _, o := range p["operations"].([]any) {
			if op := o.(map[string]any); op["tool"] == "create_refund" {
				if source != "" {
					delete(op, "no_effect") // a drafted profile has none either
				}
				for k, v := range changes {
					op[k] = v
				}
			}
		}
		out, _ := json.Marshal(p)
		_, err := Parse(out)
		return err
	}
	good := map[string]any{"record_url": "https://dashboard.stripe.com/payments/{resource}",
		"label_read": map[string]any{"tool": "get_payment_intent", "args": map[string]string{"payment_intent": "$args.payment_intent"}, "path": "description"}}
	if err := with(good, ""); err != nil {
		t.Fatalf("a record_url and a label_read on a catalog profile: %v", err)
	}
	for name, c := range map[string]struct {
		changes map[string]any
		source  string
		want    string
	}{
		"a drafted profile's record_url":  {map[string]any{"record_url": "https://dashboard.stripe.com/payments/{resource}"}, "drafted", "reviewed catalog only"},
		"http":                            {map[string]any{"record_url": "http://dashboard.stripe.com/payments/{resource}"}, "", "https"},
		"credentials in it":               {map[string]any{"record_url": "https://user:pw@localhost/{resource}"}, "", "no credentials"},
		"two placeholders":                {map[string]any{"record_url": "https://dashboard.stripe.com/{resource}/{resource}"}, "", "at most once"},
		"another brace":                   {map[string]any{"record_url": "https://dashboard.stripe.com/{account}/payments"}, "", "only placeholder"},
		"the placeholder as the host":     {map[string]any{"record_url": "https://{resource}/payments"}, "", "path"},
		"the placeholder in the query":    {map[string]any{"record_url": "https://dash.example.com/resources/view?id={resource}"}, "", "path"},
		"the placeholder in the fragment": {map[string]any{"record_url": "https://dash.example.com/resource#{resource}"}, "", "path"},
		"a label_read that is a write":    {map[string]any{"label_read": map[string]any{"tool": "create_refund", "path": "id"}}, "", "is a write"},
		"a label_read's bad path":         {map[string]any{"label_read": map[string]any{"tool": "get_payment_intent", "path": "../x"}}, "", "dotted path"},
	} {
		if err := with(c.changes, c.source); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	for id, want := range map[string]string{
		"pi_3Abc":     "https://dashboard.stripe.com/payments/pi_3Abc",
		"../../admin": "https://dashboard.stripe.com/payments/..%2F..%2Fadmin",
		"x?y=1#z":     "https://dashboard.stripe.com/payments/x%3Fy=1%23z",
		"a@evil/b":    "https://dashboard.stripe.com/payments/a@evil%2Fb",
		"":            "",
		".":           "",
		"..":          "",
	} {
		if got := RecordURL("https://dashboard.stripe.com/payments/{resource}", id); got != want {
			t.Errorf("%q: %s, want %s", id, got, want)
		}
	}
	if got := RecordURL("https://dashboard.stripe.com/payments", "pi_1"); got != "https://dashboard.stripe.com/payments" {
		t.Errorf("no placeholder: %s", got)
	}
}

// thune step one: a refund's case block names reads of the same profile
// whose only reference is the call's charge, finds KIFF's own refunds by
// the operation's marker, and says where a dispute shows.
func TestACaseBlock(t *testing.T) {
	raw, err := os.ReadFile("testdata/valid/stripe-refunds.json")
	if err != nil {
		t.Fatal(err)
	}
	good := func() map[string]any {
		return map[string]any{
			"kind":         "refund",
			"charge_arg":   "payment_intent",
			"account_read": map[string]any{"tool": "get_account", "path": "id"},
			"charge_read": map[string]any{"tool": "get_payment_intent", "args": map[string]any{"payment_intent": "$args.payment_intent"},
				"currency": "currency", "captured": "amount_received", "disputed": "latest_charge.disputed"},
			"refunds_read": map[string]any{"tool": "list_refunds", "args": map[string]any{"payment_intent": "$args.payment_intent"},
				"list": "data", "id": "id", "amount": "amount", "status": "status", "marker": "metadata.kiff_op"},
			"refund_event": map[string]any{"event": "STRIPE_REFUND_UPDATED_TRIGGER", "object": "object", "charge": "payment_intent"},
		}
	}
	with := func(edit func(c map[string]any, op map[string]any)) error {
		var p map[string]any
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		ops := p["operations"].([]any)
		p["operations"] = append(ops, map[string]any{"tool": "get_account", "title": "Look up the account", "kind": "read"})
		for _, o := range ops {
			if op := o.(map[string]any); op["tool"] == "create_refund" {
				// A case's refund has a fixed currency, which KIFF compares
				// with the charge's.
				a := op["amount"].(map[string]any)
				delete(a, "unit_read")
				a["unit"] = "EUR"
				c := good()
				edit(c, op)
				op["case"] = c
			}
		}
		b, _ := json.Marshal(p)
		_, err := Parse(b)
		return err
	}
	if err := with(func(map[string]any, map[string]any) {}); err != nil {
		t.Fatalf("a good case block: %v", err)
	}
	// The same case block in a drafted profile is refused: a refund's money
	// rules are reviewed code.
	{
		var p map[string]any
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		p["source"] = "drafted"
		delete(p, "catalog_entry")
		delete(p, "test_proven")
		ops := p["operations"].([]any)
		p["operations"] = append(ops, map[string]any{"tool": "get_account", "title": "Look up the account", "kind": "read"})
		for _, o := range ops {
			if op := o.(map[string]any); op["tool"] == "create_refund" {
				op["case"] = good()
				delete(op, "no_effect")
			}
		}
		b, _ := json.Marshal(p)
		if _, err := Parse(b); err == nil || !strings.Contains(err.Error(), "case block comes only") {
			t.Fatalf("a drafted case block: %v", err)
		}
	}
	if err := with(func(c map[string]any, _ map[string]any) {
		cr := c["charge_read"].(map[string]any)
		delete(cr, "disputed")
		cr["dispute_status"], cr["dispute_open"] = "dispute.status", []string{"needs_response", "under_review"}
	}); err != nil {
		t.Fatalf("a dispute status: %v", err)
	}
	// A tool narrowed to one operation (planque's stripe_api_write) gets its
	// marker inside the operation's parameters; the refund it makes carries
	// it without them. Exactly that prefix, and nothing looser.
	if err := with(func(_, op map[string]any) {
		op["marker"] = map[string]any{"field": NarrowedParams + ".metadata.kiff_op"}
	}); err != nil {
		t.Fatalf("a marker inside parameters: %v", err)
	}
	for _, field := range []string{"params.metadata.kiff_op", "parameters.parameters.metadata.kiff_op", "x.parameters.metadata.kiff_op", "metadata"} {
		if err := with(func(_, op map[string]any) { op["marker"] = map[string]any{"field": field} }); err == nil || !strings.Contains(err.Error(), "refunds_read.marker") {
			t.Errorf("a marker at %s: %v", field, err)
		}
	}
	for name, edit := range map[string]func(c, op map[string]any){
		"another kind": func(c, _ map[string]any) { c["kind"] = "coupon" },
		"no fixed unit": func(_, op map[string]any) {
			a := op["amount"].(map[string]any)
			delete(a, "unit")
			a["unit_read"] = map[string]any{"tool": "get_payment_intent", "path": "currency"}
		},
		"no marker":         func(_, op map[string]any) { delete(op, "marker") },
		"another marker":    func(c, _ map[string]any) { c["refunds_read"].(map[string]any)["marker"] = "metadata.other" },
		"a write as a read": func(c, _ map[string]any) { c["account_read"].(map[string]any)["tool"] = "create_refund" },
		"an unknown read":   func(c, _ map[string]any) { c["charge_read"].(map[string]any)["tool"] = "get_charge" },
		"another reference": func(c, _ map[string]any) {
			c["refunds_read"].(map[string]any)["args"] = map[string]any{"x": "$args.amount"}
		},
		"a result reference": func(c, _ map[string]any) {
			c["charge_read"].(map[string]any)["args"] = map[string]any{"x": "$result.id"}
		},
		"no dispute": func(c, _ map[string]any) { delete(c["charge_read"].(map[string]any), "disputed") },
		"both disputes": func(c, _ map[string]any) {
			c["charge_read"].(map[string]any)["dispute_status"] = "dispute.status"
			c["charge_read"].(map[string]any)["dispute_open"] = []string{"open"}
		},
		"open values without a status": func(c, _ map[string]any) { c["charge_read"].(map[string]any)["dispute_open"] = []string{"open"} },
		"a bad path":                   func(c, _ map[string]any) { c["refunds_read"].(map[string]any)["amount"] = "data[x]" },
		"a bad charge arg":             func(c, _ map[string]any) { c["charge_arg"] = "$args.payment_intent" },
		"not moving money":             func(_, op map[string]any) { op["effect"] = "records_money" },
		"an unknown field":             func(c, _ map[string]any) { c["claim"] = true },
		"a bad event slug":             func(c, _ map[string]any) { c["refund_event"].(map[string]any)["event"] = "two words" },
		"a bad event path":             func(c, _ map[string]any) { c["refund_event"].(map[string]any)["object"] = "data[x]" },
	} {
		if err := with(edit); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A write's claim names a kind of action on its resource; claim_related a
// related refund's charge, by its path. A read takes neither, and a claim
// needs a resource.
func TestAClaimAndAClaimRelated(t *testing.T) {
	raw, err := os.ReadFile("testdata/valid/stripe-refunds.json")
	if err != nil {
		t.Fatal(err)
	}
	with := func(tool string, changes map[string]any) error {
		var p map[string]any
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		for _, o := range p["operations"].([]any) {
			if op := o.(map[string]any); op["tool"] == tool {
				for k, v := range changes {
					if v == nil {
						delete(op, k)
					} else {
						op[k] = v
					}
				}
			}
		}
		out, _ := json.Marshal(p)
		_, err := Parse(out)
		return err
	}
	related := map[string]any{"kind": "refund", "path": "charge"}
	if err := with("create_refund", map[string]any{"claim": "dispute_answer", "claim_related": related}); err != nil {
		t.Fatalf("a claim and a claim_related on a write with a resource: %v", err)
	}
	for name, c := range map[string]struct {
		tool    string
		changes map[string]any
	}{
		"a claim that isn't a kind":        {"create_refund", map[string]any{"claim": "Dispute Answer"}},
		"a claim too long":                 {"create_refund", map[string]any{"claim": "a_kind_of_action_named_far_too_long"}},
		"a claim without a resource":       {"create_refund", map[string]any{"claim": "dispute_answer", "resource": nil}},
		"a claim on a read":                {"list_refunds", map[string]any{"claim": "dispute_answer"}},
		"a related kind that isn't refund": {"create_refund", map[string]any{"claim_related": map[string]any{"kind": "invoice", "path": "charge"}}},
		"a related path that isn't one":    {"create_refund", map[string]any{"claim_related": map[string]any{"kind": "refund", "path": "$args.charge"}}},
		"a claim_related on a read":        {"list_refunds", map[string]any{"claim_related": related}},
	} {
		if err := with(c.tool, c.changes); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// v2 is v1 less KIFF's bookkeeping: the same lines in the same order,
// without the unpinned line and without the lost-answer line on an
// operation that neither moves nor records money; on one that does, that
// line says the owner confirms. Render stays v1.
func TestWordsV2DropsKIFFsBookkeeping(t *testing.T) {
	files, _ := filepath.Glob("testdata/valid/*.json")
	for _, f := range files {
		if strings.HasSuffix(f, ".expected.json") {
			continue
		}
		raw, _ := os.ReadFile(f)
		p, err := Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		v1, v2 := Render(p), render(p, WordsVersion2)
		if v1.V != WordsVersion || v2.V != WordsVersion2 {
			t.Fatalf("%s: versions %q, %q", f, v1.V, v2.V)
		}
		money := map[string]bool{}
		for _, o := range p.Operations {
			money[o.Tool] = o.Money()
		}
		var kept []Line
		for _, l := range v1.Lines {
			switch {
			case l.Kind == KindUnpinned:
			case l.Kind == KindMissing && strings.Contains(l.Text, "if an answer is lost"):
				if money[l.Op] {
					kept = append(kept, Line{Op: l.Op, Kind: KindMissing, Text: strings.SplitN(l.Text, ": ", 2)[0] + ": if " + p.Vendor + "'s answer is lost, you confirm whether it went through; until then it stays counted."})
				}
			default:
				kept = append(kept, l)
			}
		}
		a, _ := json.Marshal(kept)
		b, _ := json.Marshal(v2.Lines)
		if !bytes.Equal(a, b) {
			t.Errorf("%s: v2\n%s\nwant\n%s", f, b, a)
		}
		for _, l := range v2.Lines {
			if l.Kind == KindUnpinned || strings.Contains(l.Text, "KIFF can't check") || strings.Contains(l.Text, "checks it daily") {
				t.Errorf("%s: v2 says KIFF's bookkeeping: %q", f, l.Text)
			}
		}
	}
	if _, ok := RenderVersion(Profile{}, "kiff.words.v3", ""); ok {
		t.Error("an unknown version rendered")
	}
}

// outside is kept as said: true, false (it stays inside the company) or not
// given. false is never dropped, so the profile the phone hashes and the one
// KIFF reads agree; not given stays absent, so no existing digest moves.
// gmail-internal-drafts is the shared vector the connection server mirrors.
func TestOutsideIsKeptAsSaid(t *testing.T) {
	raw, err := os.ReadFile("testdata/valid/gmail-internal-drafts.json")
	if err != nil {
		t.Fatal(err)
	}
	inside, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if r := inside.Operations[0].Resource; r == nil || r.Outside == nil || *r.Outside || r.ReachesOutside() {
		t.Fatalf("outside false: %+v", r)
	}
	for _, line := range Render(inside).Lines {
		if line.Kind == KindOutside {
			t.Fatalf("an inside draft has an outside line: %+v", line)
		}
	}
	unsaid := []byte(strings.Replace(string(raw), `, "outside": false`, "", 1))
	said := []byte(strings.Replace(string(raw), `"outside": false`, `"outside": true`, 1))
	if string(unsaid) == string(raw) || string(said) == string(raw) {
		t.Fatal("the vector's outside wasn't found")
	}
	digests := map[string]string{}
	for name, b := range map[string][]byte{"false": raw, "absent": unsaid, "true": said} {
		p, err := Parse(b)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if name == "absent" && p.Operations[0].Resource.Outside != nil {
			t.Fatal("absent outside became a value")
		}
		if name == "true" && !p.Operations[0].Resource.ReachesOutside() {
			t.Fatal("outside true doesn't reach outside")
		}
		d, err := Digest(b)
		if err != nil {
			t.Fatal(err)
		}
		digests[name] = d
	}
	if digests["false"] == digests["absent"] || digests["false"] == digests["true"] || digests["absent"] == digests["true"] {
		t.Fatalf("three profiles, three digests: %v", digests)
	}
}

// A browser's open reads a page but can act on a site through the address it
// opens, so it's a write that "opens pages", never "changes nothing". Only a
// reviewed catalog entry names it: a drafted profile could otherwise word a
// write it makes as opening pages.
func TestOpensPages(t *testing.T) {
	raw, err := os.ReadFile("testdata/valid/browser-pages.json")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(raw)
	if err != nil {
		t.Fatalf("a catalog browser profile with opens_pages: %v", err)
	}
	for _, o := range p.Operations {
		if o.Effect == EffectOpensPages && (o.Kind != "write" || o.Money()) {
			t.Errorf("%s: opens_pages is a write that moves no money", o.Tool)
		}
	}
	for _, version := range WordsVersions {
		w, _ := RenderVersion(p, version, "")
		for _, l := range w.Lines {
			if l.Op == "browse_open" && strings.Contains(l.Text, "changes nothing") {
				t.Errorf("%s: opening a page said %q", version, l.Text)
			}
		}
		if w.Lines[0].Text != "Open a page: opens pages on mediamarkt.de and otto.de." {
			t.Errorf("%s: first line %q", version, w.Lines[0].Text)
		}
	}
	var drafted map[string]any
	if err := json.Unmarshal(raw, &drafted); err != nil {
		t.Fatal(err)
	}
	drafted["source"] = "drafted"
	delete(drafted, "catalog_entry")
	out, _ := json.Marshal(drafted)
	if _, err := Parse(out); err == nil || !strings.Contains(err.Error(), "opens_pages comes only from a catalog entry") {
		t.Errorf("a drafted profile's opens_pages: %v", err)
	}
	// On a read, an effect is refused as before.
	var read map[string]any
	_ = json.Unmarshal(raw, &read)
	read["operations"].([]any)[0].(map[string]any)["kind"] = "read"
	out, _ = json.Marshal(read)
	if _, err := Parse(out); err == nil || !strings.Contains(err.Error(), "a read has no effect") {
		t.Errorf("opens_pages on a read: %v", err)
	}
}

// A browser pay is counted by its checkout's signed read (from: checkout_block): the reviewed browser entry's pay,
// held for its owner each time, in integer minor units at its currency's own scale, named by no arg, path or read.
// Nothing else is counted so, and no write checks an amount, the browser's checkout included.
func TestABrowserPayIsCountedByItsCheckoutsSignedRead(t *testing.T) {
	opens := func(tool string) map[string]any {
		return map[string]any{"tool": tool, "title": "Read a checkout", "kind": "write", "effect": "opens_pages", "shape": "single",
			"resource": map[string]any{"arg": "url", "noun": "page"}, "required_arguments": []string{"url"}}
	}
	profile := func(entry, pay string, askEach bool, amount map[string]any) error {
		raw, _ := json.Marshal(map[string]any{"v": Version, "vendor": "shop.example", "transport": "mcp", "pin": map[string]any{"kind": "none"},
			"source": "catalog", "catalog_entry": entry, "test_proven": false, "operations": []any{opens("browse_checkout_vqdf"),
				map[string]any{"tool": pay, "title": "Pay a checkout", "kind": "write", "effect": "moves_money", "shape": "single",
					"resource": map[string]any{"arg": "url", "noun": "page"}, "required_arguments": []string{"url", "ref"}, "ask_each_call": askEach,
					"amount": amount}}})
		_, err := Parse(raw)
		return err
	}
	block := func(unit string, scale int) map[string]any {
		return map[string]any{"from": "checkout_block", "format": "integer_minor", "scale": scale, "unit": unit}
	}
	for _, pay := range []string{"browse_pay", "browse_pay_vqdf"} {
		if err := profile("browser@1", pay, true, block("EUR", 2)); err != nil {
			t.Errorf("%s: %v", pay, err)
		}
	}
	if err := profile("browser@1", "browse_pay", true, block("JPY", 0)); err != nil {
		t.Errorf("a yen pay at scale 0: %v", err)
	}
	if err := profile("browser@1", "browse_pay", true, block("KWD", 3)); err != nil {
		t.Errorf("a dinar pay at scale 3: %v", err)
	}
	for name, c := range map[string]struct {
		entry, pay string
		askEach    bool
		amount     map[string]any
	}{
		"another entry's pay":      {"shop@1", "browse_pay", true, block("EUR", 2)},
		"another tool as the pay":  {"browser@1", "browse_pay_all", true, block("EUR", 2)},
		"a pay not held each time": {"browser@1", "browse_pay", false, block("EUR", 2)},
		"EUR at scale 0":           {"browser@1", "browse_pay", true, block("EUR", 0)},
		"KWD at scale 2":           {"browser@1", "browse_pay", true, block("KWD", 2)},
		"a code ISO doesn't list":  {"browser@1", "browse_pay", true, block("XXX", 2)},
		"a decimal format":         {"browser@1", "browse_pay", true, map[string]any{"from": "checkout_block", "format": "decimal_string", "scale": 2, "unit": "EUR"}},
		"a read beside it":         {"browser@1", "browse_pay", true, map[string]any{"from": "checkout_block", "format": "integer_minor", "scale": 2, "unit": "EUR", "read": map[string]any{"tool": "browse_checkout_vqdf", "path": "total"}}},
		"a unit read instead":      {"browser@1", "browse_pay", true, map[string]any{"from": "checkout_block", "format": "integer_minor", "scale": 2, "unit_read": map[string]any{"tool": "browse_checkout_vqdf", "path": "currency"}}},
		"the checkout as a read":   {"browser@1", "browse_pay", true, map[string]any{"from": "read", "read": map[string]any{"tool": "browse_checkout_vqdf", "args": map[string]string{"url": "$args.url"}, "path": "total"}, "format": "decimal_string", "scale": 2, "unit": "EUR"}},
	} {
		if err := profile(c.entry, c.pay, c.askEach, c.amount); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// Who a message reaches, where that's fixed, stands in the place of the warning in every language, and never beside it: each
// address whole, apart from the next, by the language's own list mark.
func TestWhoAMessageReachesTakesTheWarningsPlace(t *testing.T) {
	raw, err := os.ReadFile("testdata/valid/outlook-to-one.json")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	for lang, ph := range phrases {
		w, ok := RenderVersion(p, WordsVersion2, lang)
		if !ok {
			t.Fatalf("%s isn't rendered", lang)
		}
		var outside []string
		for _, l := range w.Lines {
			if l.Kind == KindOutside {
				outside = append(outside, l.Text)
			}
		}
		if len(outside) != 2 || !strings.Contains(outside[0], "ana@shop.example") || strings.Contains(outside[0], "books@") || !strings.Contains(outside[1], "books@shop.example") {
			t.Errorf("%s: %q", lang, outside)
		}
		for _, warns := range []string{ph.Outside} {
			if tail := warns[strings.Index(warns, "]s")+2:]; strings.Contains(strings.Join(outside, "\n"), tail) {
				t.Errorf("%s still warns: %q", lang, outside)
			}
		}
	}
	for lang, want := range map[string]string{
		"en":      "Tell both: reaches only ana@shop.example, books@shop.example.",
		"ja":      "Tell both：宛先はana@shop.example、books@shop.exampleのみです。",
		"zh-Hant": "ana@shop.example、books@shop.example",
		"ar":      "\u2068ana@shop.example\u2069، \u2068books@shop.example\u2069.",
	} {
		w, _ := RenderVersion(p, WordsVersion2, lang)
		if !slices.ContainsFunc(w.Lines, func(l Line) bool { return strings.Contains(l.Text, want) }) {
			t.Errorf("%s: no line %q in %q", lang, want, w.Lines)
		}
	}
}

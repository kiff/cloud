package handlers

import (
	"encoding/json"
	"github.com/kiff/cloud/api/internal/agentdrafts"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/words"
)

// phoneYAML is the gateway domain with a phone line's two tools.
var phoneYAML = strings.Replace(strings.Replace(strings.Replace(refundCentsYAML, "name: refund\n", "name: phone_number_claim\n", 1), "[tools.refund]\n    risk", "[tools.phone_number_claim]\n    risk", 1),
	"permissions:\n", `  - name: phone_number_release
    allowed_states: [requested]
    parameters:
      - name: number
        type: string
    required_permissions: [tools.phone_number_release]
    risk: medium
    approval: never
    executor: cloud.proxy
permissions:
`, 1)

var phoneOnce = map[string]any{"quantity": "count", "limit": 1, "window": "lifetime"}

func phoneNumbers(vs ...string) map[string]any {
	return map[string]any{"parameter": "number", "values": vs}
}

// phoneCard is a drafted Card of rae's for one of the two tools.
func phoneCard(id, action string, within bool, res map[string]any, maxCredits int, totals ...map[string]any) map[string]any {
	open := map[string]any{"class": "money"}
	if within {
		open["within"] = true
	}
	g := map[string]any{"action": action, "opens": []map[string]any{open}}
	if res != nil {
		g["resources"] = res
	}
	if maxCredits > 0 {
		g["per_action_max"] = []map[string]any{{"quantity": "sum(credits)", "max": maxCredits}}
	}
	return map[string]any{"id": id, "subject": "rae", "domain": "gateway", "on_exceed": "owner", "hold_expiry": "24h", "grants": []map[string]any{g}, "aggregates": totals}
}

// phoneLineRig is a draft rig whose account has the phone line's two tools connected.
func phoneLineRig(t *testing.T) *draftRig {
	t.Helper()
	tools := WithMandatesToolTitles(classedTools{
		"phone_number_claim":   {Class: "money", Known: true, Amount: "credits", AmountUnit: "credits", HandsOutRead: true},
		"phone_number_release": {Class: "money", Known: true, HandsOutRead: true}})
	yaml := strings.ReplaceAll(strings.Replace(phoneYAML, "amount_cents\n        type: int\n        min: 0\n        unit: EUR\n        scale: 2\n", "credits\n        type: int\n        min: 0\n        unit: credits\n      - name: number\n        type: string\n", 1), "required_parameters: [amount_cents]", "required_parameters: [credits, number]")
	yaml = strings.Replace(yaml, "[tools.refund]", "[tools.phone_number_claim, tools.phone_number_release]", 1)
	return newDraftRigOn(t, stubDomainSource{yaml: yaml}, tools)
}

// Invariant: a phone line's Card is read as what it is: the number, its month, that it goes on and is taken once, and what callers must be told, whole
// Category: money
// Attack: the claim is worded by its tool's name and a figure, or its notice left out, on any shape of Card that can claim; a release is drafted to go ahead; the claim's count is per number, so the one yes asks twice
// Refused: each Card that can claim says the notice, one that claims once says it in one line and goes ahead, one that doesn't asks, and a release asks each time whatever its Card holds
func TestAPhoneLineIsReadWholeOnItsCard(t *testing.T) {
	t.Parallel()
	const number = "+5760155500"
	en := words.Of(words.EN)
	claimed, notice, back := en.PhoneClaim(number, "2,000"), en.PhoneNotice, en.PhoneRelease(number)
	numbers, card := phoneNumbers, phoneCard
	once := phoneOnce
	perNumber := map[string]any{"quantity": "count", "limit": 1, "window": "lifetime", "per": "number"}
	none := map[string]any{"quantity": "count", "limit": 0, "window": "calendar_day"}
	two := map[string]any{"quantity": "count", "limit": 2, "window": "calendar_day"}
	const claim, release = cardwords.PhoneClaim, cardwords.PhoneRelease
	for name, c := range map[string]struct {
		cards []any
		says  []string // each a line of its own
		never string
		gates map[string]string
	}{
		"one number, once, and its release": {[]any{card("claim", claim, true, numbers(number), 2000, once), card("release", release, false, numbers(number), 0, none)},
			[]string{claimed, notice, back, "Get a phone number: 1 call in total, then it asks you"}, "phone number claim", map[string]string{"claim": gateLimits, "release": gateAsks}},
		"once for each number":               {[]any{card("claim", claim, true, numbers(number), 2000, perNumber)}, []string{notice}, claimed, map[string]string{"claim": gateAsks}},
		"once, its money opening not within": {[]any{card("claim", claim, false, numbers(number), 2000, once)}, []string{notice}, claimed, map[string]string{"claim": gateAsks}},
		"once, and a count of 0 beside it":   {[]any{card("claim", claim, true, numbers(number), 2000, once, none)}, []string{notice}, claimed, map[string]string{"claim": gateAsks}},
		"two a day":                          {[]any{card("claim", claim, true, numbers(number), 2000, two)}, []string{notice}, claimed, map[string]string{"claim": gateLimits}},
		"any number":                         {[]any{card("claim", claim, true, nil, 2000, once)}, []string{notice}, " credits a month", map[string]string{"claim": gateLimits}},
		"either of two":                      {[]any{card("claim", claim, true, numbers(number, "+5932155501"), 2000, once)}, []string{notice}, " credits a month", map[string]string{"claim": gateLimits}},
		"a release drafted to go ahead":      {[]any{card("release", release, true, numbers(number), 0, once)}, []string{back}, " credits a month", map[string]string{"release": gateAsks}},
	} {
		r := phoneLineRig(t)
		rr := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "cards": c.cards})
		var out map[string]any
		if rr.Code != http.StatusCreated || json.Unmarshal(rr.Body.Bytes(), &out) != nil {
			t.Fatalf("%s: %d %s", name, rr.Code, rr.Body.String())
		}
		var said, kinds []string
		for _, l := range jsonObjects(out["category_lines"]) {
			if l["category"] == "money" {
				kinds = append(kinds, l["words"].(string))
			}
			if l["category"] == "limit" {
				said = append(said, l["words"].(string))
			}
		}
		if name == "one number, once, and its release" && !slices.Equal(kinds, []string{"Get a phone number: goes ahead", "Give a phone number back: asks you first"}) {
			t.Errorf("%s: by kind %q", name, kinds)
		}
		for _, want := range c.says {
			if !slices.Contains(said, want) {
				t.Errorf("%s: no line %q in %q", name, want, said)
			}
		}
		if slices.ContainsFunc(said, func(l string) bool { return strings.Contains(l, c.never) }) {
			t.Errorf("%s: %q in %q", name, c.never, said)
		}
		for _, card := range jsonObjects(out["cards"]) {
			if g := jsonObjects(card["grants"])[0]["gate"]; g != c.gates[card["id"].(string)] {
				t.Errorf("%s: %s's calls: %v, want %s", name, card["id"], g, c.gates[card["id"].(string)])
			}
		}
		// The notice's version is in what the draft's version holds; under another, there is nothing to sign.
		d, _ := r.drafts.Get(t.Context(), "t1", out["id"].(string))
		var kept []cardlines.Line
		_ = json.Unmarshal(d.Lines, &kept)
		for i, l := range kept {
			if want := map[bool]int{true: cardwords.PhoneNoticeVersion}[slices.Contains(l.Actions, claim)]; l.Notice != want {
				t.Errorf("%s: %v keeps notice %d, want %d", name, l.Actions, l.Notice, want)
			}
			if l.Notice != 0 {
				kept[i].Notice--
			}
		}
		older, _ := json.Marshal(kept)
		if lines := categoryLinesView(agentdrafts.D{Lines: older}, nil, nil, en, time.Now()); (lines == nil) != slices.Contains(c.says, notice) {
			t.Errorf("%s: kept under an older notice: %v", name, lines)
		}
	}
}

// Invariant: a draft that can claim a number is confirmed only under the callers' notice its person read
// Category: authority
// Attack: a draft kept under the notice's older words is confirmed by an app that doesn't look
// Refused: 409, and no Card is issued; drafted again, it's confirmed
func TestADraftUnderAnOlderCallersNoticeIsNeverConfirmed(t *testing.T) {
	t.Parallel()
	r := phoneLineRig(t)
	code, out := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "cards": []any{phoneCard("claim", cardwords.PhoneClaim, true, phoneNumbers("+5760155500"), 2000, phoneOnce)}})
	if code != http.StatusCreated {
		t.Fatalf("%d %v", code, out)
	}
	d, err := r.drafts.Get(t.Context(), "t1", out["id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	// The same draft, kept when the notice had other words.
	older := d
	older.ID = d.ID + "-older"
	older.Lines = json.RawMessage(strings.Replace(string(d.Lines), `"notice":2`, `"notice":1`, 1))
	if string(older.Lines) == string(d.Lines) || r.drafts.Create(t.Context(), older) != nil {
		t.Fatalf("the draft keeps no notice: %s", d.Lines)
	}
	confirm := func(id string, body map[string]any) (int, string) {
		rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", body)
		return rr.Code, rr.Body.String()
	}
	if code, body := confirm(older.ID, map[string]any{"version": d.Version}); code != http.StatusConflict || !strings.Contains(body, noticeChangedMsg) || r.cardActive("claim") {
		t.Fatalf("a draft under older words: %d %s, the Card active %v", code, body, r.cardActive("claim"))
	}
	if code, body := confirm(d.ID, map[string]any{"version": d.Version}); code != http.StatusOK || !r.cardActive("claim") {
		t.Fatalf("the draft as read: %d %s", code, body)
	}
}

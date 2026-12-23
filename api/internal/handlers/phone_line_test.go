package handlers

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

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

// Invariant: a phone line's Card is read as what it is: the number, its month, that it goes on and is taken once, and what callers must be told, whole
// Category: money
// Attack: the claim is worded by its tool's name and a figure, or its notice left out, on any shape of Card that can claim; a release is drafted to go ahead; the claim's count is per number, so the one yes asks twice
// Refused: each Card that can claim says the notice, one that claims once says it in one line and goes ahead, one that doesn't asks, and a release asks each time whatever its Card holds
func TestAPhoneLineIsReadWholeOnItsCard(t *testing.T) {
	t.Parallel()
	const number = "+576011234567"
	en := words.Of(words.EN)
	claimed, notice, back := en.PhoneClaim(number, "2,000"), en.PhoneNotice, en.PhoneRelease(number)
	tools := WithMandatesToolTitles(classedTools{
		"phone_number_claim":   {Class: "money", Known: true, Amount: "credits", AmountUnit: "credits", HandsOutRead: true},
		"phone_number_release": {Class: "money", Known: true, HandsOutRead: true}})
	yaml := strings.ReplaceAll(strings.Replace(phoneYAML, "amount_cents\n        type: int\n        min: 0\n        unit: EUR\n        scale: 2\n", "credits\n        type: int\n        min: 0\n        unit: credits\n      - name: number\n        type: string\n", 1), "required_parameters: [amount_cents]", "required_parameters: [credits, number]")
	yaml = strings.Replace(yaml, "[tools.refund]", "[tools.phone_number_claim, tools.phone_number_release]", 1)
	numbers := func(vs ...string) map[string]any { return map[string]any{"parameter": "number", "values": vs} }
	card := func(id, action string, within bool, res map[string]any, maxCredits int, totals ...map[string]any) map[string]any {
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
	once := map[string]any{"quantity": "count", "limit": 1, "window": "lifetime"}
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
			[]string{claimed, notice, back}, "phone number", map[string]string{"claim": gateLimits, "release": gateAsks}},
		"once for each number":          {[]any{card("claim", claim, true, numbers(number), 2000, perNumber)}, []string{notice}, claimed, map[string]string{"claim": gateAsks}},
		"two a day":                     {[]any{card("claim", claim, true, numbers(number), 2000, two)}, []string{notice}, claimed, map[string]string{"claim": gateLimits}},
		"any number":                    {[]any{card("claim", claim, true, nil, 2000, once)}, []string{notice}, " credits a month", map[string]string{"claim": gateLimits}},
		"either of two":                 {[]any{card("claim", claim, true, numbers(number, "+593211234567"), 2000, once)}, []string{notice}, " credits a month", map[string]string{"claim": gateLimits}},
		"a release drafted to go ahead": {[]any{card("release", release, true, numbers(number), 0, once)}, []string{back}, " credits a month", map[string]string{"release": gateAsks}},
	} {
		r := newDraftRigOn(t, stubDomainSource{yaml: yaml}, tools)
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
		if lines := categoryLinesView(older, nil, nil, en); (lines == nil) != slices.Contains(c.says, notice) {
			t.Errorf("%s: kept under an older notice: %v", name, lines)
		}
	}
}

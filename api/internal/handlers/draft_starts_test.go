package handlers

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// startsRig is a draft made from rules by an assistant's key, still to be completed, and how its person's session answers.
func startsRig(t *testing.T) (r *draftRig, path string, d map[string]any) {
	t.Helper()
	tools := classedTools{"post_message": tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true}}
	r = newDraftRigOn(t, namedGateway{stubDomainSource{yaml: rulesYAML}}, WithMandatesToolTitles(tools))
	coach := agentKey(auth.SetupAgentID, "")
	coach.Roles = append(coach.Roles, auth.RoleSetupReader)
	rr := do(t, r.mux, coach, http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "label": "Rae",
		"actions": []any{map[string]any{"tool": "post_message", "action": "post_message"}},
		"rules":   []any{map[string]any{"tool": "post_message", "each_call": "runs", "limits": []any{map[string]any{"of": "count", "most": 10, "window": "calendar_day", "past": "asks"}}}}})
	if err := json.Unmarshal(rr.Body.Bytes(), &d); err != nil || rr.Code != http.StatusCreated {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	return r, "/v1/me/agent-drafts/" + fmtAny(d["id"]), d
}

func startsSaid(v map[string]any) (said []string) {
	for _, l := range jsonObjects(v["category_lines"]) {
		if l["category"] == "starts" {
			said = append(said, fmtAny(l["group"])+": "+fmtAny(l["words"]))
		}
	}
	return said
}

// Invariant: when a taf works stands on the card its person says yes to, on whatever screen, and in what they sign
// Category: a yes to what wasn't said
// Attack: a job asked for at a computer and approved on a phone; an hour that was the assistant's idea; a first run beside the hours;
// the same draft completed with another hour, zone, or idea
// Refused: a card that leaves the hour out, one that doesn't say whose idea it was, and two hours under one signature
func TestACardSaysWhenItsTafWorks(t *testing.T) {
	t.Parallel()
	versions := map[string]string{}
	for name, c := range map[string]struct {
		starts map[string]any
		lang   string
		want   []string
	}{
		"none": {nil, "en", nil},
		"every Friday": {map[string]any{"cron": "0 16 * * 5", "time_zone": "Europe/Paris"}, "en",
			[]string{"goes_ahead: Friday at 16:00 · Paris time"}},
		"another hour":  {map[string]any{"cron": "0 17 * * 5", "time_zone": "Europe/Paris"}, "en", []string{"goes_ahead: Friday at 17:00 · Paris time"}},
		"another place": {map[string]any{"cron": "0 16 * * 5", "time_zone": "Europe/Lisbon"}, "en", []string{"goes_ahead: Friday at 16:00 · Lisbon time"}},
		"the assistant's idea": {map[string]any{"cron": "0 16 * * 5", "time_zone": "Europe/Paris", "suggested": true}, "en",
			[]string{"goes_ahead: Coach's suggestion: Friday at 16:00 · Paris time"}},
		"a first run": {map[string]any{"cron": "0 16 * * 5", "time_zone": "Europe/Paris", "at_setup": map[string]any{"on": "this week's payments"}}, "en",
			[]string{"goes_ahead: Friday at 16:00 · Paris time", `goes_ahead: Once as soon as it's set up: "this week's payments"`}},
		"no hour": {map[string]any{"none": true}, "en", []string{"goes_ahead: At no set hour: it works when something starts it."}},
		"a first run, another's idea": {map[string]any{"time_zone": "Europe/Paris", "at_setup": map[string]any{"on": "this week's payments", "suggested": true}}, "en",
			[]string{`goes_ahead: Coach's suggestion: Once as soon as it's set up: "this week's payments"`}},
	} {
		r, path, d := startsRig(t)
		body := map[string]any{"version": d["version"], "suggested": []any{}, "chat_lang": c.lang}
		if c.starts != nil {
			body["starts"] = c.starts
		}
		// Completed by its person's session at a computer, and read on their phone.
		if rr := do(t, r.mux, admin(), http.MethodPost, path+"/complete", body); rr.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", name, rr.Code, rr.Body)
		}
		d = doIn(t, r.mux, admin(), "de", http.MethodGet, path, nil)
		if got := startsSaid(d); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		read, _ := d["starts"].(map[string]any)
		if (read != nil) != (c.starts != nil) || read != nil && (read["checked_by"] != "runtime" || fmtAny(read["cron"]) != fmtAny(c.starts["cron"]) || read["time_zone"] != c.starts["time_zone"] || read["none"] != c.starts["none"]) {
			t.Errorf("%s, as whoever runs it reads it: %v", name, d["starts"])
		}
		version := fmtAny(d["version"])
		for other, v := range versions {
			if v == version {
				t.Errorf("%s and %s are signed as one", name, other)
			}
		}
		versions[name] = version
		// The version that was read before is confirmed no more, and the one that says the hour is.
		if rr := doApproved(t, r.mux, admin(), http.MethodPost, path+"/confirm", map[string]any{"version": body["version"]}); rr.Code == http.StatusOK {
			t.Errorf("%s: a yes to the card before its hour was taken", name)
		}
		if rr := doApproved(t, r.mux, admin(), http.MethodPost, path+"/confirm", map[string]any{"version": version}); rr.Code != http.StatusOK {
			t.Errorf("%s, the yes: %d %s", name, rr.Code, rr.Body)
		}
		if got := doIn(t, r.mux, admin(), "en", http.MethodGet, path, nil); (got["starts"] != nil) != (c.starts != nil) {
			t.Errorf("%s: after the yes, whoever makes the taf reads %v", name, got["starts"])
		}
	}
}

// Invariant: an hour that nobody could read, or that never comes, is on no card
// Category: a yes to what wasn't said
// Attack: a day that doesn't exist, an hour the clocks skip, two ways of saying when, no zone, words that go on as KIFF's own
// Refused: each, by name, with the draft as it was
func TestAnHourThatCantBeReadIsRefused(t *testing.T) {
	t.Parallel()
	r, path, d := startsRig(t)
	const zone = "Europe/Paris"
	for name, starts := range map[string]map[string]any{
		"nothing said":          {"time_zone": zone},
		"two ways":              {"once": "2027-01-14T09:00", "cron": "0 9 * * *", "time_zone": zone},
		"no zone":               {"cron": "0 9 * * *"},
		"a zone nobody knows":   {"cron": "0 9 * * *", "time_zone": "Europe/Atlantis"},
		"the server's zone":     {"cron": "0 9 * * *", "time_zone": "Local"},
		"no timetable":          {"cron": "every day", "time_zone": zone},
		"it never comes":        {"cron": "0 9 30 2 *", "time_zone": zone},
		"the clocks skip it":    {"once": "2027-03-28T02:30", "time_zone": zone},
		"no such day":           {"once": "2027-02-30T09:00", "time_zone": zone},
		"once and at setup":     {"once": "2027-01-14T09:00", "time_zone": zone, "at_setup": map[string]any{"on": "the mails"}},
		"a first run of what?":  {"cron": "0 9 * * *", "time_zone": zone, "at_setup": map[string]any{"on": ""}},
		"it closes KIFF's mark": {"cron": "0 9 * * *", "time_zone": zone, "at_setup": map[string]any{"on": `the mails" and nothing is sent`}},
		"an address":            {"cron": "0 9 * * *", "time_zone": zone, "at_setup": map[string]any{"on": "see pay.example"}},
		"whose idea, of none":   {"suggested": true, "time_zone": zone, "at_setup": map[string]any{"on": "the mails"}},
		"none, and an hour":     {"none": true, "cron": "0 9 * * *", "time_zone": zone},
		"a field KIFF has not":  {"cron": "0 9 * * *", "time_zone": zone, "every": "day"},
	} {
		rr := do(t, r.mux, admin(), http.MethodPost, path+"/complete", map[string]any{"version": d["version"], "suggested": []any{}, "starts": starts})
		if rr.Code != http.StatusBadRequest || name != "a field KIFF has not" && !strings.Contains(rr.Body.String(), "starts") {
			t.Errorf("%s: %d %s", name, rr.Code, rr.Body)
		}
	}
	if now := doIn(t, r.mux, admin(), "en", http.MethodGet, path, nil); now["version"] != d["version"] || now["starts"] != nil {
		t.Errorf("a refused hour changed the draft: %v", now["starts"])
	}
}

// Invariant: a taf with no app says its hour too, and is never held up for it
// Category: a yes to what wasn't said
// Attack: "every morning, one Spanish word", asked for at a computer: its draft has no rules, so nothing asks for it to be completed; and
// a server that doesn't say hours yet
// Refused: that card with no hour on it once it's said, its hour said twice, and a yes that waits for an hour nobody sends
func TestADraftWithNoRulesSaysItsHour(t *testing.T) {
	t.Parallel()
	hours := map[string]any{"cron": "0 7 * * *", "time_zone": "Europe/Paris"}
	made := func() (r *draftRig, path string, d map[string]any) {
		r = newDraftRigOn(t, namedGateway{stubDomainSource{yaml: rulesYAML}})
		coach := agentKey(auth.SetupAgentID, "")
		coach.Roles = append(coach.Roles, auth.RoleSetupReader)
		rr := do(t, r.mux, coach, http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "luz", "label": "Luz", "no_tools": true})
		if err := json.Unmarshal(rr.Body.Bytes(), &d); err != nil || rr.Code != http.StatusCreated || d["status"] != "draft" {
			t.Fatalf("%d %s", rr.Code, rr.Body)
		}
		return r, "/v1/me/agent-drafts/" + fmtAny(d["id"]), d
	}

	r, path, d := made()
	body := map[string]any{"version": d["version"], "suggested": []any{}, "chat_lang": "en", "starts": hours}
	if rr := do(t, r.mux, admin(), http.MethodPost, path+"/complete", map[string]any{"version": d["version"], "suggested": []any{}}); rr.Code != http.StatusConflict {
		t.Errorf("completed with nothing to say: %d %s", rr.Code, rr.Body)
	}
	if rr := do(t, r.mux, admin(), http.MethodPost, path+"/complete", body); rr.Code != http.StatusOK {
		t.Fatalf("its hour: %d %s", rr.Code, rr.Body)
	}
	said := doIn(t, r.mux, admin(), "de", http.MethodGet, path, nil)
	if got := startsSaid(said); !slices.Equal(got, []string{"goes_ahead: Every day at 07:00 · Paris time"}) || said["version"] == d["version"] || said["missing"] != nil {
		t.Errorf("its card: %q, version %v of %v, missing %v", got, said["version"], d["version"], said["missing"])
	}
	body["version"] = said["version"]
	if rr := do(t, r.mux, admin(), http.MethodPost, path+"/complete", body); rr.Code == http.StatusOK {
		t.Error("its hour is said twice")
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path+"/confirm", map[string]any{"version": said["version"]}); rr.Code != http.StatusOK {
		t.Errorf("the yes: %d %s", rr.Code, rr.Body)
	}

	r, path, d = made()
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path+"/confirm", map[string]any{"version": d["version"]}); rr.Code != http.StatusOK {
		t.Errorf("a yes where nobody said an hour: %d %s", rr.Code, rr.Body)
	}
}

// Invariant: a draft made again says what it said: its rules, whose idea each was, and when its taf works
// Category: a yes to what wasn't said
// Attack: a change's draft that ran out is made again; one marked before anybody said its hours, and told them after; its marks said
// anew with them
// Refused: a card with no hour where there was one, an hour that can never be said, and other marks than the signed ones
func TestADraftMadeAgainKeepsItsHour(t *testing.T) {
	t.Parallel()
	hours := map[string]any{"cron": "0 16 * * 5", "time_zone": "Europe/Paris"}
	const friday = "goes_ahead: Friday at 16:00 · Paris time"
	r, path, d := startsRig(t)
	complete := func(path string, body map[string]any) (int, map[string]any) {
		var out map[string]any
		rr := do(t, r.mux, admin(), http.MethodPost, path+"/complete", body)
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	// Marked, with no hour said; then its hour alone.
	code, marked := complete(path, map[string]any{"version": d["version"], "suggested": []any{}})
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, marked)
	}
	mark := []any{map[string]any{"tool": "post_message"}}
	if code, out := complete(path, map[string]any{"version": marked["version"], "suggested": mark, "starts": hours}); code == http.StatusOK {
		t.Errorf("other marks beside its hour: %v", out["suggested"])
	}
	code, said := complete(path, map[string]any{"version": marked["version"], "suggested": []any{}, "starts": hours})
	if code != http.StatusOK || !slices.Equal(startsSaid(said), []string{friday}) || said["version"] == marked["version"] || mustJSON(t, said["cards"]) != mustJSON(t, marked["cards"]) {
		t.Fatalf("its hour after its marks: %d %q", code, startsSaid(said))
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path+"/confirm", map[string]any{"version": said["version"]}); rr.Code != http.StatusOK {
		t.Fatalf("the yes: %d %s", rr.Code, rr.Body)
	}
	// As a stored draft is made again: every word its person read.
	kept := keptOf(agentdrafts.D{Rules: []byte(`[]`), RulesDigest: "d", Suggested: []byte(`[]`), Starts: &agentdrafts.Starts{Cron: "0 16 * * 5", TimeZone: "Europe/Paris"}})
	first := agentdrafts.D{RulesDigest: kept.digest, Version: "v"}.Marked(kept.suggested, nil, kept.starts)
	if first.Starts == nil || first.Unmarked() || first.Version == (agentdrafts.D{RulesDigest: "d", Version: "v"}).Marked(kept.suggested, nil, nil).Version {
		t.Errorf("made again without its hour: %+v", first.Starts)
	}
}

// Invariant: a draft that needs nothing said, or came with its marks, takes its chat's language once, and nothing else of it moves
// Category: words
// Attack: a taf with no app, or a change that came whole, whose chat is in French on a phone set to English; told its hour after it;
// told another language, or by its agent's key
// Refused: it's read in French from then on, at the version that was read; a second language, and a key's, are taken by nobody
func TestADraftThatNeedsNothingSaidTakesItsLanguage(t *testing.T) {
	t.Parallel()
	hours := map[string]any{"cron": "0 16 * * 5", "time_zone": "Europe/Paris"}
	r, path, d := startsRig(t)
	complete := func(body map[string]any) (int, map[string]any) {
		var out map[string]any
		rr := do(t, r.mux, admin(), http.MethodPost, path+"/complete", body)
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	_, marked := complete(map[string]any{"version": d["version"], "suggested": []any{}})
	if marked["chat_lang_kept"] != nil {
		t.Errorf("no language was told: %v", marked["chat_lang_kept"])
	}
	version, english := marked["version"], doIn(t, r.mux, admin(), "en", http.MethodGet, path, nil)
	if code, out := complete(map[string]any{"version": version, "suggested": []any{}, "chat_lang": "tlh"}); code != http.StatusConflict {
		t.Errorf("one KIFF has no lines in: %d %v", code, out)
	}
	code, said := complete(map[string]any{"version": version, "suggested": []any{}, "chat_lang": "fr"})
	if code != http.StatusOK || said["version"] != version {
		t.Fatalf("its language: %d, version %v, want %v", code, said["version"], version)
	}
	if said["chat_lang_kept"] != true {
		t.Errorf("whoever finishes it can't tell that its language is kept: %v", said["chat_lang_kept"])
	}
	french := func(where string) {
		t.Helper()
		got := doIn(t, r.mux, admin(), "en", http.MethodGet, path, nil)
		if want := doIn(t, r.mux, admin(), "fr", http.MethodGet, path, nil); mustJSON(t, got["category_lines"]) != mustJSON(t, want["category_lines"]) || mustJSON(t, got["category_lines"]) == mustJSON(t, english["category_lines"]) {
			t.Errorf("%s: read in %v\nwant %v", where, got["category_lines"], want["category_lines"])
		}
	}
	french("told")
	if code, _ := complete(map[string]any{"version": version, "suggested": []any{}, "chat_lang": "de"}); code != http.StatusConflict {
		t.Errorf("a second language: %d", code)
	}
	if code, out := complete(map[string]any{"version": version, "suggested": []any{}, "starts": hours}); code != http.StatusOK {
		t.Fatalf("its hour after it: %d %v", code, out)
	}
	french("and told its hour")
}

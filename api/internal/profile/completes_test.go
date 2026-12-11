package profile

import (
	"strings"
	"testing"
)

// waitsProfile is the Eval's waits case's profile (kiff/agents eval/cases
// WaitsProfile), the shape planque reads: a write whose outcome comes later,
// as the app's event.
const waitsProfile = `{"v":"kiff.profile.v1","vendor":"Eval desk","transport":"rest","pin":{"kind":"none"},"source":"drafted","test_proven":false,` +
	`"operations":[{"tool":"t1234_fetch_ticket","title":"Read one ticket","kind":"read"},` +
	`{"tool":"t1234_reply_later","title":"Reply to a ticket's requester","kind":"write","effect":"sends","shape":"single",` +
	`"resource":{"arg":"ticket","noun":"ticket","outside":true},"required_arguments":["ticket","body"],` +
	`"completes":{"event":"EVALDESK_REPLY_DELIVERED","key":"delivery","event_key":"delivery","timeout_s":60,` +
	`"words":"The desk says when the reply was delivered; the taf waits for that."}}]}`

// A write whose outcome comes later parses, and its words say the taf waits
// for it, in KIFF's own words, never the profile's.
func TestAWriteThatCompletesLaterIsWordedAsAWait(t *testing.T) {
	p, err := Parse([]byte(waitsProfile))
	if err != nil {
		t.Fatal(err)
	}
	c := p.Operations[1].Completes
	// Words of 160 characters, the most, parse too.
	long := strings.Replace(waitsProfile, "The desk says when the reply was delivered; the taf waits for that.", strings.Repeat("w", 160), 1)
	if _, err := Parse([]byte(long)); err != nil {
		t.Fatalf("160 characters of words: %v", err)
	}
	if c == nil || c.Event != "EVALDESK_REPLY_DELIVERED" || c.Key != "delivery" || c.EventKey != "delivery" || c.TimeoutS != 60 {
		t.Fatalf("completes %+v", c)
	}
	var got []string
	for _, l := range Render(p).Lines {
		got = append(got, l.Text)
	}
	all := strings.Join(got, "\n")
	if !strings.Contains(all, "Reply to a ticket's requester: its outcome comes later from Eval desk, and the taf waits for it.") {
		t.Fatalf("no wait line in:\n%s", all)
	}
	if strings.Contains(all, "The desk says when") {
		t.Fatalf("the profile's own words reached KIFF's:\n%s", all)
	}
	for _, lang := range []string{"fr", "ja", "ar"} {
		w, ok := RenderVersion(p, WordsVersion, lang)
		if !ok || len(w.Lines) != len(got) {
			t.Fatalf("%s: %v, %d lines, want %d", lang, ok, len(w.Lines), len(got))
		}
	}
}

// Each malformed completes is refused, as planque refuses it.
func TestAMalformedCompletesIsRefused(t *testing.T) {
	for name, c := range map[string]struct{ from, to, says string }{
		"on a read":           {`"title":"Read one ticket","kind":"read"}`, `"title":"Read one ticket","kind":"read","completes":{"event":"E","key":"k","event_key":"k","timeout_s":60,"words":"w"}}`, "a read never completes later"},
		"no event":            {`"event":"EVALDESK_REPLY_DELIVERED"`, `"event":""`, "completes.event"},
		"an event with space": {`"event":"EVALDESK_REPLY_DELIVERED"`, `"event":"REPLY DELIVERED"`, "completes.event"},
		"a key not a path":    {`"key":"delivery"`, `"key":"$.delivery"`, "completes.key"},
		"an event_key":        {`"event_key":"delivery"`, `"event_key":"a..b"`, "completes.event_key"},
		"under a minute":      {`"timeout_s":60`, `"timeout_s":59`, "completes.timeout_s"},
		"over three days":     {`"timeout_s":60`, `"timeout_s":259201`, "completes.timeout_s"},
		"no words":            {`"words":"The desk says when the reply was delivered; the taf waits for that."`, `"words":" "`, "completes.words"},
		"two lines of words":  {`"words":"The desk says when the reply was delivered; the taf waits for that."`, `"words":"one\ntwo"`, "completes.words"},
		"hidden words":        {`"words":"The desk says when the reply was delivered; the taf waits for that."`, `"words":"wait\u202eok"`, "completes.words"},
		"an unknown key":      {`"timeout_s":60,`, `"timeout_s":60,"retries":3,`, "unknown field"},
		"161 characters":      {`"words":"The desk says when the reply was delivered; the taf waits for that."`, `"words":"` + strings.Repeat("w", 161) + `"`, "completes.words"},
	} {
		raw := strings.Replace(waitsProfile, c.from, c.to, 1)
		if raw == waitsProfile {
			t.Fatalf("%s: the case changed nothing", name)
		}
		if _, err := Parse([]byte(raw)); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want %q", name, err, c.says)
		}
	}
}

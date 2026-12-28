package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Invariant: a mail that its person's approval holds to one address goes by itself within their count, and asks past it; any other asks each time
// Category: authority
// Attack: the approval isn't given yet, or names somebody else, or nobody; the taf sets who gets it; the same tool is reached by a verified call, where nobody relays it
// Refused: each is held for its person whatever the count has left, and reaches no tool
func TestAMailToOneSignedAddressGoesWithinItsCount(t *testing.T) {
	const words = `"subject":{"type":"string"},"body":{"type":"string"}`
	const me = "me@shop.example"
	rig := newCallRig(t, 2, func(l look, tool, grant map[string]any) {
		tool["read_only"], grant["opens"] = false, []map[string]any{{"class": "irreversible"}}
		if l.action != "mail_any" {
			tool["reaches_only"] = []string{me}
		}
	}, look{"OUTLOOK_SEND_EMAIL", "mail_me", words}, look{"OUTLOOK_SEND_EMAIL", "mail_other", words}, look{"OUTLOOK_SEND_EMAIL", "mail_unsaid", words}, look{"GMAIL_SEND_EMAIL", "mail_any", words + `,"to":{"type":"string"}`})
	mail := func(name string, to ...string) (bool, string) {
		args := map[string]any{"subject": "This week's new contacts", "body": "Two."}
		if len(to) > 0 {
			args["to"] = to[0]
		}
		return rig.call(name, args)
	}
	held := func(when, name string, to ...string) {
		t.Helper()
		if sent, answer := mail(name, to...); sent || !strings.Contains(answer, `"state":"held"`) {
			t.Errorf("%s, %s should wait: %v %s", when, name, sent, answer)
		}
	}
	held("before the yes", "mail_me")

	ctx := context.Background()
	db, err := pgx.Connect(ctx, rig.dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	op := func(name string, only ...string) map[string]any {
		at := map[string]any{"arg": "subject", "noun": "message", "outside": true}
		if len(only) > 0 {
			at["only"] = only
		}
		return map[string]any{"tool": name, "title": "Send an email", "kind": "write", "effect": "sends", "shape": "single", "resource": at}
	}
	profile, _ := json.Marshal(map[string]any{"v": "kiff.profile.v1", "vendor": "Outlook", "transport": "mcp", "source": "drafted", "operations": []map[string]any{
		op("mail_me", me), op("mail_me_verify", me), op("mail_other", "eve@else.example"), op("mail_unsaid"), op("mail_any")}})
	if _, err := db.Exec(ctx, `INSERT INTO gateway.profiles (tenant_id, revision, profile, profile_sha256, words_sha256, device_id, signed_at, created_by)
		SELECT $1, coalesce(max(revision), 0) + 1, $2, 'p', 'w', 'd', now(), 'owner' FROM gateway.profiles WHERE tenant_id = $1`, rig.tenant, profile); err != nil {
		t.Fatalf("the connection's yes: %v", err)
	}
	if tag, err := db.Exec(ctx, `UPDATE gateway.tools SET profile_revision = (SELECT max(revision) FROM gateway.profiles WHERE tenant_id = $1)
		WHERE tenant_id = $1 AND name IN ('mail_me', 'mail_me_verify', 'mail_other', 'mail_unsaid', 'mail_any')`, rig.tenant); err != nil || tag.RowsAffected() != 5 {
		t.Fatalf("put it in force: %v %v", tag, err)
	}
	held("a verified call", "mail_me_verify")
	held("approved for somebody else", "mail_other")
	held("approved as one that reaches anybody", "mail_unsaid")
	held("who gets it is the taf's", "mail_any", me)
	if rig.onGrant() != 0 || rig.onRelay() != 0 {
		t.Fatalf("a mail that waits reached its tool: grant %d, relay %d", rig.onGrant(), rig.onRelay())
	}
	for i := range 2 {
		if sent, answer := mail("mail_me"); !sent {
			t.Errorf("mail %d of 2: %s", i+1, answer)
		}
	}
	// As a taf sends it: with KIFF's own operation id.
	if sent, answer := rig.call("mail_me", map[string]any{"subject": "This week's new contacts", "body": "Two.", "kiff_operation_id": "op-the-weeks-mail"}); sent || !strings.Contains(answer, `"state":"held"`) {
		t.Errorf("past the count, mail_me should wait: %v %s", sent, answer)
	}
	// The held mail names who gets it, though the call names nobody; one that isn't held to them is drawn as before, with no reader.
	_, out := call(t, http.MethodGet, rig.api+"/v1/me/card-exceptions?status=held", rig.owner, nil)
	waits, _ := out["exceptions"].([]any)
	named := 0
	for _, w := range waits {
		e, _ := w.(map[string]any)
		m, _ := e["mail"].(map[string]any)
		switch b, _ := json.Marshal(m["to"]); {
		case e["action"] == "mail_other" || e["action"] == "mail_unsaid" || e["action"] == "mail_me_verify":
			if m != nil {
				t.Errorf("%v is drawn as going to %s", e["action"], b)
			}
		case e["action"] == "mail_me" && m != nil:
			if named++; string(b) != `["`+me+`"]` || m["subject"] != "This week's new contacts" || m["body"] != "Two." {
				t.Errorf("the held mail: %v", m)
			}
		}
	}
	if named != 1 {
		t.Errorf("%d held mails name who gets them, want the one past the count: %v", named, out)
	}
	if rig.onGrant() != 2 || rig.onRelay() != 0 {
		t.Errorf("two went: grant %d, relay %d", rig.onGrant(), rig.onRelay())
	}
}

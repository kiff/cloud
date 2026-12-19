package components

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func renderShell(t *testing.T, ctx context.Context, activeTab string) string {
	t.Helper()
	var b bytes.Buffer
	if err := DashboardLayout("KIFF Cloud", activeTab, DashboardChrome{Email: "alex@example.org"}).Render(ctx, &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// Design book page 10: one nav tree. Its first child is the small screens' disclosure, naming the page you're on;
// every destination comes after it, in the same order, with aria-current on the page itself. No script opens it.
func TestTheNavOpensFromOneDisclosureNamingThePage(t *testing.T) {
	body := renderShell(t, context.Background(), "agents")
	nav := body[strings.Index(body, `<nav class="dash-sidebar"`):]
	nav = nav[:strings.Index(nav, "</nav>")]
	if !strings.HasPrefix(strings.TrimSpace(nav[strings.Index(nav, ">")+1:]), `<details class="dash-sections"><summary class="dash-sections-summary">Sections`) {
		t.Fatalf("the disclosure isn't the nav's first child:\n%.300s", nav)
	}
	if !strings.Contains(nav, `<span class="sr-only">, now: </span>Agents</summary>`) {
		t.Error("the disclosure doesn't name the page you're on")
	}
	for _, href := range []string{`href="/cards"`, `href="/agents"`, `href="/tools"`, `href="/connections"`, `href="/dashboard/keys"`, `href="/dashboard/settings"`, `href="https://kiff.dev/docs"`} {
		if !strings.Contains(nav, href) {
			t.Errorf("a destination is gone from the nav: %s", href)
		}
	}
	if strings.Count(nav, `aria-current="page"`) != 1 || !strings.Contains(nav, `href="/agents" aria-current="page"`) {
		t.Error("aria-current isn't on the page alone")
	}
	if strings.Contains(nav, "<script") {
		t.Error("the disclosure needs a script")
	}
}

// A personal account's page is named as its nav names it; a page the nav doesn't list reads as Dashboard.
func TestTheDisclosureUsesTheNavsOwnNames(t *testing.T) {
	personal := renderShell(t, WithAccountKind(context.Background(), "personal"), "agents")
	if !strings.Contains(personal, `, now: </span>My agents</summary>`) {
		t.Error("a personal account's page isn't named as its nav names it")
	}
	if !strings.Contains(renderShell(t, context.Background(), "nowhere"), `, now: </span>Dashboard</summary>`) {
		t.Error("an unlisted page isn't named Dashboard")
	}
}

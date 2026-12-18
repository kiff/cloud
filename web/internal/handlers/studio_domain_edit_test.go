package handlers_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// prodGuardianYAML is a valid, complete contract for a non-default
// domain, used to exercise the domain-aware Build: entering Build scoped
// to a selected domain edits THAT domain in place.
const prodGuardianYAML = `domain: prod-guardian
entity: Service
states: [HEALTHY, DEGRADED, INCIDENT]
events: [INCIDENT_DECLARED]
transitions:
  - on: RESTART_SERVICE
    from: INCIDENT
    to: HEALTHY
actions:
  - name: RESTART_SERVICE
    allowed_states: [DEGRADED, INCIDENT]
    required_parameters: [service]
    risk: high
    executor: cloud.proxy
`

// Build entered with ?domain=<slug> loads THAT domain's contract, scopes
// the sidebar to it, and wires the save form to target it in place —
// instead of the singular default draft.
func TestBuild_LoadsSelectedDomain(t *testing.T) {
	t.Parallel()
	api := &studioFakeAPI{domainYAML: map[string]string{"prod-guardian": prodGuardianYAML}}
	srv := api.start(t)
	mgr := newOnboardingTestSessionManager(t)
	cookie := issueOnboardingSession(t, mgr)
	gated := newStudioMux(t, srv, mgr)

	code, body := studioGet(t, gated, cookie, "/dashboard/build?domain=prod-guardian")
	if code != http.StatusOK {
		t.Fatalf("status %d; body=%s", code, body)
	}
	for _, want := range []string{
		`name="domain" value="prod-guardian"`,           // save targets this domain in place
		`href="/dashboard/govern?domain=prod-guardian"`, // sidebar scoped to it
		"RESTART_SERVICE",                               // the loaded contract, not the default draft
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("Build scoped to prod-guardian missing %q\n---\n%s", want, body)
		}
	}
	// It must not have fallen back to the singular default draft.
	if strings.Contains(body, "ISSUE_REFUND") {
		t.Fatalf("Build should edit prod-guardian, not the default refund draft\n---\n%s", body)
	}
}

// Saving from a domain-scoped Build saves that domain's new rules as the
// draft and lands on the sign page: nothing changes in force, through the
// per-domain update or the singular default activate, until the person
// signs.
func TestBuild_SavesToSelectedDomain(t *testing.T) {
	t.Parallel()
	api := &studioFakeAPI{domainYAML: map[string]string{"prod-guardian": prodGuardianYAML}}
	srv := api.start(t)
	mgr := newOnboardingTestSessionManager(t)
	cookie := issueOnboardingSession(t, mgr)
	gated := newStudioMux(t, srv, mgr)

	edited := strings.Replace(prodGuardianYAML, "risk: high", "risk: medium", 1)
	rec := studioPost(t, gated, cookie, "/dashboard/build/activate-yaml", url.Values{
		"yaml":   {edited},
		"domain": {"prod-guardian"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("save: status %d, want 303; body=%s", rec.Code, rec.Body.String())
	}
	if loc := rec.Header().Get("Location"); loc != "/dashboard/domain-draft?back=%2Fdashboard%2Fbuild%3Fdomain%3Dprod-guardian" {
		t.Errorf("save redirect = %q, want the sign page", loc)
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	for _, o := range api.observed {
		if o == "PUT /v1/me/domains/prod-guardian" || o == "PUT /v1/me/domain" {
			t.Errorf("a save that changes rules in force with no signature: %s", o)
		}
	}
	if !strings.Contains(api.draftYAML, "risk: medium") || strings.Contains(api.domainYAML["prod-guardian"], "risk: medium") {
		t.Errorf("the edit isn't the draft to sign, or changed the domain in force")
	}
}

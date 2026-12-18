package apiclient_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/web/internal/apiclient"
)

// TestGetDraftBearer_HappyPath confirms the success envelope
// shape: yaml + parsed (when valid) + updated_at, no issues.
func TestGetDraftBearer_HappyPath(t *testing.T) {
	t.Parallel()
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /v1/me/domain/draft": func(w http.ResponseWriter, r *http.Request) {
			if got := r.Header.Get("Authorization"); got != "Bearer abc" {
				t.Errorf("Authorization = %q, want Bearer abc", got)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"yaml":       "domain: refund-flow\nentity: Order\n",
				"updated_at": int64(1716927000),
				"parsed": map[string]any{
					"domain": "refund-flow",
					"entity": "Order",
				},
			})
		},
	})
	c := newSessionClient(t, srv)
	got, err := c.GetDraftBearer(context.Background(), "abc")
	if err != nil {
		t.Fatalf("GetDraftBearer: %v", err)
	}
	if !strings.Contains(got.YAML, "refund-flow") {
		t.Errorf("YAML missing domain: %q", got.YAML)
	}
	if got.UpdatedAt != 1716927000 {
		t.Errorf("UpdatedAt = %d, want 1716927000", got.UpdatedAt)
	}
	if got.Parsed == nil || got.Parsed.Domain != "refund-flow" {
		t.Errorf("parsed.domain mismatch: %#v", got.Parsed)
	}
}

// TestGetDraftBearer_404MapsToErrDraftNotFound confirms the
// no-draft path uses the package's distinct sentinel rather than
// the legacy ErrReceiptNotFound.
func TestGetDraftBearer_404MapsToErrDraftNotFound(t *testing.T) {
	t.Parallel()
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /v1/me/domain/draft": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		},
	})
	c := newSessionClient(t, srv)
	_, err := c.GetDraftBearer(context.Background(), "abc")
	if !errors.Is(err, apiclient.ErrDraftNotFound) {
		t.Fatalf("got %v, want ErrDraftNotFound", err)
	}
}

// TestPutDraftBearer_HappyPath confirms the YAML body forwards
// verbatim and the response Parsed shape lands.
func TestPutDraftBearer_HappyPath(t *testing.T) {
	t.Parallel()
	var captured string
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"PUT /v1/me/domain/draft": func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			captured = string(b)
			if got := r.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/x-yaml") {
				t.Errorf("Content-Type = %q, want application/x-yaml", got)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"yaml":       captured,
				"updated_at": int64(1716928000),
				"parsed":     map[string]any{"domain": "refund-flow"},
			})
		},
	})
	c := newSessionClient(t, srv)
	yaml := []byte("domain: refund-flow\nentity: Order\n")
	got, err := c.PutDraftBearer(context.Background(), "abc", yaml)
	if err != nil {
		t.Fatalf("PutDraftBearer: %v", err)
	}
	if captured != string(yaml) {
		t.Errorf("captured body = %q, want %q", captured, yaml)
	}
	if got.UpdatedAt != 1716928000 {
		t.Errorf("UpdatedAt = %d, want 1716928000", got.UpdatedAt)
	}
}

// TestPutDraftBearer_ValidationIssuesPropagate confirms the
// auto-save promise: an invalid YAML still gets a 200 with
// Issues populated; the editor can render them inline.
func TestPutDraftBearer_ValidationIssuesPropagate(t *testing.T) {
	t.Parallel()
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"PUT /v1/me/domain/draft": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"yaml":       "broken: yaml\n",
				"updated_at": int64(1716928100),
				"issues": []map[string]any{
					{"path": "actions[0]", "message": "executor key is required"},
				},
			})
		},
	})
	c := newSessionClient(t, srv)
	got, err := c.PutDraftBearer(context.Background(), "abc", []byte("broken: yaml\n"))
	if err != nil {
		t.Fatalf("PutDraftBearer: %v", err)
	}
	if got.Parsed != nil {
		t.Errorf("invalid YAML should not produce a parsed summary")
	}
	if len(got.Issues) != 1 || got.Issues[0].Path != "actions[0]" {
		t.Errorf("issues mismatch: %#v", got.Issues)
	}
}

// TestDeleteDraftBearer_204IsClean confirms idempotent delete.
func TestDeleteDraftBearer_204IsClean(t *testing.T) {
	t.Parallel()
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"DELETE /v1/me/domain/draft": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		},
	})
	c := newSessionClient(t, srv)
	if err := c.DeleteDraftBearer(context.Background(), "abc"); err != nil {
		t.Fatalf("DeleteDraftBearer: %v", err)
	}
}

// TestDeleteDraftBearer_404IsAlsoCleanIdempotent confirms the
// no-draft path doesn't bubble an error to the caller — DELETE
// is idempotent at the API.
func TestDeleteDraftBearer_404IsAlsoCleanIdempotent(t *testing.T) {
	t.Parallel()
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"DELETE /v1/me/domain/draft": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		},
	})
	c := newSessionClient(t, srv)
	if err := c.DeleteDraftBearer(context.Background(), "abc"); err != nil {
		t.Fatalf("DeleteDraftBearer should be idempotent on 404: %v", err)
	}
}

// TestActivateDraftBearer_HappyPath returns the active domain
// summary on success.
func TestActivateDraftBearer_HappyPath(t *testing.T) {
	t.Parallel()
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"POST /v1/me/domain/draft/activate": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"domain":  "refund-flow",
				"entity":  "Order",
				"version": 7,
				"events":  []string{"X"},
				"states":  []string{"S"},
			})
		},
	})
	c := newSessionClient(t, srv)
	got, err := c.ActivateDraftBearer(context.Background(), "abc", strings.Repeat("a", 64))
	if err != nil {
		t.Fatalf("ActivateDraftBearer: %v", err)
	}
	if got.Domain != "refund-flow" {
		t.Errorf("Domain = %q, want refund-flow", got.Domain)
	}
	if got.Version != 7 {
		t.Errorf("Version = %d, want 7", got.Version)
	}
}

// TestActivateDraftBearer_422ReturnsValidationError confirms
// the api's validation-failure path returns a typed error
// carrying the issue list.
func TestActivateDraftBearer_422ReturnsValidationError(t *testing.T) {
	t.Parallel()
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"POST /v1/me/domain/draft/activate": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "draft fails validation; cannot activate",
				"issues": []map[string]any{
					{"path": "actions[0]", "message": "executor key is required"},
				},
			})
		},
	})
	c := newSessionClient(t, srv)
	_, err := c.ActivateDraftBearer(context.Background(), "abc", strings.Repeat("a", 64))
	var verr *apiclient.DomainValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("expected *DomainValidationError, got %T: %v", err, err)
	}
	if len(verr.Issues) != 1 || verr.Issues[0].Path != "actions[0]" {
		t.Errorf("issues mismatch: %#v", verr.Issues)
	}
}

// TestActivateDraftBearer_404ReturnsErrDraftNotFound covers the
// "no draft exists, can't activate" path.
func TestActivateDraftBearer_404ReturnsErrDraftNotFound(t *testing.T) {
	t.Parallel()
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"POST /v1/me/domain/draft/activate": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		},
	})
	c := newSessionClient(t, srv)
	_, err := c.ActivateDraftBearer(context.Background(), "abc", strings.Repeat("a", 64))
	if !errors.Is(err, apiclient.ErrDraftNotFound) {
		t.Fatalf("got %v, want ErrDraftNotFound", err)
	}
}

// Invariant: the dashboard activates only the draft the person read, by its digest
// Category: consent
// Attack: the web client activates with no digest (refused since the api requires one) or with bytes changed since the person read them
// Refused: the request carries {"digest": <the read draft's digest>}; a 409 is ErrDraftChanged; no digest is refused before any request
func TestActivateDraftBearer_SendsTheDigestRead(t *testing.T) {
	t.Parallel()
	digest := strings.Repeat("b", 64)
	var got string
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"POST /v1/me/domain/draft/activate": func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Digest string `json:"digest"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			got = body.Digest
			if body.Digest != digest {
				w.WriteHeader(http.StatusConflict)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"domain": "refund-flow", "version": 1})
		},
	})
	c := newSessionClient(t, srv)
	if _, err := c.ActivateDraftBearer(context.Background(), "abc", digest); err != nil || got != digest {
		t.Fatalf("activate sent %q: %v", got, err)
	}
	if _, err := c.ActivateDraftBearer(context.Background(), "abc", strings.Repeat("c", 64)); !errors.Is(err, apiclient.ErrDraftChanged) {
		t.Fatalf("a changed draft: %v, want ErrDraftChanged", err)
	}
	got = ""
	if _, err := c.ActivateDraftBearer(context.Background(), "abc", ""); err == nil || got != "" {
		t.Fatalf("no digest: %v, sent %q", err, got)
	}
}

func TestGetDraftBearer_CarriesTheLinesToSign(t *testing.T) {
	t.Parallel()
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /v1/me/domain/draft": func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"yaml": "domain: x", "digest": strings.Repeat("d", 64), "prepared_by": "person", "lines": []string{"You wrote these rules."}, "lines_error": ""})
		},
	})
	d, err := newSessionClient(t, srv).GetDraftBearer(context.Background(), "abc")
	if err != nil || d.Digest != strings.Repeat("d", 64) || len(d.Lines) != 1 || d.PreparedBy != "person" {
		t.Fatalf("draft read: %+v, %v", d, err)
	}
}

// Invariant: a 403 on creating a domain is worded as the plan only when KIFF says it's the plan
// Category: words
// Attack: a viewer whose role can't author domains submits the create form and reads that the plan's domain limit is reached, so they buy an upgrade that changes nothing
// Refused: 403 with code domain_limit_reached is ErrDomainLimitReached; any other 403 (the role's) is ErrDomainManageForbidden, on both create routes
func TestACreate403IsThePlanOnlyByItsCode(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		body string
		want error
	}{
		"the plan's cap": {`{"code":"domain_limit_reached","error":"domain limit reached for this plan","max_domains":1,"count":1}`, apiclient.ErrDomainLimitReached},
		"the role":       {`{"code":"domain_manage_forbidden","error":"authoring a domain requires an admin or editor"}`, apiclient.ErrDomainManageForbidden},
		"no code":        {`{"error":"forbidden"}`, apiclient.ErrDomainManageForbidden},
	} {
		srv := fakeAPI(t, map[string]http.HandlerFunc{
			"POST /v1/me/domains": func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(c.body))
			},
		})
		cl := newSessionClient(t, srv)
		if _, err := cl.CreateDomainBearer(context.Background(), "abc", []byte("domain: x")); !errors.Is(err, c.want) {
			t.Errorf("%s, YAML create: %v, want %v", name, err, c.want)
		}
	}
}

// Saving or signing a draft is refused for the plan's cap or for the
// person's role, each by its code, so the page says which.
func TestADraft403IsReadByItsCode(t *testing.T) {
	t.Parallel()
	for code, want := range map[string]error{"domain_limit_reached": apiclient.ErrDomainLimitReached, "domain_manage_forbidden": apiclient.ErrDomainManageForbidden, "": apiclient.ErrDomainManageForbidden} {
		body := map[string]any{"error": "refused", "code": code}
		srv := fakeAPI(t, map[string]http.HandlerFunc{
			"PUT /v1/me/domain/draft": func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(body)
			},
			"POST /v1/me/domain/draft/activate": func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(body)
			},
		})
		c := newSessionClient(t, srv)
		if _, err := c.PutDraftBearer(context.Background(), "abc", []byte("domain: x")); !errors.Is(err, want) {
			t.Errorf("save, code %q: %v, want %v", code, err, want)
		}
		if _, err := c.ActivateDraftBearer(context.Background(), "abc", strings.Repeat("a", 64)); !errors.Is(err, want) {
			t.Errorf("sign, code %q: %v, want %v", code, err, want)
		}
		if _, err := c.PutTemplateDraftBearer(context.Background(), "abc", "card-refund"); !errors.Is(err, want) {
			t.Errorf("save a template, code %q: %v, want %v", code, err, want)
		}
	}
}

// A template draft is saved by its slug alone: no body, the slug in the
// query, and a 409 is the account's unknown currency.
func TestATemplateDraftIsSavedByItsSlugAlone(t *testing.T) {
	t.Parallel()
	var got string
	var body []byte
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"PUT /v1/me/domain/draft": func(w http.ResponseWriter, r *http.Request) {
			got = r.URL.RawQuery
			body, _ = io.ReadAll(r.Body)
			if r.URL.Query().Get("template") == "unknown-unit" {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"account_unit_unknown"}`))
				return
			}
			_, _ = w.Write([]byte(`{"parsed":{"domain":"card-refund"}}`))
		},
	})
	c := newSessionClient(t, srv)
	d, err := c.PutTemplateDraftBearer(context.Background(), "abc", "card-refund")
	if err != nil || d.Parsed == nil || d.Parsed.Domain != "card-refund" || got != "template=card-refund" || len(body) != 0 {
		t.Errorf("saved %v %v, query %q, body %q", d, err, got, body)
	}
	if _, err := c.PutTemplateDraftBearer(context.Background(), "abc", "unknown-unit"); !errors.Is(err, apiclient.ErrAccountUnitUnknown) {
		t.Errorf("409: %v", err)
	}
}

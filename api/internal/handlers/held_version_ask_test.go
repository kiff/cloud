package handlers

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/asks"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/membership"
)

// Invariant: a computer's ask for a held version is answered by the one yes that confirms the version's Card, and by no other
// Category: authority
// Attack: a confirm that names the ask answers another held version, answers none, comes from another phone, or arrives after the computer cancelled, and the computer is told its version was approved
// Refused: the ask is done only when its own phone's confirm approved the very hold it names; a cancelled one confirms nothing
func TestAHeldVersionsAskIsAnsweredByItsCardsOneYes(t *testing.T) {
	t.Parallel()
	store := asks.NewMemoryStore()
	r := newDraftRigOn(t, stubDomainSource{yaml: refundCentsYAML}, WithMandatesAsks(asks.Closer{Store: store}))
	r.startRae()
	// late runs once the policy has looked at the ask, before the confirm is handled.
	var late func()
	policed := auth.DefaultRoutePolicy().WithAsks(lookedAt{asks.Closer{Store: store}, func() {
		if late != nil {
			late()
		}
	}}).WithClock(func() time.Time { return r.now }).Wrap(r.mux)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	phone := auth.Identity{Subject: "alice", Tenant: "t1", Method: auth.MethodSession, MemberRole: membership.RoleAdmin,
		Roles: membership.IdentityRoles(membership.RoleAdmin), DeviceKey: der, DeviceSessionID: "sess-phone", DeviceID: "dev_phone",
		DeviceName: "Pixel", ApprovalKey: der}
	other := phone
	other.DeviceID, other.DeviceSessionID = "dev_other", "sess-other"
	if err := r.store.Issue(t.Context(), mandate.Mandate{ID: "coach-version-install", TenantID: "t1", Subject: "coach", OnExceed: mandate.OnExceedOwner,
		Grants:     []mandate.Grant{{Action: installAction}},
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 0, Window: mandate.WindowCalendarDay}}}, "alice"); err != nil {
		t.Fatal(err)
	}
	held := func(proposal string) mandate.Exception {
		t.Helper()
		d, err := mandate.NewAuthorizer(r.store, nil, func() time.Time { return r.now }).Authorize(t.Context(), "t1", proposal, mandate.Request{Subject: "coach", Action: installAction})
		if err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
			t.Fatalf("hold: %+v %v", d, err)
		}
		e, err := r.store.Exception(t.Context(), "t1", d.ExceptionID)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	max := 30000
	for name, c := range map[string]struct {
		as        auth.Identity
		names     func(asked, another mandate.Exception) any // the hold the confirm names
		cancelled string                                     // when the computer cancels: "before" the request, "between" the policy's look and the confirm
		version   string                                     // the draft's version the confirm names; "" for its own
		code      int
		says      string
		ask       string
		approved  bool
	}{
		"its own hold":        {phone, func(a, _ mandate.Exception) any { return a }, "", "", http.StatusOK, asks.ClosedDone, asks.StatusDone, true},
		"another version":     {phone, func(_, b mandate.Exception) any { return b }, "", "", http.StatusOK, asks.ClosedChanged, asks.StatusOpen, false},
		"no hold":             {phone, func(_, _ mandate.Exception) any { return nil }, "", "", http.StatusOK, asks.ClosedChanged, asks.StatusOpen, false},
		"another phone":       {other, func(a, _ mandate.Exception) any { return a }, "", "", http.StatusOK, asks.ClosedNone, asks.StatusOpen, true},
		"cancelled between":   {phone, func(a, _ mandate.Exception) any { return a }, "between", "", http.StatusConflict, asks.ClosedCancelled, asks.StatusCancelled, false},
		"a stale draft":       {phone, func(a, _ mandate.Exception) any { return a }, "", "sha256:00", http.StatusConflict, asks.ClosedChanged, asks.StatusOpen, false},
		"the computer's gone": {phone, func(a, _ mandate.Exception) any { return a }, "before", "", http.StatusConflict, asks.ClosedCancelled, asks.StatusCancelled, false},
	} {
		asked, another := held("p-"+name), held("p-other-"+name)
		a := asks.Ask{ID: asks.NewID(), Tenant: "t1", Subject: "alice", Computer: "dev_pc " + name, Phone: "dev_phone", Service: asks.ServiceKIFF, Method: http.MethodPost,
			Host: "api.kiff.test", Path: "/v1/me/card-exceptions/" + asked.ID + "/approve-once", BodySHA256: asks.BodySHA256(nil), CreatedAt: r.now, ExpiresAt: r.now.Add(10 * time.Minute)}
		if err := store.Open(t.Context(), a, r.now); err != nil {
			t.Fatal(err)
		}
		cancel := func() {
			if _, err := store.Cancel(t.Context(), a.ID, "t1", a.Computer, r.now); err != nil {
				t.Error(err)
			}
		}
		if late = nil; c.cancelled == "between" {
			late = cancel
		} else if c.cancelled == "before" {
			cancel()
		}
		max += 1000
		code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "cards": []any{cardMax("rae-refund", "rae", max)}})
		if code != http.StatusCreated {
			t.Fatalf("drafting: %d %v", code, d)
		}
		sent := map[string]any{"version": cmp.Or(c.version, d["version"].(string))}
		if h, ok := c.names(asked, another).(mandate.Exception); ok {
			sent["hold"] = map[string]any{"id": h.ID, "accounting_version": h.AccountingVersion}
		}
		body, _ := json.Marshal(sent)
		path, ts := "/v1/me/agent-drafts/"+d["id"].(string)+"/confirm", r.now.Format(time.RFC3339)
		digest := sha256.Sum256(auth.RequestMessageWindow("t1", http.MethodPost, path, body, ts, ""))
		sig, _ := ecdsa.SignASN1(rand.Reader, key, digest[:])
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
		req.Header.Set(auth.DeviceSignatureHeader, "t="+ts+",v1="+base64.StdEncoding.EncodeToString(sig))
		req.Header.Set(auth.AskHeader, a.ID)
		rec := httptest.NewRecorder()
		policed.ServeHTTP(rec, req.WithContext(auth.WithIdentity(req.Context(), c.as)))
		if rec.Code != c.code || rec.Header().Get(auth.AskStatusHeader) != c.says {
			t.Errorf("%s: %d, the ask %q; want %d, %q: %s", name, rec.Code, rec.Header().Get(auth.AskStatusHeader), c.code, c.says, rec.Body.String())
		}
		if got, err := store.Get(context.Background(), a.ID, r.now); err != nil || got.Status != c.ask {
			t.Errorf("%s: the ask is %q (%v), want %q", name, got.Status, err, c.ask)
		}
		if now, _ := r.drafts.Get(t.Context(), "t1", d["id"].(string)); (now.Status == agentdrafts.Confirmed) != (c.code == http.StatusOK) {
			t.Errorf("%s: the draft is %s", name, now.Status)
		}
		if e, _ := r.store.Exception(t.Context(), "t1", asked.ID); (e.Status == mandate.ExceptionApproved) != c.approved {
			t.Errorf("%s: the hold the ask names is %s", name, e.Status)
		}
	}
}

// lookedAt is a closer that says when it has looked at an ask.
type lookedAt struct {
	asks.Closer
	then func()
}

func (l lookedAt) AnswerAsk(ctx context.Context, id, tenant, phone, service, method, path, bodySHA256 string, body []byte, now time.Time) (string, error) {
	status, err := l.Closer.AnswerAsk(ctx, id, tenant, phone, service, method, path, bodySHA256, body, now)
	l.then()
	return status, err
}

func (l lookedAt) CloseAsk(ctx context.Context, id, tenant, phone, service, method, path, bodySHA256 string, now time.Time) (string, error) {
	status, err := l.Closer.CloseAsk(ctx, id, tenant, phone, service, method, path, bodySHA256, now)
	l.then()
	return status, err
}

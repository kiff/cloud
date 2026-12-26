package purchase

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func sign(secret string, at time.Time, body string) string {
	ts := fmt.Sprint(at.Unix())
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "." + body))
	return "t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

func TestOnlyASignedFreshEventIsRead(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	body := []byte(`{"id":"evt_1"}`)
	if !ValidSignature("whsec_x", sign("whsec_x", now, string(body)), body, now) {
		t.Fatal("a good signature")
	}
	for name, h := range map[string]string{
		"another secret": sign("whsec_y", now, string(body)),
		"another body":   sign("whsec_x", now, `{"id":"evt_2"}`),
		"too old":        sign("whsec_x", now.Add(-6*time.Minute), string(body)),
		"no v1":          "t=" + fmt.Sprint(now.Unix()),
		"empty":          "",
	} {
		if ValidSignature("whsec_x", h, body, now) {
			t.Errorf("%s: read", name)
		}
	}
	if ValidSignature("", sign("", now, string(body)), body, now) {
		t.Error("no secret: read")
	}
}

func authorizationEvent(id, authID, card, account string, amount int64, history int) string {
	hist := make([]string, history)
	for i := range hist {
		hist[i] = "{}"
	}
	return fmt.Sprintf(`{"id":%q,"type":"issuing_authorization.request","livemode":false,"account":%q,"data":{"object":{"id":%q,"card":{"id":%q},
		"pending_request":{"amount":%d,"currency":"eur"},"merchant_data":{"name":"PAPETERIE LUMIERE LYON","network_id":"","country":"FR",
		"category":"stationery_office_supplies_printing_and_writing_paper","category_code":"5943"},"request_history":[%s],"verification_data":{"three_d_secure":{"result":"exempted"}}}}}`,
		id, account, authID, card, amount, strings.Join(hist, ","))
}

// The webhook answers the matching case's authorization once, declines a
// replayed event, an unsigned one, and another account's.
func TestTheWebhookAnswersTheIssuerInItsBody(t *testing.T) {
	s, now := testStore(t)
	executing(t, s, "pc_hook", "ic_hook")
	h := &Webhook{Store: s, Secret: "whsec_test", EventsSecret: "whsec_test", Now: func() time.Time { return *now }}
	call := func(body string, signed bool) (int, bool) {
		req := httptest.NewRequest(http.MethodPost, "/v1/issuing/authorizations", strings.NewReader(body))
		if signed {
			req.Header.Set("Stripe-Signature", sign("whsec_test", *now, body))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var out struct {
			Approved bool `json:"approved"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out.Approved
	}
	if code, _ := call(authorizationEvent("evt_0", "iauth_h", "ic_hook", "acct_acme", 8570, 0), false); code != http.StatusBadRequest {
		t.Fatalf("unsigned: %d", code)
	}
	if code, ok := call(authorizationEvent("evt_x", "iauth_x", "ic_hook", "acct_other", 8570, 0), true); code != 200 || ok {
		t.Fatalf("another account: %d %v", code, ok)
	}
	if _, ok := call(authorizationEvent("evt_1", "iauth_h", "ic_hook", "acct_acme", 8570, 0), true); !ok {
		t.Fatal("the matching authorization")
	}
	if _, ok := call(authorizationEvent("evt_1", "iauth_h", "ic_hook", "acct_acme", 8570, 0), true); ok {
		t.Fatal("the same event replayed")
	}
	if _, ok := call(authorizationEvent("evt_2", "iauth_h2", "ic_hook", "acct_acme", 8570, 0), true); ok {
		t.Fatal("a second authorization")
	}
	if _, ok := call(authorizationEvent("evt_3", "iauth_h", "ic_hook", "acct_acme", 100, 1), true); ok {
		t.Fatal("an incremental past the maximum")
	}
}

func transactionEvent(id, txn, kind, card, account string, amount int64, auth string) string {
	a := "null"
	if auth != "" {
		a = fmt.Sprintf("%q", auth)
	}
	return fmt.Sprintf(`{"id":%q,"type":"issuing_transaction.created","livemode":false,"account":%q,"data":{"object":{"id":%q,"type":%q,"amount":%d,"card":%q,"authorization":%s}}}`,
		id, account, txn, kind, amount, card, a)
}

// The issuer's captures and refunds settle the case's money, once each; the
// authorization keeps the issuer's merchant and verification for the
// receipt. A force capture pauses the Card's within-limits buying until the
// owner resumes it; money on a card no case issued, or from another
// account, isn't counted.
func TestMoneyEventsSettleTheCaseAndAForceCapturePausesTheCard(t *testing.T) {
	s, now := testStore(t)
	ctx := t.Context()
	c := executing(t, s, "pc_money", "ic_money")
	h := &Webhook{Store: s, Secret: "whsec_test", EventsSecret: "whsec_test", Now: func() time.Time { return *now }}
	call := func(body string) int {
		req := httptest.NewRequest(http.MethodPost, "/v1/issuing/authorizations", strings.NewReader(body))
		req.Header.Set("Stripe-Signature", sign("whsec_test", *now, body))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	call(authorizationEvent("evt_a", "iauth_m", "ic_money", "acct_acme", 8570, 0))
	var name, category, verification string
	if err := s.Pool.QueryRow(ctx, `SELECT merchant_name, merchant_category, verification FROM purchase.authorizations WHERE authorization_id = 'iauth_m#0'`).Scan(&name, &category, &verification); err != nil ||
		name != "PAPETERIE LUMIERE LYON" || category != "stationery_office_supplies_printing_and_writing_paper" || verification != "exempted" {
		t.Fatalf("the authorization's merchant: %q %q %q %v", name, category, verification, err)
	}
	if money, paid, err := s.MoneyOf(ctx, c.Tenant, c.CaseID); err != nil || money != MoneyAuthorized || paid.Total != 8570 {
		t.Fatalf("authorized, not captured: %s %+v %v", money, paid, err)
	}
	// Stripe writes a capture as a negative amount.
	for range 2 {
		if code := call(transactionEvent("evt_c", "ipi_1", "capture", "ic_money", "acct_acme", -8570, "iauth_m")); code != http.StatusOK {
			t.Fatalf("capture: %d", code)
		}
	}
	got, err := s.Settlement(ctx, c.Tenant, c.CaseID, 1)
	if err != nil || got.Money != MoneyCaptured || got.Captured != 8570 || got.Authorized != 8570 || got.Exception {
		t.Fatalf("captured once: %+v %v", got, err)
	}
	if money, paid, err := s.MoneyOf(ctx, c.Tenant, c.CaseID); err != nil || money != MoneyCaptured || paid != (Paid{Shop: c.Merchant.Name, Currency: "EUR", Total: 8570}) || paid.Shop == "" {
		t.Fatalf("what was paid: %s %+v %v", money, paid, err)
	}
	if p, _ := s.PausedCard(ctx, c.Tenant, c.Card.ID); p.Reason != "" {
		t.Fatalf("paused after a matching capture: %+v", p)
	}
	// Another account's, and a card no case issued: kept apart, not counted.
	call(transactionEvent("evt_o", "ipi_o", "capture", "ic_money", "acct_other", -100, ""))
	call(transactionEvent("evt_n", "ipi_n", "capture", "ic_nobody", "acct_acme", -100, ""))
	if got, _ := s.Settlement(ctx, c.Tenant, c.CaseID, 1); got.Captured != 8570 {
		t.Fatalf("counted another's: %+v", got)
	}
	var orphan int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM purchase.card_events WHERE card = 'ic_nobody' AND case_id = ''`).Scan(&orphan); err != nil || orphan != 1 {
		t.Fatalf("the card in no case's event: %d %v", orphan, err)
	}
	// The capture on the card no case issued, on the business's own account, pauses its buying by card (every Card),
	// and is kept for the owner; another account's isn't.
	if p, _ := s.PausedCard(ctx, c.Tenant, c.Card.ID); p.Reason != CaptureNoCase {
		t.Fatalf("the account's pause: %+v", p)
	}
	if x, err := s.OpenExceptions(ctx, c.Tenant); err != nil || len(x) != 1 || x[0].Code != CaptureNoCase || x[0].Card != AllCards || x[0].Amount != 100 {
		t.Fatalf("the exception: %+v %v", x, err)
	}
	// A capture no authorization covers: a force capture, and the Card pauses.
	call(transactionEvent("evt_f", "ipi_f", "capture", "ic_money", "acct_acme", -500, ""))
	if got, _ := s.Settlement(ctx, c.Tenant, c.CaseID, 1); got.Money != MoneyForceCapture || !got.Exception {
		t.Fatalf("a force capture: %+v", got)
	}
	if p, _ := s.PausedCard(ctx, c.Tenant, c.Card.ID); p.Reason != MoneyForceCapture || p.CaseID != c.CaseID {
		t.Fatalf("the Card's pause: %+v", p)
	}
	within := Decision{By: ByCardLimits, Card: c.Card, Limits: Limits{PerPurchase: 10000, PerDay: 100000, PerHourCount: 5, Categories: []string{"5943"}}}
	next := newCase(t, "pc_after")
	digest := open(t, s, next)
	if err := s.Decide(ctx, next.Tenant, next.CaseID, 1, digest, within); !errors.Is(err, ErrOutsideLimits) {
		t.Fatalf("within limits while paused: %v", err)
	}
	if err := s.Resume(ctx, c.Tenant, c.Card.ID); err != nil {
		t.Fatal(err)
	}
	// The Card's own pause is lifted, the account's still holds.
	if err := s.Decide(ctx, next.Tenant, next.CaseID, 1, digest, within); !errors.Is(err, ErrOutsideLimits) {
		t.Fatalf("within limits with the account paused: %v", err)
	}
	if err := s.Resume(ctx, c.Tenant, AllCards); err != nil {
		t.Fatal(err)
	}
	if x, _ := s.OpenExceptions(ctx, c.Tenant); len(x) != 0 {
		t.Fatalf("open once resumed: %+v", x)
	}
	if err := s.Decide(ctx, next.Tenant, next.CaseID, 1, digest, within); err != nil {
		t.Fatalf("within limits once resumed: %v", err)
	}
}

// A receipt is given once the case has ended, read from what KIFF kept: the
// owner who decided and how, the issuer's merchant beside the case's, the
// money as captured, the order the shop confirmed. Signed, it checks with
// the receipt key; a case still deciding has none.
func TestTheReceiptSaysWhatWasDecidedAndWhatHappened(t *testing.T) {
	s, now := testStore(t)
	ctx := t.Context()
	c := newCase(t, "pc_rc")
	d := open(t, s, c)
	if _, err := s.ReceiptOf(ctx, c.Tenant, c.CaseID, "u_ana"); !errors.Is(err, ErrNotEnded) {
		t.Fatalf("a held case's receipt: %v", err)
	}
	dec := owner
	dec.Approver, dec.Method = "u_ana", "device_biometric"
	if err := s.Decide(ctx, c.Tenant, c.CaseID, 1, d, dec); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Lease(ctx, c.Tenant, c.CaseID, 1, "exe_rc"); !ok || err != nil {
		t.Fatalf("lease: %v %v", ok, err)
	}
	if err := s.AttachCard(ctx, c.Tenant, c.CaseID, 1, "ic_rc"); err != nil {
		t.Fatal(err)
	}
	if a := s.Authorize(ctx, auth("iauth_rc", "ic_rc", 8570)); !a.Approved {
		t.Fatalf("authorization: %+v", a)
	}
	if _, err := s.RecordMoney(ctx, MoneyEvent{EventID: "evt_rc", Account: "acct_acme", Card: "ic_rc", Kind: EventCapture, Authorization: "iauth_rc", Amount: -8570}); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishOrdered(ctx, c.Tenant, c.CaseID, 1, "exe_rc", "PL-2026-118204", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	rc, err := s.ReceiptOf(ctx, c.Tenant, c.CaseID, "u_ana")
	if err != nil {
		t.Fatal(err)
	}
	if rc.States != (States{Case: StateDone, Money: MoneyCaptured, Order: "confirmed"}) || rc.Amounts.Captured != 8570 || rc.Amounts.ApprovedMax != c.Price.Max ||
		rc.Merchant.Issuer.Name != "PAPETERIE LUMIERE LYON" || rc.Merchant.Case.StripeProfile != c.Merchant.StripeProfile || rc.Verification != "exempted" ||
		rc.Approver != (Approver{Role: "owner", Self: true, Method: "device_biometric"}) || rc.Order == nil || rc.Order.Reference != "PL-2026-118204" || rc.DecidedBy != ByOwner {
		t.Fatalf("receipt %+v", rc)
	}
	if rc.Words["state"] != "Bought" || rc.Words["line"] != "Bought from Papeterie Lumière · €85.70 (€1.50 more for shipping, inside what you approved)" || rc.Words["order"] != "Order PL-2026-118204 confirmed by the shop." ||
		rc.Words["allowed"] != "You approved up to €86.20 at this shop, once." || rc.Words["refunds"] != "No refunds." {
		t.Fatalf("words %v", rc.Words)
	}
	// What was approved, as its approval drew it: the seller and its site, each item, the checkout's figures, the
	// margin the Card allowed over the total and for what, the maximum, the currency, and when it was decided.
	sh := rc.Shown
	if sh.Merchant != (ShownMerchant{Name: c.Merchant.Name, Site: c.Merchant.Site, Country: c.Merchant.Country}) || sh.Currency != c.Currency ||
		!reflect.DeepEqual(sh.Lines, c.Lines) || len(sh.Lines) == 0 ||
		sh.Price.Lines != c.Price.Lines || sh.Price.Shipping != c.Price.Shipping || sh.Price.Tax != c.Price.Tax || sh.Price.Total != c.Price.Total || sh.Price.Max != c.Price.Max ||
		c.Price.Rule == nil || sh.Price.Margin == nil || !reflect.DeepEqual(*sh.Price.Margin, *c.Price.Rule) {
		t.Fatalf("shown %+v, case %+v", sh, c)
	}
	if at, err := time.Parse(time.RFC3339, sh.DecidedAt); err != nil || !at.Equal(now.UTC().Truncate(time.Second)) {
		t.Fatalf("decided at %q, want %s", sh.DecidedAt, now.UTC())
	}
	// Another reader on the account isn't the approver; the receipt is the same receipt.
	other, _ := s.ReceiptOf(ctx, c.Tenant, c.CaseID, "u_vic")
	if other.Approver.Self || other.ReceiptID != rc.ReceiptID || other.IssuedAt != rc.IssuedAt {
		t.Fatalf("another reader's: %+v", other)
	}
	k := receiptKey(t)
	signed, err := SignReceipt(k, rc, *now)
	if err != nil || VerifyReceipt(k.Public(), signed) != nil {
		t.Fatalf("signed: %v", err)
	}
}

// The receipt keys are listed apart from the permit keys, a revoked one
// with when it was revoked.
func TestReceiptKeysListRevokedOnesWithWhen(t *testing.T) {
	k := receiptKey(t)
	pub := base64.RawURLEncoding.EncodeToString(k.Public().Pub)
	keys, err := ParseReceiptKeys("kiff-receipts-0:" + pub + ":2026-11-01T00:00:00Z, kiff-receipts-2:" + pub)
	if err != nil || len(keys) != 2 || keys[0].RevokedAt == nil || keys[1].RevokedAt != nil {
		t.Fatalf("parsed %+v %v", keys, err)
	}
	set := ReceiptJWKS(k.Public(), keys)["keys"]
	if len(set) != 3 || set[0].Kid != "kiff-receipts-1" || set[0].Crv != "Ed25519" || set[1].RevokedAt != "2026-11-01T00:00:00Z" || set[2].RevokedAt != "" {
		t.Fatalf("set %+v", set)
	}
	for _, bad := range []string{"nokey", "k:" + pub + ":yesterday", "k:short"} {
		if _, err := ParseReceiptKeys(bad); err == nil {
			t.Errorf("%q: read", bad)
		}
	}
}

// hookCall posts one signed event to h and reads the answer: its status, its
// approval, the Stripe-Version it carries, and how long it took.
func hookCall(t *testing.T, h *Webhook, at time.Time, body string) (int, bool, string, time.Duration) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/issuing/authorizations", strings.NewReader(body))
	req.Header.Set("Stripe-Signature", sign("whsec_test", at, body))
	rec := httptest.NewRecorder()
	start := time.Now()
	h.ServeHTTP(rec, req)
	took := time.Since(start)
	var out struct {
		Approved *bool `json:"approved"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Approved == nil {
		t.Fatalf("not an answer: %d %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type %q", ct)
	}
	return rec.Code, *out.Approved, rec.Header().Get("Stripe-Version"), took
}

// Invariant: every answer to a live authorization is one the issuer reads as KIFF's
// Category: money
// Attack: KIFF answers without the Stripe-Version header Stripe requires, so Stripe counts the answer as a webhook error and decides by the account's fallback, which may approve what KIFF declined
// Refused: an approval and each kind of decline (no case, a replayed event, no pending request) carry Stripe-Version and JSON, with status 200
func TestEveryAuthorizationAnswerCarriesStripeVersion(t *testing.T) {
	s, now := testStore(t)
	executing(t, s, "pc_ver", "ic_ver")
	h := &Webhook{Store: s, Secret: "whsec_test", EventsSecret: "whsec_test", Now: func() time.Time { return *now }}
	noPending := `{"id":"evt_np","type":"issuing_authorization.request","livemode":false,"account":"acct_acme","data":{"object":{"id":"iauth_np","card":{"id":"ic_ver"}}}}`
	for _, c := range []struct {
		name, body string
		approved   bool
	}{
		{"the matching authorization", authorizationEvent("evt_v1", "iauth_v1", "ic_ver", "acct_acme", 8570, 0), true},
		{"no case for the card", authorizationEvent("evt_v2", "iauth_v2", "ic_none", "acct_acme", 8570, 0), false},
		{"a replayed event", authorizationEvent("evt_v1", "iauth_v1", "ic_ver", "acct_acme", 8570, 0), false},
		{"no pending request", noPending, false},
	} {
		code, ok, v, _ := hookCall(t, h, *now, c.body)
		if code != http.StatusOK || ok != c.approved || v != DefaultStripeVersion {
			t.Errorf("%s: %d approved %v, Stripe-Version %q", c.name, code, ok, v)
		}
	}
	h.StripeVersion = "2026-11-18.endive"
	if _, _, v, _ := hookCall(t, h, *now, authorizationEvent("evt_v3", "iauth_v3", "ic_none", "acct_acme", 8570, 0)); v != "2026-11-18.endive" {
		t.Errorf("the deployment's version: %q", v)
	}
}

// Invariant: KIFF answers a live authorization itself, and declines, when it can't decide in time
// Category: money
// Attack: KIFF's database is unreachable or hangs, KIFF answers after the issuer's 2 seconds or not at all, and the issuer's fallback decides the payment instead of KIFF
// Refused: with the database refusing connections, or accepting them and never answering, the answer is a decline with Stripe-Version, well before 2 seconds
func TestAnAuthorizationIsDeclinedInTimeWhenKIFFsDatabaseCantAnswer(t *testing.T) {
	refused, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refusedAddr := refused.Addr().String()
	refused.Close()
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	go func() {
		for {
			c, err := silent.Accept()
			if err != nil {
				return
			}
			defer c.Close() // held open, never answered
		}
	}()
	now := time.Unix(1_800_000_000, 0)
	for name, addr := range map[string]string{"refusing connections": refusedAddr, "never answering": silent.Addr().String()} {
		pool, err := pgxpool.New(context.Background(), "postgres://kiff@"+addr+"/kiff?sslmode=disable&connect_timeout=30")
		if err != nil {
			t.Fatal(err)
		}
		h := &Webhook{Store: &Store{Pool: pool, Now: func() time.Time { return now }}, Secret: "whsec_test", EventsSecret: "whsec_test", Now: func() time.Time { return now }}
		code, ok, v, took := hookCall(t, h, now, authorizationEvent("evt_db", "iauth_db", "ic_any", "acct_acme", 100, 0))
		if code != http.StatusOK || ok || v == "" || took > AnswerWithin+300*time.Millisecond {
			t.Errorf("%s: %d approved %v, Stripe-Version %q, in %s", name, code, ok, v, took)
		}
		pool.Close()
	}
}

// Invariant: a case another transaction holds is declined in time, never waited on past the issuer's deadline
// Category: money
// Attack: the case's row is locked (a long settlement, a stuck sweep), the authorization waits on it past 2 seconds, and the issuer's fallback decides the payment
// Refused: the authorization on that case's card is declined within KIFF's deadline, with Stripe-Version; once the row is free, the same card's next authorization is approved
func TestAnAuthorizationOnACaseHeldElsewhereIsDeclinedInTime(t *testing.T) {
	s, now := testStore(t)
	ctx := context.Background()
	c := executing(t, s, "pc_locked", "ic_locked")
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM purchase.cases WHERE tenant_id = $1 AND case_id = $2 FOR UPDATE`, c.Tenant, c.CaseID); err != nil {
		t.Fatal(err)
	}
	h := &Webhook{Store: s, Secret: "whsec_test", EventsSecret: "whsec_test", Now: func() time.Time { return *now }}
	code, ok, v, took := hookCall(t, h, *now, authorizationEvent("evt_lk1", "iauth_lk1", "ic_locked", "acct_acme", 8570, 0))
	_ = tx.Rollback(ctx)
	if code != http.StatusOK || ok || v == "" || took > AnswerWithin+300*time.Millisecond {
		t.Fatalf("held elsewhere: %d approved %v, Stripe-Version %q, in %s", code, ok, v, took)
	}
	if _, ok, _, _ := hookCall(t, h, *now, authorizationEvent("evt_lk2", "iauth_lk2", "ic_locked", "acct_acme", 8570, 0)); !ok {
		t.Fatal("the row free again: the authorization")
	}
}

// Invariant: an approval written after KIFF's answer missed its deadline fails closed and is settled by the reconciler
// Category: money
// Attack: the authorization's transaction commits its approval just as the deadline cancels the answer, so Stripe got a decline while KIFF's case says approved once; the case is left half-approved, or a second authorization is let through to "finish" it
// Refused: a later authorization on its card is declined (already approved once); the issuer's final event (issuing_authorization.created, approved false, on the case's own account) makes KIFF's approval count no money, and planque's not_ordered then settles the case as not ordered, never ordered
func TestAnApprovalCommittedPastTheDeadlineFailsClosed(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	c := executing(t, s, "pc_late_commit", "ic_late_commit")
	// What a commit that landed after the cancelled answer leaves: the case approved once, the authorization approved,
	// and nothing at Stripe (it declined, so no money event ever comes).
	if _, err := s.Pool.Exec(ctx, `UPDATE purchase.cases SET approved_once = true, authorized = 8570 WHERE tenant_id = $1 AND case_id = $2`, c.Tenant, c.CaseID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, `INSERT INTO purchase.authorizations (authorization_id, tenant_id, case_id, version, approved, reason, amount, at)
		VALUES ('iauth_late_commit#0', $1, $2, 1, true, 'matches_case', 8570, now())`, c.Tenant, c.CaseID); err != nil {
		t.Fatal(err)
	}
	if a := s.Authorize(ctx, auth("iauth_late_commit_2#0", "ic_late_commit", 8570)); a.Approved || a.Reason != DeclineTwice {
		t.Fatalf("a second authorization: %+v", a)
	}
	// Until the issuer's final word, KIFF counts its own approval as money standing: the case waits, never ordered.
	h := &Webhook{Store: s, Secret: "whsec_test", EventsSecret: "whsec_test", Now: s.Now}
	final := func(id string, approved bool, account string) int {
		return finalEvent(t, h, s, id, account, "iauth_late_commit", approved)
	}
	// Another account's word, or an approval, changes nothing.
	if code := final("evt_final_other", false, "acct_other"); code != http.StatusOK {
		t.Fatalf("another account's event: %d", code)
	}
	if code := final("evt_final_yes", true, "acct_acme"); code != http.StatusOK {
		t.Fatalf("an approval: %d", code)
	}
	if money, _ := s.Settlement(ctx, c.Tenant, c.CaseID, 1); money.Money != MoneyAuthorized {
		t.Fatalf("before the issuer's decline: %+v", money)
	}
	// The issuer's decline: KIFF's approval counts no money.
	if code := final("evt_final_no", false, "acct_acme"); code != http.StatusOK {
		t.Fatalf("the issuer's decline: %d", code)
	}
	if money, _ := s.Settlement(ctx, c.Tenant, c.CaseID, 1); money.Money != MoneyNone {
		t.Fatalf("after the issuer's decline: %+v", money)
	}
	if err := s.Submitted(ctx, c.Tenant, c.CaseID, 1, "exe_pc_late_commit", "g1", "as_late"); err != nil {
		t.Fatal(err)
	}
	sub, err := s.Submission(ctx, c.Tenant, c.CaseID, 1, "exe_pc_late_commit", "as_late")
	if err != nil {
		t.Fatal(err)
	}
	v, err := (&Reconciler{Store: s, Wait: 15 * time.Minute}).Settle(ctx, sub, Pulled{Outcome: "not_ordered"})
	if err != nil || v != VerdictNotOrdered {
		t.Fatalf("settled: %s %v", v, err)
	}
	if row, _ := s.Get(ctx, c.Tenant, c.CaseID, 1); row.Outcome != OutcomeNotOrdered {
		t.Fatalf("the case: %s/%s", row.State, row.Outcome)
	}
}

// cardOf is each test authorization's card, as the issuer names it in its final event.
var cardOf = map[string]string{"iauth_late_commit": "ic_late_commit", "iauth_first": "ic_decline_first", "iauth_inc": "ic_increment", "iauth_race": "ic_race"}

// finalEvent posts the issuer's final issuing_authorization.created for authorization auth, one request per decision.
func finalEvent(t *testing.T, h *Webhook, s *Store, eventID, account, auth string, decisions ...bool) int {
	t.Helper()
	var reqs []string
	for _, d := range decisions {
		reqs = append(reqs, fmt.Sprintf(`{"approved":%v}`, d))
	}
	body := fmt.Sprintf(`{"id":%q,"type":"issuing_authorization.created","livemode":false,"account":%q,"data":{"object":{"id":%q,"card":{"id":%q},"approved":%v,"request_history":[%s]}}}`,
		eventID, account, auth, cardOf[auth], decisions[len(decisions)-1], strings.Join(reqs, ","))
	req := httptest.NewRequest(http.MethodPost, "/v1/issuing/authorizations", strings.NewReader(body))
	req.Header.Set("Stripe-Signature", sign("whsec_test", s.Now(), body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

// Invariant: the issuer's decline holds whichever comes first, it or KIFF's late commit
// Category: money
// Attack: the issuer's issuing_authorization.created (declined) is handled before KIFF's late commit lands, finds no row to change, is answered 200 and never sent again; the commit then counts the money as authorized
// Refused: the decline is kept on its own; the commit that comes after it records the request as declined (issuer_declined), counts nothing on the case, and planque's not_ordered settles it as not ordered
func TestTheIssuersDeclineHoldsWhenItComesBeforeKIFFsCommit(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	c := executing(t, s, "pc_decline_first", "ic_decline_first")
	h := &Webhook{Store: s, Secret: "whsec_test", EventsSecret: "whsec_test", Now: s.Now}
	if code := finalEvent(t, h, s, "evt_first", "acct_acme", "iauth_first", false); code != http.StatusOK {
		t.Fatalf("the issuer's decline: %d", code)
	}
	// KIFF's late commit, after the decline.
	if a := s.Authorize(ctx, auth("iauth_first#0", "ic_decline_first", 8570)); a.Approved || a.Reason != DeclineIssuer {
		t.Fatalf("the late commit: %+v", a)
	}
	if money, _ := s.Settlement(ctx, c.Tenant, c.CaseID, 1); money.Money != MoneyNone {
		t.Fatalf("money after the declined commit: %+v", money)
	}
	if err := s.Submitted(ctx, c.Tenant, c.CaseID, 1, "exe_pc_decline_first", "g1", "as_first"); err != nil {
		t.Fatal(err)
	}
	sub, err := s.Submission(ctx, c.Tenant, c.CaseID, 1, "exe_pc_decline_first", "as_first")
	if err != nil {
		t.Fatal(err)
	}
	if v, err := (&Reconciler{Store: s, Wait: 15 * time.Minute}).Settle(ctx, sub, Pulled{Outcome: "not_ordered"}); err != nil || v != VerdictNotOrdered {
		t.Fatalf("settled: %s %v", v, err)
	}
	if row, _ := s.Get(ctx, c.Tenant, c.CaseID, 1); row.Outcome != OutcomeNotOrdered {
		t.Fatalf("the case: %s/%s", row.State, row.Outcome)
	}
}

// Invariant: only the requests the issuer declined stop counting
// Category: money
// Attack: an authorization's first request is approved and an increment declined; the event's top-level approved is false, so the approved first request is marked declined too, and money that stands is counted as none
// Refused: each request takes its own decision from request_history: the first still counts, the increment doesn't
func TestOnlyTheRequestsTheIssuerDeclinedStopCounting(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	c := executing(t, s, "pc_increment", "ic_increment")
	if a := s.Authorize(ctx, auth("iauth_inc#0", "ic_increment", 8000)); !a.Approved {
		t.Fatalf("the first request: %+v", a)
	}
	inc := auth("iauth_inc#1", "ic_increment", 500)
	inc.Incremental = true
	if a := s.Authorize(ctx, inc); !a.Approved {
		t.Fatalf("the increment: %+v", a)
	}
	h := &Webhook{Store: s, Secret: "whsec_test", EventsSecret: "whsec_test", Now: s.Now}
	if code := finalEvent(t, h, s, "evt_inc", "acct_acme", "iauth_inc", true, false); code != http.StatusOK {
		t.Fatalf("the issuer's word: %d", code)
	}
	money, err := s.Settlement(ctx, c.Tenant, c.CaseID, 1)
	if err != nil || money.Money != MoneyAuthorized || money.Authorized != 8000 {
		t.Fatalf("money: %+v %v", money, err)
	}
	if row, _ := s.Get(ctx, c.Tenant, c.CaseID, 1); row.Authorized != 8000 {
		t.Fatalf("the case's authorized total: %d", row.Authorized)
	}
}

// Invariant: a decline and a late commit on the same card are one after the other, never unseen by each other
// Category: money
// Attack: the issuer's decline is kept between KIFF's check for it and KIFF's commit, so the commit doesn't see the decline and the decline doesn't see the commit's row: the approval counts as money
// Refused: the decline takes the case's lock, as the authorization does: while a commit holds it, the decline waits, then finds the committed approval and marks it declined, taking its amount off the case
func TestAnIssuerDeclineWaitsForALateCommitOnTheSameCard(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	c := executing(t, s, "pc_race", "ic_race")
	// The late commit, in flight on its own connection: it holds the case's lock and writes its approval.
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT 1 FROM purchase.cases WHERE issued_card = 'ic_race' FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO purchase.authorizations (authorization_id, tenant_id, case_id, version, approved, reason, amount, at)
		VALUES ('iauth_race#0', $1, $2, 1, true, 'matches_case', 8570, now())`, c.Tenant, c.CaseID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE purchase.cases SET approved_once = true, authorized = 8570 WHERE tenant_id = $1 AND case_id = $2`, c.Tenant, c.CaseID); err != nil {
		t.Fatal(err)
	}
	// The issuer's decline, on another connection, meanwhile: it waits for the lock.
	h := &Webhook{Store: s, Secret: "whsec_test", EventsSecret: "whsec_test", Now: s.Now}
	done := make(chan int, 1)
	go func() { done <- finalEvent(t, h, s, "evt_race", "acct_acme", "iauth_race", false) }()
	select {
	case code := <-done:
		t.Fatalf("the decline didn't wait for the commit: %d", code)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if code := <-done; code != http.StatusOK {
		t.Fatalf("the decline: %d", code)
	}
	if money, _ := s.Settlement(ctx, c.Tenant, c.CaseID, 1); money.Money != MoneyNone {
		t.Fatalf("money after the decline: %+v", money)
	}
	if row, _ := s.Get(ctx, c.Tenant, c.CaseID, 1); row.Authorized != 0 {
		t.Fatalf("the case's authorized total: %d", row.Authorized)
	}
}

// Invariant: each of the issuer's endpoints is read with its own secret, and only for its own events
// Category: authority
// Attack: the live authorization endpoint and the events endpoint have different secrets; one secret read for every event lets a leak of the events endpoint's secret answer live authorizations, or post money events that settle a case
// Refused: an authorization request signed with the events endpoint's secret is declined; an issuer decline or a transaction signed with the live endpoint's secret is refused; each endpoint's own events, under its own secret (one of a comma-separated rotation), are read; a third secret or none is refused
func TestEachEndpointsSecretReadsOnlyItsOwnEvents(t *testing.T) {
	s, now := testStore(t)
	executing(t, s, "pc_secrets", "ic_secrets")
	h := &Webhook{Store: s, Secret: "whsec_test_realtime_old, whsec_test_realtime", EventsSecret: "whsec_test_events", Now: func() time.Time { return *now }}
	post := func(secret, body string) (int, string) {
		req := httptest.NewRequest(http.MethodPost, "/v1/issuing/authorizations", strings.NewReader(body))
		req.Header.Set("Stripe-Signature", sign(secret, *now, body))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	approved := func(body string) bool {
		var out struct {
			Approved bool `json:"approved"`
		}
		return json.Unmarshal([]byte(body), &out) == nil && out.Approved
	}
	// The live request under the events secret: declined, and not recorded as seen, so its own secret still answers it.
	if code, body := post("whsec_test_events", authorizationEvent("evt_sec_1", "iauth_sec#0", "ic_secrets", "acct_acme", 8570, 0)); code != http.StatusOK || approved(body) {
		t.Fatalf("a live request under the events secret: %d %s", code, body)
	}
	if code, body := post("whsec_test_realtime", authorizationEvent("evt_sec_1", "iauth_sec#0", "ic_secrets", "acct_acme", 8570, 0)); code != http.StatusOK || !approved(body) {
		t.Fatalf("the live request under its own secret: %d %s", code, body)
	}
	final := `{"id":"evt_sec_2","type":"issuing_authorization.created","livemode":false,"account":"acct_acme","data":{"object":{"id":"iauth_sec","card":{"id":"ic_secrets"},"request_history":[{"approved":true}]}}}`
	for name, c := range map[string]struct {
		secret string
		want   int
	}{
		"an issuer event under the live secret":     {"whsec_test_realtime", http.StatusBadRequest},
		"an issuer event under the old live secret": {"whsec_test_realtime_old", http.StatusBadRequest},
		"an issuer event under a third secret":      {"whsec_test_other", http.StatusBadRequest},
		"an issuer event under the events secret":   {"whsec_test_events", http.StatusOK},
	} {
		if code, body := post(c.secret, final); code != c.want {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	tx := transactionEvent("evt_sec_3", "ipi_sec", "capture", "ic_secrets", "acct_acme", 8570, "iauth_sec")
	if code, _ := post("whsec_test_realtime", tx); code != http.StatusBadRequest {
		t.Errorf("a transaction under the live secret: %d", code)
	}
	if code, _ := post("whsec_test_events", tx); code != http.StatusOK {
		t.Errorf("a transaction under the events secret: %d", code)
	}
}

// Invariant: an issuer decline that names no card is refused, never applied without the case's lock
// Category: money
// Attack: an issuing_authorization event with no card id skips the case lock that orders it with a late commit, so the two can miss each other
// Refused: it's refused (400) and changes nothing, and the store refuses a decline with no card too
func TestAnIssuerDeclineWithNoCardIsRefused(t *testing.T) {
	s, now := testStore(t)
	h := &Webhook{Store: s, Secret: "whsec_test", EventsSecret: "whsec_test", Now: func() time.Time { return *now }}
	body := `{"id":"evt_nocard","type":"issuing_authorization.created","livemode":false,"account":"acct_acme","data":{"object":{"id":"iauth_nocard","request_history":[{"approved":false}]}}}`
	req := httptest.NewRequest(http.MethodPost, "/v1/issuing/authorizations", strings.NewReader(body))
	req.Header.Set("Stripe-Signature", sign("whsec_test", *now, body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("no card: %d", rec.Code)
	}
	if n, err := s.IssuerDeclined(context.Background(), "acct_acme", "", []string{"iauth_nocard#0"}); err == nil || n != 0 {
		t.Fatalf("the store took a decline with no card: %d %v", n, err)
	}
	var kept int
	_ = s.Pool.QueryRow(context.Background(), `SELECT count(*) FROM purchase.issuer_declines`).Scan(&kept)
	if kept != 0 {
		t.Fatalf("kept %d declines", kept)
	}
}

// Invariant: a blank secret reads nothing, on either endpoint
// Category: authority
// Attack: an unset or blank secret (or a list of blanks) makes an event signed with the empty key read as genuine
// Refused: with both secrets blank, or lists of blanks, no event is read, whatever it's signed with
func TestABlankSecretReadsNothing(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	body := []byte(`{"id":"evt_blank","type":"issuing_transaction.created"}`)
	for _, h := range []*Webhook{
		{Secret: "", EventsSecret: "", Now: func() time.Time { return now }},
		{Secret: " , ", EventsSecret: ",,", Now: func() time.Time { return now }},
	} {
		for _, secret := range []string{"", " ", "whsec_test_any"} {
			if live, events := h.signedBy(sign(secret, now, string(body)), body); live || events {
				t.Errorf("secrets %q/%q read an event signed with %q", h.Secret, h.EventsSecret, secret)
			}
		}
	}
	if ValidSignature("", sign("", now, string(body)), body, now) {
		t.Error("an empty secret validated its own signature")
	}
}

// Invariant: in the test phase, an issuer event in live mode is never read, and a case is never paid in another mode
// Category: money
// Attack: a live-mode endpoint is wired to production while purchases are in their test phase, or a test-mode event names a live case: money in one mode settles or approves a case in the other
// Refused: a live-mode (or mode-less) authorization request is declined; a live-mode capture or issuer decline is refused and changes nothing; at the store, an authorization in another mode than its case's is declined (livemode_mismatch)
func TestAnIssuerEventInAnotherModeIsNeverRead(t *testing.T) {
	s, now := testStore(t)
	ctx := context.Background()
	c := executing(t, s, "pc_mode", "ic_mode")
	h := &Webhook{Store: s, Secret: "whsec_test", EventsSecret: "whsec_test", Now: func() time.Time { return *now }}
	post := func(body string) (int, string) {
		req := httptest.NewRequest(http.MethodPost, "/v1/issuing/authorizations", strings.NewReader(body))
		req.Header.Set("Stripe-Signature", sign("whsec_test", *now, body))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	live := strings.Replace(authorizationEvent("evt_live_1", "iauth_live#0", "ic_mode", "acct_acme", 8570, 0), `"livemode":false`, `"livemode":true`, 1)
	if code, body := post(live); code != http.StatusOK || strings.Contains(body, "true") {
		t.Fatalf("a live-mode request in the test phase: %d %s", code, body)
	}
	unsaid := strings.Replace(authorizationEvent("evt_live_2", "iauth_live2#0", "ic_mode", "acct_acme", 8570, 0), `"livemode":false,`, ``, 1)
	if code, body := post(unsaid); code != http.StatusOK || strings.Contains(body, "true") {
		t.Fatalf("a request that doesn't say its mode: %d %s", code, body)
	}
	if row, _ := s.Get(ctx, c.Tenant, c.CaseID, 1); row.ApprovedOnce || row.Authorized != 0 {
		t.Fatalf("the case moved: approved once %v, authorized %d", row.ApprovedOnce, row.Authorized)
	}
	liveCapture := strings.Replace(transactionEvent("evt_live_3", "ipi_live", "capture", "ic_mode", "acct_acme", 8570, "iauth_live"), `"livemode":false`, `"livemode":true`, 1)
	if code, _ := post(liveCapture); code != http.StatusBadRequest {
		t.Fatalf("a live-mode capture: %d", code)
	}
	if money, _ := s.Settlement(ctx, c.Tenant, c.CaseID, 1); money.Captured != 0 {
		t.Fatalf("a live-mode capture counted: %+v", money)
	}
	liveFinal := `{"id":"evt_live_4","type":"issuing_authorization.created","livemode":true,"account":"acct_acme","data":{"object":{"id":"iauth_x","card":{"id":"ic_mode"},"request_history":[{"approved":false}]}}}`
	if code, _ := post(liveFinal); code != http.StatusBadRequest {
		t.Fatalf("a live-mode issuer decline: %d", code)
	}
	// At the store: a test-mode authorization on a case opened live is declined.
	liveStore := &Store{Pool: s.Pool, Now: s.Now, Live: true}
	roomFree(t, s)
	lc := newCase(t, "pc_mode_live")
	if err := liveStore.Decide(ctx, lc.Tenant, lc.CaseID, 1, open(t, liveStore, lc), owner); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := liveStore.Lease(ctx, lc.Tenant, lc.CaseID, 1, "exe_pc_mode_live"); !ok || err != nil {
		t.Fatalf("lease: %v %v", ok, err)
	}
	if err := liveStore.AttachCard(ctx, lc.Tenant, lc.CaseID, 1, "ic_mode_live"); err != nil {
		t.Fatal(err)
	}
	if a := liveStore.Authorize(ctx, auth("iauth_mode_live", "ic_mode_live", 8570)); a.Approved || a.Reason != DeclineMode {
		t.Fatalf("a test-mode authorization on a live case: %+v", a)
	}
	livAuth := auth("iauth_mode_live2", "ic_mode_live", 8570)
	livAuth.Livemode = true
	if a := liveStore.Authorize(ctx, livAuth); !a.Approved {
		t.Fatalf("a live authorization on a live case: %+v", a)
	}
}

// The tenants purchases are on for, and their issuing accounts, as configuration gives them: empty is no account,
// "all" every account; an entry that isn't tenant=acct_… is skipped and counted.
func TestPurchaseTenantsAndAccountsAreReadFromConfiguration(t *testing.T) {
	if ParseTenants("").Allows("t_any") || ParseTenants(" , ").Allows("t_any") || ParseTenants("t_test").Allows("") {
		t.Fatal("empty: no account")
	}
	if all := ParseTenants(AllTenants); !all.Allows("t_any") || !all.All() || ParseTenants("t_test").All() {
		t.Fatal("all: every account")
	}
	ts := ParseTenants("t_test, t_two")
	if !ts.Allows("t_test") || !ts.Allows("t_two") || ts.Allows("t_real") {
		t.Fatalf("the list: %v", ts)
	}
	accounts, bad := ParseAccounts("t_test=acct_1TestA, t_two = acct_2TestB, broken, t_three=cus_x, =acct_3")
	if bad != 3 || len(accounts) != 2 || accounts["t_test"] != "acct_1TestA" || accounts["t_two"] != "acct_2TestB" {
		t.Fatalf("accounts %v, bad %d", accounts, bad)
	}
}

// Invariant: an empty account list is no account, in either phase, never every account; every account is "all",
// said, and only in the live phase
// Category: money
// Attack: an env file that lost KIFF_PURCHASES_TENANTS (a hand edit, an older deploy rerun, a blanked secret) while
// purchases are on: every account can buy, the owner's real one included, or, live, every business wherever it is
// Refused: Scope says purchases are off for every account, and why; "all" opens them only in the live phase
func TestATestPhaseThatNamesNoAccountIsNoAccount(t *testing.T) {
	for _, list := range []string{"", " , "} {
		if ts, off := Scope(false, list); off != NoTestAccount || ts != nil {
			t.Fatalf("test phase, list %q: %v %q", list, ts, off)
		}
		if ts, off := Scope(true, list); off != NoLiveAccount || ts != nil || ts.Allows("t_any") {
			t.Fatalf("live phase, list %q: %v %q", list, ts, off)
		}
	}
	if ts, off := Scope(true, AllTenants); off != "" || !ts.Allows("t_any") {
		t.Fatalf("live phase, all: %v %q", ts, off)
	}
	if ts, off := Scope(false, "t_test, "+AllTenants); off != NoAllInTest || ts != nil {
		t.Fatalf("test phase, all: %v %q", ts, off)
	}
	if ts, off := Scope(false, "t_test"); off != "" || !ts.Allows("t_test") || ts.Allows("t_real") {
		t.Fatalf("test phase, one account: %v %q", ts, off)
	}
}

package playstore_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/appstore"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/playstore"
	"github.com/kiff/cloud/api/internal/playstore/playstoretest"
	"github.com/kiff/cloud/api/internal/tenant"
)

// Invariant: a Play purchase token never reaches the logs; a log line names its transaction by a short hash only
// Category: security
// Attack: Play's purchase token is the transaction id KIFF records, and the pack and Solo handlers logged it whole on
// every grant and take-back, so anyone reading the logs could query or act on the purchase with Google
// Refused: the shared processor logs transaction_ref, the first 12 hex digits of the id's SHA-256, for every store, on
// a Solo grant, a pack grant and a pack refund alike; the stores and the ledger keep the full token
func TestAPlayTokenNeverReachesTheLogs(t *testing.T) {
	ctx := context.Background()
	var out bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&out, nil))
	c, err := packs.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{play: playstoretest.NewPlay(t, pkg), tenants: tenant.NewMemoryStore(), accounts: appstore.NewMemoryAccounts(),
		ledger: packs.NewMemory(), purchases: playstore.NewMemoryPurchases(), catalog: c, solo: c.Solo.GoogleProduct}
	p := appstore.NewProcessor(r.tenants, r.accounts, r.ledger, c, billing.NewMemoryStore(), logger)
	r.b = playstore.NewBilling(r.play.Client(t), p, r.accounts, r.tenants, r.purchases, c, logger).WithClock(func() time.Time { return now })

	// Tokens the shape of Play's: long, opaque, and nothing a log line may hold.
	subToken := "hjpbbcleiiapnfkdmnhhoknf.AO-J1OzSoloPurchaseTokenKeptOnlyByTheStore0123456789"
	packToken := "kcfmgaphmnjabdcfnbgoeegp.AO-J1OxPackPurchaseTokenKeptOnlyByTheStore9876543210"
	id, account := r.account(t, nil)
	r.play.SetSubscription(subToken, playstoretest.Subscription(r.solo, playstore.StateActive, account, now.Add(-time.Minute), now.AddDate(0, 1, 0)))
	if res, err := r.b.Purchased(ctx, r.solo, subToken, appstore.Caller{TenantID: id}); err != nil || res.Action != "solo" {
		t.Fatalf("solo: %+v %v", res, err)
	}
	r.play.SetProduct("bot.tafs.pack.rayo", packToken, playstoretest.Product(account, now))
	if res, err := r.b.Purchased(ctx, "bot.tafs.pack.rayo", packToken, appstore.Caller{TenantID: id}); err != nil || res.Action == "" {
		t.Fatalf("pack: %+v %v", res, err)
	}
	if res, err := r.b.Notify(ctx, voidedNote(packToken, playstore.VoidedOneTime)); err != nil || res.Action != "pack refunded" {
		t.Fatalf("refund: %+v %v", res, err)
	}

	logs := out.String()
	for _, token := range []string{subToken, packToken} {
		// Not whole, and not its distinctive part either.
		if strings.Contains(logs, token) || strings.Contains(logs, token[25:]) {
			t.Fatalf("a purchase token reached the logs:\n%s", logs)
		}
	}
	// The pack's grant and its take-back name it by its ref, as every store's lines do.
	if n := strings.Count(logs, `"transaction_ref":"`+appstore.TransactionRef(packToken)+`"`); n != 2 {
		t.Fatalf("the pack's ref is on %d lines, not its grant and take-back:\n%s", n, logs)
	}
	if strings.Contains(logs, `"transaction":`) {
		t.Fatalf("a transaction id field is still logged:\n%s", logs)
	}
	// The stores keep the full token: a log line is matched by hashing it.
	if rec, ok, _ := r.purchases.Get(ctx, packToken); !ok || rec.TenantID != id {
		t.Fatalf("the pack's record: %+v %v", rec, ok)
	}
}

// Invariant: a transaction_ref is 12 lowercase hex digits, the same for the same id and different for different ids
// Category: security
// Attack: a ref that's the id's prefix, or that varies, either leaks the token or can't be matched to the record
// Refused: TransactionRef is a fixed-length SHA-256 prefix
func TestATransactionRefIsAShortHash(t *testing.T) {
	a, b := appstore.TransactionRef("token-a"), appstore.TransactionRef("token-b")
	if len(a) != 12 || strings.Trim(a, "0123456789abcdef") != "" || a == b || a != appstore.TransactionRef("token-a") ||
		strings.HasPrefix("token-a", a) {
		t.Fatalf("refs %q %q", a, b)
	}
	if got := appstore.TransactionRef("abc"); got != "ba7816bf8f01" {
		t.Fatalf("abc: %s", got)
	}
}

// Invariant: a Play call that fails never puts its purchase token in a log line or a returned error
// Category: security
// Attack: acknowledging and consuming a pack log Play's failure (the consume) or return it up the purchase and notice
// paths (the acknowledgement), and a Play error that named its request whole would carry the purchase token there
// Refused: Play's errors name a request only up to /tokens/ (Client.call), on a failed acknowledgement and a failed
// consume alike, for a pack on its own account and one sent from another
func TestAFailedPlayCallKeepsItsTokenOutOfLogsAndErrors(t *testing.T) {
	ctx := context.Background()
	var out bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&out, nil))
	c, err := packs.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{play: playstoretest.NewPlay(t, pkg), tenants: tenant.NewMemoryStore(), accounts: appstore.NewMemoryAccounts(),
		ledger: packs.NewMemory(), purchases: playstore.NewMemoryPurchases(), catalog: c, solo: c.Solo.GoogleProduct}
	p := appstore.NewProcessor(r.tenants, r.accounts, r.ledger, c, billing.NewMemoryStore(), logger)
	r.b = playstore.NewBilling(r.play.Client(t), p, r.accounts, r.tenants, r.purchases, c, logger).WithClock(func() time.Time { return now })
	notice := func(token string) playstore.DeveloperNotification {
		n := playstore.DeveloperNotification{PackageName: pkg, MessageID: "m-" + token[:8]}
		n.OneTimeProductNotification = &struct {
			NotificationType int    `json:"notificationType"`
			PurchaseToken    string `json:"purchaseToken"`
			Sku              string `json:"sku"`
		}{NotificationType: playstore.OneTimePurchased, PurchaseToken: token, Sku: "bot.tafs.pack.rayo"}
		return n
	}
	own := "lmnhkbgfadcjeiopqrstuvwx.AO-J1OyOwnPackTokenThatPlayFailsToAcknowledge01234"
	sentAckFails := "qrstuvwxlmnhkbgfadcjeiop.AO-J1OwOtherAccountsPackAckFailsKeptByTheStore567"
	sentConsumeFails := "adcjeiopqrstuvwxlmnhkbgf.AO-J1OvOtherAccountsPackConsumeFailsKeptByStore89"
	id, account := r.account(t, nil)
	wrong, _ := r.account(t, nil)
	var errs []string

	// A pack on its own account, credited from Play's notice: the acknowledgement fails, and the notice returns why.
	r.play.Fail(":acknowledge", http.StatusInternalServerError)
	r.play.SetProduct("bot.tafs.pack.rayo", own, playstoretest.Product(account, now))
	if _, err := r.b.Notify(ctx, notice(own)); err == nil {
		t.Fatal("a failed acknowledgement wasn't an error, so Play's notice isn't sent again")
	} else {
		errs = append(errs, err.Error())
	}
	// One sent from another account: credited to its own, then the acknowledgement fails, and the app is told why.
	r.play.SetProduct("bot.tafs.pack.rayo", sentAckFails, playstoretest.Product(account, now))
	if _, err := r.b.Purchased(ctx, "bot.tafs.pack.rayo", sentAckFails, appstore.Caller{TenantID: wrong}); err == nil || errors.Is(err, appstore.ErrNotYours) {
		t.Fatalf("a failed acknowledgement of another account's pack: %v", err)
	} else {
		errs = append(errs, err.Error())
	}
	// And one whose acknowledgement goes through but whose consume fails: logged, the answer still not this account's.
	r.play.Fail(":acknowledge", 0)
	r.play.Fail(":consume", http.StatusInternalServerError)
	r.play.SetProduct("bot.tafs.pack.rayo", sentConsumeFails, playstoretest.Product(account, now))
	if _, err := r.b.Purchased(ctx, "bot.tafs.pack.rayo", sentConsumeFails, appstore.Caller{TenantID: wrong}); !errors.Is(err, appstore.ErrNotYours) {
		t.Fatalf("a failed consume: %v", err)
	} else {
		errs = append(errs, err.Error())
	}
	if !strings.Contains(out.String(), "not consumed") {
		t.Fatalf("the failed consume wasn't logged:\n%s", out.String())
	}

	shown := out.String() + "\n" + strings.Join(errs, "\n")
	for _, token := range []string{own, sentAckFails, sentConsumeFails} {
		// Not whole, and not its distinctive part either.
		if strings.Contains(shown, token) || strings.Contains(shown, token[25:]) {
			t.Fatalf("a purchase token reached a log line or an error:\n%s", shown)
		}
	}
	if valid, _ := r.ledger.Valid(ctx, id, now); len(valid) != 3 {
		t.Fatalf("credited %d packs, want all 3 whatever Play answered after", len(valid))
	}
}

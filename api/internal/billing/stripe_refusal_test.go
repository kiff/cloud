package billing

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// refusal is how a test-mode check names a failed step: Stripe's status,
// code and message when Stripe refused it, else the error's text. Either
// way it carries no Stripe id, request path or email address (redactedText),
// so the output can be posted as it is.
func refusal(step string, err error) string {
	var se *StripeError
	if errors.As(err, &se) {
		return fmt.Sprintf("%s: Stripe refused it (status %d, code %q): %s", step, se.Status, se.Code, redactedText(se.Message))
	}
	return fmt.Sprintf("%s: %s", step, redacted(err))
}

// redacted is err's text without Stripe ids, request paths or email
// addresses, so a transport error can't print one.
func redacted(err error) string {
	return redactedText(err.Error())
}

// redactedText is s on one line, at most 300 characters, with every Stripe
// request path, Stripe id and email address taken out.
func redactedText(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = stripeURL.ReplaceAllString(s, "(a Stripe request)")
	s = emailLike.ReplaceAllString(s, "(an email address)")
	s = stripeID.ReplaceAllString(s, "${1}_…")
	if r := []rune(s); len(r) > 300 {
		s = string(r[:299]) + "…"
	}
	return s
}

var (
	stripeURL = regexp.MustCompile(`(?:https://api\.stripe\.com)?/v1/[^\s"']*`)
	stripeID  = regexp.MustCompile(`\b([a-z]{2,8})_[A-Za-z0-9]{8,}`)
	emailLike = regexp.MustCompile(`[^\s@'"(<]+@[^\s@'")>]+\.[A-Za-z]{2,}`)
)

func TestRefusalNamesStripesMessageWithoutIDs(t *testing.T) {
	err := fmt.Errorf("wrapped: %w", &StripeError{
		Path:   "/v1/subscriptions",
		Status: 400,
		Message: "Stripe Tax has not been activated on your account. Please visit https://dashboard.stripe.com/acct_1AbCdEfGhIjKlMnO/test/tax\n" +
			"for customer 'cus_QwErTy1234567890' (owner@example.com).",
	})
	got := refusal("subscribe", err)
	want := "subscribe: Stripe refused it (status 400, code \"\"): Stripe Tax has not been activated on your account. " +
		"Please visit https://dashboard.stripe.com/acct_…/test/tax for customer 'cus_…' ((an email address))."
	if got != want {
		t.Fatalf("refusal:\n got %s\nwant %s", got, want)
	}
	for _, leak := range []string{"1AbCdEfGhIjKlMnO", "QwErTy1234567890", "owner@", "example.com", "\n"} {
		if strings.Contains(got, leak) {
			t.Fatalf("refusal kept %q: %s", leak, got)
		}
	}
}

func TestRefusalOfATransportErrorHidesThePath(t *testing.T) {
	got := refusal("read the subscription", errors.New(`stripe /v1/subscriptions/sub_ZyXwVu9876543210: Get "https://api.stripe.com/v1/subscriptions/sub_ZyXwVu9876543210": timeout`))
	if strings.Contains(got, "ZyXwVu9876543210") || strings.Contains(got, "/v1/") {
		t.Fatalf("refusal kept the path or id: %s", got)
	}
	if !strings.HasPrefix(got, "read the subscription: ") || !strings.HasSuffix(got, "timeout") {
		t.Fatalf("refusal lost the step or the cause: %s", got)
	}
}

func TestRefusalKeepsALongMessageShort(t *testing.T) {
	got := redactedText(strings.Repeat("a", 500))
	if n := len([]rune(got)); n != 300 {
		t.Fatalf("redactedText kept %d characters, want 300", n)
	}
}

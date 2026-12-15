package purchase

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func accountEvent(id, account, object, country string, live bool) string {
	return accountEventAt(id, account, object, country, live, 1_800_000_000)
}

func accountEventAt(id, account, object, country string, live bool, created int64) string {
	return fmt.Sprintf(`{"id":%q,"type":"account.updated","livemode":%t,"created":%d,"account":%q,"data":{"object":{"id":%q,"object":"account","country":%q}}}`,
		id, live, created, account, object, country)
}

// Invariant: Cards that buy only for a business the issuer verified is in the EEA, the UK or Gibraltar
// Category: money
// Attack: a business domiciled elsewhere (US, CH, JP) gets a Card that buys, or a purchase starts for it, because the
// app's store or the person's locale said otherwise, or because its country isn't known yet in the live phase
// Refused: Availability reads only the country the issuer's account.updated gave; elsewhere it's refused in either
// phase, and in the live phase a country not known yet is refused too
func TestCardsThatBuyFollowTheBusinessCountryTheIssuerVerified(t *testing.T) {
	s, now := testStore(t)
	ctx := t.Context()
	on := ParseTenants("t_fr, t_us, t_new, t_plat, t_noacct")
	for tenant, account := range map[string]string{"t_fr": "acct_fr", "t_us": "acct_us", "t_new": "acct_new", "t_plat": PlatformAccount} {
		if err := s.SetAccount(ctx, tenant, account); err != nil {
			t.Fatal(err)
		}
	}
	h := &Webhook{Store: s, Secret: "whsec_test", EventsSecret: "whsec_test", Now: func() time.Time { return *now }}
	call := func(body string) int {
		req := httptest.NewRequest(http.MethodPost, "/v1/issuing/authorizations", strings.NewReader(body))
		req.Header.Set("Stripe-Signature", sign("whsec_test", *now, body))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, ev := range []string{accountEvent("evt_fr", "acct_fr", "acct_fr", "fr", false), accountEvent("evt_us", "acct_us", "acct_us", "US", false)} {
		if code := call(ev); code != http.StatusOK {
			t.Fatalf("account.updated: %d", code)
		}
	}
	// Not the account's own update, another mode, or an account no tenant has: the country isn't recorded.
	if code := call(accountEvent("evt_other", "acct_new", "acct_fr", "US", false)); code != http.StatusBadRequest {
		t.Fatalf("another account's object: %d", code)
	}
	if code := call(accountEvent("evt_livemode", "acct_new", "acct_new", "US", true)); code != http.StatusBadRequest {
		t.Fatalf("a live event in the test phase: %d", code)
	}
	if code := call(accountEvent("evt_stranger", "acct_stranger", "acct_stranger", "US", false)); code != http.StatusOK {
		t.Fatalf("an account no tenant has: %d", code)
	}
	if ok, _ := s.SetAccountCountry(ctx, "acct_new", "U5", 1_800_000_000); ok {
		t.Fatal("not a country code: recorded")
	}
	if code := call(accountEventAt("evt_nocreated", "acct_new", "acct_new", "US", false, 0)); code != http.StatusBadRequest {
		t.Fatalf("an event that doesn't say when it was created: %d", code)
	}

	want := map[string]Availability{
		"t_fr":     {Available: true, Country: "FR"},
		"t_us":     {Country: "US", Why: WhyCountryNotServed},
		"t_new":    {Available: true}, // the test phase: no country known yet is allowed
		"t_plat":   {Available: true}, // the platform's own test account
		"t_noacct": {Why: WhyNoAccount},
		"t_off":    {Why: WhyOff},
	}
	for tenant, w := range want {
		if a, err := s.Availability(ctx, tenant, on); err != nil || a != w {
			t.Errorf("test phase, %s: %+v %v, want %+v", tenant, a, err, w)
		}
	}
	// The live phase fails closed: no country known yet is refused, and the platform's own account isn't one.
	live := &Store{Pool: s.Pool, Live: true}
	for tenant, w := range map[string]Availability{"t_new": {Why: WhyCountryUnknown}, "t_plat": {Why: WhyNoAccount}, "t_fr": {Available: true, Country: "FR"}} {
		if a, err := live.Availability(ctx, tenant, on); err != nil || a != w {
			t.Errorf("live phase, %s: %+v %v, want %+v", tenant, a, err, w)
		}
	}
	// Events arrive out of order: one created before the country kept never replaces it; a later one does.
	if code := call(accountEventAt("evt_us_old", "acct_us", "acct_us", "FR", false, 1_700_000_000)); code != http.StatusOK {
		t.Fatalf("an older account.updated: %d", code)
	}
	if a, _ := s.Availability(ctx, "t_us", on); a.Country != "US" {
		t.Fatalf("an older event replaced the country: %+v", a)
	}
	if code := call(accountEventAt("evt_us_new", "acct_us", "acct_us", "IE", false, 1_800_000_100)); code != http.StatusOK {
		t.Fatalf("a later account.updated: %d", code)
	}
	if a, _ := s.Availability(ctx, "t_us", on); a != (Availability{Available: true, Country: "IE"}) {
		t.Fatalf("a later event wasn't read: %+v", a)
	}
	// A replayed event changes nothing; another connected account for the tenant is another business, country unknown.
	if _, err := s.Pool.Exec(ctx, `UPDATE purchase.accounts SET country = 'DE' WHERE tenant_id = 't_fr'`); err != nil {
		t.Fatal(err)
	}
	call(accountEvent("evt_fr", "acct_fr", "acct_fr", "fr", false))
	if a, _ := s.Availability(ctx, "t_fr", on); a.Country != "DE" {
		t.Fatalf("a replay was read again: %+v", a)
	}
	if err := s.SetAccount(ctx, "t_fr", "acct_fr"); err != nil {
		t.Fatal(err)
	}
	if a, _ := live.Availability(ctx, "t_fr", on); a.Country != "DE" {
		t.Fatalf("the same account again lost its country: %+v", a)
	}
	if err := s.SetAccount(ctx, "t_fr", "acct_fr2"); err != nil {
		t.Fatal(err)
	}
	if a, _ := live.Availability(ctx, "t_fr", on); a != (Availability{Why: WhyCountryUnknown}) {
		t.Fatalf("another connected account kept the old one's country: %+v", a)
	}
}

// The served countries are the EEA's 30, the UK and Gibraltar, and nothing else; the words name the country.
func TestTheServedCountriesAreTheEEATheUKAndGibraltar(t *testing.T) {
	if len(servedCountries) != 32 {
		t.Fatalf("%d served countries", len(servedCountries))
	}
	for _, c := range []string{"FR", "de", " EE ", "IS", "LI", "NO", "GB", "GI"} {
		if !CountryServed(c) {
			t.Errorf("%q isn't served", c)
		}
	}
	for _, c := range []string{"US", "CH", "JP", "IM", "JE", "GG", "", "EU"} {
		if CountryServed(c) {
			t.Errorf("%q is served", c)
		}
	}
	if w := AvailabilityWords(Availability{Country: "US", Why: WhyCountryNotServed}, "en"); w != "Cards that buy aren't available yet for your business's country (United States)." {
		t.Fatalf("%q", w)
	}
	if w := AvailabilityWords(Availability{Why: WhyCountryUnknown}, "en"); w != "Cards that buy aren't available for this account yet." {
		t.Fatalf("%q", w)
	}
	// No issuer account recorded is the account's setup, not a feature it
	// can't have: the words say so, where the person would otherwise be told
	// only that it isn't available, with no next step (a desk account's pay
	// refused for no recorded account).
	if w := AvailabilityWords(Availability{Why: WhyNoAccount}, "en"); w != "Cards that buy aren't set up for this account yet." {
		t.Fatalf("no account: %q", w)
	}
	if w := AvailabilityWords(Availability{Why: WhyNoAccount}, "fr"); w != "Les Cards qui achètent ne sont pas encore configurées pour ce compte." {
		t.Fatalf("no account, fr: %q", w)
	}
	if w := AvailabilityWords(Availability{Why: WhyOff}, "en"); w != "Cards that buy aren't available for this account yet." {
		t.Fatalf("off: %q", w)
	}
	if AvailabilityWords(Availability{Available: true}, "en") != "" {
		t.Fatal("available: words")
	}
}

// The words are in the reader's language, the country named in that same
// language; a language KIFF doesn't have reads English, the country too.
func TestAvailabilityIsInTheReadersLanguage(t *testing.T) {
	us := Availability{Country: "US", Why: WhyCountryNotServed}
	for header, want := range map[string]string{
		"de-DE,de;q=0.9": "Cards, die einkaufen, gibt es für das Land deines Unternehmens (Vereinigte Staaten) noch nicht.",
		"fr":             "Les Cards qui achètent ne sont pas encore disponibles pour le pays de votre entreprise (États-Unis).",
		"ja":             "Cards that buy aren't available yet for your business's country (United States).",
		"ja,pl;q=0.8":    "Cards, które kupują, nie są jeszcze dostępne dla kraju Twojej firmy (Stany Zjednoczone).",
		"":               "Cards that buy aren't available yet for your business's country (United States).",
	} {
		if got := AvailabilityWords(us, header); got != want {
			t.Errorf("%q: %q, want %q", header, got, want)
		}
	}
	if got := AvailabilityWords(Availability{Why: WhyCountryUnknown}, "it"); got != "Le Card che acquistano non sono ancora disponibili per questo account." {
		t.Errorf("it, no country: %q", got)
	}
	if got := AvailabilityWords(Availability{Why: WhyNoAccount}, "it"); got != "Le Card che acquistano non sono ancora configurate per questo account." {
		t.Errorf("it, no account: %q", got)
	}
	if got := AvailabilityWords(Availability{Why: WhyOff}, "nl"); got != "Cards die kopen zijn nog niet beschikbaar voor dit account." {
		t.Errorf("nl, off: %q", got)
	}
}

package purchase

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/kiff/cloud/api/internal/words"
)

// servedCountries are where a business may buy with the issuer's card (the
// Issuing rail): the issuer's UK/EEA Issuing terms cover businesses
// domiciled in the EEA (the EU's 27, Iceland, Liechtenstein and Norway), the
// United Kingdom and Gibraltar, and they cover offering and marketing the
// programme too. It's that rail's limit, not the app's: it's read only for a
// business with a connected account at the issuer (Availability), so a
// purchase the person pays themselves (their own card, wallet or shop
// account, in their own browser or view) never reads it, and buying follows
// wherever the app is offered.
var servedCountries = map[string]bool{
	"AT": true, "BE": true, "BG": true, "HR": true, "CY": true, "CZ": true, "DK": true, "EE": true, "FI": true,
	"FR": true, "DE": true, "GR": true, "HU": true, "IE": true, "IT": true, "LV": true, "LT": true, "LU": true,
	"MT": true, "NL": true, "PL": true, "PT": true, "RO": true, "SK": true, "SI": true, "ES": true, "SE": true,
	"IS": true, "LI": true, "NO": true,
	"GB": true, "GI": true,
}

// CountryServed says a business domiciled in country (ISO 3166-1 alpha-2) may
// have Cards that buy.
func CountryServed(country string) bool {
	return servedCountries[strings.ToUpper(strings.TrimSpace(country))]
}

// Why purchases aren't available to an account.
const (
	WhyOff              = "off"                // purchases aren't on for the account
	WhyNoAccount        = "no_account"         // no connected account at the issuer is recorded for it
	WhyCountryUnknown   = "country_unknown"    // the issuer hasn't said where the business is (live phase)
	WhyCountryNotServed = "country_not_served" // the business is somewhere Cards that buy aren't offered
)

// Availability says whether an account may have Cards that buy, and why not.
// Country is the business's country as the issuer verified it, when known.
type Availability struct {
	Available bool
	Country   string
	Why       string
}

// Availability is whether tenant may have Cards that buy: purchases on for it
// (on), a connected account recorded for it, and the business's country, as
// the issuer verified it (account.updated), one Cards that buy are offered
// in. In the live phase a country not yet known is refused (fail closed); in
// the test phase it's allowed, and so is the platform's own test account,
// which has no connected account to have a country. A known country outside
// the served ones is refused in either phase.
func (s *Store) Availability(ctx context.Context, tenant string, on Tenants) (Availability, error) {
	if !on.Allows(tenant) {
		return Availability{Why: WhyOff}, nil
	}
	var account, country string
	err := s.Pool.QueryRow(ctx, `SELECT account, country FROM purchase.accounts WHERE tenant_id = $1`, tenant).Scan(&account, &country)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Availability{Why: WhyNoAccount}, nil
	case err != nil:
		return Availability{}, err
	}
	if account == PlatformAccount {
		if s.Live {
			return Availability{Why: WhyNoAccount}, nil
		}
		return Availability{Available: true}, nil
	}
	switch {
	case country == "" && s.Live:
		return Availability{Why: WhyCountryUnknown}, nil
	case country == "":
		return Availability{Available: true}, nil
	case !CountryServed(country):
		return Availability{Country: country, Why: WhyCountryNotServed}, nil
	}
	return Availability{Available: true, Country: country}, nil
}

// SetAccountCountry records the business's country, as the issuer verified
// it, for the tenant whose connected account is account, from the issuer's
// event created at (unix seconds): never over a country an event created
// later gave, since events can arrive out of order. An account no tenant has
// is ignored, and so is anything but a two-letter code. It says whether a
// tenant's was recorded.
func (s *Store) SetAccountCountry(ctx context.Context, account, country string, at int64) (bool, error) {
	country = strings.ToUpper(strings.TrimSpace(country))
	if account == "" || account == PlatformAccount || at <= 0 || len(country) != 2 || strings.Trim(country, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
		return false, nil
	}
	tag, err := s.Pool.Exec(ctx, `UPDATE purchase.accounts SET country = $2, country_at = $3 WHERE account = $1 AND country_at <= $3`, account, country, at)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// AvailabilityWords is what an account is told when Cards that buy aren't
// available to it, in lang (an Accept-Language header or a code; one of the
// card languages, else English), the country named in that same language.
func AvailabilityWords(a Availability, lang string) string {
	if a.Available {
		return ""
	}
	l := words.FromHeader(lang)
	h := words.Of(l)
	switch a.Why {
	case WhyCountryNotServed:
		return h.PurchasesNotInCountry(CountryName(a.Country, string(l)))
	case WhyNoAccount:
		return h.PurchasesNotSetUp
	}
	return h.PurchasesNotForAccount
}

// CountryName names a country code in lang (English when lang has no names),
// or gives the code when it isn't one.
func CountryName(code, lang string) string {
	r, err := language.ParseRegion(strings.TrimSpace(code))
	if err != nil {
		return code
	}
	tag, err := language.Parse(lang)
	if err != nil {
		tag = language.English
	}
	if n := display.Regions(tag); n != nil {
		if name := n.Name(r); name != "" {
			return name
		}
	}
	return display.Regions(language.English).Name(r)
}

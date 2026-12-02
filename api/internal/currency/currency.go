// Package currency knows each currency's minor unit, as ISO 4217 lists it.
// An amount is counted in minor units only at its currency's own exponent:
// a currency KIFF doesn't know has no amount it counts.
package currency

import "strings"

// Exponent is the code's minor unit (the digits after its decimal point), and
// whether the code is an ISO 4217 currency KIFF counts in. Case and spaces
// around the code don't matter.
func Exponent(code string) (int, bool) {
	e, ok := exponents[strings.ToUpper(strings.TrimSpace(code))]
	return e, ok
}

// exponents is ISO 4217's list of current currencies with a minor unit, as at
// 2026: the codes withdrawn by then (ANG, BGN, CUC, HRK, SLL, ZWL) and those
// with no minor unit (precious metals, the testing and no-currency codes, the
// SDR and the bond units) aren't in it. Every code not at 0, 3 or 4 is at 2.
var exponents = func() map[string]int {
	m := map[string]int{}
	for _, c := range strings.Fields(two) {
		m[c] = 2
	}
	for e, codes := range map[int]string{0: zero, 3: three, 4: four} {
		for _, c := range strings.Fields(codes) {
			m[c] = e
		}
	}
	return m
}()

const (
	zero  = "BIF CLP DJF GNF ISK JPY KMF KRW PYG RWF UGX UYI VND VUV XAF XOF XPF"
	three = "BHD IQD JOD KWD LYD OMR TND"
	four  = "CLF UYW"
	two   = `AED AFN ALL AMD AOA ARS AUD AWG AZN BAM BBD BDT BMD BND BOB BOV BRL BSD BTN BWP BYN BZD
CAD CDF CHE CHF CHW CNY COP COU CRC CUP CVE CZK DKK DOP DZD EGP ERN ETB EUR FJD FKP GBP GEL GHS GIP GMD GTQ GYD
HKD HNL HTG HUF IDR ILS INR IRR JMD KES KGS KHR KPW KYD KZT LAK LBP LKR LRD LSL MAD MDL MGA MKD MMK MNT MOP MRU
MUR MVR MWK MXN MXV MYR MZN NAD NGN NIO NOK NPR NZD PAB PEN PGK PHP PKR PLN QAR RON RSD RUB SAR SBD SCR SDG SEK
SGD SHP SLE SOS SRD SSP STN SVC SYP SZL THB TJS TMT TOP TRY TTD TWD TZS UAH USD USN UYU UZS VED VES WST XCD XCG
YER ZAR ZMW ZWG`
)

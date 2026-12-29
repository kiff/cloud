package cardwords

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

var en = words.Of(words.EN)

func TestMoney(t *testing.T) {
	for _, c := range []struct {
		minor int64
		unit  string
		scale int
		want  string
	}{
		{4000, "USD", 2, "$40"},
		{4550, "usd", 2, "$45.50"},
		{125050, "EUR", 2, "€1,250.50"},
		{5, "EUR", 2, "€0.05"},
		{100000, "CHF", 2, "CHF 1,000"},
		{1200, "JPY", 0, "¥1,200"},
		{12, "points", 0, "12 points"},
		{30000, "", 0, "30,000 (no currency)"},
		{-4000, "USD", 2, "-$40"},
	} {
		if got := Money(c.minor, c.unit, c.scale, en); got != c.want {
			t.Errorf("Money(%d, %q, %d) = %q, want %q", c.minor, c.unit, c.scale, got, c.want)
		}
	}
}

func TestToolWords(t *testing.T) {
	for in, want := range map[string]string{
		"stripe.create_refund":  "create refund",
		"kiff__refund_order":    "refund order",
		"bxkwf7vi_list_charges": "list charges",
		"list_charges":          "list charges",
		"kiff-pending":          "kiff pending",
		"memory":                "memory",
	} {
		if got := ToolWords(in); got != want {
			t.Errorf("ToolWords(%q) = %q, want %q", in, got, want)
		}
	}
}

// The lines the owner confirms: each action by its title, its caps in its
// unit, then the totals; two grants that read alike each add their action.
func TestLines(t *testing.T) {
	c := Card{
		Grants: []Grant{
			{Action: "create_refund", Title: "Refund a payment", PerAction: []PerAction{{Quantity: "sum(amount)", Max: 4000, Unit: "USD", Scale: 2}}},
			{Action: "stripe_api_read", Title: "Read Stripe API data"},
			{Action: "x9k2ab_get_balance", Title: "Read Stripe API data"},
			{Action: "send_note", PerAction: []PerAction{{Quantity: "count", Max: 3}}},
		},
		Aggregates: []Aggregate{{Quantity: "sum(amount)", Limit: 30000, Window: "calendar_day", Unit: "USD", Scale: 2}},
	}
	got, err := Lines(c, Alike(c.Grants), en)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Refund a payment: up to $40 each; more is refused",
		"Read Stripe API data · stripe api read",
		"Read Stripe API data · get balance",
		"send note: up to 3 each; more is refused",
		"$300 in total a day, then calls are refused",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("lines\n%q\nwant\n%q", got, want)
	}
}

// Each of KIFF's windows has its own words, an amount's and a count's; a
// rolling window never reads as a day that resets at midnight.
func TestLinesForEachWindow(t *testing.T) {
	for _, c := range []struct{ window, amount, count string }{
		{"calendar_day", "$300 in total a day", "20 calls a day"},
		{"rolling_24h", "$300 in any 24 hours", "20 calls in any 24 hours"},
		{"rolling_1h", "$300 in any hour", "20 calls in any hour"},
		{"lifetime", "$300 in total", "20 calls in total"},
		{"rolling_7d", "$300 in any 7 days", "20 calls in any 7 days"},
	} {
		got, err := Lines(Card{Aggregates: []Aggregate{
			{Quantity: "sum(amount)", Limit: 30000, Window: c.window, Unit: "USD", Scale: 2},
			{Quantity: "count", Limit: 20, Window: c.window},
		}}, nil, en)
		// A Card with no policy refuses past its limits, and says so.
		then := ", then calls are refused"
		if err != nil || !slices.Equal(got, []string{c.amount + then, c.count + then}) {
			t.Errorf("%s: %q %v, want %q, %q", c.window, got, err, c.amount, c.count)
		}
		if !KnownWindow(c.window) {
			t.Errorf("%s isn't known", c.window)
		}
	}
	if got, _ := Lines(Card{Aggregates: []Aggregate{{Quantity: "count", Limit: 1, Window: "rolling_1h"}}}, nil, en); !slices.Equal(got, []string{"1 call in any hour, then calls are refused"}) {
		t.Errorf("one call: %q", got)
	}
	for _, w := range []string{"calendar_week", "", "month"} {
		if _, err := Lines(Card{Aggregates: []Aggregate{{Quantity: "count", Limit: 1, Window: w}}}, nil, en); err == nil || KnownWindow(w) {
			t.Errorf("window %q: no error", w)
		}
	}
}

// A calendar day begins and ends somewhere, so a limit counted by one says where, and one counted by the hours gone by, or
// once in all, reads the same everywhere and says no place.
func TestOnlyACalendarDaySaysItsPlace(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ window, amount, count string }{
		{"calendar_day", "$300 in total a day, Paris time", "20 calls a day, Paris time"},
		{"rolling_24h", "$300 in any 24 hours", "20 calls in any 24 hours"},
		{"rolling_1h", "$300 in any hour", "20 calls in any hour"},
		{"rolling_7d", "$300 in any 7 days", "20 calls in any 7 days"},
		{"lifetime", "$300 in total", "20 calls in total"},
	} {
		got, err := Lines(Card{Zone: paris, Aggregates: []Aggregate{
			{Quantity: "sum(amount)", Limit: 30000, Window: c.window, Unit: "USD", Scale: 2},
			{Quantity: "count", Limit: 20, Window: c.window},
		}}, nil, en)
		then := ", then calls are refused"
		if err != nil || !slices.Equal(got, []string{c.amount + then, c.count + then}) {
			t.Errorf("%s: %q %v, want %q, %q", c.window, got, err, c.amount, c.count)
		}
	}
	buys := Purchase{Mode: "within_limits", Currency: "EUR", PerPurchase: 3000, PerDay: 5000, PerWeek: 10000, PerMonth: 20000, PerDayCount: 3, PerHour: 2, Zone: paris}
	got, err := PurchaseLine(buys, en)
	for _, want := range []string{" · up to €50 a day, Paris time · ", " · 3 purchases a day, Paris time · ", " · 2 purchases in any hour · "} {
		if err != nil || !strings.Contains(got, want) {
			t.Errorf("%q isn't in %q (%v)", want, got, err)
		}
	}
	if n := strings.Count(got, "Paris"); n != 2 {
		t.Errorf("the place is said %d times: %q", n, got)
	}
}

// A Card that holds for the owner says, for each limit, that past it the
// call asks them; a Card that refuses says the call is refused.
func TestLinesOnACardThatAsks(t *testing.T) {
	grants := []Grant{{Action: "create_refund", Title: "Refund a payment", PerAction: []PerAction{{Quantity: "sum(amount)", Max: 4000, Unit: "USD", Scale: 2}}}}
	for _, c := range []struct {
		onExceed string
		limit    int64
		window   string
		want     []string
	}{
		{"owner", 0, "calendar_day", []string{"Refund a payment: up to $40 each; more asks you first", "$300 in total a day, then it asks you", "Each call asks you first"}},
		{"owner", 1, "rolling_1h", []string{"Refund a payment: up to $40 each; more asks you first", "$300 in any hour, then it asks you", "1 call in any hour, then it asks you"}},
		{"owner", 20, "calendar_day", []string{"Refund a payment: up to $40 each; more asks you first", "$300 in total a day, then it asks you", "20 calls a day, then it asks you"}},
		{"owner", 20, "rolling_24h", []string{"Refund a payment: up to $40 each; more asks you first", "$300 in any 24 hours, then it asks you", "20 calls in any 24 hours, then it asks you"}},
		{"owner", 20, "lifetime", []string{"Refund a payment: up to $40 each; more asks you first", "$300 in total, then it asks you", "20 calls in total, then it asks you"}},
		{"refuse", 0, "calendar_day", []string{"Refund a payment", "Each call is refused"}},
		{"", 0, "rolling_7d", []string{"Refund a payment", "Each call is refused"}},
		{"refuse", 20, "calendar_day", []string{"Refund a payment: up to $40 each; more is refused", "$300 in total a day, then calls are refused", "20 calls a day, then calls are refused"}},
		{"", 20, "calendar_day", []string{"Refund a payment: up to $40 each; more is refused", "$300 in total a day, then calls are refused", "20 calls a day, then calls are refused"}},
	} {
		got, err := Lines(Card{OnExceed: c.onExceed, Grants: grants, Aggregates: []Aggregate{
			{Quantity: "sum(amount)", Limit: 30000, Window: c.window, Unit: "USD", Scale: 2},
			{Quantity: "count", Limit: c.limit, Window: c.window},
		}}, nil, en)
		// A Card that asks says KIFF's default wait too.
		if c.onExceed == "owner" {
			c.want = append(c.want, defaultWait)
		}
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%q %d %s:\n%q %v\nwant\n%q", c.onExceed, c.limit, c.window, got, err, c.want)
		}
	}
	// A Card that refuses with a count of 0 refuses every call: it names each
	// grant and says so once, with no figure, total, opening or purchase that
	// would read as a call it lets through. KIFF's own ceiling (guard) of 0
	// isn't one, and a per-item count of 0 is still a count.
	refused := []Grant{{
		Action: "create_refund", Title: "Refund a payment",
		PerAction: []PerAction{{Quantity: "sum(amount)", Max: 4000, Unit: "USD", Scale: 2}},
		Opens:     []Opening{{Class: mandate.ClassMoney}},
		Resources: &Resources{Parameter: "currency", Values: []string{"usd"}},
	}, {Action: "list_refunds", Title: "List refunds"}}
	if got, err := Lines(Card{OnExceed: "refuse", Grants: refused, Aggregates: []Aggregate{
		{Quantity: "count", Limit: 0, Window: "calendar_day"},
	}}, nil, en); err != nil || !slices.Equal(got, []string{"Refund a payment", "List refunds", "Each call is refused"}) {
		t.Errorf("refused every call: %q %v", got, err)
	}
	if got, _ := Lines(Card{OnExceed: "refuse", Grants: grants, Aggregates: []Aggregate{
		{Quantity: "count", Limit: 0, Window: "calendar_day", Origin: string(mandate.OriginGuard)},
	}}, nil, en); !slices.Equal(got, []string{"Refund a payment: up to $40 each; more is refused"}) {
		t.Errorf("guard of 0: %q", got)
	}
	// Extra room granted on the count lifts its ceiling past 0, so calls go
	// through: the Card keeps its ordinary lines.
	if got, _ := Lines(Card{OnExceed: "refuse", Grants: grants, Aggregates: []Aggregate{
		{Quantity: "count", Limit: 0, Window: "calendar_day", Room: true},
	}}, nil, en); !slices.Equal(got, []string{"Refund a payment: up to $40 each; more is refused", "0 calls a day, then calls are refused"}) {
		t.Errorf("a count of 0 with extra room: %q", got)
	}
	if got, _ := Lines(Card{OnExceed: "refuse", Grants: grants, Aggregates: []Aggregate{
		{Quantity: "count", Limit: 0, Window: "rolling_7d", Per: "invoice_id"},
	}}, nil, en); !slices.Equal(got, []string{"Refund a payment: up to $40 each; more is refused", "0 calls in any 7 days for each invoice id, then calls are refused"}) {
		t.Errorf("per-item count of 0: %q", got)
	}
	// A grant with no cap says nothing about asking: there's no limit to pass.
	if got, _ := Lines(Card{OnExceed: "owner", Grants: []Grant{{Action: "get_order", Title: "Read an order"}}}, nil, en); !slices.Equal(got, []string{"Read an order"}) {
		t.Errorf("no cap: %q", got)
	}
}

// ToolWords strips a grant's prefix, a run of letters and digits with a
// digit in it, at least six long: that pins today's cases, a real word with
// a digit among them ("oauth2_token" reads "token"). It only names a tool
// that has no title, and goes once every tool KIFF lists carries one.
func TestToolWordsPinsTheGrantPrefix(t *testing.T) {
	for in, want := range map[string]string{"oauth2_token": "token", "s3_upload": "s3 upload", "abc123": "abc123"} {
		if got := ToolWords(in); got != want {
			t.Errorf("ToolWords(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCallsAndOrdinal(t *testing.T) {
	if s, ok := Calls(20, "calendar_day", en); !ok || s != "20 calls a day" {
		t.Errorf("Calls: %q %v", s, ok)
	}
	if _, ok := Calls(1, "month", en); ok {
		t.Error("a window KIFF doesn't have has words")
	}
	for n, want := range map[int64]string{1: "1st", 2: "2nd", 3: "3rd", 4: "4th", 11: "11th", 12: "12th", 13: "13th", 21: "21st", 22: "22nd", 101: "101st", 111: "111th"} {
		if got := en.Ordinal(n); got != want {
			t.Errorf("Ordinal(%d) = %q", n, got)
		}
	}
}

// A per-item total says what it counts apart: "1 call in any 7 days for each invoice".
func TestLinesForAPerItemTotal(t *testing.T) {
	got, err := Lines(Card{Aggregates: []Aggregate{
		{Quantity: "count", Limit: 1, Window: "rolling_7d", Per: "invoice_id"},
		{Quantity: "sum(amount)", Limit: 10000, Window: "calendar_day", Unit: "EUR", Scale: 2, Per: "customer"},
	}, OnExceed: "owner"}, nil, en)
	want := []string{"1 call in any 7 days for each invoice id, then it asks you", "€100 in total a day for each customer, then it asks you", defaultWait}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q %v, want %q", got, err, want)
	}
	// A count of 0 per item still says its item: it isn't "each call asks you first".
	got, _ = Lines(Card{Aggregates: []Aggregate{{Quantity: "count", Limit: 0, Window: "rolling_7d", Per: "to"}}, OnExceed: "owner"}, nil, en)
	if !slices.Equal(got, []string{"0 calls in any 7 days for each to, then it asks you", defaultWait}) {
		t.Errorf("zero per item: %q", got)
	}
}

// An amount as each language writes it: its separators, and its currency
// after the amount or before it.
func TestMoneyInALanguage(t *testing.T) {
	for _, c := range []struct {
		l     words.Lang
		minor int64
		unit  string
		want  string
	}{
		{words.DE, 125050, "EUR", "1.250,50\u00a0€"},
		{words.DE, 100000, "CHF", "1.000\u00a0CHF"},
		{words.FR, 125050, "EUR", "1\u00a0250,50\u00a0€"},
		{words.ES, 4000, "EUR", "40\u00a0€"},
		{words.IT, 4550, "EUR", "45,50\u00a0€"},
		{words.PT, 125050, "EUR", "1\u00a0250,50\u00a0€"},
		{words.NL, 125050, "EUR", "€\u00a01.250,50"},
		{words.NL, 100000, "CHF", "CHF\u00a01.000"},
		{words.PL, 30000, "", "30\u00a0000 (bez waluty)"},
		{words.DE, 12, "points", "12 points"},
		{words.DE, -4000, "EUR", "-40\u00a0€"},
	} {
		scale := 2
		if c.unit == "" || c.unit == "points" {
			scale = 0
		}
		if got := Money(c.minor, c.unit, scale, words.Of(c.l)); got != c.want {
			t.Errorf("%s: Money(%d, %q) = %q, want %q", c.l, c.minor, c.unit, got, c.want)
		}
	}
	if got := MoneyDecimal("45.00", "EUR", words.Of(words.FR)); got != "45\u00a0€" {
		t.Errorf("fr decimal = %q", got)
	}
	// A currency's one-digit fraction shows two places; a unit that isn't
	// money keeps what it was given.
	if got := MoneyDecimal("1250.5", "EUR", words.Of(words.DE)); got != "1.250,50\u00a0€" {
		t.Errorf("de one-digit fraction = %q", got)
	}
	if got := MoneyDecimal("2.5", "points", words.Of(words.DE)); got != "2,5 points" {
		t.Errorf("points = %q", got)
	}
}

// A Card's lines in the reader's language: the cap, the total and its
// window, what a Card that asks does past them, and a count's plural.
func TestLinesInALanguage(t *testing.T) {
	c := Card{OnExceed: "owner",
		Grants: []Grant{{Action: "create_refund", Title: "Refund a payment", PerAction: []PerAction{{Quantity: "sum(amount)", Max: 4000, Unit: "EUR", Scale: 2}}}},
		Aggregates: []Aggregate{
			{Quantity: "sum(amount)", Limit: 30000, Window: "calendar_day", Unit: "EUR", Scale: 2},
			{Quantity: "count", Limit: 5, Window: "rolling_7d", Per: "invoice"},
		}}
	for l, want := range map[words.Lang][]string{
		words.EN: {"Refund a payment: up to €40 each; more asks you first", "€300 in total a day, then it asks you", "5 calls in any 7 days for each invoice, then it asks you"},
		words.DE: {"Refund a payment: bis zu 40\u00a0€ pro Aufruf; bei mehr wirst du zuerst gefragt", "300\u00a0€ insgesamt pro Tag, danach wirst du gefragt", "5 Aufrufe in jedem Zeitraum von 7 Tagen je invoice, danach wirst du gefragt"},
		words.NL: {"Refund a payment: tot €\u00a040 per aanroep; voor meer vraagt het je eerst", "€\u00a0300 in totaal per dag, daarna vraagt het je", "5 aanroepen in elke periode van 7 dagen per invoice, daarna vraagt het je"},
		words.PL: {"Refund a payment: do 40\u00a0€ na wywołanie; powyżej tego najpierw Cię zapyta", "300\u00a0€ łącznie dziennie, potem Cię zapyta", "5 wywołań w dowolnych 7 dniach dla każdej wartości invoice, potem Cię zapyta"},
	} {
		got, err := Lines(c, Alike(c.Grants), words.Of(l))
		want = append(want, noAnswer(mandate.UnsaidHoldExpiry, words.Of(l)))
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", l, got, want)
		}
	}
	// Polish's three forms of a count.
	pl := words.Of(words.PL)
	for n, want := range map[int64]string{1: "1 wywołanie dziennie", 3: "3 wywołania dziennie", 5: "5 wywołań dziennie", 12: "12 wywołań dziennie", 22: "22 wywołania dziennie"} {
		if got, _ := Calls(n, "calendar_day", pl); got != want {
			t.Errorf("pl Calls(%d) = %q, want %q", n, got, want)
		}
	}
}

// An amount, written in every language that has its words, reads back as the amount: with the language's own marks
// taken out (its currency, its gap, its thousands separator, its decimal mark) 1,234,567.89 is digits 123456789.
func TestAnAmountReadsBackInEveryLanguage(t *testing.T) {
	langs := []words.Lang{words.EN, words.DE, words.FR, words.ES, words.IT, words.PT, words.NL, words.PL}
	for tag := range words.EmailMore {
		langs = append(langs, words.Lang(tag))
	}
	for _, l := range langs {
		w := words.Of(l)
		mark := "."
		if w.DecimalComma {
			mark = ","
		}
		if w.Money.Thousands == mark {
			t.Errorf("%s: the thousands separator %q is the decimal mark", l, mark)
		}
		got := Money(123456789, "points", 2, w)
		rest := strings.TrimSpace(strings.ReplaceAll(got, "points", ""))
		i := strings.LastIndex(rest, mark)
		if i < 0 {
			t.Errorf("%s: %q has no decimal mark %q", l, got, mark)
			continue
		}
		whole, frac := rest[:i], rest[i+len(mark):]
		if w.Money.Thousands != "" {
			whole = strings.ReplaceAll(whole, w.Money.Thousands, "")
		}
		whole = strings.TrimSpace(strings.ReplaceAll(whole, " ", ""))
		if whole+frac != "123456789" || len(frac) != 2 {
			t.Errorf("%s: %q reads back as %q.%q, want 1234567.89", l, got, whole, frac)
		}
		// A currency's symbol and gap come out the same way.
		eur := Money(123456789, "EUR", 2, w)
		digits := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, eur)
		if digits != "123456789" || !strings.Contains(eur, "€") {
			t.Errorf("%s: %q is not the amount in euros", l, eur)
		}
	}
}

// A grant's openings and purchase rule are worded on the Card the owner signs,
// in every language: run 1's Card (each purchase asked, at most €5 and 3 a
// day, in stationery shops) reads word for word as its translators wrote it. A
// mode, currency, category or price reason with no words is an error, never a
// guessed line.
func TestAPurchaseRuleIsWorded(t *testing.T) {
	c := Card{Grants: []Grant{{Action: "browse_pay_vqdf", Title: "Pay a checkout",
		Opens:    []Opening{{Class: "money"}},
		Purchase: &Purchase{Mode: "ask_each_time", Currency: "EUR", PerPurchase: 500, PerDayCount: 3, Categories: []string{"stationery_stores_office_and_school_supply_stores"}}}},
		Aggregates: []Aggregate{{Quantity: "count", Limit: 10000, Window: "calendar_day"}}}
	want := map[words.Lang][2]string{
		words.EN: {"May move money", "Buys: asks you each time · up to €5 a purchase · 3 purchases a day · a purchase over a limit is refused · only these kinds of shop: stationery shops"},
		words.DE: {"Darf Geld bewegen", "Kauft: fragt dich jedes Mal · bis 5\u00a0€ pro Kauf · 3 Käufe pro Tag · ein Kauf über einer Grenze wird abgelehnt · nur diese Geschäftsarten: Schreibwarenläden"},
		words.FR: {"Peut déplacer de l'argent", "Achats : votre accord est demandé à chaque fois · jusqu'à 5\u00a0€ par achat · 3 achats par jour · un achat au-delà d'une limite est refusé · uniquement ces types de commerce : papeteries"},
		words.ES: {"Puede mover dinero", "Compras: te pregunta cada vez · hasta 5\u00a0€ por compra · 3 compras al día · una compra que supera un límite se rechaza · solo estos tipos de comercio: papelerías"},
		words.IT: {"Può spostare denaro", "Acquisti: ti chiede ogni volta · fino a 5\u00a0€ per acquisto · 3 acquisti al giorno · un acquisto oltre un limite viene rifiutato · solo questi tipi di negozio: cartolerie"},
		words.PT: {"Pode movimentar dinheiro", "Compras: pergunta-lhe sempre · até 5\u00a0€ por compra · 3 compras por dia · uma compra acima de um limite é recusada · só estes tipos de loja: papelarias"},
		words.NL: {"Mag geld verplaatsen", "Aankopen: vraagt het je elke keer · tot €\u00a05 per aankoop · 3 aankopen per dag · een aankoop boven een grens wordt geweigerd · alleen deze soorten winkels: kantoorboekhandels"},
		words.PL: {"Może przenosić pieniądze", "Zakupy: pyta Cię za każdym razem · do 5\u00a0€ za zakup · 3 zakupy dziennie · zakup ponad limit jest odrzucany · tylko te rodzaje sklepów: sklepy papiernicze"},
	}
	for lang, w := range want {
		lines, err := Lines(c, Alike(c.Grants), words.Of(lang))
		if err != nil {
			t.Fatalf("%s: %v", lang, err)
		}
		if len(lines) != 4 || lines[1] != w[0] || lines[2] != w[1] {
			t.Errorf("%s: %q", lang, lines)
		}
	}
	// The delivery address, as typed, never translated, after the rule's words.
	c.Grants[0].Purchase.DeliverTo = AddressLine("Acme SAS", "12 rue des Lilas", "", "69003", "Lyon", "", "FR")
	for lang, lead := range map[words.Lang]string{words.EN: "delivers only to: ", words.FR: "livre uniquement à : ", words.DE: "liefert nur an: ",
		words.ES: "solo entrega en: ", words.IT: "consegna solo a: ", words.PT: "entrega só em: ", words.NL: "levert alleen af op: ", words.PL: "dostarcza tylko na adres: "} {
		lines, err := Lines(c, Alike(c.Grants), words.Of(lang))
		if err != nil || !strings.HasSuffix(lines[2], " · "+lead+"Acme SAS, 12 rue des Lilas, 69003 Lyon, FR") {
			t.Errorf("%s: %q %v", lang, lines, err)
		}
	}
	// The buying profile: every address, who orders are for and what invoices
	// say, each as typed, after the address, in every language.
	p := c.Grants[0].Purchase
	p.DeliverTo = AddressesLine([]string{p.DeliverTo, AddressLine("", "4 Narva mnt", "", "10117", "Tallinn", "", "EE")})
	p.Buyer = BuyerLine("Ana Lind", "orders@example.com", "+33612345678")
	p.Invoice = InvoiceLine("Acme OÜ", AddressLine("", "4 Narva mnt", "", "10117", "Tallinn", "", "EE"), "EE101234567")
	for lang, leads := range map[words.Lang][4]string{
		words.EN: {"delivers only to: ", "orders in the name of: ", "invoices made out to: ", "buyer and invoice details are typed in at checkout, not checked against the shop's page"},
		words.FR: {"livre uniquement à : ", "commande au nom de : ", "factures établies au nom de : ", "les informations d'acheteur et de facture sont saisies au paiement, sans vérification sur la page du marchand"},
		words.DE: {"liefert nur an: ", "bestellt im Namen von: ", "Rechnungen ausgestellt auf: ", "Käufer- und Rechnungsangaben werden an der Kasse eingetragen, aber nicht mit der Seite des Shops abgeglichen"},
		words.PL: {"dostarcza tylko na adres: ", "zamawia w imieniu: ", "faktury na: ", "dane kupującego i faktury są wpisywane przy płatności, bez sprawdzania na stronie sklepu"},
	} {
		lines, err := Lines(c, Alike(c.Grants), words.Of(lang))
		want := " · " + leads[0] + "Acme SAS, 12 rue des Lilas, 69003 Lyon, FR | 4 Narva mnt, 10117 Tallinn, EE · " + leads[1] +
			"Ana Lind, orders@example.com, +33612345678 · " + leads[2] + "Acme OÜ, 4 Narva mnt, 10117 Tallinn, EE, EE101234567 · " + leads[3]
		if err != nil || !strings.HasSuffix(lines[2], want) {
			t.Errorf("%s: %q %v", lang, lines, err)
		}
	}
	// Typed in, not checked: said once, and in every language.
	for _, lang := range []words.Lang{words.EN, words.FR, words.DE, words.ES, words.IT, words.PT, words.NL, words.PL} {
		lines, err := Lines(c, Alike(c.Grants), words.Of(lang))
		if note := words.Of(lang).TypedNotChecked; err != nil || note == "" || strings.Count(lines[2], note) != 1 {
			t.Errorf("%s: %q %v", lang, lines, err)
		}
	}
	p.DeliverTo, p.Buyer, p.Invoice = AddressLine("Acme SAS", "12 rue des Lilas", "", "69003", "Lyon", "", "FR"), "", ""
	if got := AddressLine("Acme\nSAS", " 12  rue\tdes Lilas ", "", "69003", "Lyon", "", "FR"); got != "Acme SAS, 12 rue des Lilas, 69003 Lyon, FR" {
		t.Errorf("control characters and spaces: %q", got)
	}
	// Within limits, every limit, a price rule, and an opening scoped to a value.
	full := Purchase{Mode: "within_limits", Currency: "EUR", PerPurchase: 5000, PerDay: 20000, PerHour: 2, PerDayCount: 5,
		Categories: []string{"book_stores", "electronics_stores"}, PriceUpTo: 200, PriceFor: []string{"shipping", "tax"}}
	if got, err := PurchaseLine(full, words.Of(words.EN)); err != nil || got != "Buys within these limits without asking you · up to €50 a purchase · up to €200 a day · 5 purchases a day · "+
		"2 purchases in any hour · a purchase over a limit is refused · the first time at a shop where you haven't approved a purchase before, asks you · past KIFF's own safety stop for the day, asks you · may cost up to €2 more than shown, for shipping, tax · only these kinds of shop: bookshops, electronics shops" {
		t.Errorf("within limits: %q %v", got, err)
	}
	// The ways the owner allows, in their order, right after the mode, each in words and numbered, in every language:
	// a first Card's ways are signed with it, so they're never signed unseen. No ways: no line (every purchase asks).
	ways := Purchase{Mode: "within_limits", Currency: "EUR", PerPurchase: 500, Ways: []string{"card_on_page", "shop_system"}}
	if got, err := PurchaseLine(ways, words.Of(words.EN)); err != nil || got != "Buys within these limits without asking you · pays only these ways, in this order: "+
		"1. a payment card made just for this order, on the shop's page; 2. a payment card made just for this order, through the shop's own system · up to €5 a purchase · a purchase over a limit is refused · the first time at a shop where you haven't approved a purchase before, asks you · past KIFF's own safety stop for the day, asks you" {
		t.Errorf("ways: %q %v", got, err)
	}
	for _, lang := range []words.Lang{words.EN, words.FR, words.DE, words.ES, words.IT, words.PT, words.NL, words.PL} {
		w := words.Of(lang)
		for _, k := range mandate.PurchaseWays {
			one := ways
			one.Ways = []string{k}
			got, err := PurchaseLine(one, w)
			if v := w.PayWays[k]; err != nil || v == "" || v == words.Of(words.EN).PayWays[k] && lang != words.EN || !strings.Contains(got, w.PaysOnly("1. "+v)) {
				t.Errorf("%s, %s: %q %v", lang, k, got, err)
			}
		}
	}
	if got, err := PurchaseLine(Purchase{Mode: "within_limits", Currency: "EUR", PerPurchase: 500}, words.Of(words.EN)); err != nil || strings.Contains(got, "pays only") {
		t.Errorf("no ways: %q %v", got, err)
	}
	if got, err := PurchaseLine(Purchase{Mode: "within_limits", Currency: "EUR", Ways: []string{"asking"}}, words.Of(words.EN)); err == nil || !strings.Contains(err.Error(), `"asking"`) {
		t.Errorf("a way with no words: %q %v", got, err)
	}
	if got, err := PurchaseLine(Purchase{Mode: "ask_each_time", Currency: "EUR", PerDayCount: 22, Categories: []string{"book_stores"}}, words.Of(words.PL)); err != nil || !strings.Contains(got, "22 zakupy dziennie") {
		t.Errorf("pl, 22: %q %v", got, err)
	}
	if got, err := PurchaseLine(Purchase{Mode: "ask_each_time", Currency: "EUR", PerDayCount: 12, Categories: []string{"book_stores"}}, words.Of(words.PL)); err != nil || !strings.Contains(got, "12 zakupów dziennie") {
		t.Errorf("pl, 12: %q %v", got, err)
	}
	scoped := Card{Grants: []Grant{{Action: "change_client_invoice_status", Opens: []Opening{{Class: "irreversible", Argument: "status", Value: "finalize"}}}}}
	if lines, err := Lines(scoped, nil, words.Of(words.EN)); err != nil || lines[1] != "May do what can't be undone · only when status is finalize" {
		t.Errorf("a scoped opening: %q %v", lines, err)
	}
	for _, bad := range []Purchase{
		{Mode: "sometimes", Currency: "EUR", Categories: []string{"book_stores"}},
		{Mode: "ask_each_time", Currency: "XXQ", Categories: []string{"book_stores"}},
		{Mode: "ask_each_time", Currency: "EUR", Categories: []string{"casinos"}},
		{Mode: "ask_each_time", Currency: "EUR", Categories: []string{"book_stores"}, PriceUpTo: 100, PriceFor: []string{"tips"}},
	} {
		if got, err := PurchaseLine(bad, words.Of(words.EN)); err == nil {
			t.Errorf("worded %+v as %q", bad, got)
		}
		if _, err := Lines(Card{Grants: []Grant{{Action: "pay", Purchase: &bad}}}, nil, words.Of(words.EN)); err == nil {
			t.Errorf("a Card with %+v has lines", bad)
		}
	}
	if _, err := Lines(Card{Grants: []Grant{{Action: "pay", Opens: []Opening{{Class: "everything"}}}}}, nil, words.Of(words.EN)); err == nil {
		t.Error("an opening with no words has lines")
	}
}

// A grant's scope is on its line, so the owner sees who a mail may go to before
// they sign: every value, in the Card's order, in full. A mail's recipients
// read "only to:"; another parameter reads as its opening's scope does, "only
// when" for one value and "one of" for more. A scope with no values is an
// error, never a line (door send, 30 Nov: no app showed a Card's recipients).
func TestAGrantsScopeIsOnItsLine(t *testing.T) {
	long := strings.Repeat("a", 60) + "@desk.example"
	mail := Grant{Action: "door_send_x1", Title: "Send an email", Resources: &Resources{Parameter: "to", Values: []string{"sandbox-operator@desk.example", "b@y.example", long}}}
	sheet := Grant{Action: "append_row_x1", Title: "Add a row", Resources: &Resources{Parameter: "spreadsheet_id", Values: []string{"1AbC"}}}
	sheets := Grant{Action: "read_rows_x1", Title: "Read rows", Resources: &Resources{Parameter: "spreadsheet_id", Values: []string{"1AbC", "2DeF"}}}
	c := Card{Grants: []Grant{mail, sheet, sheets}, Aggregates: []Aggregate{{Quantity: "count", Limit: 5, Window: "calendar_day"}}}
	for l, want := range map[words.Lang][]string{
		words.EN: {"Send an email · only to: sandbox-operator@desk.example, b@y.example, " + long, "Add a row · only when spreadsheet_id is 1AbC", "Read rows · only when spreadsheet_id is one of: 1AbC, 2DeF", "5 calls a day, then calls are refused"},
		words.FR: {"Send an email · uniquement à : sandbox-operator@desk.example, b@y.example, " + long, "Add a row · uniquement si spreadsheet_id vaut 1AbC", "Read rows · uniquement si spreadsheet_id vaut l'une de ces valeurs : 1AbC, 2DeF"},
		words.DE: {"Send an email · nur an: sandbox-operator@desk.example, b@y.example, " + long, "Add a row · nur wenn spreadsheet_id 1AbC ist", "Read rows · nur wenn spreadsheet_id eines davon ist: 1AbC, 2DeF"},
	} {
		got, err := Lines(c, Alike(c.Grants), words.Of(l))
		if err != nil || !slices.Equal(got[:len(want)], want) {
			t.Errorf("%s:\n got %q\nwant %q (%v)", l, got, want, err)
		}
	}
	// Every language has both, with the whole list in it.
	for _, l := range []words.Lang{words.EN, words.DE, words.FR, words.ES, words.IT, words.PT, words.NL, words.PL} {
		w := words.Of(l)
		if w.OnlyTo == nil || w.OnlyOneOf == nil || !strings.HasSuffix(w.OnlyTo("a@x, b@y"), "a@x, b@y") || !strings.HasSuffix(w.OnlyOneOf("p", "1, 2"), "1, 2") {
			t.Errorf("%s: a scope's words don't end with its whole list", l)
		}
	}
	if _, err := Lines(Card{Grants: []Grant{{Action: "door_send_x1", Resources: &Resources{Parameter: "to"}}}}, nil, en); err == nil {
		t.Error("a scope with no values got a line")
	}
}

// A value that reads like another is shown as the string KIFF matches: a
// Cyrillic "а" in a recipient, or a character with no width, is escaped,
// never drawn as a letter, so the owner can't sign for an address they can't
// tell apart from the one they meant. Twenty recipients are all on the line,
// none cut.
func TestAScopesValuesReadAsTheStringKIFFMatches(t *testing.T) {
	for in, want := range map[string]string{
		"sandbox-operator@desk.example":       "sandbox-operator@desk.example",
		"s\u0430ndbox-operator@desk.example":  `s\u0430ndbox-operator@desk.example`,
		"sandbox\u200b-operator@desk.example": `sandbox\u200B-operator@desk.example`,
		`a\u0430@x.example`:                   `a\\u0430@x.example`,
		"x\U0001F600@y.example":               `x\U0001F600@y.example`,
		"a@x.example, b@y.example":            `a@x.example\u002C b@y.example`,
	} {
		if got := Escaped(in); got != want {
			t.Errorf("Escaped(%q) = %q, want %q", in, got, want)
		}
	}
	look, err := Lines(Card{Grants: []Grant{{Action: "door_send_x1", Title: "Send an email", Resources: &Resources{Parameter: "to", Values: []string{"s\u0430ndbox-operator@desk.example"}}}}}, nil, en)
	if err != nil || look[0] != `Send an email · only to: s\u0430ndbox-operator@desk.example` {
		t.Errorf("a look-alike recipient on its line: %q %v", look, err)
	}
	one, err := Lines(Card{Grants: []Grant{{Action: "read_rows_x1", Title: "Read rows", Resources: &Resources{Parameter: "sheet\u0430", Values: []string{"a, b", "c"}}}}}, nil, en)
	if err != nil || one[0] != `Read rows · only when sheet\u0430 is one of: a\u002C b, c` {
		t.Errorf("a value with a comma, and its parameter: %q %v", one, err)
	}
	// A parameter's name is the vendor's: a right-to-left override in it is written out, so the values after it stay in
	// order as drawn. A "to" that isn't a mail address (a currency, a date) reads as any other scope, never as recipients.
	rtl, err := Lines(Card{Grants: []Grant{{Action: "convert_x1", Title: "Convert", Resources: &Resources{Parameter: "id\u202e", Values: []string{"1", "2"}}},
		{Action: "convert_x2", Title: "Change currency", Resources: &Resources{Parameter: "to", Values: []string{"EUR"}}},
		{Action: "send_x3", Title: "Send", Resources: &Resources{Parameter: "to", Values: []string{"a@x.example", "EUR"}}}}}, nil, en)
	if err == nil && rtl[2] != "Send · only when to is one of: a@x.example, EUR" {
		t.Errorf("a mixed list read as recipients: %q", rtl[2])
	}
	if err != nil || rtl[0] != `Convert · only when id\u202E is one of: 1, 2` || rtl[1] != "Change currency · only when to is EUR" {
		t.Errorf("a parameter's override, and a to that isn't an address: %q %v", rtl, err)
	}
	var many []string
	for i := 0; i < 20; i++ {
		many = append(many, fmt.Sprintf("operator-%02d@desk.example", i))
	}
	got, err := Lines(Card{Grants: []Grant{{Action: "door_send_x1", Title: "Send an email", Resources: &Resources{Parameter: "to", Values: many}}}}, nil, en)
	if err != nil || got[0] != "Send an email · only to: "+strings.Join(many, ", ") {
		t.Errorf("twenty recipients: %q %v", got, err)
	}
}

// A tool's title is the vendor's: a direction mark in it (an override, an
// isolate) is dropped from the line, so it can't reorder the recipients after
// it, which the owner would then read as another address.
func TestATitlesDirectionMarksNeverReorderTheScope(t *testing.T) {
	for _, mark := range []string{"\u202e", "\u2067", "\u200f", "\u061c"} {
		g := Grant{Action: "door_send_x1", Title: "Send an email " + mark, Resources: &Resources{Parameter: "to", Values: []string{"moc.elpmaxe@nimda"}}}
		got, err := Lines(Card{Grants: []Grant{g}}, nil, en)
		if err != nil || got[0] != "Send an email · only to: moc.elpmaxe@nimda" {
			t.Errorf("a title with %q: %q %v", mark, got, err)
		}
	}
	if got := Name("a_x1", "Pay\nnow"); got != "Pay now" {
		t.Errorf("a control character in a title: %q", got)
	}
}

// Invariant: KIFF's safety ceiling (origin "guard") is said on the Card once, in words with no figure, in every language, with what happens past it on that Card; the owner's own count beside it reads as before
// Category: words
// Attack: a Card holds a stop the person never set and never reads it, so the first they hear of it is a call it stops (d-2026-12-05-send-words-shown); or the Card shows "10,000 calls a day", a count the owner ruled out (d-2026-12-09-owner-protect-job)
// Refused: Lines writes KiffStopAsks on a Card that comes home and KiffStopRefused on one that refuses, after the limits, never a digit of the ceiling, in every Card language
func TestLinesSayKIFFsSafetyStopInWords(t *testing.T) {
	grants := []Grant{{Action: "browse_pay", Title: "Pay"}}
	aggs := []Aggregate{
		{Quantity: "count", Limit: 200, Window: "calendar_day"},
		{Quantity: "count", Limit: 10000, Window: "calendar_day", Origin: "guard"},
	}
	got, err := Lines(Card{OnExceed: "owner", Grants: grants, Aggregates: aggs}, nil, en)
	want := []string{"Pay", "200 calls a day, then it asks you", en.KiffStopAsks, defaultWait}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %q %v\nwant %q", got, err, want)
	}
	got, err = Lines(Card{OnExceed: "refuse", Grants: grants, Aggregates: aggs}, nil, en)
	if want := []string{"Pay", "200 calls a day, then calls are refused", en.KiffStopRefused}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("on a Card that refuses: got %q %v\nwant %q", got, err, want)
	}
	// Every language a Card's lines are served in: the apps' eight, the
	// e-mails' others, and the regional variants.
	langs := slices.Clone(words.All)
	for code := range words.EmailMore {
		langs = append(langs, words.Lang(code))
	}
	for code := range words.EmailVariants {
		langs = append(langs, words.Lang(code))
	}
	for _, lang := range langs {
		w := words.Of(lang)
		for _, c := range []struct {
			onExceed, line string
			wait           bool
		}{{"owner", w.KiffStopAsks, true}, {"refuse", w.KiffStopRefused, false}} {
			got, err := Lines(Card{OnExceed: c.onExceed, Grants: grants, Aggregates: aggs[1:]}, nil, w)
			// A Card that asks only past KIFF's stop still says how long it waits.
			want := []string{"Pay", c.line}
			if c.wait {
				want = append(want, noAnswer(0, w))
			}
			if err != nil || len(got) != len(want) || got[1] != c.line || c.line == "" || (c.wait && got[2] != want[2]) {
				t.Errorf("%s, %s: a guard alone reads %q %v, want %q", lang, c.onExceed, got, err, want)
			}
			for _, l := range got {
				if l != noAnswer(0, w) && strings.ContainsAny(l, "0123456789") {
					t.Errorf("%s: the Card shows the ceiling's figure: %q", lang, l)
				}
			}
		}
		if w.KiffStopAsks == w.KiffStopRefused {
			t.Errorf("%s: the stop reads the same whether it asks or refuses: %q", lang, w.KiffStopAsks)
		}
		// It's KIFF that asks there, once for the day, and never each call after.
		if !strings.Contains(w.KiffStopAsks, "KIFF") {
			t.Errorf("%s: the stop doesn't say that KIFF asks: %q", lang, w.KiffStopAsks)
		}
	}
}

// Only different actions that read as one name add their words: one action
// on two Cards read together is the same tool, and reads as itself.
func TestAlikeIsDifferentActionsOnly(t *testing.T) {
	refund := Grant{Action: "create_refund", Title: "Refund a payment"}
	if got := Alike([]Grant{refund, refund}); len(got) != 0 {
		t.Errorf("one action twice: %v", got)
	}
	other := Grant{Action: "issue_refund", Title: "Refund a payment"}
	if got := Alike([]Grant{refund, refund, other}); !got["refund a payment"] || len(got) != 1 {
		t.Errorf("two actions, one name: %v", got)
	}
}

// The install sheet's after view of a Card that refuses every money call,
// in French: its grant's name and the one line, never the per-call figure or
// that it may move money.
func TestARefusedCardInFrench(t *testing.T) {
	c := Card{OnExceed: "refuse",
		Grants: []Grant{{Action: "stripe_refund", Title: "Stripe refund",
			PerAction: []PerAction{{Quantity: "sum(amount)", Max: 20400, Unit: "EUR", Scale: 2}},
			Opens:     []Opening{{Class: mandate.ClassMoney}}}},
		Aggregates: []Aggregate{{Quantity: "count", Limit: 0, Window: "calendar_day"}},
	}
	got, err := Lines(c, Alike(c.Grants), words.Of(words.FR))
	if err != nil || !slices.Equal(got, []string{"Stripe refund", "Chaque appel est refusé"}) {
		t.Errorf("fr: %q %v", got, err)
	}
}

// defaultWait is KIFF's default wait as a Card that asks says it.
const defaultWait = "If you don't answer within 10 minutes, nothing is done."

// A Card that asks says how long a call waits for the owner's answer, KIFF's default included: the owner is never left
// to guess when an unanswered call is refused. A Card that refuses says none.
func TestACardThatAsksSaysKIFFsDefaultWait(t *testing.T) {
	asks := Card{OnExceed: "owner", Aggregates: []Aggregate{{Quantity: "count", Limit: 5, Window: "calendar_day"}}}
	if got, _ := Lines(asks, nil, en); !slices.Contains(got, defaultWait) {
		t.Errorf("a Card that asks, KIFF's default wait: %q", got)
	}
	asks.HoldFor = 2 * time.Hour
	if got, _ := Lines(asks, nil, en); slices.Contains(got, defaultWait) || len(got) != 2 {
		t.Errorf("a Card with its own wait says that one alone: %q", got)
	}
	refuses := Card{OnExceed: "refuse", Aggregates: []Aggregate{{Quantity: "count", Limit: 5, Window: "calendar_day"}}}
	if got, _ := Lines(refuses, nil, en); slices.Contains(got, defaultWait) {
		t.Errorf("a Card that refuses says no wait: %q", got)
	}
}

package words

import (
	"strconv"
	"strings"
	"time"
)

// planLang is one language's plan lines: Line, Downgrade and BilledBy are
// templates ({n} the credits, {name} the tier, {date} the renewal), and the
// number is written with the language's own grouping and digits.
type planLang struct {
	sep      string // the thousands separator
	minGroup int    // the fewest digits that get a separator: 5 writes 3000 but 12 000
	digits   string // the language's ten digits, when it doesn't write 0-9
	line     string
	noRoll   string
	upgrade  string
	down     string
	google   string
	apple    string
	date     func(t time.Time) string
}

func (p planLang) number(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) >= p.minGroup {
		for i := len(s) - 3; i > 0; i -= 3 {
			s = s[:i] + p.sep + s[i:]
		}
	}
	if p.digits != "" {
		ds := []rune(p.digits)
		var b strings.Builder
		for _, r := range s {
			if r >= '0' && r <= '9' {
				b.WriteRune(ds[r-'0'])
			} else {
				b.WriteRune(r)
			}
		}
		s = b.String()
	}
	return s
}

func (p planLang) words() PlanWords {
	return PlanWords{
		Line:       func(credits int64) string { return strings.ReplaceAll(p.line, "{n}", p.number(credits)) },
		NoRollover: p.noRoll,
		Upgrade:    p.upgrade,
		Downgrade: func(name string, at time.Time) string {
			return strings.NewReplacer("{name}", name, "{date}", p.date(at)).Replace(p.down)
		},
		BilledBy: func(store string) string {
			if store == "google" {
				return p.google
			}
			return p.apple
		},
	}
}

// monthsDate writes a date as KIFF's emails do in that language: "2 Jan 2027", with
// the day's dot where the language has one, or year first where the language
// writes it so (YearFirst). The date is the one the caller passes,
// in the zone the caller chose.
func monthsDate(l Lang) func(time.Time) string {
	return func(t time.Time) string {
		w := Of(l)
		if d := w.YearFirst.date(t, w.Months, true); d != "" {
			return d
		}
		return w.Day(t.Day()) + " " + w.Months[t.Month()-1] + " " + strconv.Itoa(t.Year())
	}
}

func ymdDate(y, m, d string) func(time.Time) string {
	return func(t time.Time) string {
		return strconv.Itoa(t.Year()) + y + strconv.Itoa(int(t.Month())) + m + strconv.Itoa(t.Day()) + d
	}
}

const (
	nbsp  = " "
	nnbsp = " "
)

// The plan words in KIFF's eight languages beyond English, and in the app languages
// beyond the eight (by the tag PlanWordsFor reads: "pt-BR", "zh" for zh-Hant, "sr"
// for sr-Latn). Each "credits a month" is the app's own (billing.tafs_kiff_one_person_every),
// and each speaks to the owner as that language's app does.
var planLangsIn = map[Lang]planLang{
	DE: {sep: ".", minGroup: 4, line: "{n} Credits im Monat",
		noRoll:  "Ungenutzte Monats-Credits verfallen am Monatsende. Pakete verfallen nie.",
		upgrade: "Deine neuen Monats-Credits gelten ab jetzt. Sie ersetzen, was von deinen jetzigen Credits übrig ist. Pakete bleiben.",
		down:    "Du wechselst bei deiner nächsten Verlängerung am {date} zu {name}. Bis dahin behältst du deine jetzigen Credits.",
		google:  "Dein Tarif wird über Google Play abgerechnet. Ändere ihn in der tafs-App auf Android.",
		apple:   "Dein Tarif wird über den App Store abgerechnet. Ändere ihn in der tafs-App auf deinem iPhone oder iPad.",
		date:    monthsDate(DE)},
	FR: {sep: nnbsp, minGroup: 4, line: "{n} crédits par mois",
		noRoll:  "Les crédits mensuels non utilisés expirent à la fin du mois. Les packs n'expirent jamais.",
		upgrade: "Vos nouveaux crédits mensuels commencent maintenant. Ils remplacent ce qu'il reste de vos crédits actuels. Les packs restent.",
		down:    "Vous passerez à {name} à votre prochain renouvellement, le {date}. D'ici là, vous gardez vos crédits actuels.",
		google:  "Votre forfait est facturé par Google Play. Modifiez-le dans l'app tafs sur Android.",
		apple:   "Votre forfait est facturé par l'App Store. Modifiez-le dans l'app tafs sur votre iPhone ou iPad.",
		date:    monthsDate(FR)},
	ES: {sep: ".", minGroup: 5, line: "{n} créditos al mes",
		noRoll:  "Los créditos mensuales que no uses vencen a fin de mes. Los paquetes no vencen nunca.",
		upgrade: "Tus nuevos créditos mensuales empiezan ahora. Sustituyen lo que queda de tus créditos actuales. Los paquetes se mantienen.",
		down:    "Pasarás a {name} en tu próxima renovación, el {date}. Hasta entonces conservas tus créditos actuales.",
		google:  "Tu plan lo factura Google Play. Cámbialo en la app tafs de Android.",
		apple:   "Tu plan lo factura el App Store. Cámbialo en la app tafs de tu iPhone o iPad.",
		date:    monthsDate(ES)},
	IT: {sep: ".", minGroup: 4, line: "{n} crediti al mese",
		noRoll:  "I crediti mensili non usati scadono a fine mese. I pacchetti non scadono mai.",
		upgrade: "I tuoi nuovi crediti mensili partono da ora. Sostituiscono quel che resta dei crediti attuali. I pacchetti restano.",
		down:    "Passerai a {name} al prossimo rinnovo, il {date}. Fino ad allora mantieni i crediti attuali.",
		google:  "Il tuo piano è fatturato da Google Play. Cambialo nell'app tafs su Android.",
		apple:   "Il tuo piano è fatturato dall'App Store. Cambialo nell'app tafs sul tuo iPhone o iPad.",
		date:    monthsDate(IT)},
	PT: {sep: nbsp, minGroup: 5, line: "{n} créditos por mês",
		noRoll:  "Os créditos mensais não usados expiram no fim do mês. Os pacotes nunca expiram.",
		upgrade: "Os seus novos créditos mensais começam agora. Substituem o que resta dos seus créditos atuais. Os pacotes mantêm-se.",
		down:    "Passa para {name} na próxima renovação, a {date}. Até lá, mantém os seus créditos atuais.",
		google:  "O seu plano é faturado pelo Google Play. Altere-o na app tafs no Android.",
		apple:   "O seu plano é faturado pela App Store. Altere-o na app tafs no seu iPhone ou iPad.",
		date:    monthsDate(PT)},
	NL: {sep: ".", minGroup: 4, line: "{n} credits per maand",
		noRoll:  "Ongebruikte maandcredits vervallen aan het eind van de maand. Pakketten vervallen nooit.",
		upgrade: "Je nieuwe maandcredits gaan nu in. Ze vervangen wat er over is van je huidige credits. Pakketten blijven.",
		down:    "Je gaat bij je volgende verlenging, op {date}, over naar {name}. Tot dan houd je je huidige credits.",
		google:  "Je abonnement wordt via Google Play gefactureerd. Wijzig het in de tafs-app op Android.",
		apple:   "Je abonnement wordt via de App Store gefactureerd. Wijzig het in de tafs-app op je iPhone of iPad.",
		date:    monthsDate(NL)},
	PL: {sep: nbsp, minGroup: 5, line: "{n} kredytów miesięcznie",
		noRoll:  "Niewykorzystane kredyty miesięczne wygasają z końcem miesiąca. Pakiety nie wygasają nigdy.",
		upgrade: "Twoje nowe kredyty miesięczne obowiązują od teraz. Zastępują to, co zostało z obecnych kredytów. Pakiety zostają.",
		down:    "Przejdziesz na {name} przy następnym odnowieniu, {date}. Do tego czasu zachowujesz obecne kredyty.",
		google:  "Twój plan rozlicza Google Play. Zmienisz go w aplikacji tafs na Androidzie.",
		apple:   "Twój plan rozlicza App Store. Zmienisz go w aplikacji tafs na iPhonie lub iPadzie.",
		date:    monthsDate(PL)},
}

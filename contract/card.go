package contract

import "time"

// The Card as a draft or an issue sends it to KIFF (POST /v1/mandates, POST /v1/me/agent-drafts' cards): what the
// draft tool builds and KIFF's API decodes, one type for both. Amounts are in the unit the action's amount names
// (minor units for money), counts are whole numbers, and a window is one of KIFF's ("calendar_day", "rolling_1h"…).
type Card struct {
	ID      string `json:"id"`
	Subject string `json:"subject"`
	// Subjects shares the Card (the mandates design amendment): every holder, the
	// first being subject. Omitted, a reissue keeps the Card's holders
	// when subject is its first one.
	Subjects    []string        `json:"subjects,omitempty"`
	Domain      string          `json:"domain,omitempty"`
	Environment string          `json:"environment,omitempty"`
	Grants      []CardGrant     `json:"grants"`
	Aggregates  []CardAggregate `json:"aggregates"`
	ValidFrom   *time.Time      `json:"valid_from,omitempty"`
	ValidUntil  *time.Time      `json:"valid_until,omitempty"`
	Location    string          `json:"location,omitempty"`
	RevokedAt   *time.Time      `json:"revoked_at,omitempty"`
	// OnExceed is what happens to work outside the Card: "owner" holds
	// it for the owner, "refuse" refuses it (the mandates design amendment). Omitted
	// on a new Card means owner; omitted on a reissue keeps the Card's
	// current policy, so an older client cannot change it by accident.
	OnExceed string `json:"on_exceed,omitempty"`
	// HoldExpiry is how long work held for the owner waits for an answer
	// before it is refused, as a duration such as "10m" or
	// "24h". Omitted on a new Card means 10 minutes; omitted on a reissue
	// keeps the Card's current value.
	HoldExpiry string `json:"hold_expiry,omitempty"`
	// Title is the Card's name for people, such as "Refunds on Stripe".
	// Plain text, at most 60 characters. Omitted on a reissue
	// keeps the Card's current title.
	Title string `json:"title,omitempty"`
	// KindsSaid is the digest of the kinds the Card lowers, as KIFF answered
	// it with the Card's lines ("kinds_said"): each grant whose kind is below
	// its tool's class, with that class, so the "You said…" lines the owner
	// read are the ones they sign. A Card issued with a lowered kind carries
	// it, or isn't issued; one that lowers none needs none.
	KindsSaid string `json:"kinds_said,omitempty"`
}

// CardGrant is one action a Card allows, with what limits that action alone.
type CardGrant struct {
	Action       string   `json:"action"`
	EntityStates []string `json:"entity_states,omitempty"`
	// PerActionMax caps one action under this grant, e.g.
	// [{"quantity":"sum(amount_cents)","max":50000}] for "up to €500
	// each" (the mandates design amendment, per-action limits).
	PerActionMax []CardPerAction `json:"per_action_max,omitempty"`
	// Resources limits the grant to named resources, e.g.
	// {"parameter":"order_id","values":["ord_123"]}.
	Resources *CardResources `json:"resources,omitempty"`
	// NextSteps names the answers besides approve and reject that the
	// owner may give when a call under this grant is held, e.g.
	// ["return_first", "proof_first"]. The agent reads the chosen one.
	NextSteps []string `json:"next_steps,omitempty"`
	// Opens are the categories the owner opens on this action (K4):
	// [{"class":"irreversible","argument":"status","value":"finalize"}].
	Opens []CardOpening `json:"opens,omitempty"`
	// Purchase is how a purchase under this grant is decided (Thune):
	// {"mode":"within_limits","currency":"EUR","per_purchase":5000,...}.
	Purchase *CardPurchase `json:"purchase,omitempty"`
	// Kind is the class the owner signed for the action's tool: write,
	// irreversible or delete. KIFF gates each call on it, never below the
	// floor the gateway reads from its tables for that call.
	Kind string `json:"kind,omitempty"`
	// KindFrom is where the kind shown came from: reviewed, app, guess or
	// person. For the apps to draw; KIFF never decides on it.
	KindFrom string `json:"kind_from,omitempty"`
	// SaidOf is there beside the kind "write" where the person also said that nobody else can see what the tool does, and that it
	// isn't billed and starts nothing elsewhere: the digest of the tool that they said it of. A tool that changed has another, and
	// its calls ask again. Only the person's own yes puts it on a Card. Beside the kind "read" from "app" it's the digest of a look
	// that its app marks as one: KIFF writes it on a draft, and the yes to that Card lets that tool's calls go.
	SaidOf string `json:"said_of,omitempty"`
}

// CardPerAction caps one call: sum(<parameter>) at most Max.
type CardPerAction struct {
	Quantity string `json:"quantity"`
	Max      int64  `json:"max"`
}

// CardAggregate is a total over a window: count or sum(<parameter>), at most Limit.
type CardAggregate struct {
	Quantity string `json:"quantity"`
	Limit    int64  `json:"limit"`
	Window   string `json:"window"`
	Measure  string `json:"measure,omitempty"`
	// Per names a string parameter: the limit is for each of its values
	// apart ("1 a week per invoice"). Empty is one limit for every call.
	Per string `json:"per,omitempty"`
	// Actions, when set, are the only actions whose calls the total counts
	// ("3 refunds a day"): each one the Card grants, each once, as the
	// grant writes it. Empty counts every call of the Card. KIFF's own
	// safety ceiling is never for some actions.
	Actions []string `json:"actions,omitempty"`
	// Origin says whose total it is: "owner" (omitted) is a limit the
	// owner chose; "guard" is KIFF's own safety ceiling on a Card whose
	// other rules bind, exactly 10,000 calls a calendar day, for no item.
	// A guard is enforced like any total and signed with the Card; only its
	// words differ.
	Origin string `json:"origin,omitempty"`
}

// CardOpening is a category the owner opens on an action (money, delete, irreversible), maybe for one argument value.
type CardOpening struct {
	Class    string `json:"class"`
	Argument string `json:"argument,omitempty"`
	Value    string `json:"value,omitempty"`
	// Within, on a money opening only, says the owner signed the Card
	// reading that a money call runs on its own within the Card's bounds.
	// Without it, each money call asks its owner, as every money Card
	// signed before those words did.
	Within bool `json:"within,omitempty"`
}

// CardPurchase is a grant's purchase rule as a Card body carries it,
// amounts in the currency's minor units.
type CardPurchase struct {
	Mode        string `json:"mode"`
	Currency    string `json:"currency"`
	PerPurchase int64  `json:"per_purchase,omitempty"`
	PerDay      int64  `json:"per_day,omitempty"`
	PerHour     int    `json:"purchases_per_hour,omitempty"`
	PerDayCount int    `json:"purchases_per_day,omitempty"`
	// PerWeek and PerMonth are totals over the last 7 and the last 30 days.
	PerWeek  int64 `json:"per_week,omitempty"`
	PerMonth int64 `json:"per_month,omitempty"`
	// AloneUpTo is the most a purchase may charge without asking, in mode
	// asks_above alone: above it, or past a total, it asks.
	AloneUpTo  int64          `json:"alone_up_to,omitempty"`
	Categories []string       `json:"categories,omitempty"`
	PriceRule  *CardPriceRule `json:"price_rule,omitempty"`
	// DeliverTo is the one address a purchase under this rule may be
	// delivered to: the owner's, signed with the Card. A checkout whose
	// shipping fields don't match it is refused; one with none read is too.
	DeliverTo *CardAddress `json:"deliver_to,omitempty"`
	// DeliverAlso are the Card's other delivery addresses, at most 4, each
	// signed as DeliverTo is: a checkout may ship to any one of them. Only
	// beside a DeliverTo, each once.
	DeliverAlso []CardAddress `json:"deliver_also,omitempty"`
	// Shops are the hosts of the shops this rule's purchases are for, at most 20, with no "www." in front and none a domain that many
	// shops share: a page is at one on its host or one under it (OnSites). Signed with the Card. None names no shop, and never any.
	Shops []string `json:"shops,omitempty"`
	// Buyer is who orders under this rule are in the name of, and the email
	// the shop writes to (tafs's buying profile).
	Buyer *CardBuyer `json:"buyer,omitempty"`
	// Invoice is what the shop's invoice says.
	Invoice *CardInvoice `json:"invoice,omitempty"`
	// Ways are the ways a purchase under this rule may be paid, in the
	// owner's order: shop_system, card_on_page, chrome_ready, shop_page
	// (tafs's contracts/payment-ways.json). Signed with the Card.
	Ways []string `json:"ways,omitempty"`
}

// CardBuyer is who a purchase rule's orders are in the name of.
type CardBuyer struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Phone string `json:"phone,omitempty"`
}

// CardInvoice is what a purchase rule's invoices say: a company's carries its
// VAT number.
type CardInvoice struct {
	Name      string      `json:"name"`
	Address   CardAddress `json:"address"`
	VATNumber string      `json:"vat_number,omitempty"`
}

// CardAddress is a delivery address as the owner gave it.
type CardAddress struct {
	Name       string `json:"name,omitempty"`
	Line1      string `json:"line1"`
	Line2      string `json:"line2,omitempty"`
	PostalCode string `json:"postal_code"`
	City       string `json:"city"`
	Region     string `json:"region,omitempty"`
	Country    string `json:"country"`
}

type CardPriceRule struct {
	UpTo int64    `json:"up_to"`
	For  []string `json:"for"`
}

// CardResources limits a grant to the named values of one string parameter.
type CardResources struct {
	Parameter string   `json:"parameter"`
	Values    []string `json:"values"`
}

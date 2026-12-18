package offering

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/switches"
)

func catalog(t *testing.T) []Item {
	t.Helper()
	c, err := packs.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	return Catalog(c)
}

func reader(store switches.Store) On {
	r := &switches.Reader{Store: store, Now: time.Now}
	return func(name string) bool { return r.On(context.Background(), name) }
}

func ids(items []Item) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

func same(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Before any operator changes it, what's on sale is exactly what KIFF's
// checkouts sell, cell by cell: every plan and pack of credits on the web,
// the plans and packs in the stores, the first month pack only on Google
// Play, and the old packs of tasks nowhere.
func TestOnSaleStartsAsWhatLiveSells(t *testing.T) {
	on := reader(&switches.MemoryStore{})
	want := map[Channel][]string{
		Web:   {Solo, SoloPlus, SoloMax, Company, "credits-500", "credits-1500"},
		Apple: {Solo, SoloPlus, SoloMax, "credits-500", "credits-1500"},
		// The First month pack is off since 4 December: the owner's decision.
		Google: {Solo, SoloPlus, SoloMax, "credits-500", "credits-1500"},
	}
	items := catalog(t)
	for _, ch := range Channels {
		if got := ids(Offered(items, on, Request{Channel: ch})); !same(got, want[ch]) {
			t.Errorf("%s: %v, want %v", ch, got, want[ch])
		}
	}
	// A cell that starts on is a store's or the web's real product.
	for item, cells := range seed {
		for ch, start := range cells {
			if !start {
				continue
			}
			found := false
			for _, it := range items {
				if it.ID == item && it.SoldIn(ch) {
					found = true
				}
			}
			if !found {
				t.Errorf("%s starts on sale in %s, which has no product for it", item, ch)
			}
		}
	}
}

// Each cell that starts on names its own product in that channel, the one
// its checkout charges: the web's is a Stripe price's lookup key from the
// pinned table, a store's is that store's product id.
func TestOnCellsNameTheirProduct(t *testing.T) {
	c, err := packs.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{Company: billing.PriceTeamMonthly}
	for _, p := range c.Packs {
		if p.Credits > 0 {
			want[p.ID] = p.StripePrice
		}
	}
	for _, it := range Catalog(c) {
		w, ok := want[it.ID]
		if it.Kind == Plan && it.ID != Company {
			w, ok = billing.WebPlanPrice(it.ID)
		}
		on, _ := Seeded(it.ID, Web)
		if !on {
			continue
		}
		if !ok || w == "" || it.Products[Web] != w {
			t.Errorf("%s is on sale on the web as %q, want the pinned %q", it.ID, it.Products[Web], w)
		}
	}
}

// A cell with no product is never offered, even with its switch on: the
// switch alone can't put on sale what the channel can't charge for.
func TestNoProductNeverOffered(t *testing.T) {
	items := []Item{{ID: "credits-500", Kind: Pack, Products: map[Channel]string{Apple: "a"}}}
	all := func(string) bool { return true }
	if got := Offered(items, all, Request{Channel: Web}); len(got) != 0 {
		t.Errorf("offered on the web with no web product: %v", ids(got))
	}
	if IsOffered(items, all, Request{Channel: Web}, "credits-500") {
		t.Error("IsOffered says yes with no web product")
	}
}

// The old packs of tasks are items, sold nowhere, so an old receipt still
// finds them; nothing can put them on sale.
func TestTaskPacksAreItemsSoldNowhere(t *testing.T) {
	items := catalog(t)
	for _, id := range []string{"pico", "vonk", "rayo", "forte", "maxi"} {
		var it *Item
		for i := range items {
			if items[i].ID == id {
				it = &items[i]
			}
		}
		if it == nil || it.Tasks == 0 || it.Kind != Pack {
			t.Fatalf("%s isn't an item of tasks: %+v", id, it)
		}
		for _, ch := range Channels {
			if _, ok := Seeded(id, ch); ok || switches.Valid(SwitchName(id, ch)) {
				t.Errorf("%s can be put on sale in %s", id, ch)
			}
		}
	}
}

// What's on sale is changed by an operator, like any switch: selling only
// Solo Max in the App Store is two switches off, and nothing else moves.
func TestOperatorChangesWhatsOnSale(t *testing.T) {
	store := &switches.MemoryStore{}
	for _, item := range []string{Solo, SoloPlus} {
		if err := store.Set(context.Background(), switches.Switch{Name: SwitchName(item, Apple), On: false, Reason: "test", ChangedBy: "test", ChangedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	on := reader(store)
	items := catalog(t)
	var plans []string
	for _, it := range Offered(items, on, Request{Channel: Apple}) {
		if it.Kind == Plan {
			plans = append(plans, it.ID)
		}
	}
	if !same(plans, []string{SoloMax}) {
		t.Errorf("App Store plans: %v", plans)
	}
	if got := ids(Offered(items, on, Request{Channel: Google})); !same(got[:3], []string{Solo, SoloPlus, SoloMax}) {
		t.Errorf("Google Play moved too: %v", got)
	}
	if !IsOffered(items, on, Request{Channel: Web}, Company) || !IsOffered(items, on, Request{Channel: Web}, Solo) {
		t.Error("the web moved too")
	}
}

// A table that can't be read offers nothing to show or to open a web checkout
// for: never "last known on". (A grant never reads it.)
func TestUnreadableOffersNothing(t *testing.T) {
	on := reader(switches.Failing{Err: errors.New("down")})
	items := catalog(t)
	for _, ch := range Channels {
		if got := Offered(items, on, Request{Channel: ch}); len(got) != 0 {
			t.Errorf("%s offered %v with the table unreadable", ch, ids(got))
		}
	}
}

// The country rule starts empty; a country added to it takes the item off
// sale there, in that channel only.
func TestCountryRule(t *testing.T) {
	if len(notYet) != 0 {
		t.Fatalf("the country rule starts empty: %v", notYet)
	}
	notYet[SoloMax] = map[Channel]map[string]string{Web: {"XX": "test"}}
	defer delete(notYet, SoloMax)
	on := reader(&switches.MemoryStore{})
	items := catalog(t)
	if IsOffered(items, on, Request{Channel: Web, Country: "xx"}, SoloMax) || WhyNotSold(SoloMax, Web, "XX") != "test" {
		t.Error("Solo Max is still on sale on the web in XX")
	}
	if !IsOffered(items, on, Request{Channel: Web, Country: "FR"}, SoloMax) || !IsOffered(items, on, Request{Channel: Web}, SoloMax) {
		t.Error("the rule reached another country, or an unknown one")
	}
	if !IsOffered(items, on, Request{Channel: Apple, Country: "XX"}, SoloMax) {
		t.Error("the rule reached another channel")
	}
}

// Every cell is a switch operators see, after KIFF's own.
func TestCellsAreSwitches(t *testing.T) {
	for _, item := range seedOrder {
		for _, ch := range Channels {
			on, ok := Seeded(item, ch)
			name := SwitchName(item, ch)
			if ok != switches.Valid(name) || (ok && switches.StartsOff[name] == on) {
				t.Errorf("%s: seeded %v %v, known %v, starts off %v", name, on, ok, switches.Valid(name), switches.StartsOff[name])
			}
		}
	}
	if len(seedOrder) != len(seed) {
		t.Errorf("seedOrder has %d items, seed %d", len(seedOrder), len(seed))
	}
}

// Packs are listed by their credits, smallest first, whatever order the
// pack table keeps them in: every app draws KIFF's order as it comes (the
// owner saw 500, 1,500, 1,000 on the iPad). The plans come first, as ever,
// and the old packs of tasks last.
func TestPacksAreListedByCreditsSmallestFirst(t *testing.T) {
	items := catalog(t)
	var credits []int64
	seenPack, seenTasks := false, false
	for _, it := range items {
		switch {
		case it.Kind == Plan:
			if seenPack || seenTasks {
				t.Fatalf("a plan after the packs: %s", it.ID)
			}
		case it.Credits > 0:
			if seenTasks {
				t.Fatalf("a credits pack after the packs of tasks: %s", it.ID)
			}
			seenPack = true
			credits = append(credits, int64(it.Credits))
		default:
			seenTasks = true
		}
	}
	if len(credits) < 2 || !slices.IsSorted(credits) {
		t.Fatalf("the packs' credits in order listed: %v", credits)
	}
	// Whatever the table's order.
	c, err := packs.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(c.Packs)
	var again []int64
	for _, it := range Catalog(c) {
		if it.Kind == Pack && it.Credits > 0 {
			again = append(again, int64(it.Credits))
		}
	}
	if !slices.Equal(again, credits) {
		t.Fatalf("with the table reversed: %v, want %v", again, credits)
	}
}

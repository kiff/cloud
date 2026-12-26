package purchase

import (
	"errors"
	"strconv"
	"strings"
)

// CardPays is for which accounts KIFF pays what a Card decides by itself, and its own stop on it in a day. Its zero is none.
type CardPays struct {
	Tenants Tenants
	Ceiling Ceiling
}

// ReadCardPays reads the accounts (comma-separated) and the day's stop ("EUR:25000:100000": the currency, an account's most and
// everybody's, in minor units). With no account named it's off. It's for the test phase alone, with every account named and both
// figures said: anything else is an error the API doesn't start on, so no live phase begins with it, nor with a figure nobody
// chose.
func ReadCardPays(live bool, tenants, day string) (CardPays, error) {
	t := ParseTenants(tenants)
	if len(t) == 0 {
		return CardPays{}, nil
	}
	if live {
		return CardPays{}, errors.New("purchases a Card decides by itself are paid in the test phase only, and purchases run live")
	}
	if t.All() {
		return CardPays{}, errors.New("purchases a Card decides by itself are for accounts named one by one, never \"all\"")
	}
	p := strings.Split(strings.TrimSpace(day), ":")
	if len(p) != 3 || len(p[0]) != 3 || strings.ToUpper(p[0]) != p[0] {
		return CardPays{}, errors.New("purchases a Card decides by itself need KIFF's own stop for a day, as EUR:25000:100000")
	}
	own, err1 := strconv.ParseInt(p[1], 10, 64)
	all, err2 := strconv.ParseInt(p[2], 10, 64)
	if err1 != nil || err2 != nil || own <= 0 || all < own {
		return CardPays{}, errors.New("KIFF's own stop for a day is an account's most, then everybody's, which is no less")
	}
	return CardPays{Tenants: t, Ceiling: Ceiling{Currency: p[0], Account: own, All: all}}, nil
}

package purchase

import "testing"

// Invariant: what a Card decides is paid on test money, for accounts named one by one, under a stop somebody chose
// Category: money
// Attack: the live phase starts with it on; "all" is named; the day's stop is left out, or is no stop
// Refused: each, and the API doesn't start on it; with no account named it's off and says nothing
func TestWhatACardDecidesIsPaidOnTestMoneyAlone(t *testing.T) {
	const day = "EUR:25000:100000"
	p, err := ReadCardPays(false, "t_one, t_two", day)
	if err != nil || !p.Tenants.Allows("t_two") || p.Tenants.Allows("t_three") || p.Ceiling != (Ceiling{Currency: "EUR", Account: 25000, All: 100000}) {
		t.Fatalf("%+v %v", p, err)
	}
	for name, c := range map[string]struct {
		live         bool
		tenants, day string
	}{
		"live":                 {true, "t_one", day},
		"every account":        {false, "all", day},
		"every account beside": {false, "t_one,all", day},
		"no stop":              {false, "t_one", ""},
		"a stop of none":       {false, "t_one", "EUR:0:100000"},
		"everybody's lower":    {false, "t_one", "EUR:25000:100"},
		"no currency":          {false, "t_one", "25000:100000"},
		"not a figure":         {false, "t_one", "EUR:many:100000"},
	} {
		if p, err := ReadCardPays(c.live, c.tenants, c.day); err == nil || p.Tenants.Allows("t_one") {
			t.Errorf("%s: %+v %v", name, p, err)
		}
	}
	for _, live := range []bool{false, true} {
		if p, err := ReadCardPays(live, " ", ""); err != nil || p.Tenants.Allows("t_one") || p.Tenants.Allows("") {
			t.Errorf("no account named, live %v: %+v %v", live, p, err)
		}
	}
}

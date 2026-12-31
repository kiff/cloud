package contract

// What KIFF's class of a tool lets a Card say of its calls: whether they may ever run with nobody asked, and by what. One answer,
// made in the gateway and kept with the class (gateway.tools.class_by_itself), for whoever words a step, so that nobody works it out
// from the class. It decides nothing: a call that reaches somebody, or hands out access, still asks for that.
const (
	ByItselfYes         = "yes"            // a look, or a plain change
	ByItselfWithinCount = "within_a_count" // inside the calls that its person counted
	ByItselfWithinTotal = "within_a_total" // inside the money that they bounded, where each call's amount and currency are known; without them it asks
	ByItselfNever       = "never"          // each call asks, whatever the Card counts
)

// ByItselfStricter is the one of a and b that lets less run, "" where either isn't known.
func ByItselfStricter(a, b string) string {
	rank := map[string]int{ByItselfYes: 1, ByItselfWithinCount: 2, ByItselfWithinTotal: 3, ByItselfNever: 4}
	if rank[a] == 0 || rank[b] == 0 {
		return ""
	}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

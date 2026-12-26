package words

import (
	"fmt"
	"os"
	"sort"
	"testing"
	"time"
)

// TestPrintsEveryLineKeptByLanguage writes every line that's kept by language, in every language, to LINES_TO: run it before
// and after a change to how one is found, and compare the two files.
func TestPrintsEveryLineKeptByLanguage(t *testing.T) {
	to := os.Getenv("LINES_TO")
	if to == "" {
		t.Skip("set LINES_TO to a file")
	}
	f, err := os.Create(to)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	set := map[string]bool{"xx": true, "": true}
	for l := range catalogs {
		set[string(l)] = true
	}
	for l := range variantBase {
		set[string(l)] = true
	}
	for l := range EmailMore {
		set[l] = true
	}
	for l := range othersRecord {
		set[string(l)] = true
	}
	for l := range coachTools {
		set[string(l)] = true
	}
	var ls []string
	for l := range set {
		ls = append(ls, l)
	}
	sort.Strings(ls)
	paris, _ := time.LoadLocation("Europe/Paris")
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	hl := []struct {
		n string
		m map[*Words]string
		v map[Lang]string
	}{{"install", heldInstall, heldInstallVariant}, {"read", handsOutRead, handsOutReadVariant}, {"over", handOver, handOverVariant}, {"records", recordsOut, recordsOutVariant}, {"off", handsOff, handsOffVariant}, {"connects", connects, connectsVariant}, {"unsaid", accountUnsaid, accountUnsaidVariant}, {"unread", moneyAmountUnread, moneyAmountUnreadVariant}, {"again", askedAgain, askedAgainVariant}, {"quoted", quoted, quotedVariant}, {"form", formSentTo, formSentToVariant}}
	for _, l := range ls {
		w := Of(Lang(l))
		for _, a := range []string{"", "pay", "pay ids bank health", "health", "nope"} {
			fmt.Fprintf(f, "%s|others|%s|%s\n", l, a, w.OthersRecord(a))
		}
		c, ok := w.CoachTools()
		fmt.Fprintf(f, "%s|coach|%v|%v\n", l, ok, c)
		for _, h := range hl {
			fmt.Fprintf(f, "%s|%s|%s\n", l, h.n, heldLine(h.m, h.v, w))
		}
		for _, k := range []string{"read", "change", "delete", "send", "data_out", "money", "x"} {
			fmt.Fprintf(f, "%s|kind|%s|%s|%s|%s\n", l, k, w.KindIn(k, "", []string{"Gmail"}), w.KindIn(k, "delete", nil), w.KindIn(k, "delete", []string{"A", "B"}))
		}
		for _, z := range []*time.Location{nil, time.UTC, paris, tokyo} {
			fmt.Fprintf(f, "%s|zone|%s\n", l, w.ZoneTime(z))
		}
	}
}

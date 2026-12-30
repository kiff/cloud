package handlers

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a Card in the account's list says what it says beside every Card the account ever had, though it's read beside those its holder has in force alone
// Category: truth of what's signed
// Attack: to be quick, the list leaves out a Card that a call is decided with (one that its holder shares, one with a count of 0, one that comes home), and says of a
// tool that it goes ahead where KIFF asks or refuses
// Refused: word for word the same, for every Card of accounts made at random: shared and not, revoked, expired, in other domains and environments, that ask, refuse or count
func TestACardsLinesAreTheSameBesideItsHoldersCardsAlone(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	classes := map[string]tooloutcome.ToolClass{
		"look":   {Class: mandate.ClassRead, Known: true, HandsOutRead: true, AppName: "Diary"},
		"note":   {Class: mandate.ClassWrite, Known: true, HandsOutRead: true, AppName: "Diary"},
		"wipe":   {Class: mandate.ClassDelete, Known: true, HandsOutRead: true, AppName: "Diary"},
		"share":  {Class: mandate.ClassWrite, Known: true, HandsOutRead: true, HandsOut: true, AppName: "Diary"},
		"refund": {Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount_cents", AmountUnit: "EUR", AppName: "Shop"},
	}
	tools := []string{"look", "note", "wipe", "share", "refund"}
	differ := 0
	for seed := range uint64(60) {
		rnd := rand.New(rand.NewPCG(seed, 7))
		one := func(of ...string) string { return of[rnd.IntN(len(of))] }
		ms := make([]mandate.Mandate, 0, 14)
		for i := range 14 {
			m := mandate.Mandate{ID: fmt.Sprint("card-", i), TenantID: "t1", Subject: one("ana", "bo", "cy"), Domain: one("gateway", "gateway", "gateway", "shop"),
				Environment: one("", "", "", "test"), OnExceed: one("owner", "refuse"), SignedAt: now.Add(-time.Hour)}
			if rnd.IntN(3) == 0 {
				m.Holders = []string{m.Subject, one("dee", "ana", "bo")}
				if m.Holders[0] == m.Holders[1] {
					m.Holders = m.Holders[:1]
				}
			}
			for _, tool := range tools {
				if rnd.IntN(2) == 0 {
					continue
				}
				g := mandate.Grant{Action: tool}
				if rnd.IntN(3) == 0 {
					g.Opens = []mandate.Opening{{Class: classes[tool].Class}}
				}
				m.Grants = append(m.Grants, g)
				if rnd.IntN(2) == 0 {
					m.Aggregates = append(m.Aggregates, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Actions: []string{tool}},
						Limit: int64(rnd.IntN(3) * 5), Window: mandate.WindowCalendarDay})
				}
			}
			past := now.Add(-time.Minute)
			switch rnd.IntN(5) {
			case 0:
				m.RevokedAt = &past
			case 1:
				m.ValidUntil = past
			}
			ms = append(ms, m)
		}
		beside := mandate.InForceByHolder(ms, now)
		for i := range ms {
			said := func(with []mandate.Mandate) string {
				v := mandateView(ms[i], now)
				withInForceLines(v, &ms[i], toolsOf(classes, true), classes, wordsIn("en"), with, now)
				b, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			all, own := said(ms), said(beside(ms[i]))
			if all != own {
				t.Fatalf("seed %d, %s:\nbeside every Card      %s\nbeside its holder's own %s", seed, ms[i].ID, all, own)
			}
			if own != said(nil) {
				differ++
			}
		}
	}
	if differ < 50 { // or the accounts made here have nothing beside that matters
		t.Errorf("a Card beside others said something else than by itself %d times", differ)
	}
}

// The list itself reads each Card so: a Card whose holder has a count of 0 on another, shared Card says that each call asks.
func TestTheListReadsACardBesideASharedOne(t *testing.T) {
	t.Parallel()
	r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{"update_note": {Class: "write", Known: true, HandsOutRead: true, AppName: "Diary"}}))
	count := func(n int64) []mandate.Aggregate {
		return []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount, Actions: []string{"update_note"}}, Limit: n, Window: mandate.WindowCalendarDay}}
	}
	for _, m := range []mandate.Mandate{
		{ID: "its-own", TenantID: "t1", Subject: "rae", Domain: "gateway", OnExceed: "owner", Grants: []mandate.Grant{{Action: "update_note"}}, Aggregates: count(20)},
		{ID: "shared", TenantID: "t1", Subject: "bo", Holders: []string{"bo", "rae"}, Domain: "gateway", OnExceed: "owner", Grants: []mandate.Grant{{Action: "update_note"}}, Aggregates: count(0)},
	} {
		if err := r.store.Issue(t.Context(), m, "alice"); err != nil {
			t.Fatal(err)
		}
	}
	rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/mandates", nil)
	var out struct {
		Mandates []struct {
			ID     string `json:"id"`
			Grants []struct {
				Gate string `json:"gate"`
			} `json:"grants"`
		} `json:"mandates"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || len(out.Mandates) != 2 {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	for _, m := range out.Mandates {
		if len(m.Grants) != 1 || m.Grants[0].Gate != gateAsks {
			t.Errorf("%s: %+v", m.ID, m.Grants)
		}
	}
}

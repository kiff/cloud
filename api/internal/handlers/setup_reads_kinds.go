package handlers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// The person's "It only reads" on Setup's read Card (the owner's row 7 B, (D)
// at the connection's approval): a tool no rule knows, whose app marks it
// read-only, is closed on Setup's read Card ("unknown is closed"), so Setup
// can never read it; the person who knows it only reads says so on the
// connection's approval, and KIFF writes read as that grant's kind, from the
// person.
//
// Only on a re-ask, a request on a connection already signed in for Setup's
// reads again: there KIFF has the tools' classes stored, so it can say what a
// read pick means. A first request's approve comes before the tools are
// registered, so it takes no picks (KIFF would offer read on a mark it hasn't
// seen).
//
// The picks are only in the approve's signed body (approval.body: kinds and
// kinds_said, beside planque's digest), never in a field beside it, so what
// KIFF writes is what the person signed. A read pick lowers the tool's class,
// so the approve counts only by the phone's approval key, never a tap inside
// an approval window. The body's digest binds the re-ask (account,
// connection, tools and the re-ask's own id), and the signed approval is used
// once, so an approve can't issue a fresh Card again or for a later re-ask.

// setupReadsAskKind starts what a re-ask's digest hashes.
const setupReadsAskKind = "planque.setup-reads-ask.v1"

// setupReadsAskDigest is the digest planque's re-ask of Setup's reads on
// grant carries and its approve signs: the account, the connection, the
// tools asked (sorted) and the re-ask's id, hashed.
func setupReadsAskDigest(tenant, grant string, tools []string, reask string) string {
	sorted := slices.Clone(tools)
	slices.Sort(sorted)
	sum := sha256.Sum256([]byte(setupReadsAskKind + "\n" + tenant + "\n" + grant + "\n" + strings.Join(sorted, ",") + "\n" + reask))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// setupReadsApproveBody is the part of planque's signed approve body KIFF
// reads: the digest of what was approved, and the person's picks.
type setupReadsApproveBody struct {
	Digest    string            `json:"digest"`
	Kinds     map[string]string `json:"kinds"`
	KindsSaid map[string]string `json:"kinds_said"`
}

// setupReadsPicks reads the picks in the signed approve body, or why they
// can't be taken: only read, each for one of the tools asked, with the
// digest of the lines read. None (nil, "") without kinds.
func setupReadsPicks(body string, tools []string) (setupReadsApproveBody, *kindPicks, string) {
	var b setupReadsApproveBody
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		// A body that isn't JSON names no picks; a re-ask, whose digest is
		// read from it, is refused by its digest.
		return b, nil, ""
	}
	p, why := pickedKinds(b.Kinds, b.KindsSaid, nil)
	if why != "" || p == nil {
		return b, p, why
	}
	for action, kind := range p.kinds {
		if kind != mandate.ClassRead {
			return b, nil, action + "'s kind is " + kind + ": on Setup's reads a person says only that a tool reads"
		}
		if !slices.ContainsFunc(tools, func(t string) bool { return strings.EqualFold(t, action) }) {
			return b, nil, "a kind names " + action + ", which this approval doesn't ask Setup to read"
		}
	}
	if len(p.said) == 0 {
		return b, nil, "kinds go with kinds_said, the digest of the lines read for them"
	}
	return b, p, ""
}

// setupReadsPickRefusal is why the picks on Setup's read Card m can't be
// issued, or "": each picked tool is one KIFF has stored and doesn't know
// (kind_unknown), whose floor is a read below its class (PersonMaySayRead):
// a tool KIFF knows, or hasn't registered, takes no read.
func setupReadsPickRefusal(m mandate.Mandate, classes map[string]tooloutcome.ToolClass) string {
	for _, g := range m.Grants {
		if g.KindFrom != "person" {
			continue
		}
		tc, ok := toolClassOf(classes, g.Action)
		switch {
		case !ok || tc.Class == "":
			return g.Action + " isn't registered at KIFF yet, so a read can't be said for it; approve it without, and ask again once it's connected"
		case !tc.Unknown:
			return g.Action + " is a tool KIFF knows (" + tc.Class + "), so its kind isn't the person's to say"
		case tc.KindFloor() != mandate.ClassRead || tc.Class == mandate.ClassRead:
			return g.Action + "'s app doesn't mark it read-only, so KIFF offers no read for it"
		}
	}
	return ""
}

// setupReadsOpenPicked opens, for every call, each grant of m the person
// said only reads. A tool no rule knows runs on a person's read only where
// every covering Card opened it and counts its calls
// (proposals_class.go classInto, mandate.CountedOpening); Setup's read Card
// counts SetupReadsPerDay, so the read lets Setup run it within that count.
// A grant with no pick is left as it was: unopened, each call asks.
func setupReadsOpenPicked(m *mandate.Mandate) {
	for i := range m.Grants {
		if g := &m.Grants[i]; g.KindFrom == "person" && g.Kind == mandate.ClassRead {
			g.Opens = []mandate.Opening{{Class: mandate.ClassIrreversible}}
		}
	}
}

// setupReadsOffers marks, on shown (Setup's read Card as the apps read it),
// a read floor on each grant whose tool KIFF has stored, doesn't know, and
// whose app marks it read-only (PersonMaySayRead): the one row an app offers
// "It only reads" on. withKindFloors offers a read floor only on a grant
// already opened for every call; on Setup's read Card the pick itself opens
// it (setupReadsOpenPicked), so the floor is offered before the pick.
func setupReadsOffers(shown map[string]any, classes map[string]tooloutcome.ToolClass) {
	for _, g := range jsonObjects(shown["grants"]) {
		tc, ok := toolClassOf(classes, jsonStr(g["action"]))
		if ok && tc.Unknown && tc.KindFloor() == mandate.ClassRead && tc.Class != "" && tc.Class != mandate.ClassRead {
			g["kind_floor"] = mandate.ClassRead
			withKindChoices(g)
		}
	}
}

// setupReadsCard is Setup's read Card for grant's tools, as issued.
func setupReadsCard(grant, agent string, tools []string) mandateBody {
	card := mandateBody{ID: SetupReadsCardID(grant), Subject: agent, Domain: gatewayDomain,
		Aggregates: []mandateAggregateBody{{Quantity: string(mandate.KindCount), Limit: SetupReadsPerDay, Window: string(mandate.WindowCalendarDay)}},
		OnExceed:   mandate.OnExceedRefuse}
	for _, t := range tools {
		card.Grants = append(card.Grants, mandateGrantBody{Action: t})
	}
	return card
}

// previewSetupReads is Setup's read Card for a connection's re-ask as its
// approve would issue it, with the person's picks (kind=<tool>:read) written
// in, so the app shows its "You said…" lines and signs their digest
// (kinds_said) in the approve's body. It issues nothing. The person's own
// account only, and only tools a connector connected, marked read-only; a
// tool KIFF hasn't registered gets no kind_floor, so no app offers it a read.
//
//	GET /v1/me/setup-reads/preview?grant=<grant>&tool=<name>…&kind=<name>:read…
func (h *MandatesHandler) previewSetupReads(w http.ResponseWriter, r *http.Request) {
	id, tenantID, ok := h.identity(w, r)
	if !ok {
		return
	}
	if !isMandateManagement(id) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "the person's session reads Setup's read Card before approving it"})
		return
	}
	q := r.URL.Query()
	grant, tools := q.Get("grant"), q["tool"]
	refuse := func(status int, msg string) { writeJSON(w, status, map[string]string{"error": msg}) }
	if !validGrantID(grant) {
		refuse(http.StatusBadRequest, "grant must be planque's grant id")
		return
	}
	if len(tools) == 0 || len(tools) > 10 {
		refuse(http.StatusBadRequest, "tool names from 1 to 10 of the connection's tools")
		return
	}
	sorted := slices.Clone(tools)
	slices.Sort(sorted)
	if len(slices.Compact(sorted)) != len(tools) {
		refuse(http.StatusBadRequest, "tool names each tool once")
		return
	}
	picks, why := pickedKindsQuery(r)
	if why != "" {
		refuse(http.StatusBadRequest, why)
		return
	}
	if picks != nil {
		for action, kind := range picks.kinds {
			if kind != mandate.ClassRead {
				refuse(http.StatusBadRequest, action+"'s kind is "+kind+": on Setup's reads a person says only that a tool reads")
				return
			}
			if !slices.ContainsFunc(tools, func(t string) bool { return strings.EqualFold(t, action) }) {
				refuse(http.StatusBadRequest, "a kind names "+action+", which isn't one of the tools asked")
				return
			}
		}
	}
	owners, err := h.setupReads.tools.ToolOwners(r.Context(), tenantID)
	if err != nil {
		refuse(http.StatusServiceUnavailable, "who connected the tools could not be read")
		return
	}
	readOnly, err := h.setupReads.tools.ReadOnlyTools(r.Context(), tenantID)
	if err != nil {
		refuse(http.StatusServiceUnavailable, "which tools only read could not be read")
		return
	}
	for _, t := range tools {
		if _, connected := owners[t]; !connected {
			refuse(http.StatusForbidden, t+" isn't a tool connected on this account")
			return
		}
		if !readOnly[t] {
			refuse(http.StatusForbidden, t+" isn't marked read-only, so Setup can't read it")
			return
		}
	}
	// The agent is planque's Setup agent; it doesn't change the lines.
	m, status, msg := h.prepareCard(r, tenantID, setupReadsCard(grant, "setup", tools))
	if status != 0 {
		refuse(status, msg)
		return
	}
	classes, read := h.toolClassesRead(r, tenantID)
	if !read {
		refuse(http.StatusServiceUnavailable, "KIFF couldn't read what these tools do; try again")
		return
	}
	if picks != nil {
		cards := []mandate.Mandate{m}
		if why := picks.applyTo(cards, classes); why != "" {
			refuse(http.StatusBadRequest, why)
			return
		}
		m = cards[0]
		if why := setupReadsPickRefusal(m, classes); why != "" {
			refuse(http.StatusBadRequest, why)
			return
		}
		if status, msg := h.kindFloorRefusal(r, tenantID, m); status != 0 {
			refuse(status, msg)
			return
		}
		setupReadsOpenPicked(&m)
	}
	// The Card as the apps read it: each grant's tool_class, kind_floor and
	// kind_unknown (a tool KIFF hasn't registered gets none, so no app offers
	// it a read), its lines, and the digest of the lines for the picks.
	b, err := json.Marshal(mandateView(m, h.now()))
	if err != nil {
		refuse(http.StatusInternalServerError, "Setup's read Card could not be shown")
		return
	}
	var shown map[string]any
	if json.Unmarshal(b, &shown) != nil {
		refuse(http.StatusInternalServerError, "Setup's read Card could not be shown")
		return
	}
	withKindFloors(shown, classes)
	setupReadsOffers(shown, classes)
	withOwnLines(shown, toolsOf(classes, read), wordsIn(replyLanguage(r)))
	writeJSON(w, http.StatusOK, shown)
}

// setupReadsReaskAge is how long after the owner signed a re-ask's approve
// KIFF takes it: planque sends it as soon as it's signed. With the clock's
// five minutes ahead, it ends long before auth's record of its use goes.
const setupReadsReaskAge = auth.ApprovalCheckLife

// reaskFresh is why a re-ask's approve, signed as message, is too old or
// too far ahead to take now, or "".
func reaskFresh(message string, now time.Time) string {
	lines, _, ok := planqueLines(message)
	if !ok {
		return "the approval isn't a request planque had the owner sign"
	}
	at, err := time.Parse(time.RFC3339, lines[6])
	if err != nil || now.Sub(at) > setupReadsReaskAge || at.Sub(now) > 5*time.Minute {
		return "a re-ask's approval counts for 30 minutes after it's signed"
	}
	return ""
}

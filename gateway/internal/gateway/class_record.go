package gateway

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"

	"github.com/kiff/cloud/contract"
)

// ClassRecord is what gateway.tools keeps of a tool's class (K4), for
// apps/api to fill a Card draft's openings: the class, its narrow openings,
// and whether its table has a condition that lowers it on a call
// (create_client_invoice with status draft), which a draft opens nothing
// for: a call that fixes the condition is a write already, and opening the
// whole class would let every other call through.
type ClassRecord struct {
	Class       string
	Opens       []byte
	Conditioned bool
	// Unknown: irreversible by "unknown is closed" alone, on no reviewed
	// route (classReviewed). A draft opens nothing for it, since its calls
	// ask each time whatever a Card counts.
	Unknown bool
	// Unproved: irreversible because no review proves what its write does
	// (ClassByUnproved). A Card opens it like any irreversible tool, and
	// says its app doesn't say what it does, not that it can't be undone.
	Unproved bool
	// Floor is the lowest kind a Card may sign for the tool (ClassFloor of
	// its class): KIFF refuses a Card whose kind for it is lower when it's
	// issued, and tafs drafts no lower one. Each call still sends its own
	// floor (ClassFloorParam), which KIFF gates on.
	Floor string
	// Known: review says what the tool does (known: a reviewed row, a
	// reviewed catalog profile, a control-host tool or the app's destructive
	// mark), and its class doesn't rest on "unknown is closed" alone. KIFF
	// shows it on a drafted grant as kind_known; it changes no class, floor
	// or gate.
	Known bool
	// HandsOut: which of the tool's calls hand out access (HandsOutCalls:
	// none, some or every), so KIFF asks its owner for each such call
	// whatever a Card counts. KIFF's served gate reads an opened tool that
	// may hand out as asking, never as running within the Card's limits.
	HandsOut string
	// Sheds: a call of the tool that sends only harmless arguments is a plain
	// change, never of Class (sheds): its row's fact sits in the others. KIFF's
	// served gate then says what each kind of call gets.
	Sheds bool
	// Plain: KIFF can tell a call of the tool that's a plain change by what it sends, all of them or some.
	Plain bool
	// PlainByValue: it can by its row's unless_value too, which came with the record of Plain. A tool written before then has no such
	// record, and its older Cards said that each call asks.
	PlainByValue bool
	// UnitSaid: each of the tool's calls is known to be in its amount's
	// currency (EveryCallSaysCurrency).
	UnitSaid bool
	// Platform: the tool is the platform's own, on one of its control servers.
	Platform bool
	// Reaches is whether it sends and who its calls can reach, as JSON, "{}" where neither is so. KIFF's served gate reads it, so a Card's line
	// says of a send what its calls do.
	Reaches []byte
	// SaidOf is the digest a person's own word on the tool is bound to, "" where none of theirs lowers it (Tool.SaidOf).
	SaidOf string
	// RunsText: it takes nothing out, and its text may run as a formula (Tool.RunsText). A Card's line says that, and not a delete.
	RunsText bool
	// ByItself is whether a call may ever run with nobody asked, and by what (contract.ByItself…), as the decision takes a Card's
	// count or total for one of this class (Tool.byItself).
	ByItself string
}

// byItself is ByItself of a tool of class c by by. An irreversible one runs inside a count only where the decision lets the count
// answer (classReviewed, ClassByUnproved): a mark of its vendor's says that no Card lowers it, and isn't a review.
func (t Tool) byItself(c Class, by string) string {
	switch {
	case c == ClassRead || c == ClassWrite:
		return contract.ByItselfYes
	case c == ClassMoney:
		return contract.ByItselfWithinTotal
	case c == ClassDelete || c == ClassIrreversible && (t.classReviewed(c) || by == ClassByUnproved):
		return contract.ByItselfWithinCount
	}
	return contract.ByItselfNever
}

// ClassRecord is the tool's ClassRecord.
func (t Tool) ClassRecord() ClassRecord {
	opens, _ := json.Marshal(t.NarrowOpenings())
	if string(opens) == "null" {
		opens = nil
	}
	c, by := t.ClassBy()
	unknown := by == ClassByUnknown && !t.classReviewed(c)
	// A class the output schema raised (a reviewed read whose answer hands out
	// access) wasn't given by review, so it isn't known: only a reviewed
	// irreversible row says so itself (classReviewed).
	shaped := t.answerHandsOut() && !t.classReviewed(c)
	reaches, _ := json.Marshal(t.reaches(c, by))
	// A look by its vendor's mark may be signed as one, and is one to whoever connects it. Each call still sends its own floor, so no
	// kind lowers it but on a Card that names this very tool (SaidOf).
	floor, said := t.ClassFloor(c, by), t.SaidOf(c, by)
	if said != "" && t.looksByItsMark(c, by) {
		floor = ClassRead
	}
	return ClassRecord{ByItself: t.byItself(c, by), RunsText: t.RunsText(), SaidOf: said, Reaches: reaches, Class: string(c), Opens: opens, Conditioned: t.Conditioned(), Unknown: unknown,
		Unproved: by == ClassByUnproved, Floor: string(floor), Known: t.known() && !unknown && !shaped, HandsOut: t.HandsOutCalls(), Plain: t.onlySends(nil), PlainByValue: t.onlySends(nil) && t.plainByValue(), Sheds: t.onlySends(nil) && !t.neverCarriesItsFact(),
		UnitSaid: t.EveryCallSaysCurrency(), Platform: t.Control && OnControlHost(t.UpstreamURL)}
}

// ClassRecordFor is the tool's ClassRecord on tenant's account, where the gateway's own check of its calls is known: what no call
// of it can ask for isn't said of it (heldFromAccess).
func (t Tool) ClassRecordFor(tenant string) ClassRecord {
	r := t.ClassRecord()
	if r.HandsOut == HandsOutSome && t.heldFromAccess(tenant) {
		r.HandsOut = HandsOutNone
	}
	return r
}

// RecordClasses writes every tool's class record to gateway.tools, so a
// reviewed table that changed reaches the rows connected before it. Run at
// start; it writes only rows that differ.
func (c PostgresCatalog) RecordClasses(ctx context.Context) (int, error) {
	rows, err := c.Pool.Query(ctx, `SELECT DISTINCT tenant_id FROM gateway.tools`)
	if err != nil {
		return 0, err
	}
	var tenants []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			rows.Close()
			return 0, err
		}
		tenants = append(tenants, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	n, held := 0, rowsHeld{}
	for _, tenant := range tenants {
		tools, err := c.Tools(ctx, tenant)
		if err != nil {
			return n, err
		}
		held.count(tools)
		m, err := c.recordClasses(ctx, tenant, tools)
		n += m
		if err != nil {
			return n, err
		}
	}
	for _, row := range held.nowhere() {
		slog.WarnContext(ctx, "gateway: a reviewed row holds on none of the tools it names", "row", row, "tools", held[row].missed)
	}
	return n, nil
}

// rowsHeld counts, for each reviewed row that lowers a class on conditions (operationRow, describerRow, pinnedTwin), the connected tools it
// names that it holds on, and those it doesn't.
type rowsHeld map[string]struct{ held, missed int }

func (r rowsHeld) count(tools []Tool) {
	add := func(row string, held bool) {
		c := r[row]
		if held {
			c.held++
		} else {
			c.missed++
		}
		r[row] = c
	}
	for _, t := range tools {
		if row, ok := t.operationRow(); ok {
			add(t.App+" "+row.Tool+" "+row.Operation, reviewedRead(t.classedTool()))
		}
		if w := twins[strings.ToLower(t.App)][twinKey(t.classedName(), t.pinnedOperation())]; len(w.HeldArgs) > 0 && listedLook(t.App, w.Twin) {
			add(t.App+" "+w.Tool+" "+w.Operation, t.narrowedLook())
		}
		if row, ok := t.describerRow(); ok {
			add(t.App+" "+row.Tool, reviewedDescriber(t.classedTool()))
		}
	}
}

// nowhere are the rows that name connected tools and hold on none of them: what was reviewed isn't what's registered, and
// people meet the tool as one KIFF doesn't know. A row that names no connected tool says nothing.
func (r rowsHeld) nowhere() []string {
	var out []string
	for row, c := range r {
		if c.held == 0 && c.missed > 0 {
			out = append(out, row)
		}
	}
	slices.Sort(out)
	return out
}

// RecordTenantClasses writes the class record of each of tenantID's tools,
// read as calls read them (the profile's money mark included). A profile
// applied runs it, so a tool's class is known from then, not from the next
// start.
func (c PostgresCatalog) RecordTenantClasses(ctx context.Context, tenantID string) (int, error) {
	tools, err := c.Tools(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	return c.recordClasses(ctx, tenantID, tools)
}

func (c PostgresCatalog) recordClasses(ctx context.Context, tenantID string, tools []Tool) (int, error) {
	n := 0
	for _, t := range tools {
		r := t.ClassRecordFor(tenantID)
		tag, err := c.Pool.Exec(ctx, `UPDATE gateway.tools SET class = $3, class_opens = $4, class_conditioned = $5, class_unknown = $6, class_unproved = $7, class_floor = $8, class_known = $9, class_hands_out = $10, amount_unit_said = $11, class_sheds = $12, class_platform = $13, class_reaches = $14, class_said_of = $15, class_runs_text = $19, class_by_itself = $20,
				class_plain = $17, class_plain_since = CASE WHEN NOT $17 THEN NULL WHEN class_plain IS FALSE OR class_plain IS NULL AND $18 THEN now() ELSE class_plain_since END,
				class_was = CASE WHEN COALESCE(NULLIF(class, ''), class_last) IN ('', $3::text) THEN class_was
					ELSE CASE WHEN jsonb_array_length(class_was) >= $16 THEN class_was - 0 ELSE class_was END ||
						jsonb_build_array(jsonb_strip_nulls(jsonb_build_object('class', COALESCE(NULLIF(class, ''), class_last), 'from', class_was -> -1 -> 'until', 'until', now()))) END
			WHERE tenant_id = $1 AND name = $2
			  AND (class IS DISTINCT FROM $3 OR class_opens::text IS DISTINCT FROM $4::jsonb::text OR class_conditioned IS DISTINCT FROM $5 OR class_unknown IS DISTINCT FROM $6
			       OR class_unproved IS DISTINCT FROM $7 OR class_floor IS DISTINCT FROM $8 OR class_known IS DISTINCT FROM $9
			       OR class_hands_out IS DISTINCT FROM $10 OR amount_unit_said IS DISTINCT FROM $11 OR class_sheds IS DISTINCT FROM $12 OR class_plain IS DISTINCT FROM $17 OR class_platform IS DISTINCT FROM $13 OR class_reaches IS DISTINCT FROM $14::jsonb OR class_said_of IS DISTINCT FROM $15 OR class_runs_text IS DISTINCT FROM $19 OR class_by_itself IS DISTINCT FROM $20)`,
			tenantID, t.Name, r.Class, r.Opens, r.Conditioned, r.Unknown, r.Unproved, r.Floor, r.Known, r.HandsOut, r.UnitSaid, r.Sheds, r.Platform, r.Reaches, r.SaidOf, contract.ClassSpansMax, r.Plain, r.PlainByValue, r.RunsText, r.ByItself)
		if err != nil {
			return n, err
		}
		n += int(tag.RowsAffected())
	}
	return n, nil
}

package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kiff/cloud/contract"

	"github.com/kiff/cloud/gateway/internal/invocation"
)

// A Card counts a tool's amounts in one unit (AmountUnit), and a call can
// be in another: a Stripe refund is in its payment's currency, which the
// call doesn't say. A tool's UnitLookup names one
// of the agent's own read tools on the same connection that reads the
// call's resource (the payment) and where the unit is in its result. The
// gateway makes that read, as the agent and through its normal path, before
// KIFF decides the call, and refuses a call in another unit, or one whose
// unit it can't read. The Card then only ever counts amounts in its unit.

// UnitLookup is where a tool's calls say their unit: the read tool Tool,
// called with the call's resource as Argument, and the unit at Path in its
// result (dotted, "currency").
type UnitLookup = contract.UnitLookup

// RecipientLookup is where a send's recipient is checked (recipient.go).
type RecipientLookup = contract.RecipientLookup

// A call that names its own currency beside its amount needs no read: it is
// compared as it stands, whether or not the tool has a lookup (carriedUnit).

// UnitParam is the parameter KIFF is told a refused call's unit in: as the
// read said it, or UnitUnverified (apps/api's GatewayUnitParam).
const (
	UnitParam      = contract.ParamAmountUnit
	UnitUnverified = "unverified"
)

// Reasons a unit check refuses a call for.
const (
	ReasonUnitMismatch   = "amount_unit_mismatch"
	ReasonUnitUnverified = "amount_unit_unverified"
)

// Lookup is t as its lookups are checked against (UnitLookup.Valid, ValidAmount).
func (t Tool) Lookup() contract.LookupTool {
	return contract.LookupTool{Name: t.Name, AmountArg: t.AmountArg, AmountUnit: t.AmountUnit, ResourceArg: t.ResourceArg, AmountPath: t.AmountPath, ReadOnly: t.ReadOnly}
}

// checkUnit is the refusal for a call to t in another unit than its
// Card's, or whose unit can't be read, and the unit it read (or
// UnitUnverified); "" when the unit matches or t has no lookup. A resource's unit is read once and kept for unitTTL: a
// payment's currency doesn't change. callArgs are the call's own arguments,
// which the read shares where it takes them (lookupArgs).
func (a *agent) checkUnit(ctx context.Context, t Tool, params map[string]any, callArgs json.RawMessage) (reasons []string, message, observed string) {
	if unit, ok := t.carriedUnit(callArgs); ok && t.AmountUnit != "" && !strings.EqualFold(unit, t.AmountUnit) {
		return []string{ReasonUnitMismatch}, unitMismatch(unit, t.AmountUnit), strings.ToUpper(unit)
	}
	l := t.UnitLookup
	if l == nil {
		return nil, "", ""
	}
	unverified := func(why string) ([]string, string, string) {
		return []string{ReasonUnitUnverified}, "KIFF couldn't check this call's currency (" + why + "), so it didn't send it. " +
			"Do not retry it; tell the account owner.", UnitUnverified
	}
	resource, _ := params[t.ResourceArg].(string)
	read, err := a.tool(ctx, l.Tool)
	if err != nil || !read.ReadOnly || read.UpstreamURL != t.UpstreamURL || read.Mode != t.Mode || read.Audience != t.Audience {
		return unverified("the read set up to check it, " + l.Tool + ", isn't a read on the same connection")
	}
	// As readAmount's: a read with a lookup of its own is never used, so
	// lookups can't call each other in a loop.
	if read.AmountLookup != nil || read.UnitLookup != nil {
		return unverified("the read set up to check it, " + l.Tool + ", has a lookup of its own")
	}
	args, _ := json.Marshal(lookupArgs(read, t, *l, resource, callArgs))
	// The unit is kept per resource and scope: the same id in another
	// account is another resource.
	key := unitKey{a.me.TenantID, l.Tool, string(args)}
	unit, unasked, ok := a.g.units.get(key, a.g.now())
	if !ok {
		// KIFF's own read for the call's currency, its answer never reaching the agent: a case read, as the refund case's own reads are, so a Card
		// that asks the owner before each lookup doesn't hold it, or no refund could ever be checked and sent. Its note
		// says whether KIFF let it through unasked, so the refusal below tells the agent nothing it read.
		noted, note := withCaseNote(ctx)
		out, _, err := a.callTool(withCaseRead(noted), read.Name, args)
		if err != nil {
			return unverified("the read to check it failed")
		}
		var why string
		if unit, why = unitIn(out, l.Path); why != "" {
			return unverified(why)
		}
		unasked = note.Unasked
		a.g.units.put(key, unit, unasked, a.g.now())
	}
	if !strings.EqualFold(unit, t.AmountUnit) {
		if unasked {
			// The currency was read for this call without its owner being asked, though a Card asks before each such
			// read: the agent learns none of it, in words or in codes. KIFF's record keeps the currency (observed) and
			// the mismatch after ReasonCaseRefused, which is all the agent is answered (callOf).
			return []string{ReasonCaseRefused, ReasonUnitMismatch}, unitRefusalUnasked, strings.ToUpper(unit)
		}
		return []string{ReasonUnitMismatch}, unitMismatch(unit, t.AmountUnit), strings.ToUpper(unit)
	}
	return nil, "", ""
}

// withCurrency holds a call to its Card's currency before each decision on it, its first and every one after a hold, and tells
// KIFF that currency in params where the call's is known (knowsCurrency). A yes is to the call as it was held: sent again with no
// currency said, KIFF would take it for a payment nobody can bound, and ask what its owner was never shown.
//
// ended says the call goes no further now. One in another currency is never decided on the Card: KIFF records it as blocked, for
// the owner's record, and it's refused here whatever KIFF answers. Where the currency can't be read, a new call is refused too,
// and a held one stays held, with its owner's answer.
func (a *agent) withCurrency(ctx context.Context, t Tool, in invocation.Invocation, params map[string]any, from []invocation.State) (out json.RawMessage, ended bool, err error) {
	reasons, msg, unit := a.checkUnit(ctx, t, params, in.Arguments)
	if len(reasons) == 0 || in.State == invocation.StateHeld && !slices.Contains(reasons, ReasonUnitUnverified) {
		if a.knowsCurrency(t, in.Arguments) {
			params[AmountCurrencyParam] = t.AmountUnit
		}
		return nil, false, nil
	}
	if in.State == invocation.StateHeld && slices.Contains(reasons, ReasonUnitUnverified) {
		c := callOf(in)
		c.Reasons, c.RetryAfterS = reasons, retryKIFFDown
		return kiffResult(fmt.Sprintf("KIFF couldn't check this call's currency just now, so it still waits. Nothing was sent, and the "+
			"owner's answer, if there is one, is kept. Retry the same call in about %d seconds.", retryKIFFDown), c), true, nil
	}
	blocked := maps.Clone(params)
	blocked[UnitParam] = unit
	if _, err := a.g.API.Decide(ctx, a.key, a.proposal(ctx, t, in, blocked, forwardArgs(t, in))); err != nil && a.g.Logger != nil {
		a.g.Logger.WarnContext(ctx, "gateway: a call refused for its unit was not recorded by KIFF",
			slog.String("invocation", in.Key), slog.String("err", err.Error()))
	}
	out, err = a.finish(ctx, in.Key, from, invocation.StateRefused, invocation.Update{Message: msg, Reasons: reasons}, nil)
	return out, true, err
}

func unitMismatch(unit, card string) string {
	return fmt.Sprintf("This call is in %s and the Card's limits are in %s, so KIFF didn't send it. "+
		"Do not retry it; tell the account owner.", strings.ToUpper(unit), strings.ToUpper(card))
}

// carriedUnit is the currency a call that carries an amount names itself, and
// whether it names one: an argument called currency, or currency code, beside
// the amount or on the call. The connection's fixed arguments count too, since
// they are what's sent. Where it names several, one that isn't the Card's
// counts. One that isn't text is in no unit KIFF knows.
func (t Tool) carriedUnit(callArgs json.RawMessage) (unit string, named bool) {
	if t.AmountArg == "" {
		return "", false
	}
	var args map[string]any
	_ = json.Unmarshal(callArgs, &args)
	fixed, _ := t.fixedArgs()
	for _, doc := range []map[string]any{fixed, args} {
		for _, in := range t.besideAmount(doc) {
			for name, v := range in {
				if !currencyName(name) || named && !strings.EqualFold(unit, t.AmountUnit) {
					continue
				}
				s, _ := v.(string)
				unit, named = strings.TrimSpace(s), true
			}
		}
	}
	return unit, named
}

func currencyName(name string) bool {
	n := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(name))
	return n == "currency" || n == "currencycode"
}

// besideAmount is where doc, a call's arguments, may name its currency: the
// object its amount is in, and the call itself.
func (t Tool) besideAmount(doc map[string]any) []map[string]any {
	i := strings.LastIndex(t.amountPath(), ".")
	if i <= 0 {
		return []map[string]any{doc}
	}
	v, _ := lookupPath(doc, t.amountPath()[:i])
	beside, _ := v.(map[string]any)
	return []map[string]any{beside, doc}
}

// saysCurrency says whether a call checkUnit let through is known to be in its
// Card's currency: a lookup read it, or the call carries it, the connection's
// fixed arguments with it, in an argument the tool declares. One the tool
// doesn't declare may be ignored by its vendor, which then charges in a
// currency nobody named.
func (t Tool) saysCurrency(callArgs json.RawMessage) bool {
	if t.AmountUnit == "" || t.AmountArg == "" {
		return false
	}
	if t.UnitLookup != nil {
		return true
	}
	var args map[string]any
	_ = json.Unmarshal(callArgs, &args)
	fixed, _ := t.fixedArgs()
	for _, doc := range []map[string]any{fixed, args} {
		beside := t.besideAmount(doc)
		for i, schema := range t.schemaBesideAmount() {
			for name := range schema.Properties {
				if _, ok := beside[i][name]; ok && currencyName(name) {
					return true
				}
			}
		}
	}
	return false
}

// EveryCallSaysCurrency says whether each of the tool's calls is known to be in
// the Card's currency (gateway.tools.amount_unit_said): a lookup reads it, the
// connection fixes it, a refund's case reads its charge's (knowsCurrency), or the
// tool requires it, which KIFF holds each call to (missingCurrency). Only then
// does a payment read, before it's signed, as one that runs within a Card's
// figures.
func (t Tool) EveryCallSaysCurrency() bool {
	return t.saysCurrency(nil) || t.requiredCurrency() != "" || t.Case != nil && !t.ReadOnly && t.AmountArg != "" && t.AmountUnit != ""
}

// missingCurrency is the currency argument t requires and a call leaves out, or
// "". Such a call goes back to the agent, as one with no amount does: a vendor
// that doesn't hold to its own schema would charge in a currency nobody named.
func (t Tool) missingCurrency(callArgs json.RawMessage) string {
	if t.saysCurrency(callArgs) {
		return ""
	}
	return t.requiredCurrency()
}

// requiredCurrency is the currency argument t's schema requires beside its
// amount or on the call, or "".
func (t Tool) requiredCurrency() string {
	if t.AmountUnit == "" || t.AmountArg == "" {
		return ""
	}
	for _, schema := range t.schemaBesideAmount() {
		for _, name := range schema.Required {
			if _, declared := schema.Properties[name]; declared && currencyName(name) {
				return name
			}
		}
	}
	return ""
}

// objectSchema is an object's own properties, and which it requires.
type objectSchema struct {
	Properties map[string]json.RawMessage `json:"properties"`
	Required   []string                   `json:"required"`
}

// schemaBesideAmount is the declared arguments of each object besideAmount
// reads, in its order: empty where the tool's schema doesn't say.
func (t Tool) schemaBesideAmount() []objectSchema {
	var call objectSchema
	_ = json.Unmarshal(t.InputSchema, &call)
	path := strings.Split(t.amountPath(), ".")
	if len(path) == 1 {
		return []objectSchema{call}
	}
	in := call
	for _, p := range path[:len(path)-1] {
		var next objectSchema
		_ = json.Unmarshal(in.Properties[p], &next)
		in = next
	}
	return []objectSchema{in, call}
}

// unitRefusalUnasked is the agent's words for a call refused on a currency KIFF read without asking the owner, though
// a Card asks before each such read: it names no currency, so a refusal can't be used to learn one.
const unitRefusalUnasked = "Not sent: KIFF's check of this call refused it. The owner can see why in KIFF; do not retry it."

// lookupArgs is what the read is called with: the resource under the read's
// argument, and each other argument of the call that both tools' schemas
// declare, whatever the vendor calls it (the account, workspace or region
// the call is in). Without them a vendor that scopes every call refused the
// read, and so KIFF refused every call it checked (kiff/tafs#138, item 50).
// Only names both schemas declare: the gateway doesn't hold a call to its
// tool's schema, so an argument only the read takes (another id) would let
// the agent choose what its own check reads. Left out
// too: both tools' fixed arguments (KIFF sets the read's own, and a call
// that sets one is refused), their idempotency arguments, and the call's
// amount and resource.
func lookupArgs(read, t Tool, l UnitLookup, resource string, callArgs json.RawMessage) map[string]any {
	in := map[string]any{l.Argument: resource}
	var args map[string]any
	var readSchema, toolSchema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if json.Unmarshal(callArgs, &args) != nil || json.Unmarshal(read.InputSchema, &readSchema) != nil ||
		json.Unmarshal(t.InputSchema, &toolSchema) != nil {
		return in
	}
	skip := map[string]bool{l.Argument: true, OperationArg: true, t.AmountArg: true, t.ResourceArg: true}
	for _, tool := range []Tool{read, t} {
		if tool.IdempotencyArg != "" {
			skip[tool.IdempotencyArg] = true
		}
		if fixed, err := tool.fixedArgs(); err == nil {
			for k := range fixed {
				skip[k] = true
			}
		}
	}
	for name := range readSchema.Properties {
		if _, declared := toolSchema.Properties[name]; !declared || skip[name] {
			continue
		}
		if v, ok := args[name]; ok {
			in[name] = v
		}
	}
	return in
}

// unitIn is the unit at path in a read's result: its structured content,
// else its text as JSON. why says, in words, why there is none.
func unitIn(raw json.RawMessage, path string) (unit, why string) {
	var res struct {
		IsError    bool                    `json:"isError"`
		Structured map[string]any          `json:"structuredContent"`
		Content    []struct{ Text string } `json:"content"`
		// A vendor's own _meta keys are anything (Stripe's is a session
		// id string): only KIFF's is a Call (kiff/tafs#138, item 50).
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	if json.Unmarshal(raw, &res) != nil {
		return "", "the read's answer couldn't be read"
	}
	if m, ok := res.Meta[MetaKey]; ok {
		var c Call
		if json.Unmarshal(m, &c) != nil {
			return "", "the read's answer couldn't be read"
		}
		if c.State != string(invocation.StateForwarded) {
			return "", lookupNotDone(c)
		}
	}
	if res.IsError {
		return "", "the read to check it returned an error"
	}
	docs := []map[string]any{res.Structured}
	for _, c := range res.Content {
		var m map[string]any
		if json.Unmarshal([]byte(c.Text), &m) == nil {
			docs = append(docs, m)
		}
	}
	for _, d := range docs {
		if d == nil {
			continue
		}
		if v, ok := lookupPath(d, path); ok {
			if s, ok := v.(string); ok && ValidAmountUnit(s, 0) {
				return s, ""
			}
		}
	}
	return "", "the read's answer doesn't say it"
}

// lookupNotDone says why the read KIFF made to check a call's unit didn't
// run: what its own Card or KIFF said.
func lookupNotDone(c Call) string {
	for _, r := range c.Reasons {
		switch r {
		case "mandate_limit_reached":
			return "the Card's reads for this period are used up"
		case "no_mandate_issued", "mandate_not_covered":
			return "the agent's Card doesn't cover the read that checks it"
		}
	}
	if c.State == string(invocation.StateHeld) {
		return "the read that checks it is waiting for the owner"
	}
	return "the read that checks it was " + c.State
}

// unitTTL is how long a resource's unit is kept.
const unitTTL = 24 * time.Hour

// unitKey is a resource's unit's key: the account, the read, and the exact
// arguments the read was called with (the resource and its scope).
type unitKey struct{ tenant, tool, read string }

type unitEntry struct {
	unit string
	// unasked: the read that found it went through without its owner being asked, though a Card asks before each.
	unasked bool
	at      time.Time
}

// unitCache keeps each resource's unit, per account and read.
type unitCache struct {
	mu sync.Mutex
	m  map[unitKey]unitEntry
}

func (c *unitCache) get(k unitKey, now time.Time) (unit string, unasked, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, found := c.m[k]
	if !found || now.Sub(e.at) >= unitTTL {
		return "", false, false
	}
	return e.unit, e.unasked, true
}

// maxUnits bounds the cache; a full one starts again.
const maxUnits = 10000

func (c *unitCache) put(k unitKey, unit string, unasked bool, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) >= maxUnits {
		c.m = map[unitKey]unitEntry{}
	}
	c.m[k] = unitEntry{unit: unit, unasked: unasked, at: now}
}

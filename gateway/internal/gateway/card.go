package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kiff/cloud/contract"

	"github.com/kiff/cloud/gateway/internal/kiffapi"
	"github.com/kiff/cloud/gateway/internal/mcp"
)

// CardTool is the gateway's own tool: the agent reads its Card, with what
// each limit has used and has left. It is answered by the gateway,
// never forwarded, recorded or decided, so it draws nothing.
const CardTool = contract.CardTool

// ReservedToolName reports whether a connected tool may not use name
// because the gateway lists a tool of its own under it.
func ReservedToolName(name string) bool { return contract.ReservedToolName(name) }

const cardToolDescription = "Shows the KIFF Card this agent acts under: which tools it covers, the most one call may carry, " +
	"and how much of each total is used and left right now. Reading it changes nothing. " +
	"The numbers are as of this read; every call is still checked when it is made."

// setupCardDescription adds, for Setup's key, reading another agent's Card:
// Coach changes the account's tafs, so it reads what each acts under first
// (kiff/tafs#214).
const setupCardDescription = " With agent, the KIFF agent id of one of the account's agents, it shows that agent's Cards instead: " +
	"read them before changing what an agent may do."

// cardToolListing lists kiff_card. For Setup's key (setup) it takes an
// agent, whose Cards it then reads.
func cardToolListing(setup bool) mcp.Tool {
	title := "Show my KIFF Card"
	desc, schema := cardToolDescription, `{"type":"object","properties":{}}`
	if setup {
		desc += setupCardDescription
		schema = `{"type":"object","properties":{"agent":{"type":"string","description":"Another agent's KIFF agent id; omit for your own Card."}}}`
	}
	return mcp.Tool{Name: CardTool, Title: title, Description: desc, InputSchema: json.RawMessage(schema),
		Annotations: &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true}}
}

// cardResult answers kiff_card: the caller's own Card, or for Setup's key
// the Card of the agent it names.
func (a *agent) cardResult(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	var args struct {
		Agent string `json:"agent"`
	}
	if len(raw) > 0 && string(raw) != "null" && json.Unmarshal(raw, &args) != nil {
		return nil, invalid("arguments must be a JSON object")
	}
	if other := strings.TrimSpace(args.Agent); other != "" && other != a.me.AgentID {
		if !slices.Contains(a.me.Roles, SetupReaderRole) {
			return nil, invalid("agent is only for Setup's key; " + CardTool + " shows your own Card")
		}
		return a.otherCardResult(ctx, other)
	}
	card, err := a.g.API.AgentCard(ctx, a.key, a.trial)
	if err != nil {
		return mcp.TextResult("KIFF could not read your Card just now. Calls are still checked when they are made; try again shortly.", true), nil
	}
	tools, err := a.g.tools(ctx, a.me.TenantID)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	if len(card.Cards) == 0 {
		b.WriteString("You act as agent " + card.AgentID + ". No Card of yours applies here, so calls to connected tools are refused until an admin issues one.")
	} else {
		b.WriteString("You act as agent " + card.AgentID + ".")
		for _, t := range tools {
			if ReservedToolName(t.Name) {
				continue
			}
			b.WriteString("\n- " + t.Name + ": " + cardLineWith(card, t, true, moneyLookups(tools)))
		}
	}
	writeSigned(&b, card)
	b.WriteString("\nThese numbers are as of now; every call is still checked when it is made.")
	return withCard(mcp.TextResult(b.String(), false), card), nil
}

// writeSigned adds each Card as its owner signed it, in KIFF's words: its
// purchase rule (asks each time, per purchase, a day, how many, which shops)
// is there, which the tools' limits alone don't say. A change to a Card
// starts from these, never from the limits alone.
func writeSigned(b *strings.Builder, card kiffapi.AgentCard) {
	for _, c := range card.Cards {
		if len(c.Lines) == 0 {
			continue
		}
		name := c.Title
		if name == "" {
			name = c.ID
		}
		b.WriteString("\nCard " + name + ", as its owner signed it: " + strings.Join(c.Lines, "; ") + ".")
	}
}

// otherCardResult is Setup's read of another agent's Cards: the tools they
// cover, each with its limits and what is used and left now.
func (a *agent) otherCardResult(ctx context.Context, other string) (json.RawMessage, error) {
	card, err := a.g.API.OtherAgentCard(ctx, a.key, other)
	if errors.Is(err, kiffapi.ErrNoSuchAgent) {
		return mcp.TextResult("There is no agent "+other+" on this account. Check the agent id before saying what it may do.", true), nil
	}
	if err != nil {
		return mcp.TextResult("KIFF could not read agent "+other+"'s Card just now; try again shortly.", true), nil
	}
	tools, err := a.g.tools(ctx, a.me.TenantID)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	b.WriteString("Agent " + other + "'s Cards.")
	n := 0
	connected := map[string]bool{}
	for _, t := range tools {
		connected[strings.ToLower(t.Name)] = true
		if ReservedToolName(t.Name) || !slices.ContainsFunc(card.Cards, func(c kiffapi.Card) bool { return covers(c, t.Name) }) {
			continue
		}
		b.WriteString("\n- " + t.Name + ": " + cardLineWith(card, t, true, moneyLookups(tools)))
		n++
	}
	if n == 0 {
		b.WriteString(" None of its Cards covers a connected tool, so its calls to them are refused.")
	}
	// What its Cards name that isn't connected now: granted, but nothing to call.
	var gone []string
	for _, c := range card.Cards {
		for _, g := range c.Grants {
			if name := strings.ToLower(g.Action); !connected[name] && !slices.Contains(gone, g.Action) {
				gone = append(gone, g.Action)
			}
		}
	}
	if len(gone) > 0 {
		b.WriteString("\nIts Cards also name " + strings.Join(gone, ", ") + ", which isn't connected now: there is nothing to call.")
	}
	writeSigned(&b, card)
	b.WriteString("\nThese numbers are as of now; every call is still checked when it is made.")
	return withCard(mcp.TextResult(b.String(), false), card), nil
}

// withCard adds the Card itself to a result, for programs.
func withCard(res json.RawMessage, card kiffapi.AgentCard) json.RawMessage {
	var m map[string]any
	if json.Unmarshal(res, &m) == nil {
		m["structuredContent"] = withoutGuard(card)
		res, _ = json.Marshal(m)
	}
	return res
}

// withoutGuard is card with KIFF's safety ceiling (limits of origin guard)
// left out, as cardLine leaves it out: the agent's structured Card never
// carries its count either. The Cards are copied; card is not changed.
func withoutGuard(card kiffapi.AgentCard) kiffapi.AgentCard {
	cards := make([]kiffapi.Card, len(card.Cards))
	for i, c := range card.Cards {
		limits := make([]kiffapi.CardLimit, 0, len(c.Limits))
		for _, l := range c.Limits {
			if l.Origin != "guard" {
				limits = append(limits, l)
			}
		}
		c.Limits = limits
		cards[i] = c
	}
	card.Cards = cards
	return card
}

// withCardLine adds what the agent's Card allows to a tool's description:
// its limits, never what is used or left. The tool list is the start of an
// agent's prompt, cached between its turns and runs; a number that moved
// with every call made each run read the whole prompt again (kiff/tafs#138,
// item 58). kiff_card answers what is left, as of the read.
func withCardLine(desc string, card kiffapi.AgentCard, t Tool) string {
	line := "Your KIFF Card: " + cardLine(card, t, false) + whoseLine(card, t)
	if desc == "" {
		return line
	}
	return desc + "\n\n" + line
}

// whoseLine tells an agent that has the same tool for two accounts which one this is, by the name its owner signed it by:
// the two are alike in all else, and a guess is another account's number, or the right act on the wrong account. "" for a
// tool with no other like it. For Cards signed before the name was kept nobody can say which it is: an agent at work goes on,
// and only what rests on the account isn't guessed.
func whoseLine(card kiffapi.AgentCard, t Tool) string {
	for action, name := range card.ToolNames {
		switch {
		case !strings.EqualFold(action, t.Name):
		case name == "":
			return " Another of your tools is this same one for another account, and nothing here says which is which. Work that uses them both goes on as before. Never say, or guess, which account one of them is: where that matters, say you can't tell, and that Coach can name them if the owner asks."
		default:
			return " You have this tool for more than one account. The owner signed this one as \u201c" + name + "\u201d: use it for that account alone, and say which by that name."
		}
	}
	return ""
}

// cardLine says what the agent's Cards allow for one tool, in one
// sentence or a few. live adds what each total has left and its runway,
// as of now; without it the line changes only when a Card does.
func cardLine(card kiffapi.AgentCard, t Tool, live bool) string {
	return cardLineWith(card, t, live, nil)
}

// moneyLookups are the names (lowercased) of the tools that only read but
// KIFF classes money: a charge or payment read whose answer carries
// payments and their links.
func moneyLookups(tools []Tool) map[string]bool {
	out := map[string]bool{}
	for _, t := range tools {
		if t.ReadOnly && t.Class() == ClassMoney {
			out[strings.ToLower(t.Name)] = true
		}
	}
	return out
}

// lookupOff says why a Card that covers a money lookup refuses its calls
// with no ask, or "". KIFF asks the owner for every call of a tool it
// classes money, lookups included (apps/api's class sets each_call), so on a
// Card that comes home each lookup asks, whatever its totals or the tools it
// shares; a Card set to refuse refuses that ask instead, unless another
// Card for the tool comes home with money open: the ask is then that Card's
// (mandate withOwnerAsk; TestAMoneyLookupAsksOnACardThatComesHomeAndIsRefusedOnlyByOneSetToRefuse
// pins it). A lookup whose money is closed here gets its closed words.
func lookupOff(c kiffapi.Card, t Tool, cards []kiffapi.Card) string {
	for _, g := range c.Grants {
		if strings.EqualFold(g.Action, t.Name) && slices.Contains(g.Closed, string(ClassMoney)) {
			return ""
		}
	}
	if c.OnExceed == "owner" {
		return ""
	}
	// Beside a Card for this tool that comes home, with money open, KIFF puts
	// the owner's ask on that Card alone: the call is held there, not
	// refused here (the api's withOwnerAsk).
	for _, o := range cards {
		if o.ID == c.ID || o.OnExceed != "owner" {
			continue
		}
		for _, g := range o.Grants {
			if strings.EqualFold(g.Action, t.Name) && !slices.Contains(g.Closed, string(ClassMoney)) {
				return ""
			}
		}
	}
	return "KIFF asks the owner for each of its calls, and this Card refuses a call it would ask about instead of holding it for the owner"
}

// cardLineWith is cardLine, with the account's money lookups (moneyLookups):
// a Card that refuses one with no ask says so on its line, and how its owner's
// Card is drafted again so each lookup asks. nil says nothing of lookups.
func cardLineWith(card kiffapi.AgentCard, t Tool, live bool, lookups map[string]bool) string {
	var parts []string
	totals := false
	for _, c := range card.Cards {
		if !covers(c, t.Name) {
			continue
		}
		var limits []string
		// held: a Card that asks the owner and keeps a count of 0 calls
		// ("each call asks you first", the hold on an app not yet proved):
		// every call it covers is held for the owner. Read as "0 of 0 left,
		// spent" it told an agent the tool was used up, so it never proposed
		// the call and the owner was never asked (kiff/tafs#2226).
		held := 0
		var closed []string
		for _, g := range c.Grants {
			if !strings.EqualFold(g.Action, t.Name) {
				continue
			}
			// A class K4 refuses here first: the tool is on the Card, but
			// none of these calls runs until the owner opens it, so the agent
			// asks the owner to open it rather than calling (or telling the
			// person the Card allows it).
			for _, cl := range g.Closed {
				closed = append(closed, "its "+cl+" calls are closed on this Card until the owner opens them: KIFF refuses each one, so ask the owner to open "+cl+" calls on this Card first")
			}
			if r := g.Resources; r != nil {
				limits = append(limits, "only for "+r.Parameter+" "+resourceList(r.Values))
			}
			for _, p := range g.PerActionMax {
				// Matched as the decision matches it, ignoring case.
				if arg, ok := sumOf(p.Quantity); ok && strings.EqualFold(arg, t.AmountArg) {
					limits = append(limits, fmt.Sprintf("up to %s per call", amountText(p.Max, t)))
				}
			}
		}
		for _, l := range c.Limits {
			// KIFF's safety ceiling is never a line of an agent's Card, and
			// its count is never said: a call past it is refused in its own
			// words. Read as "10000 calls left" it was told to a person as
			// the taf's lookups left (14 Dec, the Refunds desk).
			if l.Origin == "guard" {
				continue
			}
			// A total for some tools counts only their calls: one that
			// doesn't list this tool is none of its business.
			if len(l.Actions) > 0 && !slices.ContainsFunc(l.Actions, func(a string) bool { return strings.EqualFold(a, t.Name) }) {
				continue
			}
			// A count is of calls to every tool the Card covers (or the
			// tools it lists), not this tool's own budget.
			// Said with where it ends: an agent has several Cards and takes them for one, so "every tool" was every tool it has.
			num, unit, shared := func(n int64) string { return strconv.FormatInt(n, 10) }, "calls", ", shared by every tool this Card covers and by none of your others"
			every := " (as it does every tool this Card covers)"
			if len(c.Grants) == 1 {
				shared, every = ", of this tool alone: calls to your other tools don't count", ""
			}
			if len(l.Actions) > 0 {
				shared, every = "", ""
				if len(l.Actions) > 1 {
					shared = ", shared by " + strings.Join(l.Actions, ", ")
				}
			}
			if arg, ok := sumOf(l.Quantity); ok {
				if !strings.EqualFold(arg, t.AmountArg) {
					continue // a total this tool's calls do not add to
				}
				// A total is the Card's, shared by every tool adding to it,
				// so it reads in the unit apps/api resolved for the Card,
				// and bare when that is ambiguous (no l.Unit).
				num, unit, shared = func(n int64) string { return strconv.FormatInt(n, 10) }, t.AmountArg, ""
				if l.Unit != "" {
					scale := l.Scale
					num, unit = func(n int64) string { return formatScaled(n, scale) }, l.Unit
				}
			}
			// Room the owner gave from a hold raises the ceiling KIFF holds at, so
			// past it an approval doesn't run the call: that total reads as today.
			if unit == "calls" && l.Per == "" && l.Limit == 0 && l.ExtraRoom == 0 && c.OnExceed == "owner" {
				held++
				// Said with no number: "a count of 0 calls" was told to the
				// person as "the daily limit is 0" (12 Dec, the owner's Chrome
				// run 1), when the Card asks before each call.
				limits = append(limits, "each call asks the owner first: propose it as usual, and KIFF holds it for the owner's approval"+
					every+". That is how the owner set this Card, not a limit: nothing is used up, so never call it a limit of 0 or a limit reached")
				continue
			}
			if l.Per != "" {
				// One total for each item the call names, not the Card's: it has
				// no single used or left, and a call that names none is held.
				each := unit
				if each == "calls" && l.Limit == 1 {
					each = "call"
				}
				limits = append(limits, fmt.Sprintf("at most %s %s %s for each %s a call names (a call that names no %s is held)",
					num(l.Limit), each, windowText(l.Window), l.Per, l.Per))
				totals = true
				continue
			}
			if l.Measure != "" {
				shared += ", measures " + l.Measure
			}
			if l.ExtraRoom > 0 {
				shared += fmt.Sprintf(", base %s plus %s extra room; fixed expiry is listed on the Card", num(l.BaseLimit), num(l.ExtraRoom))
			}
			totals = true
			if !live {
				limits = append(limits, fmt.Sprintf("a total of %s %s %s%s", num(l.Limit), unit, windowText(l.Window), shared))
				continue
			}
			if l.Status != "ok" {
				limits = append(limits, fmt.Sprintf("a total of %s %s %s%s (what is used could not be read)", num(l.Limit), unit, windowText(l.Window), shared))
				continue
			}
			limits = append(limits, fmt.Sprintf("%s of %s %s left %s%s", num(l.Remaining), num(l.Limit), unit, windowText(l.Window), shared))
			if f := l.Forecast; f != nil {
				switch f.State {
				case "estimated":
					if f.RunsOutAt != nil {
						limits = append(limits, "estimated to run out at "+f.RunsOutAt.Format(time.RFC3339)+" at the recent usage rate")
					}
				case "insufficient_history":
					limits = append(limits, "too little history to estimate runway")
				case "unavailable":
					limits = append(limits, "runway could not be read")
				case "spent":
					limits = append(limits, "this total is spent")
				case "no_projected_exhaustion":
					limits = append(limits, "no exhaustion projected within this window at the recent usage rate")
				}
				if f.ResetsAt != nil {
					limits = append(limits, "resets at "+f.ResetsAt.Format(time.RFC3339))
				}
			}
		}
		s := "Card " + c.ID
		if c.Environment != "" {
			s += " (" + c.Environment + ")"
		}
		if c.Title != "" {
			// The Card's name for people, quoted: it's text an owner or a
			// draft wrote, read as a name only.
			s = fmt.Sprintf("Card %q (%s", c.Title, c.ID)
			if c.Environment != "" {
				s += ", " + c.Environment
			}
			s += ")"
		}
		s += " covers this tool"
		if len(closed) > 0 {
			s += " (" + strings.Join(closed, "; ") + ")"
		}
		if len(limits) > 0 {
			s += ": " + strings.Join(limits, "; ")
		}
		if held > 0 {
			s += ". A held call waits for the owner, and runs once they approve it; nothing runs before that."
		}
		if lookups[strings.ToLower(t.Name)] {
			if why := lookupOff(c, t, card.Cards); why != "" {
				s += ". This tool only reads, but KIFF classes it money: " + why + ", so KIFF refuses its calls on this Card with no ask." +
					" Draft the money lookups onto a Card of their own: each lookup's grant opens money and nothing else, the Card's only total is a count of 0 a calendar day, and on_exceed is owner, so each lookup is held for the owner. Never a new connection for it"
			}
		}
		switch {
		case held > 0 && len(limits) == held:
			// Only the hold: the words below are for the Card's other limits.
		case c.OnExceed == "owner":
			s += ". A per-action breach can be held for review. Approval still counts fully; a cumulative ceiling needs an explicit Card revision."
		default:
			s += ". A call over it is refused."
		}
		parts = append(parts, s)
	}
	if len(parts) == 0 {
		return "no Card of yours covers this tool, so calls to it are refused."
	}
	if totals && !live {
		parts = append(parts, "What is used and left of each total: "+CardTool+".")
	}
	return strings.Join(parts, " ")
}

// amountText writes one call's amount of t's amount argument (a per-call
// maximum): in the unit its owner declared (8000 with EUR, scale 2:
// "80.00 EUR"), else as the whole number with the argument's name.
func amountText(n int64, t Tool) string {
	if t.AmountUnit == "" {
		return fmt.Sprintf("%d %s", n, t.AmountArg)
	}
	return formatScaled(n, t.AmountScale) + " " + t.AmountUnit
}

// formatScaled writes n with scale decimal places: 8000, 2 -> "80.00".
func formatScaled(n int64, scale int) string {
	if scale <= 0 {
		return strconv.FormatInt(n, 10)
	}
	sign := ""
	if n < 0 {
		sign, n = "-", -n
	}
	s := strconv.FormatInt(n, 10)
	for len(s) <= scale {
		s = "0" + s
	}
	return sign + s[:len(s)-scale] + "." + s[len(s)-scale:]
}

func covers(c kiffapi.Card, action string) bool {
	for _, g := range c.Grants {
		if strings.EqualFold(g.Action, action) {
			return true
		}
	}
	return false
}

// sumOf returns the argument of a "sum(<argument>)" quantity.
func sumOf(q string) (string, bool) {
	if strings.HasPrefix(q, "sum(") && strings.HasSuffix(q, ")") {
		return q[len("sum(") : len(q)-1], true
	}
	return "", false
}

func windowText(w string) string {
	switch w {
	case "calendar_day":
		return "today"
	case "rolling_1h":
		return "in the last hour"
	case "rolling_24h":
		return "in the last 24 hours"
	case "rolling_7d":
		return "in the last 7 days"
	case "lifetime":
		return "for the Card's whole life (it never resets)"
	}
	return "in this window (" + w + ")"
}

// resourceList is a scope's values for the agent: the first few, and how
// many more, so a long scope does not swamp the tool's description.
func resourceList(vs []string) string {
	const shown = 10
	if len(vs) <= shown {
		return strings.Join(vs, ", ")
	}
	return strings.Join(vs[:shown], ", ") + fmt.Sprintf(" and %d more", len(vs)-shown)
}

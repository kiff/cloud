package gateway

import (
	"cmp"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"github.com/kiff/cloud/contract"
)

// A call's class (K4): what the worst call of a
// tool can do. KIFF computes it itself, beside the read_only planque sends
// (K1), and never lower than planque's word: a tool planque doesn't call
// read-only is never a read here.
type Class string

// The classes, as the contract lists them (contract.ClassRead…ClassMoney).
const (
	ClassRead         Class = contract.ClassRead
	ClassWrite        Class = contract.ClassWrite
	ClassIrreversible Class = contract.ClassIrreversible
	ClassDelete       Class = contract.ClassDelete
	ClassMoney        Class = contract.ClassMoney
)

// rank orders the classes from least to most (contract.ClassRank): a tool
// takes the worst any rule gives it, and a class the contract doesn't list
// ranks above money.
func (c Class) rank() int { return contract.ClassRank(string(c)) }

// known says whether c is a class the contract lists.
func (c Class) known() bool { return contract.KnownClass(string(c)) }

// Gated reports whether K4 refuses the class until the owner opens it on the
// Card: irreversible, delete and money.
func (c Class) Gated() bool { return c.rank() >= ClassIrreversible.rank() }

func worse(a, b Class) Class {
	if b.rank() > a.rank() {
		return b
	}
	return a
}

// ClassedTool is what a class is computed from: the tool's name at its vendor
// (planque's name, before KIFF's suffix), its app when the connection names
// one, planque's read_only, and the profile's money mark.
type ClassedTool struct {
	App  string
	Name string
	// Row is the name its reviewed row is under, where that isn't Name
	// (Tool.rowName).
	Row      string
	ReadOnly bool
	Money    bool
	// Destructive is the vendor's destructiveHint: it only raises.
	Destructive bool
	// Operation is the vendor operation a narrowed tool pins as a fixed
	// argument (stripe_api_write's PostInvoicesInvoiceVoid): it is classed
	// too, and only raises, since the tool's own name says nothing of it.
	Operation string
	// Control: the tool is on the account's own control server (the
	// connection's control mark), the only place the platform's own tools
	// are named (controlReads, controlWrites).
	Control bool
	// Settable are the arguments, lower-cased, that the grant fixes or lets
	// the agent set, at any depth, with "*" when an object of its input takes
	// arguments it doesn't name. nil means they aren't known. A reviewed
	// operation row (operationRow) lowers a class only when none of its
	// held arguments is settable, so an unknown set lowers nothing.
	Settable map[string]bool
	// Held are the arguments its connection holds at one text
	// (Tool.heldArgs), which a reviewed act's class can rest on (pinnedAct).
	Held map[string]string
	// Own is the argument among them that KIFF sets itself on every call, lower-cased (Tool.IdempotencyArg): no agent is shown
	// it, and what one sends there goes nowhere.
	Own string
	// DraftFixed: the tool is a create its relay read as making a draft and
	// nothing else, on KIFF's own terms (Tool.draftFixed). The name rule's
	// raise for creating an invoice (which may issue it) is lifted; every
	// other raise stands: a send or access word, a delete, money, the
	// vendor's destructive mark, a reviewed or draft row.
	DraftFixed bool
	// Planque: the tool is one of planque's grants (onPlanqueGrant), whose
	// answers planque cuts to its allow-lists.
	Planque bool
	// dropped are the nouns that don't raise this one name (droppedNouns):
	// its app's reviewed noun rows, on the name cut by that app's own name.
	dropped []string
}

// ClassByUnknown is why a call is irreversible when only the universal
// rule's "unknown is closed" made it so (no annotation, no verb or noun
// any rule knows): KIFF may carry an opening over for it on a Card signed
// before the account's switch, and for nothing else.
const ClassByUnknown = "unknown"

// ClassByUnproved is why a call is irreversible when it is a write whose
// effect nothing reviewed proves (Tool.unproved): unknown until proved, so
// closed until a Card opens it. Unlike ClassByUnknown, no Card carries an
// opening over for it, and a Card that opens it and counts answers its calls
// (apps/api classInto): its owner consented once, at setup.
const ClassByUnproved = "unproved"

// ClassByName is why a call is irreversible when a word in its tool's name alone held a look that its vendor marks as one
// (looksByItsMark). It's said only beside the digest a Card may name it by (SaidOfParam), and lowers nothing by itself.
const ClassByName = "name"

// ClassByRecord is why opening a page is irreversible when its address carries a value from the person's records (opensARecord): the
// value leaves for that site, so each such call asks, on a Card that doesn't open the class too.
const ClassByRecord = "record"

// ClassByParam is the parameter KIFF is told that in (apps/api
// GatewayClassByParam), beside ClassParam. Absent for every other call.
const ClassByParam = contract.ParamClassBy

// ClassReviewedParam tells KIFF (apps/api GatewayClassReviewedParam) that
// an irreversible call's class rests on review (Tool.classReviewed): its
// app's reviewed table names it irreversible, or it's one of the platform's
// own tools on its own control host. Only then may a Card's count answer it
// (mandate.CardsAnswer). Absent for every other call: an irreversible call by
// a rule's verb or by "unknown is closed" can be money moved under another
// verb on a route no one reviewed (a custom connector's send_funds), so it
// asks its owner each time.
const ClassReviewedParam = contract.ParamClassReviewed

// Classify is the tool's class: the worse of what the rules give and what a
// reviewed table for its app says (classes/<app>.json). Neither can lower the
// other, so a table only ever adds strictness, and a read always needs
// planque's read_only and a read verb, or, on planque's grants, planque's
// read_only and somebody who read what the call does (onlyLooksAt).
func Classify(t ClassedTool) Class {
	c, _ := ClassifyBy(t)
	return c
}

// ClassifyBy is Classify and why: ClassByUnknown when the universal rule's
// "unknown is closed" alone made it irreversible, else "".
func ClassifyBy(t ClassedTool) (Class, string) {
	if onlyLooksAt(t) {
		if lookAbout(t) != "" {
			return ClassIrreversible, "" // it starts closed, as a look at somebody else's record does
		}
		return ClassRead, ""
	}
	if row, ok := tableEntry(t.App, cmp.Or(t.Row, t.Name)); ok && row.about != "" && t.ReadOnly && !t.Money && !t.Destructive {
		// Its review read whose record it answers, and that it changes nothing: a word such as salary in its name moves no money.
		return row.class, ""
	}
	c, unknown := ruleClassBy(t)
	if tc, ok := tableClass(t.App, cmp.Or(t.Row, t.Name)); ok {
		if tc.rank() > ClassWrite.rank() {
			// A reviewed table that says irreversible or worse is a signal
			// of its own: the class no longer rests on "unknown" alone.
			unknown = false
		}
		if unknown && t.Row != "" && t.Row != t.Name {
			// The review read what the vendor does with the arguments KIFF holds
			// (rowName): a verb no rule knows says nothing more. A word a rule
			// does know still raises it.
			c, unknown = tc, false
		}
		c = worse(c, tc)
	}
	// A pinned operation that answers what a reviewed named tool answers
	// takes that tool's class too (pinnedTwin): it only raises.
	if tc, ok := twinClass(t.App, t.Name, t.Operation); ok {
		if tc.rank() > ClassWrite.rank() {
			unknown = false
		}
		c = worse(c, tc)
	}
	// One that does what a reviewed named tool does takes its class (pinnedAct).
	if tc, ok := actClass(t); ok {
		unknown = false
		c = worse(c, tc)
	}
	if dc, ok := draftEntry(t.App, t.Name); ok {
		// A draft row only raises, and leaves why as it was: it isn't
		// review, so a tool held as unknown stays held as unknown.
		c = worse(c, dc.class)
	}
	if unknown && c == ClassIrreversible {
		return c, ClassByUnknown
	}
	return c, ""
}

// ruleClass is the class from the rules alone: a read needs planque's
// read_only and a read verb; a name decides delete, money and irreversible;
// anything else is a write.
func ruleClass(t ClassedTool) Class {
	c, _ := ruleClassBy(t)
	return c
}

// ruleClassBy is ruleClass, and whether the universal rule's "unknown is
// closed" alone made it irreversible.
func ruleClassBy(t ClassedTool) (Class, bool) {
	if t.Money {
		return ClassMoney, false
	}
	// A pinned operation a reviewed row says is a GET in the vendor's own API
	// reference is a read (reviewedRead): data about this exact tool and
	// operation, never its words. ClassifyBy then still raises it by any
	// reviewed or draft row of the tool's own.
	if reviewedRead(t) {
		return ClassRead, false
	}
	// A vendor's describing tool a reviewed row names (stripe_api_details)
	// answers an operation's parameters, never its data, so it's a read
	// whatever operation it names (reviewedDescriber): the operation's own
	// words never raise it.
	if reviewedDescriber(t) {
		return ClassRead, false
	}
	// A camelCase name (an OpenAPI operation id: searchTickets, postReply) is
	// read as its words joined by underscores, so its verb is a verb.
	name := camelWords(t.Name)
	decisive := strings.ToLower(name)
	c := nameClass(t, decisive)
	// A name that starts with its app's name (Composio's STRIPE_VOID_INVOICE,
	// AGENT_MAIL_LIST_INBOXES) is classed again without it. The whole name can
	// only raise that class; and the name without its app makes a read only as
	// any name does, with planque's read_only too (STRIPE_LIST_INVOICES).
	if rest, bySlug, ok := withoutApp(t.App, name); ok {
		n := strings.ToLower(name)
		if !hasPrefix(n, allVerbs()) && hasPrefix(rest, allVerbs()) {
			// The name without its app decides, and the whole name can
			// only raise it (a money or irreversible word anywhere in it).
			// Cut by the connection's own app, the slug's later words are that
			// app's name, not words about the tool (microsoft_teams holds
			// "team"), so the whole name is read without them. Its first word
			// still raises, as it always did (chargebee holds "charge").
			// Cut by its app's own name, the app's reviewed noun rows say
			// which nouns mean something else there (droppedNouns): Trello's
			// card is on every tool, its member on a two-signal read only.
			whole := c
			restTool := ClassedTool{ReadOnly: t.ReadOnly, Destructive: t.Destructive}
			if bySlug {
				restTool.dropped = droppedNouns(t.App, t.Name, rest, false)
			}
			c = nameClass(restTool, rest)
			if bySlug {
				first, _, _ := strings.Cut(strings.ReplaceAll(strings.ToLower(strings.TrimSpace(t.App)), "-", "_"), "_")
				whole = nameClass(ClassedTool{Destructive: t.Destructive, dropped: droppedNouns(t.App, t.Name, rest, c == ClassRead)}, first+"_"+rest)
			}
			decisive = rest
			if whole != ClassWrite {
				c = worse(c, whole)
			}
		}
	}
	op := ClassRead
	if t.Operation != "" {
		op = nameClass(ClassedTool{}, snake(t.Operation))
	}
	// Unknown is closed (universal classes, step 6): a write whose name has
	// no verb any rule knows, and nothing else raised it, is irreversible.
	unknown := false
	if c == ClassWrite && op.rank() <= ClassWrite.rank() && !hasPrefix(decisive, allVerbs()) && !slices.Contains(browseWrites, decisive) && !slices.Contains(browseReads, decisive) && !controlNamed(t) {
		// A marked read verb (query_) on a tool planque marks read-only, with
		// no other verb after it, is a read instead: the one case it changes,
		// so no other class is ever lowered by it.
		if t.ReadOnly && !t.Destructive && op == ClassRead && markedRead(t.App, strings.ToLower(name)) {
			return ClassRead, false
		}
		// A pinned read on a tool planque marks read-only is a read instead
		// (pinnedRead): the one other case step 6 opens, and only here, where
		// the class rests on "unknown" alone.
		if pinnedRead(t, decisive) {
			return ClassRead, false
		}
		c, unknown = ClassIrreversible, true
	}
	return worse(c, op), unknown
}

// withoutApp is name, lower-cased, without its app's name in front. The app
// is the connection's own slug when it names one and the name starts with
// it (bySlug: agent-mail is AGENT_MAIL_ in front of every Agent Mail tool,
// two words); otherwise the name's first word, as before an app was known.
// The slug only ever comes from the connection, never from the name: a tool
// that calls itself GMAIL_ on another app's connection is cut by its first
// word, as it always was. The slug is the connect request's own value, so
// its words after the first may never carry off a verb or a word that
// raises the tool (acme-delete on ACME_DELETE_ITEM_NOTE): such a slug cuts
// by its first word too (slugCuts). ok is false when nothing follows the app.
func withoutApp(app, name string) (rest string, bySlug, ok bool) {
	n := strings.ToLower(name)
	if a := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(app)), "-", "_"); a != "" && slugCuts(a) {
		if rest, ok := strings.CutPrefix(n, a+"_"); ok && strings.Trim(rest, "_") != "" {
			return rest, true, true
		}
	}
	if i := strings.IndexByte(n, '_'); i > 0 {
		return n[i+1:], false, true
	}
	return "", false, false
}

// slugCuts says an app slug's words after its first (the ones only a slug
// cut takes off a name) hold no verb and no delete, money or irreversible
// word, so cutting by it can't lower a tool's class. Only a noun the app's
// own name holds (microsoft_teams' team) may go with it.
func slugCuts(a string) bool {
	_, after, two := strings.Cut(a, "_")
	if !two {
		return true
	}
	words := strings.Split(after, "_")
	for i := range words {
		if hasPrefix(strings.Join(words[i:], "_")+"_", allVerbs()) {
			return false
		}
	}
	w := "_" + after + "_"
	return !containsAny(w, irreversibleWords) && !containsAny(w, moneyWords) && !containsAny(w, universalMoneyNouns)
}

// nameClass is the class one name gives: a read only with planque's
// read_only and a read verb; a delete, money or irreversible name; else a
// write.
func nameClass(t ClassedTool, n string) Class {
	// A read verb on a tool planque calls read-only is a read, whatever
	// else its name says: list_cards lists cards and moves no money.
	// A tool its vendor marks destructive is never a read, whatever its
	// other hint says.
	// One that hands out access (it ends in a temporary, signed or share
	// link, or a credential) is never a read, whatever its mark says.
	access := handsOutAccess(n)
	if !access && t.ReadOnly && !t.Destructive && (hasPrefix(n, readVerbs) || hasPrefix(n, universalReadVerbs) || slices.Contains(browseReads, n) || (t.Control && slices.Contains(controlReads, n))) {
		return ClassRead
	}
	c := ClassWrite
	if access {
		c = worse(c, ClassIrreversible)
	}
	if hasPrefix(n, irreversibleVerbs) || containsAny(n, irreversibleWords) || (strings.HasPrefix(n, "create_") && strings.Contains(n, "invoice") && !t.DraftFixed) {
		// Creating an invoice may issue it (a vendor that finalises unless
		// told draft): irreversible until a signed draft pin says otherwise.
		c = worse(c, ClassIrreversible)
	}
	if hasPrefix(n, deleteVerbs) {
		c = worse(c, ClassDelete)
	} else if t.Destructive {
		// The vendor's destructiveHint: at least irreversible, or delete
		// for a delete (above).
		c = worse(c, ClassIrreversible)
	}
	if containsAny(n, without(accessNouns, t.dropped)) {
		// People and access: who may act in the account, and where its data
		// goes (universal classes, step 3).
		c = worse(c, ClassIrreversible)
	}
	if containsAny(n, without(moneyWords, t.dropped)) || containsAny(n, without(universalMoneyNouns, t.dropped)) || n == "approve_request" || n == "decline_request" {
		c = worse(c, ClassMoney)
	}
	return c
}

// accessName is a name that ends in what a read that hands out access
// returns: a link that lets its holder in with no sign-in until it expires
// (get_temporary_link, get_file_signed_url, get_domain_setup_link), a
// credential (fetch_provider_access_token), or a reference another user can
// save as their own copy (Dropbox's get_copy_reference, which effectively
// never expires). The provider's read-only mark
// says the call changes nothing in the account, which is true, so it proves
// nothing about who can open what the call hands out. A name only raises.
var accessName = regexp.MustCompile(`(^|_)((temp|temporary|signed|presigned|expiring|share|shared|sharing|setup|invite|magic)(_download)?_(link|links|url|urls|uri)|(access|refresh|session|bearer)_tokens?|copy_references?)$|(^|_)presigned(_|$)`)

// readThrough is a name whose link is what the read goes by, not what it
// returns: get_drive_item_by_sharing_url reads the item a link names.
var readThrough = regexp.MustCompile(`_(by|from|via|with)_[a-z0-9_]*(link|links|url|urls|uri|token|tokens)$`)

// handsOutAccess says the name n ends in a link or credential that lets its
// holder in (accessName), once what the read goes by (readThrough:
// BY_SHARING_URL, FROM_REFRESH_TOKEN) or is for (forWhat: FOR_UPLOAD) comes
// off. It's a backstop that only raises: what a call returns is planque's to
// read (its response schema, and its reviewed guides), and planque lists such
// a tool without the read-only mark, so on the managed route it's a write no
// review proves, and asks.
func handsOutAccess(n string) bool {
	for _, tail := range []*regexp.Regexp{readThrough, forWhat} {
		if i := tail.FindStringIndex(n); i != nil {
			n = n[:i[0]]
		}
	}
	return accessName.MatchString(n)
}

// forWhat is what a name says its result is for: get_signed_url_for_upload.
var forWhat = regexp.MustCompile(`_(for|to)_[a-z0-9_]+$`)

// allVerbs are every verb a name's class is read from, the write verbs and
// show_ included, so a tool with none of them is unknown.
func allVerbs() []string {
	out := append([]string{}, readVerbs...)
	out = append(out, irreversibleVerbs...)
	out = append(out, deleteVerbs...)
	out = append(out, universalReadVerbs...)
	return append(out, writeVerbs...)
}

// markedRead says whether name, or name without its app's name
// (OUTLOOK_QUERY_EMAILS), starts with a marked read verb and no word after it
// starts a verb any rule knows: query_emails, never query_delete_rows or
// query_and_update_rows.
func markedRead(app, name string) bool {
	names := []string{name}
	if rest, _, ok := withoutApp(app, name); ok {
		names = append(names, rest)
	}
	for _, n := range names {
		for _, v := range markedReadVerbs {
			rest, ok := strings.CutPrefix(n, v)
			if !ok || rest == "" {
				continue
			}
			if !holdsAVerb(rest) {
				return true
			}
		}
	}
	return false
}

// holdsAVerb says whether any word of rest, what follows a name's first verb,
// starts a verb a rule knows.
func holdsAVerb(rest string) bool {
	words := strings.Split(rest, "_")
	for i := range words {
		if hasPrefix(strings.Join(words[i:], "_")+"_", allVerbs()) {
			return true
		}
	}
	return false
}

// nameWriteWords are words that, anywhere in a verbless name, say the tool
// may write or run something (stripe_api_write, api_execute): such a name is
// never opened by a pinned read, even if it is marked read-only by mistake.
var nameWriteWords = []string{"write", "post", "put", "patch", "create", "update", "execute", "run", "call"}

// pinnedRead says whether a verbless tool is a read by the operation its
// fixed arguments pin (stripe_api_read pinned to GetInvoices): the operation
// is never the agent's (withFixed refuses an agent setting it, and the permit
// binds it). It holds only when all of these do:
//   - an operation is pinned (t.Operation, from the fixed arguments only);
//   - the operation is a read on its own words: it starts with a read verb,
//     no later word starts any verb a rule knows, and no irreversible,
//     delete, money or access word is in it (classed without the read-only
//     mark, so get_..._void or get_payouts never passes);
//   - the tool is planque's read-only and its vendor doesn't mark it
//     destructive;
//   - the tool's name has no write word in it (nameWriteWords, or any verb
//     a rule knows);
//   - the tool isn't on the control server.
func pinnedRead(t ClassedTool, decisive string) bool {
	if !t.ReadOnly || t.Destructive || t.Money || t.Control {
		return false
	}
	// An operation spelled with anything but ASCII letters, digits and
	// underscores is no read the gateway knows: a vendor that folds Unicode
	// case or compatibility forms (dotless i, long s, fullwidth letters) may
	// run it as another operation, and a pinned twin (foldedOperation) can't
	// meet it. So the read path lowers only spellings a twin can match.
	if !plainOperation(t.Operation) {
		return false
	}
	// No pin, or a bare verb (Get), has no read verb with its underscore;
	// a verb with only underscores after it (Get_, Get__) names nothing read.
	op := snake(t.Operation)
	if !hasPrefix(op, readVerbs) {
		return false
	}
	if _, rest, _ := strings.Cut(op, "_"); strings.Trim(rest, "_") == "" {
		return false
	}
	// Classed on the universal classes without the read-only mark, the
	// operation is a plain write only when no irreversible, delete, money or
	// access word is in it (get_invoices_invoice_void, get_payouts).
	if nameClass(ClassedTool{}, op) != ClassWrite {
		return false
	}
	if _, rest, _ := strings.Cut(op, "_"); hasLaterVerb(rest) {
		return false
	}
	for _, n := range []string{decisive, strings.ToLower(t.Name)} {
		for _, w := range strings.Split(n, "_") {
			if w == "" {
				continue
			}
			if slices.Contains(nameWriteWords, w) || hasPrefix(w+"_", writeLikeVerbs()) {
				return false
			}
		}
	}
	return true
}

// hasLaterVerb says whether any word of rest starts a verb a rule knows:
// get_invoices_and_void, list_x_delete_y.
func hasLaterVerb(rest string) bool {
	words := strings.Split(rest, "_")
	for i := range words {
		if hasPrefix(strings.Join(words[i:], "_")+"_", allVerbs()) {
			return true
		}
	}
	return false
}

// writeLikeVerbs are every verb a rule knows but the read verbs: a word in a
// tool's name that is one of them says the tool may change things.
func writeLikeVerbs() []string {
	out := append([]string{}, irreversibleVerbs...)
	out = append(out, deleteVerbs...)
	return append(out, writeVerbs...)
}

// snake writes a CamelCase operation id as words joined by underscores:
// PostInvoicesInvoiceVoid is post_invoices_invoice_void.
// plainOperation says whether op is spelled only with ASCII letters, digits
// and underscores, and isn't empty.
func plainOperation(op string) bool {
	if op == "" {
		return false
	}
	for _, r := range op {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}

// camelWords is a camelCase name (an OpenAPI operation id: searchTickets,
// postReply) as its words joined by underscores, so its verb is a verb; any
// other name as it is.
func camelWords(name string) string {
	if !strings.ContainsRune(name, '_') && strings.ToLower(name) != name {
		return snake(name)
	}
	return name
}

// ruleName is a tool's name as the rules read it (ruleClassBy): its words
// (camelWords), lower-cased.
func ruleName(name string) string { return strings.ToLower(camelWords(name)) }

func snake(op string) string {
	var b strings.Builder
	for i, r := range op {
		if unicode.IsUpper(r) && i > 0 {
			b.WriteByte('_')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

var (
	readVerbs   = []string{"get_", "list_", "search_", "find_", "read_", "fetch_", "retrieve_", "lookup_", "describe_", "count_"}
	deleteVerbs = []string{"delete_", "remove_", "destroy_", "purge_", "erase_"}
	// export_ and forward_ move data out of the account (a forward discloses it to a new recipient; an export is the
	// usual first step of a bulk transfer), so they start closed with send and share: sharing personal data is a
	// sensitive action the owner opens on the Card.
	irreversibleVerbs = []string{"send_", "finalize_", "finalise_", "issue_", "invite_", "share_", "publish_", "submit_", "approve_", "sign_", "void_", "cancel_", "close_", "mark_", "unmark_", "export_", "forward_"}
	irreversibleWords = []string{"_status", "finaliz", "finalis", "credit_note", "reminder", "membership", "_invite", "_share", "_void", "uncollectible", "_send", "_export", "_forward"}
	moneyWords        = []string{"transfer", "payment", "payout", "refund", "charge", "card", "pay_", "_pay", "withdraw", "deposit", "money_request"}

	// The universal classes (every account's), generic and never per
	// vendor: nouns that only raise, show_ as one more read verb (a read
	// still needs the read-only mark too), and the write verbs a name needs
	// to stay a write rather than be unknown and closed.
	universalMoneyNouns = []string{"debit", "sepa", "beneficiar", "payment_link", "invoice_pay"}
	accessNouns         = []string{"membership", "member", "team", "role", "permission", "invite", "user", "bank_account", "api_key", "webhook", "oauth"}
	universalReadVerbs  = []string{"show_"}
	// markedReadVerbs are read verbs only for a tool planque marks read-only
	// and only when no other verb follows (markedRead): query_ queries a
	// mailbox or a table, and also names GraphQL endpoints that write.
	// Without the mark it is no verb, so the tool stays unknown and closed.
	markedReadVerbs = []string{"query_"}
	writeVerbs      = []string{"create_", "update_", "add_", "set_", "move_", "upload_", "attach_", "edit_", "modify_", "patch_", "change_", "rename_",
		"assign_", "unassign_", "copy_", "duplicate_", "restore_", "insert_", "append_", "replace_", "save_", "write_", "draft_", "upsert_",
		"tag_", "untag_", "label_", "unlabel_", "link_", "unlink_", "archive_", "unarchive_", "import_", "convert_", "generate_"}
)

// The browser tools named here (planque's browser@1), by their exact names at the vendor, as planque sends them in
// vendor_tool (a connection's own name may carry a suffix; the vendor's never does): each opens the page at its URL
// (the hosted browser loads it in a session of its own for every call, browse_read too), and a GET on a shop can act
// (a cart-add, unsubscribe or confirm link), so each is a write, never a read, whatever the connector marks.
// browse_find finds elements on the page it opens; browse_view sorts, filters or pages a list, or follows a link on the
// sites, and sends nothing typed (the structured read): both open the page first, so both are writes too.
// browse_hand puts a step in front of the person on the page: a write too. browse_look opens the page and answers a
// picture of it with its secret fields covered: it opens the page first, so a write too. browse_product opens the page
// and answers its structured product facts: it opens the page first, so a write too. browse_product_data reads the same facts
// with no browser, by one plain GET of the page: that GET can act as any other, so a write too. Named,
// none falls to irreversible as unknown on the universal classes. browse_act and browse_pay keep the rules' class (a
// write, unknown on the universal classes; money by _pay). Exact names only: another app's longer name that starts
// the same way is no browser tool.
var browseWrites = []string{"browse_open", "browse_read", "browse_checkout", "browse_find", "browse_view", "browse_hand", "browse_look", "browse_product", "browse_product_data"}

// The browser tools that are reads, by their exact vendor names: browse_hand_result gives back the connection server's
// stored answer to a step handed to the person (the page as it was captured then), and opens no browser, loads no
// page and sends nothing to a site. A read with planque's read_only mark, as any read is; a write without it, never
// unknown and closed.
var browseReads = []string{"browse_hand_result"}

// The platform's own tools on the account's control server, by their exact names, named only there (ClassedTool.Control):
// each acts inside the platform, on the owner's own agents, and none sends anything outside, moves money or deletes. A
// taf's own writes outside still go through that taf's own Cards. Named, none falls to irreversible as unknown on the
// universal classes. The door tools (door_answer_ and door_send_ plus a taf's id) send to people outside: they're
// not named here and keep their class, and their Cards open it.
//
// The reads: the account's tafs, versions and open runs (tafs_state); one run (taf_run); what's wrong with a taf
// (taf_check); what a taf will likely use (taf_estimate); the plans on sale (taf_offering); the app on the person's
// device during a drive (app_look). A read with the read-only mark, as any read is; a write without it, never unknown
// and closed.
var controlReads = []string{"tafs_state", "taf_run", "taf_check", "taf_estimate", "taf_offering", "app_look"}

// The writes: a task or message for a taf, which then acts under its own Cards (taf_task); stopping a run, whose held
// calls are withdrawn and which only ever sends less (run_stop); pausing a schedule (taf_pause) and resuming it
// (taf_resume, which never lifts a halt: only the person does, in tafs); drafting
// a door, which makes nothing (taf_door_api); drafting a version, which runs nothing (taf_dial); trying one, which
// sends nothing (version_try); labels (taf_labels); missions (mission_create, mission); what the tafs know of the
// business (business_context); taps, typing and scrolling in the app during a drive, where the app refuses any touch
// that confirms (app_act); a taf's own items, which it keeps for the person inside tafs (create_item, and update_item,
// which keeps each item's earlier versions, sends nothing out and deletes nothing: an item fires no message, and there
// is no item delete). The item reads, list_items and read_item, are reads by their verbs, with the read-only mark.
//
// Never named, so irreversible: web_read, whose URL goes to a host the call names and can carry the run's context in
// its path and query; taf_results, which sets where results go; version_install, which changes what runs unattended
// later. Their Cards open irreversible, with a count.
var controlWrites = []string{"taf_task", "run_stop", "taf_pause", "taf_resume", "taf_door_api", "taf_dial", "version_try", "taf_labels",
	"mission_create", "mission", "business_context", "app_act", "create_item", "update_item"}

// ownListTools keep and read a taf's own items (create_item and update_item above, and their reads).
var ownListTools = []string{"create_item", "update_item", "list_items", "read_item"}

// OwnListParam tells KIFF a call is on the taf's own list (ownList).
const OwnListParam = contract.ParamOwnList

// ownList says whether t keeps or reads the calling taf's own list: one of those tools, control-marked, on one of the
// platform's own control servers. A person's own server marked control is none, whatever it names its tools.
func (t Tool) ownList() bool {
	return t.Control && OnControlHost(t.UpstreamURL) && slices.Contains(ownListTools, strings.ToLower(t.classedName()))
}

// controlHosts are the platform's own control servers (KIFF_CONTROL_HOSTS, URLs), set once at start. The control mark
// alone isn't the platform's: a person can mark any verify-mode server of theirs as control, so the platform's own tools
// are named only on a control-marked tool on one of these hosts. None set: none is named.
var controlHosts atomic.Pointer[[]string]

// SetControlHosts sets the platform's own control servers' URLs (blank entries name none).
func SetControlHosts(urls []string) {
	var hs []string
	for _, u := range urls {
		if u = strings.TrimSpace(u); u != "" {
			hs = append(hs, u)
		}
	}
	controlHosts.Store(&hs)
}

// planqueURLs are the planques this KIFF runs beside (KIFF_PLANQUE_URLS), set once at start. A reviewed row that holds
// only by planque's cut lowers a tool only on one of their grants. None set: no tool is one.
var planqueURLs atomic.Pointer[[]string]

// SetPlanqueURLs sets the planques this KIFF runs beside (blank entries name none).
func SetPlanqueURLs(urls []string) {
	var ps []string
	for _, u := range urls {
		if u = strings.TrimSpace(u); u != "" {
			ps = append(ps, u)
		}
	}
	planqueURLs.Store(&ps)
}

// onPlanqueGrant says whether t is one of planque's grants, for any account: relayed to <planque>/mcp/<account>/<grant>
// on a planque this KIFF runs beside, with that address as its permit audience (planqueGrant). A verify-mode or sealed
// tool on planque's host is none: KIFF can't tell its answers come from a grant.
func onPlanqueGrant(t Tool) bool {
	if t.onTestGrant() != "" {
		return true
	}
	ps := planqueURLs.Load()
	if ps == nil {
		return false
	}
	_, grant := planqueGrant(t, *ps)
	return grant != ""
}

// OnControlHost says whether a tool's URL is on one of the platform's own control servers' hosts.
func OnControlHost(raw string) bool {
	hs := controlHosts.Load()
	return hs != nil && onRelayHost(raw, *hs)
}

// controlNamed says whether t is one of the platform's own tools, named on the account's control server.
func controlNamed(t ClassedTool) bool {
	n := strings.ToLower(t.Name)
	return t.Control && (slices.Contains(controlReads, n) || slices.Contains(controlWrites, n))
}

func hasPrefix(s string, ps []string) bool {
	for _, p := range ps {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func containsAny(s string, ws []string) bool {
	for _, w := range ws {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// NarrowOpenings are the one-value openings the tool's app table gives it,
// or none: then a Card opens its class whole.
func (t Tool) NarrowOpenings() []NarrowOpening {
	if about := t.about(); about != "" {
		return []NarrowOpening{{Argument: contract.ClassArgAbout, Value: about}}
	}
	tt, ok := tableEntry(t.App, t.rowName())
	if !ok {
		return nil
	}
	return tt.narrow
}

// ClassParam is the parameter KIFF is told the call's class in (K4). The
// gateway sets it from the tool, after the agent's arguments, so an agent
// can't name its own (apps/api GatewayClassParam).
const ClassParam = contract.ParamClass

// CaseReadParam tells KIFF the call is a refund case's own read
// (caseReader), set only from the context caseReader marks, never from the
// agent's arguments (params starts empty). apps/api reads it only on a call
// whose body it verified as the gateway's own (GatewayCaseReadParam), and
// then never holds that read for the owner: its answer stays in KIFF.
const CaseReadParam = contract.ParamCaseRead

// Class is the tool's class (Classify), from its name at the vendor, its
// app, planque's read_only and the profile's money mark.
func (t Tool) Class() Class {
	c, _ := t.ClassBy()
	return c
}

// WorstClass is the worst class a call of the tool can take: its own class
// (ClassBy), or a reviewed condition's when one of its calls can take that
// instead (CallClassBy), whichever is worse. A condition can lower a call's
// class (steps that submit nothing are a write), so the tool's own class
// stands as the worst unless the condition raises it.
func (t Tool) WorstClass() Class {
	c := t.Class()
	if tt, ok := tableEntry(t.App, t.rowName()); ok && tt.condition != nil {
		c = worse(c, worse(tt.condition.Then, minimumOf(ClassedTool{ReadOnly: t.ReadOnly, Money: t.Money})))
	}
	if t.sheds() && !t.neverCarriesItsFact() {
		c = worse(c, ClassIrreversible)
	}
	return c
}

// ClassBy is the tool's class and why (ClassifyBy). A write whose effect
// nothing reviewed proves (unproved) is irreversible, ClassByUnproved: a write
// is unknown until proved, and unknown stays closed until a Card opens it for
// the tool (default-deny: unknown or renamed is never open). Its owner opens it
// once, on the Card Coach drafts at setup, and its calls then run within that
// Card's count; a call no Card opens is refused as closed, and the taf asks.
func (t Tool) ClassBy() (Class, string) {
	c, by := ClassifyBy(t.classedTool())
	if t.caseRead && lookAbout(t.classedTool()) != "" {
		c = ClassRead
	}
	if t.neverCarriesItsFact() {
		return ClassWrite, ""
	}
	if t.HandOver && c.rank() < ClassIrreversible.rank() {
		return ClassIrreversible, ""
	}
	if c == ClassWrite && t.unproved() && !t.draftFixed() {
		return ClassIrreversible, ClassByUnproved
	}
	if c == ClassRead && t.answerHandsOut() {
		// A read whose output schema hands out access is no read: it's
		// irreversible and asks every call (handsOut), whatever its name.
		return ClassIrreversible, ""
	}
	return c, by
}

// draftFixed says whether t is a create its relay read as making a draft
// and leaving nothing to send it, on KIFF's own terms: the relay's evidence
// names a field fixed to "draft" (the owner's own term), and the tool's own
// fixed arguments hold it there, so no call can set another; its name at the
// vendor is a create, by KIFF's own verb rule; nothing marks it money, read,
// destructive or the platform's own; it pins no vendor operation; and no
// reviewed or draft row of its app names it, a row standing over any
// evidence (Qonto's reviewed create_client_invoice keeps its condition).
// Then the rules' raise for an unproved write, and for creating an invoice,
// is lifted, and only those (ClassBy, nameClass).
func (t Tool) draftFixed() bool {
	d := t.DraftFixed
	if d == nil || d.Field == "" || d.Value != "draft" {
		return false
	}
	if t.Money || t.ReadOnly || t.DestructiveHint || t.Control || t.pinnedOperation() != "" {
		return false
	}
	if !strings.HasPrefix(ruleName(t.classedName()), "create_") {
		return false
	}
	if _, ok := tableEntry(t.App, t.rowName()); ok {
		return false
	}
	if _, ok := draftEntry(t.App, t.Name); ok {
		return false
	}
	fixed, err := t.fixedArgs()
	if err != nil {
		return false
	}
	v, ok := fixed[d.Field].(string)
	return ok && v == "draft"
}

// classedTool is t as Classify reads it.
func (t Tool) classedTool() ClassedTool {
	return ClassedTool{Held: t.heldArgs(), App: t.App, Name: t.classedName(), Row: t.rowName(), ReadOnly: t.ReadOnly, Money: t.Money, Destructive: t.destructive(), Operation: t.pinnedOperation(), Control: t.Control && OnControlHost(t.UpstreamURL), Settable: t.settable(), Own: argName(t.IdempotencyArg), Planque: t.asked || onPlanqueGrant(t), DraftFixed: t.draftFixed()}
}

// classReviewed says whether a call of class c is irreversible on review:
// its app's reviewed table says irreversible for the tool (a rule that
// raised a table's write doesn't count), or the tool is the platform's own,
// on its own control host, where every tool is the platform's and none moves
// money (web_read, taf_results and version_install, irreversible as unknown,
// included). A person's own server marked control is no control host.
func (t Tool) classReviewed(c Class) bool {
	if c != ClassIrreversible {
		return false
	}
	if t.Control && OnControlHost(t.UpstreamURL) {
		return true
	}
	if t.about() != "" {
		return true // somebody read what the look answers, by the tool's own name or as the same call pinned (lookAbout)
	}
	tc, ok := tableClass(t.App, t.rowName())
	return ok && tc == ClassIrreversible
}

// unproved says whether nothing reviewed says what t does: no reviewed
// table row, no reviewed catalog profile declaring an effect that moves no
// money and reaches no one outside (ReviewedEffect), and not one of the
// platform's own tools on its own control host. A name can't say what a call
// does: a subscription bills a saved card, a mail rule forwards every later
// mail, a deploy key lets someone in, and each is named as a plain write.
func (t Tool) unproved() bool {
	if t.ReviewedEffect || t.opensPages() {
		return false
	}
	if t.Control && OnControlHost(t.UpstreamURL) && controlNamed(ClassedTool{Name: t.classedName(), Control: true}) {
		return false
	}
	_, ok := tableEntry(t.App, t.rowName())
	return !ok
}

// Conditioned says whether its app's reviewed table has a condition that can
// lower this tool's class on a call (create_client_invoice with status:
// draft).
func (t Tool) Conditioned() bool {
	tt, ok := tableEntry(t.App, t.rowName())
	return ok && tt.condition != nil
}

// operationArgs are the fixed arguments a narrowed tool pins its vendor
// operation in.
var operationArgs = []string{"stripe_api_operation_id"}

// pinnedOperation is the vendor operation the tool's fixed arguments pin,
// or "".
func (t Tool) pinnedOperation() string {
	fixed, err := t.fixedArgs()
	if err != nil {
		return ""
	}
	for _, k := range operationArgs {
		if op, ok := fixed[k].(string); ok {
			return op
		}
	}
	return ""
}

// classedName is the tool's name at its vendor: what its class is read from.
func (t Tool) classedName() string {
	switch {
	case t.VendorTool != "":
		if slug := t.aliasedSlug(); slug != "" {
			return slug
		}
		return t.VendorTool
	case t.UpstreamTool != "":
		return t.UpstreamTool
	}
	return t.Name
}

// connectorAlias is the name a connector registers a managed app's tool
// under when the provider's own name doesn't fit a gateway tool name:
// "connector_" and the first 16 bytes of SHA-256 over the toolkit, a
// newline and the provider's tool slug, in hex. Connections registered
// before the connector sent the slug itself carry it as their vendor tool.
var connectorAlias = regexp.MustCompile(`^connector_[0-9a-f]{32}$`)

// aliasedLogged holds the app and slug of each tool aliasedSlug has said it
// classes by its provider's name, so it says so once per process.
var aliasedLogged sync.Map

// aliasedSlug is the provider's own tool name behind a connector's alias, when
// the tool's name is that exact slug: the name, hashed with the toolkit as
// the alias was, gives back the alias. Nobody can pick a name that hashes to
// another tool's alias, so a name only ever stands for the tool the alias
// does. The toolkit is the connection's app, or, for a connection that names
// none, the slug's first word, as a provider's slugs start with their
// toolkit (OUTLOOK_QUERY_EMAILS). "" when
// the vendor tool isn't an alias or no name hashes to it: the alias is then
// classed as it is, unknown and closed. Only a hash that matches counts, so
// every form of the name tried is only a guess the hash then proves.
func (t Tool) aliasedSlug() string {
	if !connectorAlias.MatchString(t.VendorTool) {
		return ""
	}
	var names []string
	for _, name := range []string{t.UpstreamTool, t.Name} {
		names = append(names, name)
		// A second registration of the same tool carries a suffix of its own
		// (OUTLOOK_QUERY_EMAILS_5vjs): the name without it is tried too.
		if i := strings.LastIndex(name, "_"); i > 0 {
			names = append(names, name[:i])
		}
	}
	for _, name := range names {
		for _, slug := range []string{name, strings.ToUpper(name)} {
			if slug == "" {
				continue
			}
			// The toolkit is the connection's app; the slug's first word only for
			// a connection that names no app, so the app's own table is the one
			// read for whatever the alias proves.
			kit := strings.ToLower(t.App)
			if first, _, ok := strings.Cut(slug, "_"); ok && kit == "" {
				kit = strings.ToLower(first)
			}
			if kit == "" {
				continue
			}
			sum := sha256.Sum256([]byte(kit + "\n" + slug))
			if "connector_"+hex.EncodeToString(sum[:16]) == t.VendorTool {
				if _, seen := aliasedLogged.LoadOrStore(t.App+"\x00"+slug, true); !seen {
					slog.Info("gateway: a tool under its connector's alias is classed by its provider's name",
						slog.String("app", t.App), slog.String("tool", slug))
				}
				return slug
			}
		}
	}
	return ""
}

// ClassArgsParam carries a call's values for the arguments an opening can
// name (apps/api GatewayClassArgsParam).
const ClassArgsParam = contract.ParamClassArgs

//go:embed classes/*.json
var classFiles embed.FS

// classFS is where loadTables reads classes/*.json: the embedded tables, or a
// test's own.
var classFS fs.FS = classFiles

// ClassTable is a reviewer's file of an app's tools and their classes
// (classes/<app>.json): each tool's name at the vendor and its class, and a
// condition under which a call of it is another class (create_client_invoice
// with status draft is a write), plus the categories' openings, whose
// arguments a call's class carries to KIFF.
type ClassTable struct {
	App string `json:"app"`
	// OnlyLooks are the app's looks somebody read against the vendor's API,
	// and what they read (onlyLooks): on planque's grants each is a read,
	// whatever its name says.
	OnlyLooks *onlyLooks `json:"only_looks"`
	Tools     []struct {
		Name      string          `json:"name"`
		Class     Class           `json:"class"`
		Condition *classCondition `json:"condition"`
		Operation *classOperation `json:"operation"`
		// Fixed are arguments KIFF always sends for this tool, whatever its
		// connection says, and the agent can't set (send_client_invoice:
		// by_einvoice false, the email channel only).
		Fixed map[string]any `json:"fixed"`
		// WhenFixed is the tool with arguments KIFF fixes on every call of it,
		// where they make each call do less than its worst (rowName).
		WhenFixed *whenFixed `json:"when_fixed"`
		// RunsText is what its connection fixes where the tool takes nothing out and its text may run as a formula, and why.
		RunsText *textRuns `json:"runs_text"`
		// InvoiceAsk is the read that says what an invoice call's owner ask
		// shows, and a send's recipients on file (invoice_ask.go).
		InvoiceAsk *invoiceAsk `json:"invoice_ask"`
		// HandsOut is what the call gives its caller that lets whoever holds
		// it in, with no sign-in: "credential" (a key, token, session or
		// secret) or "link" (a bearer link: a download, upload, share or
		// setup URL). Every such call asks its owner, whatever a Card counts
		// (Tool.ownerAsk): a count can't say who ends up holding it.
		HandsOut string `json:"hands_out"`
		// Kind is what the call does, as its review says
		// (design/class-by-kind.md): read, hands_out, write, irreversible,
		// delete or money. It must agree with Class and HandsOut (kindHolds),
		// or the table isn't read and the gateway doesn't start. It never
		// lowers a class: a row only raises, as before, so a kind read on a
		// tool a name raises (a reviewed read of users) stays raised.
		Kind string `json:"kind"`
		// About says whose-record facts of a look whose answer is somebody else's (kind others_record): one or more of
		// contract.Abouts, from the vendor's page or a real answer, which its why names.
		About []string `json:"about"`
		// Draft marks a row no person has checked against the vendor's
		// reference yet (Coach's first draft of an app's table). A draft row
		// only raises the tool's class, and counts for nothing as review: it
		// never makes a call reviewed (classReviewed), proved (unproved),
		// known (known) or named (TableNames), and it carries no condition,
		// operation, fixed argument, invoice read or category opening.
		Draft bool `json:"draft"`
		// Does is the fact its review found (takes_out, outside, lets_in,
		// money, held, plain, read), as a listed tool carries it (MetaDoes).
		Does string `json:"does"`
		// UnlessOnly are the arguments that don't carry that fact, on a tool
		// whose fact sits in one of its arguments: an event's guests, a new
		// file's folder. A call that sends only these isn't held for it
		// (shed.go). The harmless ones are named, never the ones that carry it:
		// an argument the vendor adds later keeps the fact until it's read.
		UnlessOnly []string `json:"unless_only"`
		// UnlessValue are arguments that don't carry it at one value alone, by name: the person's own calendar, nobody told of the
		// event. Any other value of one keeps the fact.
		UnlessValue map[string]json.RawMessage `json:"unless_value"`
		// LinkIn and LinkSigned say where the link the tool hands out is in its answer: the fields the vendor's reference
		// puts it in (a dot for one inside another: attachments.url), or a link signed the way a published format says.
		// A password or a secret that lets its holder in as that link does, and that planque leaves out with it, is named here too.
		// planque takes it out by this, and never by how a link looks (linkPlace). LinksKept are the fields of the same answer
		// whose link stays: an address that asks who opens it, or a list's next page. In a field that's in
		// neither, one that holds an id of the answer goes, so an app that renames its cancel link hands nobody's booking
		// out; an ordinary one stays, since a person may have written it.
		LinkIn     []string `json:"link_in"`
		LinksKept  []string `json:"links_kept"`
		LinkSigned bool     `json:"link_signed"`
		// Looks says which vendor call a read makes, where that's written, and
		// how we know: only a read that says it is made in a practice run.
		Looks *looks `json:"looks"`
	} `json:"tools"`
	// HandsOutWhen are the app's calls that hand out access only by what
	// they ask for: a read whose select names a field that is a bearer link
	// (OneDrive's @microsoft.graph.downloadUrl). Every tool of the app is
	// held to them (Tool.handsOutOnCall).
	HandsOutWhen []handsOutWhen `json:"hands_out_when"`
	// HandsOutUnless are the app's reads that may answer a bearer link with
	// no select at all (the vendor doesn't say it leaves it out): each of
	// its tools hands it out unless the call's select leaves it out
	// (Tool.handsOutOnCall). Unknown is closed.
	HandsOutUnless []handsOutUnless `json:"hands_out_unless"`
	// Operations are the app's reviewed operations of a broad tool, each a
	// GET in the vendor's own API reference (operationRow).
	Operations []operationRow `json:"reviewed_operations"`
	// Describers are the app's reviewed describing tools, each answering an
	// operation's parameters and never its data (describerRow).
	Describers []describerRow `json:"reviewed_describers"`
	// Nouns are the universal nouns that mean something else in this app
	// (nounRow): Trello's card is a card on a board, not a payment card.
	Nouns []nounRow `json:"nouns"`
	// Twins are the app's pinned operations of a broad tool that answer what
	// a reviewed named tool of the same table answers (pinnedTwin): they take
	// that tool's class and hands_out, and one whose row says which arguments it
	// holds is a look where that tool is one (sameLook).
	Twins []pinnedTwin `json:"pinned_twins"`
	// Acts are the app's pinned operations of a broad tool that do what a
	// reviewed named tool of the same table does (pinnedAct).
	Acts []pinnedAct `json:"pinned_acts"`
	// Called are the rows of calls on the vendor's own API, by where each goes (calledRow).
	Called []calledRow `json:"called"`
	// Figures are the calls with a sum in them that no Card counts, by where each goes (figureRow).
	Figures    []figureRow `json:"figures"`
	Categories map[string]struct {
		Opens []struct {
			Name      string          `json:"name"`
			Condition *classCondition `json:"condition"`
		} `json:"opens"`
	} `json:"categories"`
}

type classCondition struct {
	Argument string `json:"argument"`
	Equals   string `json:"equals"`
	Then     Class  `json:"then"`
	// Steps: Argument is a list of browser steps (planque's browse_act), and
	// the condition holds when none of them submits, read fail-closed
	// (stepsSubmitNothing). Equals is then unused.
	Steps bool `json:"steps,omitempty"`
}

// handsOutWhen is one app-wide rule: a call of any of the app's tools whose
// Arguments name any of Names (in any case, anywhere in the value) hands out
// HandsOut. An argument KIFF can't read as text or a list of text counts as
// naming them: unknown is closed.
type handsOutWhen struct {
	Arguments []string `json:"arguments"`
	Names     []string `json:"names"`
	HandsOut  string   `json:"hands_out"`
	Why       string   `json:"why"`
}

// handsOutUnless is one rule over a list of the app's tools, each of which
// takes every name in Select: a call of one of them hands out HandsOut
// unless one of Select is sent, under that exact name, readable as text
// or a list of text, not empty, naming none of Names and no "*", and none of
// Expand is sent (an expanded relation comes back whole). An absent, null
// or false Expand isn't sent.
type handsOutUnless struct {
	Tools    []string `json:"tools"`
	Select   []string `json:"select"`
	Expand   []string `json:"expand"`
	Names    []string `json:"names"`
	HandsOut string   `json:"hands_out"`
	Why      string   `json:"why"`
}

func (u handsOutUnless) holds() bool {
	return len(u.Tools) > 0 && len(u.Select) > 0 && len(u.Names) > 0 && !slices.Contains(u.Tools, "") && !slices.Contains(u.Select, "") &&
		!slices.Contains(u.Expand, "") && !slices.Contains(u.Names, "") && u.HandsOut != "" && handsOutHolds(u.HandsOut, ClassIrreversible) &&
		strings.TrimSpace(u.Why) != ""
}

// leftOut says whether the call's own select leaves the rule's names out:
// a select sent, readable, not empty, naming none of them and no "*", and
// no expand sent. A select counts only under a name in Select exactly as
// the vendor spells it, which is the name every tool in the rule takes: a
// select under any other name never leaves the link out. An expand counts
// under any case, since it only closes.
func (u handsOutUnless) leftOut(callArgs map[string]any) bool {
	selected := false
	for k, v := range callArgs {
		if slices.Contains(u.Expand, strings.ToLower(k)) && v != nil && v != false {
			return false
		}
		if !slices.Contains(u.Select, k) || v == nil {
			continue
		}
		if valueNames(v, append(slices.Clone(u.Names), "*")) || isEmptySelect(v) {
			return false
		}
		selected = true
	}
	return selected
}

// isEmptySelect says a select holds nothing: blank text or an empty list,
// which the vendor may read as no select at all.
func isEmptySelect(v any) bool {
	switch x := v.(type) {
	case string:
		return strings.Trim(x, " ,") == ""
	case []any:
		return len(x) == 0
	}
	return false
}

// holds says whether a rule can stand as its table gives it (lowercased): at
// least one argument and one name, none empty, a credential or a link, and
// the reviewer's why.
func (w handsOutWhen) holds() bool {
	return len(w.Arguments) > 0 && len(w.Names) > 0 && !slices.Contains(w.Arguments, "") && !slices.Contains(w.Names, "") &&
		w.HandsOut != "" && handsOutHolds(w.HandsOut, ClassIrreversible) && strings.TrimSpace(w.Why) != ""
}

// classOperation is a tool whose call does one of several things, each a
// flag of its own (change_client_invoice_status: finalize, cancel,
// unmark_as_paid). The call's operation, under Name, is the one flag it sets
// true, or OperationMixed for none or more than one. KIFF derives it from
// the flags and never reads it from the call: an agent that sends its own
// "operation" next to cancel: true matches nothing.
type classOperation struct {
	Name  string   `json:"name"`
	OneOf []string `json:"one_of"`
	// Else is the operation of a call that sets none of the flags, when the
	// vendor gives that a meaning of its own (send_client_invoice: no
	// by_einvoice is the email channel). Empty: such a call is mixed.
	Else string `json:"else,omitempty"`
}

// OperationMixed is the operation of a call that sets none of its tool's
// flags, or more than one: no opening matches it.
const OperationMixed = "mixed"

// of is the call's operation, from its flags alone. It fails closed: a
// flag counts as set unless it's absent, null or false, so a flag sent as
// "true", 1 or anything else beside finalize makes the call mixed, never
// finalize.
func (o *classOperation) of(callArgs map[string]any) string {
	set := ""
	for _, flag := range o.OneOf {
		if v, present := callArgs[flag]; present && v != nil && v != false {
			if set != "" {
				return OperationMixed
			}
			set = flag
		}
	}
	if set == "" {
		if o.Else != "" {
			return o.Else
		}
		return OperationMixed
	}
	return set
}

type tableTool struct {
	class     Class
	condition *classCondition
	operation *classOperation
	// args are the arguments an opening or condition names for this tool.
	args []string
	// narrow are the openings the table's categories give this tool for one
	// value (send_invoices: change_client_invoice_status for operation =
	// finalize), the narrowest a Card's draft is given.
	narrow []NarrowOpening
	// about is what somebody else's record in its answer is about (contract.AboutValue), or "".
	about string
	// fixed are the table's fixed arguments for the tool (Tool.fixedArgs).
	fixed map[string]any
	// invoiceAsk is the table's invoice read for the tool, or nil.
	invoiceAsk *invoiceAsk
	// handsOut is the table's hands_out for the tool: "credential", "link"
	// or "".
	handsOut string
	// linkSaid: the row says where that link is in the answer (linkPlace).
	linkSaid bool
	// linkIn are the fields that hold it, which the relay leaves out of a look's answer (Tool.rowLeavesOut).
	linkIn []string
	// does is the fact the row's review found, and unlessOnly the arguments
	// that don't carry it (shed.go).
	does       string
	unlessOnly []string
	// unlessValue are those that don't carry it at one value alone (UnlessValue).
	unlessValue map[string]json.RawMessage
	// looks is how we know which vendor call the tool makes (looks, practice.go),
	// or "" when nobody read what it does.
	looks string
	// looksInputs are the inputs its row was read with.
	looksInputs []string
}

// NarrowOpening is an opening for one argument's value, as a reviewed
// table's category names it.
type NarrowOpening struct {
	Argument string `json:"argument"`
	Value    string `json:"value"`
	// Category is the reviewed category the opening belongs to
	// ("send_invoices"), so KIFF words the owner's line as that category's.
	Category string `json:"category,omitempty"`
}

var (
	tablesOnce sync.Once
	tables     map[string]map[string]tableTool
	// handsOutRules are each app's handsOutWhen, lowercased.
	handsOutRules map[string][]handsOutWhen
	// handsOutUnlessRules are each app's handsOutUnless, by tool name, the
	// arguments and names lowercased.
	handsOutUnlessRules map[string]map[string]handsOutUnless
	// drafts are each app's draft rows, by tool name: they only raise
	// (draftEntry).
	drafts map[string]map[string]tableTool
	// operations are each app's reviewed operation rows, by tool and
	// operation (operationKey).
	operations map[string]map[string]operationRow
	// describers are each app's reviewed describing rows, by tool.
	describers map[string]map[string]describerRow
	// appNouns are each app's reviewed noun rows (nounRow), by app.
	appNouns map[string][]nounRow
	// twins are each app's pinned twins, by tool and operation
	// (twinKey).
	twins map[string]map[string]pinnedTwin
	// looksOnly are each app's looks somebody read (onlyLooks), by app.
	looksOnly map[string][]string
	// looksAbout are those of them that tell of people, and what, by app and name (lookAbout).
	looksAbout map[string]map[string]string
	tablesErr  error
)

func loadTables() {
	tables = map[string]map[string]tableTool{}
	handsOutRules = map[string][]handsOutWhen{}
	handsOutUnlessRules = map[string]map[string]handsOutUnless{}
	drafts = map[string]map[string]tableTool{}
	operations = map[string]map[string]operationRow{}
	describers = map[string]map[string]describerRow{}
	appNouns = map[string][]nounRow{}
	twins = map[string]map[string]pinnedTwin{}
	acts = map[string]map[string]pinnedAct{}
	called = map[string]calledRow{}
	figures = map[string]figureRow{}
	looksOnly, looksAbout = map[string][]string{}, map[string]map[string]string{}
	entries, err := fs.ReadDir(classFS, "classes")
	if err != nil {
		tablesErr = err
		return
	}
	for _, e := range entries {
		raw, err := fs.ReadFile(classFS, "classes/"+e.Name())
		if err != nil {
			tablesErr = err
			return
		}
		var t ClassTable
		if err := json.Unmarshal(raw, &t); err != nil {
			tablesErr = fmt.Errorf("classes/%s: %w", e.Name(), err)
			return
		}
		app := strings.ToLower(strings.TrimSpace(t.App))
		for _, w := range t.HandsOutWhen {
			r := handsOutWhen{HandsOut: w.HandsOut, Why: w.Why}
			for _, a := range w.Arguments {
				r.Arguments = append(r.Arguments, strings.ToLower(strings.TrimSpace(a)))
			}
			for _, n := range w.Names {
				r.Names = append(r.Names, strings.ToLower(strings.TrimSpace(n)))
			}
			if !r.holds() {
				tablesErr = fmt.Errorf("classes/%s: a hands_out_when rule that isn't one", e.Name())
				return
			}
			handsOutRules[app] = append(handsOutRules[app], r)
		}
		for _, u := range t.HandsOutUnless {
			r := handsOutUnless{Tools: u.Tools, HandsOut: u.HandsOut, Why: u.Why}
			low := func(in []string) (out []string) {
				for _, a := range in {
					out = append(out, strings.ToLower(strings.TrimSpace(a)))
				}
				return out
			}
			// Select keeps the vendor's spelling: a call's select counts only
			// under that exact name (leftOut).
			for _, a := range u.Select {
				r.Select = append(r.Select, strings.TrimSpace(a))
			}
			r.Expand, r.Names = low(u.Expand), low(u.Names)
			if !r.holds() {
				tablesErr = fmt.Errorf("classes/%s: a hands_out_unless rule that isn't one", e.Name())
				return
			}
			if handsOutUnlessRules[app] == nil {
				handsOutUnlessRules[app] = map[string]handsOutUnless{}
			}
			for _, name := range r.Tools {
				if _, twice := handsOutUnlessRules[app][name]; twice {
					tablesErr = fmt.Errorf("classes/%s: %s is in two hands_out_unless rules", e.Name(), name)
					return
				}
				handsOutUnlessRules[app][name] = r
			}
		}
		m := map[string]tableTool{}
		dm := map[string]tableTool{}
		for _, tool := range t.Tools {
			if !tool.Class.known() {
				tablesErr = fmt.Errorf("classes/%s: %s has class %q", e.Name(), tool.Name, tool.Class)
				return
			}
			if !aboutHolds(tool.Kind, tool.Class, tool.About) {
				tablesErr = fmt.Errorf("classes/%s: %s is kind %q as %s about %q", e.Name(), tool.Name, tool.Kind, tool.Class, tool.About)
				return
			}
			if !kindHolds(tool.Kind, tool.Class, tool.HandsOut) {
				tablesErr = fmt.Errorf("classes/%s: %s is kind %q as %s with hands_out %q", e.Name(), tool.Name, tool.Kind, tool.Class, tool.HandsOut)
				return
			}
			if _, twice := m[tool.Name]; twice {
				tablesErr = fmt.Errorf("classes/%s: %s has two rows", e.Name(), tool.Name)
				return
			}
			if _, twice := dm[tool.Name]; twice {
				tablesErr = fmt.Errorf("classes/%s: %s has two rows", e.Name(), tool.Name)
				return
			}
			if tool.Draft {
				// A draft only raises: it carries its class, kind and
				// hands_out, and nothing that answers or lowers a call.
				if tool.Condition != nil || tool.Operation != nil || tool.Fixed != nil || tool.InvoiceAsk != nil || tool.Looks != nil || tool.UnlessOnly != nil || tool.WhenFixed != nil || tool.RunsText != nil || tool.About != nil {
					tablesErr = fmt.Errorf("classes/%s: %s is a draft with more than its class", e.Name(), tool.Name)
					return
				}
				dm[tool.Name] = tableTool{class: tool.Class, handsOut: tool.HandsOut}
				continue
			}
			said, ok := linkPlace(tool.HandsOut, tool.LinkIn, tool.LinksKept, tool.LinkSigned)
			if !ok {
				tablesErr = fmt.Errorf("classes/%s: %s says where a link is, and hands none out, names no field or names one twice", e.Name(), tool.Name)
				return
			}
			tt := tableTool{linkSaid: said, linkIn: tool.LinkIn, class: tool.Class, condition: tool.Condition, operation: tool.Operation, fixed: tool.Fixed, invoiceAsk: tool.InvoiceAsk, handsOut: tool.HandsOut, does: tool.Does, unlessOnly: tool.UnlessOnly, unlessValue: tool.UnlessValue}
			if tt.unlessOnly != nil && (!shedHolds(tool.Does, tool.Class, tt.unlessOnly) || tool.HandsOut != "" || tool.Condition != nil || tool.Operation != nil) {
				tablesErr = fmt.Errorf("classes/%s: %s has an unless_only that isn't one", e.Name(), tool.Name)
				return
			}
			if !unlessValueHolds(tt) {
				tablesErr = fmt.Errorf("classes/%s: %s has an unless_value that isn't one", e.Name(), tool.Name)
				return
			}
			if !handsOutHolds(tool.HandsOut, tool.Class) {
				tablesErr = fmt.Errorf("classes/%s: %s hands out %q as %s", e.Name(), tool.Name, tool.HandsOut, tool.Class)
				return
			}
			if about := contract.AboutValue(tool.About); about != "" {
				if tool.Condition != nil || tool.Operation != nil || tool.Fixed != nil || tool.UnlessOnly != nil || tool.WhenFixed != nil {
					tablesErr = fmt.Errorf("classes/%s: %s reads somebody else's record, on conditions", e.Name(), tool.Name)
					return
				}
				tt.about = about
			}
			if tool.Looks != nil {
				if msg := tool.Looks.fault(tool.Class); msg != "" {
					tablesErr = fmt.Errorf("classes/%s: %s's look %s", e.Name(), tool.Name, msg)
					return
				}
				tt.looks, tt.looksInputs = tool.Looks.Known, tool.Looks.Inputs
			}
			if o := tool.Operation; o != nil && (o.Name == "" || len(o.OneOf) == 0 || slices.Contains(o.OneOf, o.Name) || slices.Contains(o.OneOf, OperationMixed) ||
				o.Else == OperationMixed || slices.Contains(o.OneOf, o.Else)) {
				tablesErr = fmt.Errorf("classes/%s: %s has an operation that isn't one", e.Name(), tool.Name)
				return
			}
			if c := tool.Condition; c != nil {
				if !c.Then.known() || c.Argument == "" || c.Steps && c.Equals != "" {
					tablesErr = fmt.Errorf("classes/%s: %s has a condition that isn't one", e.Name(), tool.Name)
					return
				}
				tt.args = append(tt.args, c.Argument)
			}
			m[tool.Name] = tt
			if f := tool.RunsText; f != nil {
				if msg := f.fault(tool.Class); msg != "" {
					tablesErr = fmt.Errorf("classes/%s: %s has a runs_text that isn't one %s", e.Name(), tool.Name, msg)
					return
				}
				own := map[string]any{}
				for k, v := range f.Fixed {
					own[k] = v
				}
				running[t.App+" "+tool.Name] = own
			}
			if f := tool.WhenFixed; f != nil {
				if msg := f.fault(tool.Class); msg != "" || tt.fixed != nil || tt.unlessOnly != nil || tt.condition != nil || tt.operation != nil || tt.handsOut != "" {
					tablesErr = fmt.Errorf("classes/%s: %s has a when_fixed that isn't one %s", e.Name(), tool.Name, msg)
					return
				}
				fixing[t.App+" "+tool.Name] = f.Fixed
				m[tool.Name+rowWhenFixed] = tableTool{class: f.Class, fixed: f.Fixed, does: f.Does}
			}
		}
		// In the categories' name order, so a tool's recorded openings read
		// the same at every start.
		for _, name := range slices.Sorted(maps.Keys(t.Categories)) {
			cat := t.Categories[name]
			for _, o := range cat.Opens {
				if _, draft := dm[o.Name]; draft {
					tablesErr = fmt.Errorf("classes/%s: category %s opens %s, a draft", e.Name(), name, o.Name)
					return
				}
				tt, ok := m[o.Name]
				if !ok || o.Condition == nil || o.Condition.Argument == "" {
					continue
				}
				if tt.about != "" || o.Condition.Argument == contract.ClassArgAbout {
					tablesErr = fmt.Errorf("classes/%s: category %s opens %s by what KIFF alone says", e.Name(), name, o.Name)
					return
				}
				tt.args = append(tt.args, o.Condition.Argument)
				tt.narrow = append(tt.narrow, NarrowOpening{Argument: o.Condition.Argument, Value: o.Condition.Equals, Category: name})
				m[o.Name] = tt
			}
		}
		tables[app] = m
		drafts[app] = dm
		if t.OnlyLooks != nil {
			if msg := t.OnlyLooks.fault(m, dm); msg != "" {
				tablesErr = fmt.Errorf("classes/%s: only_looks %s", e.Name(), msg)
				return
			}
			looksOnly[app], looksAbout[app] = t.OnlyLooks.Tools, map[string]string{}
			for name, words := range t.OnlyLooks.About {
				looksAbout[app][name] = contract.AboutValue(words)
			}
		}
		for _, o := range t.Operations {
			if msg := o.fault(); msg != "" {
				tablesErr = fmt.Errorf("classes/%s: operation %s %s %s", e.Name(), o.Tool, o.Operation, msg)
				return
			}
			if operations[app] == nil {
				operations[app] = map[string]operationRow{}
			}
			k := operationKey(o.Tool, o.Operation)
			if _, twice := operations[app][k]; twice {
				tablesErr = fmt.Errorf("classes/%s: operation %s %s has two rows", e.Name(), o.Tool, o.Operation)
				return
			}
			operations[app][k] = o
		}
		for _, d := range t.Describers {
			if msg := d.fault(); msg != "" {
				tablesErr = fmt.Errorf("classes/%s: describer %s %s", e.Name(), d.Tool, msg)
				return
			}
			if describers[app] == nil {
				describers[app] = map[string]describerRow{}
			}
			if _, twice := describers[app][d.Tool]; twice {
				tablesErr = fmt.Errorf("classes/%s: describer %s has two rows", e.Name(), d.Tool)
				return
			}
			describers[app][d.Tool] = d
		}
		for i, n := range t.Nouns {
			if msg := n.fault(app); msg != "" {
				tablesErr = fmt.Errorf("classes/%s: noun %q %s", e.Name(), n.Noun, msg)
				return
			}
			for _, before := range t.Nouns[:i] {
				if before.Noun == n.Noun {
					tablesErr = fmt.Errorf("classes/%s: noun %q has two rows", e.Name(), n.Noun)
					return
				}
			}
			appNouns[app] = append(appNouns[app], n)
		}
		for _, w := range t.Twins {
			if msg := w.fault(m, dm, operations[app]); msg != "" {
				tablesErr = fmt.Errorf("classes/%s: pinned twin %s %s %s", e.Name(), w.Tool, w.Operation, msg)
				return
			}
			if twins[app] == nil {
				twins[app] = map[string]pinnedTwin{}
			}
			k := twinKey(w.Tool, w.Operation)
			if _, twice := twins[app][k]; twice {
				tablesErr = fmt.Errorf("classes/%s: pinned twin %s %s has two rows", e.Name(), w.Tool, w.Operation)
				return
			}
			twins[app][k] = w
		}
		if why := takeFigures(t.Figures); why != "" {
			tablesErr = fmt.Errorf("classes/%s: %s", e.Name(), why)
			return
		}
		if why := takeCalled(t.Called); why != "" {
			tablesErr = fmt.Errorf("classes/%s: %s", e.Name(), why)
			return
		}
		for _, a := range t.Acts {
			if msg := a.fault(m, operations[app], twins[app]); msg != "" {
				tablesErr = fmt.Errorf("classes/%s: pinned act %s %s %s", e.Name(), a.Tool, a.Operation, msg)
				return
			}
			if acts[app] == nil {
				acts[app] = map[string]pinnedAct{}
			}
			k := twinKey(a.Tool, a.Operation)
			if _, twice := acts[app][k]; twice {
				tablesErr = fmt.Errorf("classes/%s: pinned act %s %s has two rows", e.Name(), a.Tool, a.Operation)
				return
			}
			acts[app][k] = a
		}
	}
}

// The kinds a class table row says a call is (design/class-by-kind.md): its
// class's name, or KindHandsOut.
const KindHandsOut = "hands_out"

// KindOthersRecord is the kind of a look whose answer is somebody else's pay, ids, bank or health (contract.Abouts): classed as
// what starts closed, since that person never met the agent, and a look all the same.
const KindOthersRecord = "others_record"

// aboutHolds says whether a row's about agrees with its kind: said, in contract.Abouts' words, on a row that reads somebody
// else's record, and on no other.
func aboutHolds(kind string, class Class, about []string) bool {
	if kind != KindOthersRecord {
		return len(about) == 0
	}
	return class == ClassIrreversible && contract.AboutValue(about) != ""
}

// kindHolds says whether a row's kind agrees with its class and hands_out:
// hands_out on a row that hands out a credential or a link, classed
// irreversible or delete; money on a money row, which may hand out too (a
// draft order's checkout link); and otherwise the class's own name, on a row
// that hands out nothing. A row with no kind doesn't hold.
func kindHolds(kind string, class Class, handsOut string) bool {
	switch kind {
	case KindHandsOut:
		return handsOut != "" && (class == ClassIrreversible || class == ClassDelete)
	case KindOthersRecord:
		return handsOut == "" && class == ClassIrreversible
	case string(ClassMoney):
		return class == ClassMoney
	case string(ClassRead), string(ClassWrite), string(ClassIrreversible), string(ClassDelete):
		return handsOut == "" && Class(kind) == class
	}
	return false
}

// draftEntry is app's draft row for the tool, if it has one and no reviewed
// row: a draft only ever raises (ClassifyBy, handsOut).
func draftEntry(app, name string) (tableTool, bool) {
	tablesOnce.Do(loadTables)
	if tablesErr != nil || app == "" {
		return tableTool{}, false
	}
	t, ok := drafts[strings.ToLower(app)][name]
	return t, ok
}

// tableFixed are the reviewed table's fixed arguments for a tool, or none.
func tableFixed(app, name string) map[string]any {
	t, ok := tableEntry(app, name)
	if !ok {
		return nil
	}
	return t.fixed
}

// ClassTablesErr is why the embedded tables couldn't be read, or nil; a
// process with a bad table refuses to start (cmd/gateway).
func ClassTablesErr() error {
	tablesOnce.Do(loadTables)
	return tablesErr
}

// TableNames says whether app's reviewed class table names the tool by its
// name at the vendor: the app a relay may give a tool kept with none.
func TableNames(app, vendorName string) bool {
	_, ok := tableEntry(app, vendorName)
	return ok
}

func tableEntry(app, name string) (tableTool, bool) {
	tablesOnce.Do(loadTables)
	if strings.HasPrefix(name, byCall) {
		row, ok := called[name]
		return tableTool{class: row.Class, about: contract.AboutValue(row.About)}, ok && tablesErr == nil
	}
	if tablesErr != nil || app == "" {
		return tableTool{}, false
	}
	t, ok := tables[strings.ToLower(app)][name]
	return t, ok
}

// ruleHolds says a hands_out rule about what (a credential or a link, as the
// rule itself says) holds t's calls: not one about a link, on a look whose
// links are left out of its answer (linksLeftOut), since the link such a call
// asks for never reaches the taf. A credential always holds.
func (t Tool) ruleHolds(what string) bool { return what != HandsOutLink || !t.linksLeftOut() }

// handsOutOnCall says this call of t hands out access by what it asks for:
// one of its app's hands_out_when rules names an argument the call sends,
// and that argument's value names one of the rule's fields, or isn't text
// or a list of text KIFF can read. A rule about a link counts for nothing on a
// look whose links are left out of its answer (ruleHolds). A call of a narrowed
// look that sends more than its grant names isn't that look (sameLook), and
// hands out what its twin does.
func (t Tool) handsOutOnCall(callArgs map[string]any) bool {
	if t.narrowedLook() && t.sendsUnnamed(callArgs) {
		return true
	}
	tablesOnce.Do(loadTables)
	app := strings.ToLower(t.raiseApp())
	if tablesErr != nil || app == "" {
		return false
	}
	if u, ok := handsOutUnlessRules[app][t.classedName()]; ok && t.ruleHolds(u.HandsOut) && !u.leftOut(callArgs) {
		return true
	}
	for _, r := range handsOutRules[app] {
		if !t.ruleHolds(r.HandsOut) {
			continue
		}
		for k, v := range callArgs {
			if v == nil || !slices.Contains(r.Arguments, strings.ToLower(k)) {
				continue
			}
			if valueNames(v, r.Names) {
				return true
			}
		}
	}
	return false
}

// valueNames says whether v, text or a list of text, holds any of names
// (lowercased) in any case; any other value is read as holding them.
func valueNames(v any, names []string) bool {
	switch x := v.(type) {
	case string:
		low := strings.ToLower(x)
		return slices.ContainsFunc(names, func(n string) bool { return strings.Contains(low, n) })
	case []any:
		return slices.ContainsFunc(x, func(e any) bool { return valueNames(e, names) })
	default:
		return true
	}
}

// handsOutHolds says whether a row's hands_out can stand as the table gives it:
// none, or a credential or a link on a row classed irreversible or worse.
func handsOutHolds(handsOut string, class Class) bool {
	if handsOut == "" {
		return true
	}
	return slices.Contains([]string{HandsOutCredential, HandsOutLink}, handsOut) && class.rank() >= ClassIrreversible.rank()
}

// appHosts are the vendors' own servers whose tools answer as an app's
// reviewed tools do, by that app's name: a tool the owner registers straight
// to Stripe's server answers as the Stripe relay's tool of the same name.
var appHosts = map[string]string{
	"api.githubcopilot.com": "github",
	"mcp.asana.com":         "asana",
	"mcp.atlassian.com":     "confluence",
	"mcp.cal.com":           "cal",
	"mcp.calendly.com":      "calendly",
	"mcp.dropbox.com":       "dropbox",
	"mcp.figma.com":         "figma",
	"mcp.monday.com":        "monday",
	"mcp.notion.com":        "notion",
	"mcp.sentry.dev":        "sentry",
	"mcp.slack.com":         "slack",
	"mcp.stripe.com":        "stripe",
	"mcp.supabase.com":      "supabase",
	"mcp.wrike.com":         "wrike",
}

// raiseApp is the app whose reviewed rows may raise t (handsOut): its own
// app, or, for a tool registered straight to a vendor's own server, the app
// that server answers as (appHosts), on https, with no user and no port but
// 443. A tool off a relay keeps no app
// (relayApp), since a table row can lower a class; a hands_out row only adds
// an ask, so it may come from the server's host. Never a lowering check:
// every class, opening and lowering still reads t.App. Only the hands-out
// checks read it (handsOut, handsOutOnCall, MayHandOut), which a test holds.
func (t Tool) raiseApp() string {
	if t.App != "" {
		return t.App
	}
	u, err := url.Parse(t.UpstreamURL)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return ""
	}
	// The default port however it's written (443, 0443), by its value as Go dials it.
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n != 443 {
			return ""
		}
	}
	// The host as it's reached: any case, and one trailing dot (the root) left off.
	return appHosts[strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")]
}

// HandsOutCredential and HandsOutLink are a class table row's hands_out.
const (
	HandsOutCredential = "credential"
	HandsOutLink       = "link"
)

// handsOut says t's app's reviewed table marks it as handing out access
// (hands_out): a credential or a bearer link that lets whoever holds it in.
func (t Tool) handsOut() bool {
	app := t.raiseApp()
	if tt, ok := tableEntry(app, t.classedName()); ok && t.rowHolds(tt.handsOut) {
		return true
	}
	// A pinned operation hands out what its reviewed twin hands out
	// (pinnedTwin): the same answer, the same link, left out where it's the
	// twin's look (rowHolds). A refund case's own read hands nothing out: its
	// answer never reaches the agent.
	if tt, ok := twinEntry(app, t.classedName(), t.pinnedOperation()); ok && t.rowHolds(tt.handsOut) && !t.caseRead {
		return true
	}
	// A spelling no twin can be matched to, on a tool that has twins, hands
	// out as one would (twinUnsure).
	if !t.caseRead && twinUnsure(app, t.classedName(), t.pinnedOperation()) {
		return true
	}
	// A draft that says a call hands out access raises it too: it asks.
	if dt, ok := draftEntry(t.App, t.classedName()); ok && dt.handsOut != "" {
		return true
	}
	// So does an answer that hands out access, on any class: it only raises
	// (answerHandsOut).
	return t.answerHandsOut()
}

func tableClass(app, name string) (Class, bool) {
	t, ok := tableEntry(app, name)
	return t.class, ok
}

// CallClass is one call's class: the tool's, or, when its app's table has a
// condition the call's arguments meet (status: draft), the condition's
// class. A condition may lower the tool's class only to what the reviewer
// wrote, and only on the value the call itself sends, which is the value
// signed into its permit. args are the call's values for the arguments the
// table names, which KIFF matches an opening against.
func (t Tool) CallClass(callArgs map[string]any) (Class, map[string]string) {
	c, args, _ := t.CallClassBy(callArgs)
	return c, args
}

// CallClassBy is CallClass, and ClassByUnknown when the universal rule's
// "unknown is closed" alone made the call irreversible. A call that hands
// out access by what it asks for (handsOutOnCall) is irreversible at least,
// on its app's reviewed rule, whatever its tool's class.
//
// A call to a tool the person may say only reads (PersonMaySayRead) that
// names an amount or a currency (namesMoney) is money: whatever the person
// signed, it asks each call.
func (t Tool) CallClassBy(callArgs map[string]any) (Class, map[string]string, string) {
	return t.callClassMarkedBy(callArgs, nil)
}

// CallClassMarked is CallClass for a call the agents runtime marked with
// where each typed value came from, by ref (provenance.go): MarkRequest on
// a fill's ref lets that short, one-line fill submit nothing; any other
// mark, or none, keeps it irreversible. The marks are the runtime's, read
// from the request's _meta, never from the call's arguments.
func (t Tool) CallClassMarked(callArgs map[string]any, marks map[string]string) (Class, map[string]string) {
	c, args, _ := t.callClassMarkedBy(callArgs, marks)
	return c, args
}

func (t Tool) callClassMarkedBy(callArgs map[string]any, marks map[string]string) (Class, map[string]string, string) {
	c, args, by := t.callClassBy(callArgs, marks)
	if t.pageWaits() {
		c, by = worse(c, ClassIrreversible), ClassByUnproved
	}
	if t.opensARecord(marks) {
		if c.rank() < ClassIrreversible.rank() {
			c, by = ClassIrreversible, ClassByRecord
		} else {
			by = "" // no word on the tool speaks for what this call carries
		}
	}
	if t.handsOutOnCall(callArgs) {
		c, by = worse(c, ClassIrreversible), ""
	}
	if t.PersonMaySayRead(c, by) && namesMoney(callArgs) {
		c, by = ClassMoney, ""
	}
	// A call that sends an argument its reviewed operation row holds (expand),
	// or one its grant doesn't name, is no reviewed read: classed as if the
	// row weren't there. KIFF doesn't check the call against the closed input
	// the row relied on, so it holds here whatever reaches the tool.
	// So is a call of a reviewed describing tool that sends an argument
	// its grant doesn't name, or anything but the row's own (describerRow.asks),
	// and one of a narrowed look that does (sameLook).
	details, describes := t.describerRow()
	row, reviewed := t.operationRow()
	if (reviewed || describes || t.narrowedLook()) && t.sendsUnnamed(callArgs) || reviewed && sendsAny(callArgs, row.HeldArgs) || describes && !details.asks(callArgs) {
		ct := t.classedTool()
		ct.Settable = nil
		if uc, uby := ClassifyBy(ct); uc.rank() > c.rank() {
			c, by = uc, uby
		}
	}
	return c, args, by
}

// opensPages says whether t is one of planque's own browser tools that open a
// page (browseWrites), which their rows in classes/browser.json say of each.
// planque registers its browser under no app, so the tool is known as a
// purchase's pay and clicks are: by its own name at the vendor, on one of
// planque's grants, or under the app itself, which the gateway keeps only on a
// relay's host. The same name anywhere else is nobody's.
func (t Tool) opensPages() bool {
	_, row := tableEntry(browserApp, t.classedName())
	return row && slices.Contains(browseWrites, t.classedName()) && (strings.EqualFold(t.App, browserApp) || onPlanqueGrant(t))
}

// browserApp is planque's browser in KIFF's reviewed tables.
const browserApp = "browser"

// pageWaits says whether t opens a page (opensPages) on a connection with no
// reviewed profile in force: nobody approved it yet. What the tool does is
// known from its row, so a Card can be drafted for the one yes over both;
// whether a call of it may run by itself waits for that yes, here too and not
// only at planque, which refuses the call.
func (t Tool) pageWaits() bool {
	return !t.ReviewedEffect && t.opensPages()
}

// namesMoney says whether a call's arguments, at any depth, carry money:
// an argument with a value set whose name has a money word as one of its
// parts (moneyArgParts: "unit_amount", "totalPrice", "line_items[].price";
// never "summary" or "feedback"), or a text value written as money ("€50",
// "50.00 EUR").
func namesMoney(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if e != nil && e != "" && moneyArgName(k) {
				return true
			}
			if namesMoney(e) {
				return true
			}
		}
	case []any:
		for _, e := range x {
			if namesMoney(e) {
				return true
			}
		}
	case string:
		return moneyText.MatchString(x)
	}
	return false
}

// moneyArgParts are the words that name money in an argument's name, each
// a whole part of it, in the languages vendors name arguments in.
var moneyArgParts = map[string]bool{"amount": true, "amounts": true, "amt": true, "currency": true, "currencies": true,
	"price": true, "prices": true, "total": true, "totals": true, "cost": true, "costs": true, "fee": true, "fees": true,
	"cents": true, "sum": true, "montant": true, "importe": true, "betrag": true}

// moneyText is a text written as money: a currency sign beside a figure,
// or a figure beside a three-letter currency code.
var moneyText = regexp.MustCompile(`(?i)^\s*(?:[€$£¥₹]\s*\d|\d[\d.,\s]*\s*[€$£¥₹]|\d[\d.,]*\s*(?:eur|usd|gbp|chf|jpy|cad|aud|sek|nok|dkk|pln|czk|huf|inr|brl|mxn)\b|(?:eur|usd|gbp|chf|jpy|cad|aud|sek|nok|dkk|pln|czk|huf|inr|brl|mxn)\s*\d)`)

// moneyArgName says whether name holds "amount" or "currency" anywhere
// (a lowercase compound included: "totalamount", "currencycode"), or one
// of its parts, split on "_", "-", ".", spaces and case changes, is a
// money word (moneyArgParts).
func moneyArgName(name string) bool {
	if n := strings.ToLower(name); strings.Contains(n, "amount") || strings.Contains(n, "currency") {
		return true
	}
	var parts []string
	cur := []rune{}
	flush := func() {
		if len(cur) > 0 {
			parts = append(parts, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	prev := rune(0)
	for _, r := range name {
		switch {
		case r == '_' || r == '-' || r == '.' || r == ' ' || r == '[' || r == ']':
			flush()
		case unicode.IsUpper(r) && prev != 0 && unicode.IsLower(prev):
			flush()
			cur = append(cur, r)
		default:
			cur = append(cur, r)
		}
		prev = r
	}
	flush()
	for _, p := range parts {
		if moneyArgParts[p] {
			return true
		}
	}
	return false
}

func (t Tool) callClassBy(callArgs map[string]any, marks map[string]string) (Class, map[string]string, string) {
	c, by := t.ClassBy()
	if about := t.about(); about != "" {
		return c, map[string]string{contract.ClassArgAbout: about}, by
	}
	tt, ok := tableEntry(t.App, t.rowName())
	if !ok {
		return c, nil, by
	}
	if t.sheds() {
		if t.onlySends(callArgs) {
			return ClassWrite, nil, ""
		}
		return worse(c, ClassIrreversible), nil, ""
	}
	// The call's own value for each argument the table names, but the
	// operation: that one is derived from its flags, never taken as sent.
	var args map[string]string
	if o := tt.operation; o != nil {
		args = map[string]string{o.Name: o.of(callArgs)}
	}
	for _, a := range tt.args {
		if tt.operation != nil && a == tt.operation.Name {
			continue
		}
		if v, ok := callArgs[a].(string); ok {
			if args == nil {
				args = map[string]string{}
			}
			args[a] = v
		}
	}
	if cond := tt.condition; cond != nil {
		// The reviewer's condition for this exact tool stands over the
		// vendor's destructiveHint as it does over the name. Only the
		// top-level argument is read: a draft create can still
		// carry nested send, finalise or e-invoicing fields. The relay's own
		// draft-only check refuses those, and must stay until KIFF signs the
		// whole vendor body for pinned arguments.
		if cond.Steps {
			// A list the call states, never one a pin signs: the permit
			// signs the call's own arguments, steps included.
			if stepsSubmitNothingMarked(callArgs[cond.Argument], marks) {
				c = worse(cond.Then, minimumOf(ClassedTool{ReadOnly: t.ReadOnly, Money: t.Money}))
			}
			if c != ClassIrreversible {
				by = ""
			}
			return c, args, by
		}
		v, ok := callArgs[cond.Argument].(string)
		if tt.operation != nil && cond.Argument == tt.operation.Name {
			v, ok = args[cond.Argument], true
		}
		// A value the permit signs at that path is the one sent: the relay
		// checks its final body against it. The call's own argument is read
		// only when no pin is signed there.
		if pin, signed := t.signedPin(cond.Argument); signed {
			v, ok = pin.(string)
		} else if t.fixedOtherwise(cond.Argument, v) {
			ok = false
		}
		if ok && v == cond.Equals {
			c = worse(cond.Then, minimumOf(ClassedTool{ReadOnly: t.ReadOnly, Money: t.Money}))
		}
	}
	if c != ClassIrreversible {
		by = ""
	}
	return c, args, by
}

// minimumOf is the floor no condition goes under: money when the profile
// marks money, a read only when planque says read-only, else a write.
func minimumOf(t ClassedTool) Class {
	switch {
	case t.Money:
		return ClassMoney
	case t.ReadOnly:
		return ClassRead
	default:
		return ClassWrite
	}
}

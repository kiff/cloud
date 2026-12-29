// Package asks keeps a computer's asks to its phone (design/add-this-mac.md).
//
// A computer whose device key is in software approves nothing itself. Paired
// by a phone's approval, it asks that phone instead: an ask is the exact
// request (method, url, body) the computer would send for an act. The phone
// reads it, draws it with the approval frame it already has for that act, and
// sends the request itself, signed with its approval key and with
// `Kiff-Ask: <id>`. KIFF closes the ask where that signature is checked, when
// the signed request is the one asked and the signer is the ask's phone.
//
// One ask is open per computer. An ask lasts 5 minutes. Three declined or
// expired within an hour pause the computer's asks until the person lifts the
// pause on the phone. The body is deleted when the ask ends, whatever the end.
package asks

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"
)

// An ask's statuses.
const (
	StatusOpen     = "open"
	StatusDeclined = "declined"
	StatusExpired  = "expired"
	// StatusDone is signed, not ran: the phone's signature over the asked
	// request was checked. What the act then did is read from the thing
	// itself.
	StatusDone = "done"
	// StatusEnded is an ask whose phone or computer was removed.
	StatusEnded = "ended"
	// StatusCancelled is an ask its computer withdrew. It's final: a phone's
	// answer after it is refused, and it counts as a miss.
	StatusCancelled = "cancelled"
	// StatusStale is a Coach connection's ask its phone ended because the
	// grant changed after the computer showed it: the owner declined nothing,
	// so it's no miss. Only a planque ask ends stale.
	StatusStale = "stale"
	// StatusAnswering: the ask's phone's answer, the one asked, took it and
	// is acting; the computer can no longer cancel it. It ends done, or goes
	// back to open when the answer doesn't go through. Read as open.
	StatusAnswering = "answering"
)

// What a done ask's act came to. None where nobody was to say it. It's read by
// the computer that asked, and decides nothing.
const (
	// CameToActing: signed, and whoever acts hasn't said how it ended.
	CameToActing = "acting"
	// CameToTaken: the service took the act. What follows from it, a version
	// that waits for its Card or a payment on its way, is the thing's own to say.
	CameToTaken = "taken"
	// CameToRefused: the service said no, so this act did nothing.
	CameToRefused = "refused"
	// CameToUnknown: the service broke, or never said.
	CameToUnknown = "unknown"
)

// ActingFor is how long an act may take to be said: the life of the grant KIFF
// gives a service for it (auth.DeviceGrantLife; a test holds the two equal).
const ActingFor = time.Minute

// CameToOf is what an act came to by the HTTP status it was answered with. A
// 5xx may have acted before it broke, so it's never "nothing was done".
func CameToOf(status int) string {
	switch {
	case status >= 200 && status < 300:
		return CameToTaken
	case status >= 400 && status < 500:
		return CameToRefused
	}
	return CameToUnknown
}

// CameToAt is what a's act came to, read at now: one nobody spoke of in time
// is unknown, with no job that writes it.
func (a Ask) CameToAt(now time.Time) string {
	if a.Status != StatusDone {
		return ""
	}
	if a.CameTo == CameToActing && (a.EndedAt == nil || !now.Before(a.EndedAt.Add(ActingFor))) {
		return CameToUnknown
	}
	return a.CameTo
}

// newSlip is a slip and the hash that's kept of it: 256 random bits, for one
// ask, with which the service that acts says once how the act ended.
func newSlip() (slip string, sum []byte) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	slip = "slip_" + hex.EncodeToString(b[:])
	return slip, slipSum(slip)
}

// sameSlip compares two hashes of a slip in constant time. An act of KIFF's
// own has none on either side.
func sameSlip(kept, given []byte) bool {
	return subtle.ConstantTimeCompare(kept, given) == 1
}

func slipSum(slip string) []byte {
	sum := sha256.Sum256([]byte(slip))
	return sum[:]
}

// Lifetime is how long an ask stays open, at most.
const Lifetime = 5 * time.Minute

// Misses, within MissWindow, pause the computer's asks until the person
// lifts the pause on the phone. An expiry counts as a decline does.
const (
	Misses     = 3
	MissWindow = time.Hour
	// StaleCap stale asks from one computer within StaleWindow refuse its
	// next ask: a stale ask is no miss, so it's capped on its own.
	StaleCap    = 5
	StaleWindow = time.Hour
)

// MaxBody bounds an ask's body: an act's request, not an upload.
const MaxBody = 64 << 10

// Ask is one computer's ask to its phone.
type Ask struct {
	ID      string
	Tenant  string
	Subject string
	// Computer is the asking computer's device id, and ComputerName its
	// name as the Devices list shows it.
	Computer     string
	ComputerName string
	// Phone is the device id of the phone the computer asks
	// (DeveloperSession.ApprovesThrough).
	Phone string
	// UnpairedSince is when the computer signed in, for one no phone paired
	// (a browser sign-in): its phone says that, and offers "This wasn't me".
	// None for a computer this phone paired.
	UnpairedSince *time.Time
	// Moved is an ask of a paired computer whose own phone can't answer, to
	// another of its person's. That phone didn't pair it, so it has
	// UnpairedSince; which pause counts it is another matter, the computer's own.
	Moved bool
	// From is the ask that ran out and that this one repeats on another
	// phone, picked by its person on the computer.
	From string
	// Once: that phone is new to the account, so its yes answers this ask and
	// doesn't make it the phone the computer asks.
	Once bool
	// Told is whether a phone took the ask's alert, as the app backend said:
	// nil where it said nothing.
	Told *bool
	// Service is the askable list the request matched (ServiceKIFF or
	// ServiceTafs); Method and Path are the request's (an ask has no query).
	Service    string
	Method     string
	Host       string
	Path       string
	Body       []byte
	BodySHA256 string
	Status     string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	// EndedAt is when it left open: declined, expired (its ExpiresAt), done
	// or ended.
	EndedAt *time.Time
	// CameTo is what its act came to, as stored: read it by CameToAt.
	CameTo string
	// Rests is its act's (signedroutes.AskWord.Rests), for Open alone: not kept.
	Rests time.Duration
}

// keeps reports whether a yes to a makes its phone the one the computer asks from then on.
func (a Ask) keeps() bool { return !a.Once && (a.Moved || a.From != "") }

// Same reports whether b asks for exactly what a did: the same request, to the same host.
func (a Ask) Same(b Ask) bool { return a.same(b) && a.Host == b.Host }

// same reports whether b asks for what a does: the same request, of the same service on the same account.
func (a Ask) same(b Ask) bool { return a.sameThing(b) && a.BodySHA256 == b.BodySHA256 }

// sameThing reports whether b is about the thing a is about, whatever its body says of it.
func (a Ask) sameThing(b Ask) bool {
	return a.Tenant == b.Tenant && a.Service == b.Service && a.Method == b.Method && a.Path == b.Path
}

// Missed reports whether the ask ended unanswered by the phone's act: a
// decline, an expiry or its computer's cancel. These count toward a pause.
// Pending reports whether the ask hasn't ended: open, or taken by its
// phone's answer.
func (a Ask) Pending() bool {
	return a.Status == StatusOpen || a.Status == StatusAnswering
}

func (a Ask) Missed() bool {
	return a.Status == StatusDeclined || a.Status == StatusExpired || a.Status == StatusCancelled
}

// Errors the stores answer.
var (
	ErrNotFound = errors.New("asks: not found")
	// ErrOpen is a second open ask from one computer.
	ErrOpen = errors.New("asks: this computer has an ask open")
	// ErrOpenElsewhere is an ask of a resting act that's open already, from another computer.
	ErrOpenElsewhere = errors.New("asks: another computer has asked for this, and it's open")
	// ErrPaused is an ask from a computer whose asks are paused.
	ErrPaused = errors.New("asks: this computer's asks are paused")
	// ErrStaleCapped is an ask from a computer with StaleCap stale asks
	// within StaleWindow.
	ErrStaleCapped = errors.New("asks: this computer's asks went stale too often within an hour")
	// ErrWentOn is an ask that repeats one (From) which went on already (WentOn).
	ErrWentOn = errors.New("asks: that ask went on to another phone already")
	// ErrNotOpen is a decline of an ask that isn't open.
	ErrNotOpen = errors.New("asks: this ask isn't open")
)

// Store keeps the asks. Each method that reads asks first marks expired the
// open ones past their time, with their bodies deleted.
type Store interface {
	// Open records a, open, unless the computer has an ask open (ErrOpen) or
	// its asks are paused (ErrPaused), in one step. An ask from a computer
	// nobody paired (UnpairedSince) is counted with its person's others on
	// that account: one open among them, and a pause that grows (WaitError).
	// A paired computer's asks are counted by themselves, whichever phone it
	// asks (Moved). One that Rests is refused while any computer has the same
	// thing asked (ErrOpenElsewhere), and for that long after this computer's
	// last ask of the same was missed (WaitError, Same). One that goes on to
	// another phone (From) waits for neither, since its person is there and
	// picked it; a pause holds it as any other. An ask goes on once (ErrWentOn).
	Open(ctx context.Context, a Ask, now time.Time) error
	// Get returns an ask by id. ErrNotFound when absent.
	Get(ctx context.Context, id string, now time.Time) (Ask, error)
	// WentOn is whether ask id, of computer on tenant, has gone on to another phone, whatever came of it there. So a request is
	// with one phone after the other, only the newest ask of it may go on, and an answer on that one ends it for them all.
	WentOn(ctx context.Context, id, tenant, computer string) (bool, error)
	// OpenFor returns the open asks to phone, oldest first.
	OpenFor(ctx context.Context, tenant, phone string, now time.Time) ([]Ask, error)
	// Decline ends an open ask to phone, in tenant, as declined. ErrNotFound
	// when it isn't that phone's, ErrNotOpen when it isn't open.
	Decline(ctx context.Context, id, tenant, phone string, now time.Time) (Ask, error)
	// Stale ends an open planque ask to phone, in tenant, as stale: its grant
	// changed after the computer showed it. ErrNotFound as Decline; ErrNotOpen
	// for an ask that isn't open or isn't planque's.
	Stale(ctx context.Context, id, tenant, phone string, now time.Time) (Ask, error)
	// Cancel ends an open ask of computer, in tenant, as cancelled.
	// ErrNotFound when it isn't that computer's, ErrNotOpen when it isn't
	// open.
	Cancel(ctx context.Context, id, tenant, computer string, now time.Time) (Ask, error)
	// Take moves an open ask to phone to answering when method, path and
	// bodySHA256 are the ask's, in one step, and answers whether it did:
	// the answer acts only once it holds the ask, so a Cancel then loses.
	// A taken ask still runs out at its time: an answer that outlasts it
	// still acts, and the ask ends expired (rare within an ask's minutes).
	// ErrNotFound when it isn't phone's.
	Take(ctx context.Context, id, phone, method, path, bodySHA256 string, now time.Time) (Ask, bool, error)
	// Release moves an ask to phone that is answering back to open: its
	// answer didn't go through.
	Release(ctx context.Context, id, phone string, now time.Time) error
	// Close ends an open ask to phone as done when method, path and
	// bodySHA256 are the ask's, and answers whether it did. ErrNotFound
	// when it isn't phone's.
	Close(ctx context.Context, id, phone, method, path, bodySHA256 string, now time.Time) (Ask, bool, error)
	// Acting marks a done ask of service's as being acted on, once, with the
	// hash of its slip (none for KIFF's own acts), and answers whether it did.
	Acting(ctx context.Context, id, service string, slipSum []byte) (bool, error)
	// CameTo writes, once, what the act of ask id came to, and answers whether
	// it did: only from acting, within ActingFor, only of an ask of service's
	// on tenant, and only with the slip it was given. Nothing goes back.
	CameTo(ctx context.Context, id, tenant, service string, slipSum []byte, cameTo string, now time.Time) (bool, error)
	// AnsweredBy is the phone that last said yes to an ask of computer's
	// it had moved to (Moved, or From where the phone isn't new), and when:
	// Close keeps it.
	// ErrNotFound when none did.
	AnsweredBy(ctx context.Context, tenant, computer string) (phone string, at time.Time, err error)
	// SetTold keeps whether a phone took ask id's alert. That one did stands
	// against a later word that none did: an account may have two backends.
	SetTold(ctx context.Context, id, tenant string, told bool) error
	// EndFor ends every open ask from or to device: a removed phone or
	// computer. It answers those it ended.
	EndFor(ctx context.Context, tenant, device string, now time.Time) ([]Ask, error)
	// Paused reports whether computer's asks are paused, or, by
	// UnpairedPause, a person's unpaired computers'.
	Paused(ctx context.Context, tenant, computer string, now time.Time) (bool, error)
	// LiftPause lifts computer's pause, from now. Only the misses after it
	// count toward the next.
	LiftPause(ctx context.Context, tenant, computer string, now time.Time) error
}

// counted reports whether a counts with its person's unpaired computers.
func (a Ask) counted() bool { return a.UnpairedSince != nil && !a.Moved }

// WaitError is an ask from a computer nobody paired, too soon after its
// person's last miss: Until is when their unpaired computers may ask again.
// With Same, it's one that asks for the same again too soon (Ask.Rests).
type WaitError struct {
	Until time.Time
	Same  bool
}

func (e *WaitError) Error() string {
	if e.Same {
		return "asks: the same isn't asked for again until " + e.Until.Format(time.RFC3339)
	}
	return "asks: this person's unpaired computers wait until " + e.Until.Format(time.RFC3339)
}

// unpairedWaits is how long a person's unpaired computers wait after their
// first miss in a row, and their second; the third pauses them until the
// phone lifts it.
var unpairedWaits = []time.Duration{time.Minute, 10 * time.Minute}

// UnpairedPause is the key of a person's pause over all their computers
// nobody paired (LiftPause, Paused): a new key, or a new sign-in, doesn't
// begin at none. No device id has a slash.
func UnpairedPause(subject string) string { return "unpaired/" + subject }

// unpairedHeld says whether a person's unpaired computers may ask now, from
// the ends of their misses since the phone last signed one of their asks or
// lifted the pause: nil, a *WaitError, or ErrPaused.
func unpairedHeld(misses []time.Time, now time.Time) error {
	if len(misses) == 0 {
		return nil
	}
	if len(misses) > len(unpairedWaits) {
		return ErrPaused
	}
	if until := slices.MaxFunc(misses, time.Time.Compare).Add(unpairedWaits[len(misses)-1]); now.Before(until) {
		return &WaitError{Until: until.UTC()}
	}
	return nil
}

// waited is err, what keeps a from being asked, without the wait after a miss where a goes on to another phone (From).
func waited(a Ask, err error) error {
	if wait := (*WaitError)(nil); a.From != "" && errors.As(err, &wait) {
		return nil
	}
	return err
}

// unpairedSubject is the person an UnpairedPause key names.
func unpairedSubject(key string) (string, bool) { return strings.CutPrefix(key, UnpairedPause("")) }

// NewID returns a fresh ask id.
func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return "ask_" + hex.EncodeToString(b[:])
}

// BodySHA256 is the lowercase hex sha256 of body, as KIFF's signature check
// names a request's body.
func BodySHA256(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// pausedBy reports whether misses (the ends of declined and expired asks,
// after the last lift) hold Misses within any MissWindow. Once they do, the
// pause stays until it's lifted, or until those misses are deleted: the prune
// (tenant/prune.go) deletes an account's ended asks only for the test
// accounts it lists.
func pausedBy(misses []time.Time) bool {
	slices.SortFunc(misses, func(a, b time.Time) int { return a.Compare(b) })
	for i := 0; i+Misses-1 < len(misses); i++ {
		if misses[i+Misses-1].Sub(misses[i]) <= MissWindow {
			return true
		}
	}
	return false
}

// What closing an ask answers (Closer.CloseAsk).
const (
	// ClosedDone: the signed request was the one asked, by the ask's phone.
	ClosedDone = "done"
	// ClosedChanged: the phone signed a request that isn't the one asked (or
	// the ask had left open). It runs as the phone's own act, signed for
	// what it is; the ask stays as it was, and the phone is told.
	ClosedChanged = "changed"
	// ClosedOther: the ask is open, and the phone signed another request
	// under its name (Closer.AnswerAsk). The answer must not act.
	ClosedOther = "other_request"
	// ClosedNone: no ask by that id waits on this phone.
	ClosedNone = "no_such_ask"
	// ClosedCancelled: the ask's computer cancelled it first. The answer
	// must not act.
	ClosedCancelled = "cancelled"
	// Taken: the answer holds the ask (Closer.TakeAsk) and may act.
	Taken = "taken"
)

// Closer closes asks where the phone's signature is checked: KIFF's route
// policy for its own routes, and its device-signature check for tafs
// cloud's.
type Closer struct{ Store Store }

// Cancelled reports whether ask id, waiting on phone in tenant, was
// cancelled by its computer.
func (c Closer) Cancelled(ctx context.Context, id, tenant, phone string, now time.Time) (bool, error) {
	a, err := c.Store.Get(ctx, id, now)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return a.Tenant == tenant && a.Phone == phone && a.Status == StatusCancelled, nil
}

// CloseAsk closes ask id to phone on tenant when service, method, path (as
// signed: a query makes it another request) and bodySHA256 are the ones asked, and answers how it went. The
// caller has already checked that phone's approval signed this request.
func (c Closer) CloseAsk(ctx context.Context, id, tenant, phone, service, method, path, bodySHA256 string, now time.Time) (string, error) {
	a, err := c.Store.Get(ctx, id, now)
	if errors.Is(err, ErrNotFound) || err == nil && (a.Tenant != tenant || a.Phone != phone) {
		return ClosedNone, nil
	}
	if err != nil {
		return "", err
	}
	if a.Service != service {
		return ClosedChanged, nil
	}
	cur, done, err := c.Store.Close(ctx, id, phone, method, path, bodySHA256, now)
	switch {
	case errors.Is(err, ErrNotFound):
		return ClosedNone, nil
	case err != nil:
		return "", err
	case done:
		return ClosedDone, nil
	case cur.Status == StatusCancelled:
		// The computer's cancel landed first, in the same step as the close
		// would have: the answer must not act.
		return ClosedCancelled, nil
	}
	return ClosedChanged, nil
}

// AnswerAsk closes ask id with the request its phone signed, for the routes a phone answers with the stored request itself,
// byte for byte. It is CloseAsk, with two things more. A draft's confirm, whose body is given (nil where only its digest is
// known), may have `coach` added: the phone draws the draft
// itself, and signs which of Coach's tools it showed beside it. And any other request that names an ask still open is
// ClosedOther: one ask is one act, so the answer must not act. An ask that has ended is ClosedChanged, as before, and so is
// one about a held call, which its own handler closes.
func (c Closer) AnswerAsk(ctx context.Context, id, tenant, phone, service, method, path, bodySHA256 string, body []byte, now time.Time) (string, error) {
	status, err := c.CloseAsk(ctx, id, tenant, phone, service, method, path, bodySHA256, now)
	if err != nil || status != ClosedChanged {
		return status, err
	}
	a, err := c.Store.Get(ctx, id, now)
	switch {
	case errors.Is(err, ErrNotFound):
		return ClosedNone, nil
	case err != nil:
		return "", err
	case a.Status == StatusCancelled:
		// The computer's cancel landed since CloseAsk looked: the answer must not act.
		return ClosedCancelled, nil
	case !a.Pending(), Matches(ApproveOnce, a.Service, a.Method, a.Path):
		// An ask about a held call is answered by meaning, and not by its bytes: by the phone's own yes to the call, or by the
		// confirm of the Card that a held version brings. The handler that acts takes it, or leaves it.
		return ClosedChanged, nil
	case a.Service == service && a.Method == method && a.Path == path && confirmsDraft(method, path) && addsCoach(a.Body, body):
		// As asked, but for `coach`: closed by the asked request's own digest, in the one step every close is.
		return c.CloseAsk(ctx, id, tenant, phone, service, method, path, a.BodySHA256, now)
	}
	return ClosedOther, nil
}

// confirmsDraft reports whether method and path (as signed, with any query) confirm an agent's draft.
func confirmsDraft(method, path string) bool {
	id, ok := strings.CutPrefix(path, "/v1/me/agent-drafts/")
	if !ok {
		return false
	}
	id, ok = strings.CutSuffix(id, "/confirm")
	return ok && method == http.MethodPost && id != "" && !strings.ContainsAny(id, "/?")
}

// addsCoach reports whether signed is asked with a `coach` that says something added, and nothing else changed.
func addsCoach(asked, signed []byte) bool {
	var was, is map[string]json.RawMessage
	if json.Unmarshal(asked, &was) != nil || json.Unmarshal(signed, &is) != nil || was == nil {
		return false
	}
	var coach string
	if _, had := was["coach"]; had || json.Unmarshal(is["coach"], &coach) != nil || coach == "" {
		return false
	}
	delete(is, "coach")
	return maps.EqualFunc(was, is, func(a, b json.RawMessage) bool {
		var x, y bytes.Buffer
		return json.Compact(&x, a) == nil && json.Compact(&y, b) == nil && bytes.Equal(x.Bytes(), y.Bytes())
	})
}

// TakeAsk takes ask id to phone on tenant for an answer about to act, when
// service, method, path and bodySHA256 are the ones asked: Taken, then the
// answer acts and CloseAsk or ReleaseAsk follows. ClosedCancelled when the
// computer cancelled it first; ClosedChanged or ClosedNone otherwise, and the
// answer runs as the phone's own act.
func (c Closer) TakeAsk(ctx context.Context, id, tenant, phone, service, method, path, bodySHA256 string, now time.Time) (string, error) {
	a, err := c.Store.Get(ctx, id, now)
	if errors.Is(err, ErrNotFound) || err == nil && (a.Tenant != tenant || a.Phone != phone) {
		return ClosedNone, nil
	}
	if err != nil {
		return "", err
	}
	if a.Service != service {
		return ClosedChanged, nil
	}
	cur, took, err := c.Store.Take(ctx, id, phone, method, path, bodySHA256, now)
	switch {
	case errors.Is(err, ErrNotFound):
		return ClosedNone, nil
	case err != nil:
		return "", err
	case took:
		return Taken, nil
	case cur.Status == StatusCancelled:
		return ClosedCancelled, nil
	}
	return ClosedChanged, nil
}

// ReleaseAsk gives back an ask an answer took and couldn't act on.
func (c Closer) ReleaseAsk(ctx context.Context, id, tenant, phone string, now time.Time) error {
	a, err := c.Store.Get(ctx, id, now)
	if errors.Is(err, ErrNotFound) || err == nil && (a.Tenant != tenant || a.Phone != phone) {
		return nil
	}
	if err != nil {
		return err
	}
	return c.Store.Release(ctx, id, phone, now)
}

// ActingAsk marks the ask just closed as being acted on, and answers its slip where the act is another service's (slipped): that
// service says with it how the act ended. KIFF's own acts have none: KIFF says it itself (SaidAsk). "" when there's nothing to say.
func (c Closer) ActingAsk(ctx context.Context, id, service string, slipped bool) (string, error) {
	var slip string
	var sum []byte
	if slipped {
		slip, sum = newSlip()
	}
	marked, err := c.Store.Acting(ctx, id, service, sum)
	if err != nil || !marked {
		return "", err
	}
	return slip, nil
}

// SaidAsk keeps what the act of KIFF's own ask id came to, by the status it was answered with. It decides nothing: one that
// isn't kept is read as unknown.
func (c Closer) SaidAsk(ctx context.Context, id, tenant string, status int, now time.Time) error {
	_, err := c.Store.CameTo(ctx, id, tenant, ServiceKIFF, nil, CameToOf(status), now)
	return err
}

// SlipAsk keeps what the act of ask id came to, as the service that acted says it with the slip it was given: planque with its
// connector key (phone is ""), tafs cloud and the gateway with the session of the very phone the ask is to. It answers whether it
// was kept: another ask's slip, another service's or account's, one used or late, and an ask of KIFF's own, never are. It decides nothing.
func (c Closer) SlipAsk(ctx context.Context, id, tenant, phone, slip string, status int, now time.Time) (bool, error) {
	a, err := c.Store.Get(ctx, id, now)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	theirs := a.Service == ServicePlanque && phone == "" ||
		(a.Service == ServiceTafs || a.Service == ServiceGateway) && phone != "" && a.Phone == phone
	if !theirs {
		return false, nil
	}
	return c.Store.CameTo(ctx, id, tenant, a.Service, slipSum(slip), CameToOf(status), now)
}

// staleCapped reports whether stales (the ends of one computer's stale asks)
// hold StaleCap within StaleWindow of now.
func staleCapped(stales []time.Time, now time.Time) bool {
	n := 0
	for _, at := range stales {
		if now.Sub(at) < StaleWindow {
			n++
		}
	}
	return n >= StaleCap
}

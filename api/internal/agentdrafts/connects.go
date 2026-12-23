package agentdrafts

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Connect is a connection a draft's one approval also connects: a sign-in planque holds, whose tools wait for the
// person's yes. Every field is planque's own statement of it, and part of the version they sign (VersionConnecting).
// KIFF connects nothing: planque reads the approval (Approval), checks the signature itself, and connects each one that
// still stands exactly as it's named here.
type Connect struct {
	Grant string `json:"grant"`
	// Digest is planque's, of the connection as asked: its account, its tools, what each may touch.
	Digest string `json:"digest"`
	App    string `json:"app"`
	// Account is who it's signed in as, as the app names them. "" when the app names nobody: whoever draws the
	// draft says so ("this app doesn't say which account"), and never leaves it blank.
	Account string `json:"account"`
	// Profile is the SHA-256 of the profile its tools come with (what each is, and what KIFF counts of it); "" for none.
	Profile string `json:"profile"`
	// Tools are the actions it gives, each on the draft's own Cards.
	Tools []string `json:"tools"`
}

// Approval is a confirm as its person signed it, kept for the service that acts on it to check for itself.
type Approval struct {
	DeviceID string `json:"device_id"`
	Method   string `json:"method"`
	URI      string `json:"uri"`
	Body     string `json:"body"`
	SignedAt string `json:"signed_at"`
	// Signature is the device's, over the request's message: base64 DER ECDSA.
	Signature string `json:"signature"`
}

// MaxConnects is the most connections one approval connects: a job's apps.
const MaxConnects = 10

var (
	grantShape  = regexp.MustCompile(`^grt_[A-Za-z0-9_-]{1,64}$`)
	digestShape = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// CheckConnects says why cs can't be named by a draft whose Cards grant actions, or nil.
func CheckConnects(cs []Connect, actions []string) error {
	if len(cs) > MaxConnects {
		return errors.New("connections names at most " + strconv.Itoa(MaxConnects))
	}
	seen := map[string]bool{}
	for _, c := range cs {
		switch {
		case !grantShape.MatchString(c.Grant) || !digestShape.MatchString(c.Digest) || (c.Profile != "" && !digestShape.MatchString(c.Profile)):
			return errors.New("each connection is {grant, digest, app, account, profile, tools}, as planque gives it")
		case seen[c.Grant]:
			return errors.New("connections names " + c.Grant + " twice")
		case !plain(c.App, 100) || strings.TrimSpace(c.App) == "" || !plain(c.Account, 320):
			return errors.New("a connection's app and account are plain words, as planque gives them")
		case len(c.Tools) == 0 || len(c.Tools) > 20:
			return errors.New("a connection names 1 to 20 tools")
		}
		seen[c.Grant] = true
		for i, tool := range c.Tools {
			if !slices.Contains(actions, tool) {
				return errors.New("the connection to " + c.App + " would connect " + tool + ", which no Card of this draft names")
			}
			if slices.Contains(c.Tools[:i], tool) {
				return errors.New("the connection to " + c.App + " names " + tool + " twice")
			}
		}
	}
	return nil
}

// plain reports whether s is at most n characters, each of them seen as it is.
func plain(s string, n int) bool {
	return len([]rune(s)) <= n && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) })
}

// VersionConnecting is version for a draft that also connects cs, so its person signs them too. planque computes the
// same (testdata/connects-v1.json is both services').
func VersionConnecting(version string, cs []Connect) string {
	if len(cs) == 0 {
		return version
	}
	h := sha256.New()
	put := func(s string) {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	put(version)
	put("connects.v1")
	put(strconv.Itoa(len(cs)))
	for _, c := range cs {
		put(c.Grant)
		put(c.Digest)
		put(c.App)
		put(c.Account)
		put(c.Profile)
		put(strconv.Itoa(len(c.Tools)))
		for _, t := range c.Tools {
			put(t)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Connect makes d connect cs with its one approval: the version its person signs holds them.
func (d *D) Connect(cs []Connect) {
	d.Connects, d.Inner = cs, d.Version
	d.Version = VersionConnecting(d.Version, cs)
}

// SameConnects reports whether a and b name the same connections, in the same words.
func SameConnects(a, b []Connect) bool {
	return slices.EqualFunc(a, b, func(x, y Connect) bool {
		return x.Grant == y.Grant && x.Digest == y.Digest && x.App == y.App && x.Account == y.Account && x.Profile == y.Profile && slices.Equal(x.Tools, y.Tools)
	})
}

// Connecting is whether the draft's approval stands now, for its connections: its Cards are issued, and it was signed.
func (d D) Connecting() bool {
	return len(d.Connects) > 0 && d.Approval != nil && (d.Status == Confirmed || d.Status == Claimed)
}

// approvable is why d can't take a signature over version at `at`, as a confirm would refuse it.
func approvable(d D, version string, at time.Time) error {
	switch {
	case d.Status != Draft:
		return ErrState
	case !at.Before(d.ExpiresAt):
		return ErrExpired
	case d.Version != version:
		return ErrVersion
	}
	return nil
}

// ApprovalLasts is how long after it was given an approval may still connect what it names.
const ApprovalLasts = DefaultTTL

// Approved is whether d's own approval is the request given, as signed, and still connects at `at`.
func (d D) Approved(a Approval, at time.Time) bool {
	return d.Connecting() && *d.Approval == a && d.ConfirmedAt != nil && at.Before(d.ConfirmedAt.Add(ApprovalLasts))
}

func connectsColumn(cs []Connect) []byte {
	if len(cs) == 0 {
		return nil
	}
	b, _ := json.Marshal(cs)
	return b
}

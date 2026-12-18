package asks

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	pathpkg "path"
	"strings"

	"github.com/kiff/cloud/api/internal/profile"
)

// The services an ask's request goes to.
const (
	ServiceKIFF = "kiff"
	ServiceTafs = "tafs"
	// ServiceGateway is KIFF's gateway, where the account's tools connect.
	ServiceGateway = "gateway"
	// ServicePlanque is planque, where a Coach connection is approved. It
	// checks the phone through KIFF's device verify, never the
	// device-signature route, so its asks close there.
	ServicePlanque = "planque"
)

// Route is one act's route, as http.ServeMux reads a pattern.
type Route struct {
	Service string
	Method  string
	Path    string
}

func (r Route) pattern() string { return r.Method + " " + r.Path }

// Askable are the acts a computer may ask its phone for: the act routes the
// computer would send itself, if it approved. KIFF's: confirming a draft,
// issuing or widening a Card, and approving one held call once. tafs cloud's: switching to a version,
// going live, and installing a trial (each checks the
// signature through KIFF's device-signature, which closes the ask).
// Coach's tools step: the batch that connects the account's control
// server's tools at the gateway (checked through device-signature too). The
// phone sends Coach's draft with it, under the same signature, as its own
// act. A draft alone is never asked: the computer submits it, and asks only
// for its confirm, of a draft KIFF already holds.
//
// Nothing that adds or removes a device, a key, a passkey or a member,
// changes sign-in or recovery, releases the account's data, deletes the
// account, pairs a computer or lifts an ask pause is ever here
// (NeverAskable, pinned by a test).
var Askable = []Route{
	{ServiceKIFF, http.MethodPost, "/v1/me/agent-drafts/{id}/confirm"},
	{ServiceKIFF, http.MethodPost, "/v1/me/mandates"},
	{ServiceKIFF, http.MethodPost, "/v1/me/mandates/{id}/extra-room"},
	// One held call of the account, approved once; nothing else about the
	// hold (NeverAskable names its other answers and its read).
	{ServiceKIFF, http.MethodPost, "/v1/me/card-exceptions/{id}/approve-once"},
	{ServiceTafs, http.MethodPost, "/v1/tafs/{taf}/versions/{n}/switch"},
	{ServiceTafs, http.MethodPost, "/v1/tafs/{taf}/versions/{n}/live"},
	{ServiceTafs, http.MethodPost, "/v1/tafs/{taf}/trial/install"},
	// Coach's tools step: only the control server's tools (BatchAskable).
	{ServiceGateway, http.MethodPost, "/v1/connections/batch"},
	// A Coach connection's approval: planque's grant approve alone, its body
	// the grant's and the profile's digests (GrantApproveAskable).
	{ServicePlanque, http.MethodPost, "/v1/accounts/{tenant}/grants/{id}/approve"},
}

// GrantApprove is the askable route that approves a Coach connection at
// planque.
var GrantApprove = []Route{{ServicePlanque, http.MethodPost, "/v1/accounts/{tenant}/grants/{id}/approve"}}

// GrantApproveAskable reports whether a grant ask may go to the phone: the
// grant is one of tenant's, by planque's id shape ("grt_" and 16 base64url
// characters), and body is the grant's digest and, for a grant with a
// profile, the profile's digest, and nothing else: {digest, kiff_profile?:
// {profile_sha256}}, lowercase hex, in its JCS bytes. Hashes only, so the
// computer can't show the phone words of its own. The profile's words are in
// the phone's language, which the computer can't know: the phone reads the
// grant and the words itself, checks both digests against the ask, and signs
// planque's whole approve body with the words it read (GrantApproveAnswers).
// No site change, scope, or Setup's kinds: those are the phone's own approve,
// never asked.
func GrantApproveAskable(path, tenant string, body []byte) bool {
	parts := strings.Split(path, "/")
	// "", v1, accounts, {tenant}, grants, {id}, approve
	if len(parts) != 7 || parts[3] != tenant || tenant == "" || !grantID(parts[5]) {
		return false
	}
	_, ok := grantApprove(body, false)
	return ok
}

// GrantApproveAnswers says whether signed, the approve body the phone
// signed, answers asked, a grant ask's body: the same grant digest, and the
// same profile when there is one. The phone adds the profile's words in its
// own language (words_sha256 and words_lang), which a computer can't know;
// planque applies them only on KIFF's profile approval, which checks those
// words against the profile, as for an approve with no ask.
func GrantApproveAnswers(asked, signed []byte) bool {
	a, ok := grantApprove(asked, false)
	if !ok {
		return false
	}
	s, ok := grantApprove(signed, true)
	return ok && a == s
}

// grantApprove reads a grant approve body in its JCS bytes alone (keys
// sorted, no whitespace, every key plain and named once (plainKeys), no
// unknown field, lowercase hex, an
// empty language left out), and answers what an ask matches on: the grant
// digest and the profile's digest ("" with no profile). An ask's body
// (signed false) carries the profile's digest alone; a signed body (signed
// true) carries the words the phone signed too. Its values are hex and a
// language tag, so nothing in it is escaped.
func grantApprove(body []byte, signed bool) (struct{ digest, profile string }, bool) {
	var out struct{ digest, profile string }
	if !plainKeys(body) {
		return out, false
	}
	var req struct {
		Digest  string `json:"digest"`
		Profile *struct {
			ProfileSHA256 string  `json:"profile_sha256"`
			WordsSHA256   *string `json:"words_sha256"`
			WordsLang     *string `json:"words_lang"`
		} `json:"kiff_profile"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || dec.More() || !hexSHA256(req.Digest) {
		return out, false
	}
	canonical := `{"digest":"` + req.Digest + `"`
	if p := req.Profile; p != nil {
		if !hexSHA256(p.ProfileSHA256) {
			return out, false
		}
		canonical += `,"kiff_profile":{"profile_sha256":"` + p.ProfileSHA256 + `"`
		if signed {
			if p.WordsSHA256 == nil || !hexSHA256(*p.WordsSHA256) || p.WordsLang != nil && !servedLang(*p.WordsLang) {
				return out, false
			}
			if p.WordsLang != nil {
				canonical += `,"words_lang":"` + *p.WordsLang + `"`
			}
			canonical += `,"words_sha256":"` + *p.WordsSHA256 + `"`
		} else if p.WordsSHA256 != nil || p.WordsLang != nil {
			// The words are the phone's, in its own language: never the computer's.
			return out, false
		}
		canonical += `}`
		out.profile = p.ProfileSHA256
	}
	if string(body) != canonical+"}" {
		return out, false
	}
	out.digest = req.Digest
	return out, true
}

// servedLang is a language KIFF words a profile in, other than English
// (which the approve leaves out): the words the phone signs are ones KIFF
// can check at apply.
func servedLang(lang string) bool {
	got, ok := profile.WordsLang(lang)
	return ok && got != "" && got == lang
}

func grantID(id string) bool {
	rest, ok := strings.CutPrefix(id, "grt_")
	if !ok || len(rest) != 16 {
		return false
	}
	for _, r := range rest {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func hexSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// langTag is empty or a short BCP 47 tag: letters, digits and hyphens.
func langTag(s string) bool {
	if len(s) > 16 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

// Batch is the askable route whose body is a batch of connections.
var Batch = []Route{{ServiceGateway, http.MethodPost, "/v1/connections/batch"}}

// BatchAskable reports whether body is a batch a computer may ask for: one
// JSON object whose connections are each the account's control server's
// (control: true), every key written once and plainly (plainKeys), so every
// reader of it reads the same connections. The gateway checks each connection again when
// the phone sends it.
func BatchAskable(body []byte) bool {
	if !plainKeys(body) {
		return false
	}
	var b struct {
		Connections []struct {
			Control *bool `json:"control"`
		} `json:"connections"`
	}
	if err := json.Unmarshal(body, &b); err != nil || len(b.Connections) == 0 {
		return false
	}
	for _, c := range b.Connections {
		if c.Control == nil || !*c.Control {
			return false
		}
	}
	return true
}

// plainKeys reports whether raw is exactly one JSON value in which every
// object key is plain (lower-case ASCII letters, digits and _, as tafs cloud
// writes a batch) and named once, in any case. encoding/json matches a key
// to a field in any case, Unicode's folding included ("Control" and
// "connectionſ" fill control and connections), so to KIFF and the gateway
// such a key is the field a reader that minds case (the phone's, the
// computer's) doesn't see, and two cases of one key are one key written
// twice.
func plainKeys(raw []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var walk func() bool
	walk = func() bool {
		tok, err := dec.Token()
		if err != nil {
			return false
		}
		switch tok {
		case json.Delim('{'):
			seen := map[string]bool{}
			for dec.More() {
				k, err := dec.Token()
				key, ok := k.(string)
				if err != nil || !ok || !plainKey(key) || seen[key] {
					return false
				}
				seen[key] = true
				if !walk() {
					return false
				}
			}
			_, err := dec.Token()
			return err == nil
		case json.Delim('['):
			for dec.More() {
				if !walk() {
					return false
				}
			}
			_, err := dec.Token()
			return err == nil
		}
		return true
	}
	if !walk() {
		return false
	}
	_, err := dec.Token()
	return errors.Is(err, io.EOF)
}

// CheckedService is the service a request checked through KIFF's
// device-signature belongs to: the one service, other than KIFF, with an
// askable route for method and uri; "" for none. KIFF's own routes close
// their asks where KIFF checks them.
func CheckedService(method, uri string) string {
	if strings.ContainsAny(uri, "?#") {
		return ""
	}
	for _, s := range []string{ServiceTafs, ServiceGateway} {
		if Matches(Askable, s, method, uri) {
			return s
		}
	}
	return ""
}

// ApproveOnce is the askable route that answers a held call: its ask
// carries no body and names a hold the phone reads for itself.
var ApproveOnce = []Route{{ServiceKIFF, http.MethodPost, "/v1/me/card-exceptions/{id}/approve-once"}}

// NeverAskable are routes no ask may name, whatever Askable says: a
// compromised computer must not get its phone to add a computer, a key or a
// person, change how anyone signs in, release the account's data, delete the
// account, or lift its own pause.
var NeverAskable = []Route{
	// Devices, keys and passkeys.
	{ServiceKIFF, http.MethodPost, "/v1/me/pairings"},
	{ServiceKIFF, http.MethodDelete, "/v1/me/devices/{id}"},
	{ServiceKIFF, http.MethodPost, "/v1/me/devices/{id}/lift-ask-pause"},
	{ServiceKIFF, http.MethodPost, "/v1/me/device/approval-key"},
	{ServiceKIFF, http.MethodPost, "/v1/me/device/relink"},
	{ServiceKIFF, http.MethodPost, "/v1/me/passkeys"},
	{ServiceKIFF, http.MethodDelete, "/v1/me/passkeys/{id}"},
	{ServiceKIFF, http.MethodPost, "/v1/keys"},
	{ServiceKIFF, http.MethodPost, "/v1/me/window"},
	// Members, groups and sharing.
	{ServiceKIFF, http.MethodPut, "/v1/groups/{id}/members/{subject}"},
	{ServiceKIFF, http.MethodPost, "/v1/agents/{id}/grants"},
	// Sign-in and recovery.
	{ServiceKIFF, http.MethodPut, "/v1/me/sign-in"},
	// The account's data and the account itself ("Download my data", where
	// the phone signs the exports at the tap).
	{ServiceTafs, http.MethodPost, "/v1/me/data-export"},
	{ServiceKIFF, http.MethodPost, "/v1/me/delete"},
	{ServiceKIFF, http.MethodPost, "/v1/account-deletions"},
	{ServiceTafs, http.MethodPost, "/v1/account/delete"},
	// A hold's other answers and its read: changing the Card or allowing a
	// draft widens a Card, which a draft's confirm already asks for with its
	// own frame, and the read is what the phone shows, never the computer.
	{ServiceKIFF, http.MethodPost, "/v1/me/card-exceptions/{id}/change-card"},
	{ServiceKIFF, http.MethodPost, "/v1/me/card-exceptions/{id}/allow-draft"},
	{ServiceKIFF, http.MethodGet, "/v1/me/card-exceptions/{id}"},
	// A draft's submit: with Cards in it, the phone's submit issues them, so
	// a computer would be composing Cards the phone issues in one signature.
	// The computer submits the draft itself and asks for its confirm.
	{ServiceKIFF, http.MethodPost, "/v1/me/agent-drafts"},
	// The asks themselves.
	{ServiceKIFF, http.MethodPost, "/v1/me/asks"},
	{ServiceKIFF, http.MethodPost, "/v1/me/asks/{id}/decline"},
}

// Hosts are the hosts of the services an ask may name, from KIFF's config:
// an ask's url must be https on one of them. A service with no host takes no
// ask.
type Hosts struct {
	KIFF    string
	Tafs    string
	Gateway string
	// Planque is planque's host; unset, nothing of planque's is askable.
	Planque string
}

// ErrNotAskable is an ask whose request isn't one Askable names.
var ErrNotAskable = errors.New("asks: not an act a computer may ask its phone for")

// Request is an ask's request as KIFF keeps and later matches it: which
// service, the method, the host, and the path (what the signature covers).
// An ask carries no query: no askable route reads one, so a query would only
// be something the phone doesn't show.
type Request struct {
	Service string
	Method  string
	Host    string
	Path    string
}

// Check reads method and raw (the ask's url) against the askable list: an
// https url on a configured host, no user info, query or fragment, and a
// method and path one of that service's askable routes matches.
func (h Hosts) Check(method, raw string) (Request, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Opaque != "" || u.Host == "" ||
		u.RawQuery != "" || u.ForceQuery {
		return Request{}, ErrNotAskable
	}
	host := strings.ToLower(u.Host)
	var service string
	switch {
	case h.KIFF != "" && host == strings.ToLower(h.KIFF):
		service = ServiceKIFF
	case h.Tafs != "" && host == strings.ToLower(h.Tafs):
		service = ServiceTafs
	case h.Gateway != "" && host == strings.ToLower(h.Gateway):
		service = ServiceGateway
	case h.Planque != "" && host == strings.ToLower(h.Planque):
		service = ServicePlanque
	default:
		return Request{}, ErrNotAskable
	}
	path := u.EscapedPath()
	// An act's path is plain: no escapes, and nothing a server would clean
	// into another path.
	if !strings.HasPrefix(path, "/v1/") || strings.Contains(path, "%") || pathpkg.Clean(path) != path {
		return Request{}, ErrNotAskable
	}
	if !Matches(Askable, service, method, path) || Matches(NeverAskable, service, method, path) {
		return Request{}, ErrNotAskable
	}
	return Request{Service: service, Method: method, Host: host, Path: path}, nil
}

// Matches reports whether one of routes, for service, matches method and
// path as http.ServeMux would route it.
func Matches(routes []Route, service, method, path string) bool {
	mux := http.NewServeMux()
	n := 0
	for _, r := range routes {
		if r.Service == service {
			mux.Handle(r.pattern(), http.NotFoundHandler())
			n++
		}
	}
	if n == 0 {
		return false
	}
	req := &http.Request{Method: method, URL: &url.URL{Path: path}, Host: "x"}
	_, pattern := mux.Handler(req)
	return pattern != ""
}

// plainKey reports whether key is lower-case ASCII letters, digits and _,
// at least one.
func plainKey(key string) bool {
	if key == "" {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}

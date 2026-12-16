package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

// A coach grant lets a phone's session make the gateway's two writes for
// Coach's listed tools with no new signature: the account's contract and its
// permit targets, each once, within a minute, and only with exactly the body
// apps/api checked when it issued the grant (POST /v1/me/coach-grant). Unlike
// a device grant, it is bound to its content: the session that holds it can
// write nothing else with it.

// CoachGrantPrefix starts a coach grant's token, beside a device grant's kdg_.
const CoachGrantPrefix = "kcg_"

// CoachGrantRoutes are the two writes a coach grant admits.
var CoachGrantRoutes = []string{"PUT /v1/me/domains/gateway", "PUT /v1/me/permit-targets"}

func coachGrantID(tenant, session, token, route, bodySHA string) []byte {
	sum := sha256.Sum256([]byte("kiff.coach-grant.v1\n" + tenant + "\n" + session + "\n" + token + "\n" + route + "\n" + bodySHA))
	return sum[:]
}

func coachGrantUseID(issued []byte) []byte {
	sum := sha256.Sum256(append([]byte("kiff.coach-grant.use\n"), issued...))
	return sum[:]
}

// CanonicalTargetsSHA is the sha256 of a permit-targets body's targets, read
// and written again with sorted keys, so the grant's targets and the write's
// compare as values whatever their spacing.
func CanonicalTargetsSHA(body []byte) (string, error) {
	var b struct {
		Targets []map[string]any `json:"targets"`
	}
	if err := json.Unmarshal(body, &b); err != nil || b.Targets == nil {
		return "", errors.New("auth: not a permit targets body")
	}
	canon, err := json.Marshal(b.Targets)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canon)
	return hex.EncodeToString(sum[:]), nil
}

// ContractSHA is the sha256 of a contract write's body, as sent.
func ContractSHA(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// IssueCoachGrant records a grant for id's phone session to write exactly the
// contract and targets whose digests are given, once each, and returns its
// token.
func IssueCoachGrant(ctx context.Context, made SignedRequests, id Identity, contractSHA, targetsSHA string, now time.Time) (string, error) {
	if len(id.DeviceKey) == 0 || id.DeviceSessionID == "" {
		return "", errors.New("auth: a coach grant is for a phone's session")
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := CoachGrantPrefix + base64.RawURLEncoding.EncodeToString(raw)
	until := now.Add(DeviceGrantLife)
	for route, sha := range map[string]string{CoachGrantRoutes[0]: contractSHA, CoachGrantRoutes[1]: targetsSHA} {
		fresh, err := made.Use(ctx, coachGrantID(id.Tenant, id.DeviceSessionID, token, route, sha), now, until)
		if err != nil {
			return "", err
		}
		if !fresh {
			return "", errors.New("auth: coach grant collision")
		}
	}
	return token, nil
}

// useCoachGrant admits route for id's phone session when r carries a live
// coach grant issued to that session for exactly r's body, not yet used. It
// writes the refusal.
func (p *RoutePolicy) useCoachGrant(w http.ResponseWriter, r *http.Request, id Identity, route string) bool {
	token := strings.TrimSpace(r.Header.Get(DeviceGrantHeader))
	refuse := func(status int, msg string) bool {
		writeJSON(w, status, map[string]string{"error": "coach_grant_invalid", "message": msg})
		return false
	}
	if id.DeviceSessionID == "" {
		return refuse(http.StatusForbidden, "a coach grant is a phone session's")
	}
	// The policy's grant routes match the gateway's own domain by its path, so only it reaches here.
	if route != CoachGrantRoutes[0] && route != CoachGrantRoutes[1] {
		return refuse(http.StatusForbidden, "a coach grant admits only the gateway's contract and its permit targets")
	}
	if r.Body == nil {
		return refuse(http.StatusForbidden, "this isn't the write the grant was given for")
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, maxSignedBody+1))
	if err != nil || len(b) > maxSignedBody {
		return refuse(http.StatusForbidden, "this isn't the write the grant was given for")
	}
	r.Body = io.NopCloser(bytes.NewReader(b))
	sha := ContractSHA(b)
	if route == CoachGrantRoutes[1] {
		if sha, err = CanonicalTargetsSHA(b); err != nil {
			return refuse(http.StatusForbidden, "this isn't the write the grant was given for")
		}
	}
	now := time.Now()
	if p.now != nil {
		now = p.now()
	}
	issued := coachGrantID(id.Tenant, id.DeviceSessionID, token, route, sha)
	live, err := p.made.Seen(r.Context(), issued, now)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "device_grant_check_unavailable"})
		return false
	}
	if !live {
		return refuse(http.StatusForbidden, "this grant isn't this session's, isn't for this write, or has ended")
	}
	fresh, err := p.made.Use(r.Context(), coachGrantUseID(issued), now, now.Add(DeviceGrantLife))
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "device_grant_check_unavailable"})
		return false
	}
	if !fresh {
		return refuse(http.StatusConflict, "this grant already made this write")
	}
	return true
}

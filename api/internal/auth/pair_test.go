package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"testing"
	"time"
)

// Two requests approved at once are one pair however they were signed: by a phone's approval key or a computer's passkey.
// The first taken is found from the second; the second, from the first; and each of them only so.
func TestAPairIsFoundFromEitherHalf(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 24, 22, 0, 0, 0, time.UTC)
	at := now.Format(time.RFC3339)
	id := Identity{Tenant: "t1", Subject: "alice", DeviceSessionID: "sess-1"}
	sum := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	paths := [2]string{"/v1/tafs/tf_1/versions/2/switch", "/v1/me/agent-drafts/drf_1/confirm"}
	message := func(i int) string { return sum(RequestMessage("t1", http.MethodPost, paths[i], []byte(`{}`), at)) }
	assertion := base64.RawURLEncoding.EncodeToString([]byte(`{}`))
	for name, signed := range map[string]string{"an approval key": ",v3=" + base64.StdEncoding.EncodeToString([]byte("sig")), "a passkey": ",a=" + assertion} {
		half := func(id Identity, i int) Pair {
			t.Helper()
			p, ok := PairOf(id, http.MethodPost, paths[i], sum([]byte(`{}`)), "t="+at+signed+",with=sha256:"+message(1-i))
			if !ok {
				t.Fatalf("%s: half %d is in no pair", name, i)
			}
			return p
		}
		made := NewMemorySignedRequests()
		taken := func(p Pair, at time.Time) bool {
			t.Helper()
			ok, err := p.OtherTaken(t.Context(), made, at)
			if err != nil {
				t.Fatal(err)
			}
			return ok
		}
		if taken(half(id, 1), now) {
			t.Errorf("%s: taken before it was", name)
		}
		if err := half(id, 0).Take(t.Context(), made, now); err != nil {
			t.Fatal(err)
		}
		if !taken(half(id, 1), now) || taken(half(id, 0), now) {
			t.Errorf("%s: the switch was taken, and not the confirm", name)
		}
		for who, other := range map[string]Identity{"another account": {Tenant: "t2", Subject: "alice", DeviceSessionID: "sess-1"},
			"another person": {Tenant: "t1", Subject: "bob", DeviceSessionID: "sess-1"}, "another session": {Tenant: "t1", Subject: "alice", DeviceSessionID: "sess-2"}} {
			if taken(half(other, 1), now) {
				t.Errorf("%s: %s's confirm follows it", name, who)
			}
		}
		if taken(half(id, 1), now.Add(2*MaxAnswerSkew+time.Second)) {
			t.Errorf("%s: kept past the time its pair verifies", name)
		}
	}
	for name, header := range map[string]string{"signed alone": "t=" + at + ",v1=c2ln", "a passkey alone": "t=" + at + ",a=" + assertion, "nothing": ""} {
		if _, ok := PairOf(id, http.MethodPost, paths[0], message(0), header); ok {
			t.Errorf("%s: in a pair", name)
		}
	}
}

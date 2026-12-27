package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kiff/cloud/api/internal/membership"
)

// Invariant: a taf's name is given by the people who manage Cards, from a phone in one tap as from a browser
// Category: rbac
// Attack: a member who only uses tafs, and a phone of theirs, name one
// Refused: 403 role_forbidden, before any handler; a phone's session that manages Cards goes through with no signature
func TestATafIsNamedByWhoManagesCardsFromAPhoneToo(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		role  membership.Role
		phone []byte
		want  int
	}{
		"an admin":          {membership.RoleAdmin, nil, http.StatusOK},
		"an editor":         {membership.RoleEditor, nil, http.StatusOK},
		"an editor's phone": {membership.RoleEditor, []byte{1}, http.StatusOK},
		"a viewer":          {membership.RoleViewer, nil, http.StatusForbidden},
		"a viewer's phone":  {membership.RoleViewer, []byte{1}, http.StatusForbidden},
	} {
		req := httptest.NewRequest(http.MethodPut, "/v1/me/agents/refunds/name", nil)
		rec := httptest.NewRecorder()
		DefaultRoutePolicy().Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })).
			ServeHTTP(rec, req.WithContext(WithIdentity(req.Context(), Identity{Tenant: "t", MemberRole: c.role, DeviceKey: c.phone})))
		if rec.Code != c.want {
			t.Errorf("%s: %d %s, want %d", name, rec.Code, rec.Body.String(), c.want)
		}
	}
}

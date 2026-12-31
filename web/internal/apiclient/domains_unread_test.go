package apiclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A posture that the API couldn't read is a word of its own, on the list and on a domain's page: never empty, which says that the
// domain goes by the workspace.
func TestAPostureThatCouldntBeReadIsntTheWorkspaces(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/me/domains" {
			_, _ = w.Write([]byte(`{"domains":[{"name":"a","posture_unread":true},{"name":"b","posture":"enforce"},{"name":"c"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"name":"a","posture_unread":true}`))
	}))
	defer srv.Close()
	c, err := NewSessionAware(srv.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	list, err := c.ListDomainsBearer(context.Background(), "s")
	if err != nil || len(list) != 3 || list[0].Posture != PostureUnread || list[1].Posture != "enforce" || list[2].Posture != "" {
		t.Fatalf("the list: %+v %v", list, err)
	}
	if d, err := c.GetDomainDetailBearer(context.Background(), "s", "a"); err != nil || d.Posture != PostureUnread {
		t.Fatalf("the page: %+v %v", d, err)
	}
}

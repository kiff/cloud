package connection_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/mcp"
)

// vectorServer lists a case's tools, as a connector's relay would.
type vectorServer []contract.Tool

func (v vectorServer) ListTools(context.Context) ([]mcp.Tool, error) {
	out := make([]mcp.Tool, 0, len(v))
	for _, t := range v {
		tool := mcp.Tool{Name: t.Name, InputSchema: t.InputSchema}
		if t.ReadOnlyHint {
			tool.Annotations = &mcp.ToolAnnotations{ReadOnlyHint: true}
		}
		out = append(out, tool)
	}
	return out, nil
}

func (vectorServer) CallTool(context.Context, string, json.RawMessage) (json.RawMessage, error) {
	return mcp.TextResult("ok", false), nil
}

// Every case of the connection contract goes through the real handler (POST
// /v1/connections, the probe answered by the case's tools, the store on the
// test Postgres) and gets the case's answer: so a KIFF rule change that
// refuses what a connector sends fails here, before it can deploy. An
// accepted case's tools get the class the case says, on the universal
// classes, and only a case that says so on purpose may be closed as unknown.
func TestTheConnectionContract(t *testing.T) {
	cases, err := contract.Vectors()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.ID, func(t *testing.T) {
			r := newRig(t, dev)
			srv := httptest.NewServer(&mcp.Server{Name: "vector", Version: "1", Auth: func(*http.Request) (mcp.Handler, error) {
				return vectorServer(c.Tools), nil
			}})
			t.Cleanup(srv.Close)
			key := "owner-a"
			if c.Caller == "connector" {
				// The connector runs beside KIFF, as its relay does in production.
				key, r.h.RelayURLs = "connector-a", []string{srv.URL}
			}
			var req map[string]any
			if err := json.Unmarshal(bytes.ReplaceAll(c.Request, []byte("{server}"), []byte(srv.URL)), &req); err != nil {
				t.Fatal(err)
			}
			status, body := r.do(t, key, http.MethodPost, "/v1/connections", req)
			if status != c.Want.Status {
				t.Fatalf("answered %d %s, want %d %s", status, body, c.Want.Status, c.Want.Error)
			}
			if c.Want.Status != http.StatusCreated {
				var got struct{ Error string }
				if err := json.Unmarshal([]byte(body), &got); err != nil || got.Error != c.Want.Error {
					t.Fatalf("error %q, want %q", got.Error, c.Want.Error)
				}
				return
			}
			if u := c.Update; u != nil {
				var body map[string]any
				if err := json.Unmarshal(u.Body, &body); err != nil {
					t.Fatal(err)
				}
				status, out := r.do(t, key, http.MethodPatch, "/v1/connections/"+u.Name, body)
				if status != u.Want.Status {
					t.Fatalf("the update answered %d %s, want %d %s", status, out, u.Want.Status, u.Want.Error)
				}
				if u.Want.Status >= 300 {
					var got struct{ Error string }
					if err := json.Unmarshal([]byte(out), &got); err != nil || got.Error != u.Want.Error {
						t.Fatalf("the update's error %q, want %q", got.Error, u.Want.Error)
					}
				}
			}
			tools, err := (&gateway.PostgresCatalog{Pool: r.store.Pool}).Tools(context.Background(), "tenant-a")
			if err != nil {
				t.Fatal(err)
			}
			for _, tool := range tools {
				tool.Universal = true
				class, by := tool.ClassBy()
				want, listed := c.Want.Classes[tool.Name]
				switch {
				case listed && (string(class) != want.Class || by != want.By):
					t.Errorf("%s is %s (%q), want %s (%q)", tool.Name, class, by, want.Class, want.By)
				case by == gateway.ClassByUnknown && want.UnknownOnPurpose == "":
					t.Errorf("%s is closed as unknown on the universal classes: KIFF's class table doesn't know it", tool.Name)
				}
			}
		})
	}
}

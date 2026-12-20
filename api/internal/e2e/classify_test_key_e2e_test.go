package e2e

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/testdb"
)

// The test stack's classify-only key, through the shipped gateway: with
// KIFF_CLASSIFY_TEST_SECRET set beside the connection's event secret, a
// classify request the key signs is answered, the same key on the refund
// events route is refused, and the gateway's log says the key is on without
// ever carrying it.
func TestTheClassifyTestKeyThroughTheShippedGateway(t *testing.T) {
	if os.Getenv("KIFF_E2E") != "1" {
		t.Skip("set KIFF_E2E=1 (and KIFF_TEST_POSTGRES_URL) to run the end-to-end test")
	}
	dbURL := testdb.URL(t)
	if dbURL == "" {
		t.Skip("set " + testdb.EnvVar)
	}
	root, _ := filepath.Abs("../../..")
	bins := t.TempDir()
	apiBin := build(t, bins, filepath.Join(root, "api"), "cmd/api")
	gwBin := build(t, bins, filepath.Join(root, "gateway"), "cmd/gateway")
	fresh := func() string {
		b := make([]byte, 32)
		_, _ = rand.Read(b)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	eventSecret, testKey := fresh(), fresh()

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(),
		"KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
	gw := start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys,
		"KIFF_API_URL=http://" + apiAddr, "KIFF_LOG_FORMAT=text", "KIFF_PLANQUE_EVENT_SECRET=" + eventSecret, "KIFF_CLASSIFY_TEST_SECRET=" + testKey},
		"http://"+gwAddr+"/healthz", "-addr", gwAddr)
	base := "http://" + gwAddr

	post := func(path, idHeader, prefix, id, secret string, body []byte) int {
		t.Helper()
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(prefix + id + "." + ts + "."))
		mac.Write(body)
		req, _ := http.NewRequest(http.MethodPost, base+path, bytes.NewReader(body))
		kind := strings.TrimSuffix(idHeader, "-Id")
		req.Header.Set(idHeader, id)
		req.Header.Set(kind+"-Timestamp", ts)
		req.Header.Set(kind+"-Signature", "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	ask := []byte(`[{"vendor_tool":"stripe_api_read","read_only_hint":true}]`)
	if code := post("/v1/classify", "Planque-Request-Id", "classify:", "e2e-test-1", testKey, ask); code != http.StatusOK {
		t.Errorf("classify, test key: %d, want 200", code)
	}
	if code := post("/v1/classify", "Planque-Request-Id", "classify:", "e2e-prod-1", eventSecret, ask); code != http.StatusOK {
		t.Errorf("classify, the connection's secret: %d, want 200", code)
	}
	event := []byte(`{"v":"planque.event.v1","id":"e2e-evt-1","tenant":"t1","grant":"grt_1","event":"PAYMENTS_REFUND_UPDATED","payload":{}}`)
	if code := post("/v1/planque/refund-events", "Planque-Event-Id", "", "e2e-evt-1", testKey, event); code != http.StatusUnauthorized {
		t.Errorf("refund event, test key: %d, want 401", code)
	}
	// The route is served for the connection: its own signature isn't refused.
	if code := post("/v1/planque/refund-events", "Planque-Event-Id", "", "e2e-evt-1", eventSecret, event); code == http.StatusUnauthorized || code == http.StatusNotFound {
		t.Errorf("refund event, the connection's secret: %d", code)
	}
	log, err := os.ReadFile(gw.Stdout.(*os.File).Name())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "the classify route also takes the test stack's classify-only key") {
		t.Errorf("the gateway's log doesn't say the key is on:\n%s", log)
	}
	if strings.Contains(string(log), testKey) {
		t.Error("the gateway's log carries the test key")
	}
}

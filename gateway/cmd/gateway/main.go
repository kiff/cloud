// Command gateway runs kiff-gateway: the MCP endpoint agents
// connect to at mcp.kiff.dev. Every tool call is decided by apps/api with
// the agent's own key, then forwarded, held for the owner, or refused.
//
//	gateway [-addr=:8282]        serve /mcp (agents) and /v1/connections (owners)
//	gateway new-key -id=<id>     print a new credential key entry, id:base64
//	gateway new-call-key -id=<id> print a new call-signing key, and its public
//	                             half for the API
//	gateway check-call-key       check that KIFF_GATEWAY_SIGNING_KEY's public half
//	                             is in KIFF_GATEWAY_VERIFY_KEYS (the deploy runs it
//	                             before it installs anything); prints no key
//	gateway rotate-credentials   re-encrypt every stored credential with the
//	                             current (first) key
//
// Environment:
//
//	KIFF_DATABASE_URL                Postgres for the gateway's own tables (required)
//	KIFF_GATEWAY_CREDENTIAL_KEYS     credential keys, "id:base64,…", current first
//	                                 (required; only the gateway receives it)
//	KIFF_GATEWAY_SIGNING_KEY         the key the gateway signs its decide and trial calls
//	                                 with, "kid:base64url(seed)" (required; only the
//	                                 gateway receives it, the API its public half)
//	KIFF_API_URL                     apps/api base URL (default http://127.0.0.1:8080)
//	KIFF_APP_BASE_URL                dashboard origin for Needs you links
//	KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS true lets tools use http and private addresses
//	                                 (local development only)
//	KIFF_GATEWAY_CHAT_CLIENTS        clients a held call may be offered to in the chat,
//	                                 "name>=version,…" (default claude-code>=2.1.287;
//	                                 "none" offers it to none). How the owner is told,
//	                                 never who may answer.
//	KIFF_LOG_FORMAT                  json (default) or text
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/contract/gatewaysig"

	"github.com/kiff/cloud/gateway/internal/connection"
	"github.com/kiff/cloud/gateway/internal/dbrole"
	"github.com/kiff/cloud/gateway/internal/egress"
	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/invocation"
	"github.com/kiff/cloud/gateway/internal/kiffapi"
	"github.com/kiff/cloud/gateway/internal/mcp"
	"github.com/kiff/cloud/gateway/internal/requestlog"
	"github.com/kiff/cloud/gateway/internal/secret"
	"github.com/kiff/cloud/gateway/internal/thune"
)

const version = "0.1.0"

// commit is the git commit the deploy built this gateway from (-X main.commit=…); empty in a plain build, which then
// reads Go's own build info.
var commit string

// buildCommit is the commit this gateway was built from: the deploy's, else the one Go recorded, else "".
func buildCommit() string {
	if commit != "" {
		return commit
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" {
				return s.Value
			}
		}
	}
	return ""
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "gateway:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	var handler slog.Handler = slog.NewJSONHandler(os.Stderr, nil)
	if os.Getenv("KIFF_LOG_FORMAT") == "text" {
		handler = slog.NewTextHandler(os.Stderr, nil)
	}
	logger := slog.New(requestlog.Handler(handler))

	if len(args) > 0 && args[0] == "db-role" {
		// Run with the database's administrative login, before the gateway
		// starts with its own. The password comes in through the
		// environment so it never appears in argv.
		admin := os.Getenv("KIFF_ADMIN_DATABASE_URL")
		password := os.Getenv("KIFF_GATEWAY_DB_PASSWORD")
		if admin == "" || password == "" {
			return errors.New("db-role needs KIFF_ADMIN_DATABASE_URL and KIFF_GATEWAY_DB_PASSWORD")
		}
		ctx := context.Background()
		pool, err := pgxpool.New(ctx, admin)
		if err != nil {
			return err
		}
		defer pool.Close()
		if err := dbrole.Setup(ctx, pool, dbrole.Role, password); err != nil {
			return err
		}
		fmt.Println("gateway database role ready:", dbrole.Role)
		return nil
	}

	if len(args) > 0 && args[0] == "new-key" {
		fs := flag.NewFlagSet("new-key", flag.ContinueOnError)
		id := fs.String("id", "", "key id, e.g. v2")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		k, err := secret.NewKey(*id)
		if err != nil {
			return err
		}
		fmt.Println(k)
		return nil
	}

	if len(args) > 0 && args[0] == "new-call-key" {
		fs := flag.NewFlagSet("new-call-key", flag.ContinueOnError)
		id := fs.String("id", "", "key id, e.g. gw-2")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		seed := make([]byte, 32)
		if _, err := rand.Read(seed); err != nil {
			return err
		}
		k, err := gatewaysig.ParseKey(*id + ":" + base64.RawURLEncoding.EncodeToString(seed))
		if err != nil {
			return err
		}
		fmt.Println("KIFF_GATEWAY_SIGNING_KEY=" + *id + ":" + base64.RawURLEncoding.EncodeToString(seed))
		fmt.Println("KIFF_GATEWAY_VERIFY_KEYS=" + k.Public().String())
		return nil
	}
	if len(args) > 0 && args[0] == "check-call-key" {
		// Both halves come in through the environment, never argv.
		kid, err := checkCallKey(os.Getenv("KIFF_GATEWAY_SIGNING_KEY"), os.Getenv("KIFF_GATEWAY_VERIFY_KEYS"), time.Now())
		if err != nil {
			return err
		}
		fmt.Println("the gateway's call key " + kid + " verifies with the API's keys")
		return nil
	}
	keys, err := secret.ParseKeyring(os.Getenv("KIFF_GATEWAY_CREDENTIAL_KEYS"))
	if err != nil {
		return fmt.Errorf("KIFF_GATEWAY_CREDENTIAL_KEYS: %w", err)
	}
	dbURL := os.Getenv("KIFF_DATABASE_URL")
	if dbURL == "" {
		return errors.New("KIFF_DATABASE_URL is required")
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := invocation.ApplySchema(ctx, pool); err != nil {
		return fmt.Errorf("apply schema: %w", err)
	}
	if err := thune.ApplySchema(ctx, pool); err != nil {
		return fmt.Errorf("apply thune schema: %w", err)
	}
	// The platform's own control servers (KIFF_CONTROL_HOSTS, URLs, comma-
	// separated): only there are its own tools named with their class. Set
	// before the classes are recorded, which name a control tool only on one
	// of these hosts: set after, every control tool's record was unknown and
	// irreversible at each start, whatever the setting.
	gateway.SetControlHosts(strings.Split(os.Getenv("KIFF_CONTROL_HOSTS"), ","))
	// The vendor relays beside this KIFF, never the account's control server
	// (kiff/tafs#206), and the only tools a run waits on for a vendor's event:
	// the API's own list (KIFF_PLANQUE_URLS).
	var relays []string
	for _, u := range strings.Split(os.Getenv("KIFF_PLANQUE_URLS"), ",") {
		if u = strings.TrimSpace(u); u != "" {
			relays = append(relays, u)
		}
	}
	// A reviewed row that holds only by planque's cut lowers a tool only on
	// one of these planques' grants. Set before the classes are recorded, as
	// the control hosts are: set after, each start recorded every such grant
	// (the charge read) as if off planque, raised by its name, until it was
	// connected again.
	gateway.SetPlanqueURLs(relays)
	catalog := gateway.PostgresCatalog{Pool: pool}
	if n, err := catalog.RecordClasses(ctx); err != nil {
		return fmt.Errorf("record tool classes: %w", err)
	} else if n > 0 {
		slog.Info("gateway: recorded tool classes", "tools", n)
	}
	conns := &connection.Store{Pool: pool, Keys: keys}

	if len(args) > 0 && args[0] == "backfill-output-schemas" {
		// Run once by hand, first with -dry-run: each relay tool stored with no
		// output schema gets the one its relay lists now, read with its own
		// key by a client that can only list (connection.Backfill). It prints
		// one run record: when, and the counts; never a key, URL or schema.
		fs := flag.NewFlagSet("backfill-output-schemas", flag.ContinueOnError)
		dry := fs.Bool("dry-run", false, "list and count, write nothing")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		var relays []string
		for _, u := range strings.Split(os.Getenv("KIFF_PLANQUE_URLS"), ",") {
			if u = strings.TrimSpace(u); u != "" {
				relays = append(relays, u)
			}
		}
		if len(relays) == 0 {
			return errors.New("backfill-output-schemas needs KIFF_PLANQUE_URLS")
		}
		hc := toolClient(egress.Policy{}, os.Getenv("KIFF_PLANQUE_URLS"))
		hc.Transport = mcp.OnlyMethods{Base: hc.Transport, Methods: mcp.ListOnly}
		b := &connection.Backfill{Store: conns, Remote: &mcp.Client{HTTP: hc, Version: version}, RelayURLs: relays,
			Catalog: catalog, Logger: logger, DryRun: *dry}
		started := time.Now().UTC()
		counts, err := b.Run(ctx)
		record, _ := json.Marshal(map[string]any{"dry_run": *dry, "started": started, "ended": time.Now().UTC(), "counts": counts})
		fmt.Println(string(record))
		return err
	}

	if len(args) > 0 && args[0] == "rotate-credentials" {
		n, err := conns.Reseal(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("re-encrypted %d credential(s) with key %s\n", n, keys.Current())
		return nil
	}

	fs := flag.NewFlagSet("gateway", flag.ContinueOnError)
	addr := fs.String("addr", ":8282", "listen address")
	if err := fs.Parse(args); err != nil {
		return err
	}
	apiURL := os.Getenv("KIFF_API_URL")
	if apiURL == "" {
		apiURL = "http://127.0.0.1:8080"
	}
	policy := egress.Policy{AllowPrivate: os.Getenv("KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS") == "true"}
	if policy.AllowPrivate {
		logger.Warn("gateway: KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS is set; tools may use http and private addresses")
	}
	// KIFF_CONTROL_TRANSPORT_SECRET: the secret the account's control server
	// (tafs cloud) shares with the gateway alone, sent on every request to
	// the origins KIFF_CONTROL_TRANSPORT_ORIGINS names (comma-separated
	// https://host[:port]) and nowhere else. Either unset, none is sent.
	controlTransport := os.Getenv("KIFF_CONTROL_TRANSPORT_SECRET")
	remote := &mcp.Client{HTTP: mcp.WithOriginHeader(toolClient(policy, os.Getenv("KIFF_PLANQUE_URLS")),
		originSet(os.Getenv("KIFF_CONTROL_TRANSPORT_ORIGINS")), gateway.ControlTransportHeader, controlTransport), Version: version}
	// The API decides a call in the gateway's domain only as the gateway
	// signed it (gatewaysig): without the key, no call would be decided.
	callKey, err := gatewaysig.ParseKey(os.Getenv("KIFF_GATEWAY_SIGNING_KEY"))
	if err != nil {
		return fmt.Errorf("KIFF_GATEWAY_SIGNING_KEY: %w", err)
	}
	api := kiffapi.New(apiURL, nil)
	api.SignWith(callKey)
	store := invocation.NewStore(pool)
	refunds := thune.NewStore(pool)
	purchases, purchaseFor, purchasesOff := purchasesOn(os.Getenv)
	if purchasesOff != "" {
		logger.Error("purchases: off", slog.String("why", purchasesOff))
	}
	g := &gateway.Gateway{
		// KIFF_SIGN_PINS: the comma-separated accounts whose permits carry
		// their relay tools' vendor pins. Unset, none.
		SignPins: tenantSet(os.Getenv("KIFF_SIGN_PINS")),
		// KIFF_PURCHASES=on: a relay's pay is described first, so KIFF opens
		// its purchase's case from planque's signed checkout (pay_describe.go),
		// for the accounts purchasesOn says.
		Purchases:       purchases,
		PurchaseTenants: purchaseFor,
		Relays:          relays,
		API:             api,
		Catalog:         catalog,
		Store:           store,
		// Refunds with a case block go through thune (refund.go); the
		// watch reads only as an agent, when one touches the account.
		Thune:       refunds,
		Watch:       &thune.Watcher{Store: refunds, Calls: gateway.ThuneCalls{Store: store}, Logger: logger},
		Forward:     remote,
		Credentials: conns,
		// A tool that echoes the control transport is redacted as for a credential.
		ControlTransport: controlTransport,
		AppURL:           os.Getenv("KIFF_APP_BASE_URL"),
		ForwardTimeout:   forwardTimeout,
		Logger:           logger,
		Clients:          gateway.PostgresClients{Pool: pool},
		Operations:       gateway.PostgresCatalog{Pool: pool},
		ChatClients:      gateway.ParseChatClients(envOr("KIFF_GATEWAY_CHAT_CLIENTS", gateway.DefaultChatClients)),
		// OAuth discovery; "off" disables it.
		Resource: envOr("KIFF_GATEWAY_RESOURCE", "https://mcp.kiff.dev/mcp"),
		Issuer:   envOr("KIFF_OAUTH_ISSUER", "https://api.kiff.dev"),
	}
	if g.Resource == "off" {
		g.Resource = ""
	}
	mux := http.NewServeMux()
	mux.Handle("/mcp", g.Server(version))
	g.RegisterReconciliation(mux)
	// The refund events the connection hands KIFF (refund_events.go), when
	// it has a signing secret for them, and the classes it asks for before it
	// connects a tool (classify_route.go), signed with the same secret.
	// KIFF_CLASSIFY_TEST_SECRET, the test stack's classify-only key, signs
	// the classify route alone; unset, only the connection's secret does.
	eventSecret, classifyTest := os.Getenv("KIFF_PLANQUE_EVENT_SECRET"), os.Getenv("KIFF_CLASSIFY_TEST_SECRET")
	g.RegisterPlanqueRoutes(mux, eventSecret, classifyTest, buildCommit())
	switch {
	case gateway.ClassifyTakesTestKey(eventSecret, classifyTest):
		logger.Info("gateway: the classify route also takes the test stack's classify-only key")
	case classifyTest != "":
		logger.Warn("gateway: KIFF_CLASSIFY_TEST_SECRET is set but not taken: the classify route needs the connection's secret, and a different key")
	}
	if g.Resource != "" {
		mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", g.ResourceMetadata)
		mux.HandleFunc("GET /.well-known/oauth-protected-resource", g.ResourceMetadata)
		// Connect links: one URL per agent link.
		mux.HandleFunc("GET /.well-known/oauth-protected-resource/a/{id}/mcp", g.LinkResourceMetadata)
		mux.HandleFunc("/a/{id}/mcp", func(w http.ResponseWriter, r *http.Request) {
			id := r.PathValue("id")
			if !gateway.ValidLinkID(id) {
				http.NotFound(w, r)
				return
			}
			g.LinkServer(version, id).ServeHTTP(w, r)
		})
	}
	// K4 step 1: log where KIFF's class for a connected tool differs from
	// its connector's read_only (KIFF_CLASS_LOG=on; unset, off).
	(&connection.Handler{Store: conns, API: api, Remote: remote, Policy: policy, Logger: logger, RelayURLs: relays,
		ControlTransport: controlTransport, ClassLog: strings.TrimSpace(os.Getenv("KIFF_CLASS_LOG")) == "on"}).Register(mux)
	if err := gateway.ClassTablesErr(); err != nil {
		logger.Error("gateway: a class table can't be read", slog.String("err", err.Error()))
		os.Exit(1)
	}
	// The commit this gateway was built from, in a header, so a connector's deploy can check the KIFF it calls is at or
	// after its connection contract pin; the body stays "ok" for the probes that read it.
	built := buildCommit()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		if built != "" {
			w.Header().Set("KIFF-Commit", built)
		}
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("GET /robots.txt", robots)

	srv := &http.Server{Addr: *addr, Handler: requestlog.Wrap(logger, mux), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second}
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			if n, err := g.SweepStale(ctx); err != nil {
				logger.Error("gateway: stale sweep failed", slog.String("err", err.Error()))
			} else if n > 0 {
				logger.Warn("gateway: resolved calls abandoned by a stopped process", slog.Int64("count", n))
			}
			if _, err := g.SweepResults(ctx); err != nil {
				logger.Error("gateway: result sweep failed", slog.String("err", err.Error()))
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	logger.Info("gateway listening", slog.String("addr", *addr), slog.String("api", apiURL))
	return serve(ctx, srv, ln, drainTimeout, logger)
}

// forwardTimeout bounds one call to a tool (gateway.Gateway.ForwardTimeout);
// drainTimeout is how long a stopping gateway lets the calls in flight
// finish: a call forwarded the moment it's told to stop has its whole
// forward, plus the margin its decide and its record take. systemd waits 90
// seconds before it kills the process (scripts/systemd/kiff-gateway@.service
// sets no stop timeout), so this has to stay inside it.
const (
	forwardTimeout = 30 * time.Second
	drainTimeout   = forwardTimeout + 15*time.Second
)

// serve runs srv on ln until ctx ends, then stops taking calls and waits,
// for at most drain, until every call in flight has answered, and only then
// returns, so nothing the calls use (the database pool, the logger) is
// closed under them. A call still running at drain's end is cut, and the
// stale sweep later records it as unknown, never sending it again.
func serve(ctx context.Context, srv *http.Server, ln net.Listener, drain time.Duration, logger *slog.Logger) error {
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	select {
	case err := <-served:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}
	logger.Info("gateway stopping: no new calls; the calls in flight finish", slog.Duration("drain", drain))
	sctx, cancel := context.WithTimeout(context.Background(), drain)
	defer cancel()
	err := srv.Shutdown(sctx)
	<-served
	if err != nil {
		logger.Error("gateway stopped with calls still in flight", slog.Duration("drain", drain), slog.String("err", err.Error()))
		return fmt.Errorf("drain: %w", err)
	}
	logger.Info("gateway stopped: every call in flight answered")
	return nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// robots tells crawlers to keep off mcp.kiff.dev: its URLs are for agents,
// and a crawler that follows one from a public page only gets 401s.
func robots(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprint(w, "User-agent: *\nDisallow: /\n")
}

// originSet is a comma-separated list of origins (scheme://host[:port]) as
// the set OriginHeader compares (mcp.Origin); empty for "".
func originSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, h := range strings.Split(s, ",") {
		if u, err := url.Parse(strings.TrimRight(strings.TrimSpace(h), "/")); err == nil && u.Host != "" {
			out[mcp.Origin(u.Scheme, u.Host)] = true
		}
	}
	return out
}

// tenantSet is a comma-separated list of tenant ids as a set; empty for "".
func tenantSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, t := range strings.Split(s, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out[t] = true
		}
	}
	return out
}

// noTestAccount is why purchases are off for every account in a test phase
// that names no account, as the API says it.
const noTestAccount = "the test phase names no account in KIFF_PURCHASES_TENANTS, so purchases are off for every account"

// purchasesOn is whether purchases are on, and for which accounts:
// KIFF_PURCHASES=on, narrowed to KIFF_PURCHASES_TENANTS. Unset, the list is
// every account only in the live phase (KIFF_PURCHASES_LIVE=on); in the test
// phase, none named is purchases off for every account, and off says why, so
// an env file that lost its list never reaches the owner's real account.
func purchasesOn(getenv func(string) string) (on bool, tenants map[string]bool, off string) {
	if strings.TrimSpace(getenv("KIFF_PURCHASES")) != "on" {
		return false, nil, ""
	}
	tenants = purchaseTenants(getenv("KIFF_PURCHASES_TENANTS"))
	if tenants == nil && strings.TrimSpace(getenv("KIFF_PURCHASES_LIVE")) != "on" {
		return false, nil, noTestAccount
	}
	return true, tenants, ""
}

// purchaseTenants reads a comma-separated list of account ids, or nil.
func purchaseTenants(list string) map[string]bool {
	var t map[string]bool
	for _, id := range strings.Split(list, ",") {
		if id = strings.TrimSpace(id); id != "" {
			if t == nil {
				t = map[string]bool{}
			}
			t[id] = true
		}
	}
	return t
}

// checkCallKey signs a call with the signing key and verifies it with the
// API's keys, as the API will: a pair that doesn't match would deploy a
// gateway whose every call the API refuses. It returns the key's id; no
// error names a key's value.
func checkCallKey(signing, verify string, now time.Time) (string, error) {
	k, err := gatewaysig.ParseKey(signing)
	if err != nil {
		return "", fmt.Errorf("KIFF_GATEWAY_SIGNING_KEY: %w", err)
	}
	pubs, err := gatewaysig.ParsePublicKeys(verify)
	if err != nil {
		return "", fmt.Errorf("KIFF_GATEWAY_VERIFY_KEYS: %w", err)
	}
	body := []byte(`{"check":"call-key"}`)
	const cred = "Bearer check-call-key"
	if err := gatewaysig.Verify(k.Sign(gatewaysig.RouteDecide, cred, body, now), gatewaysig.RouteDecide, cred, body, pubs, now); err != nil {
		return "", fmt.Errorf("the gateway's call key %s doesn't verify with KIFF_GATEWAY_VERIFY_KEYS: the API would refuse every gateway call", k.ID)
	}
	return k.ID, nil
}

// toolClient is the client for every tool server a call goes to: vendors'
// own and planque. The request's trace goes on (requestlog.Onward) only to
// the planque origins KIFF_PLANQUE_URLS names, our own service; a vendor
// never gets it.
func toolClient(policy egress.Policy, planqueURLs string) *http.Client {
	hc := policy.Client(30 * time.Second)
	ours := originSet(planqueURLs)
	hc.Transport = requestlog.Onward{Base: hc.Transport, Only: func(u *url.URL) bool { return ours[mcp.Origin(u.Scheme, u.Host)] }}
	return hc
}

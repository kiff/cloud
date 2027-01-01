// Package main runs the kiff-cloud API binary.
//
// The API is the multi-tenant runtime wrapper for github.com/kiff/kiff.
// Per the auth-boundary design it sits behind an authenticating middleware that reads
// either a Clerk session JWT or a kiff_live_<tenant>_<random32> API
// key on every request and produces (Identity, actor.Actor, tenant id)
// for downstream handlers.
//
// Run modes (selected by KIFF_AUTH_PROVIDER):
//
//	stub   — default, in-memory MapResolver seeded at startup. No
//	         Clerk credentials required. Suitable for tests and dev.
//	clerk  — verifies Clerk session JWTs. Requires CLERK_SECRET_KEY
//	         and KIFF_DEMO_TENANT_ID until the real subject→tenant
//	         mapping table lands. Fail-fast on missing secrets.
//
// Storage:
//
//	KIFF_DATABASE_URL set       — Postgres-backed stores; schemas
//	                              applied at startup (idempotent).
//	KIFF_DATABASE_URL unset     — In-memory stores. Useful for
//	                              local smoke tests; data is lost
//	                              when the process exits.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	clerksdk "github.com/clerk/clerk-sdk-go/v2"
	clerksession "github.com/clerk/clerk-sdk-go/v2/session"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kiff/kiff/pkg/kiff/actor"
	kiffruntime "github.com/kiff/kiff/pkg/kiff/runtime"

	"github.com/kiff/cloud/contract/gatewaysig"

	"github.com/kiff/cloud/api/internal/access"
	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/agents"
	"github.com/kiff/cloud/api/internal/alert"
	"github.com/kiff/cloud/api/internal/anchor"
	"github.com/kiff/cloud/api/internal/approvals"
	"github.com/kiff/cloud/api/internal/appsignin"
	"github.com/kiff/cloud/api/internal/appstore"
	"github.com/kiff/cloud/api/internal/asks"
	"github.com/kiff/cloud/api/internal/attention"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/callabout"
	"github.com/kiff/cloud/api/internal/cardwarnings"
	"github.com/kiff/cloud/api/internal/codesignin"
	"github.com/kiff/cloud/api/internal/deletionsteps"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/executors"
	"github.com/kiff/cloud/api/internal/guard"
	"github.com/kiff/cloud/api/internal/halts"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/handoff"
	"github.com/kiff/cloud/api/internal/idempotency"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/newdevice"
	"github.com/kiff/cloud/api/internal/notify"
	"github.com/kiff/cloud/api/internal/oauth"
	"github.com/kiff/cloud/api/internal/offering"
	"github.com/kiff/cloud/api/internal/operatoralerts"
	"github.com/kiff/cloud/api/internal/operatoraudit"
	"github.com/kiff/cloud/api/internal/owneremail"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/payreports"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/personlang"
	"github.com/kiff/cloud/api/internal/playstore"
	"github.com/kiff/cloud/api/internal/posture"
	"github.com/kiff/cloud/api/internal/proofs"
	"github.com/kiff/cloud/api/internal/proposals"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/purchasenotice"
	"github.com/kiff/cloud/api/internal/purchaserelease"
	"github.com/kiff/cloud/api/internal/receipt"
	"github.com/kiff/cloud/api/internal/region"
	"github.com/kiff/cloud/api/internal/requestlog"
	cloudruntime "github.com/kiff/cloud/api/internal/runtime"
	"github.com/kiff/cloud/api/internal/settle"
	"github.com/kiff/cloud/api/internal/stack"
	"github.com/kiff/cloud/api/internal/starts"
	"github.com/kiff/cloud/api/internal/stream"
	"github.com/kiff/cloud/api/internal/support"
	"github.com/kiff/cloud/api/internal/switches"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/thumb"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/usage"
)

// envPlanqueSecret is the secret planque signs its own requests with, the
// gateway's KIFF_PLANQUE_EVENT_SECRET. Empty: planque is given no key here
// (handlers.PlanqueKeyHandler), and an app hands it over.
const envPlanqueSecret = "KIFF_PLANQUE_EVENT_SECRET"

// Env-var names the binary reads. Centralized so the help banner
// and the .env.example stay in sync.
const (
	envAddr = "KIFF_API_ADDR"
	// envPlanqueURLs lists the planques that send relay calls on KIFF's
	// permits, comma separated, such as https://planque.kiff.dev: each
	// confirms a halt. Empty: none to confirm with.
	envPlanqueURLs = "KIFF_PLANQUE_URLS"
	// envCoachURL is where Coach's own tools are, on one of KIFF_CONTROL_HOSTS:
	// a job's one yes offers them, and connects them there alone. Empty: no
	// job's card offers them.
	envCoachURL    = "KIFF_COACH_URL"
	envDatabaseURL = "KIFF_DATABASE_URL"
	envAuthProv    = "KIFF_AUTH_PROVIDER"
	envClerkSecret = "CLERK_SECRET_KEY"
	envDemoTenant  = "KIFF_DEMO_TENANT_ID"
	envStubSubs    = "KIFF_STUB_SUBJECTS"
	envLogFormat   = "KIFF_LOG_FORMAT"
	// envAllowPrivateWebhooks is the dev escape hatch for the alert
	// webhook SSRF guard. When true, alert targets may point
	// at private/loopback addresses (local + integration testing).
	// Unset/false in production so the guard blocks them at
	// registration and at delivery.
	envAllowPrivateWebhooks = "KIFF_ALLOW_PRIVATE_WEBHOOKS"
	// envPhoneAlertURLs is the comma-separated list of app backends a
	// phone's session may register as its account's alert target,
	// such as tafs cloud's. Empty: a phone registers none.
	envPhoneAlertURLs = "KIFF_PHONE_ALERT_URLS"
	// envAskHostKIFF, envAskHostTafs and envAskHostGateway are the hosts a
	// computer's ask may name (design/add-this-mac.md): KIFF's API, tafs
	// cloud's and KIFF's gateway's, such as api.kiff.dev. Empty: that
	// service's acts can't be asked.
	envAskHostKIFF    = "KIFF_ASK_HOST_KIFF"
	envAskHostTafs    = "KIFF_ASK_HOST_TAFS"
	envAskHostGateway = "KIFF_ASK_HOST_GATEWAY"
	// envAskHostPlanque is planque's host, where a Coach connection is
	// approved; unset, no computer asks its phone for one.
	envAskHostPlanque = "KIFF_ASK_HOST_PLANQUE"
	// envAppBaseURL is the dashboard origin (e.g. https://app.kiff.dev)
	// used to absolutize the approval review link in outbound alert
	// payloads. Empty leaves the review URL relative.
	envAppBaseURL = "KIFF_APP_BASE_URL"

	// the gateway-OAuth design: the authorization server for the gateway. Enabled when
	// there is a database and KIFF_APP_BASE_URL (the consent page's
	// origin) is set. Defaults are production's.
	envOAuthIssuer = "KIFF_OAUTH_ISSUER" // default https://api.kiff.dev
	// envRegionTable is the IP-to-country table (api/internal/region) the
	// session-starting routes check the caller's country against. Production
	// requires it (deploy.sh fetches it monthly); unset elsewhere, nothing is
	// checked.
	envRegionTable = "KIFF_REGION_TABLE"
	// envAppSignIn turns on signing in inside the tafs apps: "on" for everyone,
	// "test" for the tenants in envAppSignInTenants only; anything else is off.
	envAppSignIn = "KIFF_APP_SIGNIN"
	// envAppSignInTenants is the comma-separated tenants "test" lets sign in
	// (a production secret: it names accounts). Empty refuses everyone.
	envAppSignInTenants = "KIFF_APP_SIGNIN_TENANTS"

	// envSignInCodeKey is the key of signing in with a code sent by email
	// (codesignin): 32 random bytes, hex or base64, used for nothing else.
	// Unset, codes are off: no one can turn them on.
	envSignInCodeKey = "KIFF_SIGNIN_CODE_KEY"
	// envAppTermsVersion is the tafs terms in force; a terms change sets it.
	envAppTermsVersion = "KIFF_APP_TERMS_VERSION"
	// envAndroidApps names the Android apps allowed to make and use kiff.dev's
	// passkeys, "<package>=<signing certificate SHA-256 as AA:BB:…>", comma
	// separated: each one's android:apk-key-hash origin is accepted beside
	// https://kiff.dev (the desktop client contract, §2.6). The web service
	// serves the same apps in /.well-known/assetlinks.json.
	envAndroidApps        = "KIFF_ANDROID_APPS"
	envOAuthResource      = "KIFF_OAUTH_RESOURCE"       // default https://mcp.kiff.dev/mcp
	envOAuthRedirectHosts = "KIFF_OAUTH_REDIRECT_HOSTS" // comma-separated https hosts
	envOAuthMetadataHosts = "KIFF_OAUTH_METADATA_HOSTS" // comma-separated hosts whose client metadata documents are accepted
	envOAuthSharedNets    = "KIFF_OAUTH_SHARED_NETS"    // comma-separated CIDRs given a larger registration budget

	// envStripeWebhookSecret is the Stripe webhook signing secret
	// (whsec_…) used to verify the Stripe-Signature on the
	// unauthenticated /webhooks/stripe endpoint. Empty leaves
	// the webhook route unmounted.
	envStripeWebhookSecret = "KIFF_STRIPE_WEBHOOK_SECRET"

	// envClerkWebhookSecret is the sign-in provider's webhook signing
	// secret (whsec_…), verified on the unauthenticated /webhooks/clerk
	// endpoint: its session.created events drive the "new device signed
	// in" email (newdevice). Empty leaves the route unmounted and sends
	// no such email.
	envClerkWebhookSecret = "KIFF_CLERK_WEBHOOK_SECRET"

	// envStripeSecretKey is the Stripe secret key (sk_live_…/sk_test_…)
	// used to mint Customer Portal sessions on the authenticated
	// /v1/me/billing-portal endpoint. Empty leaves that route
	// unmounted. Lives api-side only — the web tier never holds it.
	envStripeSecretKey = "KIFF_STRIPE_SECRET_KEY"

	// envAppleBundleID is the tafs app's bundle id: Apple's signed
	// payloads for any other app are refused. Default bot.tafs.app.
	envAppleBundleID = "KIFF_APPLE_BUNDLE_ID"
	// envAppleEnvironments is the comma-separated App Store environments
	// whose payloads are accepted. Default "Production,Sandbox": App
	// Review buys in the sandbox against the production server.
	envAppleEnvironments = "KIFF_APPLE_ENVIRONMENTS"
	// envAppleSandboxTenants is the comma-separated accounts, besides those
	// on the internal plan, whose Sandbox purchases count: App Review's.
	// Every other account's test purchases are refused.
	envAppleSandboxTenants = "KIFF_APPLE_SANDBOX_TENANTS"
	// envAppleSandboxAny "on" makes a Sandbox Solo on an unlisted account that
	// never paid a bounded test Solo (appstore.WithTestGrants): App Review's
	// own fresh accounts. Anything else is off: refused, as before.
	envAppleSandboxAny = "KIFF_APPLE_SANDBOX_ANY"
	// envGoogleSandboxAny "on" does the same for Google Play's test purchases:
	// a licence tester's Solo on a fresh account that never paid. Anything
	// else, unset included, is off: refused unless KIFF_GOOGLE_TEST_TENANTS
	// lists the account.
	envGoogleSandboxAny = "KIFF_GOOGLE_SANDBOX_ANY"

	// envPurchases turns purchases on (Thune): "on", or off.
	envPurchases = "KIFF_PURCHASES"
	// envPictureHosts "on" serves a product's picture from any site, from the
	// hosts planque saw the account's page load (thumb, row 24). Anything
	// else, unset included, serves neither the picture nor the registration.
	envPictureHosts = "KIFF_PICTURE_HOSTS"
	// Paying by card fill puts a card number in a worker's browser: only
	// while the issuer is in test mode ("test"; unset, tokens only).
	envPurchaseCardFill = "KIFF_PURCHASE_CARD_FILL"
	// envCheckoutV2Only refuses planque's v1 checkout blocks ("on"), once
	// planque signs every checkout as v2; unset, v1 and v2 are both read.
	envCheckoutV2Only = "KIFF_CHECKOUT_V2_ONLY"
	// envPurchaseTerms=on reads each buying grant's purchase rule as its
	// Card's own terms, so a purchase is drawn on the Card's ledger at its
	// case's most (mandate.Authorizer.ReadsPurchaseTerms); unset, the Card
	// decides as before.
	envPurchaseTerms = "KIFF_PURCHASE_TERMS"
	// The purchase receipt key, kid:base64url(seed), its own (never the
	// permit key's), and the published ones, kid:base64url(pub)[:revoked_at].
	envPurchaseReceiptKey       = "KIFF_PURCHASE_RECEIPT_KEY"
	envPurchaseReceiptPublished = "KIFF_PURCHASE_RECEIPT_PUBLISHED_KEYS"
	// envCardPaysTenants names the test accounts for which KIFF pays what a
	// Card decides by itself, and envCardPaysDay its own stop on that in a
	// day (purchase.ReadCardPays). Unset: for none. In the live phase the
	// API doesn't start with it.
	envCardPaysTenants = "KIFF_CARD_PAYS_TENANTS"
	envCardPaysDay     = "KIFF_CARD_PAYS_DAY"
	// envIssuingWebhookSecret is the issuer's signing secret for its live
	// authorization endpoint (set in its Issuing settings): it reads
	// issuing_authorization.request only. Unset, the webhook isn't served.
	// envIssuingEventsSecret is the secret of the endpoint the issuer's
	// other events go to (authorization created and updated, transactions):
	// it reads those only. Both endpoints point at the same route, and each
	// may list several secrets, comma-separated, for a rotation.
	envIssuingWebhookSecret = "KIFF_ISSUING_WEBHOOK_SECRET"
	// envPurchaseTenants narrows purchases to these accounts
	// (comma-separated): a test phase on one test account, never the
	// owner's real one. Every other account behaves as with purchases off.
	// "all" is every account, in the live phase only; unset or empty is
	// none, in either phase.
	envPurchaseTenants = "KIFF_PURCHASES_TENANTS"
	// envPurchaseAccounts are those accounts' issuing connected accounts
	// ("tenant=acct_…", comma-separated), recorded at start: KIFF answers an
	// authorization only from its tenant's own account. "tenant=platform" is
	// a test tenant whose cards are on the platform's own Issuing (events
	// with no account), in the test phase only: refused in the live phase.
	envPurchaseAccounts = "KIFF_PURCHASE_ACCOUNTS"
	// envPurchasesLive=on runs purchases in the issuer's live mode; unset is
	// the test phase, where every case is a test one and a live-mode issuer
	// event is refused.
	envPurchasesLive       = "KIFF_PURCHASES_LIVE"
	envIssuingEventsSecret = "KIFF_ISSUING_EVENTS_SECRET"
	// envStripeAPIVersion is the Stripe-Version the live authorization's
	// answers carry (Stripe requires one): purchase.DefaultStripeVersion
	// when unset.
	envStripeAPIVersion = "KIFF_STRIPE_API_VERSION"

	// Google Play Billing for the tafs Android app. Set up when the
	// package name and the service account are both set; otherwise its
	// routes answer that it isn't, and usage lists no Play products.
	//
	// envGooglePackageName is the app's package name on Google Play.
	envGooglePackageName = "KIFF_GOOGLE_PACKAGE_NAME"
	// envGoogleServiceAccount is the JSON key (raw, or base64 of it) of the
	// service account KIFF reads purchases and acknowledges Solo with,
	// invited in the Play Console. A secret: the deploy reads it from Secrets
	// Manager, by the name in GOOGLE_PLAY_SERVICE_ACCOUNT_SECRET.
	envGoogleServiceAccount = "KIFF_GOOGLE_SERVICE_ACCOUNT"
	// envGooglePushAudience and envGooglePushServiceAccount are the Pub/Sub
	// push subscription's OIDC audience and the service account it signs
	// its tokens as: a push carrying any other token is refused. Both are
	// needed for /webhooks/google.
	envGooglePushAudience       = "KIFF_GOOGLE_PUSH_AUDIENCE"
	envGooglePushServiceAccount = "KIFF_GOOGLE_PUSH_SERVICE_ACCOUNT"
	// envGoogleTestTenants is the comma-separated accounts, besides those
	// on the internal plan, whose licence testers' purchases count: the
	// Play review account's. Every other account's test purchases are
	// refused.
	envGoogleTestTenants = "KIFF_GOOGLE_TEST_TENANTS"

	// envReceiptMode selects the receipt pipeline operating mode.
	// Three values:
	//
	//   disabled — the pipeline is not constructed. The cloud
	//              executes actions and serves the runtime surface
	//              normally; receipts are not built or persisted.
	//              Backward-compatible with deploys that pre-date
	//              the receipt pipeline.
	//
	//   local    — receipts are built and signed in-process via
	//              LocalAttester. The on-chain anchor fields stay
	//              empty. No RPC dependency. Default when a
	//              receipt store is wired and the operator has
	//              not explicitly set the mode.
	//
	//   anchor   — local-mode behaviour plus on-chain anchoring
	//              against the configured KiffAnchor contract.
	//              Requires KIFF_ANCHOR_{PRIVATE_KEY,RPC_URL,CONTRACT}
	//              to be set; the binary fails-fast at startup
	//              when they are missing.
	envReceiptMode = "KIFF_RECEIPT_MODE"

	// envAnchorPrivateKey is the hex-encoded secp256k1 private key
	// the cloud's master service wallet uses for receipt
	// attestation. Required when envReceiptMode=anchor.
	envAnchorPrivateKey = "KIFF_ANCHOR_PRIVATE_KEY"
	envAnchorRPCURL     = "KIFF_ANCHOR_RPC_URL"
	envAnchorContract   = "KIFF_ANCHOR_CONTRACT"

	// Mainnet anchoring. When all three are set, a second
	// attester is built and paid (mainnet-entitled) tenants route to
	// it; free tenants stay on the Sepolia path above. The private
	// key is optional and falls back to KIFF_ANCHOR_PRIVATE_KEY when
	// unset (the anchoring design amendment recommends a separate real-value
	// mainnet wallet — set this to use one). Until these are set, a
	// mainnet-entitled tenant anchors on Sepolia (honest pending),
	// and the routing logs the gap.
	envAnchorRPCURLMainnet     = "KIFF_ANCHOR_RPC_URL_MAINNET"
	envAnchorContractMainnet   = "KIFF_ANCHOR_CONTRACT_MAINNET"
	envAnchorPrivateKeyMainnet = "KIFF_ANCHOR_PRIVATE_KEY_MAINNET"

	// envAnchorInterval is the cadence between anchor sweeps, parsed
	// as a Go duration ("30s", "5m"). Defaults to 30s; set to "0"
	// to disable the loop entirely (immediate inline reconcile
	// still runs).
	envAnchorInterval = "KIFF_ANCHOR_INTERVAL"

	// Anchor RPC hardening. The submit pacer + transient-retry
	// envelope applied to every on-chain attester. All optional; the
	// receipt package defaults (750ms spacing, 5 retries, 1s→30s
	// backoff) apply when unset, which is the right shape for a
	// single anchor loop against a public Base RPC endpoint.
	//
	//   - envAnchorSubmitInterval: minimum spacing between on-chain
	//     submits, a Go duration. "0" disables pacing.
	//   - envAnchorMaxRetries: how many times a transient submit
	//     failure (429, "underpriced", transport blip) is retried
	//     with exponential backoff before the receipt falls back to
	//     the next sweep.
	envAnchorSubmitInterval = "KIFF_ANCHOR_SUBMIT_INTERVAL"
	envAnchorMaxRetries     = "KIFF_ANCHOR_MAX_RETRIES"

	// envOpsSubjects is the comma-separated allow-list of Clerk
	// subjects permitted to reach the operator console's
	// cross-tenant /v1/ops/* endpoints. Empty disables the
	// surface entirely (NewOpsHandler returns nil). This is the v1
	// gate; the hardening path replaces it with a Clerk staff role or
	// a cloud_meta.operators table behind the same predicate.
	envOpsSubjects = "KIFF_OPS_SUBJECTS"
	// envOpsMoneySubjects is the shorter list of operators who may make money
	// writes in /ops (bonus credits, an account's rate), each approved with
	// their own account passkey. Empty: no one.
	envOpsMoneySubjects = "KIFF_OPS_MONEY_SUBJECTS"

	// The integration proofs (proofs). The runner's ingest, POST
	// /v1/ops/proofs, takes a GitHub Actions OIDC token only, for this
	// audience, repository (name, id and owner id), branch ref and
	// workflow_ref; any one missing leaves the ingest unmounted. KIFF_PROOF_TEST_TENANTS
	// (comma-separated) are the only tenants a run may name, the same ids
	// as planque's PLANQUE_MANAGED_TEST_TENANTS. KIFF_PROOF_GITHUB_TOKEN
	// (optional) raises the rate limit of the check that a run's runner
	// commit is on kiff/agents main; KIFF_PROOF_RUNNER_VERSIONS (optional,
	// comma-separated shas) confirms commits without GitHub instead.
	// KIFF_PROOF_RELEASE_ANYWAY=on lets an operator release a red app's
	// writes, each time with the owner's yes recorded; unset, no release.
	// KIFF_PROOF_STATE_TOKENS (comma-separated) are planque's service
	// tokens for GET /v1/ops/proofs/state; unset leaves it unmounted.
	// KIFF_PROOF_TEST_KEYS (comma-separated key fingerprints) are the proof
	// runner's test phone keys: their hold answers count only on the test
	// tenants, and they never make an override.
	envProofOIDCAudience   = "KIFF_PROOF_OIDC_AUDIENCE"
	envProofOIDCRepository = "KIFF_PROOF_OIDC_REPOSITORY"
	envProofOIDCRef        = "KIFF_PROOF_OIDC_REF"
	envProofOIDCWorkflow   = "KIFF_PROOF_OIDC_WORKFLOW"
	// GitHub's numeric ids of the repository and its owner, pinned with
	// the name: required with the four above.
	envProofOIDCRepositoryID = "KIFF_PROOF_OIDC_REPOSITORY_ID"
	envProofOIDCOwnerID      = "KIFF_PROOF_OIDC_OWNER_ID"
	envProofTestTenants      = "KIFF_PROOF_TEST_TENANTS"
	envProofGitHubToken      = "KIFF_PROOF_GITHUB_TOKEN"
	envProofRunnerVersions   = "KIFF_PROOF_RUNNER_VERSIONS"
	envProofReleaseAnyway    = "KIFF_PROOF_RELEASE_ANYWAY"
	envProofStateTokens      = "KIFF_PROOF_STATE_TOKENS"
	envProofTestKeys         = "KIFF_PROOF_TEST_KEYS"
	// envProofShortSessionTenants are the test tenants (each also in
	// KIFF_PROOF_TEST_TENANTS) whose test keys' sessions last two weeks:
	// a robot test user's, not the CI's phones.
	envProofShortSessionTenants = "KIFF_PROOF_SHORT_SESSION_TENANTS"

	// the execution-permits design execution permits. The signing key is "kid:base64url(seed)";
	// unset leaves permits off, and a decide request asking for one is
	// refused. Published keys ("kid:base64url(pub),…") are the next key
	// before it signs and a retired one until its permits have expired.
	envPermitSigningKey    = "KIFF_PERMIT_SIGNING_KEY"
	envPermitPublishedKeys = "KIFF_PERMIT_PUBLISHED_KEYS"
	envPermitIssuer        = "KIFF_PERMIT_ISSUER"   // default https://api.kiff.dev
	envPermitLifetime      = "KIFF_PERMIT_LIFETIME" // default 60s, at most 300s

	// An account deleted from the dashboard is halted, resumed on a restore,
	// and erased after its grace window at tafs cloud and planque too
	// (design/account-deletion.md). Each is the route its steps go to, the
	// step's name appended: tafs cloud's https://cloud.tafs.kiff.dev/v1/kiff-deletion,
	// planque's <base>/v1/accounts/{tenant}/kiff-deletion. Unset sends nothing.
	envDeletionTafsURL    = "KIFF_DELETION_TAFS_URL"
	envDeletionPlanqueURL = "KIFF_DELETION_PLANQUE_URL"

	// A halt that a person lifted by their signature is told to tafs cloud,
	// which holds a copy: the route the step
	// goes to, https://<tafs cloud's API host>/v1/kiff-halt. Unset tells nobody.
	envResumeTafsURL = "KIFF_RESUME_TAFS_URL"
	// envYesTafsURL is where KIFF says that a person approved a draft.
	envYesTafsURL = "KIFF_YES_TAFS_URL"

	// The keys the gateway's calls are verified with, "kid:base64url(pub),…"
	// (gatewaysig): the one it signs with, and during a rotation the next or
	// the last. Unset refuses every call in the gateway's domain.
	envGatewayVerifyKeys = "KIFF_GATEWAY_VERIFY_KEYS"

	// Test accounts kept small: every hour, what
	// each listed account finished with more than envPruneAfter ago is
	// deleted, and the account goes on (tenant.Prune). Comma-separated
	// tenant ids; empty prunes nothing. Never a customer's account.
	envPruneTenants = "KIFF_PRUNE_TENANTS"
	envPruneAfter   = "KIFF_PRUNE_AFTER" // default 48h, at least 24h

	// Customer email notifications via Resend. When
	// envResendAPIKey is set, suspend/unsuspend send a customer email;
	// unset → no-op notifier (control actions run identically). From /
	// reply-to are configurable; defaults are KIFF <hello@kiff.dev>, reply-to support@kiff.dev,
	// on the Resend-verified kiff.dev domain.
	envResendAPIKey  = "RESEND_API_KEY"
	envNotifyFrom    = "KIFF_NOTIFY_FROM"
	envNotifyReplyTo = "KIFF_NOTIFY_REPLY_TO"
)

// receiptMode names the receipt pipeline modes selected by
// envReceiptMode.
type receiptMode string

const (
	receiptModeDisabled receiptMode = "disabled"
	receiptModeLocal    receiptMode = "local"
	receiptModeAnchor   receiptMode = "anchor"
)

func main() {
	if err := run(); err != nil {
		// Slog isn't configured yet at this layer; print the
		// fatal cause to stderr and exit non-zero so process
		// supervisors notice.
		fmt.Fprintln(os.Stderr, "api:", err)
		os.Exit(1)
	}
}

func run() error {
	addr := flag.String("addr", envOr(envAddr, ":8080"), "HTTP listen address")
	flag.Parse()

	logger := newLogger(os.Getenv(envLogFormat))
	// Code that logs without a logger of its own (a 500's detail, handlers'
	// writeInternal) writes through the same one.
	slog.SetDefault(logger)

	if err := checkProductionPosture(os.Getenv); err != nil {
		return err
	}
	at, err := stack.Read(os.Getenv)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, closePool, err := openPool(ctx, os.Getenv(envDatabaseURL), logger)
	if err != nil {
		return err
	}
	defer closePool()

	// Dedicated pool for the proposal idempotency advisory lock.
	// It MUST be separate from the pool the limiter
	// and stores draw from: the lock is held across the
	// dedup+limit+evaluate critical section, and the limiter needs
	// its own connection during that window. Sharing one pool
	// deadlocks under a same-key retry storm (waiters park
	// connections blocked on pg_advisory_lock while the leader
	// can't get a connection for the limiter). These connections
	// only run advisory lock/unlock, so the pool is small.
	lockPool, closeLockPool, err := openLockPool(ctx, os.Getenv(envDatabaseURL))
	if err != nil {
		return err
	}
	defer closeLockPool()
	turns := turnPool{locks: lockPool}

	apiKeyStore, walletNonceStore, walletStore, err := buildStores(ctx, pool)
	if err != nil {
		return err
	}

	// Developer-session store (the CLI-auth design, Decision 3). Postgres-backed
	// in production so sessions survive restarts and are per-device
	// revocable; in-memory when there is no pool (local/dev/tests). The
	// schema is applied below alongside the other cloud_meta tables.
	devSessionStore := buildDeveloperSessionStore(pool)
	// The devices people approve with, beside their sessions.
	deviceStore := buildDeviceStore(pool)
	// Device sign-ins waiting for approval outlive a deploy (in Postgres).
	var waitingSignIns auth.WaitingSignIns
	if pool != nil {
		waitingSignIns = auth.NewPostgresWaitingSignIns(pool)
	}
	signedRequests := buildSignedRequests(pool)
	// A passkey computer's own credential (Windows Hello), registered by its
	// pairing and removed with the device.
	passkeys := buildPasskeyStore(pool)
	// The origins a passkey's registration or assertion may come from: kiff.dev's,
	// and each Android app's. A value that doesn't parse stops the start.
	androidApps, err := auth.ParseAndroidApps(os.Getenv(envAndroidApps))
	if err != nil {
		return err
	}
	passkeyRP := at.Passkeys(androidApps)
	// The approval windows (kiff/tafs#494): one fingerprint, then taps.
	windows := buildWindowStore(pool)
	approvalChecks := buildApprovalCheckStore(pool)

	receiptStore := buildReceiptStore(pool)

	subjectEnsurer, err := buildSubjectEnsurer(ctx, pool, logger)
	if err != nil {
		return err
	}

	// Tenant memberships. Postgres-backed in production, where
	// startup backfills an admin membership for every existing
	// subject→tenant row; in-memory otherwise, where each tenant's first
	// person becomes its founding admin.
	memberStore, err := buildMembershipStore(ctx, pool, logger)
	if err != nil {
		return err
	}

	resolver, fixtureSubjects, err := buildResolver(os.Getenv(envAuthProv), os.Getenv(envDemoTenant), os.Getenv(envStubSubs), subjectEnsurer)
	if err != nil {
		return err
	}

	provider, providerName, err := buildProvider(os.Getenv(envAuthProv), os.Getenv(envClerkSecret), resolver)
	if err != nil {
		return err
	}

	tenantRuntime, tenantStore, domainSource, executorRegistry, closeRuntime, err := buildTenantRuntime(ctx, pool, os.Getenv(envDatabaseURL), logger)
	if err != nil {
		return err
	}
	defer closeRuntime()

	// Studio draft store (the Studio MVP design MVP-2).
	// Postgres-backed when a pool is available; in-memory
	// otherwise (matches the rest of the binary's no-Postgres
	// smoke posture).
	var draftSource domain.DraftSource
	if pool != nil {
		if err := domain.ApplyTenantDomainDraftsSchema(ctx, pool); err != nil {
			return fmt.Errorf("apply tenant_domain_drafts: %w", err)
		}
		draftSource = domain.NewPostgresDraftSource(pool)
	} else {
		draftSource = domain.NewMemoryDraftSource()
	}

	// Control records store. Created on every domain activation;
	// powers GET /v1/me/controls and the controls dashboard page.
	var controlStore domain.ControlStore
	if pool != nil {
		if err := domain.ApplyTenantControlsSchema(ctx, pool); err != nil {
			return fmt.Errorf("apply tenant_controls: %w", err)
		}
		controlStore = domain.NewPostgresControlStore(pool)
	} else {
		controlStore = domain.NewMemoryControlStore()
	}
	logger.Info("control store wired", slog.Bool("postgres", pool != nil))

	// Support tickets store. Postgres-backed when a pool is
	// available; in-memory otherwise. Powers /v1/me/support/* (and the
	// operator triage surface in a follow-up).
	var supportStore support.Store
	if pool != nil {
		if err := support.ApplySchema(ctx, pool); err != nil {
			return fmt.Errorf("apply support_tickets: %w", err)
		}
		supportStore = support.NewPostgresStore(pool)
	} else {
		supportStore = support.NewMemoryStore()
	}
	logger.Info("support store wired", slog.Bool("postgres", pool != nil))

	// Mandate store. Bounds what a named subject may do
	// cumulatively; without a pool the in-memory store keeps local dev
	// and tests working, and a deployment that issues no mandates
	// behaves exactly as it did before.
	// Agent drafts: a new agent and its Cards, confirmed by an
	// owner, whose key the runtime claims once.
	var agentDrafts agentdrafts.Store = agentdrafts.NewMemoryStore()
	if pool != nil {
		if err := agentdrafts.ApplySchema(ctx, pool); err != nil {
			return fmt.Errorf("apply agent_drafts: %w", err)
		}
		agentDrafts = agentdrafts.NewPostgresStore(pool)
	}
	// The owner's halts.
	var haltStore halts.Store = halts.NewMemoryStore()
	if pool != nil {
		if err := halts.ApplySchema(ctx, pool); err != nil {
			return fmt.Errorf("apply halts: %w", err)
		}
		haltStore = halts.NewPostgresStore(pool)
	}
	// The new tafs that wait for their person's Start.
	startStore := starts.Checked(starts.NewMemoryStore(), agentDrafts)
	if pool != nil {
		if err := starts.ApplySchema(ctx, pool); err != nil {
			return fmt.Errorf("apply agent_starts: %w", err)
		}
		startStore = starts.NewPostgresStore(pool, agentDrafts)
	}
	// The computers' asks to their phones (design/add-this-mac.md).
	var askStore asks.Store = asks.NewMemoryStore()
	if pool != nil {
		if err := asks.ApplySchema(ctx, pool); err != nil {
			return fmt.Errorf("apply asks: %w", err)
		}
		askStore = asks.NewPostgresStore(pool)
	}
	// The payments their owners reported, which halt their tafs.
	var payReports payreports.Store = payreports.NewMemoryStore()
	if pool != nil {
		if err := payreports.ApplySchema(ctx, pool); err != nil {
			return fmt.Errorf("apply payment reports: %w", err)
		}
		payReports = payreports.NewPostgresStore(pool)
	}
	// Purchases' schema, when purchases are on, applied here with every other
	// store's: a failure fails the boot, so a bad migration stops the rollout at
	// its health check instead of serving live cards half wired. newRouter
	// wires purchases only once it's applied.
	if err := checkCoachURL(os.Getenv); err != nil {
		return err
	}
	if _, err := cardPays(os.Getenv); err != nil {
		return fmt.Errorf("%s: %w", envCardPaysTenants, err)
	}
	purchaseSchema, err := applyPurchaseSchema(ctx, pool, os.Getenv, purchase.ApplySchema)
	if err != nil {
		return err
	}
	var mandateStore mandate.Store
	if pool != nil {
		if err := mandate.ApplySchema(ctx, pool); err != nil {
			return fmt.Errorf("apply mandates: %w", err)
		}
		mandateStore = mandate.NewPostgresStore(pool)
		// Built in the background, without blocking writes or the start.
		go func() {
			start := time.Now()
			logger.Info("warning index: building")
			waiting := func() { logger.Info("warning index: another instance is building it; checking again in a minute") }
			if err := mandate.BuildWarningIndexesWhenFree(ctx, pool, time.Minute, waiting); err != nil {
				logger.Error("warning index: build failed", slog.String("err", err.Error()))
				return
			}
			logger.Info("warning index: ready", slog.Duration("took", time.Since(start)))
		}()
	} else {
		mandateStore = mandate.NewMemoryStore()
	}
	logger.Info("mandate store wired", slog.Bool("postgres", pool != nil))
	// What each call is about, in the taf's words, beside its decision.
	var callAbout callabout.Store = callabout.NewMemory()
	if pool != nil {
		if err := callabout.ApplySchema(ctx, pool); err != nil {
			return fmt.Errorf("apply call_about: %w", err)
		}
		callAbout = callabout.NewPostgres(pool)
	}
	// "Your step": steps a taf hands to its owner to finish.
	var handoffs handoff.Store = handoff.NewMemory()
	if pool != nil {
		if err := handoff.ApplySchema(ctx, pool); err != nil {
			return fmt.Errorf("apply handoffs: %w", err)
		}
		handoffs = handoff.NewPostgres(pool)
	}
	// A draft whose confirmation or discard was interrupted can't be
	// claimed; the sweep revokes its Cards and settles it.
	go handlers.SweepAgentDrafts(ctx, agentDrafts, mandateStore, time.Minute, logger)

	permitTargets, permitIssuer, err := buildPermits(ctx, pool, logger)
	if err != nil {
		return err
	}
	gatewayKeys, err := gatewaysig.ParsePublicKeys(os.Getenv(envGatewayVerifyKeys))
	if err != nil {
		return fmt.Errorf("%s: %w", envGatewayVerifyKeys, err)
	}
	if len(gatewayKeys) == 0 {
		logger.Warn("gateway calls refused", slog.String("reason", envGatewayVerifyKeys+" unset"))
	}
	if err := startPrune(ctx, pool, turns, logger); err != nil {
		return err
	}
	kicks := newDeletionKicks()
	startSweepExpired(ctx, pool, turns, deletionReceivers(permitIssuer, logger), kicks, logger)
	resumes := startTellResumes(ctx, turns, haltStore, permitIssuer, logger)
	tellApproved := startTellApproved(ctx, turns, agentDrafts, permitIssuer, logger)

	// Agent records. Same pattern: Postgres when there is a
	// pool, in memory otherwise.
	var agentStore agents.Store
	if pool != nil {
		if err := agents.ApplySchema(ctx, pool); err != nil {
			return fmt.Errorf("apply agents: %w", err)
		}
		agentStore = agents.NewPostgresStore(pool)
	} else {
		agentStore = agents.NewMemoryStore()
	}

	// Groups, and who may use each agent. After the memberships
	// and agents schemas: the first apply backfills an "Everyone" group
	// from them.
	var accessStore access.Store
	if pool != nil {
		if err := access.ApplySchema(ctx, pool); err != nil {
			return fmt.Errorf("apply access: %w", err)
		}
		// Once: grants left on archived agents go, each in the trail. The count
		// is logged, no ids; a failure leaves them, as they give no one use.
		if n, err := access.ClearArchivedGrants(ctx, pool); err != nil {
			logger.Error("access: clearing archived agents' grants failed", slog.String("err", err.Error()))
		} else if n > 0 {
			logger.Info("access: cleared grants left on archived agents", slog.Int("removed", n))
		}
		accessStore = access.NewPostgresStore(pool)
	} else {
		accessStore = access.NewMemoryStore()
	}

	// The two meters: each gateway call, once it has
	// ended, classified into cloud_meta.billable_calls. Postgres only: the
	// gateway's record is there.
	var meterStore *meter.Postgres
	if pool != nil {
		if err := meter.ApplySchema(ctx, pool); err != nil {
			return fmt.Errorf("apply meter: %w", err)
		}
		meterStore = meter.NewPostgres(pool)
		go meter.Run(ctx, meterStore, meterSyncEvery, logger)
		// A voice call whose relay or tafs cloud went away is settled at
		// what its checks showed (meter.VoiceHold.SweptSeconds).
		go handlers.SweepVoiceHolds(ctx, meterStore, 30*time.Second, logger)
		// A browser session that planque never closed is settled at its
		// whole bound (meter.BrowserHold.Abandoned).
		go handlers.SweepBrowserHolds(ctx, meterStore, 30*time.Second, logger)
		// A phone line's hold is charged when its claim went through at the
		// relay, released when it didn't, and released at its bound when
		// nothing says (the phone door's §0b condition 7).
		go (&handlers.PhoneHoldWatch{Holds: meterStore, Outcomes: tooloutcome.NewPostgres(pool), Logger: logger}).Run(ctx, 30*time.Second)
	}

	// Task packs: the one-time top-ups of tafs tasks, their ledger and the
	// members' requests for them. The pack table is config (KIFF_TASK_PACKS,
	// else the one built in); a broken table stops the API.
	packCatalog, err := packs.LoadCatalog()
	if err != nil {
		return err
	}
	var (
		packLedger   packs.Ledger
		packRequests packs.Requests
		// creditLedger is the packs of credits; runSettler takes Solo's
		// runs from its balance (Postgres only: runs are kept there).
		creditLedger packs.CreditLedger
		runSettler   billing.RunSettler
	)
	if pool != nil {
		if err := packs.ApplySchema(ctx, pool); err != nil {
			return err
		}
		pg := packs.NewPostgres(pool)
		packLedger, packRequests, creditLedger, runSettler = pg, pg, pg, pg
	} else {
		mem := packs.NewMemory()
		packLedger, packRequests, creditLedger = mem, mem, mem
	}
	// The tafs app's Apple purchases: each account's appAccountToken.
	var appleAccounts appstore.Accounts = appstore.NewMemoryAccounts()
	if pool != nil {
		if err := appstore.ApplySchema(ctx, pool); err != nil {
			return err
		}
		appleAccounts = appstore.NewPostgresAccounts(pool)
	}
	// The Android app's Google Play purchases, by purchase token.
	var googlePurchases playstore.Purchases = playstore.NewMemoryPurchases()
	if pool != nil {
		if err := playstore.ApplySchema(ctx, pool); err != nil {
			return err
		}
		googlePurchases = playstore.NewPostgresPurchases(pool)
	}

	// Durable fleet work is available only with Postgres. Capture is installed
	// before serving traffic; new tenant provisioning installs the same extension.
	var attentionStore *attention.Store
	if pool != nil {
		attentionStore = attention.NewStore(tenant.NewSchemaPool(pool))
		ids, err := (tenantActiveLister{tenantStore}).ListActiveIDs(ctx)
		if err != nil {
			return fmt.Errorf("list attention tenants: %w", err)
		}
		for _, id := range ids {
			if err := attentionStore.Migrate(ctx, id); err != nil {
				return fmt.Errorf("migrate attention %s: %w", id, err)
			}
		}
		workerCtx, cancelWorkers := context.WithCancel(ctx)
		workersDone := make(chan struct{})
		go func() {
			defer close(workersDone)
			attention.Run(workerCtx, attentionStore, (tenantActiveLister{tenantStore}).ListActiveIDs, 4, time.Second, logger)
		}()
		defer func() { cancelWorkers(); <-workersDone }()
	}

	// Outbound alert targets store. Postgres-backed when a
	// pool is available; in-memory otherwise. Powers the
	// /v1/me/alert-targets surface and the decide-path dispatcher.
	var alertStore alert.Store
	var alertDeliveries alert.DeliveryStore
	var alertRetries alert.RetryStore
	if pool != nil {
		if err := alert.ApplySchema(ctx, pool); err != nil {
			return fmt.Errorf("apply alert_targets: %w", err)
		}
		if err := alert.ApplyDeliveriesSchema(ctx, pool); err != nil {
			return fmt.Errorf("apply alert_deliveries: %w", err)
		}
		pgAlerts := alert.NewPostgresStore(pool)
		// Targets an earlier app registered take what phones take now: a
		// member's request for more tasks, and its answer; a
		// connection a vendor signed out.
		if n, err := pgAlerts.AddPhoneOutcomes(ctx, parseOperatorSubjects(os.Getenv(envPhoneAlertURLs)),
			alert.PhoneOutcomesAdded); err != nil {
			logger.Warn("alert targets: adding the phone outcomes failed", slog.String("err", err.Error()))
		} else if n > 0 {
			logger.Info("alert targets: phone outcomes added", slog.Int64("targets", n))
		}
		alertStore = pgAlerts
		alertDeliveries = alert.NewPostgresDeliveryStore(pool)
		alertRetries = alert.NewPostgresRetryStore(pool)
	} else {
		alertStore = alert.NewMemoryStore()
		alertDeliveries = alert.NewMemoryDeliveryStore()
		alertRetries = alert.NewMemoryRetryStore(alertStore)
	}
	// Dispatcher fans out consequential decisions to a tenant's
	// webhooks, best-effort and off the request path. The base URL
	// absolutizes the approval review link in the payload. The HTTP
	// sink dials through an SSRF guard; allowPrivate is the
	// env-gated dev escape hatch for local webhooks. The delivery
	// store persists each attempt (delivered/failed/blocked) against
	// the triggering decision.
	allowPrivateWebhooks := os.Getenv(envAllowPrivateWebhooks) == "true"
	// An ask's computer says whether a phone was told of it, as the app
	// backend answers.
	told := func(ctx context.Context, tenantID, ask string, told bool) {
		if err := askStore.SetTold(ctx, ask, tenantID, told); err != nil {
			logger.WarnContext(ctx, "asks: whether a phone was told wasn't kept", slog.String("err", err.Error()))
		}
	}
	alertDispatcher := alert.NewDispatcher(alertStore, alert.NewHTTPSink(allowPrivateWebhooks).WithTold(told),
		alert.WithLogger(logger),
		alert.WithBaseURL(os.Getenv(envAppBaseURL)),
		alert.WithDeliveryStore(alertDeliveries),
		alert.WithRetries(alertRetries),
	)
	// An ask that went on to another phone is told as over to the person's
	// others, however it ends.
	askStore = asks.Telling(askStore, handlers.PassedEnded(alertDispatcher, func() time.Time { return time.Now().UTC() }))
	// Failed deliveries are sent again on a backoff for about a day; a
	// target that keeps failing is switched off.
	retrier := &alert.Retrier{Targets: alertStore, Retries: alertRetries, Deliveries: alertDeliveries,
		Sink: alert.NewHTTPSink(allowPrivateWebhooks).WithTold(told), Logger: logger}
	retryCtx, stopRetries := context.WithCancel(ctx)
	retriesDone := make(chan struct{})
	go func() { defer close(retriesDone); retrier.Run(retryCtx) }()
	// Held calls nobody answered are recorded as they expire, and their
	// alert targets told.
	if expirer, ok := mandateStore.(mandate.HoldExpirer); ok {
		go handlers.SweepExpiredHolds(ctx, expirer, alertDispatcher, time.Minute, logger)
	}
	// A session a device signed in that has ended, however it ended, is
	// told to the account's app backend, so its phone stops getting alerts.
	if ends, ok := devSessionStore.(auth.SessionEnds); ok && alertDispatcher != nil {
		run := func(f func(context.Context)) { f(ctx) }
		if pool != nil {
			run = func(f func(context.Context)) { onceAcross(ctx, turns, "kiff.session-ends", logger, f) }
		}
		go handlers.SweepSessionEnds(ctx, ends, alertDispatcher, time.Minute, run, logger)
	}
	// Somebody who came into an account that already had somebody is told to
	// its app backend, which stops using what one person wrote for themselves.
	if joins, ok := memberStore.(membership.Joins); ok && alertDispatcher != nil {
		run := func(f func(context.Context)) { f(ctx) }
		if pool != nil {
			run = func(f func(context.Context)) { onceAcross(ctx, turns, "kiff.member-joins", logger, f) }
		}
		go handlers.SweepMemberJoins(ctx, joins, alertDispatcher, time.Minute, run, logger)
	}
	// Hand-offs nobody answered close as no_answer, their runtime is told,
	// and every hand-off gets its receipts.
	handoffSweeper := &handoff.Sweeper{Store: handoffs, Receipts: receiptStore, Alerts: alertDispatcher, Logger: logger}
	go handoffSweeper.Run(ctx, time.Minute)
	defer func() { stopRetries(); <-retriesDone }()
	logger.Info("alert dispatcher wired",
		slog.Bool("postgres", pool != nil),
		slog.Bool("allow_private_webhooks", allowPrivateWebhooks),
	)

	// Billing webhook sync. The Stripe webhook maps verified
	// subscription/checkout events to tenant plan state. Postgres-
	// backed when a pool is wired (idempotency ledger + customer
	// correlation survive restarts), in-memory otherwise. The route
	// is mounted only when a signing secret is configured.
	var billingStore billing.Store
	var billingLedger billing.UsageLedger
	if pool != nil {
		if err := billing.ApplySchema(ctx, pool); err != nil {
			return fmt.Errorf("apply billing schema: %w", err)
		}
		pgBilling := billing.NewPostgresStore(pool)
		billingStore = pgBilling
		billingLedger = pgBilling // *PostgresStore also implements UsageLedger
	} else {
		billingStore = billing.NewMemoryStore()
		billingLedger = billing.NewMemoryUsageLedger()
	}
	stripeWebhookSecret := os.Getenv(envStripeWebhookSecret)
	// The v1 offer's Stripe: checkout, the plan from each
	// subscription as Stripe has it now, overage and Team's seats. Nil
	// without the secret key.
	stripeClient := billing.NewStripe(os.Getenv(envStripeSecretKey))
	var billingProcessor *billing.Processor
	// The prices kiff.dev sells Solo and the packs at, pinned once at boot: nil without Stripe, so nothing is sold
	// on the web.
	var soloPrices billing.TierPrices
	var packPrices billing.PackPrices
	// What each pinned price costs a buyer, read with it: the price GET /v1/offering shows on the web is the one charged.
	webAmounts := billing.Amounts{}
	var appleHandler *handlers.AppleHandler
	var googleBilling *playstore.Billing
	var googlePush *playstore.PushVerifier
	if tenantStore != nil {
		billingProcessor = billing.NewProcessor(billingStore, tenantStore, logger).WithPacks(packLedger, packCatalog).
			WithCredits(creditLedger).WithRequestAlerts(packRequests, alertDispatcher)
		if stripeClient != nil {
			billingProcessor.WithSubscriptions(stripeClient).WithCharges(stripeClient).WithCancels(stripeClient)
			// Solo's, Solo Plus's and Solo Max's prices, pinned once: Solo at a tier is granted on the web only for
			// these IDs, never for whatever price a lookup key is moved to. A price change is a restart.
			resolveCtx, cancelResolve := context.WithTimeout(context.Background(), 15*time.Second)
			tierPrices, tierAmounts, rerr := stripeClient.ResolveTierPrices(resolveCtx)
			if rerr != nil {
				logger.Warn("billing: a solo price isn't in stripe as KIFF sells it; that tier isn't sold or granted on the web", slog.String("err", rerr.Error()))
			}
			// The packs' prices, the same way, each checked against the pack table's amount and currency.
			webPacks, packAmounts, perr := stripeClient.ResolvePackPrices(resolveCtx, packCatalog.CreditPacks())
			cancelResolve()
			if perr != nil {
				logger.Warn("billing: a pack's price isn't in stripe as the pack table says; that pack isn't sold or granted on the web", slog.String("err", perr.Error()))
			}
			logger.Info("billing: web prices pinned", slog.Int("solo", len(tierPrices)), slog.Int("packs", len(webPacks)))
			billingProcessor.WithTierPrices(tierPrices).WithPackPrices(webPacks, stripeClient)
			// A pack sold at an account's rate is granted only at that rate.
			if pool != nil {
				billingProcessor.WithDiscounts(&billing.PostgresDiscounts{Pool: pool})
			}
			soloPrices, packPrices = tierPrices, webPacks
			maps.Copy(webAmounts, tierAmounts)
			maps.Copy(webAmounts, packAmounts)
		}
		// Only the deployment's Stripe mode, from its key: a test-mode event never grants on production. A key
		// whose mode can't be told grants and takes back no tier.
		if key := strings.TrimSpace(os.Getenv(envStripeSecretKey)); key != "" {
			if live, ok := stripeLivemode(key); ok {
				billingProcessor.WithLivemode(live)
			} else {
				logger.Error("billing: the stripe key's mode can't be told; no solo tier is granted or taken back")
				billingProcessor.WithModeUnknown()
			}
		}
		// Apple's signed payloads, verified against the pinned Apple root;
		// notifications are idempotent in the same ledger as Stripe's events.
		bundleID := strings.TrimSpace(os.Getenv(envAppleBundleID))
		if bundleID == "" {
			bundleID = "bot.tafs.app"
		}
		environments := strings.Split(os.Getenv(envAppleEnvironments), ",")
		if strings.TrimSpace(os.Getenv(envAppleEnvironments)) == "" {
			environments = []string{"Production", "Sandbox"}
		}
		verifier, err := appstore.NewVerifier(bundleID, environments)
		if err != nil {
			return err
		}
		// The store test grants: one table and one day's cap for both stores, each store on by its own switch.
		deps := storeDeps{tenants: tenantStore, accounts: appleAccounts, ledger: packLedger, credits: creditLedger, catalog: packCatalog,
			seen: billingStore, requests: packRequests, alerts: alertDispatcher, testGrants: &appstore.MemoryTestGrants{}, logger: logger}
		if pool != nil {
			deps.testGrants, deps.testAlerts = appstore.NewPostgresTestGrants(pool), operatoralerts.NewPostgresStore(pool)
			// Solo Plus and Solo Max are sold only while the solo_tiers switch is on; it starts off, and a switches
			// table that can't be read reads off.
			tiers := &switches.Reader{Store: switches.PostgresStore{Pool: pool}}
			deps.tiersOn = func(ctx context.Context) bool { return tiers.On(ctx, switches.SoloTiers) }
		}
		// Solo Plus and Solo Max bought on kiff.dev: granted on the same switch.
		billingProcessor.WithTiers(deps.tiersOn)
		appleProcessor := storeProcessor(appstore.AppStore(packCatalog), envAppleSandboxTenants, envAppleSandboxAny, deps)
		appleHandler = handlers.NewAppleHandler(verifier, appleProcessor, logger)

		// Google Play: each purchase token read back from the Play API with
		// KIFF's service account, applied with the same rules as Apple's.
		googleBilling, googlePush, err = buildGooglePlay(googlePurchases, deps)
		if err != nil {
			return err
		}
	}
	logger.Info("billing webhook wired",
		slog.Bool("postgres", pool != nil),
		slog.Bool("secret_configured", stripeWebhookSecret != ""),
	)

	// Billing Customer Portal. Mints Stripe-hosted portal
	// sessions (card update / invoices / cancel) on the authenticated
	// /v1/me/billing-portal endpoint. Needs the Stripe secret key,
	// which stays api-side; nil when unset leaves the route unmounted.
	stripePortalClient := billing.NewPortalClient(os.Getenv(envStripeSecretKey))
	logger.Info("billing portal wired",
		slog.Bool("secret_key_configured", stripePortalClient != nil),
	)

	// Overage: each counted action past what the period
	// includes is one meter event on its overage price, which needs Stripe.
	// Each run that used credits is settled: on Solo, from the included
	// credits, then the packs, which doesn't. Team's seats follow its admins
	// and editors, through Stripe.
	// The governed-operation reporter is retired with the unit it
	// billed.
	if meterStore != nil && tenantStore != nil {
		var actions, credits billing.OverageSender
		if stripeClient != nil {
			actions = billing.NewMeterEventClient(os.Getenv(envStripeSecretKey), billing.MeterEventAction)
			// Company's credits past the included ones, on the credit
			// overage price.
			credits = billing.NewMeterEventClient(os.Getenv(envStripeSecretKey), billing.MeterEventCredit)
		}
		reporter := billing.NewOverageReporter(meterStore, tenantStore, actions, logger).WithRuns(meterStore, runSettler).WithCredits(credits)
		if alertDispatcher != nil {
			reporter.WithWarnings(billing.NewCreditWarnings(tenantStore, meterStore, creditLedger, alertDispatcher))
		}
		go reporter.Run(ctx, overageEvery)
		if stripeClient != nil && memberStore != nil {
			go billing.NewSeatsReconciler(tenantStore, memberStore, stripeClient, logger).Run(ctx, seatsEvery)
		}
	}
	logger.Info("billing overage and seats wired", slog.Bool("enabled", stripeClient != nil && meterStore != nil))

	// Usage aggregator. Postgres-backed in production; in-memory
	// fallback when no pool is wired so the routing tree stays
	// usable in tests / dev. The aggregator is started here and
	// stopped at shutdown so cloud counters (proposal outcomes,
	// framework runtime counters) flush periodically into
	// cloud_meta.tenant_usage. Same pool is shared.
	usageStore, closeUsage, err := buildUsageStore(ctx, pool, logger)
	if err != nil {
		return err
	}
	defer closeUsage()
	usageAgg := usage.NewAggregator(usageStore, usage.Options{Interval: 30 * time.Second})
	usageAgg.Start(ctx)
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := usageAgg.Stop(shutdown); err != nil {
			logger.WarnContext(shutdown, "usage aggregator stop", slog.String("err", err.Error()))
		}
	}()
	logger.Info("usage aggregator started", slog.Bool("postgres", pool != nil))

	// Plan-limit enforcement. Reads the per-tenant plan
	// from tenant.Metadata via the tenant store and the
	// current-period proposal count from the usage store. The
	// aggregator is used as the flusher so the limiter sees
	// every increment up to the request instant — without that,
	// a 30-second flush window would let the same tenant exceed
	// the limit by tens of requests.
	planResolver := tenant.NewPlanResolver(tenantStore)
	limiter, err := usage.NewProposalLimiter(usageStore, planResolver,
		usage.WithLimiterFlusher(usageAgg),
	)
	if err != nil {
		return fmt.Errorf("plan limiter: %w", err)
	}
	logger.Info("proposal limiter wired (free_dev = 1000/mo, builder = 50000, agency = 250000)")

	guardStore, err := buildGuardStore(ctx, pool, logger)
	if err != nil {
		return err
	}

	// In stub mode, the resolver pins every fixture subject to the
	// demo tenant id. Seed a corresponding row in the tenant store
	// so /v1/me (which looks the tenant up) returns 200 instead of
	// 401 with "tenant not found". Postgres-backed deploys skip
	// this; the lazy resolver auto-provisions tenants per subject.
	if pool == nil && len(fixtureSubjects) > 0 {
		seedID := strings.ToLower(strings.TrimSpace(os.Getenv(envDemoTenant)))
		// The tenant store rejects non-ULID ids. If the operator
		// supplied a non-ULID demo tenant id (or the default
		// "demo-tenant" was inferred), mint a fresh ULID and
		// re-stamp every fixture subject onto it so the resolver
		// stays in sync.
		if seedID == "" || !isULID(seedID) {
			seedID = tenant.NewID()
			if mr, ok := resolver.(*auth.MapResolver); ok {
				for _, sub := range fixtureSubjects {
					existing, _, _ := mr.Resolve(ctx, auth.Identity{Subject: sub, Method: auth.MethodSession})
					mr.Set(sub, existing, seedID)
				}
			}
		}
		if _, err := tenantStore.Get(ctx, seedID); err != nil {
			if err := tenantStore.Create(ctx, tenant.Tenant{
				ID:          seedID,
				Slug:        "demo",
				DisplayName: "Demo tenant (stub mode)",
				Status:      tenant.StatusActive,
			}); err != nil {
				logger.Warn("seed demo tenant: failed; /v1/me will return 401",
					slog.String("err", err.Error()))
			} else {
				logger.Info("seeded demo tenant for stub mode",
					slog.String("tenant_id", seedID))
			}
		}
	}

	// Decision-reconcile watermark: Postgres-backed when a pool is
	// available; nil otherwise (in-memory deploys keep the full-scan path).
	var decisionCursor receipt.DecisionCursor
	if pool != nil && receiptStore != nil {
		if err := receipt.ApplyDecisionCursorSchema(ctx, pool); err != nil {
			return fmt.Errorf("apply decision cursor schema: %w", err)
		}
		decisionCursor = receipt.NewPostgresDecisionCursor(pool)
	}

	// Settled receipts: how each held call ended, from its Card
	// exception, who answered and what the tool reported.
	var settledTools tooloutcome.Reader
	if pool != nil {
		settledTools = tooloutcome.NewPostgres(pool)
	}
	var settlements receipt.PipelineOption
	if mandateStore != nil {
		src := settle.Source{Exceptions: mandateStore, Tools: settledTools}
		if memberStore != nil {
			src.Answers = memberStore
		}
		settlements = receipt.WithSettlements(src)
	}
	// The answerer by email on settled receipts, as Needs you names them.
	var answererEmails receipt.PipelineOption
	if pool != nil {
		answererEmails = receipt.WithAnswererEmails(owneremail.NewClerkEmailLookup())
	}
	pipeline, attesterMode, closePipeline, err := buildReceiptPipeline(ctx, receiptStore, tenantStore, decisionCursor, logger, settlements, answererEmails)
	if err != nil {
		return err
	}
	defer closePipeline()

	var postExecuteHook handlers.PostExecuteHook
	var blockedExecuteHook handlers.BlockedExecuteHook
	if pipeline != nil {
		postExecuteHook = func(hookCtx context.Context, tenantID string, rt *kiffruntime.Runtime) {
			built, rerr := pipeline.ReconcileTenant(hookCtx, tenantID, rt)
			if rerr != nil {
				logger.WarnContext(hookCtx, "receipt: post-execute reconcile failed",
					slog.String("tenant", tenantID),
					slog.String("err", rerr.Error()),
				)
				return
			}
			if built > 0 {
				logger.DebugContext(hookCtx, "receipt: post-execute reconcile",
					slog.String("tenant", tenantID),
					slog.Int("built", built),
				)
			}
		}
		blockedExecuteHook = func(hookCtx context.Context, tenantID string, rt *kiffruntime.Runtime) {
			built, rerr := pipeline.ReconcileBlockedStateNotAllowed(hookCtx, tenantID, rt)
			if rerr != nil {
				logger.WarnContext(hookCtx, "receipt: blocked-execute reconcile failed",
					slog.String("tenant", tenantID),
					slog.String("err", rerr.Error()),
				)
				return
			}
			if built > 0 {
				logger.DebugContext(hookCtx, "receipt: blocked-execute reconcile",
					slog.String("tenant", tenantID),
					slog.Int("built", built),
				)
			}
		}
	}

	// Anchor sweep loop. Disabled when the pipeline is unavailable
	// (no receipt store) or when the operator sets the interval to
	// zero. Postgres-backed deployments wire the loop against the
	// tenant store; in-memory deployments skip it (the only audit
	// available is the integration test's, which doesn't outlive
	// the test).
	// Ended sign-in connections are deleted 30 days after they end, with
	// their tokens and codes. The tables exist whenever there is a
	// pool (openPool applies the OAuth schema).
	if pool != nil {
		go oauth.RunRetention(ctx, oauth.NewStore(pool), logger, 6*time.Hour, nil)
	}
	if pipeline != nil && pool != nil {
		interval := parseAnchorInterval(os.Getenv(envAnchorInterval), 30*time.Second)
		if interval > 0 {
			lister := tenantActiveLister{store: tenant.NewPostgresStore(pool)}
			go pipeline.RunAnchorLoop(ctx, lister, tenantRuntime, interval)
			logger.Info("receipt anchor loop started",
				slog.String("attester", attesterMode),
				slog.Duration("interval", interval),
			)
		} else {
			logger.Info("receipt anchor loop disabled by KIFF_ANCHOR_INTERVAL=0")
		}
	}

	// GET /v1/proposals reader. Reads kiff_t_<id>.kiff_audit
	// through tenant.SchemaPool (search_path-pinned per checkout)
	// and enriches each row with the matching cloud_meta.receipts
	// row when one exists. Wired only when both a Postgres pool
	// and a receipt store are available — the in-memory smoke
	// path leaves it nil and the handler returns 503 on the route,
	// which is correct for a config that has no per-tenant pool to
	// read from.
	var decisionsReader proposals.Reader
	if pool != nil && receiptStore != nil {
		decisionsReader = proposals.NewPostgresReader(tenant.NewSchemaPool(pool), receiptStore)
	}

	// Posture-change history reader. Reads posture_changed
	// records from kiff_t_<id>.kiff_audit through the same
	// search_path-pinned SchemaPool. Wired when a Postgres pool is
	// available; nil leaves the control header's posture block omitted
	// ("not yet recorded"), preserving the contract.
	var approvalReader handlers.TenantApprovalLister
	var approvalDomains handlers.ApprovalDomainResolver
	var postureReader posture.Reader
	if pool != nil {
		postureReader = posture.NewPostgresReader(tenant.NewSchemaPool(pool))
		tenantApprovals := approvals.NewTenantReader(tenant.NewSchemaPool(pool))
		approvalReader = tenantApprovals
		approvalDomains = tenantApprovals
	}

	// Operator audit store. Append-only record of mutating
	// operator actions; required for the /v1/ops suspend/unsuspend +
	// audit-log routes. Postgres-only — the in-memory smoke path
	// leaves it nil, which leaves the mutation routes unmounted.
	var operatorAudit operatoraudit.Store
	if pool != nil {
		if err := operatoraudit.ApplySchema(ctx, pool); err != nil {
			return fmt.Errorf("apply operator_audit schema: %w", err)
		}
		operatorAudit = operatoraudit.NewPostgresStore(pool)
		logger.Info("operator audit store: Postgres-backed (cloud_meta.operator_audit)")
	}

	// Operator alert queue. Postgres-only; nil
	// leaves the /v1/ops/alerts routes unmounted.
	var operatorAlerts operatoralerts.Store
	if pool != nil {
		if err := operatoralerts.ApplySchema(ctx, pool); err != nil {
			return fmt.Errorf("apply operator_alerts schema: %w", err)
		}
		operatorAlerts = operatoralerts.NewPostgresStore(pool)
		logger.Info("operator alert queue: Postgres-backed (cloud_meta.operator_alerts)")
	}

	// The integration proofs' runs and overrides (proofs): Postgres when
	// there's a pool, else in memory.
	var proofStore proofs.Store = proofs.NewMemoryStore()
	if pool != nil {
		if err := proofs.ApplySchema(ctx, pool); err != nil {
			return fmt.Errorf("apply proofs schema: %w", err)
		}
		proofStore = proofs.NewPostgresStore(pool)
	}
	// One reader of every app's and entry's state, cached a minute; past
	// 24 h unreadable it says unknown and logs, at most hourly.
	proofReader := proofs.NewReader(proofStore, func(lastGood time.Time) {
		logger.Error("proofs: states unreadable for over 24 h; every app and entry reads unknown",
			slog.Time("last_good", lastGood))
	})
	proofTestKeys, badKeys := proofs.ParseTestKeys(splitList(os.Getenv(envProofTestKeys)))
	if len(badKeys) > 0 {
		logger.Warn("proofs: unreadable entries in "+envProofTestKeys+" ignored", slog.Int("count", len(badKeys)))
	}
	// The test tenants must be KIFF's own accounts (plan internal) holding
	// only proof test keys: any other id keeps the ingest unmounted and the
	// test keys refused there.
	// A test tenant that's also pruned (KIFF_PRUNE_TENANTS) is refused.
	proofTenants := withoutPruned(vetProofTestTenants(ctx, proofTenantStores{tenants: tenantStore, devices: deviceStore, passkeys: passkeys, sessions: devSessionStore},
		proofTestKeys, splitList(os.Getenv(envProofTestTenants)), logger), splitCSV(os.Getenv(envPruneTenants)), logger)
	// A test tenant holds only test keys: no device or passkey that isn't one
	// joins it, by any path (409 test_tenant_key), so it never stops being a
	// test account. Every handler takes the stores from here on.
	testTenantGuard := proofTestTenantGuard(tenantStore, proofTestKeys, splitList(os.Getenv(envProofTestTenants)))
	deviceStore = auth.GuardDevices(deviceStore, testTenantGuard)
	passkeys = auth.GuardPasskeys(passkeys, testTenantGuard)
	devSessionStore = auth.GuardSessions(devSessionStore, testTenantGuard)

	// Customer email notifications. The owner-email resolver
	// maps tenant → owner subject (Postgres) → email (Clerk, never
	// stored). The notifier sends via Resend when RESEND_API_KEY is
	// set; otherwise notifications stay off and suspend/unsuspend run
	// identically without email.
	var ownerResolver *owneremail.Resolver
	if pool != nil {
		ownerResolver = owneremail.NewResolver(
			tenant.NewPostgresSubjectStore(pool),
			owneremail.NewClerkEmailLookup(),
		).WithMembers(memberStore)
	} else {
		// No Postgres → no tenant→subject mapping → no owner-email
		// resolution, so customer notifications stay off regardless of
		// RESEND_API_KEY. Log it so the startup picture is complete.
		logger.Info("customer notifications: disabled (in-memory mode, no owner-email resolver)")
	}
	var customerNotifier notify.Notifier
	if key := strings.TrimSpace(os.Getenv(envResendAPIKey)); key != "" {
		from := strings.TrimSpace(os.Getenv(envNotifyFrom))
		if from == "" {
			from = "KIFF <hello@kiff.dev>"
		}
		replyTo := strings.TrimSpace(os.Getenv(envNotifyReplyTo))
		if replyTo == "" {
			replyTo = "support@kiff.dev"
		}
		rn, err := notify.NewResendNotifier(notify.ResendConfig{APIKey: key, From: from, ReplyTo: replyTo})
		if err != nil {
			return fmt.Errorf("resend notifier: %w", err)
		}
		customerNotifier = rn
		logger.Info("customer notifications: Resend enabled",
			slog.String("from", from), slog.String("reply_to", replyTo))
	} else {
		logger.Info("customer notifications: disabled (RESEND_API_KEY unset)")
	}

	// The "new device signed in" email (newdevice): the sign-in provider's
	// signed session.created events, a hash of each person's devices, and
	// the email a moment later. Needs the database, Resend and the secret.
	var newDevices *newdevice.Service
	if secret := strings.TrimSpace(os.Getenv(envClerkWebhookSecret)); secret != "" {
		mailer, isMailer := customerNotifier.(newdevice.Mailer)
		switch {
		case pool == nil || !isMailer || customerNotifier == nil:
			logger.Info("new-device email: disabled (needs Postgres and Resend)")
		default:
			if err := newdevice.ApplySchema(ctx, pool); err != nil {
				return fmt.Errorf("apply new_device schema: %w", err)
			}
			site := strings.TrimRight(os.Getenv(envAppBaseURL), "/")
			if site == "" {
				site = "https://kiff.dev"
			}
			clerkDevices := newdevice.NewClerkDescriber()
			newDevices = &newdevice.Service{Store: newdevice.NewPostgres(pool), Mailer: mailer, Emails: owneremail.NewClerkEmailLookup(),
				Describer: clerkDevices, Accounts: clerkDevices, Subjects: tenant.NewPostgresSubjectStore(pool), Tenants: tenantStore, Secret: secret,
				SiteURL: site, SessionsURL: at.SignIns, Logger: logger}
			go newDevices.Run(ctx, 30*time.Second)
			logger.Info("new-device email: enabled", slog.String("route", "/webhooks/clerk"))
		}
	}

	// Signing in with a code sent by email (codesignin): needs its key, the
	// database, Resend and the sign-in provider, else it's off and no one
	// can turn it on.
	stepUp := buildStepUp(providerName)
	var codeSignIn *codesignin.Service
	codeKey, err := codesignin.ParseKey(os.Getenv(envSignInCodeKey))
	if err != nil {
		return err
	}
	mailer, isMailer := customerNotifier.(codesignin.Mailer)
	switch {
	case codeKey == nil:
		logger.Info("code sign-in: off (KIFF_SIGNIN_CODE_KEY unset)")
	case pool == nil || !isMailer || customerNotifier == nil || providerName != auth.ProviderClerk:
		logger.Info("code sign-in: off (needs Postgres, Resend and the sign-in provider)")
	default:
		codeSignIn, err = codesignin.New(codeKey, codesignin.NewPostgres(pool), codesignin.NewClerkPeople(), mailer, logger)
		if err != nil {
			return err
		}
		// A session made by a code sign-in is never a recent sign-in.
		stepUp.CodeSignedIn = codeSignIn.SignedInWithCode
		logger.Info("code sign-in: on")
	}

	// An account is told of each purchase its Card decided, once the bank
	// said yes to it, and of each charge that comes after a purchase was
	// over, whoever decided it. Where a Card pays by itself, this API must be
	// able to tell.
	alone, _ := cardPays(os.Getenv)
	buys, tells := customerNotifier.(purchasenotice.Mailer)
	tells = tells && ownerResolver != nil && purchaseSchema
	if len(alone.Tenants) > 0 && purchaseSchema && !tells {
		return fmt.Errorf("%s: an account has to be told what its Card buys, and this API sends no email", envCardPaysTenants)
	}
	if tells {
		site := strings.TrimRight(os.Getenv(envAppBaseURL), "/")
		if site == "" {
			site = "https://app.kiff.dev"
		}
		told := &purchasenotice.Worker{Store: &purchase.Store{Pool: pool}, Mailer: buys, Recipients: ownerResolver, BaseURL: site, Logger: logger}
		if tenantStore != nil {
			told.Tenants = tenantStore
		}
		if agentStore != nil {
			told.AgentName = func(ctx context.Context, tenant, agent string) string {
				a, err := agentStore.Get(ctx, tenant, agent)
				if err != nil {
					return ""
				}
				return a.Name
			}
		}
		go told.Run(ctx, 15*time.Second)
	}

	if warningStore, ok := mandateStore.(*mandate.PostgresStore); ok && attentionStore != nil {
		worker := &cardwarnings.Worker{Store: warningStore, Attention: attentionStore,
			Recipients: ownerResolver, Targets: alertStore, Sink: alert.NewHTTPSink(allowPrivateWebhooks),
			BaseURL: os.Getenv(envAppBaseURL), Logger: logger}
		if mailer, ok := customerNotifier.(cardwarnings.Mailer); ok {
			worker.Mailer = mailer
		}
		if tenantStore != nil {
			worker.Tenants = tenantStore // each email in its recipient's language
		}
		warningCtx, stopWarnings := context.WithCancel(ctx)
		warningsDone := make(chan struct{})
		go func() { defer close(warningsDone); worker.Run(warningCtx) }()
		defer func() { stopWarnings(); <-warningsDone }()
	}

	// Refunds governed by the gateway's thune module: a refund the processor
	// says failed gives its Card room back, and owners are told about it and
	// about a charge also refunded outside KIFF, read from the gateway's own
	// rows (tooloutcome.RefundWatch). A refund the owner said didn't happen
	// that the processor then lists takes its room again, and is told.
	if releaser, ok := mandateStore.(tooloutcome.EffectReleaser); ok && pool != nil {
		if err := tooloutcome.ApplyRefundSchema(ctx, pool); err != nil {
			return fmt.Errorf("apply refund notices schema: %w", err)
		}
		refundWatch := &tooloutcome.RefundWatch{Outcomes: tooloutcome.NewPostgres(pool), Releases: releaser,
			Alerts: alert.Refunds{Notifier: alertDispatcher}, Logger: logger}
		// A refund the owner said didn't happen, then found at the
		// processor, takes its room on the Card again.
		if r, ok := mandateStore.(mandate.EffectReinstateStore); ok {
			refundWatch.Reinstates = r
		}
		go refundWatch.Run(ctx, time.Minute)
		go (&tooloutcome.HandWatch{Outcomes: tooloutcome.NewPostgres(pool), Releases: releaser, Logger: logger}).Run(ctx, time.Minute)
	}

	// The v1 offer sells tasks and actions, with the
	// owner's tasks ceiling; the allowance alerts on governed operations
	// are retired with the allowance they measured.

	// Live-event broker: pushes decision events to dashboard SSE
	// subscribers. In-process (single-binary deploy); see internal/stream.
	broker := stream.NewBroker()

	askHosts := asks.Hosts{KIFF: strings.TrimSpace(os.Getenv(envAskHostKIFF)), Tafs: strings.TrimSpace(os.Getenv(envAskHostTafs)),
		Gateway: strings.TrimSpace(os.Getenv(envAskHostGateway)), Planque: strings.TrimSpace(os.Getenv(envAskHostPlanque))}
	if missing := missingAskHosts(askHosts); len(missing) > 0 {
		logger.Warn("settings missing: a computer can't ask its phone for what they serve", slog.Any("settings", missing))
	}
	handler := newRouter(routerDeps{
		deletionKicks:            kicks,
		provider:                 provider,
		apiKeyStore:              apiKeyStore,
		agentDrafts:              agentDrafts,
		halts:                    haltStore,
		resumed:                  resumes,
		approved:                 tellApproved,
		starts:                   startStore,
		asks:                     askStore,
		askHosts:                 askHosts,
		payReports:               payReports,
		purchaseSchema:           purchaseSchema,
		planques:                 planquesFor(splitCSV(os.Getenv(envPlanqueURLs)), permitIssuer),
		devSessionStore:          devSessionStore,
		deviceStore:              deviceStore,
		waitingSignIns:           waitingSignIns,
		signedRequests:           signedRequests,
		passkeys:                 passkeys,
		passkeyRP:                passkeyRP,
		at:                       at,
		windows:                  windows,
		approvalChecks:           approvalChecks,
		walletNonceStore:         walletNonceStore,
		walletStore:              walletStore,
		receiptStore:             receiptStore,
		tenantStore:              tenantStore,
		resolver:                 resolver,
		tenantRuntime:            tenantRuntime,
		domainSource:             domainSource,
		draftSource:              draftSource,
		controlStore:             controlStore,
		supportStore:             supportStore,
		alertStore:               alertStore,
		attentionStore:           attentionStore,
		alertDeliveries:          alertDeliveries,
		alertNotifier:            alertDispatcher,
		allowPrivateWebhooks:     allowPrivateWebhooks,
		phoneAlertURLs:           parseOperatorSubjects(os.Getenv(envPhoneAlertURLs)),
		billingProcessor:         billingProcessor,
		billingLedger:            billingLedger,
		stripeWebhookSecret:      stripeWebhookSecret,
		newDevices:               newDevices,
		stripePortalClient:       stripePortalClient,
		stripe:                   stripeClient,
		soloPrices:               soloPrices,
		packPrices:               packPrices,
		webAmounts:               webAmounts,
		appBaseURL:               os.Getenv(envAppBaseURL),
		pool:                     pool,
		lockPool:                 lockPool,
		executorRegistry:         executorRegistry,
		runtimeResetter:          tenantRuntime,
		postExecuteHook:          postExecuteHook,
		blockedHook:              blockedExecuteHook,
		usageStore:               usageStore,
		usageAgg:                 usageAgg,
		meter:                    meterStore,
		packLedger:               packLedger,
		creditLedger:             creditLedger,
		packRequests:             packRequests,
		packCatalog:              packCatalog,
		appleAccounts:            appleAccounts,
		appleHandler:             appleHandler,
		googleHandler:            handlers.NewGoogleHandler(googleBilling, googlePush, logger),
		googleBilling:            googleBilling != nil,
		limiter:                  limiter,
		decisionsReader:          decisionsReader,
		postureReader:            postureReader,
		approvalReader:           approvalReader,
		approvalDomains:          approvalDomains,
		guardStore:               guardStore,
		mandateStore:             mandateStore,
		callAbout:                callAbout,
		handoffs:                 handoffs,
		handoffSweeper:           handoffSweeper,
		permitIssuer:             permitIssuer,
		gatewayKeys:              gatewayKeys,
		permitTargets:            permitTargets,
		agentStore:               agentStore,
		accessStore:              accessStore,
		operatorSubjects:         parseOperatorSubjects(os.Getenv(envOpsSubjects)),
		operatorAudit:            operatorAudit,
		operatorAlerts:           operatorAlerts,
		proofStore:               proofStore,
		proofReader:              proofReader,
		proofTestKeys:            proofTestKeys,
		proofTestTenants:         proofTenants.own,
		proofShortSessionTenants: shortSessionTenants(splitList(os.Getenv(envProofShortSessionTenants)), proofTenants.own, logger),
		proofTenantsRefused:      len(proofTenants.refused) > 0,
		ownerEmail:               ownerResolver,
		customerNotifier:         customerNotifier,
		memberStore:              memberStore,
		stepUp:                   stepUp,
		codeSignIn:               codeSignIn,
		broker:                   broker,
		logger:                   logger,
	})
	proofs.LogBoot(logger, proofBootConfig(proofStore, proofTestKeys, proofTenants))

	regionGate, err := buildRegionGate(os.Getenv(envRegionTable), logger)
	if err != nil {
		return err
	}

	// One line per request: its route, status and duration, never an id
	// (requestlog). Every body capped, and the server's timeouts (limits.go).
	srv := newAPIServer(*addr, apiFront(handler, regionGate, at.TafsWeb, logger))

	logger.Info("api listening",
		slog.String("addr", *addr),
		slog.String("auth_provider", string(providerName)),
		slog.Bool("postgres", pool != nil),
		slog.Int("stub_subjects", len(fixtureSubjects)),
	)

	// Rates end on their date, whether or not ops_discounts is on now.
	if pool != nil && stripeClient != nil && tenantStore != nil && operatorAudit != nil {
		go handlers.RateSweep{Rates: &billing.PostgresDiscounts{Pool: pool}, Stripe: stripeClient, Tenants: tenantStore, Audit: operatorAudit, Logger: logger}.Run(ctx, time.Hour)
	}

	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server error", slog.String("err", err.Error()))
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

// ─── Wiring helpers ───────────────────────────────────────────────

// routerDeps bundles the wiring inputs newRouter needs. Keeping
// this as a struct lets the integration test in main_test.go build
// a router from fakes without dragging in the full run() signature.
type routerDeps struct {
	// deletionKicks asks for an account's deletion steps at once: a
	// dashboard delete sends its halts, an ops restore its resumes, without
	// waiting for the next tick.
	deletionKicks  deletionKicks
	attentionStore *attention.Store
	provider       auth.Provider
	apiKeyStore    auth.APIKeyStore
	agentDrafts    agentdrafts.Store
	// halts are the owner's halts, and planques the planques that confirm
	// them.
	halts    halts.Store
	resumed  func() // told of each halt lifted (startTellResumes)
	approved func() // told of each draft put in force (startTellApproved)
	starts   starts.Store
	planques halts.Confirmer
	// asks are the computers' asks to their phones, and askHosts the hosts
	// an ask may name (design/add-this-mac.md). Nil: no computer asks.
	asks     asks.Store
	askHosts asks.Hosts
	// payReports are the payments reported as unexpected; each halts its taf.
	payReports      payreports.Store
	devSessionStore auth.DeveloperSessionStore
	// deviceStore keeps the devices people approve with. Nil: a
	// phone's key stays on its session alone, as before.
	deviceStore auth.DeviceStore
	// waitingSignIns keeps device sign-ins waiting for approval across a
	// restart; nil keeps them in memory only.
	waitingSignIns auth.WaitingSignIns
	// signedRequests records a phone's signed setup calls so none is made
	// twice, across restarts and processes.
	signedRequests auth.SignedRequests
	// passkeys keeps the passkeys computers approve with (Windows Hello).
	passkeys auth.PasskeyStore
	// passkeyRP is who passkeys are for and the origins they may come from.
	passkeyRP auth.RelyingParty
	// at is where this KIFF's people are: people's own KIFF when empty.
	at stack.Addresses
	// windows keeps the approval windows (kiff/tafs#494).
	windows              auth.WindowStore
	approvalChecks       auth.ApprovalCheckStore
	walletNonceStore     auth.WalletNonceStore
	walletStore          auth.WalletStore
	receiptStore         receipt.Store
	tenantStore          tenant.Store
	resolver             auth.ActorResolver
	tenantRuntime        handlers.TenantRuntimeAccessor
	domainSource         domain.Source
	draftSource          domain.DraftSource
	controlStore         domain.ControlStore
	supportStore         support.Store
	alertStore           alert.Store
	alertDeliveries      alert.DeliveryStore
	alertNotifier        alert.Notifier
	allowPrivateWebhooks bool
	phoneAlertURLs       []string
	billingProcessor     *billing.Processor
	billingLedger        billing.UsageLedger
	stripeWebhookSecret  string
	// newDevices is the new-device email's webhook and sign-in marker; nil
	// when it's off.
	newDevices         *newdevice.Service
	stripePortalClient *billing.PortalClient
	stripe             *billing.Stripe
	soloPrices         billing.TierPrices
	packPrices         billing.PackPrices
	webAmounts         billing.Amounts
	// Task packs, the members' requests for them, the pack table, and the
	// tafs app's Apple purchases.
	packLedger    packs.Ledger
	creditLedger  packs.CreditLedger
	packRequests  packs.Requests
	packCatalog   packs.Catalog
	appleAccounts appstore.Accounts
	appleHandler  *handlers.AppleHandler
	// googleHandler serves the Android app's Google Play purchases; with
	// googleBilling false, it answers that they aren't set up.
	googleHandler *handlers.GoogleHandler
	googleBilling bool
	appBaseURL    string
	pool          *pgxpool.Pool
	// purchaseSchema is whether the boot applied the purchase schema
	// (applyPurchaseSchema): only then are purchases wired.
	purchaseSchema bool
	// gatewayOwners overrides the gateway-table read of who connected each
	// tool; tests set it.
	gatewayOwners    handlers.GatewayToolOwners
	lockPool         *pgxpool.Pool
	executorRegistry *executors.Registry
	runtimeResetter  handlers.RuntimeResetter
	postExecuteHook  handlers.PostExecuteHook
	blockedHook      handlers.BlockedExecuteHook
	usageStore       usage.Store
	usageAgg         *usage.Aggregator
	meter            *meter.Postgres
	limiter          handlers.Limiter
	decisionsReader  proposals.Reader
	postureReader    posture.Reader
	// approvalReader serves the tenant-wide approval queue for
	// management identities. Nil in memory mode, where the handler
	// reports 503 for that path rather than silently narrowing the
	// queue to one domain.
	approvalReader   handlers.TenantApprovalLister
	approvalDomains  handlers.ApprovalDomainResolver
	guardStore       guard.Store
	mandateStore     mandate.Store
	callAbout        callabout.Store
	handoffs         handoff.Store
	handoffSweeper   *handoff.Sweeper
	permitIssuer     *permit.Issuer
	gatewayKeys      []gatewaysig.PublicKey
	permitTargets    permit.Targets
	agentStore       agents.Store
	accessStore      access.Store
	operatorSubjects []string
	operatorAudit    operatoraudit.Store
	operatorAlerts   operatoralerts.Store
	proofStore       proofs.Store
	proofReader      *proofs.Reader
	proofTestKeys    proofs.TestKeys

	// proofTestTenants are KIFF_PROOF_TEST_TENANTS vetted at boot: KIFF's
	// own only. proofTenantsRefused is set when any listed id wasn't, and
	// keeps the ingest unmounted.
	proofTestTenants []string
	// proofShortSessionTenants are KIFF_PROOF_SHORT_SESSION_TENANTS kept at
	// boot (shortSessionTenants): each one of proofTestTenants.
	proofShortSessionTenants []string
	proofTenantsRefused      bool

	ownerEmail  *owneremail.Resolver
	memberStore membership.Store
	stepUp      *auth.StepUp
	// codeSignIn is signing in with a code sent by email; nil when off.
	codeSignIn       *codesignin.Service
	customerNotifier notify.Notifier
	broker           *stream.Broker
	logger           *slog.Logger
}

// newRouter assembles the http.Handler tree: /healthz stays
// public, /v1/* sits behind the auth middleware. Pure function so
// the test can drive it with stub stores.
func newRouter(deps routerDeps) http.Handler {
	// The meter's holds for phone lines: their balance is the credits
	// handler's, set once it's built, and until then nothing is claimed.
	phoneLines := &handlers.PhoneLines{}
	if deps.meter != nil {
		phoneLines.Holds = deps.meter
	}
	if deps.at == (stack.Addresses{}) {
		deps.at = stack.Production
	}
	if deps.passkeyRP.ID == "" {
		deps.passkeyRP = deps.at.Passkeys(nil)
	}
	// The kill switches' store, built once for every use below.
	sw := switchStore(deps)
	mwOpts := []auth.MiddlewareOption{
		auth.WithLogger(deps.logger),
		auth.WithWallets(deps.walletStore),
		auth.WithDeveloperSessions(deps.devSessionStore),
		auth.WithDevices(deps.deviceStore),
	}
	var memberSvc *membership.Service
	var members *handlers.MembersHandler
	// holdAlert raises an operator alert when who answered a hold could
	// not be recorded: the answer stands, but its statement line would
	// lack the role and policy.
	holdAlert := func(ctx context.Context, tenantID, holdID string, err error) {
		deps.logger.ErrorContext(ctx, "hold answer attribution not recorded",
			slog.String("tenant", tenantID), slog.String("hold", holdID), slog.String("err", err.Error()))
		if deps.operatorAlerts != nil {
			_, _ = deps.operatorAlerts.Upsert(ctx, operatoralerts.Upsert{TenantID: tenantID,
				Kind: "hold_attribution_failed", Severity: operatoralerts.SeverityWarn,
				Detail: "who answered hold " + holdID + " could not be recorded: " + err.Error()}, time.Now().UTC())
		}
	}
	if deps.memberStore != nil {
		memberSvc = membership.NewService(deps.memberStore)
		mwOpts = append(mwOpts, auth.WithMemberships(memberSvc))
		if deps.tenantStore != nil {
			mwOpts = append(mwOpts, auth.WithAccountStates(tenant.ErasingAccounts{Store: deps.tenantStore}))
		}
	}
	appSignIn := buildAppSignIn(deps)
	oauthServer := buildOAuthServer(deps, appSignIn)
	if oauthServer != nil {
		mwOpts = append(mwOpts, auth.WithOAuthTokens(oauthServer))
	}
	// The proof runner's test phone keys act only on the test tenants: a
	// session holding one elsewhere reaches no route, and one is never
	// signed in, made an approval key or paired elsewhere.
	keyRestriction := proofKeyRestriction(deps)
	mwOpts = append(mwOpts, auth.WithKeyRestriction(keyRestriction))
	mw := auth.NewMiddleware(deps.provider, deps.apiKeyStore, deps.resolver, mwOpts...)
	mux := http.NewServeMux()
	if oauthServer != nil {
		oauthServer.RegisterPublic(mux)
	}

	// Health and robots.txt stay unauthenticated.
	mux.Handle("GET /healthz", handlers.Health())
	mux.Handle("GET /robots.txt", handlers.Robots())

	// the execution-permits design: the permit verification keys, public by design.
	if deps.permitIssuer != nil {
		mux.Handle("GET "+permit.JWKSPath, deps.permitIssuer.JWKSHandler())
		// A dashboard deletion's receivers read the account's state with KIFF's own step for it.
		if deps.tenantStore != nil {
			mux.Handle("GET "+handlers.DeletionStepsPath, handlers.DeletionSteps{Tenants: deps.tenantStore, Iss: deps.permitIssuer.Iss,
				Keys: append([]permit.PublicKey{deps.permitIssuer.Key.Public()}, deps.permitIssuer.Others...)})
		}
		// Told that a halt was lifted, tafs cloud reads where it stands with KIFF's own step for it.
		if deps.halts != nil {
			mux.Handle("GET "+handlers.ResumeStepsPath, handlers.ResumeSteps{Halts: deps.halts, Iss: deps.permitIssuer.Iss,
				Keys: append([]permit.PublicKey{deps.permitIssuer.Key.Public()}, deps.permitIssuer.Others...)})
		}
		// Told that a draft was approved, tafs cloud reads how it stands, the same way, and gives that yes back where nothing came of it.
		if deps.agentDrafts != nil {
			steps := handlers.ApprovedSteps{Drafts: deps.agentDrafts, Cards: deps.mandateStore, AgentKeys: deps.apiKeyStore, Iss: deps.permitIssuer.Iss,
				Keys: append([]permit.PublicKey{deps.permitIssuer.Key.Public()}, deps.permitIssuer.Others...)}
			mux.Handle("GET "+handlers.ApprovedStepsPath, steps)
			if deps.mandateStore != nil && deps.apiKeyStore != nil {
				mux.Handle("DELETE "+handlers.ApprovedStepsPath, steps)
			}
		}
	}

	// Device-authorization surface (the CLI-auth design, `kiff auth login`). The
	// start/token poll routes are unauthenticated (the CLI has no
	// credential yet) and mount on the public mux; the approve route is
	// registered on the authed sub-mux below. Only wired when a
	// developer-session store is present.
	var deviceAuth *handlers.DeviceAuthHandler
	if deps.devSessionStore != nil {
		// Approving a device needs a recent sign-in.
		opts := []handlers.DeviceAuthOption{handlers.WithDeviceLogger(deps.logger), handlers.WithDeviceStepUp(deps.stepUp)}
		if appSignIn != nil {
			// The tafs apps' token: the same session and device as this flow.
			var consents appsignin.ConsentStore = &appsignin.MemoryConsents{}
			if deps.pool != nil {
				consents = appsignin.NewPostgresConsents(deps.pool)
			}
			opts = append(opts, handlers.WithDeviceAppSignIn(appSignIn, consents))
		}
		if deps.deviceStore != nil {
			// A phone pairs a computer (the desktop-client design, §5).
			opts = append(opts, handlers.WithDeviceStore(deps.deviceStore), handlers.WithDevicePairings(buildPairingStore(deps.pool)),
				handlers.WithDevicePasskeys(deps.passkeys), handlers.WithDevicePasskeyRP(deps.passkeyRP))
			if deps.memberStore != nil {
				opts = append(opts, handlers.WithDevicePairingMembers(deps.memberStore))
			}
		}
		if deps.waitingSignIns != nil {
			opts = append(opts, handlers.WithDeviceWaitingSignIns(deps.waitingSignIns))
		}
		if deps.windows != nil {
			opts = append(opts, handlers.WithDeviceWindows(deps.windows))
		}
		if deps.appBaseURL != "" {
			opts = append(opts, handlers.WithDeviceVerificationURI(strings.TrimRight(deps.appBaseURL, "/")+"/auth/device"))
		}
		// A re-link tells the person by email, as other changes to who can
		// approve on their account do.
		if mn, ok := deps.customerNotifier.(notify.MembershipNotifier); ok && deps.customerNotifier != nil && deps.ownerEmail != nil {
			opts = append(opts, handlers.WithDeviceNotices(owneremail.NewClerkEmailLookup(), mn))
			if deps.tenantStore != nil {
				opts = append(opts, handlers.WithDeviceTenants(deps.tenantStore))
			}
		}
		// A device approved in the tafs app marks the browser sign-in that
		// approved it, so its new-device email says "tafs by KIFF".
		if deps.newDevices != nil {
			opts = append(opts, handlers.WithDeviceSignIns(deps.newDevices))
		}
		opts = append(opts, handlers.WithDeviceKeyRestriction(keyRestriction))
		deviceAuth = handlers.NewDeviceAuthHandler(deps.devSessionStore, opts...)
		if deps.asks != nil {
			deviceAuth.WithAsks(deps.asks)
		}
		deviceAuth.RegisterPublic(mux)
	}

	// Stripe billing webhook is unauthenticated by necessity —
	// Stripe cannot present a tenant identity — and secured instead
	// by Stripe-Signature verification inside the handler. Mounted on
	// the public mux (outside the /v1 auth middleware) only when a
	// signing secret is configured; nil handler Register is a no-op.
	handlers.NewStripeWebhookHandler(deps.billingProcessor, deps.stripeWebhookSecret, deps.logger).Register(mux)
	// The integration proofs' ingest (proofs) is unauthenticated by the
	// session middleware for the same reason: the proof runner is a GitHub
	// Actions job, trusted only by its OIDC token, checked in the handler.
	buildProofIngest(deps).Register(mux)
	handlers.NewProofStateHandler(deps.proofReader, splitList(os.Getenv(envProofStateTokens))).Register(mux)
	// The sign-in provider's webhook, the same way: its Svix signature is
	// the only trust (newdevice). Mounted only when its secret is set.
	if deps.newDevices != nil {
		mux.Handle("POST /webhooks/clerk", deps.newDevices)
	}
	// App Store Server Notifications, the same way: Apple's signature,
	// verified against the pinned Apple root, is the only trust.
	deps.appleHandler.RegisterPublic(mux)
	// Play's Real-time Developer Notifications, a Pub/Sub push: Google's
	// OIDC token, for the configured audience and service account, is the
	// only trust, and every purchase is read back from Play.
	if deps.googleHandler != nil {
		deps.googleHandler.RegisterPublic(mux)
	}

	// Authenticated routes register against a sub-mux so the auth
	// middleware does not wrap /healthz.
	authed := http.NewServeMux()
	// Who may use each agent, and a person's run grants, which decide
	// checks on each call of their run.
	accessHandler := handlers.NewAccessHandler(deps.accessStore, deps.memberStore, deps.agentStore, deps.logger).WithKeys(deps.apiKeyStore)
	if deps.ownerEmail != nil {
		accessHandler.WithEmails(owneremail.NewClerkEmailLookup())
	}
	// What of the account's record each person reads:
	// an admin all of it, anyone else their own use.
	var ownUse *handlers.OwnUse
	if deps.meter != nil {
		ownUse = handlers.NewOwnUse(accessHandler, deps.meter)
	}
	if deps.handoffs != nil {
		handlers.NewHandoffsHandler(deps.handoffs, ownUse, deps.handoffSweeper, deps.alertNotifier, deps.logger).Register(authed)
	}
	runGrants := handlers.NewRunGrants(deps.permitIssuer, accessHandler, deps.logger)
	// What the person talking to Coach may do: the permit KIFF issued for
	// Coach's tool call is the credential, so the route takes no bearer.
	if runGrants != nil && deps.permitTargets != nil && deps.signedRequests != nil {
		(&handlers.CoachAct{Grants: runGrants, Targets: deps.permitTargets, Used: deps.signedRequests}).Register(mux)
	}
	// One agent's recent runs in credits, for Coach's estimate of what a taf
	// will likely use: the same permit is the credential.
	if runGrants != nil && deps.permitTargets != nil && deps.meter != nil {
		(&handlers.CoachCredits{Grants: runGrants, Targets: deps.permitTargets, Runs: deps.meter}).Register(mux)
	}
	if deps.attentionStore != nil {
		ah := handlers.NewAttentionHandler(deps.attentionStore)
		// A Card warning in Home in the reader's language.
		if ws, ok := deps.mandateStore.(handlers.AttentionWarnings); ok {
			ah.WithAttentionWarnings(ws)
		}
		ah.Register(authed)
	}

	// Cloud-managed routes (key CRUD, wallet linking) live under
	// /v1/keys and /v1/me/* — both rooted on /v1 but distinct from
	// the framework's protocol surface.
	keysOpts := []auth.KeysHandlerOption{auth.WithKeysStepUp(deps.stepUp)}
	if deps.memberStore != nil {
		store := deps.memberStore
		keysOpts = append(keysOpts, auth.WithKeysMinterRemoved(func(ctx context.Context, tenantID, subject string) bool {
			m, err := store.Latest(ctx, tenantID, subject)
			return err == nil && m.Status == membership.StatusRemoved
		}))
	}
	auth.NewKeysHandler(deps.apiKeyStore, keysOpts...).Register(authed)
	// KIFF's Card grammar, read-only and the same for every caller.
	authed.Handle("GET "+handlers.CardGrammarPath, handlers.CardGrammar())
	if oauthServer != nil {
		oauthServer.Register(authed)
	}
	if appSignIn != nil {
		appSignIn.RegisterAuthenticated(authed)
		// The cancel and the close after a failure end the request without
		// signing in to an account, so they don't ask which one.
		appPerson := http.NewServeMux()
		appSignIn.RegisterPerson(appPerson)
		mux.Handle("POST /v1/auth/app/deny", mw.WrapPerson(requestlog.Mark(appPerson)))
		mux.Handle("POST /v1/auth/app/fail", mw.WrapPerson(requestlog.Mark(appPerson)))
	}
	// Signing in with a code sent by email: the web's two routes (from the
	// box only, before anyone is signed in) and the person's setting.
	codeH := codesignin.NewHandler(deps.codeSignIn, deps.stepUp, deps.logger)
	codeH.RegisterWeb(mux)
	codeH.RegisterAuthenticated(authed)

	// The people on an account: /v1/tenant/* behind the auth
	// middleware and the route policy, and the routes a person uses
	// before or across accounts behind WrapPerson (no tenant resolved).
	if memberSvc != nil {
		memberOpts := []handlers.MembersOption{
			handlers.WithMembersStepUp(deps.stepUp),
			handlers.WithMembersCredentials(deps.apiKeyStore, deps.devSessionStore),
			handlers.WithMembersLogger(deps.logger),
			handlers.WithMembersAppBaseURL(deps.appBaseURL),
			handlers.WithMembersAccess(deps.accessStore),
		}
		if deps.ownerEmail != nil {
			memberOpts = append(memberOpts, handlers.WithMembersEmails(owneremail.NewClerkEmailLookup()))
		}
		if mn, ok := deps.customerNotifier.(notify.MembershipNotifier); ok && deps.customerNotifier != nil {
			memberOpts = append(memberOpts, handlers.WithMembersNotifier(mn))
		}
		members = handlers.NewMembersHandler(memberSvc, deps.tenantStore, memberOpts...)
		members.Register(authed)
		personal := http.NewServeMux()
		members.RegisterPersonal(personal)
		// The person's own routes sit behind a middleware that copies the
		// request: Mark carries the route they match to the request log.
		mux.Handle("GET /v1/me/memberships", mw.WrapPerson(requestlog.Mark(personal)))
		mux.Handle("POST /v1/invites/preview", mw.WrapPerson(requestlog.Mark(personal)))
		mux.Handle("POST /v1/invites/accept", mw.WrapPerson(requestlog.Mark(personal)))
	}
	if deviceAuth != nil {
		deviceAuth.RegisterAuthenticated(authed)
	}
	// kiff.dev's "Add a passkey", for an owner or admin with no tafs app: a
	// recent sign-in, then their own passkey, or a code to the account's email
	// when nobody on the account can sign (held for a day). It is mounted only
	// with every store and sender it needs.
	if mn, ok := deps.customerNotifier.(notify.MembershipNotifier); ok && deps.customerNotifier != nil && deps.ownerEmail != nil &&
		memberSvc != nil && deps.deviceStore != nil && deps.passkeys != nil && deps.signedRequests != nil && deps.pool != nil {
		browserPasskeys := handlers.NewBrowserPasskeysHandler(handlers.BrowserPasskeysDeps{
			Passkeys: deps.passkeys, Flows: auth.NewPostgresBrowserFlows(deps.pool), Devices: deps.deviceStore, Members: memberSvc,
			StepUp: deps.stepUp, Emails: owneremail.NewClerkEmailLookup(), Notices: mn, Tenants: deps.tenantStore,
			Signed: deps.signedRequests, AppBaseURL: deps.appBaseURL, RP: deps.at.OpsPasskeys(deps.appBaseURL), Logger: deps.logger})
		browserPasskeys.RegisterAuthenticated(authed)
		browserPasskeys.RegisterPublic(mux)
	}
	// A computer's asks; told below which held calls only the phone answers.
	var asksHandler *handlers.AsksHandler
	// planque checks a person's device signature with KIFF.
	if deps.deviceStore != nil {
		var members auth.Memberships
		if memberSvc != nil {
			members = memberSvc
		}
		verifier := handlers.NewDeviceVerifyHandler(deps.deviceStore, members).WithSessions(deps.devSessionStore).WithPasskeys(deps.passkeys).WithWindows(deps.windows).WithApprovalChecks(deps.approvalChecks)
		if deps.asks != nil {
			// planque closes a computer's ask for a Coach connection's approval here.
			verifier.WithAsks(deps.asks).WithSignedRequests(deps.signedRequests)
		}
		verifier.Register(authed)
		// planque's first key for an account, at the first signature of a device of theirs.
		if first, ok := deps.apiKeyStore.(auth.FirstConnectorStore); ok && members != nil && deps.tenantStore != nil {
			(&handlers.PlanqueKeyHandler{Secret: os.Getenv(envPlanqueSecret), URLs: splitCSV(os.Getenv(envPlanqueURLs)), Devices: deps.deviceStore,
				Members: members, Sessions: deps.devSessionStore, Keys: first, Record: memberSvc, Accounts: tenant.ErasingAccounts{Store: deps.tenantStore},
				Made: deps.signedRequests, Restriction: keyRestriction, Logger: deps.logger}).RegisterPublic(mux)
		}
		sigs := handlers.NewDeviceSignatureHandler(deps.signedRequests).WithWindows(deps.windows).WithPasskeys(deps.passkeys, deps.passkeyRP).WithLogger(deps.logger)
		if deps.asks != nil {
			sigs.WithAsks(asks.Closer{Store: deps.asks})
			// A computer's asks to its phone, and the phone's answers.
			asksHandler = handlers.NewAsksHandler(deps.asks, deps.askHosts, deps.deviceStore, deps.alertNotifier).WithSessions(deps.devSessionStore).WithHolds(deps.mandateStore).WithPairings(buildPairingStore(deps.pool)).WithDrafts(deps.agentDrafts, deps.agentStore)
			if deviceAuth != nil {
				asksHandler.WithSignOut(deviceAuth.SignOutDevice)
				deviceAuth.WithAsksOfThis(asksHandler.AsksOfThis)
			}
			asksHandler.Register(authed)
			sigs.WithGoOn(asksHandler.GoOnChecked)
		}
		sigs.Register(authed)
		// Coach's listed tools, connected with no new signature once the
		// account's first consent gave Coach its tools: a grant for exactly
		// the gateway's two writes, checked against the contract now.
		if deps.domainSource != nil && deps.permitTargets != nil {
			grants := handlers.NewCoachGrantHandler(deps.signedRequests, deps.domainSource, deps.permitTargets).WithLogger(deps.logger)
			if deps.agentDrafts != nil {
				grants.WithSigned(handlers.CoachSigned(deps.agentDrafts), strings.TrimSpace(os.Getenv(envCoachURL)))
			}
			grants.Register(authed)
		}
		// The approval window (kiff/tafs#494): opened by the approval key,
		// read and closed by the phone.
		if deps.windows != nil {
			handlers.NewApprovalWindowHandler(deps.windows, deps.logger).WithPasskeys(deps.passkeys).Register(authed)
		}
		// Connection profiles: KIFF's words, and the owner's approval of
		// a profile, checked for the gateway (the connection-profiles design Appendix A).
		handlers.NewProfilesHandler(deps.deviceStore, members).WithWindows(deps.devSessionStore, deps.windows).WithPasskeys(deps.passkeys).WithDrafts(deps.agentDrafts).Register(authed)
	}
	auth.NewWalletHandler(auth.NewWalletService(deps.walletNonceStore, deps.walletStore)).Register(authed)
	// Live event stream (SSE): GET /v1/me/stream. Pushes decision/
	// approval events to the dashboard so it updates without a reload.
	// nil broker → NewStreamHandler returns nil → Register is a no-op.
	handlers.NewStreamHandler(deps.broker, deps.logger).Register(authed)
	if deps.receiptStore != nil {
		handlers.NewReceiptsHandler(deps.receiptStore).Register(authed)
	}
	if deps.tenantStore != nil {
		var meOpts []handlers.MeOption
		if deps.ownerEmail != nil {
			// The person's email at /v1/me, read from Clerk as the members
			// handler reads it.
			meOpts = append(meOpts, handlers.WithMeEmails(owneremail.NewClerkEmailLookup(), deps.logger))
		}
		if deps.memberStore != nil {
			meOpts = append(meOpts, handlers.WithMeGovernance(deps.memberStore))
		}
		if deps.deviceStore != nil {
			meOpts = append(meOpts, handlers.WithMeDevices(deps.deviceStore))
		}
		if deps.passkeys != nil {
			meOpts = append(meOpts, handlers.WithMePasskeys(deps.passkeys))
		}
		if available := purchaseAvailability(deps); available != nil {
			meOpts = append(meOpts, handlers.WithMePurchases(available), handlers.WithMeCardPays(cardPaysIn(os.Getenv)))
			if deps.pool != nil {
				// The captures the owner must see (card exceptions), as codes and facts for tafs cloud's Needs you.
				meOpts = append(meOpts, handlers.WithMeCardExceptions((&purchase.Store{Pool: deps.pool}).OpenExceptions, ownUse))
			}
		}
		// Plan & usage says the account's rate while ops_discounts is on (it starts off), as its checkout reads it.
		if rates := ratesStore(deps); rates != nil && sw != nil {
			reader := &switches.Reader{Store: sw}
			meOpts = append(meOpts, handlers.WithMeRate(rates, func(ctx context.Context) bool { return reader.On(ctx, switches.OpsDiscounts) }))
		}
		if deps.starts != nil {
			meOpts = append(meOpts, handlers.WithMeStarts(deps.starts))
		}
		handlers.NewMeHandler(deps.tenantStore, meOpts...).Register(authed)
		handlers.NewBillingPortalHandler(deps.tenantStore, deps.stripePortalClient, deps.appBaseURL, deps.logger).Register(authed)
		if deps.stripe != nil {
			var members handlers.MembersLister
			if deps.memberStore != nil {
				members = deps.memberStore
			}
			// Solo Plus and Solo Max are sold on kiff.dev only while the solo_tiers switch is on; no switches
			// store reads off. Each item is sold only while its sold.<item>.web switch is on: no switches store,
			// or one that can't be read, sells nothing.
			var tiersOnWeb func(ctx context.Context) bool
			var soldOnWeb func(ctx context.Context, name string) bool
			// An account's rate rides on its checkouts while ops_discounts is on.
			var ratesOnWeb func(ctx context.Context) bool
			if sw != nil {
				tiers := &switches.Reader{Store: sw}
				tiersOnWeb = func(ctx context.Context) bool { return tiers.On(ctx, switches.SoloTiers) }
				soldOnWeb = tiers.On
				ratesOnWeb = func(ctx context.Context) bool { return tiers.On(ctx, switches.OpsDiscounts) }
			}
			handlers.NewBillingCheckoutHandler(deps.tenantStore, deps.stripe, members, deps.appBaseURL, deps.logger).
				WithPacks(deps.packCatalog, deps.packRequests).WithTiers(tiersOnWeb).WithPrices(deps.soloPrices, deps.packPrices).
				WithOffering(offering.Catalog(deps.packCatalog), soldOnWeb).WithRates(ratesStore(deps), ratesOnWeb).Register(authed)
			// A Solo plan Stripe bills changes its tier in place while tier_changes_web is on (it starts off):
			// off, or no switches store, both routes answer 404 and ask Stripe nothing.
			var tierChangesWeb func(ctx context.Context) bool
			if sw != nil {
				changes := &switches.Reader{Store: sw}
				tierChangesWeb = func(ctx context.Context) bool { return changes.On(ctx, switches.TierChangesWeb) }
			}
			tiers := handlers.NewBillingTierHandler(deps.tenantStore, deps.stripe, deps.soloPrices, deps.logger).
				WithSwitches(tierChangesWeb, tiersOnWeb, offering.Catalog(deps.packCatalog), soldOnWeb)
			if deps.lockPool != nil {
				tiers = tiers.WithLocker(idempotency.NewAdvisoryLocker(deps.lockPool))
			}
			tiers.Register(authed)
		}
		deps.appleHandler.Register(authed)
		if deps.googleHandler != nil {
			deps.googleHandler.Register(authed)
		}
		// planque says when a vendor signed a connection out; the account's
		// alert targets that list connection_signed_out hear of it.
		handlers.NewConnectionsHandler(deps.alertNotifier).Register(authed)
		if deps.packRequests != nil {
			requests := handlers.NewPackRequestsHandler(deps.tenantStore, deps.packRequests, deps.packCatalog, deps.logger)
			if deps.alertNotifier != nil {
				requests.WithAlerts(deps.alertNotifier)
			}
			if mn, ok := deps.customerNotifier.(notify.MembershipNotifier); ok && deps.customerNotifier != nil && deps.ownerEmail != nil && deps.memberStore != nil {
				requests.WithEmail(deps.memberStore, owneremail.NewClerkEmailLookup(), mn, deps.appBaseURL)
			}
			requests.Register(authed)
		}
		handlers.NewBillingBudgetHandler(deps.tenantStore, deps.logger).Register(authed)
		handlers.NewNotificationPrefsHandler(deps.tenantStore, deps.logger).Register(authed)
		// Self-serve data-subject-rights surface:
		// GET /v1/me/export. apiKeyStore / receiptStore may be nil
		// in a stripped smoke run; the bundle omits those sections.
		accountHandler := handlers.NewAccountHandler(deps.tenantStore, deps.apiKeyStore, deps.receiptStore).WithStepUp(deps.stepUp).WithSessions(deps.devSessionStore).
			WithDeletionKick(deps.deletionKicks.Kick).WithRuntimeReset(deps.runtimeResetter)
		// A dashboard deletion emails its owner a link that restores it inside the
		// grace window, and the restore emails them that it's done.
		if rn, ok := deps.customerNotifier.(notify.RestoreNotifier); ok && deps.customerNotifier != nil && deps.ownerEmail != nil {
			accountHandler.WithRestoreEmail(deps.ownerEmail, rn, deps.appBaseURL, deps.logger)
		}
		// The Data Act's export: the account's Cards with their versions, and
		// every decision in its Record.
		if deps.mandateStore != nil {
			accountHandler.WithExportCards(deps.mandateStore)
		}
		if calls, ok := deps.decisionsReader.(proposals.CallsReader); ok {
			accountHandler.WithExportDecisions(calls)
		}
		// A person's own part of Download my data: the holds they answered and
		// their approval devices.
		mineAnswers, _ := deps.memberStore.(handlers.MineAnswers)
		accountHandler.WithExportMine(mineAnswers, deps.deviceStore)
		accountHandler.Register(authed)
		accountHandler.RegisterPublic(mux)
		// Private support tickets: file/list/view/reply on a
		// tenant's own tickets. Tenant-scoped; operator triage is a
		// separate /v1/ops surface.
		if deps.supportStore != nil {
			handlers.NewSupportHandler(deps.supportStore, handlers.WithSupportLogger(deps.logger)).Register(authed)
		}
		// Outbound alert targets: register/list/delete the
		// webhooks fired on consequential decisions. Tenant-scoped.
		if deps.alertStore != nil {
			handlers.NewAlertTargetsHandler(deps.alertStore, deps.allowPrivateWebhooks).WithPhoneURLs(deps.phoneAlertURLs).Register(authed)
		}
		// Per-control proof-pack export: GET
		// /v1/me/proof-pack/{action}. Assembles contract + state +
		// policy + decisions + signed receipts for one control over
		// a window, from the read stores already wired. Optional
		// stores degrade gracefully (sections omitted, not errors).
		handlers.NewProofPackHandler(
			deps.tenantStore, deps.controlStore, deps.domainSource,
			deps.executorRegistry, deps.decisionsReader, deps.receiptStore,
		).Register(authed)
	}
	if deps.domainSource != nil && deps.executorRegistry != nil {
		handlers.NewTemplatesHandler(
			handlers.WithTemplatesLogger(deps.logger),
		).Register(authed)
		handlers.NewDomainHandler(deps.domainSource, deps.executorRegistry, deps.runtimeResetter,
			handlers.WithDomainLogger(deps.logger),
			handlers.WithDomainControlStore(deps.controlStore),
		).Register(authed)
		// Domain-apex read projection: GET
		// /v1/me/domains and /v1/me/domains/{domain}. Read-only; the
		// control store supplies the evidence entry point + activation,
		// the decisions reader powers the observed-agents section.
		// maxDomains is the plan's domain cap, read for create and for a
		// signed draft that adds a domain.
		maxDomains := func(ctx context.Context, tenantID string) int {
			if deps.tenantStore == nil {
				return 0
			}
			t, err := deps.tenantStore.Get(ctx, tenantID)
			if err != nil {
				return 0 // allow-when-uncertain; the limiter is a guardrail, not a gate
			}
			return tenant.PlanFor(t).MaxDomains
		}
		handlers.NewDomainsHandler(deps.domainSource, deps.executorRegistry,
			handlers.WithDomainsLogger(deps.logger),
			handlers.WithDomainsControlStore(deps.controlStore),
			handlers.WithDomainsDecisionsReader(deps.decisionsReader),
			// POST /v1/me/domains creates an additional domain; reset
			// the tenant's runtime cache so the resolver sees it.
			handlers.WithDomainsRuntimeResetter(deps.runtimeResetter),
			// A connector key removes only the tools it connected.
			handlers.WithDomainsGatewayOwners(gatewayOwners(deps)),
			// Enforce the per-plan domain cap at create.
			handlers.WithDomainsMaxResolver(maxDomains),
		).Register(authed)
		if deps.draftSource != nil {
			handlers.NewDraftHandler(deps.domainSource, deps.draftSource, deps.executorRegistry, deps.runtimeResetter, deps.pool,
				handlers.WithDraftLogger(deps.logger),
				handlers.WithDraftControlStore(deps.controlStore),
				handlers.WithDraftAccountUnits(draftAccountUnits(deps.pool)),
				// The same cap when a signed draft adds a domain.
				handlers.WithDraftMaxDomains(maxDomains),
			).Register(authed)
		}
		if deps.controlStore != nil {
			handlers.NewControlsHandler(deps.controlStore, deps.logger,
				// Control-scoped decision timeline. Reader powers
				// the windowed query/counts; tenant store resolves the
				// governance mode for the control header.
				handlers.WithControlsDecisionsReader(deps.decisionsReader),
				handlers.WithControlsTenantStore(deps.tenantStore),
				handlers.WithControlsPostureReader(deps.postureReader),
				handlers.WithControlsReceipts(deps.receiptStore),
				handlers.WithControlsAlertDeliveries(deps.alertDeliveries),
				handlers.WithControlsToolOutcomes(toolOutcomes(deps)),
				handlers.WithControlsReleases(releasedProposals(deps)),
				handlers.WithControlsCallAbout(deps.callAbout),
				handlers.WithControlsToolTitles(gatewayTitles(deps)),
				handlers.WithControlsHoldAnswers(holdExceptions(deps), holdAnswers(deps)),
				// The owner's halts and resumes on the Record.
				handlers.WithControlsHalts(deps.halts),
				// Which payments were reported, on their receipts.
				handlers.WithControlsPaymentReports(deps.payReports),
				handlers.WithControlsOwnUse(ownUse),
			).Register(authed)
		}
	}

	// Per-tenant runtime — the framework's KIFF protocol surface
	// (events / entities / approvals). Mounted only when a runtime
	// resolver was wired (production has one; the integration
	// test in main_test.go can pass nil to skip).
	// The proposals handler, so the mandates handler can later say a held call in words.
	var proposalsHandler *handlers.ProposalsHandler
	if deps.tenantRuntime != nil {
		runtimeHandler := handlers.NewTenantRuntimeHandler(deps.tenantRuntime, "/v1", deps.logger)
		// So a management review from the tenant-wide queue reaches the
		// runtime that owns the approval, not the tenant default.
		if deps.approvalDomains != nil {
			runtimeHandler = runtimeHandler.WithApprovalDomains(deps.approvalDomains)
		}
		if deps.memberStore != nil {
			runtimeHandler = runtimeHandler.WithHoldGate(deps.memberStore).WithHoldGateAlert(holdAlert)
		}
		if deps.postExecuteHook != nil {
			runtimeHandler.WithPostExecuteHook(deps.postExecuteHook)
		}
		if deps.blockedHook != nil {
			runtimeHandler.WithBlockedExecuteHook(deps.blockedHook)
		}
		authed.Handle("POST /v1/events/raw", runtimeHandler)
		authed.Handle("/v1/entities/", runtimeHandler)
		authed.Handle("/v1/approvals/", runtimeHandler)

		// Pre-execution proposal gate. Lives on /v1/proposals
		// so it sits beside but distinct from the framework's
		// protocol surface — KIFF is the decider, the customer
		// remains the executor.
		propOpts := []handlers.ProposalsOption{
			handlers.WithProposalsLogger(deps.logger),
			handlers.WithProposalsCallAbout(deps.callAbout),
		}
		if deps.callAbout != nil {
			var holds mandate.TafWordsEraser
			if e, ok := deps.mandateStore.(mandate.TafWordsEraser); ok {
				holds = e
			}
			handlers.NewCallWordsHandler(deps.callAbout, holds, deps.logger).Register(authed)
		}
		if deps.usageAgg != nil {
			// Cloud-side proposal counters land in
			// cloud_meta.tenant_usage via the same aggregator the
			// framework runtime counters use.
			propOpts = append(propOpts, handlers.WithProposalsMetrics(deps.usageAgg.RecorderForDomain))
		}
		if deps.limiter != nil {
			propOpts = append(propOpts, handlers.WithProposalsLimiter(deps.limiter))
		}
		// Billable governed-operation ledger: one idempotent
		// row per governed operation, the source the Stripe
		// meter-events reporter will drain.
		if deps.billingLedger != nil {
			propOpts = append(propOpts, handlers.WithProposalsUsageLedger(deps.billingLedger))
		}
		if deps.decisionsReader != nil {
			propOpts = append(propOpts, handlers.WithProposalsReader(deps.decisionsReader))
		}
		if deps.alertNotifier != nil {
			propOpts = append(propOpts, handlers.WithProposalsAlerter(deps.alertNotifier))
			// A held call's alert says whether it moves money, from its
			// tool's owner-approved profile (alert.Hold.MoneyOut), and what
			// people call the tool (alert.Hold.Title).
			if deps.pool != nil {
				propOpts = append(propOpts, handlers.WithProposalsToolProfiles(tooloutcome.NewPostgres(deps.pool)),
					handlers.WithProposalsToolTitles(gatewayTitles(deps)))
			}
		}
		// A change like one whose answer was lost waits until its person says what became of that one.
		if deps.pool != nil {
			propOpts = append(propOpts, handlers.WithProposalsLostCalls(tooloutcome.NewPostgres(deps.pool)))
		}
		// Live decision events → dashboard SSE (best-effort; nil-safe).
		if deps.broker != nil {
			propOpts = append(propOpts, handlers.WithProposalsEventPublisher(deps.broker))
		}
		// Erasing-tenant guard: reject decide calls for
		// tenants in deleted_pending or deleted state.
		if deps.tenantStore != nil {
			propOpts = append(propOpts, handlers.WithProposalsTenantStore(deps.tenantStore))
		}
		// Control identity: stamp the governing
		// control's id + environment on each decision so the
		// window-native query and the evidence object can
		// scope to one control.
		if deps.controlStore != nil {
			propOpts = append(propOpts, handlers.WithProposalsControlStore(deps.controlStore))
		}
		// Atomic idempotency: a per-(tenant, key) advisory
		// lock serializes concurrent retries of one key so they
		// collapse to one decision. The lock pool is dedicated
		// (openLockPool) — never the stores'/limiter's pool — so
		// the lock-held critical section can't starve the
		// limiter's own connection and deadlock.
		if deps.mandateStore != nil {
			var locker mandate.Locker
			if deps.lockPool != nil {
				locker = idempotency.NewAdvisoryLocker(deps.lockPool)
			}
			authorizer := mandate.NewAuthorizer(deps.mandateStore, locker, nil)
			authorizer.ReadsPurchaseTerms(strings.TrimSpace(os.Getenv(envPurchaseTerms)) == "on")
			propOpts = append(propOpts, handlers.WithProposalsMandates(authorizer))
			// The one ask per agent, action and unit for calls whose Card
			// has no limit in their unit (kiff/tafs#464 item 11).
			if asks, ok := deps.mandateStore.(handlers.CardUnitAsks); ok {
				propOpts = append(propOpts, handlers.WithProposalsCardUnitAsks(asks))
			}
			// A sealed fill's release, kept from the owner's allow, goes out
			// with the decision that sends the call.
			if releases, ok := deps.mandateStore.(mandate.SealedReleases); ok {
				propOpts = append(propOpts, handlers.WithProposalsSealedReleases(releases))
			}
			if blocks, ok := deps.mandateStore.(mandate.BrowserBlocks); ok {
				propOpts = append(propOpts, handlers.WithProposalsBrowserBlocks(blocks))
			}
			// the cards-for-any-agent design: the owner is emailed about each newly held
			// action, when Resend and owner-email resolution are both
			// configured (as for the ops notifications).
			if deps.ownerEmail != nil && deps.customerNotifier != nil {
				propOpts = append(propOpts, handlers.WithProposalsHoldEmail(deps.ownerEmail, deps.customerNotifier, deps.appBaseURL))
			}
		}
		if deps.lockPool != nil {
			propOpts = append(propOpts, handlers.WithProposalsLocker(idempotency.NewAdvisoryLocker(deps.lockPool)))
		}
		if deps.permitIssuer != nil {
			propOpts = append(propOpts, handlers.WithProposalsPermits(deps.permitIssuer))
		}
		if runGrants != nil {
			propOpts = append(propOpts, handlers.WithProposalsRunGrants(runGrants))
		}
		propOpts = append(propOpts, handlers.WithProposalsGatewayKeys(deps.gatewayKeys))
		if deps.meter != nil {
			propOpts = append(propOpts, handlers.WithProposalsCallRequesters(deps.meter))
			// A phone line's claim holds its month from the balance the
			// credits handler reads (set below), before its permit.
			propOpts = append(propOpts, handlers.WithProposalsPhoneHolds(phoneLines))
		}
		if deps.permitTargets != nil {
			propOpts = append(propOpts, handlers.WithProposalsPermitTargets(deps.permitTargets))
		}
		// Mounted whether or not permits are on, so connecting a sealed
		// tool never depends on it; with permits off nothing reads it.
		if deps.permitTargets != nil {
			handlers.NewPermitTargetsHandler(deps.permitTargets, deps.logger).WithGatewayOwners(gatewayOwners(deps)).Register(authed)
		}
		// A gateway trial against a revision draft's Cards reads the draft
		// (kiff/tafs#107); without it every such trial is refused.
		if deps.agentDrafts != nil {
			propOpts = append(propOpts, handlers.WithProposalsAgentDrafts(deps.agentDrafts))
		}
		// A halted agent's calls are refused, and after a resume the ones
		// asked before it.
		if deps.starts != nil {
			propOpts = append(propOpts, handlers.WithProposalsStarts(deps.starts))
		}
		if deps.halts != nil {
			propOpts = append(propOpts, handlers.WithProposalsHalts(deps.halts))
			haltsHandler := handlers.NewHaltsHandler(deps.halts, deps.planques, deps.receiptStore, deps.logger).WithWindows(deps.windows).WithResumed(deps.resumed)
			haltsHandler.Register(authed)
			// "Report this payment": halts the payment's taf, through the same halt.
			if calls := callsReader(deps.decisionsReader); calls != nil && deps.payReports != nil && deps.receiptStore != nil && deps.pool != nil {
				handlers.NewPaymentReportsHandler(deps.receiptStore, calls, tooloutcome.NewPostgres(deps.pool), toolOutcomes(deps),
					deps.payReports, haltsHandler, deps.logger).Register(authed)
			}
		}
		if deps.meter != nil && deps.tenantStore != nil {
			// The platform's own control servers (KIFF_CONTROL_HOSTS, as the
			// gateway has them): on an account with no plan, their run_stop and
			// taf_pause still go through. Unset: none does.
			propOpts = append(propOpts, handlers.WithProposalsMeterLimits(meter.NewLimits(deps.tenantStore, deps.meter).
				WithControlHosts(strings.Split(os.Getenv("KIFF_CONTROL_HOSTS"), ","))))
		}
		// Thune: purchases, off unless KIFF_PURCHASES=on, and in the test
		// phase only for the accounts named (purchasesOn). On, issue_card's
		// permit is checked against its purchase case, the issuer's live
		// authorization webhook is served (KIFF_ISSUING_WEBHOOK_SECRET), and
		// cases past their time, or whose execution died, are swept.
		on, off := purchasesOn(os.Getenv)
		if off != "" {
			deps.logger.Error("purchases: off", slog.String("why", off))
		}
		if on && deps.pool != nil && deps.purchaseSchema {
			store, tenants := purchaseStore(context.Background(), deps.pool, os.Getenv, deps.logger)
			propOpts = append(propOpts, handlers.WithProposalsPurchases(store))
			// The kill switches, wherever purchases are served: switched off,
			// or unread, no purchase starts, no card or pay is minted or
			// sent, and every card's live authorization is declined.
			var purchasesPaused func(context.Context) bool
			var switchReader *switches.Reader
			if sw != nil {
				switchReader = &switches.Reader{Store: sw}
				purchasesPaused = func(ctx context.Context) bool { return !switchReader.On(ctx, switches.Purchases) }
				store.Paused = purchasesPaused
			}
			if hook, why := issuingWebhook(store, deps.logger, os.Getenv); hook != nil {
				mux.Handle("POST /v1/issuing/authorizations", hook)
			} else if why != "" {
				deps.logger.Error("purchases: the issuing webhook isn't served", slog.String("why", why))
			}
			// What a Card decides by itself, for the accounts named: its Card
			// is asked again before each step and when the bank asks.
			pays, _ := cardPays(os.Getenv)
			store.Ceiling = pays.Ceiling
			if deps.mandateStore != nil {
				store.Stands = &purchase.CardStands{Pays: func(tenant string) bool { return tenants.Allows(tenant) && pays.Tenants.Allows(tenant) },
					Card: purchaseRules{deps.mandateStore}.InForce, Paused: store.PausedCard}
			}
			go sweepPurchases(store, purchaseReleases(deps), deps.logger)
			receiptsFor(store, deps.logger).Register(authed, mux)
			(&handlers.PurchaseMerchants{Store: store, Tenants: tenants}).Register(authed)
			// A decided case's execution, driven by the gateway: lease,
			// card, the pay's purchase argument, its assignment, and what
			// the gateway pulled from planque, judged against Stripe's
			// money; unsettled past purchasePayWait, the owner is asked.
			exec := &handlers.PurchaseExec{Store: store, Settle: &purchase.Reconciler{Store: store, Wait: purchasePayWait}, Logger: deps.logger, Tenants: tenants,
				Paused: purchasesPaused, ByCard: store.Stands.Check}
			if deps.permitIssuer != nil {
				// The case's card and pay permits, minted from the case.
				exec.Permits = deps.permitIssuer
			}
			exec.Register(authed)
			// A relay's pay opens its purchase's case from planque's
			// signed checkout (purchase_open.go). Card fill only while
			// the issuer is in test mode (KIFF_PURCHASE_CARD_FILL=test).
			if deps.mandateStore != nil {
				propOpts = append(propOpts, handlers.WithProposalsPurchaseOpening(store, purchaseRules{deps.mandateStore},
					cardFill(store.Live, os.Getenv, deps.logger)), handlers.WithProposalsCheckoutV2Only(os.Getenv(envCheckoutV2Only) == "on"),
					handlers.WithProposalsPurchaseTenants(tenants), handlers.WithProposalsPurchaseCountry(func(ctx context.Context, tenant string) (purchase.Availability, error) {
						return store.Availability(ctx, tenant, tenants)
					}))
			}
			// After the opening, so it reads the same switches too.
			if switchReader != nil {
				propOpts = append(propOpts, handlers.WithProposalsSwitches(switchReader))
			}
		}
		if deps.agentStore != nil {
			propOpts = append(propOpts, handlers.WithProposalsAgents(deps.agentStore))
		}
		proposalsHandler = handlers.NewProposalsHandler(deps.tenantRuntime, propOpts...)
		proposalsHandler.Register(authed)

		// Tenant-wide list-pending-approvals.
		// Sits beside the framework's approval-review surface (the
		// /v1/approvals/{id}/grant + /deny routes routed via
		// runtimeHandler above). Literal-path pattern matches first
		// in Go 1.22+ so /v1/approvals (no trailing slash) lands
		// here, /v1/approvals/{id}/grant continues to flow through
		// the framework handler.
		handlers.NewApprovalsListHandler(deps.tenantRuntime, deps.approvalReader, deps.logger).Register(authed)

		// Read-only governed lifecycle view for a single entity
		// (Slice 4). Assembles the entity's audit + decision +
		// approval history via the framework's lifecycle projection.
		// Its specific pattern (GET /v1/entities/{id}/lifecycle) takes
		// Go 1.22+ precedence over the framework's /v1/entities/
		// subtree, so execute/approvals/timeline keep flowing through
		// the framework handler.
		handlers.NewEntityLifecycleHandler(deps.tenantRuntime, deps.logger).Register(authed)
	}

	// Tenant-facing usage summary. Always mounted when a
	// usage store is wired: tenants need to see their own counters
	// even before any proposal arrives so the activation path is
	// observable. The flusher drains the in-memory aggregator
	// before each snapshot read so counters from the same request
	// window are visible (the alternative was a 30s lag, which
	// breaks the activation read-after-write expectation and
	// would also break plan-limit enforcement).
	if deps.usageStore != nil {
		usageOpts := []handlers.UsageOption{handlers.WithUsageLogger(deps.logger)}
		if deps.tenantStore != nil {
			usageOpts = append(usageOpts, handlers.WithUsageTenantStore(deps.tenantStore))
		}
		if deps.usageAgg != nil {
			usageOpts = append(usageOpts, handlers.WithUsageFlusher(deps.usageAgg))
		}
		if uh := handlers.NewUsageHandler(deps.usageStore, usageOpts...); uh != nil {
			uh.Register(authed)
		}
	}
	// Solo Plus and Solo Max are listed and offered only while the solo_tiers switch is on (it starts off); no
	// switches store reads off.
	var tiersOn func(ctx context.Context) bool
	// Whether an app on a store can change a Solo tier: off until each store's app can (tier_changes_apple, _google).
	var tierChanges func(ctx context.Context, store string) bool
	// What's on sale in each channel (sold.<item>.<channel>); no switches store: nothing is.
	var sold func(ctx context.Context, name string) bool
	if sw != nil {
		tiers := &switches.Reader{Store: sw}
		sold = tiers.On
		tiersOn = func(ctx context.Context) bool { return tiers.On(ctx, switches.SoloTiers) }
		tierChanges = func(ctx context.Context, store string) bool {
			switch store {
			case "apple":
				return tiers.On(ctx, switches.TierChangesApple)
			case "google":
				return tiers.On(ctx, switches.TierChangesGoogle)
			case "web":
				// kiff.dev changes a Solo tier Stripe bills in place (POST /v1/me/billing/tier).
				return tiers.On(ctx, switches.TierChangesWeb)
			}
			return false
		}
	}
	if deps.meter != nil && deps.tenantStore != nil {
		meterUsage := handlers.NewMeterUsageHandler(deps.tenantStore, deps.meter, deps.logger).WithToolTitles(gatewayTitles(deps)).WithOwnUse(ownUse).
			WithTiers(tiersOn).WithTierChanges(tierChanges).
			// App Review's accounts find the packs waiting for Apple's review.
			WithAppleReviewAccounts(strings.Split(os.Getenv(envAppleSandboxTenants), ",")...)
		if deps.agentStore != nil {
			meterUsage.WithAgentNames(deps.agentStore)
		}
		if deps.packLedger != nil {
			meterUsage.WithPacks(deps.packLedger, deps.packCatalog).WithRequests(deps.packRequests)
		}
		if deps.appleAccounts != nil {
			meterUsage.WithApple(deps.appleAccounts)
		}
		if deps.googleBilling {
			meterUsage.WithGoogle()
		}
		meterUsage.WithSold(sold)
		if deps.accessStore != nil {
			meterUsage.WithGroups(deps.accessStore)
		}
		if deps.memberStore != nil {
			meterUsage.WithPeople(deps.memberStore)
		}
		if deps.meter != nil {
			meterUsage.WithVoice(deps.meter)
		}
		meterUsage.Register(authed)
		// What each channel sells this account now, in the reader's language (GET /v1/offering): the plan screens
		// of the apps on the phones, the iPad and the desktop.
		offer := handlers.NewOfferingHandler(deps.tenantStore, deps.packCatalog, deps.logger).WithSwitches(sold).
			WithTiers(tiersOn).WithTierChanges(tierChanges).WithWebPrices(deps.webAmounts)
		offer.Register(authed)
		// The credits each run of a taf or of Coach used: kept from its
		// runtime's report, read as the tasks are.
		credits := handlers.NewCreditsHandler(deps.tenantStore, deps.meter, deps.logger).WithOwnUse(ownUse).WithCreditDays(deps.meter).
			WithCatalog(deps.packCatalog).WithRequests(deps.packRequests, deps.alertNotifier).WithTiers(tiersOn).WithWebPrices(deps.soloPrices, deps.packPrices).WithSold(sold)
		if deps.creditLedger != nil {
			credits.WithCreditPacks(deps.creditLedger)
			// Both ledgers say what an account bought: a pack sold once
			// per account is offered until then.
			if b, ok := deps.creditLedger.(packs.BoughtRead); ok {
				credits.WithBought(b)
				meterUsage.WithBought(b)
				offer.WithBought(b)
			}
		}
		if deps.agentStore != nil {
			credits.WithAgentNames(deps.agentStore)
		}
		// A change to the voice setting records the period's spend past the credits, as a raise does.
		meterUsage.WithBalance(credits.BalanceNow)
		// A raise of the spend limit, or voice let into it, is emailed to everyone who manages billing on the account.
		if mn, ok := deps.customerNotifier.(notify.MembershipNotifier); ok && deps.customerNotifier != nil && deps.ownerEmail != nil && deps.memberStore != nil {
			changeMail := handlers.NewBillingChangeMail(deps.memberStore, owneremail.NewClerkEmailLookup(), mn, deps.logger)
			credits.WithBillingChangeMail(changeMail)
			meterUsage.WithBillingChangeMail(changeMail)
		}
		phoneLines.Credits = credits
		credits.Register(authed)
		// A voice call's hold, made with its session from these credits, and
		// its open, check, settle and extend, whose credential is the hold's key.
		if deps.meter != nil {
			voiceMeter := handlers.NewVoiceMeter(credits, deps.meter)
			if deviceAuth != nil {
				deviceAuth.WithVoiceHolds(voiceMeter)
			}
			handlers.NewVoiceHoldsHandler(deps.meter, deps.logger).WithExtend(voiceMeter, sessionRenewer(deps.devSessionStore)).RegisterPublic(mux)
			// A hosted browser session's hold, asked by planque with the
			// account's connector key before the session starts, and its
			// settle, whose credential is the hold's key.
			browser := handlers.NewBrowserHoldsHandler(credits, deps.meter, deps.logger)
			browser.Register(authed)
			browser.RegisterPublic(mux)
		}
		// What each channel sells the account now, as GET /v1/offering
		// answers it, for Coach: the permit KIFF issued for Coach's tool
		// call is the credential, as for its credits read.
		if runGrants != nil && deps.permitTargets != nil {
			(&handlers.CoachOffering{Grants: runGrants, Targets: deps.permitTargets, Offering: offer}).Register(mux)
		}
	}

	if deps.mandateStore != nil {
		mandatesHandler := handlers.NewMandatesHandler(deps.mandateStore, deps.domainSource,
			handlers.WithMandatesTenants(deps.tenantStore),
			handlers.WithMandatesLogger(deps.logger),
			handlers.WithMandatesAgents(deps.agentStore),
			handlers.WithMandatesAccess(deps.accessStore),
			handlers.WithMandatesMemberships(deps.memberStore),
			handlers.WithMandatesHoldAlert(holdAlert),
			handlers.WithMandatesCardChangeNotice(members.NoticeCardChange),
			handlers.WithMandatesToolOutcomes(toolOutcomes(deps)),
			handlers.WithMandatesToolTitles(gatewayTitles(deps)),
			// KIFF_TOTALS_FOR_ACTIONS=on: a Card total may count only some
			// actions' calls. Off until every reader of Cards reads them.
			handlers.WithTotalsForActions(os.Getenv("KIFF_TOTALS_FOR_ACTIONS") == "on"),
			handlers.WithMandatesProofTestKeys(deps.proofTestKeys, deps.proofTestTenants),
			handlers.WithMandatesPermitTargets(deps.permitTargets),
			handlers.WithMandatesAlerts(deps.alertNotifier),
			handlers.WithMandatesCoachTools(strings.TrimSpace(os.Getenv(envCoachURL)) != ""),
			handlers.WithMandatesAgentDrafts(deps.agentDrafts, deps.apiKeyStore),
			handlers.WithMandatesApproved(deps.approved),
			handlers.WithMandatesStarts(deps.starts),
			handlers.WithMandatesRunGrants(runGrants),
			mandatesClaimSeal(deps),
			handlers.WithMandatesCalls(callsReader(deps.decisionsReader)),
			mandatesPurchaseHolds(deps),
			mandatesAsks(deps),
			handlers.WithMandatesSignedRequests(deps.signedRequests),
			handlers.WithMandatesPurchaseCountry(purchaseAvailability(deps)),
			handlers.WithMandatesCardPays(paysByCard(os.Getenv)),
			handlers.WithMandatesSetupReads(setupReadDeps(deps, memberSvc)),
			handlers.WithMandatesApprovalWindows(deps.devSessionStore, deps.windows),
			handlers.WithMandatesApprovalPasskeys(deps.passkeys),
			handlers.WithMandatesApprovalChecks(deps.approvalChecks),
			handlers.WithMandatesPasskeys(deps.passkeys, deps.passkeyRP),
			handlers.WithMandatesOwnUse(ownUse),
			handlers.WithMandatesAppBaseURL(deps.appBaseURL),
		)
		mandatesHandler.Register(authed)
		// A purchase or a sealed fill is answered on the phone, never asked for.
		if asksHandler != nil {
			asksHandler.WithPhoneOnly(mandatesHandler)
			mandatesHandler.AskingForVersions(asksHandler.AsksForVersions)
		}
		if builtMandates != nil {
			builtMandates(mandatesHandler, asksHandler)
		}
		mandatesHandler.RegisterExternalApprover(mux)
		mandatesHandler.RegisterAgentDraftClaim(mux)
		// The held-action email says the call as the apps do.
		if proposalsHandler != nil {
			proposalsHandler.SetHeldWords(mandatesHandler)
		}
	}

	handlers.NewAgentsHandler(deps.agentStore,
		handlers.WithAgentsSources(deps.mandateStore, deps.apiKeyStore, deps.guardStore),
		handlers.WithAgentsAccess(deps.accessStore),
		handlers.WithAgentsUnshare(accessHandler.RemoveAgentGrants),
		handlers.WithAgentsStarts(deps.starts),
		handlers.WithAgentsLogger(deps.logger),
	).Register(authed)
	accessHandler.Register(authed)
	if runGrants != nil {
		runGrants.Register(authed)
		// Reading another person's work goes through KIFF, recorded first.
		(&handlers.Oversight{Grants: runGrants}).Register(authed)
	}

	if deps.guardStore != nil {
		handlers.NewGuardHandler(deps.guardStore,
			handlers.WithGuardLogger(deps.logger),
		).Register(authed)
	}

	// Governed-surface coverage (GET /v1/guard/coverage). Joins the
	// tool catalog connected runtimes push against the tenant's
	// activated controls, so "what can our agents do that nothing
	// governs?" is answerable before any control is authored. The
	// decisions reader is optional and adds the drift join; without it
	// the report is coverage-only and says so. NewCoverageHandler
	// returns nil unless both required stores are wired, so the route
	// is absent rather than half-informed.
	if deps.guardStore != nil && deps.controlStore != nil {
		covOpts := []handlers.CoverageOption{handlers.WithCoverageLogger(deps.logger)}
		if deps.decisionsReader != nil {
			covOpts = append(covOpts, handlers.WithCoverageDecisions(deps.decisionsReader))
		}
		handlers.NewCoverageHandler(deps.guardStore, deps.controlStore, covOpts...).Register(authed)
	}

	// What share of an agent's proposed actions needed nobody (the
	// review ratio). Read-only, and it runs no query the system did
	// not already run — the same window-complete per-outcome count the
	// Control Room header reads. NewReviewRatioHandler returns nil
	// without a decisions reader, so the route is absent rather than
	// answering from nothing.
	if deps.decisionsReader != nil {
		handlers.NewReviewRatioHandler(deps.decisionsReader,
			handlers.WithReviewRatioLogger(deps.logger),
			handlers.WithReviewRatioTenants(deps.tenantStore),
		).Register(authed)
	}

	// Operator console cross-tenant read surface +
	// control-plane mutations. Mounted only when the
	// operator allow-list is non-empty and the required stores are
	// wired; NewOpsHandler returns nil otherwise and Register is a
	// no-op. The handler re-checks the allow-list per request (the API
	// gate is the real boundary) and returns 404 to non-operators.
	// WithOpsControlPlane adds suspend/unsuspend + the audit log when
	// the operator-audit store is available.
	opsOpts := []handlers.OpsOption{}
	if deps.operatorAudit != nil {
		opsOpts = append(opsOpts, handlers.WithOpsControlPlane(deps.operatorAudit, deps.runtimeResetter))
		if deps.creditLedger != nil {
			// Bonus credits: audited like the other mutations.
			opsOpts = append(opsOpts, handlers.WithOpsBonusCredits(deps.creditLedger))
		}
	}
	if deps.operatorAlerts != nil {
		opsOpts = append(opsOpts, handlers.WithOpsAlertQueue(deps.operatorAlerts))
	}
	// Atomic state-change+audit mutator. Postgres-backed when
	// a pool is available; otherwise the handler defaults to its
	// in-memory mutator (same no-mutation-without-audit guarantee).
	if deps.pool != nil {
		opsOpts = append(opsOpts, handlers.WithOpsMutator(handlers.NewPostgresOpsMutator(deps.pool)))
	}
	// Reset store billing resets only the accounts whose store test purchases
	// count, read from the same settings as the App Store's and Play's processors.
	opsOpts = append(opsOpts, handlers.WithOpsStoreTestAccounts(append(strings.Split(os.Getenv(envAppleSandboxTenants), ","),
		strings.Split(os.Getenv(envGoogleTestTenants), ",")...)...))
	// Customer notifications wired only when both the resolver and a
	// real notifier exist (Resend configured) — avoids pointless Clerk
	// lookups when email is disabled.
	if deps.ownerEmail != nil && deps.customerNotifier != nil {
		opsOpts = append(opsOpts, handlers.WithOpsNotifications(deps.ownerEmail, deps.customerNotifier, deps.logger))
	}
	// Support-ticket triage: operators read/answer/close tickets
	// from the console when a support store is wired.
	if deps.supportStore != nil {
		opsOpts = append(opsOpts, handlers.WithOpsSupport(deps.supportStore, deps.appBaseURL))
	}
	// Each account's API keys by prefix, and its runs and credits from the
	// run ledger, with the consumption table (ops round, batch 1).
	var opsRuns handlers.OpsRunDays
	if deps.meter != nil {
		opsRuns = deps.meter
	}
	opsOpts = append(opsOpts, handlers.WithOpsAccounts(deps.apiKeyStore, opsRuns))
	opsOpts = append(opsOpts, handlers.WithOpsDeletionKick(deps.deletionKicks.Kick))
	// The kill switches: operators list and flip them (audited), and every
	// signed-in caller reads them (GET /v1/switches).
	if sw != nil && deps.operatorAudit != nil {
		opsOpts = append(opsOpts, handlers.WithOpsSwitches(sw))
		handlers.Switches{Store: sw}.Register(authed)
	}
	commercePictures(authed, deps)
	// The integration proofs' monitoring page and replay. The events'
	// reader (the private reports bucket) isn't wired yet, so the replay
	// shows each run's summary and checks.
	opsOpts = append(opsOpts, handlers.WithOpsProofs(deps.proofStore, nil, proofReleaseAnyway()),
		handlers.WithOpsProofTestKeys(deps.proofTestKeys))
	// Money writes (bonus credits, rates): the money operators only, each
	// approved with their passkey; none named, no one.
	opsOpts = append(opsOpts, handlers.WithOpsMoney(parseOperatorSubjects(os.Getenv(envOpsMoneySubjects)), deps.passkeys, deps.signedRequests, deps.at.OpsPasskeys(deps.appBaseURL)))
	// An account's rate, set and ended in /ops behind ops_discounts, kept
	// only in Postgres and charged only through Stripe.
	if deps.pool != nil && deps.stripe != nil && sw != nil && deps.operatorAudit != nil {
		rates := &switches.Reader{Store: sw}
		discountsOn := func(ctx context.Context) bool { return rates.On(ctx, switches.OpsDiscounts) }
		opsOpts = append(opsOpts, handlers.WithOpsDiscounts(ratesStore(deps), deps.stripe, deps.soloPrices, deps.packPrices, discountsOn))
	}
	handlers.NewOpsHandler(
		deps.operatorSubjects,
		deps.tenantStore, deps.usageStore, deps.receiptStore,
		deps.decisionsReader, deps.postureReader, deps.alertDeliveries,
		opsOpts...,
	).Register(authed)

	// the governance-roles design's capability table sits between authentication and every
	// handler: a person's role is checked for each route before the
	// handler runs. Keys pass through to their handlers' own checks.
	policy := auth.DefaultRoutePolicy()
	if deps.windows != nil {
		policy.WithWindows(deps.windows)
	}
	if deps.signedRequests != nil {
		policy.WithSignedRequests(deps.signedRequests)
	}
	if deps.passkeys != nil {
		policy.WithPasskeys(deps.passkeys, deps.passkeyRP)
	}
	if deps.asks != nil {
		policy.WithAsks(asks.Closer{Store: deps.asks})
	}
	if asksHandler != nil {
		policy.WithGoOn(asksHandler.GoOn)
	}
	// Mark: the route authed matches reaches the request log, through the
	// middlewares that copy the request.
	policed := policy.Wrap(requestlog.Mark(authed))
	// Each signed-in person's app language, kept for the emails KIFF
	// writes them later (personlang; kiff/tafs/docs/languages.md).
	if deps.tenantStore != nil {
		policed = (&personlang.Recorder{Tenants: deps.tenantStore, Logger: deps.logger}).Wrap(policed)
	}
	mux.Handle("/v1/", requestlog.Asked(authed, mw.Wrap(policed)))
	mux.Handle("/v1", requestlog.Asked(authed, mw.Wrap(policed)))

	return mux
}

func buildGuardStore(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) (guard.Store, error) {
	if pool == nil {
		logger.Info("guard connection store: in-memory mode (no Postgres); connections reset on restart")
		return guard.NewMemoryStore(), nil
	}
	if err := guard.ApplySchema(ctx, pool); err != nil {
		return nil, fmt.Errorf("apply guard connections schema: %w", err)
	}
	logger.Info("guard connection store: Postgres-backed (cloud_meta.guard_connections)")
	return guard.NewPostgresStore(pool), nil
}

// buildUsageStore returns the cloud's tenant_usage Store: Postgres
// when pool is set (production), in-memory otherwise (tests / dev).
// The schema is applied here so missing migrations don't surface
// as a query failure on the first request.
func buildUsageStore(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) (usage.Store, func(), error) {
	if pool == nil {
		logger.Info("usage store: in-memory mode (no Postgres); counters reset on restart")
		return usage.NewMemoryStore(), func() {}, nil
	}
	if err := usage.ApplySchema(ctx, pool); err != nil {
		return nil, func() {}, fmt.Errorf("apply tenant_usage schema: %w", err)
	}
	logger.Info("usage store: Postgres-backed (cloud_meta.tenant_usage)")
	return usage.NewPostgresStore(pool), func() {}, nil
}

// buildTenantRuntime returns a tenant-runtime accessor and a close
// function. When pool is non-nil, the resolver is the production
// CloudResolver (Postgres-backed, per-tenant search_path pinning).
// When pool is nil, the resolver is the in-memory MemoryResolver
// — the binary still serves the runtime surface, but tenants must
// buildTenantRuntime returns the tenant-runtime accessor, the
// tenant store, the domain source, the executor registry, and a
// close function. The caller wires the runtime accessor into the
// runtime handler, the tenant store into the /v1/me handler, and
// the source + registry into the templates handler. When pool is
// non-nil, the resolver is the production CloudResolver
// (Postgres-backed). When pool is nil, the resolver is the
// in-memory MemoryResolver.
func buildTenantRuntime(ctx context.Context, pool *pgxpool.Pool, databaseURL string, logger *slog.Logger) (*cloudruntime.TenantRuntime, tenant.Store, domain.Source, *executors.Registry, func(), error) {
	registry := executors.DefaultRegistry()

	if pool == nil {
		// In-memory mode. Tenants and domains live in-process; the
		// binary is useful for the integration test and the
		// "no-Postgres smoke" path. No data is seeded here — that
		// is the caller's job (or the test's).
		store := tenant.NewMemoryStore()
		source := domain.NewMemorySource()
		resolver := cloudruntime.NewMemoryResolver(store, source, registry)
		logger.Info("tenant runtime: in-memory mode; seed via tenant.MemoryStore + domain.MemorySource")
		return cloudruntime.New(resolver), store, source, registry, func() {}, nil
	}

	// Postgres-backed mode. The same pool is used for cloud_meta
	// reads; per-tenant pools (search_path = kiff_t_<id>) are
	// opened lazily by CloudResolver.
	if err := domain.ApplyTenantDomainsSchema(ctx, pool); err != nil {
		return nil, nil, nil, nil, func() {}, fmt.Errorf("apply tenant_domains: %w", err)
	}
	store := tenant.NewPostgresStore(pool)
	source := domain.NewPostgresSource(pool)
	resolver := cloudruntime.NewCloudResolver(databaseURL, store, source, registry, nil)
	closer := func() { resolver.Close() }
	logger.Info("tenant runtime: Postgres-backed; CloudResolver active")
	return cloudruntime.New(resolver), store, source, registry, closer, nil
}

// storeConns is how many connections the stores' pool has: every signed call is answered on them. Unsaid, pgx takes 4 on a small
// server. The database's own sum is at runtime.AccountConns.
const storeConns = 12

// openPool dials Postgres if a URL is provided, applies the cloud's
// schemas, and returns the pool plus a close function. When no URL
// is set, returns (nil, no-op closer, nil) — callers fall back to
// in-memory stores.
func openPool(ctx context.Context, url string, logger *slog.Logger) (*pgxpool.Pool, func(), error) {
	if url == "" {
		logger.Warn("running with in-memory stores; data will not survive restart",
			slog.String("hint", "set "+envDatabaseURL+" to enable Postgres-backed persistence"),
		)
		return nil, func() {}, nil
	}
	dialCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, nil, fmt.Errorf("parse postgres config: %w", err)
	}
	cfg.MaxConns = storeConns
	pool, err := pgxpool.NewWithConfig(dialCtx, cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("connect postgres: %w", err)
	}
	if err := pool.Ping(dialCtx); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("ping postgres: %w", err)
	}
	if err := tenant.ApplyCloudMeta(dialCtx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("apply cloud_meta: %w", err)
	}
	// Backfill redaction_salt on any pre-existing tenants.
	// Idempotent — rerunning on a fully-backfilled table is a
	// no-op. The legacy receipts those tenants anchored before the
	// salt landed remain verifiable against their unsalted leaves;
	// any *new* anchor under the same tenant uses the salted form.
	//
	// Precondition: the redaction_salt column must exist on
	// cloud_meta.tenants. ApplyCloudMeta above guarantees that
	// (the ALTER TABLE ... ADD COLUMN IF NOT EXISTS clause is
	// part of the embedded SQL). Any future schema work that
	// ALTERs cloud_meta.tenants must run before this call, not
	// between this call and ApplyCloudMeta.
	if updated, err := tenant.BackfillRedactionSalts(dialCtx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("backfill redaction salts: %w", err)
	} else if updated > 0 {
		logger.Info("redaction salt backfill",
			slog.Int("tenants_updated", updated),
		)
	}
	if err := auth.ApplyAPIKeysSchema(dialCtx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("apply api_keys: %w", err)
	}
	if n, err := auth.BackfillSetupReader(dialCtx, pool); err != nil {
		pool.Close()
		return nil, nil, err
	} else if n > 0 {
		logger.Info("setup_reader backfill", slog.Int64("keys", n))
	}
	repaired, err := auth.RepairSetupKeys(dialCtx, pool)
	if err != nil {
		pool.Close()
		return nil, nil, err
	}
	for _, k := range repaired {
		logger.Info("setup key narrowed to setup_reader",
			slog.String("tenant_id", k.Tenant), slog.String("key_id", k.KeyID), slog.String("agent_id", k.AgentID))
	}
	// A taf with no app's key minted as Setup's (setup_reader) goes back to a taf's (gateway_agent).
	noApp, err := auth.RepairNoAppKeys(dialCtx, pool)
	if err != nil {
		pool.Close()
		return nil, nil, err
	}
	for _, k := range noApp {
		logger.Info("no-app taf key narrowed to gateway_agent",
			slog.String("tenant_id", k.Tenant), slog.String("key_id", k.KeyID), slog.String("agent_id", k.AgentID))
	}
	if len(noApp) > 0 {
		logger.Info("no-app taf keys repaired", slog.Int("keys", len(noApp)))
	}
	if err := auth.ApplyDeveloperSessionsSchema(dialCtx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("apply developer_sessions: %w", err)
	}
	if err := auth.ApplyDevicesSchema(dialCtx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("apply approval_devices: %w", err)
	}
	if err := appsignin.ApplyConsentsSchema(dialCtx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("apply app_terms_consents: %w", err)
	}
	if err := codesignin.ApplySchema(dialCtx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("apply code sign-in: %w", err)
	}
	if err := auth.ApplyPairingsSchema(dialCtx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("apply pairings: %w", err)
	}
	if err := auth.ApplyPasskeysSchema(dialCtx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("apply passkeys: %w", err)
	}
	if err := auth.ApplyDeviceSignInsSchema(dialCtx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("apply device_sign_ins: %w", err)
	}
	// Phones signed in before get their device record (idempotent).
	if n, err := auth.LinkLegacyDevices(dialCtx, pool, time.Now()); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("link phones to their devices: %w", err)
	} else if n > 0 {
		slog.Default().Info("devices: linked phones signed in before device names", slog.Int("count", n))
	}
	if err := auth.ApplySignedRequestsSchema(dialCtx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("apply signed_requests: %w", err)
	}
	if err := auth.ApplyWindowsSchema(dialCtx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("apply approval_windows: %w", err)
	}
	if err := auth.ApplyApprovalChecksSchema(dialCtx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("apply approval_checks: %w", err)
	}
	if err := oauth.ApplySchema(dialCtx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("apply oauth: %w", err)
	}
	if err := auth.ApplyWalletsSchema(dialCtx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("apply wallets: %w", err)
	}
	if err := receipt.ApplySchema(dialCtx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("apply receipts: %w", err)
	}
	return pool, func() { pool.Close() }, nil
}

// openLockPool builds the dedicated pool the proposal idempotency
// advisory lock runs on. It is separate from the main
// cloud_meta pool so a lock held across the dedup+limit+evaluate
// critical section can never starve the limiter/stores of a
// connection on the main pool — the deadlock the review
// caught. These connections only execute pg_advisory_lock /
// pg_advisory_unlock, so the pool is small; MaxConns bounds how
// many distinct keys can hold or block on a lock at once (excess
// callers queue in Go for a lock-pool connection rather than
// deadlocking). The background jobs take their turns on it too
// (turnPool). Returns (nil, no-op, nil) when no database URL is
// set so the binary's in-memory mode skips the lock entirely.
func openLockPool(ctx context.Context, url string) (*pgxpool.Pool, func(), error) {
	if url == "" {
		return nil, func() {}, nil
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, nil, fmt.Errorf("parse lock pool config: %w", err)
	}
	cfg.MaxConns = 16
	dialCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(dialCtx, cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("connect lock pool: %w", err)
	}
	if err := pool.Ping(dialCtx); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("ping lock pool: %w", err)
	}
	return pool, func() { pool.Close() }, nil
} // buildStores returns concrete API-key + wallet stores, either
// Postgres-backed (when pool != nil) or in-memory.
// buildDeveloperSessionStore returns the Postgres-backed developer-
// session store in production (durable + per-device revocable) or the
// in-memory store when there is no pool (local/dev/tests). The
// developer_sessions schema is applied by the pool opener.
// buildOAuthServer is the gateway-OAuth design's authorization server, or nil when there
// is no database or no consent page origin.
func buildOAuthServer(deps routerDeps, app *appsignin.Handler) *oauth.Server {
	if deps.pool == nil || deps.appBaseURL == "" {
		return nil
	}
	cfg := oauth.Config{
		Issuer:        envOr(envOAuthIssuer, "https://api.kiff.dev"),
		Resource:      envOr(envOAuthResource, "https://mcp.kiff.dev/mcp"),
		ConsentURL:    strings.TrimRight(deps.appBaseURL, "/") + "/oauth/consent",
		RedirectHosts: splitHosts(envOr(envOAuthRedirectHosts, "claude.ai,claude.com,chatgpt.com")),
		// Claude identifies itself with a document on claude.ai, so it
		// never registers (CIMD).
		MetadataHosts: splitHosts(envOr(envOAuthMetadataHosts, "claude.ai")),
		// Anthropic's outbound range, should Claude fall back to registering.
		SharedNets: splitNets(deps.logger, envOr(envOAuthSharedNets, "160.79.104.0/21")),
	}
	opts := []oauth.Option{oauth.WithLogger(deps.logger)}
	if app != nil {
		opts = append(opts, oauth.WithAppSignIn(appsignin.ClientID, app.Authorize))
	}
	// Consent binds the key only to an agent the account has:
	// the same agents GET /v1/me/agents shows.
	if known := handlers.NewAgentsHandler(deps.agentStore,
		handlers.WithAgentsSources(deps.mandateStore, deps.apiKeyStore, deps.guardStore),
		handlers.WithAgentsLogger(deps.logger)); known != nil {
		opts = append(opts, oauth.WithAgentCheck(known.Known))
		// "A new agent for this app" (Amendment 1, A5): refuse any name the
		// account already uses, recorded or implicit, then record it.
		if store := deps.agentStore; store != nil {
			opts = append(opts, oauth.WithAgentCreator(func(ctx context.Context, tenantID, agentID, createdBy string) error {
				if used, err := known.Known(ctx, tenantID, agentID); err != nil {
					return err
				} else if used {
					return oauth.ErrAgentExists
				}
				err := store.Create(ctx, agents.Agent{TenantID: tenantID, ID: agentID, CreatedAt: time.Now().UTC(), CreatedBy: createdBy})
				if errors.Is(err, agents.ErrExists) {
					return oauth.ErrAgentExists
				}
				return err
			}))
		}
	}
	if deps.memberStore != nil {
		opts = append(opts, oauth.WithGranterActive(oauth.MemberGranterActive(deps.memberStore.Latest)))
	}
	return oauth.New(oauth.NewStore(deps.pool), deps.apiKeyStore, cfg, opts...)
}

// buildAppSignIn is the tafs apps' sign-in (package appsignin), or nil with
// no web origin for its page. Off unless KIFF_APP_SIGNIN is "on", or "test"
// for the tenants in KIFF_APP_SIGNIN_TENANTS.
func buildAppSignIn(deps routerDeps) *appsignin.Handler {
	if deps.appBaseURL == "" {
		return nil
	}
	on, test := appsignin.Switch(os.Getenv(envAppSignIn))
	opts := []appsignin.Option{appsignin.WithTermsVersion(envOr(envAppTermsVersion, appsignin.DefaultTermsVersion)), appsignin.WithTafsWeb(deps.at.TafsWeb)}
	if test {
		opts = append(opts, appsignin.WithOnlyTenants(splitList(os.Getenv(envAppSignInTenants))))
	}
	if deps.stepUp != nil {
		// The sheet's approve is the sign-in itself, so a code sign-in made
		// for this request passes it (codesignin README).
		opts = append(opts, appsignin.WithStepUp(deps.stepUp.WithoutCodeCheck()))
	}
	if deps.tenantStore != nil {
		opts = append(opts, appsignin.WithAccountStates(tenant.ErasingAccounts{Store: deps.tenantStore}))
	}
	return appsignin.New(on, strings.TrimRight(deps.appBaseURL, "/")+"/sign-in/app", opts...)
}

func splitHosts(s string) []string {
	var out []string
	for _, h := range strings.Split(s, ",") {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			out = append(out, h)
		}
	}
	return out
}

// splitNets parses comma-separated CIDRs, skipping and logging bad ones.
func splitNets(logger *slog.Logger, s string) []netip.Prefix {
	var out []netip.Prefix
	for _, h := range splitHosts(s) {
		p, err := netip.ParsePrefix(h)
		if err != nil {
			logger.Warn("ignoring invalid network", "env", envOAuthSharedNets, "value", h)
			continue
		}
		out = append(out, p.Masked())
	}
	return out
}

func buildDeviceStore(pool *pgxpool.Pool) auth.DeviceStore {
	if pool == nil {
		return auth.NewMemoryDeviceStore()
	}
	return auth.NewPostgresDeviceStore(pool)
}

func buildPairingStore(pool *pgxpool.Pool) auth.PairingStore {
	if pool == nil {
		return auth.NewMemoryPairingStore()
	}
	return auth.NewPostgresPairingStore(pool)
}

func buildPasskeyStore(pool *pgxpool.Pool) auth.PasskeyStore {
	if pool == nil {
		return auth.NewMemoryPasskeyStore()
	}
	return auth.NewPostgresPasskeyStore(pool)
}

func buildDeveloperSessionStore(pool *pgxpool.Pool) auth.DeveloperSessionStore {
	if pool == nil {
		return auth.NewMemoryDeveloperSessionStore()
	}
	return auth.NewPostgresDeveloperSessionStore(pool)
}

// buildSignedRequests keeps the record of a phone's signed setup calls in
// Postgres when there is a pool, so a replay is refused after a restart and
// by every process; in memory otherwise.
func buildSignedRequests(pool *pgxpool.Pool) auth.SignedRequests {
	if pool == nil {
		return auth.NewMemorySignedRequests()
	}
	return auth.NewPostgresSignedRequests(pool)
}

func buildApprovalCheckStore(pool *pgxpool.Pool) auth.ApprovalCheckStore {
	if pool == nil {
		return auth.NewMemoryApprovalCheckStore()
	}
	return auth.NewPostgresApprovalCheckStore(pool)
}

func buildWindowStore(pool *pgxpool.Pool) auth.WindowStore {
	if pool == nil {
		return auth.NewMemoryWindowStore()
	}
	return auth.NewPostgresWindowStore(pool)
}

func buildStores(_ context.Context, pool *pgxpool.Pool) (auth.APIKeyStore, auth.WalletNonceStore, auth.WalletStore, error) {
	if pool == nil {
		return auth.NewMemoryAPIKeyStore(), auth.NewMemoryWalletNonceStore(), auth.NewMemoryWalletStore(), nil
	}
	return auth.NewPostgresAPIKeyStore(pool),
		auth.NewPostgresWalletNonceStore(pool),
		auth.NewPostgresWalletStore(pool), nil
}

// buildReceiptStore returns a receipt.Store backed by Postgres
// when pool is set, in-memory otherwise. The schema is applied in
// openPool alongside the other cloud_meta DDL so a fresh checkout
// starts up cleanly.
func buildReceiptStore(pool *pgxpool.Pool) receipt.Store {
	if pool == nil {
		return receipt.NewMemoryStore()
	}
	return receipt.NewPostgresStore(pool)
}

// buildResolver returns the ActorResolver wired for the configured
// auth mode.
//
//	stub mode: in-memory MapResolver seeded with KIFF_STUB_SUBJECTS
//	           under KIFF_DEMO_TENANT_ID (or "demo-tenant" by
//	           default). Suitable for tests and local development.
//
//	clerk mode + nil ensurer: in-memory MapResolver seeded with
//	           KIFF_STUB_SUBJECTS under the demo tenant. Used when
//	           Postgres isn't available (no real subject→tenant
//	           table to back the lazy path); fixture subjects keep
//	           local-clerk smoke runs working through the API-key
//	           path.
//
//	clerk mode + non-nil ensurer: LazyResolver auto-provisions a
//	           tenant on first sign-in via the supplied ensurer.
//	           The MapResolver is wired as a fallback so any
//	           KIFF_STUB_SUBJECTS still resolve through the
//	           fixture path (handy for ops/service identities
//	           that should not auto-provision a tenant).
//
// Returns the seeded subject list for logging.
func buildResolver(provider, demoTenant, stubSubjects string, ensurer auth.SubjectTenantEnsurer) (auth.ActorResolver, []string, error) {
	resolver := auth.NewMapResolver()
	subs := splitCSV(stubSubjects)

	switch strings.TrimSpace(provider) {
	case "", "stub":
		// Seed the configured stub subjects, plus a default
		// fixture so a fresh checkout can hit /v1/keys with
		// "Authorization: Bearer dev-user" out of the box.
		tenantID := demoTenant
		if tenantID == "" {
			tenantID = "demo-tenant"
		}
		if len(subs) == 0 {
			subs = []string{"dev-user"}
		}
		for _, sub := range subs {
			resolver.Set(sub, actor.Actor{
				ID:          "actor-" + sub,
				Type:        actor.TypeHuman,
				DisplayName: sub,
				Roles:       []string{"admin"},
			}, tenantID)
		}
		return resolver, subs, nil

	case "clerk":
		// Seed any fixture subjects regardless of the lazy path —
		// they let API-key smoke tests work in clerk mode without
		// a Clerk JWT.
		seedTenant := demoTenant
		if seedTenant == "" {
			seedTenant = "demo-tenant"
		}
		for _, sub := range subs {
			resolver.Set(sub, actor.Actor{
				ID:          "actor-" + sub,
				Type:        actor.TypeService,
				DisplayName: sub,
				Roles:       []string{"operator"},
			}, seedTenant)
		}

		if ensurer != nil {
			// Production path: subject→tenant resolution goes
			// through the cloud_meta.subject_tenants table; fixture
			// subjects fall through to the MapResolver.
			return auth.NewLazyResolver(ensurer, auth.WithFallback(resolver)), subs, nil
		}

		// Postgres-less clerk mode (uncommon — typically dev only).
		// The auth middleware will return 401 for any subject not
		// pre-seeded into stubSubjects.
		if demoTenant == "" {
			return nil, nil, fmt.Errorf("env var %s is required when %s=clerk and Postgres is not configured (the lazy resolver needs cloud_meta to auto-provision tenants; without it, a demo tenant is the only fallback)", envDemoTenant, envAuthProv)
		}
		return resolver, subs, nil

	default:
		return nil, nil, fmt.Errorf("%w: %q", auth.ErrProviderUnsupported, provider)
	}
}

// buildProvider picks the auth.Provider based on env. Fails-fast in
// Clerk mode when CLERK_SECRET_KEY is unset — the SDK will read the
// env var itself on first use, but we want a clean error at startup
// rather than a confusing 401 on the first request.
func buildProvider(provider, clerkSecret string, mapResolver auth.ActorResolver) (auth.Provider, auth.ProviderName, error) {
	switch strings.TrimSpace(provider) {
	case "", "stub":
		stubBacking, ok := mapResolver.(*auth.MapResolver)
		if !ok {
			return nil, "", fmt.Errorf("stub provider requires *auth.MapResolver, got %T", mapResolver)
		}
		return auth.NewStubProvider(stubBacking), auth.ProviderStub, nil
	case "clerk":
		if strings.TrimSpace(clerkSecret) == "" {
			return nil, "", fmt.Errorf("env var %s is required when %s=clerk", envClerkSecret, envAuthProv)
		}
		// The clerk-sdk-go/v2 library uses a package-level secret
		// configured via clerk.SetKey; it does not auto-read the
		// environment. We propagate the env value into the SDK's
		// global once at startup. Tests that exercise the SDK with
		// a different key (live integration test) call SetKey
		// themselves; the last write wins, which is fine for v0.1.
		clerksdk.SetKey(clerkSecret)
		return auth.NewClerkSessions(), auth.ProviderClerk, nil
	default:
		return nil, "", fmt.Errorf("%w: %q", auth.ErrProviderUnsupported, provider)
	}
}

// newLogger returns a JSON or text slog.Logger based on KIFF_LOG_FORMAT.
func newLogger(format string) *slog.Logger {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "text":
		return slog.New(slog.NewTextHandler(os.Stdout, nil))
	default:
		return slog.New(slog.NewJSONHandler(os.Stdout, nil))
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func splitCSV(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := parts[:0]
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ─── Receipt pipeline wiring ─────────────────────────────────────

// buildReceiptPipeline returns a configured *receipt.Pipeline plus a
// short label describing the attester mode (for log attribution),
// along with a close function. Returns (nil, "disabled", noop, nil)
// when the mode resolves to disabled (default when no receipt store
// is wired, or when the operator explicitly sets
// KIFF_RECEIPT_MODE=disabled).
//
// Mode selection rule:
//   - KIFF_RECEIPT_MODE explicitly set: honor it. anchor mode
//     fails-fast at startup when the three KIFF_ANCHOR_* env vars
//     are not all present.
//   - KIFF_RECEIPT_MODE unset: infer. anchor when all three
//     KIFF_ANCHOR_* env vars are set, local otherwise. disabled
//     only when no receipt store is wired (in-memory smoke runs).
//
// The disabled mode keeps the cloud's pre-receipt behaviour
// available for callers who don't want the pipeline yet — useful
// for the AWS deploy that needs an explicit env-file flip before
// receipts start being persisted.
func buildReceiptPipeline(ctx context.Context, store receipt.Store, tenants tenant.Store, cursor receipt.DecisionCursor, logger *slog.Logger, extra ...receipt.PipelineOption) (*receipt.Pipeline, string, func(), error) {
	mode, err := resolveReceiptMode(os.Getenv(envReceiptMode), store, os.Getenv(envAnchorPrivateKey), os.Getenv(envAnchorRPCURL), os.Getenv(envAnchorContract))
	if err != nil {
		return nil, "", func() {}, err
	}

	// Shared across modes: the decision-reconcile watermark, wired
	// when Postgres is available. nil leaves ReconcileDecisions on its
	// full-scan path (correct, just unbounded).
	// extra options (settled receipts) apply to every attester mode;
	// a nil one is skipped.
	var extraOpts []receipt.PipelineOption
	for _, o := range extra {
		if o != nil {
			extraOpts = append(extraOpts, o)
		}
	}
	cursorOpt := func() []receipt.PipelineOption {
		if cursor == nil {
			return nil
		}
		return []receipt.PipelineOption{receipt.WithDecisionCursor(cursor)}
	}

	switch mode {
	case receiptModeDisabled:
		logger.Info("receipt pipeline: disabled",
			slog.String("hint", "set KIFF_RECEIPT_MODE=local or KIFF_RECEIPT_MODE=anchor to enable"),
		)
		return nil, string(mode), func() {}, nil

	case receiptModeLocal:
		wallet, err := buildAnchorWallet(os.Getenv(envAnchorPrivateKey))
		if err != nil {
			return nil, "", func() {}, fmt.Errorf("anchor wallet: %w", err)
		}
		attester := receipt.NewLocalAttester(orRandomWallet(wallet, logger), nil)
		pipeline, err := receipt.NewPipeline(store, attester, append(append([]receipt.PipelineOption{receipt.WithLogger(logger)}, cursorOpt()...), extraOpts...)...)
		if err != nil {
			return nil, "", func() {}, fmt.Errorf("local pipeline: %w", err)
		}
		logger.Info("receipt pipeline: local attester (signs only, no on-chain anchoring)")
		return pipeline, string(mode), func() {}, nil

	case receiptModeAnchor:
		wallet, err := buildAnchorWallet(os.Getenv(envAnchorPrivateKey))
		if err != nil {
			return nil, "", func() {}, fmt.Errorf("anchor wallet: %w", err)
		}
		if wallet == nil {
			// Should not happen — resolveReceiptMode validated this.
			return nil, "", func() {}, fmt.Errorf("anchor mode requires %s", envAnchorPrivateKey)
		}
		rpcURL := strings.TrimSpace(os.Getenv(envAnchorRPCURL))
		contractHex := strings.TrimSpace(os.Getenv(envAnchorContract))
		sepoliaAttester, closeSepolia, err := buildAnchorAttester(ctx, wallet, rpcURL, contractHex, tenants, receipt.NetworkBaseSepolia)
		if err != nil {
			return nil, "", func() {}, fmt.Errorf("anchor attester: %w", err)
		}

		// Optional mainnet attester for paid (mainnet-entitled)
		// tenants. Built only when the mainnet env vars are
		// set; nil otherwise, in which case mainnet-entitled tenants
		// fall back to Sepolia (honest pending) via RoutingAttester.
		mainnetAttester, closeMainnet, err := buildOptionalMainnetAttester(ctx, wallet, tenants)
		if err != nil {
			closeSepolia()
			return nil, "", func() {}, fmt.Errorf("mainnet anchor attester: %w", err)
		}
		closeAll := func() { closeSepolia(); closeMainnet() }

		// Anchor RPC hardening: wrap every on-chain attester
		// in a ThrottledAttester so the sweep paces its submits and
		// retries transient RPC failures (429, "underpriced") instead
		// of dropping receipts to the next sweep. Defaults come from
		// the receipt package; env knobs override. Done here, at the
		// outermost layer, so both the routed and default attesters
		// the pipeline holds are throttled.
		throttleOpts := anchorThrottleOptions(logger)
		defaultAttester := receipt.NewThrottledAttester(sepoliaAttester, throttleOpts...)
		var routedMainnet receipt.Attester
		if mainnetAttester != nil {
			routedMainnet = receipt.NewThrottledAttester(mainnetAttester, throttleOpts...)
		}

		opts := []receipt.PipelineOption{receipt.WithLogger(logger)}
		opts = append(opts, cursorOpt()...)
		opts = append(opts, extraOpts...)
		// Per-tenant chain routing: resolve each tenant's rung from
		// its plan (tenant.PlanFor.AnchorChain) and anchor on the
		// matching chain. Needs the tenant store; without it the
		// pipeline uses the single Sepolia attester for everyone.
		if tenants != nil {
			routing := receipt.NewRoutingAttester(
				planChainTierResolver{store: tenants},
				defaultAttester, routedMainnet, logger,
			)
			opts = append(opts, receipt.WithAttesterResolver(routing))
		}
		pipeline, err := receipt.NewPipeline(store, defaultAttester, opts...)
		if err != nil {
			closeAll()
			return nil, "", func() {}, fmt.Errorf("anchor pipeline: %w", err)
		}
		logger.Info("receipt pipeline: anchor attester wired",
			slog.String("sepolia_rpc", rpcURL),
			slog.String("contract", contractHex),
			slog.String("wallet", strings.ToLower(wallet.Address().Hex())),
			slog.Bool("mainnet_enabled", mainnetAttester != nil),
		)
		return pipeline, string(mode), closeAll, nil

	default:
		return nil, "", func() {}, fmt.Errorf("unknown receipt mode %q", mode)
	}
}

// resolveReceiptMode applies the selection rule from the
// buildReceiptPipeline doc comment. Returns disabled when no
// receipt store is wired (the cloud's in-memory smoke path).
//
// Validates the cross-field requirement: anchor mode requires the
// three KIFF_ANCHOR_* env vars. A misconfigured anchor mode is
// fatal at startup rather than silently degrading to local —
// otherwise an operator sets anchor in production, the env vars
// don't load for some reason, and receipts ship signed but
// unanchored without anyone noticing.
func resolveReceiptMode(raw string, store receipt.Store, anchorKey, anchorRPC, anchorContract string) (receiptMode, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "disabled":
		return receiptModeDisabled, nil
	case "local":
		if store == nil {
			return "", fmt.Errorf("%s=local requires a receipt store (set %s for Postgres-backed persistence)", envReceiptMode, envDatabaseURL)
		}
		return receiptModeLocal, nil
	case "anchor":
		if store == nil {
			return "", fmt.Errorf("%s=anchor requires a receipt store (set %s for Postgres-backed persistence)", envReceiptMode, envDatabaseURL)
		}
		if strings.TrimSpace(anchorKey) == "" || strings.TrimSpace(anchorRPC) == "" || strings.TrimSpace(anchorContract) == "" {
			return "", fmt.Errorf("%s=anchor requires %s, %s, and %s to all be set", envReceiptMode, envAnchorPrivateKey, envAnchorRPCURL, envAnchorContract)
		}
		return receiptModeAnchor, nil
	case "":
		// Inferred. No receipt store → disabled. All three anchor
		// env vars set → anchor. Otherwise → local.
		if store == nil {
			return receiptModeDisabled, nil
		}
		if strings.TrimSpace(anchorKey) != "" && strings.TrimSpace(anchorRPC) != "" && strings.TrimSpace(anchorContract) != "" {
			return receiptModeAnchor, nil
		}
		return receiptModeLocal, nil
	default:
		return "", fmt.Errorf("unknown %s value %q (expected disabled, local, or anchor)", envReceiptMode, v)
	}
}

// buildAnchorWallet returns a Wallet from the env hex, or nil when
// the env var is empty. Returns an error only when the value is set
// but malformed — empty is treated as "use local mode."
func buildAnchorWallet(hexKey string) (*anchor.Wallet, error) {
	if strings.TrimSpace(hexKey) == "" {
		return nil, nil
	}
	return anchor.NewWalletFromHex(hexKey)
}

// orRandomWallet returns w if non-nil, otherwise a freshly-generated
// random wallet (logged so the operator knows local mode is using
// an ephemeral signer).
func orRandomWallet(w *anchor.Wallet, logger *slog.Logger) *anchor.Wallet {
	if w != nil {
		return w
	}
	rand, err := anchor.NewRandomWallet()
	if err != nil {
		// Generating an ECDSA key from crypto/rand failing is a
		// process-fatal condition; signal by returning a nil wallet
		// and letting NewLocalAttester panic on first sign. In
		// practice we never see this — included here only for
		// completeness.
		logger.Error("receipt pipeline: random wallet generation failed; attestations will fail",
			slog.String("err", err.Error()),
		)
		return nil
	}
	logger.Warn("receipt pipeline: using ephemeral random wallet (local mode)",
		slog.String("address", strings.ToLower(rand.Address().Hex())),
	)
	return rand
}

// buildAnchorAttester dials the RPC, attaches to the deployed
// KiffAnchor at contractHex, and constructs the AnchorAttester. The
// returned close function disconnects the RPC on shutdown.
//
// tenants is the per-tenant salt source. Pass nil to fall
// back to unsalted leaves; production passes a tenant.Store-backed
// resolver so every receipt anchored carries the issuing tenant's
// secret.
func buildAnchorAttester(ctx context.Context, wallet *anchor.Wallet, rpcURL, contractHex string, tenants tenant.Store, network string) (*receipt.AnchorAttester, func(), error) {
	client, err := ethclient.DialContext(ctx, rpcURL)
	if err != nil {
		return nil, nil, fmt.Errorf("dial rpc: %w", err)
	}
	addr := common.HexToAddress(contractHex)
	if (addr == common.Address{}) {
		client.Close()
		return nil, nil, fmt.Errorf("zero contract address")
	}
	submitter, err := anchor.AttachAnchor(ctx, client, wallet, addr)
	if err != nil {
		client.Close()
		return nil, nil, fmt.Errorf("attach anchor: %w", err)
	}
	salts := tenantSaltResolver(tenants)
	att := receipt.NewAnchorAttester(submitter, wallet, salts, nil, nil).WithNetwork(network)
	return att, func() { client.Close() }, nil
}

// buildOptionalMainnetAttester builds the mainnet attester for the
// per-tenant routing, or returns a nil attester when the
// mainnet env vars are not set (the common case until the mainnet
// KiffAnchor is deployed). A nil return is a true nil interface so
// RoutingAttester's `mainnet != nil` check works and mainnet-entitled
// tenants fall back to Sepolia.
//
// The mainnet wallet is KIFF_ANCHOR_PRIVATE_KEY_MAINNET when set (the
// the anchoring design amendment recommends a separate real-value wallet),
// otherwise the shared anchor wallet passed in.
func buildOptionalMainnetAttester(ctx context.Context, fallbackWallet *anchor.Wallet, tenants tenant.Store) (receipt.Attester, func(), error) {
	rpcURL := strings.TrimSpace(os.Getenv(envAnchorRPCURLMainnet))
	contractHex := strings.TrimSpace(os.Getenv(envAnchorContractMainnet))
	if rpcURL == "" || contractHex == "" {
		return nil, func() {}, nil
	}
	wallet := fallbackWallet
	if mk := strings.TrimSpace(os.Getenv(envAnchorPrivateKeyMainnet)); mk != "" {
		w, err := anchor.NewWalletFromHex(mk)
		if err != nil {
			return nil, func() {}, fmt.Errorf("mainnet wallet: %w", err)
		}
		wallet = w
	}
	att, closeFn, err := buildAnchorAttester(ctx, wallet, rpcURL, contractHex, tenants, receipt.NetworkBaseMainnet)
	if err != nil {
		return nil, func() {}, err
	}
	return att, closeFn, nil
}

// planChainTierResolver adapts the tenant store + plan model into a
// receipt.ChainTierResolver. It returns the tenant's chain
// rung ("sepolia"/"mainnet") from tenant.PlanFor; the routing
// attester maps that to the right submitter. Server-controlled: the
// rung comes from the plan on the tenant row, never from the caller.
type planChainTierResolver struct {
	store tenant.Store
}

func (r planChainTierResolver) ChainTierFor(ctx context.Context, tenantID string) (string, error) {
	t, err := r.store.Get(ctx, tenantID)
	if err != nil {
		return "", err
	}
	return string(tenant.PlanFor(t).AnchorChain), nil
}

// tenantSaltResolver adapts a tenant.Store into a
// receipt.SaltResolver. Returns nil when tenants is nil so callers
// can stay on the unsalted path during local development.
//
// A tenant lookup that fails returns the error to the attester,
// which fails the attestation rather than silently falling back to
// unsalted (the failure case for "tenant not found" is rare enough —
// receipts are produced for active tenants — that we'd rather catch
// it loudly than silently corrupt the salt boundary).
//
// A tenant whose redaction_salt is still NULL after backfill is
// treated as "anchor unsalted" — the legacy compat path. The salt
// resolver returns nil bytes; AnchorAttester observes
// !HasRedactionSalt and constructs an unsalted batch.
func tenantSaltResolver(tenants tenant.Store) receipt.SaltResolver {
	if tenants == nil {
		return nil
	}
	return receipt.SaltResolverFunc(func(ctx context.Context, tenantID string) ([]byte, error) {
		t, err := tenants.Get(ctx, tenantID)
		if err != nil {
			return nil, fmt.Errorf("look up tenant %s: %w", tenantID, err)
		}
		if !t.HasRedactionSalt() {
			return nil, nil
		}
		return t.RedactionSalt, nil
	})
}

// parseAnchorInterval parses the env value as a Go duration. Empty
// or malformed → fallback. "0" or "0s" → returns 0 (loop disabled).
func parseAnchorInterval(raw string, fallback time.Duration) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return fallback
	}
	return d
}

// parseOperatorSubjects splits the comma-separated KIFF_OPS_SUBJECTS
// value into a trimmed, non-empty slice. Empty input yields nil (the
// operator surface stays unmounted).
func parseOperatorSubjects(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// anchorThrottleOptions builds the ThrottledAttester option set for
// the anchor attesters from the optional env knobs. With both
// unset it returns just the logger option, leaving the receipt
// package defaults (750ms spacing, 5 retries, 1s→30s backoff) in
// place. A blank/malformed value falls back to the default for that
// knob rather than failing startup — the hardening is best-effort
// tuning, not a correctness gate.
func anchorThrottleOptions(logger *slog.Logger) []receipt.ThrottleOption {
	opts := []receipt.ThrottleOption{receipt.WithThrottleLogger(logger)}

	if raw := strings.TrimSpace(os.Getenv(envAnchorSubmitInterval)); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil {
			opts = append(opts, receipt.WithThrottleInterval(d))
		} else {
			logger.Warn("anchor: ignoring malformed submit interval; using default",
				slog.String("env", envAnchorSubmitInterval),
				slog.String("value", raw),
			)
		}
	}

	if raw := strings.TrimSpace(os.Getenv(envAnchorMaxRetries)); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			// base/max 0 keep the package defaults; only the retry
			// count is overridden here.
			opts = append(opts, receipt.WithThrottleRetry(n, 0, 0))
		} else {
			logger.Warn("anchor: ignoring malformed max retries; using default",
				slog.String("env", envAnchorMaxRetries),
				slog.String("value", raw),
			)
		}
	}

	return opts
}

// tenantActiveLister adapts tenant.Store to receipt.TenantLister so
// the anchor sweep loop can walk active tenants.
type tenantActiveLister struct {
	store tenant.Store
}

// ListActiveIDs implements receipt.TenantLister.
func (l tenantActiveLister) ListActiveIDs(ctx context.Context) ([]string, error) {
	rows, err := l.store.List(ctx, tenant.ListFilter{Status: tenant.StatusActive})
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, t := range rows {
		ids = append(ids, t.ID)
	}
	return ids, nil
}

// Compile-time interface satisfaction for the anchor sweep loop.
var _ receipt.TenantLister = tenantActiveLister{}
var _ receipt.RuntimeResolver = (*cloudruntime.TenantRuntime)(nil)

// ─── Subject → tenant lazy provisioning ──────────────

// buildSubjectEnsurer constructs an auth.SubjectTenantEnsurer
// against cloud_meta.subject_tenants when Postgres is available,
// or returns nil otherwise. The lazy resolver path activates only
// when the ensurer is non-nil; in-memory deploys keep the
// MapResolver behaviour they had before.
func buildSubjectEnsurer(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) (auth.SubjectTenantEnsurer, error) {
	if pool == nil {
		return nil, nil
	}
	if err := tenant.ApplySubjectTenantsSchema(ctx, pool); err != nil {
		return nil, fmt.Errorf("apply subject_tenants schema: %w", err)
	}
	store := tenant.NewPostgresStore(pool)
	subjects := tenant.NewPostgresSubjectStore(pool)
	prov := tenant.NewProvisioner(pool, store)
	logger.Info("subject→tenant lazy resolver: enabled (cloud_meta.subject_tenants)")
	return &subjectTenantEnsurer{
		store:    store,
		prov:     prov,
		subjects: subjects,
	}, nil
}

// buildMembershipStore applies the governance-roles design schema and backfills an admin
// membership for each existing subject→tenant row when Postgres is
// available; in-memory otherwise.
func buildMembershipStore(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) (membership.Store, error) {
	if pool == nil {
		logger.Info("tenant memberships: in-memory (each tenant's first person is its admin)")
		return membership.NewMemoryStore(), nil
	}
	if err := membership.ApplySchema(ctx, pool); err != nil {
		return nil, err
	}
	n, err := membership.Backfill(ctx, pool)
	if err != nil {
		return nil, fmt.Errorf("backfill memberships: %w", err)
	}
	logger.Info("tenant memberships: Postgres-backed (cloud_meta.tenant_memberships)", slog.Int("backfilled", n))
	return membership.NewPostgresStore(pool), nil
}

// buildStepUp is the recent-sign-in check for the governance-roles design's sensitive
// changes. With Clerk it reads the token's fva claim and falls back to
// the Clerk session's creation time; the stub provider has no sign-in
// to repeat, so local runs trust it.
func buildStepUp(provider auth.ProviderName) *auth.StepUp {
	if provider != auth.ProviderClerk {
		return &auth.StepUp{TrustAll: true}
	}
	return &auth.StepUp{
		Window: auth.StepUpWindow,
		SessionCreatedAt: func(ctx context.Context, sessionID string) (time.Time, error) {
			sess, err := clerksession.Get(ctx, sessionID)
			if err != nil {
				return time.Time{}, err
			}
			return time.UnixMilli(sess.CreatedAt).UTC(), nil
		},
	}
}

// subjectTenantEnsurer adapts tenant.EnsureForSubject to the
// auth.SubjectTenantEnsurer interface. The auth package can't
// import the tenant package directly (it would create a cycle:
// tenant.Provisioner uses tenant.Store, tenant.Store uses
// auth.Identity through the resolver path); this adapter sits in
// main.go where both packages are already imported.
type subjectTenantEnsurer struct {
	store    tenant.Store
	prov     *tenant.Provisioner
	subjects tenant.SubjectStore
}

// EnsureForSubject implements auth.SubjectTenantEnsurer.
func (s *subjectTenantEnsurer) EnsureForSubject(ctx context.Context, subject string) (string, error) {
	t, err := tenant.EnsureForSubject(ctx, s.store, s.prov, s.subjects, subject)
	if err != nil {
		return "", err
	}
	return t.ID, nil
}

// Compile-time interface satisfaction.
var _ auth.SubjectTenantEnsurer = (*subjectTenantEnsurer)(nil)

// isULID returns true when s is a 26-character lowercase ULID. The
// tenant store enforces this; we mirror the check here to decide
// whether a user-supplied demo-tenant id is usable as a row id.
func isULID(s string) bool {
	if len(s) != 26 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
		case c >= 'a' && c <= 'z':
		default:
			return false
		}
	}
	return true
}

// permitRetention is how long an operation's binding is kept. Gateway
// operation ids are never reused, so the binding only has to outlive any
// retry of the same call.
// meterSyncEvery is how often calls that ended are put on their meter.
const meterSyncEvery = 30 * time.Second

// overageEvery is how often overage goes to Stripe, and seatsEvery how
// often Team's seats are checked against its people.
const (
	overageEvery = time.Minute
	seatsEvery   = 5 * time.Minute
)

const permitRetention = 30 * 24 * time.Hour

// buildPermits wires the execution-permits design execution permits. The targets store is
// always built; the issuer is nil when no signing key is configured. A
// malformed key stops the start: a deployment that means to issue permits
// must not silently issue none.
func buildPermits(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) (permit.Targets, *permit.Issuer, error) {
	var store permit.Store = permit.NewMemoryStore()
	var targets permit.Targets = permit.NewMemoryTargets()
	if pool != nil {
		if err := permit.ApplySchema(ctx, pool); err != nil {
			return nil, nil, fmt.Errorf("apply permits: %w", err)
		}
		store, targets = permit.PostgresStore{Pool: pool}, permit.PostgresTargets{Pool: pool}
	}
	raw := strings.TrimSpace(os.Getenv(envPermitSigningKey))
	if raw == "" {
		logger.Info("execution permits off", slog.String("reason", envPermitSigningKey+" unset"))
		return targets, nil, nil
	}
	key, err := permit.ParseKey(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", envPermitSigningKey, err)
	}
	others, err := permit.ParsePublicKeys(os.Getenv(envPermitPublishedKeys))
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", envPermitPublishedKeys, err)
	}
	life := permit.DefaultLifetime
	if v := strings.TrimSpace(os.Getenv(envPermitLifetime)); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < time.Second || d > permit.MaxLifetime {
			return nil, nil, fmt.Errorf("%s: a duration from 1s to %s", envPermitLifetime, permit.MaxLifetime)
		}
		life = d
	}
	go func() {
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			if n, err := store.Purge(ctx, time.Now().Add(-permitRetention)); err != nil {
				logger.Warn("permits: purge failed", slog.String("err", err.Error()))
			} else if n > 0 {
				logger.Info("permits: purged old bindings", slog.Int64("rows", n))
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	logger.Info("execution permits on", slog.String("kid", key.ID), slog.Duration("lifetime", life),
		slog.Int("published_keys", 1+len(others)), slog.Bool("postgres", pool != nil))
	return targets, &permit.Issuer{Key: key, Others: others, Store: store, Targets: targets,
		Iss: envOr(envPermitIssuer, "https://api.kiff.dev"), Lifetime: life}, nil
}

// planquesFor confirms halts with the planques at urls, asking each with
// the permit key, so a planque answers only KIFF.
func planquesFor(urls []string, issuer *permit.Issuer) *halts.Planques {
	p := &halts.Planques{URLs: urls}
	if issuer != nil {
		p.Key, p.Issuer = &issuer.Key, issuer.Iss
	}
	return p
}

// sweepEvery is how often the API scrubs the accounts whose grace window
// after deletion has ended: daily is enough for a 30-day window.
const sweepEvery = 24 * time.Hour

// startSweepExpired erases, once a day, every deleted account whose 30-day
// grace window has ended (tenant.SweepExpired): what the privacy policy
// promises after an account is deleted, with no one running a command. The
// first sweep is ten minutes after start. Each scrubbed or failed account is
// logged; a failed one is still deleted_pending and is tried the next day.
// The same daily run deletes every account's unclaimed pairings a day past
// their exp (auth.PairingKeptAfterExpiry), and logs the devices dry run
// (auth.DeviceCleanupDryRun): counts of unused and likely superseded devices,
// ending none.
func startSweepExpired(ctx context.Context, pool *pgxpool.Pool, turns turnPool, receivers []tenant.DeletionReceiver, kicks deletionKicks, logger *slog.Logger) {
	if pool == nil {
		return
	}
	startDeletionSteps(ctx, pool, turns, receivers, kicks, logger)
	store := tenant.NewPostgresStore(pool)
	prov := tenant.NewProvisioner(pool, store)
	devices := auth.NewPostgresDeviceStore(pool)
	pairings := auth.NewPostgresPairingStore(pool)
	if os.Getenv(envClerkSecret) != "" {
		// Erasure also deletes the sign-in of each person it leaves with no account.
		prov.WithIdentityEraser(codesignin.Eraser{Store: codesignin.NewPostgres(pool), Next: owneremail.NewClerkIdentityEraser()})
	}
	go func() {
		wait := 10 * time.Minute
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = sweepEvery
			onceAcross(ctx, turns, "kiff.sweep-expired", logger, func(ctx context.Context) {
				sweepExpiredOnce(ctx, store, prov, receivers, time.Now().UTC(), logger)
			})
			// Unclaimed pairings, and pairing refusals, a day past their exp, on every account: nothing reads
			// them then. A claimed one stays (auth.PairingKeptAfterExpiry).
			onceAcross(ctx, turns, "kiff.pairings-expired", logger, func(ctx context.Context) {
				n, err := pairings.DeleteExpired(ctx, time.Now().UTC().Add(-auth.PairingKeptAfterExpiry))
				if err != nil {
					logger.Error("pairings: deleting expired unclaimed failed", slog.String("err", err.Error()))
					return
				}
				logger.Info("pairings: deleted expired unclaimed", slog.Int64("count", n))
			})
			// Integration proof runs and overrides past their 60 days.
			onceAcross(ctx, turns, "kiff.proofs-expired", logger, func(ctx context.Context) {
				n, err := proofs.NewPostgresStore(pool).Sweep(ctx, time.Now().UTC().Add(-proofs.Retention))
				if err != nil {
					logger.Error("proofs: sweeping expired runs failed", slog.String("err", err.Error()))
					return
				}
				logger.Info("proofs: swept expired runs and overrides", slog.Int("count", n))
			})
			// Counts only: which devices a cleanup would end. Ending is off.
			onceAcross(ctx, turns, "kiff.devices-dry-run", logger, func(ctx context.Context) {
				if _, err := auth.DeviceCleanupDryRun(ctx, devices, time.Now().UTC(), auth.DeviceUnusedAfter, logger); err != nil {
					logger.Error("devices dry run: failed", slog.String("err", err.Error()))
				}
			})
		}
	}()
}

// proofOIDCConfig is the proof runner's OIDC settings from the environment.
func proofOIDCConfig() proofs.OIDCConfig {
	return proofs.OIDCConfig{
		Audience:   strings.TrimSpace(os.Getenv(envProofOIDCAudience)),
		Repository: strings.TrimSpace(os.Getenv(envProofOIDCRepository)),
		Ref:        strings.TrimSpace(os.Getenv(envProofOIDCRef)),
		Workflow:   strings.TrimSpace(os.Getenv(envProofOIDCWorkflow)),

		RepositoryID: strings.TrimSpace(os.Getenv(envProofOIDCRepositoryID)),
		OwnerID:      strings.TrimSpace(os.Getenv(envProofOIDCOwnerID)),
	}
}

// proofReleaseAnyway reports whether KIFF_PROOF_RELEASE_ANYWAY is on.
func proofReleaseAnyway() bool {
	return strings.TrimSpace(os.Getenv(envProofReleaseAnyway)) == "on"
}

// proofIngestReady reports whether the ingest mounts: the OIDC settings
// complete, a store, at least one vetted test tenant, and none refused.
func proofIngestReady(store proofs.Store, testTenants []string, refused bool) bool {
	return proofOIDCConfig().Complete() && store != nil && len(testTenants) > 0 && !refused
}

// buildProofIngest returns the integration proofs' ingest, or nil (nothing
// mounted) unless proofIngestReady.
func buildProofIngest(deps routerDeps) *handlers.ProofIngestHandler {
	if !proofIngestReady(deps.proofStore, deps.proofTestTenants, deps.proofTenantsRefused) {
		return nil
	}
	cfg := proofOIDCConfig()
	var versions proofs.VersionChecker
	if list := splitList(os.Getenv(envProofRunnerVersions)); len(list) > 0 {
		allow := proofs.AllowList{}
		for _, v := range list {
			allow[v] = true
		}
		versions = allow
	} else {
		versions = &proofs.GitHubMain{Repo: cfg.Repository, Branch: strings.TrimPrefix(cfg.Ref, "refs/heads/"),
			Token: strings.TrimSpace(os.Getenv(envProofGitHubToken))}
	}
	return handlers.NewProofIngestHandler(proofs.NewOIDCVerifier(cfg), deps.proofStore,
		deps.proofTestTenants, versions, deps.operatorAlerts, deps.logger)
}

// proofBootConfig is what the boot line reports: counts, ids and
// fingerprints, never a token's value.
func proofBootConfig(store proofs.Store, keys proofs.TestKeys, vet proofTenantVet) proofs.BootConfig {
	return proofs.BootConfig{
		TestTenants: vet.own, Refused: vet.refused, Vetted: vet.vetted,
		TestKeys:       keys,
		ReleaseAnyway:  proofReleaseAnyway(),
		StateTokens:    len(splitList(os.Getenv(envProofStateTokens))),
		RunnerVersions: len(splitList(os.Getenv(envProofRunnerVersions))),
		IngestMounted:  proofIngestReady(store, vet.own, len(vet.refused) > 0),
	}
}

// proofTenantVet is KIFF_PROOF_TEST_TENANTS checked at boot.
type proofTenantVet struct {
	own     []string
	refused []proofs.RefusedTenant
	vetted  bool // false when there's no tenant store to ask
}

// shortSessionTenants keeps the tenants in ids (KIFF_PROOF_SHORT_SESSION_TENANTS)
// that are also kept test tenants (own): a short session is a test key's
// limit, so a tenant that isn't a test tenant is refused, with an error
// logged, and gets nothing from the list.
func shortSessionTenants(ids, own []string, logger *slog.Logger) []string {
	var out []string
	for _, id := range ids {
		if !slices.Contains(own, id) {
			logger.Error("proofs: a tenant in "+envProofShortSessionTenants+" isn't a kept test tenant ("+envProofTestTenants+"); its sessions aren't shortened",
				slog.String("tenant", id))
			continue
		}
		out = append(out, id)
	}
	return out
}

// withoutPruned refuses each test tenant vet kept that's also in pruned
// (KIFF_PRUNE_TENANTS): a test account is never also one whose data is
// pruned, so one listed in both is a mistake in the settings, and it's
// refused as a test tenant (proofs.RefusedPruned), with an error logged.
func withoutPruned(vet proofTenantVet, pruned []string, logger *slog.Logger) proofTenantVet {
	if len(pruned) == 0 {
		return vet
	}
	own := make([]string, 0, len(vet.own))
	for _, id := range vet.own {
		if slices.Contains(pruned, id) {
			vet.refused = append(vet.refused, proofs.RefusedTenant{ID: id, Why: proofs.RefusedPruned})
			logger.Error("proofs: a test tenant is also in "+envPruneTenants+"; it isn't used as a test tenant",
				slog.String("tenant", id))
			continue
		}
		own = append(own, id)
	}
	vet.own = own
	return vet
}

// proofTenantStores are what the boot check reads: each test tenant's plan,
// and every approval device and passkey registered on it.
type proofTenantStores struct {
	tenants  tenant.Store
	devices  auth.DeviceStore
	passkeys auth.PasskeyStore
	// sessions, when set, says its sessions' approval keys, which count as
	// the devices' and passkeys' do (sessionApprovalKeys).
	sessions auth.DeveloperSessionStore
}

// sessionApprovalKeys is what the proofs' check reads of the sessions: their
// live approval keys on an account, each with its device.
type sessionApprovalKeys interface {
	ApprovalKeysInTenant(ctx context.Context, tenant string, now time.Time) ([]auth.SessionApprovalKey, error)
}

// vetProofTestTenants keeps the test tenants that are KIFF's own accounts
// (plan internal) and hold only proof test keys: every approval device and
// passkey on the tenant is one of KIFF_PROOF_TEST_KEYS. So a real person's
// tenant, with their phone or computer on it, is never accepted as a test
// tenant, even on plan internal; proofUseCheck asks again at each use of a
// test key, for a device added after boot. An unknown id is refused. An unreadable store vets
// nothing: every id is refused, so the ingest stays unmounted. With no
// tenant store (a dev API without a database) it can't tell, and keeps the
// list as given; LogBoot warns.
func vetProofTestTenants(ctx context.Context, stores proofTenantStores, keys proofs.TestKeys, ids []string, logger *slog.Logger) proofTenantVet {
	if stores.tenants == nil {
		return proofTenantVet{own: ids}
	}
	own, refused, err := proofs.VetTestTenants(ctx, ids, proofTestTenantCheck(stores, keys))
	if err != nil {
		logger.Error("proofs: a store couldn't be read to check "+envProofTestTenants+"; none is used",
			slog.String("err", err.Error()))
	}
	return proofTenantVet{own: own, refused: refused, vetted: true}
}

// proofTestTenantCheck says why a tenant can't be a proof test tenant: it
// doesn't exist, its plan isn't internal (which only an operator sets), or
// a device or passkey on it isn't a proof test key.
func proofTestTenantCheck(stores proofTenantStores, keys proofs.TestKeys) proofs.TestTenantCheck {
	return func(ctx context.Context, id string) (string, error) {
		t, err := stores.tenants.Get(ctx, id)
		if errors.Is(err, tenant.ErrNotFound) {
			return proofs.RefusedMissing, nil
		}
		if err != nil {
			return "", err
		}
		if tenant.PlanFor(t).Canonical != tenant.PlanInternal {
			return proofs.RefusedNotOwn, nil
		}
		if stores.devices == nil || stores.passkeys == nil {
			return "", errors.New("no device or passkey store to read")
		}
		devices, err := stores.devices.ListActiveInTenant(ctx, id)
		if err != nil {
			return "", err
		}
		passkeys, err := stores.passkeys.ListActiveInTenant(ctx, id)
		if err != nil {
			return "", err
		}
		var registered [][]byte
		for _, d := range devices {
			registered = append(registered, d.PublicKey)
		}
		for _, p := range passkeys {
			registered = append(registered, p.PublicKey)
		}
		// A session's approval key signs approvals as a device's key does, so it
		// counts too: a test tenant holds only test keys, whichever key signs.
		if stores.sessions != nil {
			lister, ok := stores.sessions.(sessionApprovalKeys)
			if !ok {
				return "", errors.New("the session store can't list approval keys")
			}
			approval, err := lister.ApprovalKeysInTenant(ctx, id, time.Now())
			if err != nil {
				return "", err
			}
			// The middleware's rule: a session signed in by a device is used only
			// while that device is live on this account, so a revoked device's
			// session signs nothing and its key doesn't count. A session with no
			// device counts as it is.
			live := map[string]bool{}
			for _, d := range devices {
				live[d.ID] = true
			}
			for _, k := range approval {
				if k.DeviceID == "" || live[k.DeviceID] {
					registered = append(registered, k.Key)
				}
			}
		}
		if !keys.OnlyTestKeys(registered) {
			return proofs.RefusedDevices, nil
		}
		return "", nil
	}
}

// proofTestTenantGuard holds the listed test tenants that are KIFF's own
// accounts (plan internal) to KIFF_PROOF_TEST_KEYS: the boot check's rule,
// kept as keys are added rather than found broken at use. Nil (nothing held)
// when no test key is listed, as proofKeyRestriction.
func proofTestTenantGuard(tenants tenant.Store, keys proofs.TestKeys, ids []string) *auth.TestTenantGuard {
	if keys.Empty() {
		return nil
	}
	g := auth.NewTestTenantGuard(ids, keys.Has)
	if tenants == nil {
		return g
	}
	return g.WithOwn(func(ctx context.Context, id string) (bool, error) {
		t, err := tenants.Get(ctx, id)
		if errors.Is(err, tenant.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return tenant.PlanFor(t).Canonical == tenant.PlanInternal, nil
	})
}

// proofKeyRestriction keeps KIFF_PROOF_TEST_KEYS to the vetted test
// tenants, or is nil (nothing restricted) when no test key is listed. Each
// use of a test key checks its tenant again, as at boot: a real person's
// device or passkey added there after boot refuses the test keys at once.
func proofKeyRestriction(deps routerDeps) *auth.KeyRestriction {
	if deps.proofTestKeys.Empty() {
		return nil
	}
	k := auth.NewKeyRestriction(deps.proofTestKeys.Has, deps.proofTestTenants).
		WithShortSessions(deps.proofShortSessionTenants).
		WithUseCheck(proofUseCheck(proofTenantStores{tenants: deps.tenantStore, devices: deps.deviceStore, passkeys: deps.passkeys, sessions: deps.devSessionStore},
			deps.proofTestKeys, deps.logger))
	if deps.tenantStore != nil {
		// An operator's suspension of a test tenant stops its test keys on
		// every route, not only new proposals.
		k = k.WithSuspendedCheck(func(ctx context.Context, id string) (bool, error) {
			return tenant.IsSuspended(ctx, deps.tenantStore, id)
		})
	}
	return k
}

// proofUseCheck is the boot check run again when a test key is used: the
// tenant is still plan internal and every device and passkey on it is still
// a proof test key. A store that can't be read refuses. With no tenant
// store (a dev API without a database) there's nothing to ask, as at boot,
// and it's nil.
func proofUseCheck(stores proofTenantStores, keys proofs.TestKeys, logger *slog.Logger) func(context.Context, string) bool {
	if stores.tenants == nil {
		return nil
	}
	check := proofTestTenantCheck(stores, keys)
	return func(ctx context.Context, tenantID string) bool {
		reason, err := check(ctx, tenantID)
		switch {
		case err != nil:
			logger.ErrorContext(ctx, "proofs: a test tenant couldn't be checked at use; its test keys are refused",
				slog.String("tenant", tenantID), slog.String("err", err.Error()))
			return false
		case reason != "":
			logger.WarnContext(ctx, "proofs: a test tenant failed its check at use; its test keys are refused",
				slog.String("tenant", tenantID), slog.String("reason", reason))
			return false
		}
		return true
	}
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// onceAcross runs fn only on the API host that takes the Postgres advisory
// lock named name, held for the run: with more than one host, a job that
// scrubs or prunes runs once, not once per host. Another host holding it, or
// the lock unreadable, skips this run; the job's next run tries again.
func onceAcross(ctx context.Context, turns turnPool, name string, logger *slog.Logger, fn func(context.Context)) {
	tryOnceAcross(ctx, turns, name, logger, fn)
}

// turnPool is where a job's turn takes its connection from: the pool that runs advisory locks alone (openLockPool), and never the
// one its work asks. A turn keeps its connection while its job works, so on one pool as many jobs as it has connections would wait
// for each other for good, and every call with them. It's a type of its own so that the stores' pool isn't passed here.
type turnPool struct {
	locks *pgxpool.Pool
	wait  time.Duration // how long a job waits for its turn's connection; 0: turnWait
}

// turnWait is how long a job waits for a connection to take its turn on; without one its next run tries again. turnWork is how long
// its work may take: the longest, erasing what's due, takes minutes. Neither goes on for good, whatever it waits for.
const (
	turnWait = 30 * time.Second
	turnWork = time.Hour
)

func (t turnPool) waits() time.Duration {
	if t.wait > 0 {
		return t.wait
	}
	return turnWait
}

// tryOnceAcross is onceAcross, saying whether fn ran.
func tryOnceAcross(ctx context.Context, turns turnPool, name string, logger *slog.Logger, fn func(context.Context)) (ran bool) {
	wait, stop := context.WithTimeout(ctx, turns.waits())
	defer stop()
	conn, err := turns.locks.Acquire(wait)
	if err != nil {
		logger.Warn("background job: no database connection", slog.String("job", name), slog.String("err", err.Error()))
		return false
	}
	defer conn.Release()
	var got bool
	if err := conn.QueryRow(wait, `SELECT pg_try_advisory_lock(hashtextextended($1, 0))`, name).Scan(&got); err != nil {
		logger.Warn("background job: lock unreadable", slog.String("job", name), slog.String("err", err.Error()))
		return
	}
	if !got {
		return // another host runs it
	}
	defer func() {
		// A connection that couldn't unlock is closed, not pooled: its session
		// ends, and Postgres drops the lock with it. Release then discards it.
		if _, err := conn.Exec(context.Background(), `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, name); err != nil {
			logger.Warn("background job: unlock failed; closing its connection", slog.String("job", name), slog.String("err", err.Error()))
			_ = conn.Conn().Close(context.Background())
		}
	}()
	work, end := context.WithTimeout(ctx, turnWork)
	defer end()
	fn(work)
	return true
}

// sweepExpiredOnce runs one sweep and logs what it did.
func sweepExpiredOnce(ctx context.Context, store tenant.Store, prov tenant.Deprovisioner, receivers []tenant.DeletionReceiver, now time.Time, logger *slog.Logger) tenant.SweepSummary {
	got, err := tenant.SweepExpiredAt(ctx, store, prov, receivers, now, false, func(e tenant.SweepEntry) {
		attrs := []any{slog.String("tenant", e.TenantID), slog.String("outcome", e.Outcome), slog.String("grace_window_ends", e.GraceWindowEnds)}
		if e.Outcome == "scrubbed" {
			if e.Error != "" {
				logger.Warn("sweep: erased a deleted account", append(attrs, slog.String("err", e.Error))...)
				return
			}
			logger.Info("sweep: erased a deleted account", attrs...)
			return
		}
		logger.Error("sweep: a deleted account wasn't erased", append(attrs, slog.String("err", e.Error))...)
	})
	if err != nil {
		logger.Error("sweep: failed", slog.String("err", err.Error()))
	}
	return got
}

// deletionStepsEvery is how often the steps a dashboard deletion owes tafs
// cloud and planque are sent: a halt right after the delete, a resume right
// after a restore, or at worst this long after.
const deletionStepsEvery = 5 * time.Minute

// deletionReceivers are the services a dashboard deletion's steps go to, in
// the order the sweep erases them: tafs cloud, then planque. None without the
// permit key, which signs each step.
func deletionReceivers(issuer *permit.Issuer, logger *slog.Logger) []tenant.DeletionReceiver {
	var out []tenant.DeletionReceiver
	for _, r := range []struct{ name, env string }{{"tafs", envDeletionTafsURL}, {"planque", envDeletionPlanqueURL}} {
		url := strings.TrimRight(strings.TrimSpace(os.Getenv(r.env)), "/")
		if url == "" {
			continue
		}
		if issuer == nil {
			logger.Warn("deletion steps: off without the permit key", slog.String("receiver", r.name))
			return nil
		}
		out = append(out, deletionsteps.Receiver{ReceiverName: r.name, URL: url, Key: &issuer.Key, Iss: issuer.Iss})
	}
	return out
}

// deletionKicks carries an account whose deletion steps are owed now: the
// dashboard delete's halt, or the ops restore's resume, sent right after
// either commits. A full channel drops the kick: the reconcile sends it.
type deletionKicks chan string

func newDeletionKicks() deletionKicks { return make(deletionKicks, 64) }

// Kick asks for tenantID's steps now, without waiting.
func (k deletionKicks) Kick(tenantID string) {
	if k == nil {
		return
	}
	select {
	case k <- tenantID:
	default:
	}
}

// deletionKickWait is how long a kick waits for another host's reconcile to
// let go of the lock before leaving the account to the next one.
const deletionKickWait = 30 * time.Second

// startDeletionSteps sends the halts and resumes the dashboard's deletions
// and restores owe tafs cloud and planque (tenant.ReconcileDeletionSteps):
// one account at once when the delete or the restore kicks it, and every
// account each deletionStepsEvery as the retry, on one API at a time. Each
// step sent is logged with its account and receiver; a failed one is sent
// again at the next reconcile.
func startDeletionSteps(ctx context.Context, pool *pgxpool.Pool, turns turnPool, receivers []tenant.DeletionReceiver, kicks deletionKicks, logger *slog.Logger) {
	if len(receivers) == 0 {
		go func() { // nothing to send: drain, so a kick never waits
			for {
				select {
				case <-ctx.Done():
					return
				case <-kicks:
				}
			}
		}()
		return
	}
	store := tenant.NewPostgresStore(pool)
	note := func(id, receiver, step string, err error) {
		attrs := []any{slog.String("tenant", id), slog.String("receiver", receiver), slog.String("step", step)}
		if err != nil {
			logger.Error("deletion steps: a step failed; it's sent again", append(attrs, slog.String("err", err.Error()))...)
			return
		}
		logger.Info("deletion steps: sent", attrs...)
	}
	go func() {
		t := time.NewTicker(deletionStepsEvery)
		defer t.Stop()
		all := func() {
			onceAcross(ctx, turns, "kiff.deletion-steps", logger, func(ctx context.Context) {
				if _, err := tenant.ReconcileDeletionSteps(ctx, store, receivers, time.Now().UTC(), note); err != nil {
					logger.Error("deletion steps: failed", slog.String("err", err.Error()))
				}
			})
		}
		all()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				all()
			case id := <-kicks:
				// Under the same lock as the reconcile, waiting briefly for another host's to end.
				ran := false
				for deadline := time.Now().Add(deletionKickWait); !ran && time.Now().Before(deadline) && ctx.Err() == nil; {
					ran = tryOnceAcross(ctx, turns, "kiff.deletion-steps", logger, func(ctx context.Context) {
						if _, err := tenant.ReconcileDeletionStepsFor(ctx, store, receivers, id, time.Now().UTC(), note); err != nil {
							logger.Error("deletion steps: failed", slog.String("tenant", id), slog.String("err", err.Error()))
						}
					})
					if !ran {
						select {
						case <-ctx.Done():
						case <-time.After(time.Second):
						}
					}
				}
			}
		}
	}()
}

// tellEvery is how long after tafs cloud didn't take a word it's sent again.
const tellEvery = time.Minute

// startTell sends tafs cloud each word it's owed: when the function it returns is called, right after one is stored, and every
// tellEvery, on one API at a time. With no address in env, or no permit key to sign with, nobody is told, and it returns nil. pass
// sends what's owed to url, as words says it ("resumes"), and note hears how each went.
func startTell(ctx context.Context, turns turnPool, env, words string, issuer *permit.Issuer, logger *slog.Logger, pass func(ctx context.Context, url string, note func(err error, attrs ...any)) error) func() {
	url := strings.TrimSpace(os.Getenv(env))
	if url == "" || turns.locks == nil {
		return nil
	}
	if issuer == nil {
		logger.Warn(words + ": nobody is told without the permit key")
		return nil
	}
	kick := make(chan struct{}, 1)
	go func() {
		t := time.NewTicker(tellEvery)
		defer t.Stop()
		for {
			onceAcross(ctx, turns, "kiff."+words, logger, func(ctx context.Context) {
				if err := pass(ctx, url, func(err error, attrs ...any) {
					if err != nil {
						logger.Error(words+": tafs cloud didn't take one; it's sent again", append(attrs, slog.String("err", err.Error()))...)
						return
					}
					logger.Info(words+": told", attrs...)
				}); err != nil {
					logger.Error(words+": failed", slog.String("err", err.Error()))
				}
			})
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			case <-kick:
			}
		}
	}()
	return func() {
		select {
		case kick <- struct{}{}:
		default: // one is on its way already
		}
	}
}

// startTellResumes tells of each halt a person lifted (halts.TellOwed).
func startTellResumes(ctx context.Context, turns turnPool, store halts.Store, issuer *permit.Issuer, logger *slog.Logger) func() {
	return startTell(ctx, turns, envResumeTafsURL, "resumes", issuer, logger, func(ctx context.Context, url string, note func(error, ...any)) error {
		_, err := halts.TellOwed(ctx, store, halts.TafsCloud{URL: url, Key: &issuer.Key, Iss: issuer.Iss}, time.Now().UTC(), func(h halts.Halt, err error) {
			note(err, slog.String("tenant", h.TenantID), slog.String("agent", h.AgentID))
		})
		return err
	})
}

// startTellApproved tells of each draft that a yes put in force (agentdrafts.TellApproved).
func startTellApproved(ctx context.Context, turns turnPool, store agentdrafts.Store, issuer *permit.Issuer, logger *slog.Logger) func() {
	return startTell(ctx, turns, envYesTafsURL, "approvals", issuer, logger, func(ctx context.Context, url string, note func(error, ...any)) error {
		_, err := agentdrafts.TellApproved(ctx, store, agentdrafts.TafsCloud{URL: url, Key: &issuer.Key, Iss: issuer.Iss}, time.Now().UTC(), func(d agentdrafts.D, err error) {
			note(err, slog.String("tenant", d.TenantID), slog.String("agent", d.AgentID), slog.String("draft", d.ID))
		})
		return err
	})
}

// startPrune prunes the accounts in envPruneTenants every hour, the first
// time a minute after start. A malformed age stops the start; an account
// that can't be pruned is logged and tried again next hour.
func startPrune(ctx context.Context, pool *pgxpool.Pool, turns turnPool, logger *slog.Logger) error {
	ids := splitCSV(os.Getenv(envPruneTenants))
	if len(ids) == 0 {
		return nil
	}
	if pool == nil {
		logger.Warn("prune: off without a database", slog.Int("tenants", len(ids)))
		return nil
	}
	age := 48 * time.Hour
	if v := strings.TrimSpace(os.Getenv(envPruneAfter)); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < tenant.MinPruneAge {
			return fmt.Errorf("%s: a duration of at least %s", envPruneAfter, tenant.MinPruneAge)
		}
		age = d
	}
	prov := tenant.NewProvisioner(pool, tenant.NewPostgresStore(pool))
	logger.Info("prune: on", slog.Any("tenants", ids), slog.Duration("after", age))
	go func() {
		wait := time.Minute
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = time.Hour
			onceAcross(ctx, turns, "kiff.prune", logger, func(ctx context.Context) {
				for _, id := range ids {
					got, err := prov.Prune(ctx, id, age, time.Now(), false)
					if err != nil {
						logger.Error("prune: failed", slog.String("tenant", id), slog.String("err", err.Error()))
						continue
					}
					if got.Total() > 0 {
						logger.Info("prune: done", slog.String("tenant", id), slog.Int64("rows", got.Total()), slog.Any("tables", got))
					}
				}
			})
		}
	}()
	return nil
}

// gatewayOwners reads who connected each gateway tool from the gateway's
// own table in the shared database. Nil without a database, so a
// connector key then changes none of the gateway's existing tools.
func gatewayOwners(deps routerDeps) handlers.GatewayToolOwners {
	if deps.gatewayOwners != nil {
		return deps.gatewayOwners
	}
	if deps.pool == nil {
		return nil
	}
	return tooloutcome.NewPostgres(deps.pool)
}

// gatewayTitles reads each gateway tool's title for people from the
// gateway's own table in the shared database. Nil without a database: Cards
// and drafts then show their actions without titles.
func gatewayTitles(deps routerDeps) handlers.GatewayToolTitles {
	if deps.pool == nil {
		return nil
	}
	return tooloutcome.NewPostgres(deps.pool)
}

// setupReadDeps are what issuing Setup's read Card checks (kiff/tafs#138):
// the account's devices and members, for the owner's approval, the
// gateway's tools, and the account's keys. Any missing leaves the route off.
func setupReadDeps(deps routerDeps, memberSvc *membership.Service) (auth.DeviceStore, auth.Memberships, handlers.SetupReadTools, auth.APIKeyStore) {
	if deps.deviceStore == nil || memberSvc == nil || deps.pool == nil || deps.apiKeyStore == nil {
		return nil, nil, nil, nil
	}
	return deps.deviceStore, memberSvc, tooloutcome.NewPostgres(deps.pool), deps.apiKeyStore
}

// holdExceptions reads held calls' Card exceptions, for how each was
// answered (kiff/tafs#167). Nil without a Card store.
func holdExceptions(deps routerDeps) handlers.HeldCallExceptions {
	if deps.mandateStore == nil {
		return nil
	}
	return deps.mandateStore
}

// holdAnswers reads who answered each hold, and from which phone. Nil
// without a membership store: the answers then name no one.
func holdAnswers(deps routerDeps) handlers.HoldAnswers {
	if deps.memberStore == nil {
		return nil
	}
	return deps.memberStore
}

// toolOutcomes reads how authorized gateway calls ended at the tool from
// the gateway's own records in the shared database. Nil without
// a database: the in-memory API has no gateway.
//
// A pay that executed a purchase case reads as its case says (sending until
// it ends, then bought or not), never as the hand-over's "done": a pay task
// acts after the call returns.
func toolOutcomes(deps routerDeps) tooloutcome.Reader {
	if deps.pool == nil {
		return nil
	}
	return purchase.PostgresPayOutcomes{Postgres: tooloutcome.NewPostgres(deps.pool), Cases: &purchase.Store{Pool: deps.pool}}
}

// releasedProposals reads which calls a Card gave its room back for, from the
// account's Card store when it keeps releases. Nil otherwise: no call is then
// marked as not counted.
func releasedProposals(deps routerDeps) mandate.ReleasedProposalsReader {
	r, _ := deps.mandateStore.(mandate.ReleasedProposalsReader)
	return r
}

// callsReader is the account's calls, which a trial's counts are read from
// (kiff/tafs#173), when the decisions reader lists them. Nil otherwise.
func callsReader(r proposals.Reader) proposals.CallsReader {
	c, _ := r.(proposals.CallsReader)
	return c
}

// buildGooglePlay sets up Google Play Billing from the environment: nil,
// nil when the package name or the service account is unset. The push
// verifier is nil without its audience and service account, leaving the
// webhook answering that it isn't set up.
func buildGooglePlay(purchases playstore.Purchases, deps storeDeps) (*playstore.Billing, *playstore.PushVerifier, error) {
	tenants, accounts, catalog, logger := deps.tenants, deps.accounts, deps.catalog, deps.logger
	pkg := strings.TrimSpace(os.Getenv(envGooglePackageName))
	rawSA := strings.TrimSpace(os.Getenv(envGoogleServiceAccount))
	if pkg == "" || rawSA == "" {
		logger.Info("google play billing not set up", slog.Bool("package_name", pkg != ""), slog.Bool("service_account", rawSA != ""))
		return nil, nil, nil
	}
	if catalog.Solo.GoogleProduct == "" {
		return nil, nil, fmt.Errorf("%s is set but the pack table has no solo.google_product", envGooglePackageName)
	}
	sa, err := playstore.ParseServiceAccount(rawSA)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", envGoogleServiceAccount, err)
	}
	processor := storeProcessor(playstore.GooglePlay(catalog), envGoogleTestTenants, envGoogleSandboxAny, deps)
	b := playstore.NewBilling(playstore.NewClient(sa, pkg), processor, accounts, tenants, purchases, catalog, logger)
	var push *playstore.PushVerifier
	aud, email := strings.TrimSpace(os.Getenv(envGooglePushAudience)), strings.TrimSpace(os.Getenv(envGooglePushServiceAccount))
	if aud != "" && email != "" {
		push = playstore.NewPushVerifier(aud, email)
	}
	logger.Info("google play billing wired", slog.String("package_name", pkg), slog.String("service_account", sa.ClientEmail),
		slog.Bool("notifications", push != nil))
	return b, push, nil
}

// storeDeps is what a store's purchase processor is built from.
type storeDeps struct {
	tenants    tenant.Store
	accounts   appstore.Accounts
	ledger     packs.Ledger
	credits    packs.CreditLedger
	catalog    packs.Catalog
	seen       billing.Store
	requests   packs.Requests
	alerts     alert.Notifier
	testGrants appstore.TestGrants
	testAlerts operatoralerts.Store
	// tiersOn says the solo_tiers switch is on; nil: off.
	tiersOn func(ctx context.Context) bool
	logger  *slog.Logger
}

// storeProcessor is store's purchase processor as the environment sets it: the accounts the sandboxTenants variable
// lists take test purchases, and the sandboxAny variable turns the store's test grants on when it is exactly "on"
// (surrounding spaces aside). Unset, empty or anything else is off: a test purchase on an unlisted account is refused.
func storeProcessor(store appstore.Store, sandboxTenants, sandboxAny string, deps storeDeps) *appstore.Processor {
	p := appstore.NewProcessor(deps.tenants, deps.accounts, deps.ledger, deps.catalog, deps.seen, deps.logger).
		WithStore(store).
		WithCredits(deps.credits).
		WithRequestAlerts(deps.requests, deps.alerts).
		WithSandboxAccounts(strings.Split(os.Getenv(sandboxTenants), ",")...).
		WithTiers(deps.tiersOn)
	if strings.TrimSpace(os.Getenv(sandboxAny)) == "on" && deps.testGrants != nil {
		p.WithTestGrants(deps.testGrants, deps.testAlerts)
		// The read-back lines: "appstore: test grants on" (Apple), "playstore: test grants on" (Google Play).
		pkg := "appstore"
		if store.Billing == tenant.BillingGoogle {
			pkg = "playstore"
		}
		deps.logger.Info(pkg+": test grants on", slog.String("switch", sandboxAny),
			slog.Int("per_day", appstore.TestGrantsPerDay), slog.Int("days", appstore.TestGrantDays))
	}
	return p
}

// buildRegionGate loads the IP-to-country table at path and checks the
// session-starting routes against it. With no path (development, tests) it
// checks nothing; a path that doesn't load, or a table too small to be whole,
// stops the API, so a broken download never lets every country in.
func buildRegionGate(path string, logger *slog.Logger) (*region.Gate, error) {
	if path == "" {
		logger.Info("region: no table; session routes aren't checked by country")
		return region.NewGate(nil, nil, logger), nil
	}
	table, err := region.Open(path)
	if err != nil {
		return nil, fmt.Errorf("region table: %w", err)
	}
	if table.Len() < region.MinRanges {
		return nil, fmt.Errorf("region table: %d ranges, fewer than %d; not a whole file", table.Len(), region.MinRanges)
	}
	logger.Info("region: table loaded", slog.Int("ranges", table.Len()), slog.String("list_effective", region.ListEffective))
	return region.NewGate(table, region.SessionRoutes, logger), nil
}

// sweepPurchases ends approved purchase cases past their time and moves
// executions whose holder died to unknown, every 30 seconds.
// purchasePayWait is how long a submitted pay may stay unsettled before the
// owner is asked "Did this happen?": past the gateway's two pulls of
// planque's answer (3 and 12 minutes after submission), so planque's
// not_started or its task's report is read first whenever it can be.
const purchasePayWait = 15 * time.Minute

// noPull is KIFF's own reconciler's pull: KIFF holds no relay credential,
// so it judges on Stripe's money alone, and only past purchasePayWait.
type noPull struct{}

func (noPull) Pull(context.Context, purchase.Submission) (purchase.Pulled, error) {
	return purchase.Pulled{}, errors.New("KIFF doesn't pull planque itself")
}

// purchaseReleases is the sweep that gives a Card back what a purchase drew
// when its case ended with nothing able to move (no card ever issued), or nil
// without Postgres Cards.
func purchaseReleases(deps routerDeps) *purchaserelease.Sweep {
	cards, ok := deps.mandateStore.(*mandate.PostgresStore)
	if !ok || deps.pool == nil {
		return nil
	}
	return &purchaserelease.Sweep{Pool: deps.pool, Purchases: &purchase.Store{Pool: deps.pool}, Cards: cards}
}

func sweepPurchases(store *purchase.Store, releases *purchaserelease.Sweep, logger *slog.Logger) {
	unsettled := &purchase.Reconciler{Store: store, Pull: noPull{}, Wait: purchasePayWait}
	for range time.Tick(30 * time.Second) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		if n, err := store.Expire(ctx); err != nil {
			logger.Error("purchases: expire", slog.String("err", err.Error()))
		} else if n > 0 {
			logger.Info("purchases: expired", slog.Int("cases", n))
		}
		if n, err := store.SweepLeases(ctx); err != nil {
			logger.Error("purchases: sweep leases", slog.String("err", err.Error()))
		} else if n > 0 {
			logger.Info("purchases: executions now unknown", slog.Int("cases", n))
		}
		if n, err := store.EndUnsent(ctx); err != nil {
			logger.Error("purchases: end unsent", slog.String("err", err.Error()))
		} else if n > 0 {
			logger.Info("purchases: executions ended, their pay never sent", slog.Int("cases", n))
		}
		// Submitted pays still unsettled past purchasePayWait go to unknown:
		// the owner is asked, even when no agent of the account calls again.
		if moved, err := unsettled.Run(ctx); err != nil {
			logger.Error("purchases: unsettled pays", slog.String("err", err.Error()))
		} else if n := moved[purchase.VerdictAsk] + moved[purchase.VerdictOrdered] + moved[purchase.VerdictNotOrdered]; n > 0 {
			logger.Info("purchases: unsettled pays settled", slog.Int("cases", n))
		}
		// A purchase whose case ended with no card ever issued gives its
		// Card's room back (design/purchase-draw-release.md).
		if releases != nil {
			if n, err := releases.Run(ctx); err != nil {
				logger.Error("purchases: releasing draws", slog.String("err", err.Error()))
			} else if n > 0 {
				logger.Info("purchases: draws released, nothing was bought", slog.Int("proposals", n))
			}
		}
		cancel()
	}
}

// purchaseAvailability says whether an account may have Cards that buy, with
// purchases on: the accounts they're on for and the business's country as
// the issuer verified it (purchase.Store.Availability). Nil with purchases
// off or without a database: nothing buys then, so a Card isn't checked and
// /v1/me says nothing; once purchases are on, a purchase is checked at its
// start whatever Card it's under.
func purchaseAvailability(deps routerDeps) handlers.PurchaseAvailability {
	if on, _ := purchasesOn(os.Getenv); !on || deps.pool == nil {
		return nil
	}
	live := strings.TrimSpace(os.Getenv(envPurchasesLive)) == "on"
	tenants, _ := purchase.Scope(live, os.Getenv(envPurchaseTenants))
	store := &purchase.Store{Pool: deps.pool, Live: live}
	return func(ctx context.Context, tenant string) (purchase.Availability, error) {
		return store.Availability(ctx, tenant, tenants)
	}
}

// switchStore is the kill switches' store, or nil without Postgres. When its
// table can't be set up, it's a store that fails every read (logged at error
// level), so every switch reads off: purchases paused, never unguarded.
func switchStore(deps routerDeps) switches.Store {
	if deps.pool == nil {
		return nil
	}
	if err := switches.ApplySchema(context.Background(), deps.pool); err != nil {
		deps.logger.Error("switches: schema failed, so every switch reads off until it's applied", slog.String("err", err.Error()))
		return switches.Failing{Err: err}
	}
	return switches.PostgresStore{Pool: deps.pool}
}

// mandatesPurchaseHolds binds a purchase hold's answer to its case, with
// purchases on; otherwise an option that changes nothing.
// mandatesClaimSeal reads tafs cloud's public key for sealed claims
// (KIFF_TAFS_CLOUD_CLAIM_KEY, "<kid>:<base64url X25519 public key>"). Unset or
// unreadable: Coach's first draft from a view-only session carries no claim,
// so Coach can't start there, and nothing else changes.
func mandatesClaimSeal(deps routerDeps) handlers.MandatesOption {
	k, err := agentdrafts.ParseClaimSealKey(os.Getenv("KIFF_TAFS_CLOUD_CLAIM_KEY"))
	if err != nil {
		deps.logger.Error("sealed claims off: KIFF_TAFS_CLOUD_CLAIM_KEY doesn't read", "err", err)
		return func(*handlers.MandatesHandler) {}
	}
	if k == nil {
		return func(*handlers.MandatesHandler) {}
	}
	deps.logger.Info("sealed claims on", "kid", k.KID)
	return handlers.WithMandatesClaimSeal(k)
}

func mandatesPurchaseHolds(deps routerDeps) handlers.MandatesOption {
	if on, _ := purchasesOn(os.Getenv); !on || deps.pool == nil {
		return func(*handlers.MandatesHandler) {}
	}
	store := &purchase.Store{Pool: deps.pool}
	return func(h *handlers.MandatesHandler) {
		handlers.WithMandatesPurchaseHolds(store)(h)
		handlers.WithMandatesAloneStops(store)(h)
		handlers.WithMandatesChargeResumes(store)(h)
	}
}

// purchasesOn says purchases are on: KIFF_PURCHASES=on, and, in the test
// phase (KIFF_PURCHASES_LIVE not on), some account named in
// KIFF_PURCHASES_TENANTS. Set on with none named in the test phase, they're
// off for every account, and off says why: an empty list there would be
// every account, the owner's real one included, whatever started the API.
func purchasesOn(getenv func(string) string) (on bool, off string) {
	if strings.TrimSpace(getenv(envPurchases)) != "on" {
		return false, ""
	}
	if _, off := purchase.Scope(strings.TrimSpace(getenv(envPurchasesLive)) == "on", getenv(envPurchaseTenants)); off != "" {
		return false, off
	}
	return true, ""
}

// cardPays is for which accounts KIFF pays what a Card decides, and its own
// stop on it: none with purchases off.
func cardPays(getenv func(string) string) (purchase.CardPays, error) {
	pays, err := purchase.ReadCardPays(strings.TrimSpace(getenv(envPurchasesLive)) == "on", getenv(envCardPaysTenants), getenv(envCardPaysDay))
	if on, _ := purchasesOn(getenv); !on {
		return purchase.CardPays{}, err
	}
	return pays, err
}

// applyPurchaseSchema applies the purchase schema when purchases are on and
// there's a database, and reports whether it did. A failure is the boot's, as
// every other store's schema is: with purchases on, an API that can't keep
// purchase cases must not start, since the issuer's live authorizations, the
// money events and the owner's exceptions would go unserved with only a log
// line to say so. Off, nothing is applied.
func applyPurchaseSchema(ctx context.Context, pool *pgxpool.Pool, getenv func(string) string, apply func(context.Context, *pgxpool.Pool) error) (bool, error) {
	if on, _ := purchasesOn(getenv); !on || pool == nil {
		return false, nil
	}
	if err := apply(ctx, pool); err != nil {
		return false, fmt.Errorf("apply purchases: %w", err)
	}
	return true, nil
}

// cardFill reports whether a purchase may pay by card fill: only with
// KIFF_PURCHASE_CARD_FILL=test while purchases run in the test phase. Card
// fill puts a card number in a worker's browser, which only a test card may
// ever reach. In the live phase the variable is refused, whatever started
// the API (deploy.sh refuses that setup, but a hand-edited env file doesn't
// pass through it), and an ERROR says so, never the card's details.
//
// Card fill for a customer would make public texts false: KIFF's terms
// (§3A, web/internal/pages/terms.templ) and tafs's terms
// (tafs_terms.templ) say a taf never types a card number, and the hosted
// browser's privacy item says it can't pay. Those change first, in every
// language, before this ever allows the live phase.
func cardFill(live bool, getenv func(string) string, logger *slog.Logger) bool {
	if strings.TrimSpace(getenv(envPurchaseCardFill)) != "test" {
		return false
	}
	if live {
		logger.Error("purchases: card fill was refused: it's for the test phase only, and purchases run live")
		return false
	}
	return true
}

// purchaseStore is the purchases' store in the mode configured (the test
// phase unless KIFF_PURCHASES_LIVE=on), and the accounts purchases are on for.
// It records each listed account's issuing connected account
// (KIFF_PURCHASE_ACCOUNTS), skipping an account not listed, removes any
// recorded account the configuration no longer has, and logs what
// it runs with: the phase, how many accounts and connected accounts, and the
// purchase schema's table count, never an id.
func purchaseStore(ctx context.Context, pool *pgxpool.Pool, getenv func(string) string, logger *slog.Logger) (*purchase.Store, purchase.Tenants) {
	store := &purchase.Store{Pool: pool, Live: strings.TrimSpace(getenv(envPurchasesLive)) == "on"}
	tenants, _ := purchase.Scope(store.Live, getenv(envPurchaseTenants))
	accounts, bad := purchase.ParseAccounts(getenv(envPurchaseAccounts))
	kept, platform := 0, 0
	var keep []string
	record := map[string]string{}
	for tenant, account := range accounts {
		if !tenants.Allows(tenant) {
			logger.Error("purchases: a connected account for an account purchases aren't on for was skipped")
			continue
		}
		if account == purchase.PlatformAccount {
			// The platform's own Issuing is for a test tenant in the test
			// phase only; in the live phase it's refused, never recorded.
			if store.Live {
				logger.Error("purchases: a tenant=" + purchase.PlatformAccount + " entry was refused: the platform's own account is for the test phase only")
				continue
			}
			platform++
		}
		keep = append(keep, tenant)
		record[tenant] = account
	}
	// The accounts no longer configured go first: a connected account is one
	// tenant's (unique), so one moved to another tenant is recorded only once
	// the old tenant's row is gone.
	if removed, err := store.KeepAccounts(ctx, keep); err != nil {
		logger.Error("purchases: connected accounts no longer configured weren't removed", slog.String("err", err.Error()))
	} else if removed > 0 {
		logger.Info("purchases: connected accounts no longer configured were removed", slog.Int64("count", removed))
	}
	for tenant, account := range record {
		if err := store.SetAccount(ctx, tenant, account); err != nil {
			logger.Error("purchases: a connected account wasn't recorded", slog.String("err", err.Error()))
			continue
		}
		kept++
	}
	if bad > 0 {
		logger.Error("purchases: entries of "+envPurchaseAccounts+" that aren't tenant=acct_… or tenant=platform were skipped", slog.Int("count", bad))
	}
	var tables int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'purchase'`).Scan(&tables); err == nil {
		logger.Info("purchase schema: applied", slog.Int("tables", tables))
	}
	phase := "test"
	if store.Live {
		phase = "live"
	}
	scope := "listed accounts"
	if tenants.All() {
		scope = "every account"
	}
	logger.Info("purchases: on", slog.String("phase", phase), slog.String("for", scope), slog.Int("accounts", len(tenants)), slog.Int("connected_accounts", kept),
		slog.Int("platform_accounts", platform))
	return store, tenants
}

// issuingWebhook is the issuer's webhook, served only with both endpoints'
// secrets: the live authorization endpoint's alone would answer
// authorizations while every capture and decline from the events endpoint
// was refused, so no case would ever settle. Half configured, it isn't
// served, and why says which is missing (the issuer's timeout setting then
// declines live authorizations, failing closed); with neither, it's off and
// why is "".
func issuingWebhook(store *purchase.Store, logger *slog.Logger, getenv func(string) string) (*purchase.Webhook, string) {
	live, events := strings.TrimSpace(getenv(envIssuingWebhookSecret)), strings.TrimSpace(getenv(envIssuingEventsSecret))
	switch {
	case live == "" && events == "":
		return nil, ""
	case live == "":
		return nil, envIssuingWebhookSecret + " is unset while " + envIssuingEventsSecret + " is set: live authorizations would go unanswered"
	case events == "":
		return nil, envIssuingEventsSecret + " is unset while " + envIssuingWebhookSecret + " is set: no capture or issuer decline would be read, so no case would settle"
	}
	return &purchase.Webhook{Store: store, Secret: live, EventsSecret: events, Logger: logger, StripeVersion: getenv(envStripeAPIVersion)}, ""
}

// receiptsFor is the purchase receipts' routes, signing with
// KIFF_PURCHASE_RECEIPT_KEY. Unset, or the permit key's own seed (one
// leaked seed must never both authorize calls and vouch for receipts), or
// unreadable: receipts stay off.
func receiptsFor(store *purchase.Store, logger *slog.Logger) *handlers.PurchaseReceipts {
	h := &handlers.PurchaseReceipts{Store: store}
	raw := strings.TrimSpace(os.Getenv(envPurchaseReceiptKey))
	if raw == "" {
		logger.Info("purchase receipts off", slog.String("reason", envPurchaseReceiptKey+" unset"))
		return h
	}
	k, err := permit.ParseKey(raw)
	if err != nil {
		logger.Error("purchase receipts off", slog.String("reason", envPurchaseReceiptKey+": "+err.Error()))
		return h
	}
	if pk, err := permit.ParseKey(strings.TrimSpace(os.Getenv(envPermitSigningKey))); err == nil && pk.Priv.Equal(k.Priv) {
		logger.Error("purchase receipts off", slog.String("reason", envPurchaseReceiptKey+" is the permit key's seed; it must be its own"))
		return h
	}
	others, err := purchase.ParseReceiptKeys(os.Getenv(envPurchaseReceiptPublished))
	if err != nil {
		logger.Error("purchase receipts off", slog.String("reason", envPurchaseReceiptPublished+": "+err.Error()))
		return h
	}
	h.Key, h.Others = &k, others
	logger.Info("purchase receipts on", slog.String("kid", k.ID), slog.Int("published_keys", 1+len(others)))
	return h
}

// paysByCard says for which accounts a Card that buys by itself may be
// signed, and in which currency: those KIFF pays it for, and the one its own
// stop for a day counts in. In another, every purchase would ask, whatever the
// Card says.
func paysByCard(getenv func(string) string) func(tenant, currency string) bool {
	in := cardPaysIn(getenv)
	return func(tenant, currency string) bool { return slices.Contains(in(tenant), currency) }
}

// cardPaysIn is the currencies in which an account's Card may buy by itself; none for most.
func cardPaysIn(getenv func(string) string) func(tenant string) []string {
	pays, err := cardPays(getenv)
	live := strings.TrimSpace(getenv(envPurchasesLive)) == "on"
	tenants, _ := purchase.Scope(live, getenv(envPurchaseTenants))
	return func(tenant string) []string {
		if err != nil || pays.Ceiling.Currency == "" || !tenants.Allows(tenant) || !pays.Tenants.Allows(tenant) {
			return nil
		}
		return []string{pays.Ceiling.Currency}
	}
}

// purchaseRules finds the Card a pay buys under, from the Cards in force.
type purchaseRules struct{ store mandate.Store }

// InForce is the Card of that id while it's in force, and its revision, as
// PurchaseRule counts it.
func (p purchaseRules) InForce(ctx context.Context, tenant, id string) (mandate.Mandate, int, bool, error) {
	cards, err := p.store.List(ctx, tenant)
	if err != nil {
		return mandate.Mandate{}, 0, false, err
	}
	i := slices.IndexFunc(cards, func(m mandate.Mandate) bool { return m.ID == id && m.Active(time.Now()) })
	if i < 0 {
		return mandate.Mandate{}, 0, false, nil
	}
	revs, err := p.store.Revisions(ctx, tenant, id)
	return cards[i], len(revs), err == nil, err
}

// PurchaseRule is the Card in force held by agent that grants action with a
// purchase rule in currency, its revision, and the Cards that ended before it and bought as it does.
func (p purchaseRules) PurchaseRule(ctx context.Context, tenant, agent, action, currency string) (mandate.Mandate, int, mandate.PurchaseRule, []string, bool, error) {
	cards, err := p.store.List(ctx, tenant)
	if err != nil {
		return mandate.Mandate{}, 0, mandate.PurchaseRule{}, nil, false, err
	}
	m, rule, ok := mandate.BuyingGrant(cards, agent, action, currency, time.Now())
	if !ok {
		return mandate.Mandate{}, 0, mandate.PurchaseRule{}, nil, false, nil
	}
	revs, err := p.store.Revisions(ctx, tenant, m.ID)
	if err != nil {
		return mandate.Mandate{}, 0, mandate.PurchaseRule{}, nil, false, err
	}
	return m, len(revs), rule, mandate.BoughtBefore(cards, m, action, currency, nil, time.Now()), true, nil
}

// stripeLivemode is the Stripe mode a secret key is for: live for sk_live_ and
// rk_live_ keys, test for sk_test_ and rk_test_. False ok: no key, or one of
// neither form, and events aren't checked against a mode.
func stripeLivemode(key string) (live, ok bool) {
	key = strings.TrimSpace(key)
	switch {
	case strings.HasPrefix(key, "sk_live_"), strings.HasPrefix(key, "rk_live_"):
		return true, true
	case strings.HasPrefix(key, "sk_test_"), strings.HasPrefix(key, "rk_test_"):
		return false, true
	}
	return false, false
}

// ratesStore is the accounts' rates (billing discounts), kept only in
// Postgres: nil without a pool, so no rate is set and no checkout carries one.
func ratesStore(deps routerDeps) billing.DiscountStore {
	if deps.pool == nil {
		return nil
	}
	return &billing.PostgresDiscounts{Pool: deps.pool}
}

// sessionRenewer is the session store's voice session renewal, or nil
// (extends refused as unavailable) for a store without one.
func sessionRenewer(s auth.DeveloperSessionStore) auth.VoiceSessionRenewer {
	r, _ := s.(auth.VoiceSessionRenewer)
	return r
}

// commercePictures serves a product's picture for the purchase companion, on
// any site (row 24): only from a host planque saw the account's own page
// load, which its connector key registers (thumb.HostsHandler). Only with
// KIFF_PICTURE_HOSTS "on", and on Postgres: otherwise neither route is
// served. It says whether they are.
func commercePictures(mux *http.ServeMux, deps routerDeps) bool {
	if deps.pool == nil || os.Getenv(envPictureHosts) != "on" {
		return false
	}
	if err := thumb.ApplyPictureHostsSchema(context.Background(), deps.pool); err != nil {
		deps.logger.Error("commerce pictures off: picture hosts schema", "err", err)
		return false
	}
	hosts := thumb.PostgresPictureHosts{Pool: deps.pool}
	thumb.Handler{Fetcher: thumb.New(), Hosts: hosts, Pace: thumb.NewPace(), Logger: deps.logger}.Register(mux)
	thumb.HostsHandler{Hosts: hosts, Logger: deps.logger}.Register(mux)
	return true
}

// builtMandates, set only by tests, is handed the mandates and asks handlers
// newRouter built, so a test reads how they were wired.
var builtMandates func(*handlers.MandatesHandler, *handlers.AsksHandler)

// mandatesAsks lets a phone's approve-once close the computer's ask it
// answers, when KIFF keeps asks.
func mandatesAsks(deps routerDeps) handlers.MandatesOption {
	if deps.asks == nil {
		return func(*handlers.MandatesHandler) {}
	}
	return handlers.WithMandatesAsks(asks.Closer{Store: deps.asks})
}

// draftAccountUnits is where a template draft's currency comes from: the
// account's connected money tools in gateway.tools, or none without a pool.
func draftAccountUnits(pool *pgxpool.Pool) handlers.AccountUnits {
	if pool == nil {
		return nil
	}
	return handlers.PostgresAccountUnits(pool)
}

// checkCoachURL refuses to start with an address for Coach's tools that isn't
// on one of the platform's own control hosts: a yes to them couldn't be
// carried out, since the gateway connects them nowhere else.
func checkCoachURL(getenv func(string) string) error {
	at := strings.TrimSpace(getenv(envCoachURL))
	if at == "" {
		return nil
	}
	u, err := url.Parse(at)
	for _, raw := range strings.Split(getenv("KIFF_CONTROL_HOSTS"), ",") {
		if host, herr := url.Parse(strings.TrimSpace(raw)); err == nil && herr == nil && u.Host != "" && u.Scheme == host.Scheme && strings.EqualFold(u.Host, host.Host) {
			return nil
		}
	}
	return fmt.Errorf("%s isn't on one of the platform's own control hosts (KIFF_CONTROL_HOSTS)", envCoachURL)
}

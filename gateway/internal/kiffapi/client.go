// Package kiffapi is the gateway's client for apps/api. Every call is
// made with the agent's own key, so apps/api applies that key's tenant,
// agent binding and roles exactly as for any other caller. Its decide and
// trial calls are also signed with the gateway's own key (SignWith), so the
// API reads what the gateway adds to a call only from the gateway.
package kiffapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/contract/gatewaysig"

	"github.com/kiff/cloud/gateway/internal/requestlog"
)

// Client talks to apps/api.
type Client struct {
	base string
	http *http.Client
	sign *gatewaysig.Key
	now  func() time.Time
}

// SignWith makes the client sign its decide and trial calls with k
// (gatewaysig): the API reads the facts the gateway adds to a call (its
// class, its owner's ask, its unit) only from a body the gateway signed, and
// refuses a gateway call that isn't.
func (c *Client) SignWith(k gatewaysig.Key) { c.sign = &k }

// New returns a client for the API at base (e.g. http://127.0.0.1:8080).
func New(base string, hc *http.Client) *Client {
	if hc == nil {
		// The request's trace goes on to KIFF's own api (requestlog.Onward).
		hc = &http.Client{Timeout: 15 * time.Second, Transport: requestlog.Onward{}}
	}
	return &Client{base: strings.TrimRight(base, "/"), http: hc}
}

// ErrUnauthorized: apps/api refused the key.
var ErrUnauthorized = errors.New("kiffapi: key refused")

// ErrUnavailable: apps/api couldn't be reached, or couldn't say whether
// the key is valid (a 5xx, its database down). Not the key's fault.
var ErrUnavailable = errors.New("kiffapi: KIFF is unavailable")

// ErrForbidden: apps/api knows the key and refuses it here (a 403: a
// restricted key, a connector key). It is KIFF's answer, so not
// ErrUnavailable, and not ErrUnauthorized: the key itself isn't gone.
var ErrForbidden = errors.New("kiffapi: KIFF refuses this key here")

// ErrNoSuchAgent: the account has no agent by the id named.
var ErrNoSuchAgent = errors.New("kiffapi: no such agent on the account")

// Me is who a key speaks for.
type Me struct {
	APIKey   bool   `json:"api_key"`
	TenantID string `json:"tenant_id"`
	AgentID  string `json:"agent_id"`
	// WaitsForStart: the agent is a new taf its person hasn't started, so
	// each of its calls is decided and none is sent.
	WaitsForStart bool     `json:"waits_for_start"`
	Roles         []string `json:"roles"`
	// CredentialID is the key the caller authenticated with, also the
	// key behind an OAuth access token.
	CredentialID string `json:"credential_id"`
	// Resource is the gateway URL an OAuth token was issued for.
	Resource string `json:"resource"`
	// ChatApprovals: the account lets a held call also be offered in the
	// agent's chat.
	ChatApprovals bool `json:"chat_approvals"`
	// Capabilities is what the caller may do on the account,
	// e.g. "tools.connect" for an admin or editor. Absent from an API
	// that predates memberships.
	Capabilities []string `json:"capabilities"`
	// DeviceSession: the caller is a phone's session bound to its key.
	// It may read, but never change the account here, except to connect the
	// account's control server with the phone's signature (kiff/tafs#206).
	DeviceSession bool `json:"device_session"`
}

// IsConnector reports whether the caller is a connector key:
// it connects tools in relay or verify mode, and tests and removes
// only the tools it connected.
func (m Me) IsConnector() bool {
	if !m.APIKey {
		return false
	}
	for _, r := range m.Roles {
		if r == "connector" {
			return true
		}
	}
	return false
}

// CanRead reports whether the caller may list the account's connected
// tools: anyone who can manage them, and a phone's session of a person
// whose role could (a phone starting a taf lists the tools to give it).
func (m Me) CanRead() bool {
	if m.CanManage() {
		return true
	}
	if !m.DeviceSession || m.AgentID != "" {
		return false
	}
	for _, c := range m.Capabilities {
		if c == "tools.connect" {
			return true
		}
	}
	return false
}

// CanManage reports whether the caller may connect tools and change the
// account's domains: a person whose role holds tools.connect (an admin
// or editor), a connector key (which lets it write only the gateway's
// domain), or a key with tenant_owner or admin, and
// never a key bound to an agent.
func (m Me) CanManage() bool {
	if m.AgentID != "" || m.DeviceSession {
		return false
	}
	if m.Capabilities != nil {
		for _, c := range m.Capabilities {
			if c == "tools.connect" {
				return true
			}
		}
		return false
	}
	for _, r := range m.Roles {
		if r == "tenant_owner" || r == "admin" {
			return true
		}
	}
	return false
}

// Exception is the handle of a held decision.
type Exception struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	ReviewURL string `json:"review_url"`
	// ExpiresAt is when a held call stops waiting for the owner and is
	// refused.
	ExpiresAt *time.Time `json:"expires_at"`
	// Why is, on a hold, each limit the call went over, in the words the
	// owner reads on the hold.
	Why []string `json:"why"`
}

// Decision is apps/api's answer to a proposal.
type Decision struct {
	Outcome   string     `json:"outcome"`
	Reasons   []string   `json:"reasons"`
	Message   string     `json:"message"`
	Exception *Exception `json:"exception"`
	// Permit is the call's execution permit, on the allowed
	// decision that minted it. PermitIssuedAt is when the operation's one
	// permit was issued, on a decision that did not mint it because another
	// request for the same operation already had.
	Permit         string     `json:"permit"`
	PermitIssuedAt *time.Time `json:"permit_issued_at"`
	// SealedRelease is the phone's release for a sealed fill the owner
	// allowed once, on the allowed decision that sends it: sent to the tool
	// beside the call (gateway.SealedReleaseHeader), never logged or kept.
	SealedRelease json.RawMessage `json:"sealed_release"`
	// Purchase names the case a pay's decision opened or decided (Thune):
	// on an allowed pay, the case the gateway then executes.
	Purchase *PurchaseRef `json:"purchase,omitempty"`
}

// PurchaseRef is a purchase case's version and digest.
type PurchaseRef struct {
	CaseID  string `json:"case_id"`
	Version int    `json:"version"`
	Digest  string `json:"digest"`
}

// PermitRequest asks apps/api for the call's execution permit: the
// audience the tool checks, the upstream tool name, and the exact
// arguments forwarded, which apps/api hashes into the permit.
type PermitRequest struct {
	Audience  string          `json:"audience"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	// Pins are what the relay sets in the vendor's own body after the
	// permit, for apps/api to sign beside the arguments (the permit's
	// pins): a value at a vendor path, or the permit's op at a marker's.
	Pins []Pin `json:"pins,omitempty"`
}

// Pin is one value a relay sets in the vendor's body: Value at Path, or,
// for a Marker, the permit's op.
type Pin = contract.Pin

// Proposal is a decide request for one tool call.
type Proposal struct {
	ID         string         `json:"id"`
	Domain     string         `json:"domain"`
	EntityID   string         `json:"entity_id"`
	EntityType string         `json:"entity_type"`
	ActionName string         `json:"action_name"`
	ActorID    string         `json:"actor_id"`
	Parameters map[string]any `json:"parameters"`
	Permit     *PermitRequest `json:"permit,omitempty"`
	// TrialDraft is the draft whose trial makes the call (kiff/tafs#173):
	// sent, and decided on the trial's own Cards.
	TrialDraft string `json:"trial_draft,omitempty"`
	// Practice says the call is a practice run's read, made for real, and how
	// KIFF knows it reads (contract.PracticeKnown): it is decided on the Cards in
	// force and never asks anyone.
	Practice string `json:"practice,omitempty"`
	// NobodyWaits says that nobody waits for the call (gateway.NobodyWaitsHeader): KIFF makes it only where it asks nobody and uses none
	// of its owner's count, and says no more than a code (contract.NotMade…).
	NobodyWaits bool `json:"nobody_waits,omitempty"`
	// ConnectionFirst says that the gateway asks the call's connection whether its app is signed in before anybody is asked about the
	// call: KIFF answers a call that would wait with contract.OutcomeConnectionFirst, and makes nothing.
	ConnectionFirst bool `json:"connection_first,omitempty"`
	// ConnectionRefused is the connection's code where it said that it takes no call: KIFF records the call as not sent.
	ConnectionRefused string `json:"connection_refused,omitempty"`
	// RunGrant is the run's grant, as its KIFF-Run-Grant header carried
	// it: KIFF checks it is for this agent and that the person it names
	// may still use it, refuses the call otherwise, and records the call,
	// and any hold it opens, as theirs ("asked by").
	RunGrant string `json:"run_grant,omitempty"`
	// AgentRun is the run making the call, as its KIFF-Run header
	// carried it: KIFF signs it into the call's permit as "run".
	AgentRun string `json:"agent_run,omitempty"`
	// TafAbout and TafReason are the taf's own words about the call
	// (gateway.AboutArg, gateway.ReasonArg): KIFF keeps them with a hold
	// for its owner to read, and decides nothing on them.
	TafAbout  string `json:"taf_about,omitempty"`
	TafReason string `json:"taf_reason,omitempty"`
	// BrowserBlock is planque's signed block for a sealed fill
	// (gateway/sealed_describe.go): KIFF keeps it on the hold it opens.
	BrowserBlock json.RawMessage `json:"browser_block,omitempty"`
}

// encode is body as JSON, with <, > and & written as they are: json.Marshal
// writes each as six bytes (\u003c), so a call's arguments could reach the
// API several times larger than the agent sent them. The API decodes JSON, so
// either spelling reads the same.
func encode(body any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(body); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func (c *Client) do(ctx context.Context, key, method, path string, body any) (int, []byte, error) {
	var r io.Reader
	var b []byte
	if body != nil {
		var err error
		if b, err = encode(body); err != nil {
			return 0, nil, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	// Signed over the credential it is sent with (gatewaysig).
	if route := method + " " + path; c.sign != nil && (route == gatewaysig.RouteDecide || route == gatewaysig.RouteTrial) {
		now := time.Now
		if c.now != nil {
			now = c.now
		}
		req.Header.Set(gatewaysig.Header, c.sign.Sign(route, req.Header.Get("Authorization"), b, now()))
	}
	if id := requestlog.ID(ctx); id != "" {
		req.Header.Set(requestlog.Header, id)
	}
	if t := TenantFrom(ctx); t != "" {
		req.Header.Set(TenantHeader, t)
	}
	if g := DeviceGrantFrom(ctx); g != "" {
		req.Header.Set(DeviceGrantHeader, g)
	}
	if b := WriteBeforeFrom(ctx); b != "" {
		req.Header.Set(WriteBeforeHeader, b)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return resp.StatusCode, raw, ErrUnauthorized
	}
	return resp.StatusCode, raw, nil
}

func apiError(status int, raw []byte) error {
	var e struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &e)
	if e.Error == "" {
		e.Error = strings.TrimSpace(string(raw))
	}
	// The code says what kind of refusal; apps/api's message says which
	// check refused, so a refusal can be read from the gateway's answer.
	if m := strings.TrimSpace(e.Message); m != "" && m != e.Error {
		return fmt.Errorf("kiffapi: %d: %s: %s", status, e.Error, m)
	}
	return fmt.Errorf("kiffapi: %d: %s", status, e.Error)
}

// DeviceSignatureHeader carries a phone's signature on a request it makes
// with its session: "t=<RFC 3339>,v1=<base64 DER ECDSA>" over kiff.request.v1
// (tenant, method, path, sha256 of the body, signed_at), as apps/api reads it.
const DeviceSignatureHeader = "KIFF-Device-Signature"

// PasskeyAssertionHeader carries a computer's own passkey assertion on a
// request it makes with a session that approves with its passkey (the
// desktop client contract): "t=…,a=…", with ",with=sha256:<hex>" when it
// approves two requests at once (kiff.requests.v1). apps/api checks it as
// /v1/me/device-signature's `passkey`, in place of `signature`.
const PasskeyAssertionHeader = "KIFF-Passkey-Assertion"

// DeviceApproval is how the person's device approved a request, as sent: a
// phone's signature, or a computer's passkey assertion.
type DeviceApproval struct {
	Signature string
	Passkey   string
	// Ask is the computer's ask the request answers (AskHeader), or "": apps/api
	// closes it when the approval signed exactly the request asked.
	Ask string
}

// AskHeader names, on a phone's request, the ask of a computer it answers.
const AskHeader = "Kiff-Ask"

// DeviceApprovalFrom reads a request's device approval from its headers,
// as the device sent them. apps/api takes exactly one of the two.
func DeviceApprovalFrom(h http.Header) DeviceApproval {
	return DeviceApproval{Signature: h.Get(DeviceSignatureHeader), Passkey: h.Get(PasskeyAssertionHeader), Ask: h.Get(AskHeader)}
}

// ErrNotSigned: apps/api says the caller's phone didn't sign the request, or
// it was already made, or its person may not do it.
var ErrNotSigned = errors.New("kiffapi: the phone's signature on this request wasn't accepted")

// ErrReplayed: apps/api already took this approval (409 signature_replayed).
// It comes with ErrNotSigned, so a caller that only knows that one refuses
// it too.
var ErrReplayed = errors.New("kiffapi: this approval was already used")

// ErrAskCancelled: the request answers a computer's ask that its computer
// cancelled (409 ask_cancelled), so nothing is done. It comes with
// ErrNotSigned, never with ErrReplayed.
var ErrAskCancelled = errors.New("kiffapi: the computer cancelled this ask")

// DeviceGrantHeader carries the grant DeviceSigned returns, on the writes
// the gateway then makes with the phone's session.
const DeviceGrantHeader = "KIFF-Device-Grant"

// DeviceSigned asks apps/api whether the device whose session key is approved
// this request, with its signature or passkey assertion as it sent them, and
// records it as made (kiff/tafs#206). On success it returns a grant: the gateway saves the
// account's contract and permit targets with the phone's session, each once,
// within a minute, by sending it (WithDeviceGrant).
func (c *Client) DeviceSigned(ctx context.Context, key, method, uri, bodySHA256 string, approval DeviceApproval) (string, error) {
	body := map[string]string{"method": method, "uri": uri, "body_sha256": bodySHA256}
	if approval.Signature != "" {
		body["signature"] = approval.Signature
	}
	if approval.Passkey != "" {
		body["passkey"] = approval.Passkey
	}
	// Only when the request names one: apps/api refuses a field it doesn't know.
	if approval.Ask != "" {
		body["ask"] = approval.Ask
	}
	status, raw, err := c.do(ctx, key, http.MethodPost, "/v1/me/device-signature", body)
	switch {
	case errors.Is(err, ErrUnauthorized):
		return "", errors.Join(ErrNotSigned, err)
	case err != nil:
		return "", errors.Join(ErrUnavailable, err)
	case status == http.StatusOK:
		var out struct {
			Grant string `json:"grant"`
		}
		if err := json.Unmarshal(raw, &out); err != nil || out.Grant == "" {
			return "", errors.Join(ErrUnavailable, errors.New("kiffapi: device-signature answered without a grant"))
		}
		return out.Grant, nil
	case status >= 500:
		return "", errors.Join(ErrUnavailable, apiError(status, raw))
	case status == http.StatusConflict:
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &e) == nil && e.Error == "ask_cancelled" {
			return "", errors.Join(ErrNotSigned, ErrAskCancelled, apiError(status, raw))
		}
		return "", errors.Join(ErrNotSigned, ErrReplayed, apiError(status, raw))
	}
	return "", errors.Join(ErrNotSigned, apiError(status, raw))
}

// CoachGrant asks apps/api for a grant to write exactly this contract and
// these permit targets with the caller's session, with no new signature:
// apps/api grants it only when, against the account's contract now, they add
// or replace Coach's tools on KIFF's list (contract's coach.json) and change
// nothing else. The gateway then writes them with the grant
// (WithDeviceGrant), as after a device's signature.
func (c *Client) CoachGrant(ctx context.Context, key, contract string, targets []PermitTarget) (string, CoachGrantBefore, error) {
	body := map[string]any{"contract": contract, "targets": targets}
	status, raw, err := c.do(ctx, key, http.MethodPost, "/v1/me/coach-grant", body)
	switch {
	case errors.Is(err, ErrUnauthorized):
		return "", CoachGrantBefore{}, errors.Join(ErrNotSigned, err)
	case err != nil:
		return "", CoachGrantBefore{}, errors.Join(ErrUnavailable, err)
	case status == http.StatusOK:
		var out struct {
			Grant  string           `json:"grant"`
			Before CoachGrantBefore `json:"before"`
		}
		if err := json.Unmarshal(raw, &out); err != nil || out.Grant == "" || out.Before.Contract == "" || out.Before.Targets == "" {
			return "", CoachGrantBefore{}, errors.Join(ErrUnavailable, errors.New("kiffapi: coach-grant answered without a grant"))
		}
		return out.Grant, out.Before, nil
	case status >= 500:
		return "", CoachGrantBefore{}, errors.Join(ErrUnavailable, apiError(status, raw))
	}
	return "", CoachGrantBefore{}, errors.Join(ErrNotSigned, apiError(status, raw))
}

// CoachGiven are the tools a job's signed yes gave Coach on the caller's
// account and that aren't connected yet, as apps/api keeps them. An apps/api
// that doesn't say has none.
func (c *Client) CoachGiven(ctx context.Context, key string) ([]string, error) {
	status, raw, err := c.do(ctx, key, http.MethodGet, "/v1/me/coach-given", nil)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil
	}
	if status != http.StatusOK {
		return nil, apiError(status, raw)
	}
	var out struct {
		Tools []string `json:"tools"`
	}
	return out.Tools, json.Unmarshal(raw, &out)
}

// CoachCards has apps/api issue the Cards for those tools, on the terms it
// kept, once they're connected, and answers the ids it issued.
func (c *Client) CoachCards(ctx context.Context, key string) ([]string, error) {
	status, raw, err := c.do(ctx, key, http.MethodPost, "/v1/me/coach-given/cards", map[string]any{})
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, apiError(status, raw)
	}
	var out struct {
		Issued []string `json:"issued"`
	}
	return out.Issued, json.Unmarshal(raw, &out)
}

type deviceGrantKey struct{}

// WriteBeforeHeader carries the digest of what a coach grant's write
// replaces, as apps/api checked it: the write lands only over it.
const WriteBeforeHeader = "KIFF-Write-Before"

type writeBeforeKey struct{}

// WithWriteBefore has every call to apps/api made with ctx say what it
// replaces (WriteBeforeHeader).
func WithWriteBefore(ctx context.Context, before string) context.Context {
	return context.WithValue(ctx, writeBeforeKey{}, before)
}

// WriteBeforeFrom returns the digest ctx carries, or "".
func WriteBeforeFrom(ctx context.Context) string {
	b, _ := ctx.Value(writeBeforeKey{}).(string)
	return b
}

// CoachGrantBefore is what a coach grant's two writes replace, as apps/api
// checked it: the stored contract's digest and the stored targets'.
type CoachGrantBefore struct {
	Contract string `json:"contract"`
	Targets  string `json:"targets"`
}

// WithDeviceGrant has every call to apps/api made with ctx carry grant.
func WithDeviceGrant(ctx context.Context, grant string) context.Context {
	return context.WithValue(ctx, deviceGrantKey{}, grant)
}

// DeviceGrantFrom returns the grant ctx carries, or "".
func DeviceGrantFrom(ctx context.Context) string {
	g, _ := ctx.Value(deviceGrantKey{}).(string)
	return g
}

// Me resolves the key. Only apps/api's own 401 is ErrUnauthorized, a refused
// key, and its 403 ErrForbidden, the key refused here. Every other answer
// says nothing about the key (a 5xx, a timeout, a throttle, a route missing
// mid-deploy, a body that isn't the identity, or no answer): it is
// ErrUnavailable, which the gateway answers 503 to try again. Read as a
// refused key, it would end a caller's paused run whose key is fine.
func (c *Client) Me(ctx context.Context, key string) (Me, error) {
	status, raw, err := c.do(ctx, key, http.MethodGet, "/v1/me?email=no", nil)
	if err != nil {
		if errors.Is(err, ErrUnauthorized) {
			return Me{}, err
		}
		return Me{}, errors.Join(ErrUnavailable, err)
	}
	switch {
	case status == http.StatusForbidden:
		return Me{}, errors.Join(ErrForbidden, apiError(status, raw))
	case status != http.StatusOK:
		return Me{}, errors.Join(ErrUnavailable, apiError(status, raw))
	}
	var m Me
	if err := json.Unmarshal(raw, &m); err != nil {
		return Me{}, errors.Join(ErrUnavailable, fmt.Errorf("kiffapi: reading /v1/me's answer: %w", err))
	}
	// Only the verified API answer can enrich the request log. Never
	// classify an unverified token from its prefix or caller headers.
	kind := "person"
	if m.APIKey {
		kind = "account_key"
	}
	if m.AgentID != "" {
		kind = "agent"
	}
	if strings.HasPrefix(key, "kiff_oat_") {
		kind = "oauth"
	}
	requestlog.Authenticated(ctx, kind, m.TenantID, m.AgentID)
	return m, nil
}

// AgentCard is the caller's own read of the Cards that apply to its
// gateway calls (GET /v1/me/card). The numbers are as of the read;
// every call is still decided when it is made.
type AgentCard struct {
	AgentID string `json:"agent_id"`
	Cards   []Card `json:"cards"`
	// OwnList: the agent is a taf, which keeps its own list of items with no
	// Card. False from an API that doesn't say.
	OwnList bool `json:"own_list"`
	// ToolNames is, for each of the agent's tools that has the same tool of the
	// same app beside it, for another account, the name its person signed it by:
	// "" where that isn't known. Empty for an agent with one account of each app.
	ToolNames map[string]string `json:"tool_names,omitempty"`
}

// Card is one Card in an AgentCard.
type Card struct {
	ID         string      `json:"id"`
	Grants     []CardGrant `json:"grants"`
	Limits     []CardLimit `json:"limits"`
	OnExceed   string      `json:"on_exceed"`
	ValidUntil *time.Time  `json:"valid_until,omitempty"`
	// Environment is the one environment the Card applies in, when it names
	// one: another agent's Cards come from every environment (OtherAgentCard).
	Environment string `json:"environment,omitempty"`
	// Title is the Card's name for people, when it has one.
	Title string `json:"title,omitempty"`
	// Lines are the Card as its owner signed it, in KIFF's own words: what
	// it opens, its purchase rule, its totals. Its limits alone don't say
	// all of it (a purchase rule isn't a limit).
	Lines []string `json:"lines,omitempty"`
}

// CardGrant is an action a Card allows, with its per-call limits.
type CardGrant struct {
	Action       string         `json:"action"`
	PerActionMax []PerActionMax `json:"per_action_max,omitempty"`
	// Resources limits the grant to named resources.
	Resources *CardResources `json:"resources,omitempty"`
	// Closed are the classes KIFF refuses on this grant's tool until the
	// owner opens them on the Card (K4): irreversible, delete or money.
	Closed []string `json:"closed,omitempty"`
}

// CardResources is a grant's resource scope: the calls it covers name
// one of Values in Parameter.
type CardResources struct {
	Parameter string   `json:"parameter"`
	Values    []string `json:"values"`
}

// PerActionMax caps one call: quantity is "sum(<argument>)".
type PerActionMax struct {
	Quantity string `json:"quantity"`
	Max      int64  `json:"max"`
}

// CardLimit is a total over a window, with what is used and left.
// Status is "unavailable" when the use could not be read.
type CardForecast struct {
	State              string     `json:"state"`
	ObservationSeconds int64      `json:"observation_seconds"`
	ObservedAt         time.Time  `json:"observed_at"`
	RunsOutAt          *time.Time `json:"runs_out_at,omitempty"`
	ResetsAt           *time.Time `json:"resets_at,omitempty"`
	NextCapacityAt     *time.Time `json:"next_capacity_at,omitempty"`
	Rate               float64    `json:"quantity_per_second,omitempty"`
}

type CardLimit struct {
	// Origin is "guard" for KIFF's safety ceiling, "" for the owner's total.
	Origin          string          `json:"origin,omitempty"`
	Forecast        *CardForecast   `json:"forecast,omitempty"`
	Measure         string          `json:"measure"`
	BaseLimit       int64           `json:"base_limit"`
	ExtraRoom       int64           `json:"extra_room"`
	RoomGrants      json.RawMessage `json:"room_grants"`
	GrossAuthorized int64           `json:"gross_authorized"`
	Released        int64           `json:"released"`
	NetCounted      int64           `json:"net_counted"`
	Quantity        string          `json:"quantity"`
	Limit           int64           `json:"limit"`
	Window          string          `json:"window"`
	Used            int64           `json:"used"`
	Remaining       int64           `json:"remaining"`
	Status          string          `json:"status"`
	// Per names the argument a per-item total counts each value of apart
	// ("invoice_id"), with status "per_item": it has no single used or left.
	Per string `json:"per,omitempty"`
	// Actions, when set, are the only tools whose calls the total counts;
	// empty counts every tool the Card covers.
	Actions []string `json:"actions,omitempty"`
	// Unit and Scale say what a summed amount means (unit EUR, scale 2:
	// 8000 is 80.00 EUR), when the domain declares it. Empty unit: bare.
	Unit  string `json:"unit,omitempty"`
	Scale int    `json:"scale,omitempty"`
}

// AgentCard reads the caller's own Cards. During a trial against a draft
// (trial is its id, kiff/tafs#107), the Cards that draft would leave; "" or
// "live", the Cards in force.
func (c *Client) AgentCard(ctx context.Context, key, trial string) (AgentCard, error) {
	path := "/v1/me/card"
	if strings.HasPrefix(trial, "drf_") {
		path += "?trial=" + url.QueryEscape(trial)
	}
	status, raw, err := c.do(ctx, key, http.MethodGet, path, nil)
	if errors.Is(err, ErrUnauthorized) {
		return AgentCard{}, err // KIFF answered: the key is refused
	}
	if err != nil {
		return AgentCard{}, errors.Join(ErrUnavailable, err)
	}
	if status != http.StatusOK {
		// A 5xx is no answer; a 4xx is one (a revoked or unknown key).
		if status >= 500 {
			return AgentCard{}, errors.Join(ErrUnavailable, apiError(status, raw))
		}
		return AgentCard{}, apiError(status, raw)
	}
	var card AgentCard
	if err := json.Unmarshal(raw, &card); err != nil {
		return AgentCard{}, err
	}
	return card, nil
}

// OtherAgentCard is Setup's read of another agent's live Cards, with what
// each limit has used and has left (kiff/tafs#214): apps/api answers it only
// for a key with the setup_reader role.
func (c *Client) OtherAgentCard(ctx context.Context, key, agent string) (AgentCard, error) {
	status, raw, err := c.do(ctx, key, http.MethodGet, "/v1/me/card?agent="+url.QueryEscape(agent), nil)
	if err != nil {
		return AgentCard{}, err
	}
	if status == http.StatusNotFound {
		return AgentCard{}, errors.Join(ErrNoSuchAgent, apiError(status, raw))
	}
	if status != http.StatusOK {
		return AgentCard{}, apiError(status, raw)
	}
	var card AgentCard
	if err := json.Unmarshal(raw, &card); err != nil {
		return AgentCard{}, err
	}
	return card, nil
}

// RequestToolCall records TOOL_CALL_REQUESTED for a new ToolCall entity.
func (c *Client) RequestToolCall(ctx context.Context, key, domain, entityID, agentID string, at time.Time) error {
	ev := map[string]any{
		"id": "evt-" + entityID, "adapter": "cloud", "type": "TOOL_CALL_REQUESTED",
		"source": "kiff-gateway", "received_at": at.UTC().Format(time.RFC3339),
		"entity_id": entityID, "entity_type": "ToolCall", "actor_id": agentID,
		"payload": map[string]any{},
	}
	status, raw, err := c.do(ctx, key, http.MethodPost, "/v1/events/raw?domain="+url.QueryEscape(domain), ev)
	if err != nil {
		return err
	}
	if status != http.StatusOK && status != http.StatusCreated && status != http.StatusAccepted {
		return apiError(status, raw)
	}
	return nil
}

// Decide asks for a decision. A response that carries an outcome is a
// decision whatever its status; anything else is an error.
func (c *Client) Decide(ctx context.Context, key string, p Proposal) (Decision, error) {
	status, raw, err := c.do(ctx, key, http.MethodPost, "/v1/proposals/decide", p)
	if err != nil {
		return Decision{}, err
	}
	var d Decision
	if json.Unmarshal(raw, &d) == nil && d.Outcome != "" {
		return d, nil
	}
	return Decision{}, apiError(status, raw)
}

// TrialCall is one call a trial of an agent's next version makes
// (kiff/tafs#107), asked of POST /v1/gateway/trial. Draft is whose Cards
// decide it: "live", or a draft's id.
type TrialCall struct {
	ActionName string         `json:"action_name"`
	Parameters map[string]any `json:"parameters"`
	Draft      string         `json:"draft"`
	// Run is the trial's run: its earlier allowed writes count toward
	// the Cards' limits for this one.
	Run string `json:"run"`
}

// TrialDecision is KIFF's answer to a trial call: "allowed", "held" or
// "refused". KIFF records nothing for it.
type TrialDecision struct {
	Decision string   `json:"decision"`
	Reasons  []string `json:"reasons"`
	Message  string   `json:"message"`
}

// Trial asks how the key's agent's Cards would decide c. A response
// without a decision is an error.
func (c *Client) Trial(ctx context.Context, key string, t TrialCall) (TrialDecision, error) {
	status, raw, err := c.do(ctx, key, http.MethodPost, "/v1/gateway/trial", t)
	if err != nil {
		return TrialDecision{}, err
	}
	var d TrialDecision
	if status == http.StatusOK && json.Unmarshal(raw, &d) == nil && d.Decision != "" {
		return d, nil
	}
	return TrialDecision{}, apiError(status, raw)
}

// TrialOpen reports whether draft is being tried (kiff/tafs#173), as
// GET /v1/me/agent-drafts/{id}/trial says to the draft's agent: then its
// trial's calls are sent. A draft never tried, another agent's, or any other
// 4xx is not; a 5xx or no answer is an error, and then nothing is sent.
func (c *Client) TrialOpen(ctx context.Context, key, draft string) (bool, error) {
	status, raw, err := c.do(ctx, key, http.MethodGet, "/v1/me/agent-drafts/"+url.PathEscape(draft)+"/trial", nil)
	if err != nil {
		return false, err
	}
	switch status {
	case http.StatusOK:
		var t struct {
			Status string `json:"status"`
		}
		if err := json.Unmarshal(raw, &t); err != nil {
			return false, err
		}
		return t.Status == "trying", nil
	case http.StatusNotFound:
		return false, nil
	}
	// Any other answer KIFF gave about the request (refused, unknown, not
	// the agent's) is not a trial it may send for: decided only, as before.
	// Only KIFF failing to answer is an error, and then nothing is sent.
	if status >= 400 && status < 500 {
		return false, nil
	}
	return false, apiError(status, raw)
}

// PermitTarget is where an action's execution permit goes.
type PermitTarget struct {
	// Domain is the domain whose Cards authorize the action: the gateway's.
	Domain    string `json:"domain"`
	Action    string `json:"action"`
	Tool      string `json:"tool"`
	Audience  string `json:"audience"`
	AmountArg string `json:"amount_argument,omitempty"`
	// ResourceArg is bound like the amount: the resource the Card read is
	// the one in the signed arguments.
	ResourceArg string `json:"resource_argument,omitempty"`
	// AmountLookedUp: the amount is read from the resource, never signed
	// (amount_lookup).
	AmountLookedUp bool `json:"amount_looked_up,omitempty"`
	// AmountDecimal: the signed amount is a decimal string, counted in
	// minor units at AmountScale (connection profiles).
	AmountDecimal bool `json:"amount_decimal,omitempty"`
	AmountScale   int  `json:"amount_scale,omitempty"`
	// AmountPath and ResourcePath: a relay tool's nested governed values.
	AmountPath   string `json:"amount_path,omitempty"`
	ResourcePath string `json:"resource_path,omitempty"`
}

// SetPermitTargets replaces the account's permit targets. It needs the
// same authority as ApplyDomain (domains.manage), so only the owner's or
// an admin's key can say where an action's permit goes.
func (c *Client) SetPermitTargets(ctx context.Context, key string, ts []PermitTarget) error {
	if ts == nil {
		ts = []PermitTarget{}
	}
	status, raw, err := c.do(ctx, key, http.MethodPut, "/v1/me/permit-targets", map[string]any{"targets": ts})
	if err != nil {
		return unanswered(err)
	}
	if status != http.StatusOK {
		return writeError(status, raw)
	}
	return nil
}

// writeError is apps/api's answer to a write it didn't make: ErrUnavailable too where it couldn't (a 5xx), so that whoever asked
// tries again, and its refusal alone where it wouldn't.
func writeError(status int, raw []byte) error {
	if status >= http.StatusInternalServerError {
		return errors.Join(ErrUnavailable, apiError(status, raw))
	}
	return apiError(status, raw)
}

// unanswered is a write that apps/api never answered: ErrUnavailable, unless it refused the key.
func unanswered(err error) error {
	if errors.Is(err, ErrUnauthorized) {
		return err
	}
	return errors.Join(ErrUnavailable, err)
}

// ApplyDomain replaces the named domain's contract, or creates it the
// first time. Going through the API (never Postgres) makes the running
// API drop its cached copy.
func (c *Client) ApplyDomain(ctx context.Context, key, domain, yaml string) error {
	put, err := c.yaml(ctx, key, http.MethodPut, "/v1/me/domains/"+url.PathEscape(domain), yaml)
	if err != nil {
		return unanswered(err)
	}
	if put.status == http.StatusOK || put.status == http.StatusCreated {
		return nil
	}
	if put.status != http.StatusNotFound {
		return writeError(put.status, put.body)
	}
	post, err := c.yaml(ctx, key, http.MethodPost, "/v1/me/domains", yaml)
	if err != nil {
		return unanswered(err)
	}
	if post.status == http.StatusOK || post.status == http.StatusCreated {
		return nil
	}
	return writeError(post.status, post.body)
}

// PreviewDraft asks apps/api to word draft (an agent draft's body) against
// contract, the gateway contract a batch would apply, with the batch's
// tool titles: apps/api's answer, as it gave it, and its status. Nothing is
// stored (POST /v1/connections/batch/preview).
func (c *Client) PreviewDraft(ctx context.Context, key string, draft json.RawMessage, contract string, titles map[string]string, classes map[string]ToolClass) (int, []byte, error) {
	var body map[string]any
	if err := json.Unmarshal(draft, &body); err != nil || body == nil {
		return 0, nil, errors.New("kiffapi: the draft is a JSON object")
	}
	body["contract"] = contract
	if len(titles) > 0 {
		body["titles"] = titles
	}
	if len(classes) > 0 {
		body["classes"] = classes
	}
	return c.do(ctx, key, http.MethodPost, "/v1/me/agent-drafts/preview", body)
}

// ToolClass is a tool's class as a batch's preview sends it (the batch's
// tools, as connecting them would store them): KIFF fills a draft's
// openings from it. Opens is the stored class_opens, as it is.
type ToolClass struct {
	Class       string          `json:"class"`
	Opens       json.RawMessage `json:"opens,omitempty"`
	Conditioned bool            `json:"conditioned,omitempty"`
	Unknown     bool            `json:"unknown,omitempty"`
	// Floor is the lowest kind a Card may sign for the tool
	// (ClassRecord.Floor).
	Floor string `json:"floor,omitempty"`
	// Sheds: a call that sends only harmless arguments is a plain change
	// (ClassRecord.Sheds).
	Sheds bool `json:"sheds,omitempty"`
	// Platform: the tool is the platform's own (ClassRecord.Platform).
	Platform *bool `json:"platform,omitempty"`
	// Reaches is who its calls can reach (ClassRecord.Reaches).
	Reaches json.RawMessage `json:"reaches,omitempty"`
	// SaidOf is the digest its person's own word on it is bound to (ClassRecord.SaidOf).
	SaidOf string `json:"said_of,omitempty"`
}

type rawResp struct {
	status int
	body   []byte
}

func (c *Client) yaml(ctx context.Context, key, method, path, body string) (rawResp, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, strings.NewReader(body))
	if err != nil {
		return rawResp{}, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/yaml")
	if id := requestlog.ID(ctx); id != "" {
		req.Header.Set(requestlog.Header, id)
	}
	// As do sends them: the account a person named, and a phone's device
	// grant, without which apps/api refuses the contract a phone's signed
	// control connection saves (kiff/tafs#206).
	if t := TenantFrom(ctx); t != "" {
		req.Header.Set(TenantHeader, t)
	}
	if g := DeviceGrantFrom(ctx); g != "" {
		req.Header.Set(DeviceGrantHeader, g)
	}
	if b := WriteBeforeFrom(ctx); b != "" {
		req.Header.Set(WriteBeforeHeader, b)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return rawResp{}, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized {
		return rawResp{}, ErrUnauthorized
	}
	return rawResp{status: resp.StatusCode, body: b}, err
}

// TenantHeader selects which of a person's accounts a session request
// operates on. The gateway forwards it from the dashboard's
// request; it is a selector, and apps/api checks the membership.
const TenantHeader = "Kiff-Tenant"

type tenantKey struct{}

// WithTenant carries the selected account to the calls made with ctx.
func WithTenant(ctx context.Context, tenant string) context.Context {
	if tenant == "" {
		return ctx
	}
	return context.WithValue(ctx, tenantKey{}, tenant)
}

// TenantFrom returns the selected account, or "".
func TenantFrom(ctx context.Context) string {
	t, _ := ctx.Value(tenantKey{}).(string)
	return t
}

// Hold is where one of the agent's held calls stands, by the exception id
// the gateway recorded with it (GET /v1/me/holds). Status is the
// exception's as of the read: held, approved, changed, consumed, rejected,
// expired or invalidated.
type Hold struct {
	ExceptionID string `json:"exception_id"`
	Action      string `json:"action"`
	Status      string `json:"status"`
	// Withdrawn: the agent withdrew this hold when its run was cancelled,
	// so it is invalidated by the agent's own act, not by the
	// owner or the Card.
	Withdrawn  bool       `json:"withdrawn,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
	// NextStep and Note are, for a rejected hold, what the owner asked the
	// agent to do instead; empty for a plain refusal.
	NextStep string `json:"next_step,omitempty"`
	Note     string `json:"note,omitempty"`
}

// Holds reads where the caller's own held calls stand. Read only: nothing
// is decided or redeemed.
func (c *Client) Holds(ctx context.Context, key string, ids []string) ([]Hold, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	status, raw, err := c.do(ctx, key, http.MethodGet, "/v1/me/holds?ids="+url.QueryEscape(strings.Join(ids, ",")), nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, apiError(status, raw)
	}
	var out struct {
		Holds []Hold `json:"holds"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Holds, nil
}

// AskAgain says that another run of the agent makes the call the hold waits
// for. joined: it's the same question, still open, and the same person's
// (runGrant, as KIFF checks it), and KIFF counted the ask; hold says whether
// it's waiting or approved. Not joined: the call asks for itself.
func (c *Client) AskAgain(ctx context.Context, key, exception, runGrant string) (hold Hold, joined bool, err error) {
	body := map[string]string{}
	if runGrant != "" {
		body["run_grant"] = runGrant
	}
	status, raw, err := c.do(ctx, key, http.MethodPost, "/v1/me/holds/"+url.PathEscape(exception)+"/again", body)
	switch {
	case err != nil:
		return Hold{}, false, err
	case status == http.StatusConflict || status == http.StatusNotFound:
		return Hold{}, false, nil
	case status != http.StatusOK:
		return Hold{}, false, apiError(status, raw)
	}
	if err := json.Unmarshal(raw, &hold); err != nil {
		return Hold{}, false, err
	}
	return hold, true, nil
}

// ProfileApproval is apps/api's check that the owner's signed approval
// covers a profile and KIFF's words for it (connection profiles: the owner's approval).
type ProfileApproval struct {
	Valid         bool   `json:"valid"`
	Reason        string `json:"reason"`
	ProfileSHA256 string `json:"profile_sha256"`
	WordsSHA256   string `json:"words_sha256"`
	DeviceID      string `json:"device_id"`
	SignedAt      string `json:"signed_at"`
}

// ErrInvalidProfile: apps/api refused the profile itself; the error says why.
var ErrInvalidProfile = errors.New("kiffapi: invalid profile")

// CheckProfileApproval asks apps/api, with the connector's key, whether
// approval (the signed planque approve request) covers profile.
func (c *Client) CheckProfileApproval(ctx context.Context, key string, profile, approval json.RawMessage) (ProfileApproval, error) {
	status, raw, err := c.do(ctx, key, http.MethodPost, "/v1/me/profile-approvals",
		map[string]json.RawMessage{"profile": profile, "approval": approval})
	switch {
	case errors.Is(err, ErrUnauthorized):
		return ProfileApproval{}, err
	case err != nil:
		return ProfileApproval{}, errors.Join(ErrUnavailable, err)
	case status == http.StatusOK:
		var a ProfileApproval
		if err := json.Unmarshal(raw, &a); err != nil {
			return ProfileApproval{}, errors.Join(ErrUnavailable, err)
		}
		return a, nil
	case status == http.StatusUnprocessableEntity:
		var e struct {
			Detail string `json:"detail"`
		}
		_ = json.Unmarshal(raw, &e)
		return ProfileApproval{}, fmt.Errorf("%w: %s", ErrInvalidProfile, e.Detail)
	case status >= 500:
		return ProfileApproval{}, errors.Join(ErrUnavailable, apiError(status, raw))
	}
	return ProfileApproval{}, apiError(status, raw)
}

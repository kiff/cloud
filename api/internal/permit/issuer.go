package permit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kiff/cloud/contract"
)

// Request is what a decide request carries when the call's connection
// is in verify or relay mode: the exact arguments the gateway
// will forward, from which apps/api computes args_sha256 itself. Tool and
// Audience are optional and only checked: the permit carries the action's
// Target, which the account configured, never what the request names.
type Request struct {
	Audience  string          `json:"audience,omitempty"`
	Tool      string          `json:"tool,omitempty"`
	Arguments json.RawMessage `json:"arguments"`
	// Pins are what the relay sets in the vendor's own body after the
	// permit (Qonto's status: draft, Stripe's account, a refund marker),
	// as its registration said: signed beside the arguments (Detail.Pins).
	Pins []Pin `json:"pins,omitempty"`
}

// ErrInvalid: the permit request is malformed. ErrSubstituted: it names a
// tool or audience other than the action's target. ErrUnsignable: its
// arguments carry a number no permit can sign exactly (ErrUnsafeNumber),
// such as an 18-digit id sent as a number; as a string it can be signed.
var (
	ErrInvalid     = errors.New("permit: invalid request")
	ErrSubstituted = errors.New("permit: the request names another tool or audience than the action's target")
	ErrUnsignable  = errors.New("permit: an argument is a number beyond what a permit signs exactly")
)

// BindingFor computes the binding for the action's target t.
func (r Request) BindingFor(t Target) (Binding, error) {
	if (r.Tool != "" && r.Tool != t.Tool) || (r.Audience != "" && r.Audience != t.Audience) {
		return Binding{}, ErrSubstituted
	}
	if len(r.Arguments) == 0 || r.Arguments[0] != '{' {
		return Binding{}, ErrInvalid
	}
	h, err := ArgsSHA256(r.Arguments)
	if errors.Is(err, ErrUnsafeNumber) {
		return Binding{}, ErrUnsignable
	}
	if err != nil {
		return Binding{}, ErrInvalid
	}
	pins, err := canonicalPins(r.Pins)
	if err != nil {
		return Binding{}, ErrInvalid
	}
	return Binding{Tool: t.Tool, ArgsSHA256: h, Audience: t.Audience, Pins: pins}, nil
}

// SameGoverned reports whether params, the parameters the Card evaluates,
// are exactly the target's governed arguments as they appear in the signed
// arguments: the amount argument and the resource argument where the
// target names them, and nothing else. Numbers compare as JSON numbers
// (80 and 80.0 are equal). A looked-up amount is never in the signed
// arguments: the Card evaluates the whole amount the gateway read for the
// resource they name.
func (r Request) SameGoverned(t Target, params map[string]any) bool {
	var top map[string]json.RawMessage
	if json.Unmarshal(r.Arguments, &top) != nil {
		return false
	}
	// The governed values, by the names the Card uses, wherever the signed
	// arguments carry them: at the top level, or at the target's path.
	args := map[string]json.RawMessage{}
	for k, v := range top {
		args[k] = v
	}
	for name, path := range map[string]string{t.AmountArg: t.AmountPath, t.ResourceArg: t.ResourcePath} {
		if path == "" || name == "" {
			continue
		}
		delete(args, name)
		if v, ok := atPath(r.Arguments, path); ok {
			args[name] = v
		}
	}
	want := map[string]json.RawMessage{}
	if t.AmountLookedUp {
		if _, signed := args[t.AmountArg]; signed {
			return false
		}
		b, err := json.Marshal(params[t.AmountArg])
		if err != nil {
			return false
		}
		if n, err := json.Number(b).Int64(); err != nil || n < 0 {
			return false
		}
		want[t.AmountArg] = b
	} else if t.AmountDecimal {
		// The signed amount is a decimal string; the Card counts it in
		// minor units, converted exactly or not at all.
		var s string
		if json.Unmarshal(args[t.AmountArg], &s) != nil {
			return false
		}
		n, ok := MinorUnits(s, t.AmountScale)
		if !ok {
			return false
		}
		want[t.AmountArg] = json.RawMessage(strconv.FormatInt(n, 10))
	} else if t.AmountArg != "" {
		v, ok := args[t.AmountArg]
		if !ok {
			return false
		}
		want[t.AmountArg] = v
	}
	if t.ResourceArg != "" {
		v, ok := args[t.ResourceArg]
		if !ok {
			return false
		}
		want[t.ResourceArg] = v
	}
	if len(params) != len(want) {
		return false
	}
	for k, v := range params {
		w, ok := want[k]
		if !ok {
			return false
		}
		got, err := json.Marshal(v)
		if err != nil {
			return false
		}
		a, err1 := Canonicalize(got)
		b, err2 := Canonicalize(w)
		if err1 != nil || err2 != nil || string(a) != string(b) {
			return false
		}
	}
	return true
}

// Issuer mints permits.
type Issuer struct {
	Key Key
	// Targets says where each action's permit goes.
	Targets Targets
	// Others are published alongside Key (the next key, or a retired one
	// whose permits may not have expired yet).
	Others   []PublicKey
	Store    Store
	Iss      string
	Lifetime time.Duration
	Now      func() time.Time
}

func (i *Issuer) now() time.Time {
	if i.Now != nil {
		return i.Now()
	}
	return time.Now()
}

// Bind records the request's binding for (tenant, op) at the operation's
// first decision and returns what is recorded, and whether this call
// created it.
func (i *Issuer) Bind(ctx context.Context, tenantID, op string, b Binding) (Binding, bool, error) {
	key, err := pinsKey(b.Pins)
	if err != nil {
		return Binding{}, false, err
	}
	b.PinsKey = key
	return i.Store.Bind(ctx, tenantID, op, b, i.now())
}

// Mint signs the operation's one permit from its stored binding. minted
// is false, with no token, when the operation already has its permit. act
// is the person the call is for, from its run grant; "" for none. run is
// the run that made the call, from its KIFF-Run; "" for none.
// approval is the held call the owner approved, when that approval is what
// authorizes this one; "" when a Card's room did.
func (i *Issuer) Mint(ctx context.Context, tenantID, sub, op, card, act, run, approval string, b Binding) (token string, minted bool, err error) {
	life := i.Lifetime
	if life <= 0 {
		life = DefaultLifetime
	}
	if life > MaxLifetime {
		life = MaxLifetime
	}
	now := i.now()
	c := Claims{
		Iss: i.Iss, Aud: b.Audience, Sub: sub, Iat: now.Unix(), Exp: now.Add(life).Unix(), Jti: NewJTI(),
		Details: []Detail{{Type: DetailType, Tenant: tenantID, Tool: b.Tool, ArgsSHA256: b.ArgsSHA256,
			Op: op, Card: card, Decision: op, Approval: approval, DecidedBy: decidedByOf(ctx, approval), ToBuy: approval == "" && toBuyOf(ctx), Run: run, Hold: HoldOf(ctx), Does: doesOf(ctx), Pins: signedPins(b.Pins, op), SettledPays: SettledPaysOf(ctx)}},
	}
	if act != "" {
		c.Act = &Actor{Sub: act}
	}
	// Sign before marking: a mark without a token would leave the
	// operation unable to run, a token without a mark is never sent.
	tok, err := i.Key.Sign(c)
	if err != nil {
		return "", false, err
	}
	ok, err := i.Store.MarkMinted(ctx, tenantID, op, c.Jti, now)
	if err != nil || !ok {
		return "", false, err
	}
	return tok, true, nil
}

// JWKSHandler serves the published keys at
// /.well-known/kiff-permit-keys.json. Verifiers refetch at least every
// five minutes, so caches may keep it that long.
func (i *Issuer) JWKSHandler() http.Handler {
	body, _ := json.Marshal(JWKS(i.Key.Public(), i.Others))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/jwk-set+json")
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		_, _ = w.Write(body)
	})
}

// JWKSPath is where the keys are published.
const JWKSPath = "/.well-known/kiff-permit-keys.json"

// atPath is the raw value at a dotted path of names in a JSON object.
func atPath(raw json.RawMessage, path string) (json.RawMessage, bool) {
	cur := raw
	for _, seg := range strings.Split(path, ".") {
		var m map[string]json.RawMessage
		if json.Unmarshal(cur, &m) != nil {
			return nil, false
		}
		v, ok := m[seg]
		if !ok {
			return nil, false
		}
		cur = v
	}
	return cur, true
}

type doesKey struct{}

// WithDoes marks ctx as minting a permit for a call that does this
// (Detail.Does).
func WithDoes(ctx context.Context, does string) context.Context {
	return context.WithValue(ctx, doesKey{}, does)
}

func doesOf(ctx context.Context) string {
	s, _ := ctx.Value(doesKey{}).(string)
	return s
}

type settledPaysKey struct{}

// WithSettledPays marks ctx as minting the permit of a pay, or of its describe, which
// names these pays (Detail.SettledPays).
func WithSettledPays(ctx context.Context, pays []contract.SettledPay) context.Context {
	return context.WithValue(ctx, settledPaysKey{}, pays)
}

// SettledPaysOf are the pays ctx mints a permit to name, or none.
func SettledPaysOf(ctx context.Context) []contract.SettledPay {
	pays, _ := ctx.Value(settledPaysKey{}).([]contract.SettledPay)
	return pays
}

type byCardKey struct{}

// WithDecidedByCard marks ctx as minting a permit for a purchase its Card
// decided (Detail.DecidedBy).
func WithDecidedByCard(ctx context.Context) context.Context {
	return context.WithValue(ctx, byCardKey{}, true)
}

// decidedByOf is never said beside an approval: one permit has one of them.
func decidedByOf(ctx context.Context, approval string) string {
	if by, _ := ctx.Value(byCardKey{}).(bool); by && approval == "" {
		return DecidedByCard
	}
	return ""
}

type toBuyKey struct{}

// WithToBuy marks ctx as minting a permit for a step that a Card which buys by itself let go (Detail.ToBuy).
func WithToBuy(ctx context.Context) context.Context {
	return context.WithValue(ctx, toBuyKey{}, true)
}

func toBuyOf(ctx context.Context) bool {
	to, _ := ctx.Value(toBuyKey{}).(bool)
	return to
}

type holdKey struct{}

// WithHold marks ctx as minting a permit for a call whose price KIFF's
// meter holds as hold: the permit names it (Detail.Hold).
func WithHold(ctx context.Context, hold string) context.Context {
	return context.WithValue(ctx, holdKey{}, hold)
}

// HoldOf is the hold ctx mints a permit for, or "".
func HoldOf(ctx context.Context) string {
	s, _ := ctx.Value(holdKey{}).(string)
	return s
}

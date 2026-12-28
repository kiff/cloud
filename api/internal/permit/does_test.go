package permit

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kiff/cloud/contract"
)

// A look its person allowed is signed as a look: their yes doesn't change what it reads.
func TestAnAllowedLookStaysALook(t *testing.T) {
	is := &Issuer{Key: testKey(t), Store: NewMemoryStore()}
	b := Binding{Tool: "read_mail", ArgsSHA256: "h", Audience: "https://relay.example"}
	if _, _, err := is.Bind(t.Context(), "t1", "op_1", b); err != nil {
		t.Fatal(err)
	}
	tok, minted, err := is.Mint(WithDoes(t.Context(), contract.DoesLook), "t1", "rae", "op_1", "card_1", "", "", "exc_1", b)
	if err != nil || !minted {
		t.Fatal(minted, err)
	}
	_, c := decodeToken(t, tok, is.Key.Public().Pub)
	if d := c.Details[0]; d.Does != contract.DoesLook || d.Approval != "exc_1" {
		t.Fatalf("signed as %q, approval %q", d.Does, d.Approval)
	}
}

// Invariant: a permit says that a call is a purchase's only where its Card let it go with nobody asked
// Category: authority
// Attack: a call its person approved, or one no Card that buys let go, is signed as a purchase's own step
// Refused: the word stands on neither
func TestAPurchasesStepIsSaidOnlyWhereNobodyWasAsked(t *testing.T) {
	is := &Issuer{Key: testKey(t), Store: NewMemoryStore()}
	b := Binding{Tool: "browse_act", ArgsSHA256: "h", Audience: "https://relay.example"}
	for op, c := range map[string]struct {
		buys     bool
		approval string
		want     string
	}{"op_step": {true, "", `"to_buy":true`}, "op_approved": {true, "exc_1", ""}, "op_other": {false, "", ""}} {
		if _, _, err := is.Bind(t.Context(), "t1", op, b); err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()
		if c.buys {
			ctx = WithToBuy(ctx)
		}
		tok, minted, err := is.Mint(ctx, "t1", "shop", op, "card_1", "", "", c.approval, b)
		if err != nil || !minted {
			t.Fatal(minted, err)
		}
		_, claims := decodeToken(t, tok, is.Key.Public().Pub)
		raw, err := json.Marshal(claims.Details[0])
		if err != nil || strings.Contains(string(raw), "to_buy") != (c.want != "") || !strings.Contains(string(raw), c.want) || claims.Details[0].DecidedBy != "" {
			t.Errorf("%s: %s %v", op, raw, err)
		}
	}
}

package permit

import (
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

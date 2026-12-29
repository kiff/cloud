package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/kiff/cloud/contract"
)

// SaidOfParam tells KIFF that a person's own word may decide this call, and which tool that word has to be of (contract.ParamSaidOf).
const SaidOfParam = contract.ParamSaidOf

// SaidOf is the digest of t as it is now, where only its person can say what it does and who sees it, or "": nobody reviewed it, and
// what holds its calls is that alone (unproved, or a verb no rule knows). It rests on facts, and a word in the name takes it away and
// never gives it: a tool that's marked read-only or destructive, that moves money, that hands out access or a link, that carries an
// address, or whose class any rule or row gave, has none, so no answer of theirs lowers it.
//
// A look by its vendor's own mark (looksByItsMark) has one of its own, which no other tool's can stand for: a Card that names it as a
// look signs that one, and it's gone the day the vendor takes its mark away.
func (t Tool) SaidOf(c Class, by string) string {
	look := t.looksByItsMark(c, by)
	if !look && (c != ClassIrreversible || by != ClassByUnproved && by != ClassByUnknown || t.known() || t.ReadOnly || t.Money || t.AmountArg != "" ||
		t.accessNamed() || t.answerHandsOut() || t.reachesUnbound()) {
		return ""
	}
	shape := schemaShape(t.InputSchema)
	if shape == nil {
		return ""
	}
	sum := sha256.New()
	parts := [][]byte{[]byte(t.App), []byte(t.classedName()), shape}
	if t.NoSignIn {
		// Nobody vouches for the server, so a word its person gave stands for what the tool said of itself then, too.
		parts = append(parts, []byte(t.Description))
	}
	if look {
		parts = append(parts, []byte("a look, by its vendor's mark"))
	}
	for _, part := range parts {
		sum.Write(part)
		sum.Write([]byte{0})
	}
	return "sha256:" + hex.EncodeToString(sum.Sum(nil))
}

// callSaidOf is SaidOf for one call, "" too where the call itself carries a sum of money: what it carries decides, and not what was
// said of the tool. And "" where this call is held for more than its tool is: one that asks for a link or a key, or
// that carries a value from the person's records.
func (t Tool) callSaidOf(c Class, by string, args map[string]any) string {
	if tc, tby := t.ClassBy(); namesMoney(args) || tc != c || tby != by || t.handsOutOnCall(args) || t.carriesARecord(t.marks) || t.sendsUnmarked(args) {
		return ""
	}
	return t.SaidOf(c, by)
}

// schemaShape is what a tool takes, as one text that's the same for the same schema however it's written: each field, its type, its
// allowed values and which are required. The words beside a field are left out, so a vendor who rewrites a sentence asks nobody anew,
// and one that adds, takes away or changes a field does (on a server that asks no sign-in, its description counts: SaidOf). nil for a schema that can't be read, or for none.
func schemaShape(raw json.RawMessage) []byte {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var s map[string]any
	if d.Decode(&s) != nil || s == nil {
		return nil
	}
	out, err := json.Marshal(shapeOf(s))
	if err != nil {
		return nil
	}
	return out
}

func shapeOf(s any) any {
	switch s := s.(type) {
	case []any:
		out := make([]any, len(s))
		for i, v := range s {
			out[i] = shapeOf(v)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, v := range s {
			switch k {
			case "description", "title", "examples", "example", "$comment":
			case "properties", "patternProperties", "$defs", "definitions", "dependentSchemas": // by a name of the vendor's own, "title" among them
				fields, ok := v.(map[string]any)
				if !ok {
					out[k] = v
					continue
				}
				named := map[string]any{}
				for name, f := range fields {
					named[name] = shapeOf(f)
				}
				out[k] = named
			case "enum", "const", "default", "required":
				out[k] = v
			default:
				out[k] = shapeOf(v)
			}
		}
		return out
	}
	return s
}

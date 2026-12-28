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
func (t Tool) SaidOf(c Class, by string) string {
	if c != ClassIrreversible || by != ClassByUnproved && by != ClassByUnknown || t.known() || t.ReadOnly || t.Money || t.AmountArg != "" ||
		t.HandOver || t.accessNamed() || t.answerHandsOut() || t.reachesUnbound() {
		return ""
	}
	shape := schemaShape(t.InputSchema)
	if shape == nil {
		return ""
	}
	sum := sha256.New()
	for _, part := range [][]byte{[]byte(t.App), []byte(t.classedName()), shape} {
		sum.Write(part)
		sum.Write([]byte{0})
	}
	return "sha256:" + hex.EncodeToString(sum.Sum(nil))
}

// callSaidOf is SaidOf for one call, "" too where the call itself carries a sum of money: what it carries decides, and not what was
// said of the tool.
func (t Tool) callSaidOf(c Class, by string, args map[string]any) string {
	if namesMoney(args) {
		return ""
	}
	return t.SaidOf(c, by)
}

// schemaShape is what a tool takes, as one text that's the same for the same schema however it's written: each field, its type, its
// allowed values and which are required. The words beside a field are left out, so a vendor who rewrites a sentence asks nobody anew,
// and one that adds, takes away or changes a field does. nil for a schema that can't be read, or for none.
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

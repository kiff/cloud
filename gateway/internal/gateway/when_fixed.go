package gateway

import (
	"encoding/json"
	"slices"
	"strings"
)

// A tool is classed by the worst its arguments can do. Some do less once one argument is held at one value: rows put
// after a table can write over what's below it, unless the vendor is told to insert them. Its reviewed row says so
// (when_fixed), and KIFF then sends that value on every call and lets no call set another, so the tool is classed by
// what it can still do.
type whenFixed struct {
	Fixed map[string]any `json:"fixed"`
	Class Class          `json:"class"`
	Does  string         `json:"does"`
	Why   string         `json:"why"`
}

// fault is what's wrong with f on a row of class c, or "". Only plain text is fixed, so what the vendor gets is what
// the review read, and the class only goes to a write that the review found plain.
func (f whenFixed) fault(c Class) string {
	switch {
	case c != ClassDelete && c != ClassIrreversible:
		return "(only a delete or an irreversible row does less)"
	case f.Class != ClassWrite || f.Does != "plain":
		return "(it must leave a plain write)"
	case len(f.Fixed) == 0 || strings.TrimSpace(f.Why) == "":
		return "(it needs what's fixed, and why)"
	}
	for k, v := range f.Fixed {
		if s, ok := v.(string); !ok || s == "" || k == "" || k != strings.TrimSpace(k) {
			return "(it fixes plain text)"
		}
	}
	return ""
}

// rowWhenFixed ends the name of a tool's second row, the one with its arguments fixed. No vendor's name holds a space.
const rowWhenFixed = " when fixed"

// fixing are the arguments a row's when_fixed fixes, by app and tool.
var fixing = map[string]map[string]any{}

// rowName is the name t's reviewed row is under: where its calls go (calledName), its name at the vendor, or that of its row with arguments fixed. That
// one only where KIFF can fix them and know that the vendor gets them: the connection says that it fixes each at that value
// itself, or the tool's own schema lists it there, its relay says that what's sent is what the vendor gets (VendorArgs), and
// nothing the relay sets and no mark of the vendor's speaks against the row. What else the connection fixes, one sheet say, only
// takes a choice from a call that the row was read with, so it changes nothing, unless it's one of the row's own by another
// spelling, which a vendor may read either way. So a tool that its person's connection holds to less is never classed as doing
// more than one left open.
func (t Tool) rowName() string {
	if at := t.calledName(); at != "" {
		return at
	}
	name := t.classedName()
	if !t.VendorArgs || t.DestructiveHint || t.Money || t.HandOver || len(t.VendorPins) > 0 {
		return name
	}
	var told map[string]any
	if len(t.FixedArgs) > 0 && json.Unmarshal(t.FixedArgs, &told) != nil {
		return name
	}
	tablesOnce.Do(loadTables)
	fixed := fixing[strings.ToLower(t.App)+" "+name]
	if tablesErr != nil || len(fixed) == 0 {
		return name
	}
	for k := range told {
		if strings.Contains(k, ".") {
			return name // a place inside another argument isn't compared with the row's own
		}
		for own := range fixed {
			if k != own && spelled.Replace(argName(k)) == spelled.Replace(argName(own)) {
				return name
			}
		}
	}
	for k, v := range fixed {
		if at, ok := told[k]; ok && at != v || !ok && !slices.Contains(listedValues(t.InputSchema, k), v.(string)) {
			return name
		}
	}
	return name + rowWhenFixed
}

// spelled takes out what one name is written with and another isn't: insert_data_option is insertDataOption.
var spelled = strings.NewReplacer("_", "", "-", "")

// listedValues are the values an input schema lists for one text argument at its top level, or none.
func listedValues(schema json.RawMessage, name string) []string {
	var s struct {
		Properties map[string]struct {
			Type string `json:"type"`
			Enum []any  `json:"enum"`
		} `json:"properties"`
	}
	if json.Unmarshal(schema, &s) != nil || s.Properties[name].Type != "string" {
		return nil
	}
	var out []string
	for _, v := range s.Properties[name].Enum {
		if v, ok := v.(string); ok {
			out = append(out, v)
		}
	}
	return out
}

package handlers

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"gopkg.in/yaml.v3"

	"github.com/kiff/cloud/api/internal/templates"
)

// StandardDomains are the catalogue's domains Coach offers at Setup, in the
// owner's order: refunds, invoices and the support desk. Coach's setup key
// saves a draft of these and no other; a person may draft any template.
var StandardDomains = []string{"card-refund", "invoices", "support-desk"}

// templateDraft is the YAML a draft saved by its slug holds: the catalogue's
// own bytes for ?template=<slug>, and nothing from the call. The request
// carries that one query parameter, once, and no body; anything else is
// refused, never ignored. setupKey limits the slug to StandardDomains; any
// other slug, or one the catalogue doesn't hold, is 404.
func templateDraft(w http.ResponseWriter, r *http.Request, setupKey bool) ([]byte, bool) {
	q := r.URL.Query()
	if len(q) != 1 || len(q["template"]) != 1 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "a template draft takes ?template=<slug> once, and no other parameter"})
		return nil, false
	}
	var one [1]byte
	if n, _ := io.ReadFull(r.Body, one[:]); n > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "a template draft takes no body: KIFF writes it from its catalogue"})
		return nil, false
	}
	slug := q.Get("template")
	if slug != strings.ToLower(strings.TrimSpace(slug)) || slug == "" || setupKey && !slices.Contains(StandardDomains, slug) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "template not found"})
		return nil, false
	}
	tmpl, err := templates.Get(slug)
	if err != nil {
		if errors.Is(err, templates.ErrTemplateNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "template not found"})
			return nil, false
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "template lookup failed"})
		return nil, false
	}
	return slices.Clone(tmpl.YAML), true
}

// AccountUnit is the unit and scale of one connected money tool's amounts
// (gateway.tools' amount_unit and amount_scale).
type AccountUnit struct {
	Unit  string
	Scale int
}

// AccountUnits reads the account's connected money tools: one entry per tool
// that carries an amount (amount_arg).
type AccountUnits func(ctx context.Context, tenantID string) ([]AccountUnit, error)

// PostgresAccountUnits reads AccountUnits from gateway.tools.
func PostgresAccountUnits(pool *pgxpool.Pool) AccountUnits {
	return func(ctx context.Context, tenantID string) ([]AccountUnit, error) {
		rows, err := pool.Query(ctx, `SELECT amount_unit, amount_scale FROM gateway.tools WHERE tenant_id = $1 AND amount_arg <> ''`, tenantID)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []AccountUnit
		for rows.Next() {
			var u AccountUnit
			if err := rows.Scan(&u.Unit, &u.Scale); err != nil {
				return nil, err
			}
			out = append(out, u)
		}
		return out, rows.Err()
	}
}

// WithDraftAccountUnits wires where a template draft's unit comes from.
func WithDraftAccountUnits(f AccountUnits) DraftOption {
	return func(h *DraftHandler) { h.units = f }
}

// unitUnknown is why a template draft whose amounts need a currency isn't
// saved: the account's connected money tools don't name exactly one currency
// counted in cents. reason says which, for Coach's sentence: none (no money
// tool connected), several (more than one currency) or unnamed (a tool with
// no unit, or one not counted in cents).
type unitUnknown struct{ reason string }

func (u unitUnknown) Error() string { return "account_unit_unknown: " + u.reason }

// The account_unit_unknown reasons.
const (
	unitNone    = "none"
	unitSeveral = "several"
	unitUnnamed = "unnamed"
)

// templateCents is the scale the standard domains' amounts are counted in:
// their amount parameters are cents.
const templateCents = 2

// withAccountUnit writes the account's one currency onto every amount
// parameter of a template's YAML (an int parameter named amount_*), so the
// draft the person signs names it. Only from the account's connected money
// tools, and only when they all share one unit counted in cents: none, an
// empty unit, two units, or another scale is errAccountUnitUnknown, and
// nothing is guessed. A template with no amount is returned as it is.
func withAccountUnit(ctx context.Context, units AccountUnits, tenantID string, yml []byte) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(yml, &doc); err != nil {
		return nil, err
	}
	var amounts []*yaml.Node
	for _, action := range seqOf(mapValue(docRoot(&doc), "actions")) {
		for _, p := range seqOf(mapValue(action, "parameters")) {
			name, typ := mapValue(p, "name"), mapValue(p, "type")
			if name != nil && typ != nil && strings.HasPrefix(name.Value, "amount_") && typ.Value == "int" {
				amounts = append(amounts, p)
			}
		}
	}
	if len(amounts) == 0 {
		return yml, nil
	}
	if units == nil {
		return nil, unitUnknown{unitNone}
	}
	read, err := units(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if len(read) == 0 {
		return nil, unitUnknown{unitNone}
	}
	one := read[0]
	for _, u := range read {
		if u.Unit == "" {
			return nil, unitUnknown{unitUnnamed}
		}
	}
	for _, u := range read {
		if u.Unit != one.Unit {
			return nil, unitUnknown{unitSeveral}
		}
	}
	for _, u := range read {
		if u.Scale != templateCents {
			return nil, unitUnknown{unitUnnamed}
		}
	}
	for _, p := range amounts {
		setMapValue(p, "unit", one.Unit)
		setMapValue(p, "scale", strconv.Itoa(one.Scale))
	}
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func docRoot(doc *yaml.Node) *yaml.Node {
	if doc.Kind == yaml.DocumentNode && len(doc.Content) == 1 {
		return doc.Content[0]
	}
	return doc
}

// mapValue is the value under key in mapping m, or nil.
func mapValue(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// seqOf is sequence s's items, or none.
func seqOf(s *yaml.Node) []*yaml.Node {
	if s == nil || s.Kind != yaml.SequenceNode {
		return nil
	}
	return s.Content
}

// setMapValue sets key to the plain scalar value in mapping m, replacing it
// where m has it.
func setMapValue(m *yaml.Node, key, value string) {
	if v := mapValue(m, key); v != nil {
		v.Kind, v.Tag, v.Value, v.Style, v.Content = yaml.ScalarNode, "", value, 0, nil
		return
	}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, &yaml.Node{Kind: yaml.ScalarNode, Value: value})
}

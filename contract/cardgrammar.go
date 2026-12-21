package contract

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
)

// What a Card may say: its quantity forms, the windows a total resets over,
// what a total measures, KIFF's own guard, and every bound a Card is held to.
// It is KIFF's, reviewed like coach.json: mandate reads its bounds from it,
// so a change to this file is a change to what KIFF accepts, made only by a
// pull request with the Security read. It carries ids and numbers only; what
// each is called in a person's language stays in KIFF's Card words.
//
//go:embed cardgrammar.json
var cardGrammarJSON []byte

// GrammarQuantity is one quantity form: count, or sum(<parameter>).
type GrammarQuantity struct {
	ID string `json:"id"`
	// Parameter: the form names a declared numeric parameter, sum(<it>).
	Parameter *bool `json:"parameter"`
	// PerAction: the form may cap one call (per_action_max), not only a total.
	PerAction *bool `json:"per_action"`
}

// GrammarWindow is one window a total resets over.
type GrammarWindow struct {
	ID string `json:"id"`
	// Resets is midnight_local (the Card's location), rolling, or never.
	Resets string `json:"resets"`
	// Minutes is the window's length; absent only for one that never resets.
	Minutes *int64 `json:"minutes,omitempty"`
}

// GrammarMeasure is what a total measures, and the quantity it is the default for.
type GrammarMeasure struct {
	ID         string `json:"id"`
	DefaultFor string `json:"default_for"`
}

// GrammarOnExceed is what a Card does with a call past one of its totals:
// held for the owner to answer, or refused.
type GrammarOnExceed struct {
	ID           string `json:"id"`
	HeldForOwner *bool  `json:"held_for_owner"`
}

// GrammarGuard is KIFF's own safety ceiling: its one figure, exactly.
type GrammarGuard struct {
	Quantity   string `json:"quantity"`
	Limit      *int64 `json:"limit"`
	Window     string `json:"window"`
	Measure    string `json:"measure"`
	PerCardMax *int   `json:"per_card_max"`
}

// GrammarBounds is every bound a Card is held to.
type GrammarBounds struct {
	GrantsMin       *int   `json:"grants_min"`
	TotalsMin       *int   `json:"totals_min"`
	PerActionMaxMin *int64 `json:"per_action_max_min"`
	// ZeroCountAsksEveryCallOn: a count of 0 holds every call for the owner
	// on a Card whose on_exceed is this one; under any other, a count of 0
	// refuses every call.
	ZeroCountAsksEveryCallOn string `json:"zero_count_asks_every_call_on"`
	HoldExpiryMinSeconds     *int64 `json:"hold_expiry_min_seconds"`
	HoldExpiryMaxSeconds     *int64 `json:"hold_expiry_max_seconds"`
	// HoldExpiryDefaultSeconds: how long a held call waits for its owner on a
	// Card that names no hold_expiry, so a reader says the wait KIFF applies.
	HoldExpiryDefaultSeconds *int64 `json:"hold_expiry_default_seconds"`
	// TitleMaxCharacters counts characters (Unicode code points).
	TitleMaxCharacters *int `json:"title_max_characters"`
	HoldersMax         *int `json:"holders_max"`
	ResourceValuesMax  *int `json:"resource_values_max"`
	// ResourceValueMaxBytes counts a value's UTF-8 bytes, not its characters.
	ResourceValueMaxBytes *int `json:"resource_value_max_bytes"`
	OpensMax              *int `json:"opens_max"`
	// OpeningValueMaxBytes counts an opening's argument and value in UTF-8 bytes.
	OpeningValueMaxBytes *int `json:"opening_value_max_bytes"`
}

// Grammar is the whole file.
type Grammar struct {
	Quantities []GrammarQuantity `json:"quantities"`
	Windows    []GrammarWindow   `json:"windows"`
	Measures   []GrammarMeasure  `json:"measures"`
	OnExceed   []GrammarOnExceed `json:"on_exceed"`
	Guard      *GrammarGuard     `json:"guard"`
	Bounds     *GrammarBounds    `json:"bounds"`
}

var cardGrammar = func() Grammar {
	g, err := parseGrammar(cardGrammarJSON)
	if err != nil {
		panic("contract: cardgrammar.json: " + err.Error())
	}
	return g
}()

// CardGrammar is KIFF's Card grammar, checked at startup.
func CardGrammar() Grammar { return cardGrammar }

// CardGrammarJSON is the file's exact bytes, as KIFF serves them.
func CardGrammarJSON() []byte { return bytes.Clone(cardGrammarJSON) }

// parseGrammar fails closed: an unknown, repeated or missing key, a bound
// that isn't positive, or a window, quantity or measure out of shape stops
// it, so the grammar never falls back to a zero.
func parseGrammar(b []byte) (Grammar, error) {
	if err := noRepeatedKeys(b); err != nil {
		return Grammar{}, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var g Grammar
	if err := dec.Decode(&g); err != nil {
		return Grammar{}, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return Grammar{}, errors.New("trailing data")
	}
	return g, g.check()
}

func (g Grammar) check() error {
	if len(g.Quantities) == 0 || len(g.Windows) == 0 || len(g.Measures) == 0 || len(g.OnExceed) == 0 || g.Guard == nil || g.Bounds == nil {
		return errors.New("quantities, windows, measures, on_exceed, guard and bounds are each required")
	}
	ids := map[string]bool{}
	unique := func(kind, id string) error {
		if id == "" {
			return fmt.Errorf("a %s has no id", kind)
		}
		if ids[kind+"/"+id] {
			return fmt.Errorf("%s %q is listed twice", kind, id)
		}
		ids[kind+"/"+id] = true
		return nil
	}
	for _, q := range g.Quantities {
		if err := unique("quantity", q.ID); err != nil {
			return err
		}
		if q.Parameter == nil || q.PerAction == nil {
			return fmt.Errorf("quantity %q needs parameter and per_action", q.ID)
		}
	}
	for _, w := range g.Windows {
		if err := unique("window", w.ID); err != nil {
			return err
		}
		switch w.Resets {
		case "midnight_local", "rolling":
			if w.Minutes == nil || *w.Minutes <= 0 {
				return fmt.Errorf("window %q needs its length in minutes", w.ID)
			}
		case "never":
			if w.Minutes != nil {
				return fmt.Errorf("window %q never resets, so it has no length", w.ID)
			}
		default:
			return fmt.Errorf("window %q resets %q: only midnight_local, rolling or never", w.ID, w.Resets)
		}
	}
	for _, m := range g.Measures {
		if err := unique("measure", m.ID); err != nil {
			return err
		}
		if !slices.ContainsFunc(g.Quantities, func(q GrammarQuantity) bool { return q.ID == m.DefaultFor }) {
			return fmt.Errorf("measure %q is the default for %q, which isn't a quantity", m.ID, m.DefaultFor)
		}
	}
	for _, o := range g.OnExceed {
		if err := unique("on_exceed", o.ID); err != nil {
			return err
		}
		if o.HeldForOwner == nil {
			return fmt.Errorf("on_exceed %q needs held_for_owner", o.ID)
		}
	}
	gd := g.Guard
	if !ids["quantity/"+gd.Quantity] || !ids["window/"+gd.Window] || !ids["measure/"+gd.Measure] {
		return errors.New("the guard names a quantity, window or measure the grammar doesn't list")
	}
	if gd.Limit == nil || *gd.Limit <= 0 || gd.PerCardMax == nil || *gd.PerCardMax <= 0 {
		return errors.New("the guard needs a positive limit and per_card_max")
	}
	b := g.Bounds
	if !ids["on_exceed/"+b.ZeroCountAsksEveryCallOn] {
		return errors.New("bounds: zero_count_asks_every_call_on must name an on_exceed")
	}
	for name, v := range map[string]*int64{"per_action_max_min": b.PerActionMaxMin, "hold_expiry_min_seconds": b.HoldExpiryMinSeconds, "hold_expiry_max_seconds": b.HoldExpiryMaxSeconds, "hold_expiry_default_seconds": b.HoldExpiryDefaultSeconds} {
		if v == nil || *v <= 0 {
			return fmt.Errorf("bounds: %s must be a positive number", name)
		}
	}
	for name, v := range map[string]*int{"grants_min": b.GrantsMin, "totals_min": b.TotalsMin, "title_max_characters": b.TitleMaxCharacters, "holders_max": b.HoldersMax,
		"resource_values_max": b.ResourceValuesMax, "resource_value_max_bytes": b.ResourceValueMaxBytes, "opens_max": b.OpensMax, "opening_value_max_bytes": b.OpeningValueMaxBytes} {
		if v == nil || *v <= 0 {
			return fmt.Errorf("bounds: %s must be a positive number", name)
		}
	}
	if *b.HoldExpiryMinSeconds > *b.HoldExpiryMaxSeconds {
		return errors.New("bounds: hold_expiry_min_seconds is above the max")
	}
	if *b.HoldExpiryDefaultSeconds < *b.HoldExpiryMinSeconds || *b.HoldExpiryDefaultSeconds > *b.HoldExpiryMaxSeconds {
		return errors.New("bounds: hold_expiry_default_seconds is outside min and max")
	}
	return nil
}

// noRepeatedKeys refuses an object that names a key twice, which
// encoding/json would otherwise take as its last value.
func noRepeatedKeys(b []byte) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	var walk func() error
	walk = func() error {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		switch t {
		case json.Delim('{'):
			seen := map[string]bool{}
			for dec.More() {
				k, err := dec.Token()
				if err != nil {
					return err
				}
				key, _ := k.(string)
				if seen[key] {
					return fmt.Errorf("key %q is repeated", key)
				}
				seen[key] = true
				if err := walk(); err != nil {
					return err
				}
			}
			_, err = dec.Token()
			return err
		case json.Delim('['):
			for dec.More() {
				if err := walk(); err != nil {
					return err
				}
			}
			_, err = dec.Token()
			return err
		}
		return nil
	}
	return walk()
}

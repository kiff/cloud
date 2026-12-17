package domainwords

import (
	"errors"
	"testing"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/executors"
	"github.com/kiff/cloud/api/internal/words"
)

// customYAML is a taf's own domain, named in English by whoever drafted it.
const customYAML = `
domain: plant-watering
entity: Plant
events: [SPROUTED, WATERED]
states: [THIRSTY, WATERED]
transitions:
  - on: SPROUTED
    from: ""
    to: THIRSTY
  - on: WATERED
    from: THIRSTY
    to: WATERED
actions:
  - name: WATER_PLANT
    allowed_states: [THIRSTY]
    risk: low
    approval: required
    executor: cafe.start_shift
permissions:
  roles:
    gardener: [plants.water]
names:
  en:
    template: plant watering
    lead: A plant goes
    the: the plant
    states: {"": "new", THIRSTY: thirsty, WATERED: watered}
    actions: {WATER_PLANT: Water a plant}
    params: {}
    roles: {gardener: Gardeners}
`

func custom(t *testing.T, y string) domain.Spec {
	t.Helper()
	parsed, err := domain.ParseAndBuild([]byte(y), executors.DefaultRegistry())
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Spec
}

// Invariant: a custom domain reads by the names its author wrote in the signed bytes, its first lines saying who wrote it and that its author, not KIFF, wrote its names, in the reader's language only
// Category: consent
// Attack: a custom domain reads as KIFF's own template, by identifiers, or by names in another language than the reader's; or its names aren't in the bytes signed
// Refused: lines in English with the author's line first and the author's names; none in a language the domain doesn't name, or one without the custom line; none with a name missing
func TestACustomDomainReadsByItsOwnNames(t *testing.T) {
	spec := custom(t, customYAML)
	for by, head := range map[PreparedBy][2]string{
		PreparedByCoach:    {"Coach wrote these rules. Nothing in them applies until you sign.", "Coach wrote the names in these rules, not KIFF. Make sure each one says what you mean."},
		PreparedByPerson:   {"You wrote these rules. Nothing in them applies until you sign.", "You wrote the names in these rules, not KIFF."},
		PreparedByObserved: {"An app using your account's key saved these rules. Nothing in them applies until you sign.", "An app using your account's key wrote the names in these rules, not KIFF. Make sure each one says what you mean."},
	} {
		got, err := Lines(spec, words.EN, Context{PreparedBy: by})
		if err != nil {
			t.Fatalf("%s: %v", by, err)
		}
		want := []string{head[0], head[1], "A plant goes: new → thirsty → watered", "Water a plant · only when the plant is thirsty · " + words.Of(words.EN).EachCallAsks, "Gardeners may: water a plant"}
		if len(got) != len(want) {
			t.Fatalf("%s:\n got %q\nwant %q", by, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s line %d:\n got %q\nwant %q", by, i, got[i], want[i])
			}
		}
	}
	// Not named in the reader's language: never English instead.
	if _, err := Lines(spec, words.FR, coach); !errors.Is(err, ErrUnworded) {
		t.Errorf("fr: %v, want unworded", err)
	}
	de := custom(t, customYAML+`  de:
    template: Pflanzen gießen
    lead: Eine Pflanze geht
    the: die Pflanze
    states: {"": neu, THIRSTY: durstig, WATERED: gegossen}
    actions: {WATER_PLANT: Eine Pflanze gießen}
    params: {}
    roles: {gardener: Gärtner}
`)
	// Named in German: read in German, by the German names, with German's own first lines.
	got, err := Lines(de, words.DE, coach)
	if err != nil || len(got) < 3 || got[2] != "Eine Pflanze geht: neu → durstig → gegossen" {
		t.Errorf("de: %q, %v", got, err)
	}
	ownDE, _ := words.DomainLinesOf(words.DE)
	if err == nil && (got[0] != ownDE["DomainPreparedByCoachOwn"] || got[1] != ownDE["DomainNamedByCoach"]) {
		t.Errorf("de first lines: %q", got[:2])
	}
	// Named only in German, read in English: never another language's names.
	deOnly := custom(t, customYAML)
	deOnly.Names = map[string]domain.NamesSpec{"de": de.Names["de"]}
	if _, err := Lines(deOnly, words.EN, coach); !errors.Is(err, ErrUnworded) {
		t.Errorf("en reading German names: %v, want unworded", err)
	}
	// A name missing: unworded, never the identifier.
	spec.Names = map[string]domain.NamesSpec{"en": spec.Names["en"]}
	n := spec.Names["en"]
	n.States = map[string]string{"": "new", "THIRSTY": "thirsty"}
	spec.Names["en"] = n
	if _, err := Lines(spec, words.EN, coach); !errors.Is(err, ErrUnworded) {
		t.Errorf("a state unnamed: %v, want unworded", err)
	}
}

// Invariant: a domain with no names block parses and reads exactly as before
// Category: truth
// Attack: the names block breaks the parse of every domain already saved, or a standard domain's own names shadow its reviewed ones
// Refused: the refunds template parses with no names and reads its reviewed lines
func TestAStandardDomainKeepsItsReviewedNames(t *testing.T) {
	spec := refunds(t)
	if len(spec.Names) != 0 {
		t.Fatalf("the template has names: %v", spec.Names)
	}
	spec.Names = map[string]domain.NamesSpec{"en": {Template: "MY REFUNDS", Lead: "x", The: "y"}}
	got, err := Lines(spec, words.EN, coach)
	if err != nil || got[0] != "Coach prepared these rules from KIFF's refunds rules. Nothing in them applies until you sign." {
		t.Errorf("a standard domain read by its own names: %q, %v", got, err)
	}
}

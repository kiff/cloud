package handlers

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
	"gopkg.in/yaml.v3"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/domainwords"
	"github.com/kiff/cloud/api/internal/templates"
	"github.com/kiff/cloud/api/internal/words"
)

// builtWalk is build-a-domain's walk, answered (design/coach-domain-skills.md,
// "The built draft"): the thing the job acts on, its states in order, the
// actions with the states each is allowed from and the one it leads to, the
// actions that ask the person first, and the person's own names. Nothing
// else: no slug, executor, role, amount, limit or window, so Coach's key
// can't set a rule the walk didn't ask the person.
type builtWalk struct {
	Thing   string                      `json:"thing"`
	States  []string                    `json:"states"`
	Actions []builtAction               `json:"actions"`
	Asks    []string                    `json:"asks"`
	Names   map[string]domain.NamesSpec `json:"names"`
}

type builtAction struct {
	Name string   `json:"name"`
	From []string `json:"from"`
	To   string   `json:"to"`
}

// builtIdent is a state's or an action's identifier, as the catalogue
// writes them: the person reads their names, never these.
var builtIdent = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,39}$`)

// The walk's bounds: a job's states and actions, not a catalogue's.
const (
	builtMaxStates  = 12
	builtMaxActions = 20
	builtMaxBytes   = 64 << 10
)

// builtExecutor is the executor every built action names: the one the
// catalogue's standard domains use for a tafs action, run as a tool under a
// Card. A built domain names no other.
const builtExecutor = "cloud.proxy"

// readWalk decodes the walk strictly: one JSON object of the walk's fields
// alone, every identifier the catalogue's shape, every action from and to a
// state the walk has, every ask an action it has. Anything else is 400 and
// nothing is saved.
func readWalk(w http.ResponseWriter, r *http.Request) (builtWalk, bool) {
	var walk builtWalk
	refuse := func(msg string) (builtWalk, bool) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "built_walk_invalid", "message": msg})
		return builtWalk{}, false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, builtMaxBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&walk); err != nil {
		return refuse("the body is the walk's answers as one JSON object (thing, states, actions, asks, names) and nothing else: " + err.Error())
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return refuse("the body is one JSON object")
	}
	if !strings.ContainsFunc(walk.Thing, unicode.IsLetter) || utf8.RuneCountInString(walk.Thing) > 60 {
		return refuse("thing names the record the job acts on, in letters (any language), up to 60 characters")
	}
	if len(walk.States) == 0 || len(walk.States) > builtMaxStates {
		return refuse(fmt.Sprintf("states lists the thing's states in order, 1 to %d", builtMaxStates))
	}
	for i, s := range walk.States {
		if !builtIdent.MatchString(s) || slices.Contains(walk.States[:i], s) {
			return refuse("each state is an identifier in capitals (REQUESTED), once: " + s)
		}
	}
	if len(walk.Actions) == 0 || len(walk.Actions) > builtMaxActions {
		return refuse(fmt.Sprintf("actions lists what the taf may do, 1 to %d", builtMaxActions))
	}
	for i, a := range walk.Actions {
		if !builtIdent.MatchString(a.Name) || slices.ContainsFunc(walk.Actions[:i], func(b builtAction) bool { return b.Name == a.Name }) {
			return refuse("each action is an identifier in capitals (CONFIRM_BOOKING), once: " + a.Name)
		}
		if len(a.From) == 0 {
			return refuse("each action names the states it's allowed from: " + a.Name)
		}
		for _, s := range a.From {
			if !slices.Contains(walk.States, s) {
				return refuse("an action is allowed only from the walk's states: " + a.Name + " from " + s)
			}
		}
		if a.To != "" && !slices.Contains(walk.States, a.To) {
			return refuse("an action leads only to one of the walk's states: " + a.Name + " to " + a.To)
		}
	}
	for _, ask := range walk.Asks {
		if !slices.ContainsFunc(walk.Actions, func(a builtAction) bool { return a.Name == ask }) {
			return refuse("asks names only the walk's actions: " + ask)
		}
	}
	if len(walk.Names) == 0 {
		return refuse("names holds the person's own words in their language")
	}
	return walk, true
}

// builtSlug is the built domain's slug, from its thing, and never one that
// would land on another domain: a domain's id is its slug, so a slug that is
// gateway, the default's id, one of the catalogue's (read by KIFF's reviewed
// names; a built draft is Coach's) or a domain the account has in force would
// overwrite or silently revise that domain when signed. Such a slug takes
// -own, then -own-2 and on, until it's free.
//
// The thing is in the person's language: its accents are folded
// ("Réservation" is reservation), and a thing with no Latin letters at all
// ("予約", or "予約 2", whose slug would be 2) gets KIFF's own slug, built-
// and a digest of the thing, since the person reads the domain by its
// names, never its slug.
func builtSlug(thing string, inForce []string) string {
	folded, _, _ := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn))), thing)
	base := domain.Slugify(folded)
	if !strings.ContainsFunc(base, unicode.IsLetter) {
		sum := sha256.Sum256([]byte(strings.TrimSpace(thing)))
		base = "built-" + hex.EncodeToString(sum[:4])
	}
	taken := func(s string) bool {
		_, err := templates.Get(s)
		return err == nil || s == "gateway" || s == domain.DefaultDomainID || slices.Contains(inForce, s)
	}
	slug := base
	for n := 1; taken(slug); n++ {
		slug = base + "-own"
		if n > 1 {
			slug += fmt.Sprintf("-%d", n)
		}
	}
	return slug
}

// builtYAML writes the domain from the walk with KIFF's own grammar: the
// thing's entity, a created event into the first state, one event per action
// that leads somewhere, each action allowed from its states and run by
// builtExecutor, approval required exactly on the asked actions, and two
// roles: the taf's agent may propose every action, and the person approves
// the asked ones.
func builtYAML(walk builtWalk, inForce []string) ([]byte, error) {
	slug := builtSlug(walk.Thing, inForce)
	entity := ""
	for _, part := range strings.Split(slug, "-") {
		if part != "" {
			entity += strings.ToUpper(part[:1]) + part[1:]
		}
	}
	upper := strings.ToUpper(strings.ReplaceAll(slug, "-", "_"))
	type transition struct {
		On   string `yaml:"on"`
		From string `yaml:"from"`
		To   string `yaml:"to"`
	}
	type action struct {
		Name                string   `yaml:"name"`
		AllowedStates       []string `yaml:"allowed_states,flow"`
		RequiredPermissions []string `yaml:"required_permissions,flow"`
		Risk                string   `yaml:"risk"`
		Approval            string   `yaml:"approval"`
		Executor            string   `yaml:"executor"`
	}
	type out struct {
		Domain      string                         `yaml:"domain"`
		Entity      string                         `yaml:"entity"`
		Events      []string                       `yaml:"events"`
		States      []string                       `yaml:"states"`
		Transitions []transition                   `yaml:"transitions"`
		Actions     []action                       `yaml:"actions"`
		Permissions map[string]map[string][]string `yaml:"permissions"`
		Names       map[string]domain.NamesSpec    `yaml:"names"`
	}
	created := upper + "_CREATED"
	d := out{Domain: slug, Entity: entity, Events: []string{created}, States: walk.States,
		Transitions: []transition{{On: created, From: "", To: walk.States[0]}}, Names: walk.Names}
	var agent, person []string
	approve := slug + domain.ReviewerPermissionSuffix
	for _, a := range walk.Actions {
		perm := slug + "." + strings.ToLower(a.Name)
		agent, person = append(agent, perm), append(person, perm)
		act := action{Name: a.Name, AllowedStates: a.From, RequiredPermissions: []string{perm}, Risk: "low", Approval: "never", Executor: builtExecutor}
		if slices.Contains(walk.Asks, a.Name) {
			act.RequiredPermissions = append(act.RequiredPermissions, approve)
			act.Risk, act.Approval = "high", "required"
		}
		d.Actions = append(d.Actions, act)
		if a.To == "" {
			continue
		}
		event := a.Name + "_DONE"
		d.Events = append(d.Events, event)
		for _, from := range a.From {
			if from != a.To {
				d.Transitions = append(d.Transitions, transition{On: event, From: from, To: a.To})
			}
		}
	}
	if len(walk.Asks) > 0 {
		person = append(person, approve)
	}
	d.Permissions = map[string]map[string][]string{"roles": {"agent": agent, "person": person}}
	var b bytes.Buffer
	b.WriteString("# Built by KIFF from build-a-domain's walk: the person's answers, KIFF's grammar.\n")
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(d); err != nil {
		return nil, err
	}
	return b.Bytes(), enc.Close()
}

// putBuilt saves a draft KIFF writes from build-a-domain's walk
// (PUT /v1/me/domain/draft/built): Coach's key sends the person's answers,
// never YAML, and the draft is saved, read back and answered exactly as
// PUT /v1/me/domain/draft answers it. Only the person activates it.
func (h *DraftHandler) putBuilt(w http.ResponseWriter, r *http.Request) {
	id, ok := h.requireIdentity(w, r)
	if !ok {
		return
	}
	if len(r.URL.Query()) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "built_walk_invalid", "message": "a built draft takes its walk as the body, and no parameter"})
		return
	}
	walk, ok := readWalk(w, r)
	if !ok {
		return
	}
	existing, err := h.source.List(r.Context(), id.Tenant)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the account's domains couldn't be read, so no slug is safe to pick; try again"})
		return
	}
	inForce := make([]string, 0, len(existing))
	for _, d := range existing {
		inForce = append(inForce, d.DomainID)
	}
	yamlBytes, err := builtYAML(walk, inForce)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the built draft couldn't be written"})
		return
	}
	if msg, ok := h.builtWorded(yamlBytes, walk); !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "built_walk_invalid", "message": msg})
		return
	}
	h.saveDraft(w, r, id, yamlBytes)
}

// builtWorded says whether KIFF can word the built domain in each language
// its names are given in, as the person's draft will read it: every state,
// every action and the thing named, in words safeNames takes. A domain KIFF
// can't word is never saved, so no draft reads "unworded"; the message says
// which language and what's missing, for Coach to ask the person again.
func (h *DraftHandler) builtWorded(yamlBytes []byte, walk builtWalk) (string, bool) {
	parsed, err := domain.ParseAndBuild(yamlBytes, h.registry)
	if err != nil {
		return "the walk doesn't make a domain KIFF can read: " + err.Error(), false
	}
	for _, lang := range slices.Sorted(maps.Keys(walk.Names)) {
		if _, err := domainwords.Lines(parsed.Spec, words.Lang(lang), domainwords.Context{PreparedBy: domainwords.PreparedByCoach}); err != nil {
			return "names." + lang + " can't word this domain: " + err.Error() + "; name the thing, every state and every action in the person's words", false
		}
	}
	return "", true
}

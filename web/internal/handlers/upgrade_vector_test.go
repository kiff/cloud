package handlers_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// buyVector is tafs's shared buy vector (vectors/offering-buy.json, copied
// here byte for byte as testdata/offering/offering-buy.json): what a plan
// screen draws for each item of KIFF's offering, and what a tap buys.
type buyVector struct {
	Cases []struct {
		Name     string         `json:"name"`
		Contract string         `json:"contract"`
		Set      map[string]any `json:"set"`
		Remove   []string       `json:"remove"`
		Tap      string         `json:"tap"`
		Expect   struct {
			Draw map[string]string `json:"draw"`
			Tap  struct {
				Do      string `json:"do"`
				Product string `json:"product"`
				Why     string `json:"why"`
			} `json:"tap"`
		} `json:"expect"`
	} `json:"cases"`
}

// TestUpgradeBuyVector runs the vector's kiff.dev cases against /upgrade as
// the server mounts it: each case's answer is what KIFF's offering answers,
// the page draws a Buy only where the case says choose, and posting the
// tapped item opens a checkout only where the case says purchase, for that
// item. The App Store's and Google Play's cases are the apps'.
func TestUpgradeBuyVector(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "offering", "offering-buy.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v buyVector
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	ran := 0
	for _, c := range v.Cases {
		// Only the offering files the web reads are copied here; the stores'
		// cases start from files the apps read. The count below makes sure
		// none of the web's is missed.
		raw, err := os.ReadFile(filepath.Join("testdata", "offering", filepath.Base(c.Contract)))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		var contract struct{ Answer any }
		if err := json.Unmarshal(raw, &contract); err != nil {
			t.Fatal(err)
		}
		answer, _ := contract.Answer.(map[string]any)
		if answer["store"] != "web" {
			continue
		}
		ran++
		t.Run(c.Name, func(t *testing.T) {
			doc := any(answer)
			for p, val := range c.Set {
				doc = pointerSet(t, doc, p, val)
			}
			for _, p := range c.Remove {
				doc = pointerRemove(t, doc, p)
			}
			patched, _ := json.Marshal(doc)
			api := &upgradeAPI{answer: patched, caps: managerCaps}
			h, _, cookie := upgradeServer(t, api)
			rr := upgradeGet(h, "/upgrade", cookie)
			body := rr.Body.String()
			if rr.Code != http.StatusOK {
				t.Fatalf("%d: %s", rr.Code, body)
			}
			items, _ := doc.(map[string]any)["items"].([]any)
			products := map[string]string{}
			for _, it := range items {
				m := it.(map[string]any)
				id, _ := m["id"].(string)
				product, _ := m["product"].(string)
				products[product] = id
				want := c.Expect.Draw[id]
				if drawn := strings.Contains(body, buyFor(id)); drawn != (want == "choose") {
					t.Errorf("%s: Buy drawn %v, the vector says %q", id, drawn, want)
				}
				if m["kind"] == "plan" {
					card := planCard(t, body, id)
					if current := strings.Contains(card, `class="up-current"`); current != (want == "current") {
						t.Errorf("%s: drawn as the current plan %v, the vector says %q", id, current, want)
					}
					if drawn := strings.Contains(card, buyFor(id)); drawn != (want == "choose") {
						t.Errorf("%s: its card draws a Buy %v, the vector says %q", id, drawn, want)
					}
				}
			}

			rr = upgradePost(h, url.Values{"item": {c.Tap}}, "same-origin", cookie)
			got := api.asked()
			switch c.Expect.Tap.Do {
			case "purchase":
				id := products[c.Expect.Tap.Product]
				if len(got) != 1 || (got[0]["plan"] != id && got[0]["pack"] != id) || rr.Code != http.StatusSeeOther {
					t.Errorf("tap %s: %d, checkouts %v, the vector says a purchase of %s (%s)", c.Tap, rr.Code, got, c.Expect.Tap.Product, id)
				}
			case "nothing":
				if len(got) != 0 {
					t.Errorf("tap %s: checkouts %v, the vector says nothing (%s)", c.Tap, got, c.Expect.Tap.Why)
				}
			default:
				t.Errorf("the web has no %q", c.Expect.Tap.Do)
			}
		})
	}
	if ran != 12 {
		t.Fatalf("ran %d kiff.dev cases; the vector has 12", ran)
	}
}

// planCard is the page's card for plan id: from its section to the next.
func planCard(t *testing.T, body, id string) string {
	t.Helper()
	i := strings.Index(body, `id="plan-`+id+`"`)
	if i < 0 {
		t.Fatalf("no card for plan %s", id)
	}
	card := body[i:]
	if j := strings.Index(card[1:], "<section"); j >= 0 {
		card = card[:j+1]
	}
	return card
}

// pointerSet sets an RFC 6901 pointer on doc, creating its last key.
func pointerSet(t *testing.T, doc any, pointer string, val any) any {
	t.Helper()
	parent, key := pointerParent(t, doc, pointer)
	switch p := parent.(type) {
	case map[string]any:
		p[key] = val
	case []any:
		i, err := strconv.Atoi(key)
		if err != nil || i >= len(p) {
			t.Fatalf("no %s", pointer)
		}
		p[i] = val
	default:
		t.Fatalf("no %s", pointer)
	}
	return doc
}

// pointerRemove removes an RFC 6901 pointer from doc; it must be there.
func pointerRemove(t *testing.T, doc any, pointer string) any {
	t.Helper()
	tokens := pointerTokens(pointer)
	parent, key := pointerParent(t, doc, pointer)
	switch p := parent.(type) {
	case map[string]any:
		if _, ok := p[key]; !ok {
			t.Fatalf("no %s", pointer)
		}
		delete(p, key)
	case []any:
		i, err := strconv.Atoi(key)
		if err != nil || i >= len(p) {
			t.Fatalf("no %s", pointer)
		}
		shorter := append(append([]any(nil), p[:i]...), p[i+1:]...)
		if len(tokens) == 1 {
			return shorter
		}
		grand, gkey := pointerParent(t, doc, "/"+strings.Join(escapeTokens(tokens[:len(tokens)-1]), "/"))
		switch g := grand.(type) {
		case map[string]any:
			g[gkey] = shorter
		case []any:
			gi, _ := strconv.Atoi(gkey)
			g[gi] = shorter
		default:
			t.Fatalf("no %s", pointer)
		}
	default:
		t.Fatalf("no %s", pointer)
	}
	return doc
}

func pointerTokens(pointer string) []string {
	parts := strings.Split(pointer, "/")[1:]
	for i, p := range parts {
		parts[i] = strings.ReplaceAll(strings.ReplaceAll(p, "~1", "/"), "~0", "~")
	}
	return parts
}

func escapeTokens(tokens []string) []string {
	out := make([]string, len(tokens))
	for i, p := range tokens {
		out[i] = strings.ReplaceAll(strings.ReplaceAll(p, "~", "~0"), "/", "~1")
	}
	return out
}

// pointerParent walks to the container that holds pointer's last token.
func pointerParent(t *testing.T, doc any, pointer string) (any, string) {
	t.Helper()
	tokens := pointerTokens(pointer)
	at := doc
	for _, tok := range tokens[:len(tokens)-1] {
		switch p := at.(type) {
		case map[string]any:
			at = p[tok]
		case []any:
			i, err := strconv.Atoi(tok)
			if err != nil || i >= len(p) {
				t.Fatalf("no %s", pointer)
			}
			at = p[i]
		default:
			t.Fatalf("no %s", pointer)
		}
	}
	return at, tokens[len(tokens)-1]
}

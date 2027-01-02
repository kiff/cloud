package tooloutcome

import (
	"encoding/json"
	"testing"
)

// Invariant: a thing's name is read from the object whose own id it is, and where that leaves one name alone
// Category: honesty
// Attack: a page lends its title to the section it's in; a second name is picked over the first; or a list cut short names half of it
// Refused: the object's field called id decides which thing it is, and two names, none, or an answer that can't be read say so
func TestTheNameOfAThingIsItsOwn(t *testing.T) {
	const id = "0-797!sc488ab9a"
	answer := func(texts ...string) string {
		var content []map[string]string
		for _, s := range texts {
			content = append(content, map[string]string{"type": "text", "text": s})
		}
		b, err := json.Marshal(map[string]any{"content": content})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	section := `{"id":"` + id + `","displayName":"Meeting notes"}`
	for what, c := range map[string]struct {
		answer, name string
		held, cut    bool
	}{
		"in a list, among others":         {answer(`{"value":[{"id":"0-797!another","displayName":"Recipes"},` + section + `]}`), "Meeting notes", true, false},
		"in the answer's own form":        {`{"structuredContent":{"data":{"sections":[` + section + `]}}}`, "Meeting notes", true, false},
		"said twice alike":                {answer(section, section), "Meeting notes", true, false},
		"a long number":                   {answer(`{"id":9007199254740993,"title":"Invoice"}`), "", false, false},
		"a page in it, by its parent":     {answer(`{"id":"1-page","title":"Weekly to-dos","parentSection":{"id":"` + id + `"}}`), "", true, false},
		"a page in it, by a field":        {answer(`{"id":"1-page","title":"Weekly to-dos","parentSectionId":"` + id + `"}`), "", false, false},
		"a page with no id of its own":    {answer(`{"section_id":"` + id + `","title":"Weekly to-dos"}`), "", false, false},
		"two ids of its own":              {answer(`{"id":"` + id + `","ID":"1-page","title":"Weekly to-dos"}`), "", false, false},
		"its parent beside it":            {answer(`{"id":"` + id + `","parentNotebook":{"id":"0-797!work","displayName":"Work"}}`), "", true, false},
		"two names in two places":         {answer(section, `{"id":"`+id+`","displayName":"Weekly to-dos"}`), "", true, false},
		"two names in one":                {answer(`{"id":"` + id + `","name":"Meeting notes","title":"Weekly to-dos"}`), "", true, false},
		"its name under a field we don't": {answer(`{"id":"` + id + `","label":"Meeting notes"}`), "", true, false},
		"an empty name":                   {answer(`{"id":"` + id + `","name":"  "}`), "", true, false},
		"a sentence":                      {answer("Made section " + id + " (Meeting notes)"), "", false, false},
		"cut short":                       {answer(`{"value":[` + section + `,{"id":"0-79`), "", false, true},
		"not an answer":                   {`[`, "", false, true},
	} {
		for range 20 { // an object's fields come in no order
			docs, cut := answerDocs(c.answer)
			if name, held := nameIn(docs, id); name != c.name || held != c.held || len(cut) > 0 != c.cut {
				t.Errorf("%s: %q, held %v, cut %d; want %q, %v, %v", what, name, held, len(cut), c.name, c.held, c.cut)
				break
			}
		}
	}
	docs, _ := answerDocs(answer(`{"id":9007199254740993,"title":"Invoice"}`))
	if name, _ := nameIn(docs, "9007199254740993"); name != "Invoice" {
		t.Errorf("a long number keeps each digit: %q", name)
	}
}

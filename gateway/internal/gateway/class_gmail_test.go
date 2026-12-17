package gateway

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// classTableRows reads a reviewed table's rows with their stated effect.
func classTableRows(t *testing.T, file string) (string, []struct {
	Name  string `json:"name"`
	Class Class  `json:"class"`
	Does  string `json:"does"`
	Why   string `json:"why"`
}) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		App   string `json:"app"`
		Tools []struct {
			Name  string `json:"name"`
			Class Class  `json:"class"`
			Does  string `json:"does"`
			Why   string `json:"why"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	return table.App, table.Tools
}

// checkClassTable holds a reviewed table to its review: each row's class is
// the one its stated effect gives, with a reason, once; the plain writes are
// exactly those listed; and the rows per class are as counted. A row lowered
// to plain from any class fails here, whatever effect it states.
func checkClassTable(t *testing.T, file, app string, rows int, plain []string, counts map[Class]int) {
	t.Helper()
	got, tools := classTableRows(t, file)
	if got != app || len(tools) != rows {
		t.Fatalf("%s: app %q with %d tools, want %s with %d", file, got, len(tools), app, rows)
	}
	byEffect := map[string]Class{"read": ClassRead, "plain": ClassWrite, "outside": ClassIrreversible, "lets_in": ClassIrreversible, "held": ClassIrreversible, "takes_out": ClassDelete, "money": ClassMoney}
	seen := map[string]bool{}
	by := map[string]Class{}
	n := map[Class]int{}
	for _, tool := range tools {
		if seen[tool.Name] {
			t.Errorf("%s has two rows", tool.Name)
		}
		seen[tool.Name] = true
		by[tool.Name] = tool.Class
		n[tool.Class]++
		if want, ok := byEffect[tool.Does]; !ok || tool.Class != want || tool.Why == "" {
			t.Errorf("%s: class %s for %q, want %s with a reason", tool.Name, tool.Class, tool.Does, want)
		}
		if tool.Class == ClassWrite && !slices.Contains(plain, tool.Name) {
			t.Errorf("%s is a plain write in the file, and no review says so", tool.Name)
		}
	}
	for _, name := range plain {
		if by[name] != ClassWrite {
			t.Errorf("%s: %q, want write", name, by[name])
		}
	}
	for c, want := range counts {
		if n[c] != want {
			t.Errorf("%s rows: %d, want %d", c, n[c], want)
		}
	}
}

var gmailPlainWrites = []string{
	"GMAIL_CREATE_LABEL", "GMAIL_PATCH_LABEL", "GMAIL_STOP_WATCH", "GMAIL_UNTRASH_MESSAGE", "GMAIL_UNTRASH_THREAD",
	"GMAIL_UPDATE_LABEL", "GMAIL_UPDATE_LANGUAGE_SETTINGS",
}

func TestTheGmailTableKeepsItsReview(t *testing.T) {
	checkClassTable(t, "classes/gmail.json", "gmail", 59, gmailPlainWrites,
		map[Class]int{ClassRead: 21, ClassWrite: 7, ClassIrreversible: 18, ClassDelete: 13, ClassMoney: 0})
}

// One Gmail tool per class, served the way the managed route serves it.
func TestGmailTableClassesWhatEachCallDoes(t *testing.T) {
	for _, tc := range []struct {
		name string
		want Class
		why  string
	}{
		{"GMAIL_SEND_EMAIL", ClassIrreversible, "sends mail"},
		{"GMAIL_CREATE_FILTER", ClassIrreversible, "a filter can forward every later mail"},
		{"GMAIL_UPDATE_VACATION_SETTINGS", ClassIrreversible, "replies to everyone who writes"},
		{"GMAIL_UPDATE_SEND_AS", ClassIrreversible, "changes where replies go"},
		{"GMAIL_ADD_LABEL_TO_EMAIL", ClassDelete, "can add TRASH or remove INBOX"},
		{"GMAIL_UPDATE_POP_SETTINGS", ClassDelete, "can trash mail once fetched"},
		{"GMAIL_UPDATE_LABEL", ClassWrite, "renames a label"},
	} {
		tool := realTool{"gmail", tc.name, tc.why}.managed()
		if c, by := tool.ClassBy(); c != tc.want || by != "" {
			t.Errorf("%s (%s): %s by %q, want %s from the table", tc.name, tc.why, c, by, tc.want)
		}
	}
	// A draft's row waits for its full inputs: it asks until then.
	tool := realTool{"gmail", "GMAIL_CREATE_EMAIL_DRAFT", "no row"}.managed()
	if c, by := tool.ClassBy(); c != ClassIrreversible || by != ClassByUnproved {
		t.Errorf("GMAIL_CREATE_EMAIL_DRAFT: %s by %q, want irreversible by %q", c, by, ClassByUnproved)
	}
}

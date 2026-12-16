package main

import (
	"os"
	"strings"
	"testing"
)

// CI queues only each pull request's newest head: a push cancels the runs of the
// head it replaces. A push to main, the schedule and a run by hand are each a
// group of their own, so nothing cancels main's checks. The deploy keeps its own
// job-level group and never cancels.
func TestCICancelsOnlyAPullRequestsOlderHead(t *testing.T) {
	const pr = "github.event_name == 'pull_request'"
	for _, name := range []string{"boot", "check", "managed-apps", "secrets", "test"} {
		group, cancel := topConcurrency(t, "../../../.github/workflows/"+name+".yml")
		if cancel != "${{ "+pr+" }}" {
			t.Errorf("%s.yml: cancel-in-progress must be for a pull request's runs only, got %q", name, cancel)
		}
		if want := name + "-${{ " + pr + " && github.ref || github.run_id }}"; group != want {
			t.Errorf("%s.yml: the group must key a pull request's runs on its ref and every other run on its own run id: got %q, want %q", name, group, want)
		}
	}

	// The text check runs on edits too: an edit keeps the head, so it cancels nothing and is never cancelled. A
	// review's runs are one group per pull request, the newest cancelling any still waiting: the run that goes ahead
	// reads every review on the pull request, so no review's words go unchecked.
	const text = pr + " && github.event.action != 'edited'"
	const review = "github.event_name == 'pull_request_review'"
	group, cancel := topConcurrency(t, "../../../.github/workflows/public-text-pr.yml")
	if cancel != "${{ ("+text+") || "+review+" }}" {
		t.Errorf("public-text-pr.yml: cancel-in-progress must leave edits out and cover a review's runs, got %q", cancel)
	}
	for _, want := range []string{text + " && format(", "github.event.pull_request.number", review + " && format(", "github.run_id"} {
		if !strings.Contains(group, want) {
			t.Errorf("public-text-pr.yml: the group must key a head-moving pull request run and a review's run on its number, and every other run on its own run id: %q has no %s", group, want)
		}
	}

	for _, name := range []string{"deploy", "download-check"} {
		if group, cancel := topConcurrency(t, "../../../.github/workflows/"+name+".yml"); group != "" || cancel != "" {
			t.Errorf("%s.yml: no workflow-level group may cancel it; got %q, %q", name, group, cancel)
		}
	}
	deploy, err := os.ReadFile("../../../.github/workflows/deploy.yml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(deploy), "    concurrency:\n      group: kiff-deploy\n      cancel-in-progress: false\n") {
		t.Error("deploy.yml: the deploy job's own group must stay, never cancelling")
	}
}

// topConcurrency reads the workflow's own top-level concurrency block; a job's
// block is indented and not read.
func topConcurrency(t *testing.T, path string) (group, cancel string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(raw), "\n")
	for i, line := range lines {
		if line != "concurrency:" {
			continue
		}
		for _, l := range lines[i+1:] {
			if !strings.HasPrefix(l, "  ") {
				break
			}
			k, v, _ := strings.Cut(strings.TrimSpace(l), ":")
			switch k {
			case "group":
				group = strings.TrimSpace(v)
			case "cancel-in-progress":
				cancel = strings.TrimSpace(v)
			}
		}
	}
	return group, cancel
}

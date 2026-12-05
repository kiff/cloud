package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Each service a dashboard deletion's steps go to is named by an env the api
// reads; the deploy carries it from the workflow's variables to the api's env
// file, or the steps stay off whatever the variable says.
func TestTheDeployCarriesEachDeletionReceiverToTheAPI(t *testing.T) {
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Skipf("%s is not here: %v", path, err)
		}
		return string(b)
	}
	workflow, script := read("../../../.github/workflows/deploy.yml"), read("../../../scripts/deploy.sh")
	start := strings.Index(script, "cat > /etc/kiff/api.env <<API_ENV")
	end := strings.Index(script[max(start, 0):], "\nAPI_ENV\n")
	if start < 0 || end < 0 {
		t.Fatal("no api.env block in deploy.sh")
	}
	apiEnv := script[start : start+end]
	for _, env := range []string{envDeletionTafsURL, envDeletionPlanqueURL} {
		if !regexp.MustCompile(`(?m)^\s+` + env + `: \$\{\{ vars\.` + env + ` \}\}$`).MatchString(workflow) {
			t.Errorf("deploy.yml doesn't pass %s from the workflow's variables", env)
		}
		if !strings.Contains(script, env+`="${`+env+`}"`) {
			t.Errorf("deploy.sh doesn't carry %s to the box", env)
		}
		if !strings.Contains(apiEnv, "\n"+env+`=\${`+env+`}`) {
			t.Errorf("api.env doesn't get %s", env)
		}
	}
}

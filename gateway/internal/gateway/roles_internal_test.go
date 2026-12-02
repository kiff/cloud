package gateway

import (
	"fmt"
	"testing"
)

// Setup's role acts only for Setup's agent: a taf's key that carries it (a taf with no app, minted with it before
// 2 Dec) acts without it, so it never reaches the control server's tools or another agent's Card.
func TestSetupReaderActsOnlyForSetupsAgent(t *testing.T) {
	for _, c := range []struct {
		agent string
		roles []string
		want  string
	}{
		{"setup", []string{SetupReaderRole}, "[setup_reader]"},
		{"notes", []string{SetupReaderRole}, "[]"},
		{"notes", []string{"gateway_agent", SetupReaderRole}, "[gateway_agent]"},
		{"setup-2", []string{SetupReaderRole}, "[]"},
	} {
		if got := fmt.Sprint(rolesFor(c.agent, c.roles)); got != c.want {
			t.Errorf("%s %v: %s, want %s", c.agent, c.roles, got, c.want)
		}
	}
}

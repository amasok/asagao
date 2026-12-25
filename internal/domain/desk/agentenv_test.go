package desk

import "testing"

// AgentEnvName names the variable that makes the CLI an agent's (Issue #445): the one
// CLIActor decides by, so the two never disagree.
func TestAgentEnvName(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{nil, ""},
		{map[string]string{"ASAGAO_ACTOR": "cli"}, ""},
		{map[string]string{"ASAGAO_ACTOR": "human", "CLAUDECODE": "0", "GEMINI_CLI": "false"}, ""},
		{map[string]string{"ASAGAO_ACTOR": " Agent "}, "ASAGAO_ACTOR"},
		{map[string]string{"ASAGAO_ACTOR": "ai", "CLAUDECODE": "1"}, "ASAGAO_ACTOR"},
		{map[string]string{"ASAGAO_ACTOR": "cli", "CLAUDECODE": "1"}, "CLAUDECODE"},
		{map[string]string{"CLAUDECODE": "1", "GEMINI_CLI": "1"}, "CLAUDECODE"},
		{map[string]string{"GEMINI_CLI": "yes"}, "GEMINI_CLI"},
	} {
		getenv := func(k string) string { return c.env[k] }
		got := AgentEnvName(getenv)
		if got != c.want {
			t.Errorf("%v: %q, want %q", c.env, got, c.want)
		}
		if agent := CLIActor(getenv) == ByCLIAgent; agent != (got != "") {
			t.Errorf("%v: CLIActor and AgentEnvName disagree", c.env)
		}
	}
}

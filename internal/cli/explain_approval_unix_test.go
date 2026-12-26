//go:build unix

package cli

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
)

// asagao --require-approval explain hands ASAGAO_REQUIRE_APPROVAL=1 to the command, as the
// variable does; without either the command does not get it (Issue #458).
func TestExplainRequireApprovalReachesTheCommand(t *testing.T) {
	for _, c := range []struct {
		name, env string
		args      []string
		want      string
	}{
		{"flag", "", []string{"--require-approval", "explain", "1"}, "1\n"},
		{"flag after", "", []string{"explain", "1", "--require-approval"}, "1\n"},
		{"flag, variable off", "0", []string{"--require-approval", "explain", "1"}, "1\n"},
		{"variable", "yes", []string{"explain", "1"}, "1\n"},
		{"neither", "", []string{"explain", "1"}, "unset\n"},
		{"flag off", "", []string{"--require-approval=false", "explain", "1"}, "unset\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := filepath.Join(t.TempDir(), "got")
			explainEnv(t, `echo "${ASAGAO_REQUIRE_APPROVAL-unset}" > `+got)
			t.Setenv("ASAGAO_REQUIRE_APPROVAL", c.env)
			cmd := newRoot(&app{wiring: testWiring(), baseURL: unreachableAsana(t)})
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&out)
			cmd.SetArgs(c.args)
			if err := cmd.ExecuteContext(context.Background()); err != nil {
				t.Fatalf("%v %s", err, out.String())
			}
			if s := ranFor(t, got); s != c.want {
				t.Errorf("the command got %q, want %q", s, c.want)
			}
		})
	}
}

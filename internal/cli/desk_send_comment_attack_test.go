package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
)

// Attack tests for Issue #151 段 4a: `local send`.

// runWithStdin runs the CLI with in as its standard input.
func runWithStdin(t *testing.T, in string, args ...string) (string, error) {
	t.Helper()
	cmd := newTestRoot(unreachableAsana(t))
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetIn(strings.NewReader(in))
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(context.Background())
	return out.String() + errOut.String(), err
}

func fakeTerminal(t *testing.T) {
	t.Helper()
	old := terminalIO
	terminalIO = func(*cobra.Command) bool { return true }
	t.Cleanup(func() { terminalIO = old })
}

// writeComment makes thread comment on t1 written as actor.
func writeComment(t *testing.T, actor, text string) string {
	t.Helper()
	t.Setenv(desk.ActorEnv, actor)
	out, _ := mustRun(t, "--json", "local", "comment", "t1", text)
	return decode[writeResult](t, out).CommentID
}

// An agent (its environment variable set) that asks to be a person (ASAGAO_ACTOR=cli) in a
// terminal still cannot send by the person's confirmation, nor without a confirm.
func TestAttackSendActorSpoof(t *testing.T) {
	deskCLIEnv(t)
	fakeTerminal(t)
	g := writeComment(t, "agent", "agent の発言")
	t.Setenv("CLAUDECODE", "1")
	t.Setenv(desk.ActorEnv, "cli")
	for _, in := range []string{"y\n", "yes\n"} {
		if out, err := runWithStdin(t, in, "local", "send", g); err == nil {
			t.Errorf("an agent confirmed its own send with %q: %s", in, out)
		}
	}
	if _, err := runWithStdin(t, "", "local", "send", g, "--yes"); err == nil {
		t.Error("--yes without --confirm")
	}
	// the person's dry run (terminal) confirm is not the agent's
	t.Setenv("CLAUDECODE", "")
	t.Setenv(desk.ActorEnv, "cli")
	out, _ := mustRun(t, "--json", "local", "send", g, "--dry-run")
	pv := decode[usecase.CommentSendPreview](t, out)
	if pv.Signature != "" {
		t.Errorf("a person's preview is signed: %q", pv.Signature)
	}
	if _, err := runWithStdin(t, "", "local", "send", g, "--yes", "--confirm", pv.Confirm); err == nil {
		t.Error("the confirm of a confirmed preview sent by --yes")
	}
	// an agent's own-writer check: cli --yes sends cli's comments only
	gAgent := g
	t.Setenv(desk.ActorEnv, "cli")
	if _, err := runWithStdin(t, "", "local", "send", gAgent, "--yes", "--confirm", pv.Confirm); err == nil {
		t.Error("--yes sent another writer's comment")
	}
}

// The person's terminal confirmation: n, nothing, and garbage send nothing; y sends any
// writer's comment unsigned.
func TestAttackSendTerminalAnswers(t *testing.T) {
	deskCLIEnv(t)
	fakeTerminal(t)
	g := writeComment(t, "agent", "確かめて送る")
	t.Setenv(desk.ActorEnv, "cli")
	// ("y es" is Fscanln's first word "y": see TestAttackSendTerminalTrailingWords)
	for _, in := range []string{"", "n\n", "\n", "yy\n", "はい\n", "no\ny\n"} {
		out, err := runWithStdin(t, in, "local", "send", g)
		if err != nil || strings.Contains(out, "積みました") || strings.Contains(out, "送りました") {
			t.Errorf("input %q: %v\n%s", in, err, out)
		}
	}
	out, err := runWithStdin(t, "y\n", "local", "send", g)
	if err != nil {
		t.Fatalf("y: %v\n%s", err, out)
	}
	if strings.Contains(out, "asagao から") && !strings.Contains(out, "末尾に付ける署名") {
		t.Logf("output %s", out)
	}
	if strings.Contains(out, "末尾に付ける署名") {
		t.Errorf("a confirmed send is shown signed:\n%s", out)
	}
}

// An answer is the whole line "y" or "yes": "y but wait" is not a yes to a send that
// notifies people and cannot be taken back.
func TestAttackSendTerminalTrailingWords(t *testing.T) {
	deskCLIEnv(t)
	fakeTerminal(t)
	g := writeComment(t, "agent", "確かめて送る")
	t.Setenv(desk.ActorEnv, "cli")
	out, err := runWithStdin(t, "y but wait, not yet\n", "local", "send", g)
	if err != nil || strings.Contains(out, "積みました") || strings.Contains(out, "送りました") {
		t.Errorf("a line starting with y sent it: %v\n%s", err, out)
	}
}

// What the preview prints is safe: a comment text with escapes, and a task name too.
func TestAttackSendPreviewTermsafe(t *testing.T) {
	deskCLIEnv(t)
	fakeTerminal(t)
	g := writeComment(t, "agent", "本文\x1b[2J\x1b]0;title\x07 ‮ end\r上書き")
	out, _ := mustRun(t, "local", "send", g, "--dry-run")
	for _, r := range out {
		if r == 0x1b || r == 0x07 || r == '\r' || r == '‮' {
			t.Fatalf("control character %q in:\n%q", r, out)
		}
	}
}

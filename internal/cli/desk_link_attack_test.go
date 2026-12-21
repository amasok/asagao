package cli

import (
	"strings"
	"testing"
)

// Issue #313 in the CLI: the bounds of task link and task unlink (design.md 3.1).

func TestTaskLinkBounds(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "project", "create", "窓口", "--local-only")

	gids := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "t1"
		}
		return out
	}
	// 51 gids: refused, whatever they are
	for _, verb := range []string{"link", "unlink"} {
		args := append([]string{"task", verb}, gids(51)...)
		args = append(args, "--project", "窓口")
		if _, _, err := runCLISplit(t, args...); err == nil || !strings.Contains(err.Error(), "50") {
			t.Errorf("task %s with 51 gids: %v", verb, err)
		}
	}
	// 50 are fine (the same gid is listed once)
	args := append([]string{"task", "link"}, gids(50)...)
	args = append(args, "--project", "窓口")
	if _, _, err := runCLISplit(t, args...); err != nil {
		t.Errorf("50 gids: %v", err)
	}

	// a long gid with a control character is cut and cleaned in the error
	evil := strings.Repeat("a", 200) + "\x1b[2J\x07tail"
	_, errOut, err := runCLISplit(t, "task", "link", evil, "--project", "窓口")
	if err == nil {
		t.Fatal("a bad gid was listed")
	}
	msg := err.Error() + errOut
	if strings.ContainsAny(msg, "\x1b\x07") || strings.Contains(msg, strings.Repeat("a", 70)) {
		t.Errorf("the gid is repeated whole or with control characters: %q", msg)
	}
	// the same for a project name
	_, errOut, err = runCLISplit(t, "task", "link", "t2", "--project", strings.Repeat("あ", 80)+"\x1b[31m")
	if err == nil {
		t.Fatal("a missing project was taken")
	}
	msg = err.Error() + errOut
	if strings.ContainsAny(msg, "\x1b") || strings.Contains(msg, strings.Repeat("あ", 30)) {
		t.Errorf("the project name is repeated whole or with control characters: %q", msg)
	}
	// nothing listed by the refusals but t1
	out, _ := mustRun(t, "--json", "task", "list", "--project", "窓口")
	if strings.Contains(out, `"t2"`) {
		t.Errorf("t2 was listed:\n%s", out)
	}
}

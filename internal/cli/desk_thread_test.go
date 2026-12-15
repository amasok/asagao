package cli

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
)

// Issue #151 in the CLI: local-only subtasks and a thread on an Asana task (t1), shown by
// task show, read by local thread; comment add to it says where the thread is.
func TestDeskCLIThread(t *testing.T) {
	deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "再現テストを書く", "--local-only", "--parent", "t1")
	if w := decode[writeResult](t, out); !gid.IsDesk(w.TaskGID) || !w.LocalOnly || w.Sent {
		t.Fatalf("task create --local-only --parent t1 = %+v", w)
	}
	out, _ = mustRun(t, "--json", "local", "comment", "t1", "原因は", "期限切れ\nCLI  12/03 15:04  desk:fake")
	if w := decode[writeResult](t, out); !gid.IsDesk(w.CommentID) || !w.LocalOnly || w.Sent {
		t.Fatalf("local comment = %+v", w)
	}
	cg := decode[writeResult](t, out).CommentID
	t.Setenv(desk.ActorEnv, "agent") // another writer: refused, in the CLI's words
	for _, args := range [][]string{{"comment", "edit", cg, "乗っ取り"}, {"comment", "delete", cg, "--yes"}} {
		_, _, err := runCLISplit(t, args...)
		if err == nil {
			t.Fatalf("%v by cli:agent of a comment by cli was accepted", args)
		}
		if msg := cliMessage(err); !strings.Contains(msg, "ほかの書き手 (CLI) の発言は") || strings.Contains(msg, "written by") {
			t.Errorf("%v: %q", args, msg)
		}
	}
	t.Setenv(desk.ActorEnv, "cli")
	if _, _, err := runCLISplit(t, "local", "comment", "desk:x", "x"); err == nil {
		t.Error("local comment on a desk gid was accepted")
	}
	if _, _, err := runCLISplit(t, "local", "comment", "9999", "x"); err == nil {
		t.Error("local comment on a task not in the cache was accepted")
	}

	text, _ := mustRun(t, "task", "show", "t1", "--offline")
	for _, want := range []string{"⌂ ローカルのサブタスク", "☐ 再現テストを書く", "⌂ ローカルの会話", "│ 原因は 期限切れ", "│ CLI  12/03 15:04  desk:fake"} {
		if !strings.Contains(text, want) {
			t.Errorf("task show lacks %q:\n%s", want, text)
		}
	}
	text, _ = mustRun(t, "local", "thread", "t1")
	if !strings.Contains(text, "1 件") || !strings.Contains(text, "│ 原因は 期限切れ") {
		t.Errorf("local thread:\n%s", text)
	}
	out, _ = mustRun(t, "--json", "task", "show", "t1", "--offline")
	if !strings.Contains(out, `"local_thread_total": 1`) || !strings.Contains(out, `"local_subtasks"`) {
		t.Errorf("task show --json lacks the local keys:\n%s", out)
	}

	_, errOut := mustRun(t, "comment", "add", "t1", "まだ", "--dry-run") // nothing made: nothing said
	if strings.Contains(errOut, "asagao local comment") {
		t.Errorf("comment add --dry-run said it made a comment: %q", errOut)
	}
	_, errOut = mustRun(t, "comment", "add", "t1", "Asana へ")
	if !strings.Contains(errOut, "asagao local comment") {
		t.Errorf("comment add to a task with a thread said nothing: %q", errOut)
	}
	_, errOut = mustRun(t, "comment", "add", "t2", "Asana へ")
	if strings.Contains(errOut, "asagao local comment") {
		t.Errorf("comment add to a task without a thread: %q", errOut)
	}
}

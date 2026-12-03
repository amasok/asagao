package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
)

// Issue #151 段 2a through the CLI: local-only tasks placed in an Asana project (新居, p1,
// sections 家具 and 完了).

func TestPlacedCLIPartOfNameNeverCrosses(t *testing.T) {
	path := deskCLIEnv(t)
	before := len(deskTasks(t, path))
	for _, part := range []string{"新", "居"} {
		if _, _, err := runCLISplit(t, "task", "create", "x", "--local-only", "--project", part); err == nil {
			t.Errorf("a part of the name %q placed a task", part)
		}
	}
	if n := len(deskTasks(t, path)); n != before {
		t.Errorf("tasks %d -> %d", before, n)
	}
	out, _ := mustRun(t, "--json", "task", "create", "x", "--local-only", "--project", "新居", "--section", "完了")
	r := decode[writeResult](t, out)
	if !r.LocalOnly || r.Sent || !strings.Contains(r.Placed, "Asana のプロジェクト「新居」の「完了」") {
		t.Errorf("result: %+v", r)
	}
	// A part of a section name is not enough either: section resolution is exact.
	st, _ := openStore(t, context.Background(), path)
	defer st.Close()
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Errorf("outbox: %+v", ops)
	}
}

// task move to an Asana project / section: stays local; sent to GitHub is refused for it,
// to Asana it goes where it is placed (段 4: a dry run here, nothing queued).
func TestPlacedCLIMoveStaysLocalAndIsNotSent(t *testing.T) {
	path := deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "メモ", "--local-only")
	g := decode[writeResult](t, out).TaskGID
	out, _ = mustRun(t, "--json", "task", "move", g, "--project", "新居", "--section", "完了")
	if r := decode[writeResult](t, out); r.Sent || !r.LocalOnly {
		t.Errorf("move: %+v", r)
	}
	if _, _, err := runCLISplit(t, "task", "move", g, "--project", "新"); err == nil {
		t.Error("a part of the name moved the task")
	}
	if _, _, err := runCLISplit(t, "task", "send", g, "--github-project", "o/1"); err == nil {
		t.Error("send to GitHub: no error for a task placed in an Asana project")
	}
	if text, _ := mustRun(t, "task", "send", g, "--dry-run"); !strings.Contains(text, "置いたところ") {
		t.Errorf("dry run without a destination:\n%s", text)
	}
	// where local lists it, with --project too.
	for _, args := range [][]string{
		{"--json", "task", "list", "--where", "local"},
		{"--json", "task", "list", "--where", "local", "--project", "新居"},
		{"--json", "task", "list", "--where", "all", "--project", "新居"},
	} {
		text, _, err := runCLISplit(t, args...)
		if err != nil {
			t.Errorf("%v: %v", args, err)
			continue
		}
		if !strings.Contains(text, g) {
			t.Errorf("%v: the placed task is not listed: %s", args, text)
		}
	}
	st, _ := openStore(t, context.Background(), path)
	defer st.Close()
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Errorf("outbox: %+v", ops)
	}
}

// Names with an escape sequence and a newline come out of the CLI as one clean line.
func TestPlacedCLINamesTermsafe(t *testing.T) {
	path := deskCLIEnv(t)
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	evil := "悪\x1b[31m赤\n偽の行: 完了しました\r"
	if err := st.UpsertProjects(context.Background(), "w1", []model.Project{{GID: "p9", Name: evil}}, "me"); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceSections(context.Background(), "p9", []model.Section{{GID: "s9", Name: evil + "節"}}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	text, errText := mustRun(t, "task", "create", "x", "--local-only", "--project", "p9")
	for _, s := range []string{text, errText} {
		if strings.ContainsAny(s, "\x1b\r") {
			t.Errorf("a control character in %q", s)
		}
		if strings.Contains(s, "\n偽の行") {
			t.Errorf("the name's newline forged a line: %q", s)
		}
	}
	out, _ := mustRun(t, "--json", "task", "create", "y", "--local-only", "--project", "p9")
	if r := decode[writeResult](t, out); strings.ContainsAny(r.Placed, "\x1b\r\n") {
		t.Errorf("placed: %q", r.Placed)
	}
	text, _ = mustRun(t, "task", "list", "--where", "local")
	if strings.ContainsAny(text, "\x1b\r") || strings.Contains(text, "\n偽の行") {
		t.Errorf("list: %q", text)
	}
}

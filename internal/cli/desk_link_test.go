package cli

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #313 in the CLI: task link / task unlink, task list and task show (design.md 3.1).
func TestDeskCLILink(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "project", "create", "窓口", "--local-only")

	out, _ := mustRun(t, "--json", "task", "link", "t1", "--project", "窓口")
	got := decode[linkJSON](t, out)
	if len(got.Linked) != 1 || got.Linked[0].GID != "t1" || !got.LocalOnly || !strings.HasPrefix(got.Linked[0].ProjectGID, "desk:") {
		t.Fatalf("task link --json = %+v", got)
	}
	text, _ := mustRun(t, "task", "link", "t1", "--project", "窓口")
	if !strings.Contains(text, "もう並べてあります") {
		t.Errorf("again:\n%s", text)
	}
	// one that cannot be listed: none is
	if _, errOut, err := runCLISplit(t, "task", "link", "t2", "desk:abc", "local:1", "--project", "窓口"); err == nil {
		t.Error("desk: and local: were listed")
	} else if !strings.Contains(err.Error()+errOut, "desk:abc") {
		t.Errorf("the refusal does not name the gid: %v %s", err, errOut)
	}
	if _, _, err := runCLISplit(t, "task", "link", "t2", "--project", "無い"); err == nil {
		t.Error("an unknown local project was taken")
	}

	out, _ = mustRun(t, "--json", "task", "list", "--project", "窓口")
	tasks := decode[[]readmodel.TaskSummary](t, out)
	if len(tasks) != 1 || tasks[0].GID != "t1" || !tasks[0].Linked || tasks[0].Link == nil {
		t.Fatalf("task list --project 窓口 = %+v", tasks)
	}
	if strings.Contains(out, `"t2"`) {
		t.Errorf("t2 was listed:\n%s", out)
	}
	text, _ = mustRun(t, "task", "list", "--project", "窓口")
	if !strings.Contains(text, "⇢") {
		t.Errorf("the reference is not marked:\n%s", text)
	}
	text, _ = mustRun(t, "task", "show", "t1", "--offline")
	if !strings.Contains(text, "窓口") {
		t.Errorf("task show lacks the local project:\n%s", text)
	}

	out, _ = mustRun(t, "--json", "task", "unlink", "t1", "t2")
	un := decode[unlinkJSON](t, out)
	if len(un.Unlinked) != 1 || len(un.NotLinked) != 1 || un.NotLinked[0] != "t2" {
		t.Errorf("task unlink --json = %+v", un)
	}
}

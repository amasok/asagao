package cli

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
)

// `task show <desk:gid> --json --redact` of a task copied with its comments (#183): the
// name of who wrote an Asana comment is not in the output; without --redact it is.
func TestTaskShowRedactCopiedComment(t *testing.T) {
	path := deskCLIEnv(t)
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 1, 1, 0, 0, 0, time.UTC)
	err = st.ReplaceStories(context.Background(), "t1", []asana.Story{
		{GID: "c1", Type: "comment", ResourceSubtype: "comment_added", Text: "測りました",
			CreatedBy: &asana.Ref{GID: "u9", Name: "Yamada Hanako"}, CreatedAt: at},
		{GID: "c2", Type: "comment", ResourceSubtype: "comment_added", Text: "名前なし", CreatedAt: at.Add(time.Minute)},
	}, at)
	st.Close()
	if err != nil {
		t.Fatal(err)
	}
	out, _ := mustRun(t, "--json", "task", "copy-local", "t1")
	g := decode[copyResult](t, out).TaskGID

	plain, _ := mustRun(t, "--json", "task", "show", g, "--offline")
	if !strings.Contains(plain, "Yamada Hanako (") {
		t.Fatalf("without --redact the name is gone:\n%s", plain)
	}
	check := func(what string) {
		t.Helper()
		out, errOut, err := runCLISplit(t, "--json", "task", "show", g, "--offline", "--redact")
		if err != nil {
			t.Fatalf("%s: %v\n%s", what, err, errOut)
		}
		if strings.Contains(out, "Yamada") || strings.Contains(out, "Hanako") {
			t.Errorf("%s: the writer's name is left:\n%s", what, out)
		}
		if !strings.Contains(out, "書いた人 (") || !strings.Contains(out, "測りました") {
			t.Errorf("%s: output:\n%s", what, out)
		}
	}
	check("copied")
}

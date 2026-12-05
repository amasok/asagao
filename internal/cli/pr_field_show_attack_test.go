package cli

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/pullreq"
	"github.com/amasok/asagao/internal/xdg"
)

const pfTaskC = "1204567890123458" // no linked pull request; its PR field names o/r#13 (cached)

// pfSetField sets the PR field (901) text of task.
func pfSetField(t *testing.T, task, text string) {
	t.Helper()
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: task, Name: "新規"}}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, `DELETE FROM task_custom_fields WHERE task_gid = ? AND field_gid = '901'`, task); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO task_custom_fields(task_gid, field_gid, position, value) VALUES(?, '901', 0, ?)`,
		task, `"`+text+`"`); err != nil {
		t.Fatal(err)
	}
}

// Spec scenario, end to end (a real PR field in the store, the pulls in GitHub's cache):
// task show says the mismatch in the section of pull requests; with none linked the
// section and the line are there all the same; no line without a mismatch; task list's
// text never has it.
func TestTaskShowFieldMismatchEndToEnd(t *testing.T) {
	const line = "! PR 欄と食い違い: "
	pfEnv(t, "", false, "o/r#13")
	// A: o/r#12 linked, o/r#13 in the field (and cached, linked to B).
	out, err := pfRun(t, "task", "show", pfTaskA, "--offline")
	if err != nil {
		t.Fatal(err)
	}
	if want := "  " + line + "結び付きだけ o/r#12 / PR 欄だけ o/r#13\n"; !strings.Contains(out, want) || !strings.Contains(out, "プルリクエスト:") {
		t.Errorf("A:\n%s", out)
	}
	// the line is inside the section, after the pull request rows, before the freshness.
	if i, j := strings.Index(out, "o/r#12"), strings.Index(out, line); i < 0 || j < i {
		t.Errorf("order:\n%s", out)
	}
	if strings.Count(out, line) != 1 {
		t.Errorf("not once:\n%s", out)
	}

	// B: no PR field at all, two linked pulls: no line.
	out, _ = pfRun(t, "task", "show", pfTaskB, "--offline")
	if !strings.Contains(out, "プルリクエスト:") || strings.Contains(out, "食い違い") {
		t.Errorf("B (no field):\n%s", out)
	}

	// B with a field that names exactly its pulls (written in another way): no line.
	pfSetField(t, pfTaskB, "https://github.com/o/r/pull/13/files o/r#14")
	out, _ = pfRun(t, "task", "show", pfTaskB, "--offline")
	if strings.Contains(out, "食い違い") {
		t.Errorf("B (same):\n%s", out)
	}
	// ... and with an empty one: both are only linked.
	pfSetField(t, pfTaskB, "")
	out, _ = pfRun(t, "task", "show", pfTaskB, "--offline")
	if !strings.Contains(out, line+"結び付きだけ o/r#13 o/r#14\n") {
		t.Errorf("B (empty field):\n%s", out)
	}

	// C: nothing linked, the field names a cached pull request: the section is still there.
	pfSetField(t, pfTaskC, "o/r#13")
	out, _ = pfRun(t, "task", "show", pfTaskC, "--offline")
	if !strings.Contains(out, "プルリクエスト:") || !strings.Contains(out, "  "+line+"PR 欄だけ o/r#13\n") {
		t.Errorf("C:\n%s", out)
	}
	// C with a field of a pull request asagao does not have: not compared, no section.
	pfSetField(t, pfTaskC, "o/r#999")
	out, _ = pfRun(t, "task", "show", pfTaskC, "--offline")
	if strings.Contains(out, "食い違い") || strings.Contains(out, "プルリクエスト") {
		t.Errorf("C (unknown):\n%s", out)
	}

	// task list's text: not there.
	for _, args := range [][]string{{"task", "list", "--offline"}, {"task", "list", "--offline", "--all"}} {
		out, err := pfRun(t, args...)
		if err != nil {
			continue // a flag that this CLI does not have
		}
		if strings.Contains(out, "食い違い") {
			t.Errorf("%v has the mismatch:\n%s", args, out)
		}
	}
}

// The line goes through termsafe: control characters in a PR field or in a cached
// repository name do not come out of task show.
func TestTaskShowFieldMismatchTermsafe(t *testing.T) {
	pfEnv(t, "", false, "o/r#13 \x1b[31m\x1b]0;x\x07 evil\x1b[2J/repo#5")
	out, err := pfRun(t, "task", "show", pfTaskA, "--offline")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "食い違い") {
		t.Fatalf("no line:\n%s", out)
	}
	for _, bad := range []string{"\x1b", "\x07"} {
		if strings.Contains(out, bad) {
			t.Errorf("%q came out:\n%q", bad, out)
		}
	}
}

// docs/github.md's "readable" and "not read" examples are what ParseField makes of them.
func TestDocsPRFieldExamples(t *testing.T) {
	read := []struct {
		in   string
		want []string
	}{
		{"https://github.com/owner/repo/pull/12", []string{"owner/repo#12"}},
		{"https://github.com/owner/repo/pull/13 owner/web#4", []string{"owner/repo#13", "owner/web#4"}},
		{"PR: https://github.com/owner/repo/pull/12", []string{"owner/repo#12"}},
		// the other forms the text says are read
		{"http://github.com/owner/repo/pull/12", []string{"owner/repo#12"}},
		{"http://www.github.com/owner/repo/pull/12/files", []string{"owner/repo#12"}},
		{"github.com/owner/repo/pull/12", []string{"owner/repo#12"}},
		{"x\nhttps://github.com/owner/repo/pull/12", []string{"owner/repo#12"}},
	}
	for _, c := range read {
		keys, _ := pullreq.ParseField(c.in)
		var got []string
		for _, k := range keys {
			got = append(got, k.Repo+"#"+itoa(k.Number))
		}
		if strings.Join(got, ",") != strings.ToLower(strings.Join(c.want, ",")) && strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%q: read %v, want %v", c.in, got, c.want)
		}
	}
	notRead := []string{
		"PR:https://github.com/owner/repo/pull/12",
		"対応、https://github.com/owner/repo/pull/12",
		"対応\u3000https://github.com/owner/repo/pull/12",
		"https://github.com/owner/repo/issues/12",
		"https://github.example.com/owner/repo/pull/12",
		"https://bit.ly/abc",
		"#12",
	}
	for _, s := range notRead {
		if keys, _ := pullreq.ParseField(s); len(keys) != 0 {
			t.Errorf("%q was read: %+v", s, keys)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

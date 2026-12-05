package cli

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/auth/tokenstore"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/xdg"
)

const (
	pfTaskA = "1204567890123456" // PR field "o/r#13" (cached, not linked); o/r#12 linked
	pfTaskB = "1204567890123457" // no PR field, a linked PR
)

// pfEnv is a CLI environment with GitHub in use (unless noLogin), the PR field named by
// the config, and two tasks.
func pfEnv(t *testing.T, cfg string, noLogin bool, fieldText string) {
	t.Helper()
	ctx := context.Background()
	authTestEnv(t, "[github]\nrepos = [\"o/r\"]\n"+cfg)
	if !noLogin {
		if err := githubTokenFile().Save(ctx, &tokenstore.Credentials{PersonalAccessToken: ghAttackToken, UserGID: "U_me", UserName: "me"}); err != nil {
			t.Fatal(err)
		}
	}
	st, err := openStore(t, ctx, filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	me := &asana.Ref{GID: "me", Name: "Me"}
	if err := st.UpsertUser(ctx, asana.User{GID: "me", Name: "Me"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMeGID(ctx, "me"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: pfTaskA, Name: "決済", Assignee: me}, {GID: pfTaskB, Name: "請求", Assignee: me}}); err != nil {
		t.Fatal(err)
	}
	if !noLogin {
		gen, err := st.LoginGitHub(ctx)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		pull := func(id string, n int, task string) readmodel.PulledPR {
			return readmodel.PulledPR{Pull: ghmodel.Pull{ID: id, Repo: "o/r", Number: n, Title: "t", State: "open", UpdatedAt: now.Add(-time.Hour)},
				Refs: []readmodel.PullRef{{TaskGID: task}}}
		}
		state := map[string]string{"viewer_login": "me", "viewer_id": "U_me", "fetched_at": now.UTC().Format(time.RFC3339), "synced_at": now.UTC().Format(time.RFC3339)}
		w := readmodel.GitHubSave{Pulls: []readmodel.PulledPR{pull("PR_12", 12, pfTaskA), pull("PR_13", 13, pfTaskB), pull("PR_14", 14, pfTaskB)}, State: state}
		if _, err := st.SaveGitHub(ctx, gen, w, now); err != nil {
			t.Fatal(err)
		}
		open, err := st.GitHubOpenRefs(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range open {
			var tasks []string
			for _, r := range o.Refs {
				tasks = append(tasks, r.TaskGID)
			}
			if err := st.SetGitHubRefs(ctx, o.ID, o.Version, tasks, false, "", now); err != nil {
				t.Fatal(err)
			}
		}
	}
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	v, _ := json.Marshal(fieldText)
	for _, q := range []string{
		`INSERT INTO custom_fields(gid, name, type) VALUES('901','PR','text'),('902','Links','text')`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	// task A's field: PR (or Links, by the config) holds the text; B has none.
	if _, err := db.ExecContext(ctx, `INSERT INTO task_custom_fields(task_gid, field_gid, position, value) VALUES(?, '901', 0, ?), (?, '902', 1, ?)`,
		pfTaskA, string(v), pfTaskA, string(v)); err != nil {
		t.Fatal(err)
	}
}

func pfRun(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return runPR(t, fakegithub.New(t), args...)
}

type pfRow struct {
	GID             string                     `json:"gid"`
	PRFieldMismatch *readmodel.PRFieldMismatch `json:"pr_field_mismatch"`
}

func pfRows(t *testing.T, out string) map[string]*readmodel.PRFieldMismatch {
	t.Helper()
	var rows []pfRow
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	m := map[string]*readmodel.PRFieldMismatch{}
	for _, r := range rows {
		m[r.GID] = r.PRFieldMismatch
	}
	return m
}

// task show --json and task list --json (also --output, --redact, --include-subtasks,
// --group-by) give the mismatch of A (only o/r#13 in the field, o/r#12 only linked) and
// none for B (no PR field); control characters come out nowhere.
func TestPRFieldAttackCLI(t *testing.T) {
	want := &readmodel.PRFieldMismatch{Field: "PR", OnlyLinked: []string{"https://github.com/o/r/pull/12"}, OnlyInField: []string{"https://github.com/o/r/pull/13"}}
	pfEnv(t, "", false, "o/r#13 \x1b[31m\x07")
	same := func(label string, got *readmodel.PRFieldMismatch) {
		t.Helper()
		if got == nil || got.Field != want.Field || strings.Join(got.OnlyLinked, ",") != strings.Join(want.OnlyLinked, ",") ||
			strings.Join(got.OnlyInField, ",") != strings.Join(want.OnlyInField, ",") || got.MoreLinked != 0 {
			t.Errorf("%s: %+v", label, got)
		}
	}
	noCtl := func(label, out string) {
		t.Helper()
		for _, bad := range []string{"\x1b", "\x07", `\u001b`, `\u0007`} {
			if strings.Contains(out, bad) {
				t.Errorf("%s: control character %q", label, bad)
			}
		}
	}
	out, err := pfRun(t, "task", "show", pfTaskA, "--offline", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var one pfRow
	if err := json.Unmarshal([]byte(out), &one); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	same("show", one.PRFieldMismatch)
	noCtl("show", out)
	// also with --redact
	out, err = pfRun(t, "task", "show", pfTaskA, "--offline", "--json", "--redact")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(out), &one); err != nil {
		t.Fatal(err)
	}
	same("show --redact", one.PRFieldMismatch)
	// a task without a PR field
	out, _ = pfRun(t, "task", "show", pfTaskB, "--offline", "--json")
	if strings.Contains(out, "pr_field_mismatch") {
		t.Errorf("B has a key:\n%s", out)
	}

	for label, args := range map[string][]string{
		"list":             {"task", "list", "--offline", "--json"},
		"list --redact":    {"task", "list", "--offline", "--json", "--redact"},
		"list subtasks":    {"task", "list", "--offline", "--json", "--include-subtasks"},
		"list --limit 1":   {"task", "list", "--offline", "--json", "--limit", "5"},
		"list all subtask": {"task", "list", "--offline", "--json", "--all"},
	} {
		out, err := pfRun(t, args...)
		if err != nil {
			t.Errorf("%s: %v", label, err)
			continue
		}
		rows := pfRows(t, out)
		same(label, rows[pfTaskA])
		if rows[pfTaskB] != nil {
			t.Errorf("%s: B %+v", label, rows[pfTaskB])
		}
		noCtl(label, out)
	}

	// --output writes the same JSON
	file := filepath.Join(t.TempDir(), "o.json")
	if _, err := pfRun(t, "task", "list", "--offline", "--output", file); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	same("--output", pfRows(t, string(b))[pfTaskA])
	noCtl("--output", string(b))

	// Not --json: the text output of task list has no such key (stage 2 adds a line to show).
	out, _ = pfRun(t, "task", "list", "--offline")
	if strings.Contains(out, "pr_field_mismatch") {
		t.Errorf("text list:\n%s", out)
	}
}

// Without GitHub in use nothing comes out; pr_field names the field (by name or gid).
func TestPRFieldAttackCLINotInUseAndName(t *testing.T) {
	pfEnv(t, "", true, "o/r#13")
	out, err := pfRun(t, "task", "show", pfTaskA, "--offline", "--json")
	if err != nil || strings.Contains(out, "pr_field_mismatch") {
		t.Errorf("not in use: %v\n%s", err, out)
	}
	out, err = pfRun(t, "task", "list", "--offline", "--json")
	if err != nil || strings.Contains(out, "pr_field_mismatch") {
		t.Errorf("list, not in use: %v\n%s", err, out)
	}
	for _, name := range []string{`"Links"`, `"902"`, `" links "`} {
		pfEnv(t, "pr_field = "+name+"\n", false, "o/r#13")
		out, err := pfRun(t, "task", "show", pfTaskA, "--offline", "--json")
		var one pfRow
		if err != nil || json.Unmarshal([]byte(out), &one) != nil || one.PRFieldMismatch == nil || one.PRFieldMismatch.Field != "Links" {
			t.Errorf("pr_field %s: %v\n%s", name, err, out)
		}
	}
}

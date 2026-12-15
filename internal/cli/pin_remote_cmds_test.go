package cli

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/auth"
)

// pinWrites is the write requests a fake Asana (deskCLIAsana) got, as "METHOD /path body".
func pinWrites(reqs []string) []string {
	var w []string
	for _, r := range reqs {
		if strings.HasPrefix(r, "GET ") {
			continue
		}
		method, rest, _ := strings.Cut(r, " ")
		url, body, _ := strings.Cut(rest, " ")
		path, _, _ := strings.Cut(url, "?")
		w = append(w, strings.TrimSpace(method+" "+path+" "+body))
	}
	return w
}

// task send --json online (the Asana gids come from the fake), what it asked Asana to
// write, and task show --json / task show of a task in the cache.
func TestPinTaskSendAndShow(t *testing.T) {
	_, fake, run := onlineDesk(t)
	must := func(args ...string) string {
		t.Helper()
		out, errOut, err := run(args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s%s", args, err, out, errOut)
		}
		return out
	}
	g := decode[writeResult](t, must("--json", "task", "create", "家具を選ぶ", "--local-only")).TaskGID
	must("task", "create", "寸法を測る", "--parent", g)
	must("comment", "add", g, "メモ")
	out := must("--json", "task", "send", g, "--project", "新居", "--section", "家具")
	pinEq(t, "task send --json", out, `{
  "task_gid": "7001",
  "sent": true,
  "moved": [
    {
      "from": "desk:#1",
      "to": "7001"
    },
    {
      "from": "desk:#2",
      "to": "7002"
    }
  ],
  "kept_local": [
    "desk:#3"
  ],
  "push": {
    "sent": 2,
    "conflicts": 0,
    "failed": 0,
    "remaining": 0
  },
  "note": "Asana に 7001 として送りました。これからは 7001 を使ってください"
}
`)
	want := []string{
		`POST /tasks {"data":{"name":"家具を選ぶ","projects":["p1"],"workspace":"w1"}}`,
		`POST /sections/s1/addTask {"data":{"task":"7001"}}`,
		`POST /tasks/7001/subtasks {"data":{"name":"寸法を測る"}}`,
	}
	if w := pinWrites(fake.requests()); fmt.Sprint(w) != fmt.Sprint(want) {
		t.Errorf("writes to Asana: %q\nwant %q", w, want)
	}
	pinEq(t, "task show --json", must("--json", "task", "show", "t1"), `{
  "gid": "t1",
  "name": "ソファを買う",
  "resource_subtype": "default_task",
  "completed": false,
  "assignee": {
    "gid": "me",
    "name": "Me"
  },
  "memberships": [
    {
      "project_gid": "p1",
      "project_name": "新居",
      "section_gid": "s1",
      "section_name": "家具"
    }
  ],
  "tags": [],
  "num_subtasks": 0,
  "permalink_url": "",
  "modified_at": "",
  "pending": false,
  "liked": false,
  "num_likes": 0,
  "custom_fields": [
    {
      "gid": "cf1",
      "name": "優先度",
      "type": "enum",
      "value": null,
      "display": "",
      "important": true,
      "editable": true,
      "options": [
        {
          "gid": "o1",
          "name": "高",
          "enabled": true
        },
        {
          "gid": "o2",
          "name": "中",
          "enabled": true
        }
      ],
      "can_add_option": true
    }
  ],
  "notes": "3 人掛け",
  "created_at": "",
  "parent": null,
  "subtasks": [],
  "stories": [],
  "attachments": [],
  "followers": [],
  "dependencies": [],
  "dependents": [],
  "details_fetched_at": "TIME"
}
`)
	pinEq(t, "task show", must("task", "show", "t1"), "☐ ソファを買う\n\n  担当          Me\n  プロジェクト  新居 / 家具\n  優先度        -\n\n  3 人掛け\n")
}

// goal list --json online: the goals the fake has fetched in, with the cached ones.
func TestPinGoalListJSON(t *testing.T) {
	goalsCLIEnv(t)
	out, errOut, err := runOnlineCLI(t, &goalsCLIAsana{}, "--json", "goal", "list")
	if err != nil {
		t.Fatalf("%v\n%s%s", err, out, errOut)
	}
	pinEq(t, "goal list --json", out, `{
  "goals": [
    {
      "gid": "g5",
      "name": "新しいゴール[2J",
      "status": "yellow"
    }
  ],
  "periods": [],
  "fetched_at": "TIME"
}
`)
	if errOut != "" {
		t.Errorf("stderr: %q", errOut)
	}
}

// The commands that go to Asana say the same thing when there is no login.
func TestPinNotLoggedInMessages(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "project", "create", "下書き", "--local-only")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"project", "create", "引っ越し"}, "Asana に接続できません: " + pinNoLogin},
		{[]string{"project", "send", "下書き"}, "ローカルのプロジェクトを上げるには Asana に接続する必要があります: Asana に接続できません: " + pinNoLogin},
		{[]string{"template", "tasks", "新居"}, "Asana に接続できません: " + pinNoLogin},
		{[]string{"template", "projects"}, "Asana に接続できません: " + pinNoLogin},
		{[]string{"template", "new-task", "新居", "週次"}, "Asana に接続できません: " + pinNoLogin},
		{[]string{"template", "new-project", "引っ越し", "x"}, "Asana に接続できません: " + pinNoLogin},
		{[]string{"project", "duplicate", "新居"}, "Asana に接続できません: " + pinNoLogin},
		{[]string{"task", "copy-local", "t1", "--remove-from-asana", "--yes"},
			"ローカルに移すには、オンラインで Asana からタスクの詳細を取り直す必要があります（写すだけなら --remove-from-asana を外してください）: Asana に接続できません: " + pinNoLogin},
	} {
		out, errOut, err := runCLISplit(t, tc.args...)
		if err == nil || err.Error() != tc.want || out != "" || errOut != "" {
			t.Errorf("%v:\n got  %v (stdout %q, stderr %q)\n want %s", tc.args, err, out, errOut, tc.want)
		}
	}
}

// With --dry-run, nothing is written to Asana, for a send of a local-only task or
// project, a project create, the templates and a move out of Asana.
func TestPinDryRunWritesNothingToAsana(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "project", "create", "下書き", "--local-only")
	g := decode[writeResult](t, mustOut(t, "--json", "task", "create", "家具を選ぶ", "--local-only")).TaskGID
	t.Setenv(auth.EnvToken, "test-pat")
	f := &pinRecorder{h: func(w http.ResponseWriter, r *http.Request) bool {
		fmt.Fprint(w, `{"data":[]}`)
		return true
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	for _, args := range [][]string{
		{"task", "send", g, "--project", "新居", "--dry-run"},
		{"--json", "task", "send", g, "--project", "新居", "--dry-run"},
		{"project", "send", "下書き", "--dry-run"},
		{"project", "create", "引っ越し", "--dry-run"},
		{"template", "new-task", "新居", "週次", "--dry-run"},
		{"template", "new-project", "引っ越し", "x", "--dry-run"},
		{"project", "duplicate", "新居", "--dry-run"},
		{"task", "copy-local", "t1", "--remove-from-asana", "--yes", "--dry-run"},
	} {
		out, errOut, err := pinRunAt(t, srv.URL, args...)
		if w := f.writes(); len(w) != 0 {
			t.Errorf("%v: wrote to Asana: %v", args, w)
		}
		if err != nil || !strings.Contains(out+errOut, "dry_run") && !strings.Contains(out, "--dry-run: 次の変更をするところでした") {
			t.Errorf("%v: should say what it would do: %v\n%s%s", args, err, out, errOut)
		}
	}
	// a dry run does not even read from Asana
	if all := f.all(); len(all) != 0 {
		t.Errorf("requests: %v", all)
	}
}

func mustOut(t *testing.T, args ...string) string {
	t.Helper()
	out, _ := mustRun(t, args...)
	return out
}

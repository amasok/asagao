package mcpserver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #241: group_by with two levels.

type nestedOut struct {
	Count  int `json:"count"`
	Groups []struct {
		Name   string            `json:"name"`
		Count  int               `json:"count"`
		Tasks  []json.RawMessage `json:"tasks"`
		Groups []struct {
			Name  string `json:"name"`
			Count int    `json:"count"`
			Tasks []struct {
				GID string `json:"gid"`
			} `json:"tasks"`
		} `json:"groups"`
	} `json:"groups"`
}

func (o nestedOut) summary() []string {
	var out []string
	for _, g := range o.Groups {
		s := g.Name + " " + itoa(g.Count)
		if g.Tasks != nil {
			s += " (has tasks)"
		}
		out = append(out, s)
		for _, c := range g.Groups {
			var gids []string
			for _, t := range c.Tasks {
				gids = append(gids, t.GID)
			}
			out = append(out, "  "+c.Name+"="+strings.Join(gids, ","))
		}
	}
	return out
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestListTasksGroupByNested(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seedGroupBy(t))})
	for _, tc := range []struct {
		by   string
		want []string
	}{
		{"assignee,作業ステータス", []string{"Me 2", "  未着手=t1", "  完了=t2", "未割り当て 1", "  未設定=t3"}},
		{"assignee,section", []string{"Me 2", "  家具=t1", "  手続き=t2", "未割り当て 1", "  手続き=t3"}},
		{"作業ステータス,section", []string{"未着手 1", "  家具=t1", "進行中 0", "完了 1", "  手続き=t2", "未設定 1", "  手続き=t3"}},
	} {
		var out nestedOut
		res := call(t, cs, "list_tasks", map[string]any{"project": "新居", "completion": "all", "group_by": tc.by}, &out)
		if msg := toolError(res); msg != "" {
			t.Fatalf("%s: %s", tc.by, msg)
		}
		if got := out.summary(); !slices.Equal(got, tc.want) || out.Count != 3 {
			t.Errorf("%s: %v (count %d), want %v", tc.by, got, out.Count, tc.want)
		}
	}
	// the errors of two levels
	for by, want := range map[string]string{
		"assignee,assignee":        "同じ基準",
		"assignee,section,cf":      "2 段まで",
		"assignee,":                "空の部分",
		"assignee,承認":              "read-only",
		"section,assignee,作業ステータス": "2 段まで",
	} {
		if msg := toolError(call(t, cs, "list_tasks", map[string]any{"project": "新居", "group_by": by}, nil)); !strings.Contains(msg, want) || !strings.Contains(msg, "group_by") {
			t.Errorf("%s: %q, want %q", by, msg, want)
		}
	}
}

// A GitHub Project groups by one level only.
func TestListTasksGroupByNestedGitHub(t *testing.T) {
	s, _ := projectsServer(t, &ghProvider{})
	cs := connect(t, s)
	for _, by := range []string{"Status,assignee", "section,Status"} {
		msg := toolError(call(t, cs, "list_tasks", map[string]any{"where": "github", "project": "amasok/1", "group_by": by}, nil))
		if !strings.Contains(msg, "1 段だけ") {
			t.Errorf("%s: %q", by, msg)
		}
	}
	var g TasksOutput
	if msg := toolError(call(t, cs, "list_tasks", map[string]any{"where": "github", "project": "amasok/1", "group_by": "Status"}, &g)); msg != "" || len(g.Groups) == 0 {
		t.Errorf("one level: %q", msg)
	}
}

// redact: refused with assignee at either level; with two levels, the second's tasks are
// redacted, in the reply and in out's file.
func TestListTasksGroupByNestedRedact(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	d, err := privfile.OpenDir(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(seedGroupBy(t)), OutDir: d})
	for _, by := range []string{"section,assignee", "作業ステータス,assignee", "assignee,section"} {
		if msg := toolError(call(t, cs, "list_tasks", map[string]any{"project": "新居", "group_by": by, "redact": true}, nil)); !strings.Contains(msg, "group_by assignee") {
			t.Errorf("%s with redact: %q", by, msg)
		}
	}
	args := map[string]any{"project": "新居", "completion": "all", "group_by": "section,作業ステータス"}
	var plain TasksOutput
	mustCall(t, cs, "list_tasks", args, &plain)
	if b, _ := json.Marshal(plain); !strings.Contains(string(b), `"Me"`) {
		t.Fatalf("without redact the name is there: %s", b)
	}
	args["redact"] = true
	var out TasksOutput
	mustCall(t, cs, "list_tasks", args, &out)
	b, _ := json.Marshal(out)
	args["out"] = "g.json"
	var file TasksOutput
	mustCall(t, cs, "list_tasks", args, &file)
	fb, err := os.ReadFile(file.Path)
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]string{"reply": string(b), "file": string(fb)} {
		if strings.Contains(s, `"Me"`) || strings.Contains(s, `"gid":"me"`) || strings.Contains(s, `"gid": "me"`) {
			t.Errorf("%s: a name left\n%s", name, s)
		}
		if !strings.Contains(s, "ソファを買う") || !strings.Contains(s, `"groups"`) {
			t.Errorf("%s: the tasks should be there\n%s", name, s)
		}
	}
}

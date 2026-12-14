package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Issue #241: --group-by with two levels.

type nestedGroupJSON struct {
	Name   string            `json:"name"`
	Value  string            `json:"value"`
	Count  int               `json:"count"`
	Tasks  []json.RawMessage `json:"tasks"`
	Groups []struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
		Tasks []struct {
			GID string `json:"gid"`
		} `json:"tasks"`
	} `json:"groups"`
}

func nestedSummaryJSON(t *testing.T, stdout string) []string {
	t.Helper()
	var groups []nestedGroupJSON
	if err := json.Unmarshal([]byte(stdout), &groups); err != nil {
		t.Fatalf("not a JSON array of groups: %v\n%s", err, stdout)
	}
	if strings.Contains(stdout, `"tasks": null`) {
		t.Errorf("null tasks\n%s", stdout)
	}
	var out []string
	for _, g := range groups {
		if g.Tasks != nil {
			t.Errorf("%s: a parent should have no tasks", g.Name)
		}
		out = append(out, g.Name+" "+itoaCLI(g.Count))
		for _, c := range g.Groups {
			var gids []string
			for _, task := range c.Tasks {
				gids = append(gids, task.GID)
			}
			out = append(out, "  "+c.Name+"="+strings.Join(gids, ","))
		}
	}
	return out
}

func itoaCLI(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestTaskListGroupByNestedJSON(t *testing.T) {
	groupByCLIEnv(t)
	for _, tc := range []struct {
		by   string
		want []string
	}{
		{"assignee,作業ステータス", []string{"Me 2", "  未着手=t1", "  完了=t3", "Partner 1", "  進行中=t2", "未割り当て 1", "  未設定=t4"}},
		// the second level is sections: they are read (not all その他)
		{"assignee,section", []string{"Me 2", "  家具=t1,t3", "Partner 1", "  家具=t2", "未割り当て 1", "  家具=t4"}},
		// the empty section stays as a parent, with no groups
		{"section,assignee", []string{"家具 4", "  Me=t1,t3", "  Partner=t2", "  未割り当て=t4", "手続き 0"}},
	} {
		stdout, stderr, err := runCLISplit(t, "--json", "task", "list", "--project", "新居", "--all", "--offline", "--group-by", tc.by)
		if err != nil {
			t.Fatalf("%s: %v\n%s", tc.by, err, stderr)
		}
		if got := nestedSummaryJSON(t, stdout); !slices.Equal(got, tc.want) {
			t.Errorf("%s:\n%v\nwant\n%v", tc.by, got, tc.want)
		}
	}
}

func TestTaskListGroupByNestedText(t *testing.T) {
	groupByCLIEnv(t)
	out, err := runCLI(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "section,assignee")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{
		"■ 家具 (4)\n  ■ Me (2)\n    ☐    ソファを買う",
		"t1\n    ☐    電気の契約", "\n  ■ Partner (1)\n", "\n  ■ 未割り当て (1)\n",
		"\n\n■ 手続き (0)\n  （なし）\n",
		"\n4 件\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("should have %q\n%s", want, out)
		}
	}
	// the top-level headings are as one level's
	if got := headings(out); !slices.Equal(got, []string{"家具 4", "手続き 0"}) {
		t.Errorf("headings %v\n%s", got, out)
	}
}

// One level's output is the same as before #241 (the JSON has no "groups").
func TestTaskListGroupByOneLevelUnchanged(t *testing.T) {
	groupByCLIEnv(t)
	stdout, _, err := runCLISplit(t, "--json", "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "assignee")
	if err != nil || strings.Contains(stdout, `"groups"`) || !strings.Contains(stdout, `"tasks": [`) {
		t.Fatalf("%v\n%s", err, stdout)
	}
	out, err := runCLI(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "assignee")
	if err != nil || strings.Contains(out, "  ■") || !strings.Contains(out, "■ Me (2)\n☐    ソファを買う") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestTaskListGroupByNestedRefused(t *testing.T) {
	groupByCLIEnv(t)
	t.Setenv("ASAGAO_LANG", "en")
	for by, want := range map[string]string{
		"assignee,assignee":           "only once",
		"assignee,section,作業ステータス":    "two levels",
		"assignee,":                   "empty",
		"assignee,承認":                 "read-only",
		"assignee,存在しない":              "存在しない",
		"作業ステータス,cf":                  "only once",
		"section,作業ステータス,assignee,cf": "two levels",
	} {
		out, err := runCLI(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", by)
		if err == nil || !strings.Contains(out+err.Error(), want) || !strings.Contains(out+err.Error(), "--group-by") {
			t.Errorf("%s: %v\n%s", by, err, out)
		}
	}
	// --redact with assignee at either level
	for _, by := range []string{"assignee,section", "section,assignee"} {
		if out, err := runCLI(t, "--json", "task", "list", "--project", "新居", "--all", "--offline", "--group-by", by, "--redact"); err == nil || !strings.Contains(out+err.Error(), "--redact") {
			t.Errorf("%s --redact: should be refused: %v\n%s", by, err, out)
		}
	}
}

// --redact with two levels redacts the second level's tasks (stdout and --output).
func TestTaskListGroupByNestedRedact(t *testing.T) {
	groupByCLIEnv(t)
	plain, _, err := runCLISplit(t, "--json", "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "section,作業ステータス")
	if err != nil || !strings.Contains(plain, "Partner") {
		t.Fatalf("without --redact the name is there: %v\n%s", err, plain)
	}
	out, stderr, err := runCLISplit(t, "--json", "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "section,作業ステータス", "--redact")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	file := filepath.Join(t.TempDir(), "o.json")
	if _, stderr, err := runCLISplit(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "section,作業ステータス", "--redact", "--output", file); err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]string{"stdout": out, "file": string(b)} {
		for _, leak := range []string{"Partner", `"u2"`, `"me"`} {
			if strings.Contains(s, leak) {
				t.Errorf("%s: %s left\n%s", name, leak, s)
			}
		}
		if !strings.Contains(s, "転居届を出す") || !strings.Contains(s, `"groups"`) {
			t.Errorf("%s: the tasks should be there\n%s", name, s)
		}
	}
}

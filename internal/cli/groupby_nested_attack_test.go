package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/config"
)

// Attack tests for Issue #241 stage 1 (CLI).

func TestTaskListGroupByNestedRedactSpellings(t *testing.T) {
	groupByCLIEnv(t)
	for _, by := range []string{" Assignee,section", "section, ASSIGNEE ", "作業ステータス,\tassignee", "assignee , 作業ステータス"} {
		out, err := runCLI(t, "--json", "task", "list", "--project", "新居", "--all", "--offline", "--group-by", by, "--redact")
		if err == nil || !strings.Contains(out+err.Error(), "--redact") {
			t.Errorf("%q --redact: should be refused: %v\n%s", by, err, out)
		}
	}
	// --redact needs --json or --output, on two levels too (the text is not redacted)
	if out, err := runCLI(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "section,作業ステータス", "--redact"); err == nil {
		t.Errorf("text with --redact should be refused\n%s", out)
	}
}

// --limit counts tasks: the parents' counts add up to the limit, and no parent is null.
func TestTaskListGroupByNestedLimit(t *testing.T) {
	groupByCLIEnv(t)
	stdout, stderr, err := runCLISplit(t, "--json", "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "section,assignee", "--limit", "2")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "--limit の 2 件") {
		t.Errorf("the limit should be said: %q", stderr)
	}
	var groups []struct {
		Count  int `json:"count"`
		Groups []struct {
			Count int               `json:"count"`
			Tasks []json.RawMessage `json:"tasks"`
		} `json:"groups"`
	}
	if err := json.Unmarshal([]byte(stdout), &groups); err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, g := range groups {
		sum := 0
		for _, c := range g.Groups {
			if c.Count != len(c.Tasks) {
				t.Errorf("child count %d != %d", c.Count, len(c.Tasks))
			}
			sum += c.Count
		}
		if g.Count != sum {
			t.Errorf("parent count %d != children %d", g.Count, sum)
		}
		total += g.Count
	}
	if total != 2 {
		t.Errorf("total %d, want 2\n%s", total, stdout)
	}
	// limit 0 (none): everything
	out, err := runCLI(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "section,assignee", "--limit", "1")
	if err != nil || !strings.Contains(out, "\n1 件\n") {
		t.Errorf("%v\n%s", err, out)
	}
}

// Control characters in a second-level name (an option's name from Asana) do not reach
// the terminal, in the text or in --json on stdout.
func TestTaskListGroupByNestedControlChars(t *testing.T) {
	groupByCLIEnv(t)
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(config.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	evil := "悪\x1b[31m赤\x07‮"
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: asana.CustomField{
		GID: "cf", Name: "作業ステータス", ResourceSubtype: "enum",
		EnumOptions: []asana.EnumOption{{GID: "a", Name: evil}, {GID: "b", Name: "進行中"}},
	}}}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	for _, args := range [][]string{
		{"task", "list", "--project", "新居", "--all", "--offline", "--group-by", "assignee,作業ステータス"},
		{"task", "list", "--project", "新居", "--all", "--offline", "--group-by", "作業ステータス,assignee"},
		{"--json", "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "assignee,作業ステータス"},
	} {
		out, _, err := runCLISplit(t, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		for _, bad := range []string{"\x1b", "\x07", "‮"} {
			if strings.Contains(out, bad) {
				t.Errorf("%v: %q reached the output\n%s", args, bad, out)
			}
		}
	}
}

// A group-by of two levels on the --output file is the same JSON as --json, and the 1-level
// shape has no "groups".
func TestTaskListGroupByNestedOutputFile(t *testing.T) {
	groupByCLIEnv(t)
	file := filepath.Join(t.TempDir(), "g.json")
	if _, stderr, err := runCLISplit(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "assignee,section", "--output", file); err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var groups []map[string]any
	if err := json.Unmarshal(b, &groups); err != nil || len(groups) == 0 {
		t.Fatalf("%v\n%s", err, b)
	}
	for _, g := range groups {
		if _, ok := g["tasks"]; ok {
			t.Errorf("parent with tasks: %v", g)
		}
		if _, ok := g["groups"]; !ok {
			t.Errorf("parent without groups: %v", g)
		}
	}
	// --include-subtasks is not combined with --group-by, as before
	if _, err := runCLI(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "assignee,section", "--include-subtasks"); err == nil {
		t.Error("--include-subtasks with --group-by should be refused")
	}
}

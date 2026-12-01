package desk

import (
	"strings"
	"testing"
)

func TestWho(t *testing.T) {
	for _, tc := range []struct {
		by string
		ai bool
	}{
		{ByTUI, false}, {ByCLI, false}, {ByCLIAgent, true}, {ByMCP, true},
		{ByMCPClient("claude-code"), true}, {ByMCPClient(" "), true}, {"mcpx", false},
	} {
		if got := IsAI(tc.by); got != tc.ai {
			t.Errorf("IsAI(%q) = %v", tc.by, got)
		}
	}
	if ByMCPClient("claude-code") != "mcp:claude-code" || ByMCPClient("") != ByMCP {
		t.Error("ByMCPClient")
	}
}

func TestChecks(t *testing.T) {
	s := func(v string) *string { return &v }
	for _, tc := range []struct {
		name string
		err  error
		bad  bool
	}{
		{"name", NewTask{Name: "a"}.Check(), false},
		{"blank name", NewTask{Name: " \t"}.Check(), true},
		{"dates", NewTask{Name: "a", StartOn: "2026-12-01", DueOn: "2026-12-02"}.Check(), false},
		{"start without due", NewTask{Name: "a", StartOn: "2026-12-01"}.Check(), true},
		{"start after due", NewTask{Name: "a", StartOn: "2026-12-03", DueOn: "2026-12-02"}.Check(), true},
		{"not a date", NewTask{Name: "a", DueOn: "明日"}.Check(), true},
		{"change name", TaskChanges{Name: s("b")}.Check("", ""), false},
		{"blank new name", TaskChanges{Name: s("")}.Check("", ""), true},
		{"clear due under a start", TaskChanges{DueOn: s("")}.Check("2026-12-01", "2026-12-02"), true},
		{"clear both", TaskChanges{DueOn: s(""), StartOn: s("")}.Check("2026-12-01", "2026-12-02"), false},
		{"project", NewProject{Name: "p"}.Check(), false},
		{"blank project", NewProject{}.Check(), true},
		{"rename project", ProjectChanges{Name: s("")}.Check(), true},
		{"section", CheckSectionName("s"), false},
	} {
		if (tc.err != nil) != tc.bad {
			t.Errorf("%s: %v", tc.name, tc.err)
		}
	}
	if !(TaskChanges{ReadChangedAt: "x"}).Empty() || (TaskChanges{Completed: new(bool)}).Empty() {
		t.Error("Empty")
	}
}

func TestCLIActor(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{nil, ByCLI},
		{map[string]string{"ASAGAO_ACTOR": "agent"}, ByCLIAgent},
		{map[string]string{"ASAGAO_ACTOR": " Agent "}, ByCLIAgent},
		{map[string]string{"CLAUDECODE": "1"}, ByCLIAgent},
		{map[string]string{"CLAUDECODE": "0"}, ByCLI},
		{map[string]string{"CLAUDECODE": "1", "ASAGAO_ACTOR": "cli"}, ByCLI},
		{map[string]string{"ASAGAO_ACTOR": "something"}, ByCLI},
	} {
		if got := CLIActor(func(k string) string { return c.env[k] }); got != c.want {
			t.Errorf("CLIActor(%v) = %q, want %q", c.env, got, c.want)
		}
	}
}

func TestKeptNotes(t *testing.T) {
	same := Kept{SentName: "a", Name: "a", SentNotesMD: "x", NotesMD: "x", SentDueOn: "2026-12-01", DueOn: "2026-12-01"}
	if same.Changed() || KeptNotes(same) != "" {
		t.Fatalf("nothing changed: %q", KeptNotes(same))
	}
	k := same
	k.NotesMD, k.DueOn, k.Completed = "書き戻した B", "2026-12-24", true
	got := KeptNotes(k)
	for _, want := range []string{"書き戻した B", "期日: 2026-12-24（Asana: 2026-12-01）", "完了: 完了（Asana: 未完了）"} {
		if !strings.Contains(got, want) {
			t.Errorf("KeptNotes = %q, want %q in it", got, want)
		}
	}
	k = same
	k.NotesMD, k.StartOn = "", "2026-11-30"
	if got := KeptNotes(k); !strings.Contains(got, "手元では消しました") || !strings.Contains(got, "開始日: 2026-11-30（Asana: なし）") {
		t.Errorf("KeptNotes = %q", got)
	}
}

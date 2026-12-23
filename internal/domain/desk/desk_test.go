package desk

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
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
		{"change name", TaskChanges{Name: s("b")}.Check("", "", ""), false},
		{"blank new name", TaskChanges{Name: s("")}.Check("", "", ""), true},
		{"clear due under a start", TaskChanges{DueOn: s("")}.Check("2026-12-01", "2026-12-02", ""), true},
		{"clear both", TaskChanges{DueOn: s(""), StartOn: s("")}.Check("2026-12-01", "2026-12-02", ""), false},
		// Issue #293: a local task is a task or a milestone, and a milestone has no start date.
		{"milestone", NewTask{Name: "a", Subtype: "milestone", DueOn: "2026-12-02"}.Check(), false},
		{"default_task", NewTask{Name: "a", Subtype: "default_task"}.Check(), false},
		{"approval", NewTask{Name: "a", Subtype: "approval"}.Check(), true},
		{"custom", NewTask{Name: "a", Subtype: "custom"}.Check(), true},
		{"milestone with a start", NewTask{Name: "a", Subtype: "milestone", StartOn: "2026-12-01", DueOn: "2026-12-02"}.Check(), true},
		{"make a milestone", TaskChanges{Subtype: s("milestone")}.Check("", "2026-12-02", "default_task"), false},
		{"make an approval", TaskChanges{Subtype: s("approval")}.Check("", "", "default_task"), true},
		{"start on a milestone", TaskChanges{StartOn: s("2026-12-01")}.Check("", "2026-12-02", "milestone"), true},
		{"milestone of a task with a start", TaskChanges{Subtype: s("milestone")}.Check("2026-12-01", "2026-12-02", "default_task"), true},
		{"milestone, start cleared", TaskChanges{Subtype: s("milestone"), StartOn: s("")}.Check("2026-12-01", "2026-12-02", "default_task"), false},
		{"rename a milestone", TaskChanges{Name: s("b")}.Check("", "", "milestone"), false},
		{"project", NewProject{Name: "p"}.Check(), false},
		{"blank project", NewProject{}.Check(), true},
		{"rename project", ProjectChanges{Name: s("")}.Check(), true},
		{"section", CheckSectionName("s"), false},
		// a name is one line, however the line is broken
		{"task of two lines", NewTask{Name: "a\nb"}.Check(), true},
		{"renamed to two lines", TaskChanges{Name: s("a\r\nb")}.CheckText(), true},
		{"project of two lines", NewProject{Name: "a\u2028b"}.Check(), true},
		{"project renamed to two lines", ProjectChanges{Name: s("a\u0085b")}.Check(), true},
		{"section of two lines", CheckSectionName("a\rb"), true},
		{"a break at the end", CheckSectionName("a\n"), true},
		{"notes of two lines", NewTask{Name: "a", NotesMD: "b\nc"}.Check(), false},
	} {
		if (tc.err != nil) != tc.bad {
			t.Errorf("%s: %v", tc.name, tc.err)
		}
	}
	if !(TaskChanges{ReadChangedAt: "x"}).Empty() || (TaskChanges{Completed: new(bool)}).Empty() ||
		(TaskChanges{Subtype: s("milestone")}).Empty() {
		t.Error("Empty")
	}
}

// Names and texts have a limit, in characters (#115): exactly the limit is fine, one
// more is not, for every place a name or a text is written.
func TestChecksLimits(t *testing.T) {
	s := func(v string) *string { return &v }
	name, longName := strings.Repeat("名", MaxNameLen), strings.Repeat("名", MaxNameLen+1)
	text, longText := strings.Repeat("あ", MaxTextLen), strings.Repeat("a", MaxTextLen+1)
	for _, tc := range []struct {
		name string
		err  error
		bad  bool
	}{
		{"task name at the limit", NewTask{Name: name}.Check(), false},
		{"task name over", NewTask{Name: longName}.Check(), true},
		{"task notes at the limit", NewTask{Name: "a", NotesMD: text}.Check(), false},
		{"task notes over", NewTask{Name: "a", NotesMD: longText}.Check(), true},
		{"renamed task over", TaskChanges{Name: s(longName)}.Check("", "", ""), true},
		{"task notes changed over", TaskChanges{NotesMD: s(longText)}.Check("", "", ""), true},
		{"CheckText name over", TaskChanges{Name: s(longName)}.CheckText(), true},
		{"CheckText notes over", TaskChanges{NotesMD: s(longText)}.CheckText(), true},
		{"CheckText at the limits", TaskChanges{Name: s(name), NotesMD: s(text)}.CheckText(), false},
		{"project name over", NewProject{Name: longName}.Check(), true},
		{"project notes over", NewProject{Name: "p", NotesMD: longText}.Check(), true},
		{"renamed project over", ProjectChanges{Name: s(longName)}.Check(), true},
		{"project notes changed over", ProjectChanges{NotesMD: s(longText)}.Check(), true},
		{"project renamed, notes over", ProjectChanges{Name: s("p"), NotesMD: s(longText)}.Check(), true},
		{"section over", CheckSectionName(longName), true},
		{"section at the limit", CheckSectionName(name), false},
		{"comment at the limit", CheckComment(text), false},
		{"comment over", CheckComment(longText), true},
	} {
		if (tc.err != nil) != tc.bad {
			t.Errorf("%s: %v", tc.name, tc.err)
		}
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
		{map[string]string{"ASAGAO_ACTOR": "cli"}, ByCLI},
		{map[string]string{"ASAGAO_ACTOR": "human"}, ByCLI},
		// An agent cannot write as a person by asking for it (#115).
		{map[string]string{"CLAUDECODE": "1", "ASAGAO_ACTOR": "cli"}, ByCLIAgent},
		{map[string]string{"CLAUDECODE": "1", "ASAGAO_ACTOR": "human"}, ByCLIAgent},
		{map[string]string{"GEMINI_CLI": "1", "ASAGAO_ACTOR": " User "}, ByCLIAgent},
		{map[string]string{"ASAGAO_ACTOR": "something"}, ByCLI},
	} {
		if got := CLIActor(func(k string) string { return c.env[k] }); got != c.want {
			t.Errorf("CLIActor(%v) = %q, want %q", c.env, got, c.want)
		}
	}
}

func TestKeptNotes(t *testing.T) {
	same := Kept{SentName: "a", Name: "a", SentNotesMD: "x", NotesMD: "x", SentDueOn: "2026-12-01", DueOn: "2026-12-01"}
	if same.Changed() || KeptNotes(i18n.Ja, same) != "" {
		t.Fatalf("nothing changed: %q", KeptNotes(i18n.Ja, same))
	}
	k := same
	k.NotesMD, k.DueOn, k.Completed = "書き戻した B", "2026-12-24", true
	got := KeptNotes(i18n.Ja, k)
	for _, want := range []string{"書き戻した B", "期日: 2026-12-24（Asana: 2026-12-01）", "完了: 完了（Asana: 未完了）"} {
		if !strings.Contains(got, want) {
			t.Errorf("KeptNotes = %q, want %q in it", got, want)
		}
	}
	k = same
	k.NotesMD, k.StartOn = "", "2026-11-30"
	if got := KeptNotes(i18n.Ja, k); !strings.Contains(got, "ローカルでは消しました") || !strings.Contains(got, "開始日: 2026-11-30（Asana: なし）") {
		t.Errorf("KeptNotes = %q", got)
	}
	// the kind (Issue #293): a record sent before kinds ("") is an ordinary task
	k = same
	k.Subtype = "default_task"
	if k.Changed() {
		t.Error("an old record's kind changed")
	}
	k.Subtype = "milestone"
	if got := KeptNotes(i18n.Ja, k); !k.Changed() || !strings.Contains(got, "種類: マイルストーン（Asana: タスク）") {
		t.Errorf("KeptNotes = %q", got)
	}
}

package desk

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/i18n"
)

// Issue #296 (openspec/changes/archive/2026-12-18-desk-assignee design.md 10 章 1・3): a local task's own
// assignee, read from what the front ends give.
func TestParseAssignee(t *testing.T) {
	for in, want := range map[string]string{
		"me": "me", " ME ": "me", "agent": "agent", "Agent": "agent",
		"none": "", "NONE": "", "": "", "  ": "",
	} {
		got, err := ParseAssignee(in)
		if err != nil || got != want {
			t.Errorf("ParseAssignee(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"u2", "Partner", "1201", "any", "me,agent", "自分", "@me"} {
		if _, err := ParseAssignee(in); !errors.Is(err, ErrAssignee) {
			t.Errorf("ParseAssignee(%q) = %v, want ErrAssignee", in, err)
		}
	}
}

// A refused assignee is said back on one line, without terminal control characters, and
// cut to 40 characters (a 1 KiB string is not echoed whole).
func TestParseAssigneeEchoAttack(t *testing.T) {
	long := strings.Repeat("あ", 1024)
	_, err := ParseAssignee(long)
	if !errors.Is(err, ErrAssignee) {
		t.Fatalf("1 KiB: %v", err)
	}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		msg := i18n.Message(l, err)
		if n := strings.Count(msg, "あ"); n != maxAssigneeEcho {
			t.Errorf("%v: echoed %d characters, want %d: %q", l, n, maxAssigneeEcho, msg)
		}
	}
	_, err = ParseAssignee("x\x1b]0;title\x07\nfake\r\tline‮")
	if !errors.Is(err, ErrAssignee) {
		t.Fatalf("control: %v", err)
	}
	msg := i18n.Message(i18n.En, err)
	if strings.ContainsAny(msg, "\x1b\x07\n\r\t‮") || !utf8.ValidString(msg) {
		t.Errorf("control characters echoed: %q", msg)
	}
	if !strings.Contains(msg, "me, agent or none only") {
		t.Errorf("English: %q", msg)
	}
}

// design.md 2.2: an assignee not given is the writer's.
func TestDefaultAssignee(t *testing.T) {
	for by, want := range map[string]string{
		ByTUI: "me", ByCLI: "me", ByCLIAgent: "agent", ByMCP: "agent", "mcp:claude-code": "agent",
		BySystem: "", "": "",
	} {
		if got := DefaultAssignee(by); got != want {
			t.Errorf("DefaultAssignee(%q) = %q, want %q", by, got, want)
		}
	}
	for _, c := range []struct {
		assignee, by, want string
	}{
		{"", "mcp:x", "agent"},
		{"", ByTUI, "me"},
		{"me", "mcp:x", "me"},
		{"none", ByTUI, ""},
		{"agent", ByTUI, "agent"},
	} {
		if got := (NewTask{Assignee: c.assignee}).AssigneeFor(c.by); got != c.want {
			t.Errorf("AssigneeFor(%q, %q) = %q, want %q", c.assignee, c.by, got, c.want)
		}
	}
	if err := (NewTask{Name: "x", Assignee: "Partner"}).Check(); !errors.Is(err, ErrAssignee) {
		t.Errorf("NewTask.Check with a person: %v", err)
	}
	p := "u2"
	if err := (TaskChanges{Assignee: &p}).CheckText(); !errors.Is(err, ErrAssignee) {
		t.Errorf("TaskChanges.CheckText with a person: %v", err)
	}
}

// design.md 4.1 (案 B) and 4.2: what an agent may not do to the user's task.
func TestCheckAgentWrite(t *testing.T) {
	const ai = "mcp:claude-code"
	me, agent, none := "me", "agent", ""
	byAI := Guarded{Assignee: me, AssigneeBy: ai}
	waited := Guarded{Assignee: me, AssigneeBy: ByTUI, OpenDependents: 1}
	free := Guarded{Assignee: me, AssigneeBy: ByTUI}
	for _, c := range []struct {
		name    string
		by      string
		t       Guarded
		w       AgentWrite
		refused bool
	}{
		{"AI completes a task AI gave the user", ai, byAI, AgentWrite{Complete: true}, true},
		{"AI deletes it", ai, byAI, AgentWrite{Delete: true}, true},
		{"AI sends it", ai, byAI, AgentWrite{Send: true}, true},
		{"AI takes it (agent)", ai, byAI, AgentWrite{Assignee: &agent}, true},
		{"AI unassigns it", ai, byAI, AgentWrite{Assignee: &none}, true},
		{"AI gives it to the user again", ai, byAI, AgentWrite{Assignee: &me}, false},
		{"AI renames it (nothing guarded)", ai, byAI, AgentWrite{}, false},
		{"AI completes one already completed", ai, Guarded{Assignee: me, AssigneeBy: ai, Completed: true}, AgentWrite{Complete: true}, false},
		{"AI completes a user's task waited on", ai, waited, AgentWrite{Complete: true}, true},
		{"AI deletes a user's task waited on", ai, waited, AgentWrite{Delete: true}, true},
		{"AI completes a user's task nobody waits on", ai, free, AgentWrite{Complete: true}, false},
		{"AI deletes a user's task nobody waits on", ai, free, AgentWrite{Delete: true}, false},
		{"AI completes its own", ai, Guarded{Assignee: agent, AssigneeBy: ai, OpenDependents: 3}, AgentWrite{Complete: true}, false},
		{"AI CLI completes it", ByCLIAgent, byAI, AgentWrite{Complete: true}, true},
		{"the TUI completes it", ByTUI, byAI, AgentWrite{Complete: true, Delete: true, Send: true, Assignee: &none}, false},
		{"the CLI deletes it", ByCLI, waited, AgentWrite{Delete: true}, false},
	} {
		err := CheckAgentWrite(c.by, c.t, c.w)
		if c.refused != errors.Is(err, ErrProtected) {
			t.Errorf("%s: %v (refused %v)", c.name, err, c.refused)
		}
	}
	err := CheckAgentWrite(ai, byAI, AgentWrite{Delete: true})
	if msg := i18n.Message(i18n.Ja, err); !strings.Contains(msg, "asagao task list --where local --assignee me --blocking-agent") {
		t.Errorf("the refusal says what to do next: %q", msg)
	}
}

// design.md 4.2: agents may have made at most 200 incomplete tasks the user's.
func TestCheckAgentAssignedMe(t *testing.T) {
	if err := CheckAgentAssignedMe("mcp:x", MaxAgentAssignedMe-1); err != nil {
		t.Errorf("199: %v", err)
	}
	if err := CheckAgentAssignedMe("mcp:x", MaxAgentAssignedMe); !errors.Is(err, ErrAgentAssignedMe) {
		t.Errorf("200: %v", err)
	}
	if err := CheckAgentAssignedMe(ByTUI, 10*MaxAgentAssignedMe); err != nil {
		t.Errorf("the user is not counted: %v", err)
	}
}

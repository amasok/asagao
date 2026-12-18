package format

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// A local task's own assignee in the text (Issue #296, design.md 5.4).
func TestLocalAssigneeBadge(t *testing.T) {
	for a, want := range map[string]string{"me": "@自分", "agent": "@AI", "": "", "Partner": ""} {
		if got := LocalAssigneeBadge(i18n.Ja, readmodel.TaskSummary{LocalAssignee: a}); got != want {
			t.Errorf("%q: %q, want %q", a, got, want)
		}
	}
	if got := LocalAssigneeBadge(i18n.En, readmodel.TaskSummary{LocalAssignee: "me"}); got != "@me" {
		t.Errorf("English me: %q", got)
	}
}

// Who decided it is a writer's string from the store: on one line, without control
// characters, at most 40 characters.
func TestLocalAssigneeLineAttack(t *testing.T) {
	ts := readmodel.TaskSummary{LocalAssignee: "me", LocalAssigneeBy: "cli", LocalAssigneeAt: "2026-12-18T01:02:03Z"}
	if got := LocalAssigneeLine(i18n.Ja, ts, time.UTC); got != "自分（cli が 2026-12-18 01:02 に決めた）" {
		t.Errorf("line: %q", got)
	}
	if got := LocalAssigneeLine(i18n.Ja, readmodel.TaskSummary{}, time.UTC); got != "" {
		t.Errorf("none: %q", got)
	}
	ts = readmodel.TaskSummary{LocalAssignee: "agent",
		LocalAssigneeBy: "x\x1b]0;pwn\x07\n" + strings.Repeat("z", 1024),
		LocalAssigneeAt: "\x1b[2J" + strings.Repeat("t", 1024)}
	got := LocalAssigneeLine(i18n.En, ts, time.UTC)
	if strings.ContainsAny(got, "\x1b\x07\n\r") {
		t.Errorf("control characters: %q", got)
	}
	if n := strings.Count(got, "z"); n > maxAssigneeBy {
		t.Errorf("who: %d characters", n)
	}
	if n := strings.Count(got, "t"); n > maxAssigneeBy+2 { // (+ "at")
		t.Errorf("when: %d characters", n)
	}
}

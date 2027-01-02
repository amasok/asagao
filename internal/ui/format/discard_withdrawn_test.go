package format

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// A change into a milestone taken out before it was sent (the task has a start date in
// Asana) is told under its own heading, not as deleted in Asana, with its reason (#285).
func TestDiscardWithdrawnHeadingAndReason(t *testing.T) {
	reason := "the task has a start date (2026-12-20) in Asana, so it was not made a milestone"
	d := readmodel.Discard{Kind: outbox.KindUpdateTask, TaskGID: "1", TaskName: "Plan", Reason: reason,
		Payload: map[string]any{"resource_subtype": "milestone"}}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		if h := DiscardHeading(l, d); h != DiscardWithdrawnNotice(l) || h == DiscardNotice(l) {
			t.Errorf("%v: heading %q", l, h)
		}
		if line := DiscardLine(l, d); !strings.Contains(line, reason) {
			t.Errorf("%v: line %q lacks the reason", l, line)
		}
	}
	// a start date taken out (of a task's or a project's update), a custom type
	for _, w := range []readmodel.Discard{
		{Kind: outbox.KindUpdateTask, Reason: "r", Payload: map[string]any{"start_on": "2026-12-01"}},
		{Kind: outbox.KindUpdateProject, Reason: "r", Payload: map[string]any{"start_on": "2026-12-01"}},
		{Kind: outbox.KindUpdateTask, Reason: "r", Payload: map[string]any{"resource_subtype": "custom", "custom_type": "1", "custom_type_status_option": "2"}},
		// a move under a task Asana did not take
		{Kind: outbox.KindSetParent, Reason: readmodel.DiscardReasonParentNotMade(i18n.Ja, "P"), Payload: map[string]any{"parent": "local:1"}},
		{Kind: outbox.KindSetParent, Reason: readmodel.DiscardReasonParentNotMade(i18n.En, "P"), Payload: map[string]any{"parent": "local:1"}},
		// a move of a task Asana did not take (Issue #472)
		{Kind: outbox.KindSetParent, Reason: readmodel.DiscardReasonMovedNotMade(i18n.Ja, "P"), Payload: map[string]any{"parent": "1"}},
	} {
		if !w.Withdrawn() || DiscardGroup(w) != 3 {
			t.Errorf("%+v not told as withdrawn", w)
		}
	}
	// what was deleted in Asana stays under the deletion's heading, without the reason
	gone := d
	gone.Reason = readmodel.DiscardReasonDeletedInAsana(i18n.En, "404 Not Found")
	if DiscardHeading(i18n.Ja, gone) != DiscardNotice(i18n.Ja) || strings.Contains(DiscardLine(i18n.Ja, gone), "404") {
		t.Errorf("gone: %q %q", DiscardHeading(i18n.Ja, gone), DiscardLine(i18n.Ja, gone))
	}
	// a reason with control characters and line breaks is shown on one safe line
	d.Reason = "a\x1b[31mb\nc"
	if line := DiscardLine(i18n.En, d); strings.ContainsAny(line, "\x1b\n") {
		t.Errorf("unsafe line %q", line)
	}
}

// What the desk cannot hold of a refused task says so, and whose it was (Issue #472): the
// summary with the names, safe to show whatever they hold.
func TestDiscardNotKeptLine(t *testing.T) {
	d := readmodel.Discard{Kind: outbox.KindUpdateTask, TaskName: "子", Summary: "担当者の変更 (佐藤\x1b[31m 花子)",
		Reason: readmodel.DiscardReasonNotKept(i18n.Ja, "子"), Payload: map[string]any{"assignee": "1"}}
	line := DiscardLine(i18n.Ja, d)
	if !strings.Contains(line, "花子") || !strings.Contains(line, "ローカルには置けません (タスク: 子)") || strings.Contains(line, "\x1b") {
		t.Errorf("line %q", line)
	}
}

// GitHub's changes and the codes are never told as withdrawn.
func TestDiscardWithdrawnExcludes(t *testing.T) {
	for _, d := range []readmodel.Discard{
		{Place: outbox.PlaceGitHub, Reason: "item gone"},
		{Reason: readmodel.DiscardReasonReset},
		{Reason: readmodel.DiscardReasonGitHubLoggedOut},
		{Reason: readmodel.DiscardReasonDeletedInAsana(i18n.Ja, "x")},
		{Kind: outbox.KindSetCustomField, Reason: readmodel.DiscardReasonBeforeChanged(i18n.En) + " x"},
		{},
		// the user's own start date on a task deleted in Asana
		{Kind: outbox.KindUpdateTask, Reason: readmodel.DiscardReasonDeletedInAsana(i18n.En, "404"), Payload: map[string]any{"start_on": "2026-12-01"}},
		// a name change, or a start date with the name: not what a withdrawal records
		{Kind: outbox.KindUpdateTask, Reason: "deleted", Payload: map[string]any{"name": "x"}},
		{Kind: outbox.KindUpdateTask, Reason: "x", Payload: map[string]any{"start_on": "2026-12-01", "name": "x"}},
		{Kind: outbox.KindUpdateTask, Reason: "x", Payload: map[string]any{"start_on": "2026-12-01", "resource_subtype": "milestone"}},
		// a move under a task that is gone from Asana
		{Kind: outbox.KindSetParent, Reason: "the parent was not found in Asana", Payload: map[string]any{"parent": "1"}},
		{Kind: outbox.KindCreateTask, Reason: "x", Payload: map[string]any{"start_on": "2026-12-01"}},
	} {
		if d.Withdrawn() || DiscardGroup(d) == 3 {
			t.Errorf("%+v told as withdrawn", d)
		}
	}
}

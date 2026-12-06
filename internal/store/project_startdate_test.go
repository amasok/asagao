package store

import (
	"context"
	"testing"
)

// #178: taking a project's start date out of an entry being sent (a 402) puts back the
// start date the entry had replaced, but keeps what an edit queued meanwhile (a second
// entry, as the first one is "sending" and no longer folded into) shows in the cache.
func TestWithdrawProjectStartOnKeepsLaterEdit(t *testing.T) {
	ctx := context.Background()
	s := projectStore(t)
	must(t, s.UpdateProjectLocal(ctx, "p1", map[string]any{"start_on": "2026-12-01", "color": "dark-green"}, testNow))
	ops, err := s.PendingOps(ctx)
	must(t, err)
	if len(ops) != 1 {
		t.Fatalf("ops = %+v", ops)
	}
	first := ops[0].ID
	if ok, err := s.BeginSend(ctx, first, testNow); err != nil || !ok {
		t.Fatalf("begin send: %v %v", ok, err)
	}
	// Edited again while the first entry is being sent: a second entry.
	must(t, s.UpdateProjectLocal(ctx, "p1", map[string]any{"start_on": "2026-12-05", "notes": "後の説明",
		"html_notes": "<body>後の説明</body>"}, testNow))

	rest, d, err := s.WithdrawStartOn(ctx, first, "plan", testNow)
	must(t, err)
	if rest == nil || rest.Payload["color"] != "dark-green" || rest.Payload["start_on"] != nil {
		t.Fatalf("rest = %+v", rest)
	}
	if d.Payload["start_on"] != "2026-12-01" || d.TaskName != "A 開発" {
		t.Fatalf("discard = %+v", d)
	}
	o, err := s.ProjectOverview(ctx, "p1")
	must(t, err)
	if o.StartOn != "2026-12-05" || o.Notes != "後の説明" || o.Color != "dark-green" {
		t.Fatalf("cache after the withdrawal: start %q notes %q color %q", o.StartOn, o.Notes, o.Color)
	}

	// Without a later edit, the start date goes back to what Asana has.
	s2 := projectStore(t)
	must(t, s2.UpdateProjectLocal(ctx, "p1", map[string]any{"start_on": "2026-12-01", "color": "dark-green"}, testNow))
	ops, _ = s2.PendingOps(ctx)
	_, _ = s2.BeginSend(ctx, ops[0].ID, testNow)
	_, _, err = s2.WithdrawStartOn(ctx, ops[0].ID, "plan", testNow)
	must(t, err)
	if o, _ := s2.ProjectOverview(ctx, "p1"); o.StartOn != "" || o.Color != "dark-green" {
		t.Fatalf("cache after the withdrawal: start %q color %q", o.StartOn, o.Color)
	}
}

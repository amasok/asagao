package mcpserver

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
)

// queueGitHubFieldOp queues a change of a GitHub item's field (the provider of the test
// sends nothing) and returns its id.
func queueGitHubFieldOp(t *testing.T, s *Server, st *store.Store) int64 {
	t.Helper()
	cs := connect(t, s)
	var out WriteOutput
	call(t, cs, "update_task", map[string]any{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"Status": "Done"}}, &out)
	ops, err := st.ListOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range ops {
		if op.Kind == outbox.KindGitHubSetField {
			return op.ID
		}
	}
	t.Fatalf("no field change queued: %+v %+v", out, ops)
	return 0
}

func opState(t *testing.T, st *store.Store, id int64) outbox.State {
	t.Helper()
	op, err := st.GetOp(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return op.State
}

// keep_local of a GitHub field's conflict counts as a field write, and is refused at the
// bound with the entry left as a conflict (#149).
func TestResolveOutboxKeepLocalGitHubCounted(t *testing.T) {
	gh := &ghProvider{}
	s, st := projectsServer(t, gh)
	id := queueGitHubFieldOp(t, s, st)
	ctx := context.Background()
	op, err := st.GetOp(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	p, err := outbox.PayloadOf[outbox.GitHubSetField](*op)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.MarkGitHubOpConflict(ctx, id, p.Value, map[string]any{"value": "x"}); err != nil {
		t.Fatal(err)
	}
	if opState(t, st, id) != store.OpConflict {
		t.Fatal("not a conflict")
	}
	before := len(s.githubFieldWrites.calls)
	// at the bound: refused, still a conflict, nothing pushed
	if !s.githubFieldWrites.takeN(s.Now(), githubFieldWritesPerHour, githubFieldWritesPerHour-before) {
		t.Fatal("fill")
	}
	pushes := gh.pushes
	_, _, err = s.resolveOutbox(ctx, nil, ResolveOutboxInput{ID: id, Action: "keep_local"})
	if err == nil || !strings.Contains(err.Error(), "1 時間に GitHub に書ける回数") {
		t.Fatalf("keep_local over the bound: %v", err)
	}
	if opState(t, st, id) != store.OpConflict || gh.pushes != pushes {
		t.Errorf("state %v, pushes %d->%d", opState(t, st, id), pushes, gh.pushes)
	}
	// keep_remote and discard count nothing: they go through at the bound
	if _, _, err := s.resolveOutbox(ctx, nil, ResolveOutboxInput{ID: id, Action: "discard"}); err != nil {
		t.Errorf("discard at the bound: %v", err)
	}
}

// With room, keep_local takes exactly one of the hour's field writes.
func TestResolveOutboxKeepLocalTakesOne(t *testing.T) {
	gh := &ghProvider{}
	s, st := projectsServer(t, gh)
	id := queueGitHubFieldOp(t, s, st)
	ctx := context.Background()
	op, _ := st.GetOp(ctx, id)
	p, _ := outbox.PayloadOf[outbox.GitHubSetField](*op)
	if err := st.MarkGitHubOpConflict(ctx, id, p.Value, map[string]any{"value": "x"}); err != nil {
		t.Fatal(err)
	}
	before := len(s.githubFieldWrites.calls)
	if _, _, err := s.resolveOutbox(ctx, nil, ResolveOutboxInput{ID: id, Action: "keep_local"}); err != nil {
		t.Fatal(err)
	}
	if n := len(s.githubFieldWrites.calls); n != before+1 {
		t.Errorf("field writes %d -> %d", before, n)
	}
}

// A retry of a GitHub create counts in githubSends and is refused at its bound with that
// message; the count is given back when the entry's state does not fit (not failed).
func TestResolveOutboxRetryGitHubCreate(t *testing.T) {
	s, st, gh, ctx, g := sendToGitHubEnv(t)
	in := SendToGitHubInput{GID: g, Project: "amasok/1", Status: "Todo"}
	dry := dryRunToGitHub(t, s, ctx, in)
	in.Confirm = dry.Confirm
	if _, _, err := s.sendToGitHub(ctx, nil, in); err != nil {
		t.Fatal(err)
	}
	ops, err := st.PendingGitHubOps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	for _, op := range ops {
		if op.Kind == outbox.KindGitHubCreateDraft {
			id = op.ID
		}
	}
	if id == 0 {
		t.Fatalf("no create queued: %+v", ops)
	}
	used := githubSendsUsed(s)

	// not failed (pending): the retry is refused for its state, and the count is given back
	_, _, err = s.resolveOutbox(ctx, nil, ResolveOutboxInput{ID: id, Action: "retry"})
	if err == nil {
		t.Fatal("retry of a pending entry")
	}
	if n := githubSendsUsed(s); n != used {
		t.Errorf("the count was not given back: %d -> %d", used, n)
	}
	// keep_local of a non-conflict: same
	if _, _, err = s.resolveOutbox(ctx, nil, ResolveOutboxInput{ID: id, Action: "keep_local"}); err == nil {
		t.Fatal("keep_local of a pending entry")
	}
	if n := githubSendsUsed(s); n != used {
		t.Errorf("keep_local: not given back: %d -> %d", used, n)
	}

	if err := st.MarkGitHubOpFailed(ctx, id, "boom"); err != nil {
		t.Fatal(err)
	}
	// the field writes' bound is not touched by a create
	fw := len(s.githubFieldWrites.calls)
	if _, _, err := s.resolveOutbox(ctx, nil, ResolveOutboxInput{ID: id, Action: "retry"}); err != nil {
		t.Fatal(err)
	}
	if n := githubSendsUsed(s); n != used+1 || len(s.githubFieldWrites.calls) != fw {
		t.Errorf("sends %d -> %d, field writes %d -> %d", used, n, fw, len(s.githubFieldWrites.calls))
	}

	// at the bound
	if err := st.MarkGitHubOpFailed(ctx, id, "boom"); err != nil {
		t.Fatal(err)
	}
	if !s.githubSends.takeN(s.Now(), githubSendsPerHour, githubSendsPerHour-githubSendsUsed(s)) {
		t.Fatal("fill")
	}
	pushes := gh.pushes
	_, _, err = s.resolveOutbox(ctx, nil, ResolveOutboxInput{ID: id, Action: "retry"})
	if err == nil || !strings.Contains(err.Error(), "1 時間に GitHub に送れる回数") {
		t.Fatalf("retry over the bound: %v", err)
	}
	if opState(t, st, id) != store.OpFailed || gh.pushes != pushes {
		t.Errorf("state %v, pushes %d->%d", opState(t, st, id), pushes, gh.pushes)
	}
}

// A field change's retry that fails on its state gives its field write back, and an
// Asana entry's retry goes through even when both GitHub bounds are used up.
func TestResolveOutboxRetryGivesBackAndAsanaFree(t *testing.T) {
	gh := &ghProvider{}
	s, st := projectsServer(t, gh)
	id := queueGitHubFieldOp(t, s, st)
	ctx := context.Background()
	before := len(s.githubFieldWrites.calls)
	if _, _, err := s.resolveOutbox(ctx, nil, ResolveOutboxInput{ID: id, Action: "retry"}); err == nil {
		t.Fatal("retry of a pending entry")
	}
	if n := len(s.githubFieldWrites.calls); n != before {
		t.Errorf("not given back: %d -> %d", before, n)
	}
	// unknown id: an error, nothing counted
	if _, _, err := s.resolveOutbox(ctx, nil, ResolveOutboxInput{ID: 99999, Action: "retry"}); err == nil {
		t.Fatal("unknown id")
	}
	if n := len(s.githubFieldWrites.calls); n != before {
		t.Errorf("unknown id counted: %d -> %d", before, n)
	}

	// both bounds used up
	s.githubFieldWrites.takeN(s.Now(), githubFieldWritesPerHour, githubFieldWritesPerHour-len(s.githubFieldWrites.calls))
	s.githubSends.takeN(s.Now(), githubSendsPerHour, githubSendsPerHour-githubSendsUsed(s))

	// an Asana entry: queued with the cache only, then failed
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "renamed"}, testNow); err != nil {
		t.Fatal(err)
	}
	ops, _ := st.ListOps(ctx)
	var asana *store.Op
	for i := range ops {
		if ops[i].Place != outbox.PlaceGitHub {
			asana = &ops[i]
		}
	}
	if asana == nil {
		t.Fatal("no Asana entry")
	}
	if err := st.MarkOpFailed(ctx, asana.ID, errors.New("boom")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.resolveOutbox(ctx, nil, ResolveOutboxInput{ID: asana.ID, Action: "retry"}); err != nil &&
		strings.Contains(err.Error(), "GitHub") {
		t.Errorf("an Asana retry hit GitHub's bound: %v", err)
	}
}

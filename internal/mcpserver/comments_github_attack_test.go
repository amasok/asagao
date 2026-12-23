package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
)

// One confirm used by many calls at once queues one comment.
func TestGitHubCommentAttackConfirmAtOnce(t *testing.T) {
	s, st, _, ctx := githubCommentServer(t)
	dry := dryRunGitHubComment(t, s, ctx, "gh:PVTI_1", "x")
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := context.WithValue(context.Background(), actorKey{}, "mcp:claude-code")
			if _, _, err := s.addComment(c, nil, AddCommentInput{GID: "gh:PVTI_1", Text: "x", Confirm: &dry.Confirm}); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if n := len(githubCommentsQueued(t, st)); ok != 1 || n != 1 {
		t.Errorf("%d succeeded, %d queued", ok, n)
	}
}

// --pull-only queues and sends nothing; an error of a bad text carries no control
// characters; the marker is in no result.
func TestGitHubCommentAttackPullOnlyAndOutputs(t *testing.T) {
	s, st, gh, ctx := githubCommentServer(t)
	s.PullOnly = true
	dry := dryRunGitHubComment(t, s, ctx, "gh:PVTI_1", "本文")
	_, out, err := s.addComment(ctx, nil, AddCommentInput{GID: "gh:PVTI_1", Text: "本文", Confirm: &dry.Confirm})
	if err != nil {
		t.Fatal(err)
	}
	q := githubCommentsQueued(t, st)
	if len(q) != 1 || gh.pushes != 0 {
		t.Fatalf("queued %d, pushes %d", len(q), gh.pushes)
	}
	cs := connect(t, s)
	res := call(t, cs, "sync_status", map[string]any{}, nil)
	for name, v := range map[string]any{"add_comment": out, "sync_status": res} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "asagao:send") || strings.Contains(string(b), q[0].Marker) {
			t.Errorf("%s shows the marker: %s", name, b)
		}
	}
	if b, _ := json.Marshal(res); !strings.Contains(string(b), "github.add_comment") {
		t.Errorf("sync_status does not list it: %s", b)
	}
	if _, _, err := s.addComment(ctx, nil, AddCommentInput{GID: "gh:PVTI_1", Text: "a\x1b]0;x\x07", DryRun: true}); err == nil || strings.ContainsAny(err.Error(), "\x1b\x07") {
		t.Errorf("control characters: %v", err)
	}
}

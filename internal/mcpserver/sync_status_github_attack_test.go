package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/wire"
)

// GitHub not in use: sync_status has no "providers" at all (the field is not there, not
// an empty list), whatever else it says.
func TestAttackSyncStatusWithoutGitHubHasNoProviders(t *testing.T) {
	st := seed(t)
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	var status SyncStatusOutput
	res := call(t, cs, "sync_status", nil, &status)
	if status.Providers != nil {
		t.Errorf("providers = %+v", status.Providers)
	}
	b, _ := json.Marshal(res.StructuredContent)
	if strings.Contains(string(b), "providers") || strings.Contains(strings.ToLower(string(b)), "github") {
		t.Errorf("sync_status mentions GitHub: %s", b)
	}
}

// Once GitHub was synced, sync_status says so, with the error as kept and no control
// characters; after the cache is emptied (logout) it says nothing again.
func TestAttackSyncStatusShowsGitHubOnlyWhileItHasState(t *testing.T) {
	ctx := context.Background()
	st := seed(t)
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	gen, err := st.GitHubGeneration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetGitHubState(ctx, gen, map[string]string{
		"fetched_at": "2026-12-02T09:00:00Z", "last_error": "boom \x1b[31m\x07", "rate_remaining": "123"}); err != nil {
		t.Fatal(err)
	}
	var status SyncStatusOutput
	call(t, cs, "sync_status", nil, &status)
	if len(status.Providers) != 1 || status.Providers[0].Place != "github" || status.Providers[0].RateRemaining != 123 {
		t.Fatalf("providers = %+v", status.Providers)
	}
	if e := status.Providers[0].Error; strings.ContainsAny(e, "\x1b\x07") {
		t.Errorf("control characters in the error: %q", e)
	}
	if err := st.ResetGitHub(ctx); err != nil {
		t.Fatal(err)
	}
	status = SyncStatusOutput{}
	call(t, cs, "sync_status", nil, &status)
	if status.Providers != nil {
		t.Errorf("providers after the logout: %+v", status.Providers)
	}
}

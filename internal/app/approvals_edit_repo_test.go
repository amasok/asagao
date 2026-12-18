package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// An Issue's repository is changed only to one the settings watch, as a send is queued
// (desk_github.go): one only the cache knows is refused.
func TestApprovalEditRepoWatched(t *testing.T) {
	op := outbox.Op{Kind: outbox.KindGitHubCreateIssue, Payload: map[string]any{"repo": "amasok/asagao"}}
	a := &Approvals{GitHub: NewGitHubScope(nil, []string{"amasok/asagao", "Amasok/Other"}, nil)}
	for _, repo := range []string{"someone/else", "../x", ""} {
		if err := a.editField(context.Background(), nil, op, "repo", repo, map[string]any{}); err == nil {
			t.Errorf("%q taken", repo)
		}
	}
	if err := a.editField(context.Background(), nil, op, "repo", "someone/else", map[string]any{}); !errors.Is(err, ErrGitHubRepoNotWatched) {
		t.Errorf("err = %v", err)
	}
	set := map[string]any{}
	if err := a.editField(context.Background(), nil, op, "repo", " AMASOK/other ", set); err != nil || set["repo"] != "amasok/other" {
		t.Errorf("set = %v, %v", set, err)
	}
	if err := (&Approvals{}).editField(context.Background(), nil, op, "repo", "amasok/asagao", map[string]any{}); err == nil {
		t.Error("taken with no repository watched")
	}
}

package store

import (
	"context"
	"fmt"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// The approvals of GitHub's entries as GitHub's push sends them (Issue #246 段 4): the
// approvals' own methods, under the names of GitHub's cache (ghsync's Store port has only
// those), refused for an approval with no entry to GitHub.

// GitHubApprovalRecord is GetApprovalRecord for an approval with an entry to GitHub.
func (s *Store) GitHubApprovalRecord(ctx context.Context, id string) (ApprovalRecord, error) {
	r, err := s.GetApprovalRecord(ctx, id)
	if err != nil {
		return r, err
	}
	for _, op := range r.Ops {
		if op.Place == outbox.PlaceGitHub {
			return r, nil
		}
	}
	return ApprovalRecord{}, fmt.Errorf("approval %s has no entry to GitHub", id)
}

// HoldGitHubApproval is HoldApproval, for GitHub's push.
func (s *Store) HoldGitHubApproval(ctx context.Context, id, reason string) error {
	return s.HoldApproval(ctx, id, reason)
}

// FailGitHubApproval is FailApproval, for GitHub's push.
func (s *Store) FailGitHubApproval(ctx context.Context, id, reason string) error {
	return s.FailApproval(ctx, id, reason)
}

// RecordGitHubApprovalResult is RecordApprovalResult, for GitHub's push.
func (s *Store) RecordGitHubApprovalResult(ctx context.Context, id string, r ApprovalResult) error {
	return s.RecordApprovalResult(ctx, id, r)
}

// SettleGitHubApprovals is SettleApprovals, at the end of GitHub's push: the approvals
// sending are decided whatever their places (one with Asana's entries too is done once
// those are sent as well).
func (s *Store) SettleGitHubApprovals(ctx context.Context, now time.Time) ([]string, error) {
	return s.SettleApprovals(ctx, now)
}

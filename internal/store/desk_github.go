package store

import (
	"context"

	"github.com/amasok/asagao/internal/readmodel"
)

// deskTasksSentToGitHubAs are the desk tasks sent or being sent to GitHub as placeholder
// item (the task sent and its subtasks, Issue #106 段 3).
func deskTasksSentToGitHubAs(ctx context.Context, q dbQuerier, placeholder string) ([]readmodel.DeskTaskRow, error) {
	return deskRows(ctx, q, scanDeskTask, "SELECT "+deskTaskColumns+" FROM desk_tasks WHERE "+deskSentToGitHubAs("desk_tasks"),
		placeholder)
}

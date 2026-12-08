package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	idgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// githubFieldWritesPerHour bounds the changes of GitHub items' fields one MCP server
// process queues in an hour (design 9 章): an agent looping cannot flood GitHub.
const githubFieldWritesPerHour = 60

// errGitHubOnlyFields is update_task on a GitHub item with something other than its fields.
var errGitHubOnlyFields = i18n.Errorf(tErrGitHubOnlyFields)

// takeN records n calls at now, unless that would make more than limit in the hour before
// (false, nothing recorded).
func (w *callWindow) takeN(now time.Time, limit, n int) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = slices.DeleteFunc(w.calls, func(at time.Time) bool { return now.Sub(at) >= time.Hour })
	if len(w.calls)+n > limit {
		return false
	}
	for range n {
		w.calls = append(w.calls, now)
	}
	return true
}

// giveBackN forgets n calls takeN recorded at at.
func (w *callWindow) giveBackN(at time.Time, n int) {
	for range n {
		w.giveBack(at)
	}
}

// updateGitHubItem is update_task on a GitHub project item (Issue #106): its fields only,
// queued as the MCP client that called and sent to GitHub at once.
func (s *Server) updateGitHubItem(ctx context.Context, in UpdateTaskInput) (*mcp.CallToolResult, WriteOutput, error) {
	if !app.IsGitHubItemID(in.GID) {
		return nil, WriteOutput{}, app.ErrGitHubNotAnItem
	}
	if in.DryRun || in.Confirm != nil || len(in.AppendCustomFields) > 0 {
		return nil, WriteOutput{}, errGitHubFieldCall // Issue #165: Asana's custom fields only
	}
	if !onlyFields(in) {
		return nil, WriteOutput{}, errGitHubOnlyFields
	}
	if len(in.CustomFields) == 0 {
		return nil, WriteOutput{}, i18n.Errorf(tErrGitHubNothing)
	}
	changes := make([]app.GitHubFieldChange, 0, len(in.CustomFields))
	for _, name := range slices.Sorted(maps.Keys(in.CustomFields)) {
		c := app.GitHubFieldChange{Item: in.GID, Field: name}
		switch v := in.CustomFields[name].(type) {
		case nil:
			c.Clear = true
		case string:
			c.Value, c.Clear = v, v == ""
		case float64:
			c.Value = strconv.FormatFloat(v, 'f', -1, 64)
		default:
			return nil, WriteOutput{}, i18n.Errorf(tErrGitHubFieldValue, name)
		}
		changes = append(changes, c)
	}
	now := s.Now()
	if !s.githubFieldWrites.takeN(now, githubFieldWritesPerHour, len(changes)) {
		return nil, WriteOutput{}, i18n.Errorf(tGitHubWritesHour, githubFieldWritesPerHour)
	}
	by, _ := ctx.Value(actorKey{}).(string)
	if by == "" {
		by = desk.ByMCP
	}
	fields := s.usecases(ctx).GitHubFields(func() time.Time { return now }, by)
	fields.Allow = s.AllowWrite.githubAllow() // --allow-write: "gh:" fields only (Issue #188)
	q, err := fields.Set(ctx, changes)
	if na := (*WriteNotAllowedError)(nil); errors.As(err, &na) {
		// a refused call does not use up the hour's writes the allowed ones need
		s.githubFieldWrites.giveBackN(now, len(changes))
		return nil, WriteOutput{}, na
	}
	if err != nil {
		return nil, WriteOutput{}, fmt.Errorf("custom_fields: %w", err)
	}
	if !slices.ContainsFunc(q, func(r readmodel.GitHubFieldQueued) bool { return r.ID != 0 }) {
		return nil, WriteOutput{TaskGID: in.GID, Sent: true, Note: tNoteGitHubSame.In(s.Lang)}, nil
	}
	return nil, s.pushGitHub(ctx, in.GID), nil
}

// pushGitHub sends GitHub's queued changes now, saying what became of them (for item gid).
func (s *Server) pushGitHub(ctx context.Context, gid string) WriteOutput {
	pushNow := s.usecases(ctx).PushNow(s.remote().Help)
	rep := pushNow.Run(ctx, func(ctx context.Context) (app.Pusher, error) {
		return s.remote().Pusher(ctx, idgid.PlaceGitHub)
	}, app.PushTarget{})
	out := WriteOutput{TaskGID: gid}
	if rep.Result != nil {
		out.Discarded = rep.Result.Discarded
		out.Sent = rep.Err == nil && rep.Result.Held == "" && rep.Result.Remaining == 0 && rep.Result.Conflicts == 0 &&
			rep.Result.Failed == 0 && len(rep.Result.Discarded) == 0
	}
	out.Note = app.GitHubPushNote(s.Lang, rep, s.App.GitHubViaGH())
	return out
}

// onlyFields says whether in asks nothing but custom_fields.
func onlyFields(in UpdateTaskInput) bool {
	in.GID, in.CustomFields = "", nil
	got, err1 := json.Marshal(in)
	none, err2 := json.Marshal(UpdateTaskInput{})
	return err1 == nil && err2 == nil && string(got) == string(none)
}

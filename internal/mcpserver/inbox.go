package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The inbox tools: list_inbox (read) and mark_notifications (write, hidden with ReadOnly).
func (s *Server) addInboxTools(srv *mcp.Server) {
	addTool(s, srv, &mcp.Tool{Name: "list_inbox", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
		Description: "List my Asana inbox notifications (comments, assignments, mentions... on tasks) from the local cache, " +
			"newest first, with read state and the task each one is about (open it with get_task). " +
			"If notifications cannot be fetched (e.g. the login lacks the notifications:read scope), available is false, " +
			"notice says why and what the user can do, and recent lists the tasks modified in the last 7 days instead."}, s.listInbox)
	if s.ReadOnly {
		return
	}
	addTool(s, srv, &mcp.Tool{Name: "mark_notifications", Annotations: &mcp.ToolAnnotations{IdempotentHint: true, DestructiveHint: ptr(false), OpenWorldHint: ptr(true)},
		Description: "Mark inbox notifications read (read=true, the default) or unread. Pass notification gids from list_inbox, " +
			"or all=true for every notification in the cache. Queued and sent like other writes."}, s.markNotifications)
}

type ListInboxInput struct {
	Unread bool `json:"unread,omitempty" jsonschema:"only unread notifications"`
	Limit  int  `json:"limit,omitempty" jsonschema:"maximum number of notifications (default 50, at most 500)"`
}

type InboxOutput struct {
	Available     bool                     `json:"available"`
	Notice        string                   `json:"notice,omitempty"`
	Unread        int                      `json:"unread"`
	Notifications []readmodel.Notification `json:"notifications"`
	Recent        []readmodel.TaskSummary  `json:"recent,omitempty"`
}

type MarkNotificationsInput struct {
	GIDs []string `json:"gids,omitempty" jsonschema:"notification gids (from list_inbox)"`
	All  bool     `json:"all,omitempty" jsonschema:"every cached notification"`
	Read *bool    `json:"read,omitempty" jsonschema:"true = mark read (default), false = mark unread"`
}

type MarkNotificationsOutput struct {
	WriteOutput
	Changed int `json:"changed"`
}

func (s *Server) listInbox(ctx context.Context, _ *mcp.CallToolRequest, in ListInboxInput) (*mcp.CallToolResult, InboxOutput, error) {
	limit := clampLimit(in.Limit, 50)
	v, err := s.query().Inbox(ctx, in.Unread, limit, s.Now())
	if err != nil {
		return nil, InboxOutput{}, err
	}
	out := InboxOutput{Available: v.State.Available(), Notifications: v.Notifications, Unread: v.Unread, Recent: v.Recent}
	switch {
	case !out.Available:
		out.Notice = readmodel.InboxUnavailableMessage(s.Lang, v.State, s.AuthScopes)
		out.Notifications = []readmodel.Notification{}
	case v.State.WriteForbidden:
		out.Notice = readmodel.InboxReadOnlyMessage(s.Lang, s.AuthScopes)
	}
	return nil, out, nil
}

func (s *Server) markNotifications(ctx context.Context, _ *mcp.CallToolRequest, in MarkNotificationsInput) (*mcp.CallToolResult, MarkNotificationsOutput, error) {
	read := in.Read == nil || *in.Read
	gids := in.GIDs
	if in.All {
		ns, err := s.query().ListNotifications(ctx, readmodel.NotificationFilter{})
		if err != nil {
			return nil, MarkNotificationsOutput{}, err
		}
		gids = gids[:0:0]
		for _, n := range ns {
			gids = append(gids, n.GID)
		}
	} else if len(gids) == 0 {
		return nil, MarkNotificationsOutput{}, i18n.Errorf(tErrMarkWhich)
	}
	notifications := s.App.Notifications(s.Now)
	n, err := notifications.Mark(ctx, gids, read)
	if err != nil {
		return nil, MarkNotificationsOutput{}, err
	}
	if n == 0 {
		return nil, MarkNotificationsOutput{WriteOutput: WriteOutput{Sent: true, Note: tNoteNothingToChange.In(s.Lang)}}, nil
	}
	return nil, MarkNotificationsOutput{WriteOutput: s.push(ctx, ""), Changed: n}, nil
}

package sync

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func init() {
	registerOf(outbox.KindMarkNotification, handlerOf[outbox.MarkNotification]{
		send: func(s *Pusher, ctx context.Context, op outbox.Op, p outbox.MarkNotification) (outcome, error) {
			out, _, err := s.pushMarkNotification(ctx, op, p)
			return out, err
		},
		sendAlong: (*Pusher).pushMarkNotification,
	})
}

// MaxNotifications is how many notifications per workspace sync keeps (newest first).
const MaxNotifications = 100

// maxTargetFetches bounds how many notification tasks one sync fetches on their own (tasks
// not in a synced project nor assigned to the user, e.g. ones the user only follows).
const maxTargetFetches = 50

// syncInbox fetches the notifications of a workspace into the store.
func (s *Puller) syncInbox(ctx context.Context, workspaceGID string) error {
	ns, err := s.API.Notifications(ctx, workspaceGID, MaxNotifications)
	if err != nil {
		return err
	}
	return s.Store.ReplaceNotifications(ctx, workspaceGID, ns)
}

// syncInboxes fetches the notifications of every workspace. The inbox is usable when one
// workspace answered; when none did because Asana refused (no notifications:read scope,
// plan, ...), that is recorded for the front ends, which show recent updates instead, and
// the sync goes on. An invalid login or a network error stops the sync like any other
// fetch; Asana having trouble (5xx, 429) keeps the cached notifications.
func (s *Puller) syncInboxes(ctx context.Context, workspaces []model.Workspace) error {
	ok := false
	var refused readmodel.InboxState
	for _, w := range workspaces {
		s.progress("Workspace %s: inbox", w.Name)
		err := s.syncInbox(ctx, w.GID)
		switch {
		case err == nil:
			ok = true
		case model.IsUnauthorized(err) || isNetworkError(err):
			return fmt.Errorf("fetch the notifications of %s: %w", w.Name, err)
		case isRejected(err):
			if refused.Status == "" {
				refused = inboxStateFor(err)
			}
		case isTemporary(err):
		default:
			return err
		}
	}
	switch {
	case ok:
		if err := s.Store.SetInboxState(ctx, readmodel.InboxState{Status: readmodel.InboxOK}); err != nil {
			return err
		}
	case refused.Status != "":
		return s.Store.SetInboxState(ctx, refused)
	}
	return nil
}

// inboxStateFor classifies why Asana refused to list notifications.
func inboxStateFor(err error) readmodel.InboxState {
	var apiErr *model.Error
	st := readmodel.InboxState{Status: readmodel.InboxError, Error: err.Error()}
	if errors.As(err, &apiErr) {
		switch apiErr.Status {
		case http.StatusForbidden:
			st.Status = readmodel.InboxForbidden
		case http.StatusPaymentRequired:
			st.Status = readmodel.InboxPayment
		}
	}
	return st
}

// InboxUnavailableMessage is readmodel.InboxUnavailableMessage in i18n.Default().
func InboxUnavailableMessage(st readmodel.InboxState, scopes []string) string {
	return readmodel.InboxUnavailableMessage(i18n.Default(), st, scopes)
}

// InboxReadOnlyMessage is readmodel.InboxReadOnlyMessage in i18n.Default().
func InboxReadOnlyMessage(scopes []string) string {
	return readmodel.InboxReadOnlyMessage(i18n.Default(), scopes)
}

// fetchNotificationTargets fetches tasks that notifications are about but the sync did not
// bring (keep: tasks already fetched by this sync), newest notifications first: on a full
// sync every one (so the prune keeps them); otherwise the ones not cached yet and those
// with a notification since the previous sync (since), which have changed. At most
// maxTargetFetches per sync; the others are kept as cached (added to keep).
func (s *Puller) fetchNotificationTargets(ctx context.Context, keep map[string]bool, full bool, since time.Time, upsert func([]model.Task) error) error {
	var after string
	if !since.IsZero() {
		after = since.UTC().Format(time.RFC3339)
	}
	gids, recent, err := s.Store.NotificationTargets(ctx, after)
	if err != nil {
		return err
	}
	fetched := 0
	for _, gid := range gids {
		if keep[gid] {
			continue
		}
		if fetched >= maxTargetFetches { // fetched by a later sync; until then the cached copy stays
			keep[gid] = true
			continue
		}
		if !full && !recent[gid] {
			if _, err := s.Store.GetTask(ctx, gid); err == nil {
				continue
			} else if !errors.Is(err, readmodel.ErrNotFound) {
				return err
			}
		}
		fetched++
		t, err := s.API.Task(ctx, gid)
		switch {
		case err == nil:
			if err := upsert([]model.Task{*t}); err != nil {
				return err
			}
		case isRejected(err) && !model.IsUnauthorized(err): // deleted, or not visible to us: the notification is still listed
		default:
			return fmt.Errorf("fetch the task of a notification (%s): %w", gid, err)
		}
	}
	return nil
}

// pushMarkNotification marks op's notification read / unread, together with up to 49 other
// queued changes in the same direction (one request for "mark all read"). Notifications
// Asana reports as failed (deleted, archived) are dropped like other changes to deleted
// things: op's own by returning a 404, the others by putting them back to be sent alone.
// When Asana refuses to mark notifications at all (no notifications:write scope), every
// queued read / unread change is dropped (not left as failures) and WriteForbidden is
// recorded: front ends then say why and stop marking notifications by themselves (only
// what the user asks for is tried again). A change Asana accepts, or logging in again,
// clears it. batched is how many other
// entries were sent along.
func (s *Pusher) pushMarkNotification(ctx context.Context, op outbox.Op, mark outbox.MarkNotification) (out outcome, batched int, err error) {
	ws, read := mark.Workspace, mark.Read
	peers, err := s.Store.PendingNotificationMarks(ctx, op, model.MaxNotificationGIDs-1)
	if err != nil {
		return sent, batched, err
	}
	var batch []outbox.Op
	gids := []string{op.TaskGID}
	for _, p := range peers {
		if outbox.Readable(p) != nil {
			continue // not sent along: held when its turn comes (holdUnreadable)
		}
		if ok, err := s.Store.BeginSend(ctx, p.ID, s.clock()); err != nil {
			return sent, batched, err
		} else if ok {
			batch = append(batch, p)
			gids = append(gids, p.TaskGID)
		}
	}
	release := func() {
		for _, b := range batch {
			_ = s.Store.ReleaseOp(context.WithoutCancel(ctx), b.ID) // harmless to send again
		}
	}
	failed, err := s.API.MarkNotifications(ctx, ws, gids, read)
	if err != nil {
		release()
		var apiErr *model.Error
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusForbidden {
			if err := s.Store.SetInboxWriteForbidden(ctx, true); err != nil {
				return sent, batched, err
			}
			if _, err := s.Store.DropNotificationMarks(ctx, op.ID); err != nil {
				return sent, batched, err
			}
			return dropped, 0, nil
		}
		return sent, batched, err
	}
	for _, b := range batch {
		if slices.Contains(failed, b.TaskGID) {
			_ = s.Store.ReleaseOp(context.WithoutCancel(ctx), b.ID) // sent alone next: dropped then
		} else {
			_ = s.Store.CompleteOp(ctx, b.ID) // on failure it is sent again (harmless)
			batched++
		}
	}
	if slices.Contains(failed, op.TaskGID) { // deleted or archived in Asana
		return sent, batched, fmt.Errorf("the notification is not in Asana: %w", &model.Error{Status: http.StatusNotFound})
	}
	if err := s.Store.CompleteOp(ctx, op.ID); err != nil {
		return sent, batched, sentNotSaved(err)
	}
	if st, err := s.Store.InboxState(ctx); err == nil && st.WriteForbidden { // allowed now
		_ = s.Store.SetInboxWriteForbidden(ctx, false)
	}
	return sent, batched, nil
}

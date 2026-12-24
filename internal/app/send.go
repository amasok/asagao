package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
)

// Sending a thing of one place to another (Issue #106 段 2, place design 1 章「送る」を
// 「どこからどこへ」にする): SendInput says from what, to which place and where in it, and
// the pair of places picks how (senders). For now only the desk's tasks to Asana; the
// entry points still call Desk.Send (send_to_asana, task send, ~).

// SendInput is a send: From (the id of what is sent), To (the place it goes to), Target
// (where in To, of the pair's type: for desk → Asana, a DeskAsanaTarget), and what goes
// with it (its comments, its subtasks), or (DryRun) only what would be sent.
type SendInput struct {
	From     string
	To       gid.Place
	Target   any
	Comments bool
	Subtasks bool
	DryRun   bool
	// Confirm (a send to GitHub; nil checks nothing) is called with the digest of what is
	// sent (GitHubSendPreview.Digest) in the transaction that queues it: an error refuses
	// the send, nothing queued. What an agent was shown by a dry run is what is sent, even
	// when another process changes the task meanwhile.
	Confirm func(digest string) error
}

// DeskAsanaTarget is where in Asana a desk task goes: one of Project (with Section),
// Parent or MyTasks (DeskSendInput says how each is given); none for a task placed on
// Asana: where it is placed. WithSubtaskFields and Shown: DeskSendInput's.
type DeskAsanaTarget struct {
	Project           string
	Section           string
	Parent            string
	MyTasks           bool
	WithSubtaskFields bool
	Shown             *DeskSendShown
}

// ErrSendUnsupported refuses a send between places that have no way to send (senders).
var ErrSendUnsupported = worded(nil, i18n.Errorf(tSendUnsupported), "send: not supported between these places")

// sender sends in (its pair of places), asking check (nil: offline) what only the
// destination can tell.
type sender func(d *Desk, ctx context.Context, in SendInput, check DeskChecker) (DeskSendOutput, error)

// sendPair is where a send goes from and to.
type sendPair struct{ from, to gid.Place }

// senders are the ways to send, by their pair of places.
var senders = map[sendPair]sender{
	{gid.PlaceDesk, gid.PlaceAsana}:  sendDeskToAsana,
	{gid.PlaceDesk, gid.PlaceGitHub}: sendDeskToGitHub,
}

// SendTo sends in by the way its pair of places has (ErrSendUnsupported for none).
func (d *Desk) SendTo(ctx context.Context, in SendInput, check DeskChecker) (DeskSendOutput, error) {
	from := route(in.From)
	s, ok := senders[sendPair{from, in.To}]
	if !ok {
		return DeskSendOutput{}, fmt.Errorf("%s → %s: %w", from, in.To, ErrSendUnsupported)
	}
	if from == gid.PlaceDesk && d.Store != nil {
		if rec, err := d.Store.DeskTaskRecord(ctx, in.From); err == nil && rec.SentTo != "" {
			if at := sentPlace(rec.SentTo); at != in.To {
				return DeskSendOutput{}, sentElsewhere(in.From, rec.SentTo, at)
			}
		}
	}
	return s(d, ctx, in, check)
}

// sentPlace is the place a desk task sent as id went to (Asana, or GitHub: an item or the
// placeholder of one being made).
func sentPlace(id string) gid.Place {
	if gid.IsGitHub(id) || gid.IsGitHubNew(id) {
		return gid.PlaceGitHub
	}
	return gid.PlaceAsana
}

// sentElsewhere refuses a send of desk task g to a place other than the one it was sent to
// (as id), instead of answering with that send as if it went where asked.
func sentElsewhere(g, id string, at gid.Place) error {
	if at == gid.PlaceGitHub {
		return worded(nil, i18n.Errorf(tSentToGitHub, g, id),
			fmt.Sprintf("%s was already sent to GitHub as %s; it cannot be sent to Asana", g, id))
	}
	return worded(nil, i18n.Errorf(tSentToAsana, g, id),
		fmt.Sprintf("%s was already sent to Asana as %s; it cannot be sent to GitHub", g, id))
}

// sendDeskToAsana is the desk → Asana sender (Desk.sendToAsana): in.Target is a
// DeskAsanaTarget.
func sendDeskToAsana(d *Desk, ctx context.Context, in SendInput, check DeskChecker) (DeskSendOutput, error) {
	t, ok := in.Target.(DeskAsanaTarget)
	if !ok {
		return DeskSendOutput{}, fmt.Errorf("send to Asana: the target is %T, not DeskAsanaTarget", in.Target)
	}
	if in.Confirm != nil {
		return DeskSendOutput{}, errors.New("send to Asana: a confirmed send is GitHub's")
	}
	return d.sendToAsana(ctx, DeskSendInput{GID: in.From, Project: t.Project, Section: t.Section, Parent: t.Parent,
		MyTasks: t.MyTasks, WithSubtaskFields: t.WithSubtaskFields, IncludeSubtasks: in.Subtasks, IncludeComments: in.Comments,
		DryRun: in.DryRun, Shown: t.Shown}, check)
}

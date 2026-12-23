package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Sending a thread comment to its Asana task as the user's Asana comment (Issue #151 段 4,
// design 7 章). Two ways:
//
//   - confirmed: the user saw what is sent and said yes (the TUI's u, the CLI in a terminal
//     as cli). Any comment of the thread; not counted; not signed.
//   - by an agent by itself (Auto: MCP's send_comment_to_asana, the CLI with --yes): only
//     the agent's own comment, counted (desk.MaxAgentSendsPerHour), signed
//     (desk.AsanaSignature), and refused when [local] agent_send is false (read at every
//     send).
//
// Both send after a preview: its Confirm is a hash of what is sent (the comment, its text
// and when it last changed, the task, the user) and the send goes through only while it
// still is the same (checked in the write's transaction).

// DeskThreadSendStore is what sending a thread comment needs of the store.
type DeskThreadSendStore interface {
	DeskThreadComment(ctx context.Context, g string) (readmodel.DeskCommentRow, string, error)
	DeskSendComment(ctx context.Context, in readmodel.DeskCommentSend, by string, now time.Time) (readmodel.DeskCommentSent, error)
	DeskMaybeComments(ctx context.Context) ([]readmodel.DeskMaybeComment, error)
	DeskSettleMaybeComment(ctx context.Context, g, story string, by string, now time.Time) error
}

// DeskCommentChecker looks in Asana for what the send of a thread comment that came back
// may have made (the pusher; *sync.Syncer satisfies it).
type DeskCommentChecker interface {
	FindSentComment(ctx context.Context, q readmodel.SentCommentQuery) (readmodel.SentTask, error)
}

// CommentSendInput is a thread comment (GID) to send: by an agent by itself (Auto) or as
// the user confirmed it; DryRun only previews it. Confirm is the preview's Confirm.
type CommentSendInput struct {
	GID     string
	Auto    bool
	DryRun  bool
	Confirm string
}

// CommentSendPreview is what a send of a thread comment sends: to which Asana task (its
// name, projects, gid), the comment (its writer, its first 60 characters and how many
// lines, the whole text for the TUI), the signature added (Auto), and Confirm, to hand to
// the send. State is the comment's send ("" never sent: see readmodel.CommentSent…).
type CommentSendPreview struct {
	GID       string   `json:"gid"`
	TaskGID   string   `json:"task_gid"`
	TaskName  string   `json:"task_name"`
	Projects  []string `json:"projects,omitempty"`
	Author    string   `json:"author"`
	Head      string   `json:"head"`
	Lines     int      `json:"lines"`
	Text      string   `json:"-"`
	Signature string   `json:"signature,omitempty"`
	// Footer: Signature is the settings' [write] agent_comment_footer (Issue #248).
	Footer  bool   `json:"-"`
	State   string `json:"state,omitempty"`
	Confirm string `json:"confirm"`
	// WarnWords are the words of [local] send_warn_words in the comment (without the
	// signature; a dry run's only; Issue #328).
	WarnWords []WarnWord `json:"warn_words,omitempty"`
}

// CommentSendOutput is a preview (DryRun) or the send made.
type CommentSendOutput struct {
	Preview *CommentSendPreview
	Sent    readmodel.DeskCommentSent
}

// The refusals of a send of a thread comment.
var (
	ErrCommentConfirm = worded(nil, i18n.Errorf(tCommentConfirm),
		"confirm does not match what would be sent now (the comment or the account changed since the dry run), or was already used: dry_run again")
	ErrAgentSendOff = worded(nil, i18n.Errorf(tAgentSendOff),
		"sending to Asana without the user is turned off ([local] agent_send = false): ask the user to send it in the TUI (m on it in the task's ⌂ Local tab)")
	ErrNotOwnComment = worded(nil, i18n.Errorf(tNotOwnComment),
		"an agent sends by itself only its own thread comments")
	ErrAnchorGone = worded(nil, i18n.Errorf(tAnchorGone),
		"the Asana task of this thread is not in the cache: it cannot be sent")
	ErrNoMe = worded(nil, i18n.Errorf(tNoMe),
		"the logged-in user is not known yet: sync once, then send")
)

func (d *Desk) threadSendStore() (DeskThreadSendStore, DeskSendStore, error) {
	st, err := d.sendStore()
	if err != nil {
		return nil, nil, err
	}
	ts, ok := d.Store.(DeskThreadSendStore)
	if !ok {
		return nil, nil, errNoDesk
	}
	return ts, st, nil
}

// ThreadComment reads thread comment g (its send as it is now), with its Asana task's name.
func (d *Desk) ThreadComment(ctx context.Context, g string) (readmodel.DeskCommentRow, string, error) {
	ts, _, err := d.threadSendStore()
	if err != nil {
		return readmodel.DeskCommentRow{}, "", err
	}
	return ts.DeskThreadComment(ctx, g)
}

// agentSendOn reports whether [local] agent_send lets agents send by themselves (read now).
func (d *Desk) agentSendOn() (bool, error) {
	if d.AgentSend == nil {
		return true, nil
	}
	return d.AgentSend()
}

// SendComment previews (DryRun) or sends thread comment in.GID to its Asana task. The
// caller then pushes (PushNow): it is sent at once when online, else at the next sync. One
// sent or being sent is not sent again (Sent.Already).
func (d *Desk) SendComment(ctx context.Context, in CommentSendInput) (CommentSendOutput, error) {
	ts, st, err := d.threadSendStore()
	if err != nil {
		return CommentSendOutput{}, err
	}
	if in.Auto {
		on, err := d.agentSendOn()
		if err != nil {
			return CommentSendOutput{}, err
		}
		if !on {
			return CommentSendOutput{}, ErrAgentSendOff
		}
	}
	c, name, err := ts.DeskThreadComment(ctx, in.GID)
	if err != nil {
		return CommentSendOutput{}, err
	}
	if in.Auto && c.CreatedBy != d.By {
		return CommentSendOutput{}, ErrNotOwnComment
	}
	task, err := st.GetTask(ctx, c.TaskGID)
	if err != nil || task == nil {
		return CommentSendOutput{}, ErrAnchorGone
	}
	me, err := st.Me(ctx)
	if err != nil {
		return CommentSendOutput{}, err
	}
	if me.GID == "" {
		return CommentSendOutput{}, ErrNoMe
	}
	if task.Name != "" {
		name = desk.OneLine(task.Name)
	}
	footer := "" // the settings' line of an agent sending by itself (Issue #248)
	if in.Auto {
		if footer, err = readFooter(d.AgentFooter, d.By); err != nil {
			return CommentSendOutput{}, err
		}
	}
	pv := d.commentPreview(c, name, me.GID, in.Auto, footer)
	for _, m := range task.Memberships {
		pv.Projects = append(pv.Projects, m.ProjectName)
	}
	var html, plain string
	if footer != "" { // the comment's own last line that is it is not added twice
		if html, plain, err = footedComment(d.Text, c.TextMD, footer); err != nil {
			return CommentSendOutput{}, err
		}
	} else {
		html, plain = d.Text.Comment(c.TextMD)
		if pv.Signature != "" { // plain text, not Markdown: never a link nor emphasis
			if html, plain, err = appendLine(html, plain, pv.Signature); err != nil {
				return CommentSendOutput{}, err
			}
		}
	}
	if in.DryRun {
		words, err := d.sendWarnWords()
		if err != nil {
			return CommentSendOutput{}, err
		}
		if len(words) > 0 {
			pv.WarnWords, _ = d.warnWords(words, nil, d.commentWarnText("", c.TextMD), true)
		}
		return CommentSendOutput{Preview: pv}, nil
	}
	if c.SendState() != readmodel.CommentSent && c.SendState() != readmodel.CommentSending && !sameConfirm(in.Confirm, pv.Confirm) {
		return CommentSendOutput{}, ErrCommentConfirm
	}
	sent, err := ts.DeskSendComment(ctx, readmodel.DeskCommentSend{GID: c.GID, Text: plain, HTML: html, Author: me, Me: me.GID,
		Auto: in.Auto, Check: func(now readmodel.DeskCommentRow, _ string) error {
			if !sameConfirm(in.Confirm, commentConfirm(now, me.GID, in.Auto, d.By, pv.Signature)) {
				return ErrCommentConfirm
			}
			return nil
		}}, d.By, d.Clock())
	if err != nil {
		return CommentSendOutput{}, err
	}
	return CommentSendOutput{Preview: pv, Sent: sent}, nil
}

// commentPreview is the preview of sending c (its Asana task named name) as user me. An
// agent's send by itself (auto) is signed with footer, the settings' line (Issue #248), or
// without one desk.AsanaSignature.
func (d *Desk) commentPreview(c readmodel.DeskCommentRow, name, me string, auto bool, footer string) *CommentSendPreview {
	text := strings.TrimSpace(c.TextMD)
	head := []rune(strings.Join(strings.Fields(text), " "))
	if len(head) > 60 {
		head = append(head[:60], '…')
	}
	pv := &CommentSendPreview{GID: c.GID, TaskGID: c.TaskGID, TaskName: name, Author: c.CreatedBy, Head: string(head),
		Lines: strings.Count(text, "\n") + 1, Text: text, State: c.SendState()}
	if auto {
		pv.Signature, pv.Footer = footer, footer != ""
		if footer == "" {
			pv.Signature = desk.AsanaSignature(i18n.Default(), d.By)
		}
	}
	pv.Confirm = commentConfirm(c, me, auto, d.By, pv.Signature)
	return pv
}

// commentConfirm is the Confirm of sending c as user me (by an agent by by itself: auto)
// signed with signature: it changes when the comment's text does, or the user, or the way
// it is sent, or the line it ends with (the settings' footer changed since the dry run).
func commentConfirm(c readmodel.DeskCommentRow, me string, auto bool, by, signature string) string {
	h := sha256.New()
	for _, s := range []string{"asagao-send-comment/2", c.GID, c.TaskGID, c.TextMD, c.ChangedAt, me, fmt.Sprint(auto), by, signature} {
		fmt.Fprintf(h, "%d:%s;", len(s), s)
	}
	return hex.EncodeToString(h.Sum(nil))[:20]
}

func sameConfirm(got, want string) bool {
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// settleComments looks in Asana (check) for the thread comments that may be there (their
// send came back after it was sent): found, they are sent (done); not there a while after,
// they may be sent again (returned); not known (offline, 403, another user), they stay for
// the next sync. It returns how many it settled.
func (d *Desk) settleComments(ctx context.Context, check DeskCommentChecker, by string) (int, error) {
	ts, ok := d.Store.(DeskThreadSendStore)
	if !ok {
		return 0, nil
	}
	ms, err := ts.DeskMaybeComments(ctx)
	if err != nil {
		return 0, err
	}
	var got []string // found in this round: no other's
	n := 0
	for _, m := range ms {
		since, err1 := time.Parse(time.RFC3339Nano, m.Since)
		back, err2 := time.Parse(time.RFC3339Nano, m.ReturnedAt)
		if err1 != nil || err2 != nil {
			continue
		}
		f, err := check.FindSentComment(ctx, readmodel.SentCommentQuery{Task: m.TaskGID, Text: m.Text, HTML: m.HTML, Me: m.Me,
			Since: since, Returned: back, Taken: append(append([]string(nil), m.Taken...), got...)})
		if err != nil {
			continue // not known: stays maybe for the next sync
		}
		if err := ts.DeskSettleMaybeComment(ctx, m.GID, f.GID, by, d.Clock()); err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return n, err
			}
			continue
		}
		if f.GID != "" {
			got = append(got, f.GID)
		}
		n++
	}
	return n, nil
}

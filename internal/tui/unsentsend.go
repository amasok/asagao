package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// Sending the change under the cursor, or the marked ones, alone (Issue #331,
// openspec/changes/archive/2026-12-23-tui-leftovers/design-331.md 4 章): what must go before them is shown under the
// list before a is pressed, and what became of them is said after it.

// unsentSend is the state of it.
type unsentSend struct {
	all     []outbox.Op // every change not in its place, the approvals' too (app.Outbox.Unsent)
	plan    *app.SendPlan
	planOf  []int64 // the changes plan is of
	running bool    // one is being sent
	// next are changes put back in the queue meanwhile: sent when that one is over
	nextIDs, nextRequeued []int64
	// note is what else to say once it is over: what of the marked ones was left as it is
	note string
}

type (
	// unsentSentMsg is what a send of some changes alone did.
	unsentSentMsg struct {
		rep app.SendReport
		err error
	}
	// unsentSendLaterMsg: look again whether the sync that ran is over.
	unsentSendLaterMsg struct{ ids, requeued []int64 }
)

// unsentSendRetry is how often it looks whether the sync is over.
var unsentSendRetry = 300 * time.Millisecond

// sendable reports whether op can be chosen to be sent.
func sendable(op outbox.Op) bool { return op.State == outbox.StatePending && !op.Verify }

// toSend are the changes a sends: the marked ones that can be, or the one under the cursor.
func (m *Model) toSend() []int64 {
	var ids []int64
	if len(m.waiting.picked) > 0 {
		for _, op := range m.outboxView.ops {
			if m.waiting.picked[op.ID] && sendable(op) {
				ids = append(ids, op.ID)
			}
		}
		return ids
	}
	if op := m.unsentOp(); op != nil && sendable(*op) {
		ids = append(ids, op.ID)
	}
	return ids
}

// sendPlan is what a would send now (nil: nothing alone).
func (m *Model) sendPlan() *app.SendPlan {
	s, ids := &m.outboxView.send, m.toSend()
	if len(ids) == 0 {
		return nil
	}
	if s.plan == nil || !slices.Equal(ids, s.planOf) {
		all := s.all
		if all == nil {
			all = m.outboxView.ops
		}
		p := app.PlanSend(all, ids)
		s.plan, s.planOf = &p, ids
	}
	return s.plan
}

// unsentFirstShown is how many changes that go first are named.
const unsentFirstShown = 5

// sendPanel are the lines under the list, inner wide: what goes first, and what is left for
// the next sync. They take a third of the list's height at most.
func (m *Model) sendPanel(inner int) []string {
	if !m.verbs() || m.apv.section != sectionUnsent {
		return nil
	}
	p := m.sendPlan()
	if p == nil {
		return nil
	}
	l := m.lang
	fit := func(s string) string { return ansi.Truncate(s, max(1, inner), "…") }
	if s := p.Stopped(l); s != "" {
		return []string{m.st.today.Render(fit(one(s)))}
	}
	var out []string
	if len(p.First) > 0 {
		n := min(len(p.First), unsentFirstShown, max(1, m.outboxHeight()/3-2))
		head := tUnsentFirst.In(l) + "  "
		indent := ansi.StringWidth(head)
		lead := m.st.label.Render(head)
		for _, op := range p.First[:n] {
			out = append(out, fit(lead+one(format.DescribeOp(l, op))))
			lead = strings.Repeat(" ", indent)
		}
		if more := len(p.First) - n; more > 0 {
			out = append(out, fit(lead+m.st.dim.Render(tUnsentFirstMore.F(l, more))))
		}
	}
	if p.Left > 0 {
		out = append(out, m.st.dim.Render(fit(tUnsentRest.N(l, p.Left, p.Left))))
	}
	return out
}

// sendAlone sends the changes ids, and requeued (just put back in the queue), alone. While a
// sync of this asagao runs it waits for its end: the two cannot send at once.
func (m *Model) sendAlone(ids, requeued []int64) tea.Cmd {
	remote := m.deps.Remote
	if remote == nil || remote.NeverConnects() {
		m.status = errText(m.lang, app.ErrNeverConnects)
		return nil
	}
	if s := &m.outboxView.send; s.running {
		m.status = tUnsentOneGoing.In(m.lang)
		if len(requeued) > 0 { // (a second a on one not sent yet is no second send)
			s.nextIDs, s.nextRequeued = append(s.nextIDs, ids...), append(s.nextRequeued, requeued...)
		}
		return nil
	}
	m.outboxView.send.running = true
	if m.syncState.running || m.githubPush.running {
		m.status = tUnsentAfterSync.In(m.lang)
	}
	return m.sendAloneNow(ids, requeued)
}

func (m *Model) sendAloneNow(ids, requeued []int64) tea.Cmd {
	if m.syncState.running || m.githubPush.running {
		return tea.Tick(unsentSendRetry, func(time.Time) tea.Msg { return unsentSendLaterMsg{ids: ids, requeued: requeued} })
	}
	m.status = tUnsentOneGoing.In(m.lang)
	remote, st, ctx := m.deps.Remote, m.deps.App, m.ctx
	return func() tea.Msg {
		rep, err := st.Outbox().SendOnly(ctx, ids, requeued, st.PushNow(remote.Help), func(ctx context.Context, p gid.Place) (app.Pusher, error) {
			return remote.Pusher(ctx, p)
		})
		var told []int64 // (said with what became of the send, not again as a notice)
		for _, c := range rep.Changes {
			for _, d := range c.Discards {
				if d.ID != 0 {
					told = append(told, d.ID)
				}
			}
		}
		if len(told) > 0 {
			_ = st.Outbox().MarkDiscardsNotified(context.WithoutCancel(ctx), told)
		}
		return unsentSentMsg{rep: rep, err: err}
	}
}

func (m *Model) onUnsentSent(msg unsentSentMsg) tea.Cmd {
	m.outboxView.send.running = false
	var github *readmodel.PushResult
	if msg.rep.GitHub != nil {
		github = msg.rep.GitHub.Result
	}
	m.noteGitHubPush(github)
	switch {
	case msg.err != nil:
		m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
	case msg.rep.Asana != nil && msg.rep.Asana.Outcome == app.PushAccountChanged:
		m.status = m.accountChangedStatus()
	default:
		m.status = one(msg.rep.Summary(m.lang))
	}
	s := &m.outboxView.send
	if s.note != "" {
		m.status += " (" + s.note + ")"
		s.note = ""
	}
	cmds := []tea.Cmd{m.reloadShown()}
	if ids, requeued := s.nextIDs, s.nextRequeued; len(requeued) > 0 {
		s.nextIDs, s.nextRequeued = nil, nil
		cmds = append(cmds, m.sendAlone(ids, requeued))
	}
	return tea.Batch(cmds...)
}

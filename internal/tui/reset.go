package tui

import (
	"errors"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// Resetting the local data (to use another Asana account), with a confirmation that shows
// how many unsent changes would go, and an automatic backup of them (store.ResetWithBackup).

type (
	resetAskMsg struct {
		unsent int
		newest int64 // the newest unsent change: the reset deletes none queued after it
		desk   int   // the local-only tasks, which the reset keeps
		err    error
	}
	resetDoneMsg struct {
		res readmodel.ResetResult
		err error
	}
)

func (m *Model) startReset() tea.Cmd {
	st := m.deps.App
	return m.forHere(func() tea.Msg {
		n, newest, err := st.Query().UnsentState(m.ctx)
		return resetAskMsg{unsent: n, newest: newest, desk: deskCountLocal(m.ctx, st), err: err}
	})
}

func (m *Model) showResetConfirm(unsent int, newest int64, deskTasks int) {
	l := m.lang
	title := tResetAsk.In(l)
	confirm := tResetDo.In(l)
	if unsent > 0 {
		title = tResetAskUnsent.N(l, unsent, unsent, m.actionKey("outbox"))
		confirm = tResetDoUnsent.N(l, unsent, unsent)
	}
	var body []string
	if deskTasks > 0 { // the desk is not part of the cache (design.md 5 章)
		body = []string{tResetDeskKept.N(l, deskTasks, deskTasks)}
	}
	m.picker = newConfirm(l, pickActs, title, body,
		pickerItem{label: confirm, act: func(m *Model) tea.Cmd { return m.reset(newest) }})
}

// reset runs after the confirmation; upTo is the newest unsent change the user agreed to
// lose. If a change was queued after it, the store deletes nothing and we ask again with
// the new count.
func (m *Model) reset(upTo int64) tea.Cmd {
	st, dir, now := m.deps.App, m.deps.BackupDir, m.deps.Now()
	return func() tea.Msg {
		res, err := st.Reset(m.ctx, dir, upTo, now)
		return resetDoneMsg{res: res, err: err}
	}
}

func (m *Model) updateReset(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case resetAskMsg:
		if msg.err != nil {
			m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
		} else {
			m.showResetConfirm(msg.unsent, msg.newest, msg.desk)
		}
		return nil, true
	case resetDoneMsg:
		switch {
		case errors.Is(msg.err, readmodel.ErrUnsentChanges):
			m.status = tResetGrew.In(m.lang)
			return m.startReset(), true
		case readmodel.IsErrorIn(msg.err, readmodel.ErrPushBusy):
			m.status = tResetBusy.In(m.lang)
			return nil, true
		case msg.err != nil:
			m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
			return nil, true
		}
		m.status = tResetDone.In(m.lang)
		if msg.res.BackupPath != "" {
			m.status += tResetBackup.N(m.lang, msg.res.Unsent, msg.res.Unsent, msg.res.BackupPath)
		}
		// Show the empty store; tasks are loaded again when the sync (as the logged-in
		// account) is done. Loading them now would only report that no account is set yet.
		m.syncState.err, m.outboxView.ops, m.outboxView.discards, m.outboxView.cursor, m.scopeCursor = nil, nil, nil, 0, 0
		m.list.rows, m.list.all, m.detail.task, m.list.seq = nil, nil, nil, m.list.seq+1
		m.list.saved = nil
		return tea.Batch(m.loadScopes(), m.loadOutbox(), m.requestSync()), true
	}
	return nil, false
}

// accountChangedStatus explains a sync stopped by sync.ErrAccountChanged.
func (m *Model) accountChangedStatus() string {
	unsent := m.outbox.pending + m.outbox.conflict + m.outbox.failed
	return format.AccountChangedHelp(m.lang, unsent, tResetKey.F(m.lang, m.actionKey("reset")))
}

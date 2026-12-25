package tui

import (
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/explain"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// o p 説明を開く (Issue #445, explain-command design.md 1.2・8 章): the user's own command
// of [explain] in config.toml, run for one task. It is handed the task's gid and nothing
// else, gets no terminal, and is never stopped: after explain.Patience the TUI only stops
// waiting for it. How it is run is internal/explain's.

// ExplainDeps is [explain] of the settings.
type ExplainDeps struct {
	// Start runs the command for the task gid (explain.Runner.Start). nil: there is no
	// [explain], and the o window has no row for it.
	Start func(gid string) (*explain.Run, error)
	// Name is what the row calls the command (explain.Runner.Name).
	Name string
	// Refused: there is a command, in a config.toml others can write: the row is shown
	// and cannot be chosen.
	Refused bool
	// After is the clock that explain.Patience is waited on (nil: time.After).
	After func(time.Duration) <-chan time.Time
}

// explainSubtask is the subtask under the cursor of the detail view, which o p is about
// in place of the task shown: one of its subtasks, or a local one of the ⌂ tab (nil: the
// cursor is on none).
func (m *Model) explainSubtask() *readmodel.TaskSummary {
	if !m.inDetail() {
		return nil
	}
	if m.shownTab() == tabLocal {
		if !m.localShown() { // (another task's was read)
			return nil
		}
		if s, _ := m.anchorItem(m.anchorView.cursor); s != nil {
			t := m.anchorSubtask(*s)
			return &t
		}
		return nil
	}
	if s := m.selectedSubtask(); s != nil {
		t := *s
		return &t
	}
	return nil
}

// explainRow is the p row of the o window w (ok false: none, there is no [explain]).
func (m *Model) explainRow(w *actWindow) (windowRow, bool) {
	ex, l := m.deps.Explain, m.lang
	if ex.Start == nil && !ex.Refused {
		return windowRow{}, false
	}
	r := windowRow{key: "p", label: tWinExplain.In(l), value: one(ex.Name)}
	switch {
	case ex.Refused:
		r.why = tExplainRefused.In(l)
		return r, true
	case w.bulk:
		r.why = tOneByOne.In(l)
		return r, true
	}
	t := w.tasks[0]
	if w.sub != nil { // (only this row is about it)
		t = *w.sub
		r.label, r.value = tWinExplainSub.In(l), ansi.Truncate(one(t.Name), copyHintWidth, "…")
	}
	gid := t.GID
	switch {
	case t.GitHub != nil || app.OnGitHub(gid):
		r.why = tExplainGitHub.In(l)
	case localgid.IsLocal(gid): // (its gid changes when it is sent)
		r.why = tExplainNotSent.In(l)
	case !explain.ValidGID(gid):
		r.why = tExplainBadGID.In(l)
	default:
		r.act = func(m *Model) tea.Cmd { return m.startExplain(gid) }
	}
	return r, true
}

// startExplain runs the command for task gid and waits for it off the UI.
func (m *Model) startExplain(gid string) tea.Cmd {
	start, l := m.deps.Explain.Start, m.lang
	if start == nil {
		return nil
	}
	run, err := start(gid)
	switch {
	case errors.Is(err, explain.ErrBusy), errors.Is(err, explain.ErrBadGID): // (nothing was run)
		m.status = one(i18n.Message(l, err))
		return nil
	case err != nil:
		m.status = tExplainFailed.F(l, one(i18n.Message(l, err)))
		return nil
	}
	m.explaining++
	m.status = tExplainOpening.In(l)
	return m.awaitExplain(run, true)
}

// explainDoneMsg is how a command ended.
// slow: after it was said to be still running.
type explainDoneMsg struct {
	res  explain.Result
	slow bool
}

// explainSlowMsg: the command of run has not ended in explain.Patience.
type explainSlowMsg struct{ run *explain.Run }

// awaitExplain waits for run to end; patient: or until explain.Patience has passed,
// whichever is first. The command lives on when asagao ends, so the wait does not count as
// work (closing.go).
func (m *Model) awaitExplain(run *explain.Run, patient bool) tea.Cmd {
	var late <-chan time.Time // (nil: never)
	if patient {
		after := m.deps.Explain.After
		if after == nil {
			after = time.After
		}
		late = after(explain.Patience)
	}
	return m.background(func() tea.Msg {
		select {
		case res := <-run.Done:
			return explainDoneMsg{res: res, slow: !patient}
		case <-late:
			return explainSlowMsg{run: run}
		}
	})
}

// handle says that the command still runs. From here on it is not one of those being
// opened: a command started after it takes its own line off when it ends.
func (msg explainSlowMsg) handle(m *Model) tea.Cmd {
	m.explaining = max(0, m.explaining-1)
	m.status = tExplainStill.In(m.lang)
	return m.awaitExplain(msg.run, false)
}

// handle says why the explanation was not opened. A command that ended with 0 says
// nothing: its own line (being opened, once no other command is; still running, when it
// was said to be) is taken off the status line, and whatever else the line says by now is
// left.
func (msg explainDoneMsg) handle(m *Model) tea.Cmd {
	l := m.lang
	if !msg.slow {
		m.explaining = max(0, m.explaining-1)
	}
	switch {
	case msg.res.Err != nil:
		// (explain gives one line without terminal controls; one() again, before the screen)
		m.status = tExplainFailed.F(l, one(i18n.Message(l, msg.res.Err)))
	case msg.slow && m.status == tExplainStill.In(l),
		!msg.slow && m.explaining == 0 && m.status == tExplainOpening.In(l):
		m.status = ""
	}
	return nil
}

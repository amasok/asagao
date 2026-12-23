package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Sending a local task to GitHub from ~ / ^ (Issue #106 段 3, design 8 章「TUI」): the
// destinations list the GitHub Projects synced under ◇ GitHub (the ones the viewer may not
// change shown, not choosable); one chosen asks the form (a draft, or an issue of a
// repository of [github] repos), the Status, then confirms what is sent (default: やめる).

const (
	deskGitHubDest   = "\x00gh:" // the value of a GitHub Project in the destinations: + its owner/number
	deskGitHubDraft  = "draft"
	deskGitHubIssue  = "issue:" // + the repository
	deskGitHubStatus = "status:"
	deskGitHubSendIt = "send"
)

// deskGitHubChoice is what a send to GitHub has chosen so far.
type deskGitHubChoice struct {
	project, projectName string // owner/number, as shown
	repo                 string // "" a draft
	status               string // "" none
	statuses, repos      []string
}

type (
	// deskGitHubChoicesMsg: what a send to c's project may choose.
	deskGitHubChoicesMsg struct {
		c       deskChoice
		choices app.GitHubSendChoices
		err     error
	}
	// deskGitHubPreviewMsg: what sending c to GitHub would send (its dry run).
	deskGitHubPreviewMsg struct {
		c       deskChoice
		preview *app.GitHubSendPreview
		err     error
	}
	// deskGitHubSentMsg: c was queued to be sent to GitHub (or why not).
	deskGitHubSentMsg struct {
		said string
		err  error
	}
)

// deskSendingRefusal is the status line for local task t being sent (to Asana or GitHub).
func deskSendingRefusal(l i18n.Lang, t *readmodel.TaskSummary) string {
	if t != nil && localgid.IsGitHubNew(t.SendingTo) {
		return tDeskSendingGitHub.In(l)
	}
	return tDeskSendingRefused.In(l)
}

// githubDestinations are the GitHub Projects of the sidebar a local task may be sent to,
// under a heading (none without GitHub's Projects).
func (m *Model) githubDestinations() []pickerItem {
	var items []pickerItem
	for _, s := range m.scopes {
		if s.gh == nil || s.gh.Missing != "" || s.project == "" || s.gh.Spec == "" {
			continue
		}
		it := pickerItem{label: markGitHub + " " + s.gh.Spec + " " + s.name, value: deskGitHubDest + s.gh.Spec}
		if !s.gh.CanUpdate {
			it.disabled, it.hint = true, tDeskGitHubReadOnly.In(m.lang)
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		return nil
	}
	return append([]pickerItem{{label: markGitHub + " GitHub", header: true}}, items...)
}

// deskGitHubChosen goes on from a GitHub Project chosen: its choices are read.
func (m *Model) deskGitHubChosen(c deskChoice, item pickerItem) tea.Cmd {
	spec := strings.TrimPrefix(item.value, deskGitHubDest)
	c.gh = &deskGitHubChoice{project: spec, projectName: item.label}
	d := m.deps.App.Desk(m.deps.Now)
	ctx := m.ctx
	return func() tea.Msg {
		ch, err := d.GitHubSendChoices(ctx, spec)
		return deskGitHubChoicesMsg{c: c, choices: ch, err: err}
	}
}

// showGitHubForm asks the form of the send: a draft, or an issue of one of the repos (asked
// only when there are some).
func (m *Model) showGitHubForm(c deskChoice) tea.Cmd {
	if len(c.gh.repos) == 0 {
		return m.showGitHubStatus(c)
	}
	c.kind = deskChoiceGitHubForm
	l := m.lang
	p := &picker{kind: pickDesk, desk: &c, title: tDeskGitHubForm.In(l),
		items: []pickerItem{{label: tDeskGitHubDraft.In(l), value: deskGitHubDraft, hint: tDeskGitHubDraftHint.In(l)}}}
	for _, r := range c.gh.repos {
		p.items = append(p.items, pickerItem{label: "Issue  " + r, value: deskGitHubIssue + r})
	}
	m.picker = p
	return nil
}

// showGitHubStatus asks the Status (when the project has one), then the preview.
func (m *Model) showGitHubStatus(c deskChoice) tea.Cmd {
	if len(c.gh.statuses) == 0 {
		return m.deskGitHubPreview(c)
	}
	c.kind = deskChoiceGitHubStatus
	p := &picker{kind: pickDesk, desk: &c, title: "Status"}
	for _, s := range c.gh.statuses {
		p.items = append(p.items, pickerItem{label: s, value: deskGitHubStatus + s})
	}
	p.items = append(p.items, pickerItem{label: tDeskGitHubNoStatus.In(m.lang), value: deskGitHubStatus})
	m.picker = p
	return nil
}

// githubSendInput is what sending c to GitHub asks of Desk.SendTo.
func (c deskChoice) githubSendInput(dry bool) app.SendInput {
	return app.SendInput{From: c.task.GID, To: localgid.PlaceGitHub, Subtasks: true, DryRun: dry,
		Target: app.DeskGitHubTarget{Project: c.gh.project, Repo: c.gh.repo, Status: c.gh.status}}
}

// deskGitHubPreview reads what sending c would send, for the confirmation.
func (m *Model) deskGitHubPreview(c deskChoice) tea.Cmd {
	d := m.deps.App.Desk(m.deps.Now)
	ctx := m.ctx
	return func() tea.Msg {
		out, err := d.SendTo(ctx, c.githubSendInput(true), nil)
		return deskGitHubPreviewMsg{c: c, preview: out.GitHub, err: err}
	}
}

// showGitHubConfirm is the confirmation of a send to GitHub (design 8 章 TUI のモック).
func (m *Model) showGitHubConfirm(c deskChoice, p *app.GitHubSendPreview) {
	l := m.lang
	body := []string{tAnchorQuoted.F(l, c.task.Name), tDeskGitHubTo.F(l, c.gh.projectName)}
	if c.gh.repo != "" {
		body = append(body, tDeskGitHubAsIssue.F(l, c.gh.repo))
	} else {
		body = append(body, tDeskGitHubAsDraft.In(l))
	}
	if c.gh.status != "" {
		body = append(body, "Status  "+c.gh.status)
	}
	if p != nil {
		if p.Due != "" {
			body = append(body, tDeskGitHubDue.F(l, p.Due))
		}
		if n := len(p.Checklist); n > 0 {
			body = append(body, tDeskGitHubChecklist.N(l, n, n))
		}
		if n := len(p.KeptComments); n > 0 {
			body = append(body, tDeskGitHubComments.N(l, n, n))
		}
		if s := p.PullsNote(l); s != "" {
			body = append(body, s)
		}
	}
	body = append(body, tDeskGitHubVisible.In(l))
	if m.deps.Remote == nil || m.deps.Remote.NeverConnects() {
		body = append(body, tDeskGitHubOffline.In(l))
	}
	c.kind = deskChoiceGitHubSend
	m.picker = &picker{kind: pickDesk, desk: &c, title: tDeskGitHubAsk.In(l), body: body,
		items: []pickerItem{{label: tPickCancel.In(l)}, {label: tDeskGitHubSend.In(l), value: deskGitHubSendIt}}}
	if p != nil {
		m.picker.warn = warnLines(l, p.WarnWords, nil, nil)
	}
}

// deskGitHubSend queues the send of c to GitHub; it is sent right away when online.
func (m *Model) deskGitHubSend(c deskChoice) tea.Cmd {
	d, l := m.deps.App.Desk(m.deps.Now), m.lang
	ctx := m.ctx
	return func() tea.Msg {
		if _, err := d.SendTo(ctx, c.githubSendInput(false), nil); err != nil {
			return deskGitHubSentMsg{err: err}
		}
		return deskGitHubSentMsg{said: tDeskGitHubSending.F(l, termsafe.String(c.task.Name), markGitHub+" "+c.gh.project)}
	}
}

// handleDeskGitHubPicker runs what was chosen in the pickers of a send to GitHub.
func (m *Model) handleDeskGitHubPicker(c deskChoice, item pickerItem) tea.Cmd {
	switch c.kind {
	case deskChoiceGitHubForm:
		c.gh.repo = strings.TrimPrefix(item.value, deskGitHubIssue)
		if item.value == deskGitHubDraft {
			c.gh.repo = ""
		}
		return m.showGitHubStatus(c)
	case deskChoiceGitHubStatus:
		c.gh.status = strings.TrimPrefix(item.value, deskGitHubStatus)
		return m.deskGitHubPreview(c)
	case deskChoiceGitHubSend:
		if item.value == deskGitHubSendIt {
			return m.deskGitHubSend(c)
		}
	}
	return nil // やめる
}

// updateDeskGitHub handles the messages of this file.
func (m *Model) updateDeskGitHub(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case deskGitHubChoicesMsg:
		if msg.err != nil {
			m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
			return nil, true
		}
		c := msg.c
		gh := *c.gh
		gh.statuses, gh.repos = msg.choices.Statuses, msg.choices.Repos
		c.gh = &gh
		return m.showGitHubForm(c), true
	case deskGitHubPreviewMsg:
		if msg.err != nil {
			m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
			return nil, true
		}
		m.showGitHubConfirm(msg.c, msg.preview)
		return nil, true
	case deskGitHubSentMsg:
		if msg.err != nil {
			m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
			return nil, true
		}
		note := tDeskGitHubNow.In(m.lang)
		if m.deps.Remote == nil || m.deps.Remote.NeverConnects() {
			note = tDeskGitHubNextSync.In(m.lang)
		}
		m.status = msg.said + " (" + note + ")"
		return tea.Batch(m.reloadShown(), m.pushGitHub(msg.said)), true
	}
	return nil, false
}

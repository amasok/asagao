package tui

import (
	"errors"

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

// deskGitHubChoice is what a send to GitHub has chosen so far.
type deskGitHubChoice struct {
	project, projectName string // owner/number, as shown
	repo                 string // "" a draft
	status               string // "" none
	statuses, repos      []string
	digest               string // of what the confirmation shows ("": not read)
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

// githubDestinations are the GitHub Projects of the sidebar c's local task may be sent to,
// under a heading (none without GitHub's Projects).
func (m *Model) githubDestinations(c deskChoice) []pickerItem {
	var items []pickerItem
	for _, s := range m.scopes {
		if s.gh == nil || s.gh.Missing != "" || s.project == "" || s.gh.Spec == "" {
			continue
		}
		spec, label := s.gh.Spec, markGitHub+" "+s.gh.Spec+" "+s.name
		it := pickerItem{label: label, act: func(m *Model) tea.Cmd { return m.deskGitHubChosen(c, spec, label) }}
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

// deskGitHubChosen goes on from the GitHub Project chosen (spec, shown as name): its
// choices are read.
func (m *Model) deskGitHubChosen(c deskChoice, spec, name string) tea.Cmd {
	c.gh = &deskGitHubChoice{project: spec, projectName: name}
	d := m.deps.App.Desk(m.deps.Now)
	ctx := m.ctx
	return m.forHere(func() tea.Msg {
		ch, err := d.GitHubSendChoices(ctx, spec)
		return deskGitHubChoicesMsg{c: c, choices: ch, err: err}
	})
}

// showGitHubForm asks the form of the send: a draft, or an issue of one of the repos (asked
// only when there are some).
func (m *Model) showGitHubForm(c deskChoice) tea.Cmd {
	if len(c.gh.repos) == 0 {
		return m.showGitHubStatus(c)
	}
	l := m.lang
	as := func(repo string) func(m *Model) tea.Cmd { // ("" a draft)
		return func(m *Model) tea.Cmd {
			return m.showGitHubStatus(c.onGitHub(func(gh *deskGitHubChoice) { gh.repo = repo }))
		}
	}
	p := &picker{title: tDeskGitHubForm.In(l),
		items: []pickerItem{{label: tDeskGitHubDraft.In(l), hint: tDeskGitHubDraftHint.In(l), act: as("")}}}
	for _, r := range c.gh.repos {
		p.items = append(p.items, pickerItem{label: "Issue  " + r, act: as(r)})
	}
	m.picker = p
	return nil
}

// showGitHubStatus asks the Status (when the project has one), then the preview.
func (m *Model) showGitHubStatus(c deskChoice) tea.Cmd {
	if len(c.gh.statuses) == 0 {
		return m.deskGitHubPreview(c)
	}
	with := func(status string) func(m *Model) tea.Cmd { // ("" none)
		return func(m *Model) tea.Cmd {
			return m.deskGitHubPreview(c.onGitHub(func(gh *deskGitHubChoice) { gh.status = status }))
		}
	}
	p := &picker{title: "Status"}
	for _, s := range c.gh.statuses {
		p.items = append(p.items, pickerItem{label: s, act: with(s)})
	}
	p.items = append(p.items, pickerItem{label: tDeskGitHubNoStatus.In(m.lang), act: with("")})
	m.picker = p
	return nil
}

// onGitHub is c with set done to a copy of its choices about GitHub: c, which the chooser
// esc goes back to keeps, stays as it is.
func (c deskChoice) onGitHub(set func(gh *deskGitHubChoice)) deskChoice {
	gh := *c.gh
	set(&gh)
	c.gh = &gh
	return c
}

// githubSendInput is what sending c to GitHub asks of Desk.SendTo.
func (c deskChoice) githubSendInput(dry bool) app.SendInput {
	in := app.SendInput{From: c.task.GID, To: localgid.PlaceGitHub, Subtasks: true, DryRun: dry,
		Target: app.DeskGitHubTarget{Project: c.gh.project, Repo: c.gh.repo, Status: c.gh.status}}
	if shown := c.gh.digest; !dry && shown != "" {
		in.Confirm = func(digest string) error {
			if digest != shown {
				return app.ErrDeskSendChanged
			}
			return nil
		}
	}
	return in
}

// deskGitHubPreview reads what sending c would send, for the confirmation.
func (m *Model) deskGitHubPreview(c deskChoice) tea.Cmd { return m.forHere(m.readGitHubPreview(c)) }

func (m *Model) readGitHubPreview(c deskChoice) tea.Cmd {
	d := m.deps.App.Desk(m.deps.Now)
	ctx := m.ctx
	return func() tea.Msg {
		out, err := d.SendTo(ctx, c.githubSendInput(true), nil)
		if p := out.GitHub; p != nil {
			c = c.onGitHub(func(gh *deskGitHubChoice) { gh.digest = p.Digest })
		}
		return deskGitHubPreviewMsg{c: c, preview: out.GitHub, err: err}
	}
}

// showGitHubConfirm is the confirmation of a send to GitHub (design 8 章 TUI のモック).
func (m *Model) showGitHubConfirm(c deskChoice, p *app.GitHubSendPreview) {
	l := m.lang
	if p != nil && p.Title != "" { // (as it is sent: the list may be older)
		c.task.Name = p.Title
	}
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
	m.picker = newConfirm(l, tDeskGitHubAsk.In(l), body, pickerItem{label: tDeskGitHubSend.In(l),
		act: func(m *Model) tea.Cmd { return m.deskGitHubSend(c) }})
	if p != nil {
		m.picker.warn = c.changedLines(l, warnLines(l, p.WarnWords, nil, nil))
	}
}

// deskGitHubSend queues the send of c to GitHub; it is sent right away when online. As
// deskSend, it asks again when what is sent is not what was shown.
func (m *Model) deskGitHubSend(c deskChoice) tea.Cmd {
	d, l := m.deps.App.Desk(m.deps.Now), m.lang
	ctx := m.ctx
	return m.forHere(func() tea.Msg {
		_, err := d.SendTo(ctx, c.githubSendInput(false), nil)
		if errors.Is(err, app.ErrDeskSendChanged) {
			c := c
			c.changed = true
			return m.readGitHubPreview(c)()
		}
		if err != nil {
			return deskGitHubSentMsg{err: err}
		}
		return deskGitHubSentMsg{said: tDeskGitHubSending.F(l, termsafe.String(c.task.Name), markGitHub+" "+c.gh.project)}
	})
}

func (msg deskGitHubChoicesMsg) handle(m *Model) tea.Cmd {
	if msg.err != nil {
		m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
		return nil
	}
	return m.showGitHubForm(msg.c.onGitHub(func(gh *deskGitHubChoice) {
		gh.statuses, gh.repos = msg.choices.Statuses, msg.choices.Repos
	}))
}

func (msg deskGitHubPreviewMsg) handle(m *Model) tea.Cmd {
	if msg.err != nil {
		m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
		return nil
	}
	m.showGitHubConfirm(msg.c, msg.preview)
	return nil
}

func (msg deskGitHubSentMsg) handle(m *Model) tea.Cmd {
	if msg.err != nil {
		m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
		return nil
	}
	note := tDeskGitHubNow.In(m.lang)
	if m.deps.Remote == nil || m.deps.Remote.NeverConnects() {
		note = tDeskGitHubNextSync.In(m.lang)
	}
	m.status = msg.said + " (" + note + ")"
	return tea.Batch(m.reloadShown(), m.pushGitHub(msg.said))
}

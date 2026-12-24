package tui

import "slices"

// Whether an action can be used now is answered in one place, Model.whyOff: for the keys, the
// space window and the footer (available) and for the rows of the windows (gate). They ask
// with a little difference, kept here in offer.row.

// offer is what whyOff looks at, the same for every action.
type offer struct {
	// row is a row of a window: it shows the action whatever the screen under the window is
	// (ctx, a list of the desk, the inbox), refuses what is not for several tasks when some
	// are marked, and says that the task is being sent. Without it (a key) the action is
	// left out where it does not belong, one for a single task takes the one under the
	// cursor though others are marked, and runAction says that the task is being sent.
	row bool

	ctx      keyCtx
	task     bool // there is a task to act on
	marked   bool
	deskList bool
	local    bool // the ⌂ tab
}

func (m *Model) offerNow(row bool) offer {
	return offer{row: row, ctx: m.keyContext(), task: m.actionTask() != nil, marked: len(m.markedTasks()) > 0,
		deskList: m.deskListActions(), local: m.localFocused()}
}

// whyOff says why a cannot be used now ("": it can).
func (m *Model) whyOff(a action, o offer) string {
	l := m.lang
	if o.row {
		if why := m.deskSendingWhy(a); why != "" {
			return why
		}
	} else {
		switch {
		case o.local && localVerbs[a.id]: // (what the ⌂ tab has selected: localVerb)
			return ""
		case o.deskList && !deskActivityAction(a) && !m.anchorListAction(a),
			a.ctx&o.ctx == 0,
			a.needProject && m.currentProject() == "",
			a.needInbox && m.currentScope().kind != scopeInbox:
			return tMoreOff.In(l)
		case m.inboxHides(a):
			return tInboxOpenFirst.In(l)
		}
	}
	switch {
	case m.linkHides(a):
		return tLinkMissingRefused.In(l)
	case m.githubHides(a, o.marked):
		return tGitHubReadOnly.In(l)
	case m.deskHides(a, o.marked):
		return tOnlyAsanaTasks.In(l)
	case o.row && o.marked && !a.bulk:
		return tOneByOne.In(l)
	case a.plan != "" && !m.planOK(a.plan):
		return tNotInPlan.In(l)
	case a.needTask && !o.task && !(a.bulk && o.marked) && (o.row || a.noTask == nil || !a.noTask(m)),
		a.ready != nil && !a.ready(m):
		return tMoreOff.In(l)
	}
	return ""
}

// available returns the actions usable right now, in the order of actionTable.
func (m *Model) available() []action {
	o := m.offerNow(false)
	var out []action
	for _, a := range m.withBindings(m.actions()) {
		if m.whyOff(a, o) == "" {
			out = append(out, a)
		}
	}
	return out
}

// gate says why action id cannot be used on what the window open is about ("": it can).
func (m *Model) gate(id string) string {
	acts := m.actions()
	i := slices.IndexFunc(acts, func(a action) bool { return a.id == id })
	if i < 0 {
		return tMoreOff.In(m.lang)
	}
	return m.whyOff(acts[i], m.offerNow(true))
}

package tui

import (
	"context"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/domain/tag"
	"github.com/amasok/asagao/internal/readmodel"
)

// Creating, deleting and reordering sections, and renaming, recoloring and deleting tags
// (#33). They are done on the section the cursor is on (a board column, a list group).
// Deleting cannot be undone in Asana, so it asks first. A feature Asana refused with a 402
// (the workspace's plan lacks it) is not offered while its mark holds (planOff, refreshed
// with the outbox and when opening the menu, and checked against Now so marks expire after
// plan.RecheckAfter even without any write, #68).

// planWindow is the time interval [from, until) during which a 402 hides a feature
// (plan.OffAt: age >= 0 && age < plan.RecheckAfter). When several workspaces
// have 402s, the feature is hidden only while every workspace's 402 holds: from the latest
// refusal until the earliest one expires.
type planWindow struct {
	from, until time.Time
}

func (w planWindow) off(now time.Time) bool {
	return !w.until.IsZero() && !now.Before(w.from) && now.Before(w.until)
}

// planOffIn returns the window during which a recent 402 hides feature in workspaceGID at
// now (false when the feature is offered; app.Query.PlanOffIn).
func planOffIn(ctx context.Context, st *app.UseCases, feature, workspaceGID string, now time.Time) (planWindow, bool) {
	from, until, off := st.Query().PlanOffIn(ctx, feature, workspaceGID, now)
	return planWindow{from: from, until: until}, off
}

// planOffEverywhere returns the window during which a recent 402 hides feature in every
// workspace at now (false when at least one workspace offers it, or none are known;
// app.Query.PlanOffEverywhere).
func planOffEverywhere(ctx context.Context, st *app.UseCases, feature string, now time.Time) (planWindow, bool) {
	from, until, off := st.Query().PlanOffEverywhere(ctx, feature, now)
	return planWindow{from: from, until: until}, off
}

// planLoadedMsg says which features the workspace's plan lacks (and until when).
type planLoadedMsg struct {
	seq uint64
	off map[string]planWindow
}

func (m *Model) loadPlan() tea.Cmd {
	st := m.deps.App
	if st == nil {
		return nil
	}
	m.planSeq++
	seq, ctx, now := m.planSeq, m.ctx, m.now()
	return func() tea.Msg {
		off := map[string]planWindow{}
		// Sections, tags and time tracking: unless a recent 402 hides them in every
		// workspace (each change checks its own workspace).
		for _, f := range []string{plan.Sections, plan.Tags, plan.TimeTracking} {
			if w, hidden := planOffEverywhere(ctx, st, f, now); hidden {
				off[f] = w
			}
		}
		// Goals, portfolios, project templates and custom fields: the default workspace's.
		// (Task templates are hidden per project: templates.go.)
		ws, wsErr := st.Query().DefaultWorkspace(ctx)
		for _, f := range []string{plan.Goals, plan.Portfolios, plan.ProjectTemplates} {
			if w, hidden := planOffIn(ctx, st, f, ws, now); hidden {
				off[f] = w
			}
		}
		if wsErr == nil {
			if w, hidden := planOffIn(ctx, st, plan.CustomFields, ws, now); hidden {
				off[plan.CustomFields] = w
			}
		}
		return planLoadedMsg{seq: seq, off: off}
	}
}

func (m *Model) now() time.Time {
	if m.deps.Now == nil {
		return time.Now()
	}
	return m.deps.Now()
}

// planOK reports whether feature is offered now (see planLoadedMsg).
func (m *Model) planOK(feature string) bool {
	w, ok := m.planOff[feature]
	return !ok || !w.off(m.now())
}

func (m *Model) tagUseCases(now time.Time) *app.Tags {
	return m.deps.App.Tags(func() time.Time { return now })
}

// updateSectionTags handles the messages of this file.
func (m *Model) updateSectionTags(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case planLoadedMsg:
		if msg.seq != m.planSeq {
			return nil, true
		}
		m.planOff = msg.off
		return nil, true
	case tagsManageMsg:
		if msg.err != nil {
			m.status = tWriteTagsError.F(m.lang, errText(m.lang, msg.err))
			return nil, true
		}
		m.showTagManager(msg.tags)
		return nil, true
	}
	return nil, false
}

// --- sections ---

// sectionHere returns the project open and the section the cursor is on in it ("" when
// none: the list is empty, or the cursor is in その他).
func (m *Model) sectionHere() (project, section, name string) {
	project = m.currentProject()
	if project == "" {
		return "", "", ""
	}
	section, name = m.sectionUnderCursor()
	if !slices.ContainsFunc(m.currentScope().sections, func(s readmodel.SectionView) bool { return s.GID == section }) {
		return project, "", ""
	}
	return project, section, name
}

func (m *Model) startNewSection() tea.Cmd {
	if m.currentProject() == "" {
		m.status = tSectionOpenProject.In(m.lang)
		return nil
	}
	if m.sectionsNotGroups() {
		m.status = tSectionsOnlyBySection.In(m.lang)
		return nil
	}
	_, section, name := m.sectionHere()
	hint := tPromptAddHint.In(m.lang)
	if section != "" {
		hint = tSectionAddAfter.F(m.lang, name)
	}
	project := m.currentProject()
	return m.openPrompt(promptState{mode: promptNewSection, title: tPromptNewSection.In(m.lang), hint: hint,
		submit: func(m *Model, _ *promptState, name string) tea.Cmd { return m.createSection(project, section, name) }})
}

// createSection adds a section named name to project after the section after ("": the end).
func (m *Model) createSection(project, after, name string) tea.Cmd {
	if project == "" {
		return nil
	}
	sections, l := m.sections(m.deps.Now()), m.lang
	return func() tea.Msg {
		if _, err := sections.CreateHere(m.ctx, project, name, "", after); err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: tSectionAdded.F(l, name)}
	}
}

// moveSection moves the section under the cursor one place up (by -1) or down (by +1).
func (m *Model) moveSection(by int) tea.Cmd {
	if m.sectionsNotGroups() {
		m.status = tSectionsOnlyBySection.In(m.lang)
		return nil
	}
	_, section, name := m.sectionHere()
	if section == "" {
		m.status = tSectionNoneToMove.In(m.lang)
		return nil
	}
	secs := m.currentScope().sections
	i := slices.IndexFunc(secs, func(s readmodel.SectionView) bool { return s.GID == section })
	j := i + by
	if j < 0 || j >= len(secs) {
		m.status = tSectionAtEnd.F(m.lang, name)
		return nil
	}
	var before, after string
	if by < 0 {
		before = secs[j].GID
	} else {
		after = secs[j].GID
	}
	sections, l := m.sections(m.deps.Now()), m.lang
	if m.boardActive() {
		m.board.col = j // keep the moved column selected
	}
	return func() tea.Msg {
		if _, err := sections.ReorderHere(m.ctx, section, before, after); err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: tSectionMoved.F(l, name)}
	}
}

func (m *Model) confirmDeleteSection() tea.Cmd {
	if m.sectionsNotGroups() {
		m.status = tSectionsOnlyBySection.In(m.lang)
		return nil
	}
	_, section, name := m.sectionHere()
	if section == "" {
		m.status = tSectionNoneToDelete.In(m.lang)
		return nil
	}
	m.picker = newConfirm(m.lang, tSectionDeleteAsk.F(m.lang, name), nil,
		pickerItem{label: tPickDelete.In(m.lang), hint: name, act: func(m *Model) tea.Cmd { return m.deleteSection(section, name) }})
	return nil
}

func (m *Model) deleteSection(section, name string) tea.Cmd {
	sections, l := m.sections(m.deps.Now()), m.lang
	return func() tea.Msg {
		if _, err := sections.DeleteHere(m.ctx, section); err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: tSectionDeleted.F(l, name)}
	}
}

// --- tags ---

type tagsManageMsg struct {
	tags []readmodel.TagCount
	err  error
}

func (m *Model) openTagManager() tea.Cmd {
	st := m.deps.App
	return m.forHere(func() tea.Msg {
		tags, err := st.Query().ListTags(m.ctx)
		return tagsManageMsg{tags: tags, err: err}
	})
}

func (m *Model) showTagManager(tags []readmodel.TagCount) {
	if len(tags) == 0 {
		m.status = tTagNone.In(m.lang)
		return
	}
	items := make([]pickerItem, 0, len(tags))
	for _, t := range tags {
		hint := tTagCount.N(m.lang, t.Total, t.Total)
		if t.Color != "" {
			hint += "  " + t.Color
		}
		items = append(items, pickerItem{label: "#" + t.Name, hint: hint, act: func(m *Model) tea.Cmd { m.openTagActions(t); return nil }})
	}
	m.picker = &picker{title: tTagManageTitle.In(m.lang), items: items}
}

func (m *Model) openTagActions(t readmodel.TagCount) {
	m.picker = &picker{title: "#" + t.Name, items: []pickerItem{
		{label: tTagRename.In(m.lang), act: func(m *Model) tea.Cmd { return m.startRenameTag(t) }},
		{label: tTagRecolor.In(m.lang), act: func(m *Model) tea.Cmd { m.openTagColors(t); return nil }},
		{label: tPickDelete.In(m.lang), hint: tTagDeleteHint.N(m.lang, t.Total, t.Total),
			act: func(m *Model) tea.Cmd { m.confirmDeleteTag(t); return nil }},
	}}
}

func (m *Model) startRenameTag(t readmodel.TagCount) tea.Cmd {
	return m.openPrompt(promptState{mode: promptRenameTag, title: tPromptTagName.In(m.lang), hint: tPromptRenameHint.In(m.lang), value: t.Name,
		submit: func(m *Model, _ *promptState, name string) tea.Cmd { return m.renameTag(t, name) }})
}

func (m *Model) confirmDeleteTag(t readmodel.TagCount) {
	m.picker = newConfirm(m.lang, tTagDeleteAsk.N(m.lang, t.Total, t.Name, t.Total), nil,
		pickerItem{label: tPickDelete.In(m.lang), act: func(m *Model) tea.Cmd { return m.deleteTag(t) }})
}

// openTagColors offers the colors Asana takes in a write (tag.Colors), each labelled with
// the name Asana now shows for it. The current color is marked: the same name if the cache
// holds a written one, else the first color Asana shows by that name (tag.WriteColor; the
// cache holds what a pull got, red, blue, ...).
func (m *Model) openTagColors(t readmodel.TagCount) {
	current := "none"
	if tag.CanonicalColor(t.Color) != "" {
		current, _ = tag.WriteColor(tag.CanonicalColor(t.Color))
		if w, ok := tag.WriteColor(t.Color); ok {
			current = w
		}
	}
	items := []pickerItem{{label: tTagNoColor.In(m.lang), value: "none"}}
	for _, c := range tag.Colors {
		items = append(items, pickerItem{label: tTagColorShown.F(m.lang, c, tag.CanonicalColor(c)), value: c})
	}
	cursor := 0
	for i := range items {
		color, shown := items[i].value, items[i].value
		if color == "none" {
			shown = tTagNoColor.In(m.lang)
		}
		items[i].act = func(m *Model) tea.Cmd {
			return m.updateTag(t, map[string]any{"color": color}, tTagRecolored.F(m.lang, t.Name, shown))
		}
		if color == current {
			items[i].hint, cursor = tTagColorNow.In(m.lang), i
		}
	}
	m.picker = &picker{title: tTagColorTitle.F(m.lang, t.Name), items: items, cursor: cursor}
}

func (m *Model) updateTag(t readmodel.TagCount, changes map[string]any, done string) tea.Cmd {
	tags := m.tagUseCases(m.deps.Now())
	return func() tea.Msg {
		if err := tags.UpdateHere(m.ctx, t.GID, changes); err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: done}
	}
}

func (m *Model) deleteTag(t readmodel.TagCount) tea.Cmd {
	if hasGID(m.list.tagFilters, t.GID) { // (a list needing it would be empty)
		m.list.tagFilters = toggleNamed(m.list.tagFilters, namedGID{gid: t.GID})
	}
	tags, l := m.tagUseCases(m.deps.Now()), m.lang
	return func() tea.Msg {
		if err := tags.DeleteHere(m.ctx, t.GID); err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: tTagDeleted.N(l, t.Total, t.Name, t.Total)}
	}
}

// renameTag renames t; the name it has already changes nothing.
func (m *Model) renameTag(t readmodel.TagCount, name string) tea.Cmd {
	if name == t.Name {
		return nil
	}
	return m.updateTag(t, map[string]any{"name": name}, tTagRenamed.F(m.lang, name))
}

package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/domain/tag"
	"github.com/amasok/asagao/internal/i18n"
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
			m.status = tWriteTagsError.F(m.lang, i18n.Message(m.lang, msg.err))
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
	m.openPrompt(promptNewSection)
	m.prompt.newSectionAfter = section
	if section != "" {
		m.prompt.input.Placeholder = tSectionAddAfter.F(m.lang, name)
	}
	return m.prompt.input.Focus()
}

func (m *Model) createSection(name string) tea.Cmd {
	project, after := m.currentProject(), m.prompt.newSectionAfter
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
	m.picker = &picker{kind: pickDeleteSection, title: tSectionDeleteAsk.F(m.lang, name),
		items: []pickerItem{{label: tPickCancel.In(m.lang)}, {label: tPickDelete.In(m.lang), value: section, hint: name}}}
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
	return func() tea.Msg {
		tags, err := st.Query().ListTags(m.ctx)
		return tagsManageMsg{tags: tags, err: err}
	}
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
		items = append(items, pickerItem{label: "#" + t.Name, value: t.GID, hint: hint})
	}
	m.choosing.tags = tags
	m.picker = &picker{kind: pickTagManage, title: tTagManageTitle.In(m.lang), items: items}
}

// tagByGID returns the tag gid from the list shown by showTagManager.
func (m *Model) tagByGID(gid string) (readmodel.TagCount, bool) {
	i := slices.IndexFunc(m.choosing.tags, func(t readmodel.TagCount) bool { return t.GID == gid })
	if i < 0 {
		return readmodel.TagCount{}, false
	}
	return m.choosing.tags[i], true
}

func (m *Model) openTagActions(t readmodel.TagCount) {
	m.choosing.tag = t
	m.picker = &picker{kind: pickTagAction, title: "#" + t.Name, items: []pickerItem{
		{label: tTagRename.In(m.lang), value: "rename"},
		{label: tTagRecolor.In(m.lang), value: "color"},
		{label: tPickDelete.In(m.lang), value: "delete", hint: tTagDeleteHint.N(m.lang, t.Total, t.Total)},
	}}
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
		if items[i].value == current {
			items[i].hint, cursor = tTagColorNow.In(m.lang), i
		}
	}
	m.picker = &picker{kind: pickTagColor, title: tTagColorTitle.F(m.lang, t.Name), items: items, cursor: cursor}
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
	tags, l := m.tagUseCases(m.deps.Now()), m.lang
	return func() tea.Msg {
		if err := tags.DeleteHere(m.ctx, t.GID); err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: tTagDeleted.N(l, t.Total, t.Name, t.Total)}
	}
}

// handleSectionTagPicker handles a choice in the pickers of this file.
func (m *Model) handleSectionTagPicker(p *picker, item pickerItem) (tea.Cmd, bool) {
	switch p.kind {
	case pickDeleteSection:
		if item.value == "" {
			return nil, true // やめる
		}
		return m.deleteSection(item.value, item.hint), true
	case pickTagManage:
		if t, ok := m.tagByGID(item.value); ok {
			m.openTagActions(t)
		}
		return nil, true
	case pickTagAction:
		t := m.choosing.tag
		switch item.value {
		case "rename":
			m.openPrompt(promptRenameTag)
			m.prompt.input.SetValue(t.Name)
			m.prompt.input.CursorEnd()
			return m.prompt.input.Focus(), true
		case "color":
			m.openTagColors(t)
		case "delete":
			m.picker = &picker{kind: pickDeleteTag,
				title: tTagDeleteAsk.N(m.lang, t.Total, t.Name, t.Total),
				items: []pickerItem{{label: tPickCancel.In(m.lang)}, {label: tPickDelete.In(m.lang), value: t.GID}}}
		}
		return nil, true
	case pickTagColor:
		label := item.value
		if label == "none" {
			label = tTagNoColor.In(m.lang)
		}
		return m.updateTag(m.choosing.tag, map[string]any{"color": item.value}, tTagRecolored.F(m.lang, m.choosing.tag.Name, label)), true
	case pickDeleteTag:
		if item.value == "" || item.value != m.choosing.tag.GID {
			return nil, true // やめる
		}
		if hasGID(m.list.tagFilters, m.choosing.tag.GID) { // (a list needing it would be empty)
			m.list.tagFilters = toggleNamed(m.list.tagFilters, namedGID{gid: m.choosing.tag.GID})
		}
		return m.deleteTag(m.choosing.tag), true
	}
	return nil, false
}

// submitTagName renames the tag chosen in the tag manager.
func (m *Model) submitTagName(name string) tea.Cmd {
	name = strings.TrimSpace(name)
	if name == m.choosing.tag.Name {
		return nil
	}
	return m.updateTag(m.choosing.tag, map[string]any{"name": name}, tTagRenamed.F(m.lang, name))
}

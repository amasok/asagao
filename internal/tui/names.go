package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/readmodel"
)

// The names the screens show (of tasks, projects, sections, tags, people, fields, choices
// and views) come from Asana, GitHub and agents, and may hold line breaks. A name drawn over
// several lines makes a row that is not there, and pushes what is under it (the footer, a
// question) off the terminal. So:
//   - what is read for the sidebar, the list, the calendar and the detail has its names put
//     on one line as it arrives (namesOnLine),
//   - what draws a name read some other way puts it on one line itself (lineName),
//   - the frames, the header and the footer never let one line become two (flat).

// lineName is name on one line (desk.OneLine). A name that is on one line already is left
// as it is, its spaces and all.
func lineName(name string) string {
	if oneline.Fold(name) == name {
		return name
	}
	return desk.OneLine(name)
}

// flat is line, already styled, without the line breaks it should not have.
func flat(line string) string {
	if !strings.ContainsAny(line, "\r\n") {
		return line
	}
	return strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(line)
}

// namesOnLine is msg with the names in it on one line.
func namesOnLine(msg tea.Msg) tea.Msg {
	switch msg := msg.(type) {
	case scopesLoadedMsg:
		for _, ps := range [][]readmodel.ProjectView{msg.projects, msg.deskProjects, msg.ghProjects} {
			for i := range ps {
				ps[i].Name, ps[i].TeamName = lineName(ps[i].Name), lineName(ps[i].TeamName)
				lineSections(ps[i].Sections)
			}
		}
	case tasksLoadedMsg:
		for i := range msg.rows {
			msg.rows[i].header = lineName(msg.rows[i].header)
			lineTask(msg.rows[i].task)
		}
	case calendarLoadedMsg:
		for _, ts := range msg.tasks {
			lineTasks(ts)
		}
	case groupFieldsMsg:
		for i := range msg.fields {
			msg.fields[i].Name = lineName(msg.fields[i].Name)
		}
	case detailLoadedMsg:
		lineDetail(msg.d)
	}
	return msg
}

func lineSections(ss []readmodel.SectionView) {
	for i := range ss {
		ss[i].Name = lineName(ss[i].Name)
	}
}

func lineUser(u *readmodel.UserRef) {
	if u != nil {
		u.Name = lineName(u.Name)
	}
}

func lineTasks(ts []readmodel.TaskSummary) {
	for i := range ts {
		lineTask(&ts[i])
	}
}

// lineFields puts the names of fs and of their choices on one line. Their values stay as
// they are: a text field's may have several lines.
func lineFields(fs []readmodel.CustomFieldView) {
	for i := range fs {
		fs[i].Name = lineName(fs[i].Name)
		for j := range fs[i].Options {
			fs[i].Options[j].Name = lineName(fs[i].Options[j].Name)
		}
	}
}

func lineTask(t *readmodel.TaskSummary) {
	if t == nil {
		return
	}
	t.Name, t.ParentName, t.ProjectName = lineName(t.Name), lineName(t.ParentName), lineName(t.ProjectName)
	lineUser(t.Assignee)
	for i := range t.Memberships {
		ms := &t.Memberships[i]
		ms.ProjectName, ms.SectionName = lineName(ms.ProjectName), lineName(ms.SectionName)
	}
	for i := range t.Tags {
		t.Tags[i] = lineName(t.Tags[i])
	}
	for i := range t.Ancestors {
		t.Ancestors[i].Name = lineName(t.Ancestors[i].Name)
	}
	if t.CustomType != nil {
		t.CustomType.Name = lineName(t.CustomType.Name)
	}
	if t.CustomTypeStatus != nil {
		t.CustomTypeStatus.Name = lineName(t.CustomTypeStatus.Name)
	}
	if t.MySection != nil {
		t.MySection.Name = lineName(t.MySection.Name)
	}
	if t.Link != nil {
		t.Link.SectionName = lineName(t.Link.SectionName)
	}
	lineFields(t.CustomFields)
}

func lineDetail(d *readmodel.TaskDetail) {
	if d == nil {
		return
	}
	lineTask(&d.TaskSummary)
	if d.Parent != nil {
		d.Parent.Name = lineName(d.Parent.Name)
	}
	lineTasks(d.Subtasks)
	for i := range d.Stories {
		lineUser(d.Stories[i].CreatedBy)
	}
	for i := range d.Attachments {
		d.Attachments[i].Name = lineName(d.Attachments[i].Name)
	}
	for i := range d.Followers {
		lineUser(&d.Followers[i])
	}
	for i := range d.CustomTypes {
		ct := &d.CustomTypes[i]
		ct.Name = lineName(ct.Name)
		for j := range ct.Statuses {
			ct.Statuses[j].Name = lineName(ct.Statuses[j].Name)
		}
	}
	for _, ds := range [][]readmodel.DependencyView{d.Dependencies, d.Dependents} {
		for i := range ds {
			ds[i].Name = lineName(ds[i].Name)
		}
	}
	lineFields(d.DetachedFields)
	for i := range d.LocalProjects {
		p := &d.LocalProjects[i]
		p.Name, p.SectionName = lineName(p.Name), lineName(p.SectionName)
	}
}

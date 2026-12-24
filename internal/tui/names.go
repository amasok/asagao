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

// namesOnLine is msg with the names in it on one line. The tests find the names by
// themselves (names_fields_test.go): one left out here fails there.
func namesOnLine(msg tea.Msg) tea.Msg {
	switch msg := msg.(type) {
	case scopesLoadedMsg:
		for _, ps := range [][]readmodel.ProjectView{msg.projects, msg.deskProjects, msg.ghProjects} {
			for i := range ps {
				ps[i].Name, ps[i].TeamName = lineName(ps[i].Name), lineName(ps[i].TeamName)
				lineSections(ps[i].Sections)
				if gh := ps[i].GitHub; gh != nil {
					for j := range gh.Fields {
						gh.Fields[j].Name = lineName(gh.Fields[j].Name)
						lineStrings(gh.Fields[j].Options)
					}
				}
			}
		}
		for i := range msg.acts {
			msg.acts[i].Name = lineName(msg.acts[i].Name)
		}
		for i := range msg.anchors {
			lineAnchor(&msg.anchors[i])
		}
		msg.deskDefault = lineName(msg.deskDefault)
		return msg
	case tasksLoadedMsg:
		for i := range msg.rows {
			lineRow(&msg.rows[i])
		}
		for i := range msg.grouping {
			lineGroupField(&msg.grouping[i].Field)
		}
		for gid, a := range msg.anchors {
			lineAnchor(&a)
			msg.anchors[gid] = a
		}
		if msg.cardKnown != nil {
			lineStrings(msg.cardKnown.names)
		}
	case calendarLoadedMsg:
		for _, ts := range msg.tasks {
			lineTasks(ts)
		}
	case groupFieldsMsg:
		for i := range msg.fields {
			lineGroupField(&msg.fields[i])
		}
		for i := range msg.current {
			lineGroupField(&msg.current[i].Field)
		}
	case detailLoadedMsg:
		lineDetail(msg.d)
		msg.anchored.Name = lineName(msg.anchored.Name)
		lineTasks(msg.anchored.Subtasks)
		for i := range msg.pulls.Pulls {
			linePull(&msg.pulls.Pulls[i].PullSummary)
		}
		for i := range msg.pulls.RemovedByAI {
			linePull(&msg.pulls.RemovedByAI[i])
		}
		if msg.gh != nil && msg.gh.pull != nil {
			linePull(&msg.gh.pull.PullSummary)
		}
		return msg
	}
	return msg
}

func lineRow(r *row) {
	r.header = lineName(r.header)
	lineTask(r.task)
	if r.act != nil {
		r.act.Name = lineName(r.act.Name)
	}
	if r.anchor != nil {
		lineAnchor(r.anchor)
	}
	if n := r.notif; n != nil {
		n.ActorName, n.TargetName = lineName(n.ActorName), lineName(n.TargetName)
	}
}

func lineAnchor(a *readmodel.DeskAnchorSummary) {
	a.Name, a.Project = lineName(a.Name), lineName(a.Project)
}

func linePull(p *readmodel.PullSummary) { p.Title = lineName(p.Title) }

func lineStrings(ss []string) {
	for i := range ss {
		ss[i] = lineName(ss[i])
	}
}

func lineGroupField(f *readmodel.GroupField) {
	f.Name = lineName(f.Name)
	lineOptions(f.Options)
}

func lineOptions(os []readmodel.EnumOptionView) {
	for i := range os {
		os[i].Name = lineName(os[i].Name)
	}
}

// lineGitHub puts the names of an item of a GitHub Project on one line.
func lineGitHub(it *readmodel.GitHubItem) {
	it.Project.Title = lineName(it.Project.Title)
	lineStrings(it.Labels)
	for i := range it.Fields {
		f := &it.Fields[i]
		f.Name = lineName(f.Name)
		for j := range f.Options {
			f.Options[j].Name = lineName(f.Options[j].Name)
		}
		for j := range f.Iterations {
			f.Iterations[j].Title = lineName(f.Iterations[j].Title)
		}
	}
	if it.GitHubItemDetails != nil {
		for i := range it.LinkedPulls {
			it.LinkedPulls[i].Title = lineName(it.LinkedPulls[i].Title)
		}
	}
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
		lineOptions(fs[i].Options)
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
	lineStrings(t.Tags)
	if t.GitHub != nil {
		lineGitHub(t.GitHub)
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

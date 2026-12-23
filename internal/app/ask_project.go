package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The material of a question about a project (Issue #262, openspec/changes/archive/2026-12-15-agent-chat
// design.md 3 章 project): its tasks (not their subtasks) by section, the local-only
// tasks placed in it, and the tasks completed lately, from the cache only. A local-only
// project too.

// The limits of a project's material.
const (
	AskProjectMax       = 1000 // tasks
	AskProjectDoneDays  = 14   // completed tasks: those completed in the last days
	askProjectDescChars = 200  // the head of each task's description
	askProjectNoteChars = 2000 // the head of the project's description
)

// askProject is AskText for AskScopeProject.
func (q Query) askProject(ctx context.Context, l i18n.Lang, in AskInput, question string) (AskResult, error) {
	arg := strings.TrimSpace(in.Project)
	if arg == "" {
		return AskResult{}, i18n.Errorf(tAskNoProject)
	}
	g, place, err := q.ResolveProjectAny(ctx, arg)
	if err != nil {
		return AskResult{}, err
	}
	if place == gid.PlaceGitHub {
		return AskResult{}, ErrAskGitHub
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	since := now.AddDate(0, 0, -AskProjectDoneDays)
	w := askWordsIn(askLang(l, in))

	// The project: its name, description and sections.
	var name, notes, where string
	var sections []readmodel.SectionView
	if place == gid.PlaceDesk {
		v, o, err := q.DeskProjectDetail(ctx, g)
		if err != nil {
			return AskResult{}, err
		}
		name, notes, sections = v.Name, o.Notes, v.Sections
		where = fmt.Sprintf(w.projectDesk, oneline.String(name), g)
	} else {
		unfetched := false
		if ps, err := q.ListProjects(ctx, false); err != nil {
			return AskResult{}, err
		} else {
			for _, p := range ps {
				if p.GID == g {
					name, unfetched = p.Name, p.Unfetched
				}
			}
		}
		if unfetched {
			some, err := q.ListTasks(ctx, readmodel.TaskFilter{ProjectGID: g, Limit: 1})
			if err != nil {
				return AskResult{}, err
			}
			if len(some) == 0 {
				return AskResult{}, i18n.Errorf(tAskProjectUnsynced)
			}
		}
		if o, err := q.ProjectOverview(ctx, g); err == nil && o != nil {
			notes = o.Notes
			if name == "" {
				name = o.Name
			}
		} else if err != nil && !errors.Is(err, readmodel.ErrNotFound) {
			return AskResult{}, err
		}
		if sections, err = q.ProjectSections(ctx, g); err != nil {
			return AskResult{}, err
		}
		synced := w.notFetched
		if st, err := q.Stats(ctx); err == nil && st.LastSync != nil {
			synced = st.LastSync.Local().Format("2006-01-02 15:04")
		}
		where = fmt.Sprintf(w.project, oneline.String(name), g, synced)
	}

	// The tasks, at most AskProjectMax: the incomplete ones (Asana's, then the local-only
	// ones placed there), then those completed lately.
	f, t := false, true
	var open, done []readmodel.TaskSummary
	left := func() int { return AskProjectMax + 1 - len(open) - len(done) }
	if place == gid.PlaceAsana {
		got, err := q.ListTasks(ctx, readmodel.TaskFilter{ProjectGID: g, Completed: &f, Limit: left()})
		if err != nil {
			return AskResult{}, err
		}
		open = append(open, got...)
	}
	deskTasks := func(completed *bool, after string) ([]readmodel.TaskSummary, error) {
		if q.Desk == nil || left() <= 0 {
			return nil, nil
		}
		got, err := q.Desk.DeskTasks(ctx, readmodel.TaskFilter{ProjectGID: g, Completed: completed, ModifiedAfter: after, Limit: left()})
		var out []readmodel.TaskSummary
		for _, r := range got {
			if !gid.IsGitHub(r.SendingTo) { // sent to GitHub: not asked about
				out = append(out, r)
			}
		}
		return out, err
	}
	got, err := deskTasks(&f, "")
	if err != nil {
		return AskResult{}, err
	}
	open = append(open, got...)
	recent := func(rs []readmodel.TaskSummary) {
		for _, r := range rs {
			if at, err := time.Parse(time.RFC3339Nano, r.CompletedAt); err == nil && !at.Before(since) {
				done = append(done, r)
			}
		}
	}
	after := since.UTC().Format(time.RFC3339)
	if place == gid.PlaceAsana && left() > 0 {
		got, err := q.ListTasks(ctx, readmodel.TaskFilter{ProjectGID: g, Completed: &t, ModifiedAfter: after, SortByModified: true, Limit: left()})
		if err != nil {
			return AskResult{}, err
		}
		recent(got)
	}
	if got, err = deskTasks(&t, after); err != nil {
		return AskResult{}, err
	}
	recent(got)
	// The Asana tasks listed in a local project by reference (Issue #313, design.md 8 章),
	// within the limit: from the cache, or by the name last seen when it has them no more.
	var links []readmodel.TaskSummary
	var linksMissing []readmodel.DeskLinkRow
	if place == gid.PlaceDesk && q.Desk != nil {
		if links, linksMissing, err = q.askLinks(ctx, g, left); err != nil {
			return AskResult{}, err
		}
	}
	over := len(open)+len(done)+len(links)+len(linksMissing) > AskProjectMax
	if over {
		switch room := AskProjectMax - len(open) - len(done); {
		case len(open) > AskProjectMax:
			open, done, links, linksMissing = open[:AskProjectMax], nil, nil, nil
		case room < 0:
			done, links, linksMissing = done[:AskProjectMax-len(open)], nil, nil
		case len(links) > room:
			links, linksMissing = links[:room], nil
		default:
			linksMissing = linksMissing[:room-len(links)]
		}
	}

	in.Redact.Tasks(open)
	in.Redact.Tasks(done)
	in.Redact.Tasks(links)

	// The material's gids, and the descriptions.
	res := AskResult{Target: g, TargetName: name, Material: AskMaterial{Names: map[string]string{}}}
	var asana, local []string
	for _, r := range slices.Concat(open, done, links) {
		res.Material.Tasks = append(res.Material.Tasks, r.GID)
		res.Material.Names[r.GID] = r.Name
		if isDesk(r.GID) {
			local = append(local, r.GID)
		} else {
			asana = append(asana, r.GID)
		}
	}
	for _, s := range sections {
		res.Material.Sections = append(res.Material.Sections, s.GID)
		res.Material.Names[s.GID] = s.Name
	}
	taskNotes, err := q.askNotes(ctx, asana, local)
	if err != nil {
		return AskResult{}, err
	}

	// The groups: no section (when some task has none known), each section in order, and
	// the completed ones.
	sectionOf := func(r readmodel.TaskSummary) string {
		for _, m := range r.Memberships {
			if m.ProjectGID == g {
				return m.SectionGID
			}
		}
		return ""
	}
	at := map[string]int{}
	for i, s := range sections {
		at[s.GID] = i + 1
	}
	byGroup := make([][]readmodel.TaskSummary, len(sections)+1)
	for _, r := range open {
		byGroup[at[sectionOf(r)]] = append(byGroup[at[sectionOf(r)]], r) // unknown sections: 0
	}
	a := &askList{w: w, count: len(open) + len(done)}
	line := func(r readmodel.TaskSummary, group int) askLine {
		mark := " "
		if r.Completed {
			mark = "x"
		}
		var s string
		if r.Place == gid.PlaceDesk {
			s = fmt.Sprintf(w.deskLine, "", mark, oneline.String(r.Name), r.GID)
		} else {
			subs := ""
			if r.NumSubtasks > 0 {
				subs = fmt.Sprintf(w.subtaskCount, r.NumSubtasks)
			}
			s = fmt.Sprintf(w.projectLine, mark, oneline.String(r.Name), r.GID, askAssignee(r.Assignee, w), askDue(r, w), subs)
		}
		desc := ""
		if h := askDescHead(taskNotes[r.GID].Notes, askProjectDescChars); h != "" {
			desc = fmt.Sprintf(w.lineDesc, "", h)
		}
		return askLine{line: s, desc: desc, depth: 1, done: r.Completed, group: group}
	}
	group := 0
	for i, rs := range byGroup {
		if i == 0 && len(rs) == 0 {
			continue
		}
		if i == 0 {
			a.groups = append(a.groups, fmt.Sprintf(w.sectionNone, len(rs)))
		} else {
			a.groups = append(a.groups, fmt.Sprintf(w.section0, oneline.String(sections[i-1].Name), len(rs)))
		}
		for _, r := range rs {
			a.lines = append(a.lines, line(r, group))
		}
		group++
	}
	if len(links)+len(linksMissing) > 0 { // (Issue #313)
		a.groups = append(a.groups, fmt.Sprintf(w.linksHead, len(links)+len(linksMissing)))
		for _, r := range links {
			l := line(r, group)
			l.line = fmt.Sprintf(w.linkLine, askMark(r.Completed), oneline.String(r.Name), r.GID, askAssignee(r.Assignee, w),
				askDue(r, w), askMemberships(r, w))
			l.done = false // (cut with the incomplete lines: they are what the project lists)
			a.lines = append(a.lines, l)
		}
		for _, m := range linksMissing {
			a.lines = append(a.lines, askLine{line: fmt.Sprintf(w.linkMissing, oneline.String(m.Name), m.TaskGID), depth: 1, group: group})
		}
		group++
	}
	if len(done) > 0 {
		a.groups = append(a.groups, fmt.Sprintf(w.completedHead, AskProjectDoneDays, len(done)))
		for _, r := range done {
			a.lines = append(a.lines, line(r, group))
		}
	}
	// The cut order (design.md 3 章): the completed lines, the descriptions from the
	// bottom, the incomplete lines from the bottom section, then the project's description.
	for _, pass := range []struct{ desc, done bool }{{false, true}, {true, false}, {false, false}} {
		for i := len(a.lines) - 1; i >= 0; i-- {
			if a.lines[i].done == pass.done {
				a.order = append(a.order, askCut{i: i, desc: pass.desc})
			}
		}
	}
	a.head = askProjectHead(w, where, notes, over, -1)
	a.cutHead = func(budget int) string {
		base := askProjectHead(w, where, "", over, 0)
		return askProjectHead(w, where, notes, over, max(budget-len(base), 0))
	}

	// The text: the preface, the question, and the fenced material.
	marker := "ASAGAO-TASK-" + askNonce()
	head := askPreface(w, w.introProject, in, true) + fmt.Sprintf(w.headingsProject, question, askHistoryOf(w, in), askHeadingOf(in, name, g), marker)
	tail := marker + ">>>\n"
	limit := askTextMax(in)
	body := a.fit(limit - len(head) - len(tail))
	if len(head)+len(body)+len(tail) > limit { // at last the section itself
		keep := limit - len(head) - len(tail) - len(w.sectionCut)
		body = cutBytes(body, max(keep, 0)) + w.sectionCut
	}
	res.Text = head + body + tail
	return res, nil
}

// askLinks reads the Asana tasks listed in local project g by reference (Issue #313), at
// most left() of them: those in the cache (in the order of the sections and positions),
// and those it has no more (by the name last seen).
func (q Query) askLinks(ctx context.Context, g string, left func() int) ([]readmodel.TaskSummary, []readmodel.DeskLinkRow, error) {
	rows, err := q.Desk.DeskLinksOf(ctx, g)
	if err != nil || len(rows) == 0 || left() <= 0 {
		return nil, nil, err
	}
	if len(rows) > left() {
		rows = rows[:left()]
	}
	var gids []string
	for _, r := range rows {
		if !r.Missing {
			gids = append(gids, r.TaskGID)
		}
	}
	byGID := map[string]readmodel.TaskSummary{}
	if len(gids) > 0 {
		found, err := q.ListTasks(ctx, readmodel.TaskFilter{GIDs: gids})
		if err != nil {
			return nil, nil, err
		}
		for _, t := range found {
			byGID[t.GID] = t
		}
	}
	var links []readmodel.TaskSummary
	var missing []readmodel.DeskLinkRow
	for _, r := range rows {
		if t, ok := byGID[r.TaskGID]; ok {
			links = append(links, t)
		} else {
			missing = append(missing, r)
		}
	}
	return links, missing, nil
}

// askMark is a task's mark in the material: x when it is completed.
func askMark(completed bool) string {
	if completed {
		return "x"
	}
	return " "
}

// askMemberships names the Asana projects (and sections) task t is in, for the material.
func askMemberships(t readmodel.TaskSummary, w askWords) string {
	var parts []string
	for _, m := range t.Memberships {
		s := oneline.String(m.ProjectName)
		if m.SectionName != "" {
			s += " / " + oneline.String(m.SectionName)
		}
		parts = append(parts, s)
	}
	if len(parts) == 0 {
		return w.none
	}
	return strings.Join(parts, w.listSep)
}

// askProjectHead is the first lines of a project's material: where it is, its description
// (its head within askProjectNoteChars; within room bytes too when room >= 0, with a note
// that it was cut), and the note of the limit.
func askProjectHead(w askWords, where, notes string, over bool, room int) string {
	var b strings.Builder
	b.WriteString(where)
	desc := strings.TrimSpace(notes)
	if desc != "" {
		cut := false
		if c := cutRunes(desc, askProjectNoteChars); c != desc {
			desc, cut = c, true
		}
		quoted := "> " + strings.ReplaceAll(desc, "\n", "\n> ") + "\n"
		note := 0 // the note that it was cut counts in the room too
		if cut {
			note = len(w.projectDescCut)
		}
		if room >= 0 && len(w.projectDesc)+len(quoted)+note > room {
			quoted = cutBytes(quoted, max(room-len(w.projectDesc)-len(w.projectDescCut)-1, 0))
			if quoted != "" {
				quoted += "\n"
			}
			cut = true
		}
		b.WriteString(w.projectDesc)
		b.WriteString(quoted)
		if cut {
			b.WriteString(w.projectDescCut)
		}
	}
	if over {
		fmt.Fprintf(&b, w.overLimit, AskProjectMax)
	}
	return b.String()
}

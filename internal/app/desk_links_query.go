package app

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// Reading the Asana tasks listed in local projects by reference (Issue #313,
// openspec/changes/archive/2026-12-21-local-link design.md 4 章).

// withLinks adds to local (the local tasks of in's local project, as DeskTasks read them)
// the Asana tasks listed in it by reference: read from the cache (ListTasks with their
// gids) with in's conditions, except the project and section, and the default assignee
// (me), which does not narrow them; in the order of the sections, after the local tasks of
// each (by change time when the filter sorts by it). A reference whose task is not in the
// cache is listed (Missing) only when the filter says nothing but the state.
func (q Query) withLinks(ctx context.Context, in TaskList, local []readmodel.TaskSummary) ([]readmodel.TaskSummary, error) {
	f := in.Filter
	if !in.AssigneeDefaulted && len(f.LocalAssignees) > 0 && len(f.AssigneeGIDs) == 0 {
		return local, nil // (me not known before a sync: no Asana task is known to be mine)
	}
	links, err := q.Desk.DeskLinksOf(ctx, f.ProjectGID)
	if err != nil {
		return nil, err
	}
	if f.SectionGID != "" {
		links = slices.DeleteFunc(links, func(l readmodel.DeskLinkRow) bool { return l.SectionGID != f.SectionGID })
	}
	if len(links) == 0 {
		return local, nil
	}
	gids := make([]string, 0, len(links))
	for _, l := range links {
		if !l.Missing {
			gids = append(gids, l.TaskGID)
		}
	}
	lf := f
	lf.ProjectGID, lf.SectionGID, lf.Limit, lf.GIDs = "", "", 0, gids
	if in.AssigneeDefaulted {
		lf.AssigneeGIDs = nil
	}
	lf.LocalAssignees = nil
	byGID := map[string]readmodel.TaskSummary{}
	if len(gids) > 0 {
		found, err := q.ListTasks(ctx, lf)
		if err != nil {
			return nil, err
		}
		for _, t := range found {
			byGID[t.GID] = t
		}
	}
	missing := onlyState(in)
	var refs []readmodel.TaskSummary
	for _, l := range links {
		link := &readmodel.TaskLink{ProjectGID: l.ProjectGID, SectionGID: l.SectionGID, SectionName: l.SectionName}
		if t, ok := byGID[l.TaskGID]; ok {
			t.Linked, t.Link = true, link
			refs = append(refs, t)
		} else if l.Missing && missing {
			refs = append(refs, readmodel.TaskSummary{GID: l.TaskGID, Name: l.Name, Linked: true, Missing: true, Link: link,
				Memberships: []readmodel.MembershipView{}, Tags: []string{}})
		}
	}
	if len(refs) == 0 {
		return local, nil
	}
	out := append(slices.Clip(local), refs...)
	if f.SortByModified {
		slices.SortStableFunc(out, func(a, b readmodel.TaskSummary) int {
			return modifiedTime(b).Compare(modifiedTime(a)) // newest first
		})
		return out, nil
	}
	// the sections' order: each section's local tasks, then its references
	order := map[string]int{}
	if p, err := q.Desk.DeskProject(ctx, f.ProjectGID); err == nil {
		for i, s := range p.Sections {
			order[s.GID] = i
		}
	} else {
		return nil, err
	}
	sectionOf := func(t readmodel.TaskSummary) int {
		s := ""
		if t.Link != nil {
			s = t.Link.SectionGID
		} else if len(t.Memberships) > 0 {
			s = t.Memberships[0].SectionGID
		}
		if i, ok := order[s]; ok {
			return i
		}
		return len(order)
	}
	slices.SortStableFunc(out, func(a, b readmodel.TaskSummary) int {
		if c := cmp.Compare(sectionOf(a), sectionOf(b)); c != 0 {
			return c
		}
		return cmp.Compare(linkRank(a), linkRank(b))
	})
	return out, nil
}

// linkRank puts a local task before a reference.
func linkRank(t readmodel.TaskSummary) int {
	if t.Linked {
		return 1
	}
	return 0
}

// onlyState reports whether in's filter says nothing but the tasks' state (incomplete,
// completed or all) and the default assignee: a reference whose task is not in the cache
// is listed then only (its fields are not known, design.md 4 章).
func onlyState(in TaskList) bool {
	f := in.Filter
	return (in.AssigneeDefaulted || len(f.AssigneeGIDs) == 0) && !f.AssigneeLocalValues && len(f.LocalAssignees) == 0 &&
		len(f.Tags) == 0 && len(f.Fields) == 0 && f.DueBefore == "" && f.DueAfter == "" && f.ModifiedAfter == "" &&
		strings.TrimSpace(f.Query) == "" && f.Subtype == "" && f.GIDs == nil && !f.Blocked && !f.SortByModified
}

// FillLocalProjects sets d's LocalProjects: the local projects an Asana task is listed in
// (Issue #313, design.md 3.3: get_task's and task show's local_projects).
func (q Query) FillLocalProjects(ctx context.Context, d *readmodel.TaskDetail) error {
	if q.Desk == nil || d == nil || !gid.IsServer(d.GID) {
		return nil
	}
	ps, err := q.Desk.DeskLinkedProjectsOf(ctx, d.GID)
	if err != nil {
		return err
	}
	d.LocalProjects = ps
	return nil
}

package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// What a delete of a local project keeps of the Asana tasks listed in it by reference,
// and how a restore puts them back (Issue #313, openspec/changes/archive/2026-12-21-local-link design.md 8
// 章); `asagao local export` writes them too.

// deskLinksOrder orders the references of one local project: by section, then position.
const deskLinksOrder = ` ORDER BY COALESCE(s.position, 1 << 62), l.section_gid, l.position, l.rowid`

// deskProjectLinks returns the references of local project project, in the order of its
// sections and their positions, with the Asana projects each task was last seen in.
func deskProjectLinks(ctx context.Context, q dbQuerier, project string) ([]readmodel.DeskLinkRow, error) {
	return deskRows(ctx, q, func(scan func(...any) error) (readmodel.DeskLinkRow, error) {
		var pj string
		r, err := scanDeskLink(func(dest ...any) error { return scan(append(dest, &pj)...) })
		if err == nil {
			r.AsanaProjects = linkProjectsOf(pj)
		}
		return r, err
	}, "SELECT "+deskLinkColumns+`, l.asana_projects FROM desk_links l
		LEFT JOIN desk_sections s ON s.gid = l.section_gid WHERE l.project_gid = ?`+deskLinksOrder, project)
}

// maxLinkTaskProjects is how many Asana projects of one referenced task are kept (a task
// is in a few; a backup edited by hand may say more).
const maxLinkTaskProjects = 50

// linkProjectsOf reads desk_links.asana_projects (none for what cannot be read).
func linkProjectsOf(v string) []string {
	var pj []string
	if json.Unmarshal([]byte(v), &pj) != nil {
		return []string{}
	}
	return linkProjects(pj)
}

// linkProjects is the Asana projects' gids of pj, each once, at most maxLinkTaskProjects.
func linkProjects(pj []string) []string {
	out := []string{}
	for _, p := range pj {
		if asanaGID(p) && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	if len(out) > maxLinkTaskProjects {
		out = out[:maxLinkTaskProjects]
	}
	return out
}

// maxGIDLen bounds a gid the references keep or a sync sends back to Asana (a real one is
// some 16 digits).
const maxGIDLen = 32

// asanaGID reports whether g is a server gid of at most maxGIDLen characters: what the
// references keep as an Asana project, and what a sync looks for again (design.md 7・8 章).
func asanaGID(g string) bool {
	return len(g) <= maxGIDLen && gid.IsServer(g)
}

// restoredTaskGID reports whether g, the task of a reference read from a restore's file
// (one may edit it), is an Asana task's gid: digits only, at most maxGIDLen of them
// (design.md 8 章).
func restoredTaskGID(g string) bool {
	if !asanaGID(g) {
		return false
	}
	for i := 0; i < len(g); i++ {
		if g[i] < '0' || g[i] > '9' {
			return false
		}
	}
	return true
}

// restoreLinks puts back the references of the projects restored (out.Projects) as they
// were: in their section (the project's first one when it is gone), at their position.
// One that is not an Asana task's gid, of a project not restored, listed there already or
// over desk.MaxProjectLinks, MaxLinks or MaxTaskLinks is skipped and counted in
// out.LinksSkipped (design.md 8 章: the task need not be in the cache).
func (w *deskWrite) restoreLinks(links []readmodel.DeskLinkRow, out *readmodel.DeskRestored) error {
	for _, l := range links {
		ok, err := w.restoreLink(l, out.Projects)
		if err != nil {
			return err
		}
		if ok {
			out.Links++
		} else {
			out.LinksSkipped++
		}
	}
	return nil
}

// restoreLink is restoreLinks of one reference: false when it is skipped.
func (w *deskWrite) restoreLink(l readmodel.DeskLinkRow, restored []string) (bool, error) {
	if !restoredTaskGID(l.TaskGID) || !slices.Contains(restored, l.ProjectGID) {
		return false, nil
	}
	var inProject, all, ofTask, here int
	if err := w.tx.QueryRowContext(w.ctx, `SELECT (SELECT count(*) FROM desk_links WHERE project_gid = ?1),
		(SELECT count(*) FROM desk_links), (SELECT count(*) FROM desk_links WHERE task_gid = ?2),
		(SELECT count(*) FROM desk_links WHERE project_gid = ?1 AND task_gid = ?2)`, l.ProjectGID, l.TaskGID).Scan(
		&inProject, &all, &ofTask, &here); err != nil {
		return false, err
	}
	if here > 0 || inProject >= desk.MaxProjectLinks || all >= desk.MaxLinks || ofTask >= desk.MaxTaskLinks {
		return false, nil
	}
	section := l.SectionGID
	sec, err := deskSectionRow(w.ctx, w.tx, section)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return false, err
	}
	if err != nil || sec.ProjectGID != l.ProjectGID {
		if section, err = w.firstSection(l.ProjectGID); err != nil {
			return false, err
		}
	}
	projects := l.AsanaProjects
	if cached, err := taskProjectsTx(w.ctx, w.tx, l.TaskGID); err != nil {
		return false, err
	} else if len(cached) > 0 {
		projects = cached
	}
	pj, err := json.Marshal(linkProjects(projects))
	if err != nil {
		return false, err
	}
	if err := w.restoreAnchor(readmodel.DeskAnchorRow{GID: l.TaskGID, Kind: anchorKindTask, Name: l.Name, CreatedAt: w.at}); err != nil {
		return false, err
	}
	if _, err := w.exec(`INSERT INTO desk_links(task_gid, project_gid, section_gid, position, created_at, created_by, asana_projects)
		VALUES(?1, ?2, ?3, CASE WHEN ?4 > 0 THEN ?4 ELSE (SELECT COALESCE(MAX(position), 0) + 1 FROM desk_links
			WHERE project_gid = ?2 AND section_gid = ?3) END, ?5, ?6, ?7)`,
		l.TaskGID, l.ProjectGID, section, l.Position, l.CreatedAt, l.CreatedBy, string(pj)); err != nil {
		return false, err
	}
	return true, nil
}

// deskLinksExport returns the references of the local projects projects, for `asagao
// local export` (DeskExport): in each project's order, the names as last seen.
func deskLinksExport(ctx context.Context, q dbQuerier, projects []readmodel.DeskProjectRow) ([]readmodel.DeskLinkRow, error) {
	var out []readmodel.DeskLinkRow
	for _, p := range projects {
		ls, err := deskRows(ctx, q, scanDeskLink, "SELECT "+deskLinkColumns+` FROM desk_links l
			LEFT JOIN desk_sections s ON s.gid = l.section_gid WHERE l.project_gid = ?`+deskLinksOrder, p.GID)
		if err != nil {
			return nil, err
		}
		out = append(out, ls...)
	}
	return out, nil
}

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Local-only tasks placed in an Asana project and section (Issue #151, design 2 章 and 3
// 章, 段 2): desk_tasks rows whose project_gid is the Asana project's gid and section_gid
// one of its sections' (their subtasks have the project too, in no section). They are
// desk rows like the others: never sent, kept by syncs and resets. desk_anchors remembers
// the project's and the section's names as last known, so that they can still be shown
// when the project or the section leaves the cache. Only a project (and a section of it)
// in the cache, and not being deleted, can take new ones.

// The kinds of desk_anchors besides anchorKindTask.
const (
	anchorKindProject = "project"
	anchorKindSection = "section"
)

// ErrNotPlace reports a place given for a local-only task that is not an Asana project
// (or a section of it) in the cache (readmodel's ErrNotFound).
var ErrNotPlace = fmt.Errorf("not an Asana project or section in the cache: %w", ErrNotFound)

// placeIn checks the place a local-only task goes to, with more tasks (it and its
// subtasks) coming into project: a local project and one of its sections (its first one
// for ""), or an Asana project in the cache and one of its sections (its first one for "",
// none when it has none). It returns the section.
func (w *deskWrite) placeIn(project, section string, more int) (string, error) {
	if !desk.IsAnchor(project) {
		if _, err := w.writableProject(project); err != nil {
			return "", err
		}
		return w.sectionOf(project, section)
	}
	if _, err := w.placedProject(project); err != nil {
		return "", err
	}
	section, err := w.placedSection(project, section)
	if err != nil {
		return "", err
	}
	return section, w.checkProjectTasks(project, more)
}

// projectOfSection is the project of section g: a local one's, or an Asana one's in the
// cache.
func (w *deskWrite) projectOfSection(g string) (string, error) {
	if !desk.IsAnchor(g) {
		sec, err := w.writableSection(g)
		return sec.ProjectGID, err
	}
	var project string
	err := w.tx.QueryRowContext(w.ctx, "SELECT project_gid FROM sections WHERE gid = ?", g).Scan(&project)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("Asana section %s: %w", g, ErrNotPlace)
	}
	return project, err
}

// placedProject checks that g is an Asana project in the cache, and records it (its name,
// now) in desk_anchors. It returns its name.
func (w *deskWrite) placedProject(g string) (string, error) {
	var name string
	err := w.tx.QueryRowContext(w.ctx, "SELECT name FROM projects WHERE gid = ?", g).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("Asana project %s: %w", g, ErrNotPlace)
	} else if err != nil {
		return "", err
	}
	name = desk.OneLine(name)
	_, err = w.exec(`INSERT INTO desk_anchors(gid, kind, name, created_at, changed_at) VALUES(?1, ?2, ?3, ?4, ?4)
		ON CONFLICT(gid) DO UPDATE SET name = ?3, changed_at = ?4`, g, anchorKindProject, name, w.at)
	return name, err
}

// placedSection checks that section is a section of Asana project project in the cache
// (not being deleted), or returns the project's first one for "" ("" when it has none),
// and records it in desk_anchors.
func (w *deskWrite) placedSection(project, section string) (string, error) {
	if section == "" { // (one made offline, "local:…", is not one yet: it is not taken)
		err := w.tx.QueryRowContext(w.ctx, `SELECT gid FROM sections WHERE project_gid = ? AND gid NOT LIKE 'local:%'
			AND gid NOT IN (SELECT task_gid FROM outbox WHERE kind = ? AND `+stateSQL("state", outbox.Undelivered)+`)
			ORDER BY position, rowid LIMIT 1`, project, OpDeleteSection).Scan(&section)
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		} else if err != nil {
			return "", err
		}
	}
	if !desk.IsAnchor(section) { // made offline, or GitHub's: not an Asana section yet
		return "", fmt.Errorf("section %s is not in Asana yet; place the task once it is sent: %w", section, ErrNotPlace)
	}
	var name, in string
	err := w.tx.QueryRowContext(w.ctx, "SELECT name, project_gid FROM sections WHERE gid = ?", section).Scan(&name, &in)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", fmt.Errorf("Asana section %s: %w", section, ErrNotPlace)
	case err != nil:
		return "", err
	case in != project:
		return "", fmt.Errorf("Asana section %s is not in project %s: %w", section, project, ErrNotPlace)
	}
	if err := w.checkNotDeleted(OpDeleteSection, section, tSectionPendingDelete); err != nil {
		return "", err
	}
	_, err = w.exec(`INSERT INTO desk_anchors(gid, kind, name, project_gid, created_at, changed_at) VALUES(?1, ?2, ?3, ?4, ?5, ?5)
		ON CONFLICT(gid) DO UPDATE SET name = ?3, project_gid = ?4, changed_at = ?5`,
		section, anchorKindSection, desk.OneLine(name), project, w.at)
	return section, err
}

// checkNotDeleted refuses to place something on Asana's g (a task or a section) while
// its delete waits in the outbox: it is going away.
func (w *deskWrite) checkNotDeleted(kind Kind, g string, refused i18n.Text) error {
	var n int
	if err := w.tx.QueryRowContext(w.ctx, "SELECT count(*) FROM outbox WHERE kind = ? AND task_gid = ? AND "+stateSQL("state", outbox.Undelivered), kind, g).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return i18n.Errorf(refused, ErrNotFound)
	}
	return nil
}

// checkProjectTasks refuses more local-only tasks in Asana project g when they would make
// more than desk.MaxProjectTasks there (all levels). It runs in the write's transaction,
// which holds the write lock: two processes adding at once do not pass it both.
func (w *deskWrite) checkProjectTasks(g string, more int) error {
	if more <= 0 {
		return nil
	}
	var n int
	if err := w.tx.QueryRowContext(w.ctx, "SELECT count(*) FROM desk_tasks t WHERE t.project_gid = ? AND "+deskTaskShown, g).Scan(&n); err != nil {
		return err
	}
	if n+more > desk.MaxProjectTasks {
		return i18n.Errorf(tProjectTasksFull, desk.MaxProjectTasks, ErrDeskFull)
	}
	return nil
}

// touchPlace records that what is placed in Asana project project (and section) changed
// now (their names too, when they are in the cache). Nothing for a local project.
func (w *deskWrite) touchPlace(project, section string) error {
	if !desk.IsAnchor(project) {
		return nil
	}
	name, cached, err := w.cachedName("projects", project)
	if err != nil {
		return err
	}
	if _, err := w.exec(`INSERT INTO desk_anchors(gid, kind, name, created_at, changed_at) VALUES(?1, ?2, ?3, ?4, ?4)
		ON CONFLICT(gid) DO UPDATE SET changed_at = ?4, name = CASE WHEN ?5 THEN ?3 ELSE desk_anchors.name END`,
		project, anchorKindProject, name, w.at, cached); err != nil {
		return err
	}
	if !desk.IsAnchor(section) {
		return nil
	}
	if name, cached, err = w.cachedName("sections", section); err != nil {
		return err
	}
	_, err = w.exec(`INSERT INTO desk_anchors(gid, kind, name, project_gid, created_at, changed_at) VALUES(?1, ?2, ?3, ?4, ?5, ?5)
		ON CONFLICT(gid) DO UPDATE SET changed_at = ?5, name = CASE WHEN ?6 THEN ?3 ELSE desk_anchors.name END`,
		section, anchorKindSection, name, project, w.at, cached)
	return err
}

// cachedName is the name of g in the cache's table ("projects", "sections" or "tasks"),
// on one line as desk_anchors keeps names, and whether the cache has g.
func (w *deskWrite) cachedName(table, g string) (string, bool, error) {
	var name string
	err := w.tx.QueryRowContext(w.ctx, "SELECT name FROM "+table+" WHERE gid = ?", g).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return desk.OneLine(name), err == nil, err
}

// placeName is the name of Asana project or section g: the cache's, else as last known
// ("" for none). table is "projects" or "sections".
func placeName(ctx context.Context, q dbQuerier, table, g string) (string, error) {
	var name string
	err := q.QueryRowContext(ctx, `SELECT COALESCE((SELECT name FROM `+table+` WHERE gid = ?1),
		(SELECT name FROM desk_anchors WHERE gid = ?1), '')`, g).Scan(&name)
	return desk.OneLine(name), err
}

// DeskPlacedOpen counts the incomplete local-only tasks (subtasks too) placed in each Asana
// project, by the project's gid (Issue #151 段 2: the TUI's sidebar).
func (s *Store) DeskPlacedOpen(ctx context.Context) (map[string]int, error) {
	out := map[string]int{}
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT t.project_gid, count(*) FROM desk_tasks t
			WHERE t.project_gid <> '' AND instr(t.project_gid, ':') = 0 AND t.completed = 0 AND `+deskTaskShown+`
			GROUP BY t.project_gid`) // (an Asana project's gid has no "desk:" or other prefix)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var g string
			var n int
			if err := rows.Scan(&g, &n); err != nil {
				return err
			}
			out[g] = n
		}
		return rows.Err()
	})
	return out, err
}

// DeskPlaceNames returns the names of the project and section a desk task is in: a local
// project's, or an Asana project's (the cache's, else as last known), on one line.
func (s *Store) DeskPlaceNames(ctx context.Context, project, section string) (string, string, error) {
	var p, sec string
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		var err error
		p, sec, err = deskPlaceNames(ctx, tx, project, section)
		return err
	})
	return p, sec, err
}

// deskPlaceNames are the names of a desk task's project and section: a local project's,
// or an Asana project's (and section's) as placeName reads them.
func deskPlaceNames(ctx context.Context, q dbQuerier, project, section string) (string, string, error) {
	var p, s string
	if desk.IsAnchor(project) {
		var err error
		if p, err = placeName(ctx, q, "projects", project); err != nil {
			return "", "", err
		}
		if section != "" {
			s, err = placeName(ctx, q, "sections", section)
		}
		return p, s, err
	}
	if project != "" {
		if err := q.QueryRowContext(ctx, "SELECT name FROM desk_projects WHERE gid = ?", project).Scan(&p); err != nil && err != sql.ErrNoRows {
			return "", "", err
		}
	}
	if section != "" {
		if err := q.QueryRowContext(ctx, "SELECT name FROM desk_sections WHERE gid = ?", section).Scan(&s); err != nil && err != sql.ErrNoRows {
			return "", "", err
		}
	}
	return p, s, nil
}

// placedOf returns where desk task t is placed in Asana: the project and the section of
// its tree's top-level task, "" when it is in a local project or hangs on an Asana task.
func placedOf(ctx context.Context, q dbQuerier, t readmodel.DeskTaskRow) (project, section string, err error) {
	if !desk.IsAnchor(t.ProjectGID) {
		return "", "", nil
	}
	for i := 0; i < 1000 && t.ParentGID != ""; i++ {
		if t, err = deskTaskRow(ctx, q, t.ParentGID); err != nil {
			return "", "", err
		}
	}
	return t.ProjectGID, t.SectionGID, nil
}

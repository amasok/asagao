package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Asana tasks listed in local projects by reference (Issue #313, openspec/changes/archive/2026-12-21-local-link
// design.md 2 章): a row of desk_links shows an Asana task (in the cache when it is listed)
// in a section of a local project, after the local tasks of that section, by position.
// Nothing of it is sent to Asana. The task's name is kept in desk_anchors (anchorTask), so
// that a reference whose task left the cache is still shown (design.md 6 章). desk_links.go
// is the pull requests linked to tasks; this is another thing.

var (
	tLinkProjectFull = i18n.New("1 つのローカルのプロジェクトに並べられる Asana のタスクは %d 件までです: %w", "up to %d Asana tasks can be listed in one local project: %w")
	tLinksFull       = i18n.New("ローカルのプロジェクトに並べられる Asana のタスクは全部で %d 件までです: %w", "up to %d Asana tasks can be listed in local projects in all: %w")
	tTaskLinksFull   = i18n.New("1 つの Asana のタスクを並べられるローカルのプロジェクトは %d までです: %w", "one Asana task can be listed in up to %d local projects: %w")
)

// deskLinkColumns are the columns DeskLinksOf and DeskLinkedProjectsOf read (scanDeskLink):
// the link l, its section s (LEFT JOIN) and the task's name from the cache or desk_anchors.
const deskLinkColumns = `l.task_gid, l.project_gid, l.section_gid, COALESCE(s.name, ''), l.position,
	COALESCE((SELECT name FROM tasks WHERE gid = l.task_gid), (SELECT name FROM desk_anchors WHERE gid = l.task_gid), ''),
	l.created_by, l.created_at, NOT EXISTS (SELECT 1 FROM tasks WHERE gid = l.task_gid)`

func scanDeskLink(scan func(...any) error) (readmodel.DeskLinkRow, error) {
	var r readmodel.DeskLinkRow
	err := scan(&r.TaskGID, &r.ProjectGID, &r.SectionGID, &r.SectionName, &r.Position, &r.Name, &r.CreatedBy, &r.CreatedAt, &r.Missing)
	r.Name = desk.OneLine(r.Name)
	return r, err
}

// DeskLink lists the Asana tasks tasks in local project project (a desk: gid), in its
// section section ("": the first section for a task not listed there yet; a task already
// listed stays where it is). A task already listed in the project moves to section when it
// is given and another (design.md 2.2). A new link needs the task in the cache, not waiting
// for its delete to be sent (anchorTask), and stays within desk.MaxProjectLinks,
// desk.MaxLinks and desk.MaxTaskLinks (counted in the write's transaction, which holds the
// write lock: two processes adding at once do not pass them both). The project must be on
// the desk and not sent (nor being sent); an archived one takes links. When one task cannot
// be listed, nothing is written and the error tells each of them (errors.Join, each
// "<gid>: <why>"). A gid given twice is listed once.
func (s *Store) DeskLink(ctx context.Context, tasks []string, project, section string, by string, now time.Time) (readmodel.DeskLinkResult, error) {
	var res readmodel.DeskLinkResult
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		var err error
		res, err = w.link(tasks, project, section)
		return err
	})
	return res, err
}

// DeskEditLinks takes Asana task task off the local projects removes (as DeskUnlink; one it
// is not listed in is not an error), then lists it in each place of adds (as DeskLink), in
// one transaction: when one of them fails, nothing is written (MCP's update_task,
// design.md 3.2).
func (s *Store) DeskEditLinks(ctx context.Context, task string, adds []readmodel.LinkPlace, removes []string, by string,
	now time.Time) (added []readmodel.DeskLinkResult, removed []readmodel.DeskLinkRow, err error) {
	err = s.deskTx(ctx, by, now, func(w *deskWrite) error {
		var err error
		added, removed, err = w.editLinks(task, adds, removes)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return added, removed, nil
}

// DeskCheckEditLinks reports what DeskEditLinks would refuse, and writes nothing: the same
// writes, rolled back.
func (s *Store) DeskCheckEditLinks(ctx context.Context, task string, adds []readmodel.LinkPlace, removes []string, by string, now time.Time) error {
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		if _, _, err := w.editLinks(task, adds, removes); err != nil {
			return err
		}
		return errDryRun
	})
	if errors.Is(err, errDryRun) {
		return nil
	}
	return err
}

// editLinks is DeskEditLinks in w's transaction.
func (w *deskWrite) editLinks(task string, adds []readmodel.LinkPlace, removes []string) (added []readmodel.DeskLinkResult, removed []readmodel.DeskLinkRow, err error) {
	for _, p := range removes {
		if _, err := w.writableProject(p); err != nil {
			return nil, nil, err
		}
		r, _, err := w.unlink(task, p)
		if err != nil {
			return nil, nil, err
		}
		removed = append(removed, r...)
	}
	for _, p := range adds {
		res, err := w.link([]string{task}, p.ProjectGID, p.SectionGID)
		if err != nil {
			return nil, nil, err
		}
		added = append(added, res)
	}
	return added, removed, nil
}

// DeskMoveLink moves Asana task task's reference in local project project to the end of its
// section section. Unlike DeskLink it never lists the task: one not listed there (any more)
// is readmodel.ErrNotLinked, looked at in the write's transaction. moved is false when it
// is in the section already.
func (s *Store) DeskMoveLink(ctx context.Context, task, project, section string, by string, now time.Time) (moved bool, err error) {
	err = s.deskTx(ctx, by, now, func(w *deskWrite) error {
		moved = false
		if _, err := w.writableProject(project); err != nil {
			return err
		}
		var at string
		err := w.tx.QueryRowContext(w.ctx, "SELECT section_gid FROM desk_links WHERE task_gid = ? AND project_gid = ?", task, project).Scan(&at)
		if errors.Is(err, sql.ErrNoRows) {
			return readmodel.ErrNotLinked
		}
		if err != nil {
			return err
		}
		target, err := w.sectionOf(project, section)
		if err != nil || target == at {
			return err
		}
		if err := w.moveLink(task, project, target); err != nil {
			return err
		}
		moved = true
		return w.touchProject(project)
	})
	return moved && err == nil, err
}

// link is DeskLink in w's transaction.
func (w *deskWrite) link(tasks []string, project, section string) (readmodel.DeskLinkResult, error) {
	res := readmodel.DeskLinkResult{}
	err := func() error {
		p, err := w.writableProject(project)
		if err != nil {
			return err
		}
		res.ProjectGID, res.ProjectName = p.GID, p.Name
		target := section
		if target != "" {
			if target, err = w.sectionOf(project, section); err != nil {
				return err
			}
		}
		first := ""
		var errs []error
		var seen []string
		for _, g := range tasks {
			if slices.Contains(seen, g) {
				continue
			}
			seen = append(seen, g)
			var at string
			err := w.tx.QueryRowContext(w.ctx, "SELECT section_gid FROM desk_links WHERE task_gid = ? AND project_gid = ?", g, project).Scan(&at)
			switch {
			case err == nil: // already listed: move it, or leave it
				if target == "" || target == at {
					res.Unchanged = append(res.Unchanged, g)
					continue
				}
				if err := w.moveLink(g, project, target); err != nil {
					errs = append(errs, fmt.Errorf("%s: %w", g, err))
					continue
				}
				res.Moved = append(res.Moved, g)
				continue
			case !errors.Is(err, sql.ErrNoRows):
				return err
			}
			to := target
			if to == "" {
				if first == "" {
					if first, err = w.firstSection(project); err != nil {
						return err
					}
				}
				to = first
			}
			if err := w.addLink(g, project, to); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", g, err))
				continue
			}
			res.Linked = append(res.Linked, g)
		}
		if len(errs) > 0 {
			return errors.Join(errs...)
		}
		res.SectionGID = target
		if target == "" {
			res.SectionGID = first
		}
		if res.SectionGID != "" {
			if err := w.tx.QueryRowContext(w.ctx, "SELECT name FROM desk_sections WHERE gid = ?", res.SectionGID).Scan(&res.SectionName); err != nil {
				return err
			}
		}
		if len(res.Linked)+len(res.Moved) > 0 {
			return w.touchProject(project)
		}
		return nil
	}()
	return res, err
}

// addLink lists Asana task g at the end of section of local project project (design.md 2.2).
func (w *deskWrite) addLink(g, project, section string) error {
	name, err := w.anchorTask(g)
	if err != nil {
		return err
	}
	var inProject, all, ofTask int
	if err := w.tx.QueryRowContext(w.ctx, `SELECT (SELECT count(*) FROM desk_links WHERE project_gid = ?),
		(SELECT count(*) FROM desk_links), (SELECT count(*) FROM desk_links WHERE task_gid = ?)`, project, g).Scan(&inProject, &all, &ofTask); err != nil {
		return err
	}
	switch {
	case inProject >= desk.MaxProjectLinks:
		return i18n.Errorf(tLinkProjectFull, desk.MaxProjectLinks, ErrDeskFull)
	case all >= desk.MaxLinks:
		return i18n.Errorf(tLinksFull, desk.MaxLinks, ErrDeskFull)
	case ofTask >= desk.MaxTaskLinks:
		return i18n.Errorf(tTaskLinksFull, desk.MaxTaskLinks, ErrDeskFull)
	}
	projects, err := taskProjectsTx(w.ctx, w.tx, g)
	if err != nil {
		return err
	}
	pj, err := json.Marshal(nonNilStrings(projects))
	if err != nil {
		return err
	}
	if _, err := w.exec(`INSERT INTO desk_links(task_gid, project_gid, section_gid, position, created_at, created_by, asana_projects)
		VALUES(?, ?, ?, (SELECT COALESCE(MAX(position), 0) + 1 FROM desk_links WHERE project_gid = ? AND section_gid = ?), ?, ?, ?)`,
		g, project, section, project, section, w.at, w.by, string(pj)); err != nil {
		return err
	}
	return w.log(desk.ActionLinkTask, g, project, name)
}

// moveLink moves Asana task g's link in local project project to the end of section.
func (w *deskWrite) moveLink(g, project, section string) error {
	if err := w.touchAnchor(g); err != nil {
		return err
	}
	if _, err := w.exec(`UPDATE desk_links SET section_gid = ?1,
		position = (SELECT COALESCE(MAX(position), 0) + 1 FROM desk_links WHERE project_gid = ?2 AND section_gid = ?1)
		WHERE task_gid = ?3 AND project_gid = ?2`, section, project, g); err != nil {
		return err
	}
	name, err := anchorName(w.ctx, w.tx, g)
	if err != nil {
		return err
	}
	return w.log(desk.ActionMoveLink, g, project, name)
}

// DeskUnlink takes the Asana tasks tasks off local project project, or off every local
// project they are listed in when project is "" (design.md 3.1). Nothing of the tasks is
// needed (a task gone from the cache is taken off too). It returns the links taken off;
// a task not listed is in notLinked (not an error: taking off loses nothing). A project
// given must be on the desk and not sent (nor being sent).
func (s *Store) DeskUnlink(ctx context.Context, tasks []string, project string, by string, now time.Time) (removed []readmodel.DeskLinkRow, notLinked []string, err error) {
	err = s.deskTx(ctx, by, now, func(w *deskWrite) error {
		removed, notLinked = nil, nil
		if project != "" {
			if _, err := w.writableProject(project); err != nil {
				return err
			}
		}
		var seen []string
		for _, g := range tasks {
			if slices.Contains(seen, g) {
				continue
			}
			seen = append(seen, g)
			r, none, err := w.unlink(g, project)
			if err != nil {
				return err
			}
			if none {
				notLinked = append(notLinked, g)
			}
			removed = append(removed, r...)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return removed, notLinked, nil
}

// unlink takes Asana task g off local project project (every one when ""), in w's
// transaction; none: it was not listed there.
func (w *deskWrite) unlink(g, project string) (removed []readmodel.DeskLinkRow, none bool, err error) {
	q := "SELECT " + deskLinkColumns + ` FROM desk_links l LEFT JOIN desk_sections s ON s.gid = l.section_gid
		WHERE l.task_gid = ?`
	args := []any{g}
	if project != "" {
		q += " AND l.project_gid = ?"
		args = append(args, project)
	}
	rows, err := deskRows(w.ctx, w.tx, scanDeskLink, q+" ORDER BY l.rowid", args...)
	if err != nil {
		return nil, false, err
	}
	for _, r := range rows {
		if _, err := w.exec("DELETE FROM desk_links WHERE task_gid = ? AND project_gid = ?", r.TaskGID, r.ProjectGID); err != nil {
			return nil, false, err
		}
		if err := w.touchProject(r.ProjectGID); err != nil {
			return nil, false, err
		}
		if err := w.log(desk.ActionUnlinkTask, r.TaskGID, r.ProjectGID, r.Name); err != nil {
			return nil, false, err
		}
	}
	return rows, len(rows) == 0, nil
}

// DeskLinksOf returns the Asana tasks listed in local project project, in the order of its
// sections, then of their positions in each (design.md 4 章).
func (s *Store) DeskLinksOf(ctx context.Context, project string) ([]readmodel.DeskLinkRow, error) {
	var out []readmodel.DeskLinkRow
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = deskRows(ctx, tx, scanDeskLink, "SELECT "+deskLinkColumns+` FROM desk_links l
			LEFT JOIN desk_sections s ON s.gid = l.section_gid WHERE l.project_gid = ?
			ORDER BY COALESCE(s.position, 1 << 62), l.section_gid, l.position, l.rowid`, project)
		return err
	})
	return out, err
}

// DeskLinkedProjectsOf returns the local projects (not sent) Asana task task is listed in,
// in the order of the local projects (design.md 3.3: get_task's local_projects).
func (s *Store) DeskLinkedProjectsOf(ctx context.Context, task string) ([]readmodel.LocalProjectRef, error) {
	var out []readmodel.LocalProjectRef
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT p.gid, p.name, l.section_gid, COALESCE(s.name, '')
			FROM desk_links l JOIN desk_projects p ON p.gid = l.project_gid LEFT JOIN desk_sections s ON s.gid = l.section_gid
			WHERE l.task_gid = ? AND `+deskNotSent("p")+` ORDER BY p.position, p.rowid`, task)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r readmodel.LocalProjectRef
			if err := rows.Scan(&r.GID, &r.Name, &r.SectionGID, &r.SectionName); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

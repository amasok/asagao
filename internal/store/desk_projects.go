package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Local-only projects and their sections (Issue #99).

// DeskCreateProject creates a local-only project with one section (desk.FirstSectionName),
// after the others, and returns its gid.
func (s *Store) DeskCreateProject(ctx context.Context, p desk.NewProject, by string, now time.Time) (string, error) {
	if err := p.Check(); err != nil {
		return "", err
	}
	var out string
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		var err error
		out, err = w.createProject(p)
		return err
	})
	return out, err
}

// createProject is DeskCreateProject inside a write.
func (w *deskWrite) createProject(p desk.NewProject) (string, error) {
	g := newDeskGID()
	if _, err := w.exec(`INSERT INTO desk_projects(gid, name, notes_md, color, position, created_at, created_by, changed_at, changed_by)
		VALUES(?, ?, ?, ?, (SELECT COALESCE(max(position), 0) + 1 FROM desk_projects), ?, ?, ?, ?)`,
		g, p.Name, p.NotesMD, p.Color, w.at, w.by, w.at, w.by); err != nil {
		return "", err
	}
	if _, err := w.exec(`INSERT INTO desk_sections(gid, project_gid, name, position) VALUES(?, ?, ?, 1)`,
		newDeskGID(), g, desk.FirstSectionName(i18n.Default())); err != nil {
		return "", err
	}
	return g, w.log(desk.ActionCreateProject, g, g, p.Name)
}

// writableProject reads project g for a write: ErrNotFound, or *readmodel.DeskSentError
// while it is being sent to Asana or once it was.
func (w *deskWrite) writableProject(g string) (readmodel.DeskProjectRow, error) {
	return writableDeskProject(w.ctx, w.tx, g)
}

// writableDeskProject is writableProject read through q.
func writableDeskProject(ctx context.Context, q dbQuerier, g string) (readmodel.DeskProjectRow, error) {
	if err := checkDeskGID("project", g); err != nil {
		return readmodel.DeskProjectRow{}, err
	}
	p, err := deskProjectRow(ctx, q, g)
	if err != nil {
		return p, err
	}
	return p, sentError("project", g, p.SentTo, p.SendingSince)
}

// touchProject sets the project's changed_at / changed_by.
func (w *deskWrite) touchProject(g string) error {
	_, err := w.exec("UPDATE desk_projects SET changed_at = ?, changed_by = ? WHERE gid = ?", w.at, w.by, g)
	return err
}

// DeskUpdateProject changes the name, notes, color or archived state of a local project.
func (s *Store) DeskUpdateProject(ctx context.Context, g string, c desk.ProjectChanges, by string, now time.Time) error {
	if err := c.Check(); err != nil {
		return err
	}
	return s.deskTx(ctx, by, now, func(w *deskWrite) error {
		p, err := w.writableProject(g)
		if err != nil {
			return err
		}
		set := func(v any, col string) error {
			_, err := w.exec("UPDATE desk_projects SET "+col+" = ? WHERE gid = ?", v, g)
			return err
		}
		if c.Name != nil {
			p.Name = *c.Name
			if err := set(*c.Name, "name"); err != nil {
				return err
			}
		}
		if c.NotesMD != nil {
			if err := set(*c.NotesMD, "notes_md"); err != nil {
				return err
			}
		}
		if c.Color != nil {
			if err := set(*c.Color, "color"); err != nil {
				return err
			}
		}
		if c.Archived != nil {
			if err := set(*c.Archived, "archived"); err != nil {
				return err
			}
		}
		if err := w.touchProject(g); err != nil {
			return err
		}
		return w.log(desk.ActionUpdateProject, g, g, p.Name)
	})
}

// DeskProjects returns the local projects in their order, with their sections and how
// many of their tasks are incomplete. A project sent to Asana is left out once none of
// its tasks is left on the desk.
func (s *Store) DeskProjects(ctx context.Context) ([]readmodel.ProjectView, error) {
	var out []readmodel.ProjectView
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		ps, err := deskRows(ctx, tx, scanDeskProject, "SELECT "+deskProjectColumnsOf("p")+` FROM desk_projects p
			WHERE `+deskNotDone("p")+` OR EXISTS (SELECT 1 FROM desk_tasks t WHERE t.project_gid = p.gid AND `+deskTaskShown+`)
			ORDER BY p.position, p.rowid`)
		if err != nil {
			return err
		}
		for _, p := range ps {
			v, err := deskProjectView(ctx, tx, p)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return nil
	})
	return out, err
}

// DeskProject returns a local project as DeskProjects lists it (ErrNotFound for none).
func (s *Store) DeskProject(ctx context.Context, g string) (readmodel.ProjectView, error) {
	var out readmodel.ProjectView
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		p, err := deskProjectRow(ctx, tx, g)
		if err != nil {
			return err
		}
		out, err = deskProjectView(ctx, tx, p)
		return err
	})
	return out, err
}

// DeskProjectOverview returns what the project overview shows of a local project: its
// name, color, notes (Markdown) and how many of its tasks are done.
func (s *Store) DeskProjectOverview(ctx context.Context, g string) (readmodel.ProjectOverview, error) {
	var out readmodel.ProjectOverview
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		p, err := deskProjectRow(ctx, tx, g)
		if err != nil {
			return err
		}
		out = readmodel.ProjectOverview{GID: p.GID, Name: p.Name, Color: p.Color, Notes: p.NotesMD, Archived: p.Archived}
		var c readmodel.TaskCounts
		if err := tx.QueryRowContext(ctx, `SELECT count(*), COALESCE(sum(completed), 0) FROM desk_tasks t
			WHERE t.project_gid = ? AND t.parent_gid = '' AND `+deskTaskShown, g).Scan(&c.Tasks, &c.CompletedTasks); err != nil {
			return err
		}
		out.Counts = &c
		return nil
	})
	return out, err
}

func deskProjectView(ctx context.Context, q dbQuerier, p readmodel.DeskProjectRow) (readmodel.ProjectView, error) {
	v := readmodel.ProjectView{GID: p.GID, Name: p.Name, IsMember: true, Archived: p.Archived,
		Sections: []readmodel.SectionView{}, Place: gid.PlaceDesk,
		CreatedBy: p.CreatedBy, ChangedBy: p.ChangedBy, ChangedAt: p.ChangedAt, Sent: p.SentTo != ""}
	secs, err := deskSections(ctx, q, p.GID)
	if err != nil {
		return v, err
	}
	for _, sec := range secs {
		v.Sections = append(v.Sections, readmodel.SectionView{GID: sec.GID, Name: sec.Name})
	}
	err = q.QueryRowContext(ctx, `SELECT count(*) FROM desk_tasks t
		WHERE t.project_gid = ? AND t.completed = 0 AND `+deskTaskShown, p.GID).Scan(&v.OpenTasks)
	return v, err
}

// --- sections ---

// DeskCreateSection adds a section to a local project, before pos.Before or after
// pos.After (another section of the project), or at the end, and returns its gid.
func (s *Store) DeskCreateSection(ctx context.Context, project, name string, pos Position, by string, now time.Time) (string, error) {
	if err := desk.CheckSectionName(name); err != nil {
		return "", err
	}
	g := newDeskGID()
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		if _, err := w.writableProject(project); err != nil {
			return err
		}
		if _, err := w.exec("INSERT INTO desk_sections(gid, project_gid, name) VALUES(?, ?, ?)", g, project, name); err != nil {
			return err
		}
		if err := w.placeSection(project, g, pos); err != nil {
			return err
		}
		if err := w.touchProject(project); err != nil {
			return err
		}
		return w.log(desk.ActionCreateSection, g, project, name)
	})
	if err != nil {
		return "", err
	}
	return g, nil
}

// placeSection puts section g of project at pos among the project's sections.
func (w *deskWrite) placeSection(project, g string, pos Position) error {
	secs, err := deskSections(w.ctx, w.tx, project)
	if err != nil {
		return err
	}
	var order []string
	for _, sec := range secs {
		order = append(order, sec.GID)
	}
	order, err = deskPlace(order, g, pos)
	if err != nil {
		return err
	}
	return w.renumber("desk_sections", order)
}

// writableSection reads section g for a write (its project must be writable).
func (w *deskWrite) writableSection(g string) (readmodel.DeskSectionRow, error) {
	return writableDeskSection(w.ctx, w.tx, g)
}

// writableDeskSection is writableSection read through q (a write's or a read's
// transaction).
func writableDeskSection(ctx context.Context, q dbQuerier, g string) (readmodel.DeskSectionRow, error) {
	if err := checkDeskGID("section", g); err != nil {
		return readmodel.DeskSectionRow{}, err
	}
	sec, err := deskSectionRow(ctx, q, g)
	if err != nil {
		return sec, err
	}
	_, err = writableDeskProject(ctx, q, sec.ProjectGID)
	return sec, err
}

// DeskRenameSection renames a section of a local project.
func (s *Store) DeskRenameSection(ctx context.Context, g, name string, by string, now time.Time) error {
	if err := desk.CheckSectionName(name); err != nil {
		return err
	}
	return s.deskTx(ctx, by, now, func(w *deskWrite) error {
		sec, err := w.writableSection(g)
		if err != nil {
			return err
		}
		if _, err := w.exec("UPDATE desk_sections SET name = ? WHERE gid = ?", name, g); err != nil {
			return err
		}
		if err := w.touchProject(sec.ProjectGID); err != nil {
			return err
		}
		return w.log(desk.ActionRenameSection, g, sec.ProjectGID, name)
	})
}

// DeskMoveSection moves a section of a local project before pos.Before or after
// pos.After (another of its sections), or to the end.
func (s *Store) DeskMoveSection(ctx context.Context, g string, pos Position, by string, now time.Time) error {
	return s.deskTx(ctx, by, now, func(w *deskWrite) error {
		sec, err := w.writableSection(g)
		if err != nil {
			return err
		}
		if err := w.placeSection(sec.ProjectGID, g, pos); err != nil {
			return err
		}
		if err := w.touchProject(sec.ProjectGID); err != nil {
			return err
		}
		return w.log(desk.ActionMoveSection, g, sec.ProjectGID, sec.Name)
	})
}

// DeskCheckDeleteSection is DeskDeleteSection's checks without the delete (a dry run):
// the section with its project, or the error DeskDeleteSection would return. It only
// reads.
func (s *Store) DeskCheckDeleteSection(ctx context.Context, g string) (readmodel.SectionOf, error) {
	var out readmodel.SectionOf
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		sec, err := deskDeletableSection(ctx, tx, g)
		if err != nil {
			return err
		}
		p, err := deskProjectRow(ctx, tx, sec.ProjectGID)
		if err != nil {
			return err
		}
		out = readmodel.SectionOf{GID: sec.GID, Name: sec.Name, ProjectGID: sec.ProjectGID, Project: p.Name}
		return nil
	})
	return out, err
}

// deskDeletableSection reads section g of a local project for a delete (its project must
// be writable): ErrSectionNotEmpty while a task is in it, ErrLastSection for the
// project's only section.
func deskDeletableSection(ctx context.Context, q dbQuerier, g string) (readmodel.DeskSectionRow, error) {
	sec, err := writableDeskSection(ctx, q, g)
	if err != nil {
		return sec, err
	}
	var n int
	// an Asana task listed there by reference (Issue #313) counts as a task in it
	if err := q.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM desk_tasks WHERE section_gid = ?1)
		+ (SELECT count(*) FROM desk_links WHERE section_gid = ?1)`, g).Scan(&n); err != nil {
		return sec, err
	}
	if n > 0 {
		return sec, ErrSectionNotEmpty
	}
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM desk_sections WHERE project_gid = ?", sec.ProjectGID).Scan(&n); err != nil {
		return sec, err
	}
	if n <= 1 {
		return sec, ErrLastSection
	}
	return sec, nil
}

// DeskDeleteSection deletes an empty section of a local project: ErrSectionNotEmpty
// while a task is in it, ErrLastSection for the project's only section.
func (s *Store) DeskDeleteSection(ctx context.Context, g string, by string, now time.Time) error {
	return s.deskTx(ctx, by, now, func(w *deskWrite) error {
		sec, err := deskDeletableSection(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		if _, err := w.exec("DELETE FROM desk_sections WHERE gid = ?", g); err != nil {
			return err
		}
		if err := w.touchProject(sec.ProjectGID); err != nil {
			return err
		}
		return w.log(desk.ActionDeleteSection, g, sec.ProjectGID, sec.Name)
	})
}

// firstSection returns the first section of a local project.
func (w *deskWrite) firstSection(project string) (string, error) {
	var g string
	err := w.tx.QueryRowContext(w.ctx, "SELECT gid FROM desk_sections WHERE project_gid = ? ORDER BY position, rowid LIMIT 1", project).Scan(&g)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("local project %s has no section: %w", project, ErrNotFound)
	}
	return g, err
}

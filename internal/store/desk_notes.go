package store

import (
	"context"

	"github.com/amasok/asagao/internal/readmodel"
)

// DeskTaskNotes is TaskNotes (ask_notes.go) of local-only tasks: their description
// (Markdown), for the material of a question to an agent (Issue #262).
func (s *Store) DeskTaskNotes(ctx context.Context, gids []string) (map[string]readmodel.TaskNote, error) {
	return s.notesOf(ctx, gids, `SELECT t.gid, t.notes_md, '' FROM desk_tasks t WHERE t.gid IN `)
}

package store

import (
	"context"
	"database/sql"
	"errors"
)

// DeskHolding is the gid of a local-only task whose notes, or of a local-only comment
// whose text, holds one of texts ("" for none): what a proposal of a conversation with the
// agent made ends with, to find what a reservation left without its gid made (Issue #262,
// openspec/changes/agent-chat design-proposals.md 4 章).
func (s *Store) DeskHolding(ctx context.Context, texts []string) (string, error) {
	for _, t := range texts {
		if t == "" {
			continue
		}
		var g string
		err := s.db.QueryRowContext(ctx, `SELECT gid FROM (
			SELECT gid, created_at FROM desk_tasks WHERE instr(notes_md, ?1) > 0
			UNION ALL SELECT gid, created_at FROM desk_comments WHERE instr(text_md, ?1) > 0)
			ORDER BY created_at LIMIT 1`, t).Scan(&g)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		} else if err != nil {
			return "", err
		}
		return g, nil
	}
	return "", nil
}

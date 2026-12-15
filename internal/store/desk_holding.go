package store

import (
	"context"
	"strings"
)

// DeskHolding is the gid of a local-only task whose notes, or of a local-only comment
// whose text, ends with a line that starts with one of texts ("" for none): what a
// proposal of a conversation with the agent made ends with, to find what a reservation
// left without its gid made (Issue #262, openspec/changes/archive/2026-12-15-agent-chat design-proposals.md
// 4 章). Only the last line counts, so that a note quoting the line in its middle is not
// taken for it; the newest is taken first.
func (s *Store) DeskHolding(ctx context.Context, texts []string) (string, error) {
	for _, t := range texts {
		if t == "" {
			continue
		}
		g, err := s.deskHolding(ctx, t)
		if err != nil || g != "" {
			return g, err
		}
	}
	return "", nil
}

func (s *Store) deskHolding(ctx context.Context, t string) (string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT gid, body FROM (
		SELECT gid, notes_md AS body, created_at FROM desk_tasks WHERE instr(notes_md, ?1) > 0
		UNION ALL SELECT gid, text_md AS body, created_at FROM desk_comments WHERE instr(text_md, ?1) > 0)
		ORDER BY created_at DESC`, t)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var g, body string
		if err := rows.Scan(&g, &body); err != nil {
			return "", err
		}
		body = strings.TrimRight(body, " \t\r\n")
		if strings.HasPrefix(body[strings.LastIndexByte(body, '\n')+1:], t) {
			return g, nil
		}
	}
	return "", rows.Err()
}

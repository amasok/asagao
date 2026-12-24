package store

import (
	"context"
	"strings"
	"time"
)

// DeskHolding is the gid of a local-only task whose notes, or of a local-only comment
// whose text, ends with a line that starts with one of texts, made by by from from on and
// before until ("" for none): what a proposal of a conversation with the agent made ends
// with, to find what a reservation left without its gid made (Issue #262,
// openspec/changes/archive/2026-12-15-agent-chat design-proposals.md 4 章). Only the last
// line counts, so that a note quoting the line in its middle is not taken for it; and only
// what its writer made while it was being made, as anyone can write the line (Issue #427).
// The oldest is taken: a copy comes after it.
func (s *Store) DeskHolding(ctx context.Context, by string, from, until time.Time, texts []string) (string, error) {
	found, foundAt := "", time.Time{}
	for _, t := range texts {
		if t == "" {
			continue
		}
		g, at, err := s.deskHolding(ctx, by, from, until, t)
		if err != nil {
			return "", err
		}
		if g != "" && (found == "" || at.Before(foundAt)) {
			found, foundAt = g, at
		}
	}
	return found, nil
}

func (s *Store) deskHolding(ctx context.Context, by string, from, until time.Time, t string) (string, time.Time, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT gid, notes_md, created_at FROM desk_tasks WHERE created_by = ?1 AND instr(notes_md, ?2) > 0
		UNION ALL SELECT gid, text_md, created_at FROM desk_comments WHERE created_by = ?1 AND instr(text_md, ?2) > 0`, by, t)
	if err != nil {
		return "", time.Time{}, err
	}
	defer rows.Close()
	found, foundAt := "", time.Time{}
	for rows.Next() {
		var g, body, created string
		if err := rows.Scan(&g, &body, &created); err != nil {
			return "", time.Time{}, err
		}
		// (compared as times: as text, "…:05.5Z" is before "…:05Z")
		at, err := time.Parse(time.RFC3339Nano, created)
		if err != nil || at.Before(from) || !at.Before(until) || found != "" && !at.Before(foundAt) {
			continue
		}
		body = strings.TrimRight(body, " \t\r\n")
		if strings.HasPrefix(body[strings.LastIndexByte(body, '\n')+1:], t) {
			found, foundAt = g, at
		}
	}
	return found, foundAt, rows.Err()
}

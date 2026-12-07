package store

import (
	"context"
	"strings"

	"github.com/amasok/asagao/internal/i18n"
)

// irreplaceable says (in i18n.Default()) what the store holds that a sync does not bring
// back: local-only data (rows in a desk_* table other than desk_meta) or unsent changes
// (rows in outbox). "" when it holds neither. Tables an older version does not have yet
// hold nothing. It lives in a desk*.go file because it names the desk tables (archtest).
func (s *Store) irreplaceable(ctx context.Context) (string, error) {
	l := i18n.Default()
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table'
		AND (name = 'outbox' OR (name LIKE 'desk\_%' ESCAPE '\' AND name != 'desk_meta'))`)
	if err != nil {
		return "", err
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return "", err
		}
		tables = append(tables, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}
	var desk, outbox bool
	for _, t := range tables {
		var n int
		q := `SELECT EXISTS (SELECT 1 FROM "` + strings.ReplaceAll(t, `"`, `""`) + `")`
		if err := s.db.QueryRowContext(ctx, q).Scan(&n); err != nil {
			return "", err
		}
		if n == 0 {
			continue
		}
		if t == "outbox" {
			outbox = true
		} else {
			desk = true
		}
	}
	// The pull requests linked or unlinked by hand (#104): the user's decision, which no
	// sync brings back (the links read from the text come back).
	manual, err := s.manualLinksKept(ctx)
	if err != nil {
		return "", err
	}
	var what []string
	if desk {
		what = append(what, tKeptDesk.In(l))
	}
	if manual {
		what = append(what, tKeptManual.In(l))
	}
	if outbox {
		what = append(what, tKeptOutbox.In(l))
	}
	switch len(what) {
	case 0:
		return "", nil
	case 1:
		return what[0], nil
	case 2:
		return tKeptListTwo.F(l, what[0], what[1]), nil
	}
	return tKeptListAll.F(l, what[0], what[1], what[2]), nil
}

package store

import (
	"context"
	"strings"
)

// irreplaceable says what the store holds that a sync does not bring back: local-only
// data (rows in a desk_* table other than desk_meta) or unsent changes (rows in outbox).
// "" when it holds neither. Tables an older version does not have yet hold nothing.
// It lives in a desk*.go file because it names the desk tables (archtest).
func (s *Store) irreplaceable(ctx context.Context) (string, error) {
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
	switch {
	case desk && outbox:
		return "手元だけのデータと未送信の変更", nil
	case desk:
		return "手元だけのデータ", nil
	case outbox:
		return "未送信の変更", nil
	}
	return "", nil
}

package store

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// What the read path's list of the approvals says of their entries (Issue #338, openspec
// agent-info design.md 3.4): read for all of the listed approvals at once, so that the
// number of queries does not grow with theirs.

// ApprovalListOps returns the entries of the approvals ids, each approval's in the order of
// their numbers: those in the outbox, else (one done: its entries were removed) those kept
// in its result. An approval of which none is left (discarded, taken back) has no key.
func (s *Store) ApprovalListOps(ctx context.Context, ids []string) (map[string][]Op, error) {
	out := map[string][]Op{}
	if len(ids) == 0 {
		return out, nil
	}
	js, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	ops, err := opsWhere(ctx, s.db, nil, "approval_id <> '' AND approval_id IN (SELECT value FROM json_each(?))", string(js))
	if err != nil {
		return nil, err
	}
	for _, op := range ops {
		out[op.ApprovalID] = append(out[op.ApprovalID], op)
	}
	// Whatever their state said when they were listed: one sent meanwhile is found too.
	var rest []string
	for _, id := range ids {
		if len(out[id]) == 0 {
			rest = append(rest, id)
		}
	}
	if len(rest) > 0 {
		if js, err = json.Marshal(rest); err != nil {
			return nil, err
		}
		rows, err := s.db.QueryContext(ctx, "SELECT id, result FROM approvals WHERE id IN (SELECT value FROM json_each(?))", string(js))
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var id, raw string
			if err := rows.Scan(&id, &raw); err != nil {
				return nil, err
			}
			if ops := snappedOps(raw); len(ops) > 0 {
				out[id] = ops
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	for _, ops := range out {
		slices.SortStableFunc(ops, func(a, b Op) int { return a.ApprovalSeq - b.ApprovalSeq })
	}
	return out, nil
}

// ApprovalListNames returns the cached names of what g asks for, one query for each kind
// (none for one not asked for). What is not cached, or has no name, is left out.
func (s *Store) ApprovalListNames(ctx context.Context, g readmodel.ApprovalListGIDs) (readmodel.ApprovalListNames, error) {
	out := readmodel.ApprovalListNames{Fields: map[string]string{}, Options: map[string]string{}}
	var err error
	if out.Sections, err = s.namesOf(ctx, "SELECT gid, name FROM sections WHERE gid IN (SELECT value FROM json_each(?))", g.Sections); err != nil {
		return out, err
	}
	if out.Tasks, err = s.namesOf(ctx, "SELECT gid, name FROM tasks WHERE gid IN (SELECT value FROM json_each(?))", g.Tasks); err != nil {
		return out, err
	}
	if out.People, err = s.namesOf(ctx, "SELECT gid, name FROM users WHERE gid IN (SELECT value FROM json_each(?))", g.People); err != nil {
		return out, err
	}
	if len(g.Fields) == 0 {
		return out, nil
	}
	defs, err := loadFieldDefs(ctx, s.db)
	if err != nil {
		return out, err
	}
	for _, f := range g.Fields {
		d, ok := defs[f]
		if !ok {
			continue
		}
		if d.Name != "" {
			out.Fields[f] = termsafe.String(d.Name)
		}
		for _, o := range d.Options {
			if o.Name != "" {
				out.Options[o.GID] = termsafe.String(o.Name)
			}
		}
	}
	return out, nil
}

// namesOf returns the names query (gid, name) gives of gids, passed to it as a JSON list.
func (s *Store) namesOf(ctx context.Context, query string, gids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(gids) == 0 {
		return out, nil
	}
	js, err := json.Marshal(gids)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, query, string(js))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var g, name string
		if err := rows.Scan(&g, &name); err != nil {
			return nil, err
		}
		if name != "" {
			out[g] = name
		}
	}
	return out, rows.Err()
}

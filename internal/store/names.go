package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
)

// Name resolution shared by the CLI and the MCP server. Resolving is separate from
// writing so that a command can check all of its input before changing anything.

// TagRef and TagEdit moved to internal/domain/task; these aliases keep the store's
// signatures and callers unchanged until every entry point goes through internal/app.
type (
	TagRef  = task.TagRef
	TagEdit = task.TagEdit
)

// ResolveTagEdit resolves tag names or gids ("#" prefix allowed). Unknown names to add
// become new tags; unknown tags to remove are an error.
func (s *Store) ResolveTagEdit(ctx context.Context, add, remove []string) (TagEdit, error) {
	var e TagEdit
	if len(add) == 0 && len(remove) == 0 {
		return e, nil
	}
	tags, err := s.ListTags(ctx)
	if err != nil {
		return e, err
	}
	find := func(arg string) string {
		name := strings.TrimSpace(strings.TrimPrefix(arg, "#"))
		for _, t := range tags {
			if t.GID == arg || t.Name == name {
				return t.GID
			}
		}
		return ""
	}
	for _, a := range add {
		if gid := find(a); gid != "" {
			e.Add = append(e.Add, TagRef{GID: gid})
			continue
		}
		name := strings.TrimSpace(strings.TrimPrefix(a, "#"))
		if name == "" {
			return TagEdit{}, i18n.Errorf(tAddTagEmpty, a)
		}
		if err := task.CheckNameLen(name); err != nil { // (a new tag's, before its task is written)
			return TagEdit{}, i18n.Errorf(tNewTag, err)
		}
		e.Add = append(e.Add, TagRef{Name: name})
	}
	for _, r := range remove {
		gid := find(r)
		if gid == "" {
			return TagEdit{}, fmt.Errorf("remove tag %q: no such tag: %w", r, ErrNoSuchName)
		}
		e.Remove = append(e.Remove, gid)
	}
	return e, nil
}

// ApplyTagEdit tags and untags a task (creating new tags) and queues the changes, all of
// them or none.
func (s *Store) ApplyTagEdit(ctx context.Context, taskGID string, e TagEdit, now time.Time) error {
	if e.Empty() {
		return nil
	}
	return s.tx(ctx, func(tx *sql.Tx) error { return applyTagEditTx(ctx, tx, taskGID, e, now) })
}

// applyTagEditTx is ApplyTagEdit in tx.
func applyTagEditTx(ctx context.Context, tx *sql.Tx, taskGID string, e TagEdit, now time.Time) error {
	for _, a := range e.Add {
		if _, err := addTagTx(ctx, tx, taskGID, a.GID, a.Name, now); err != nil {
			return fmt.Errorf("add tag %q: %w", a.GID+a.Name, err)
		}
	}
	for _, gid := range e.Remove {
		if err := removeTagTx(ctx, tx, taskGID, gid, now); err != nil {
			return fmt.Errorf("remove tag %q: %w", gid, err)
		}
	}
	return nil
}

// ResolveUsers resolves each of "me", a gid, or a unique (partial) name or email to a
// user gid. "none" and "" are not users here and are an error.
func (s *Store) ResolveUsers(ctx context.Context, args []string) ([]string, error) {
	gids := make([]string, 0, len(args))
	for _, a := range args {
		if a == "" || a == "none" {
			return nil, fmt.Errorf("user %q: %w", a, ErrNotFound)
		}
		gid, err := s.ResolveUser(ctx, a)
		if err != nil {
			return nil, err
		}
		gids = append(gids, gid)
	}
	return gids, nil
}

// ResolveProjects resolves each project gid or (partial) name.
func (s *Store) ResolveProjects(ctx context.Context, args []string) ([]string, error) {
	gids := make([]string, 0, len(args))
	for _, a := range args {
		gid, err := s.ResolveProject(ctx, a)
		if err != nil {
			return nil, err
		}
		gids = append(gids, gid)
	}
	return gids, nil
}

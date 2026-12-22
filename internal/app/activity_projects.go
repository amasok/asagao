package app

import (
	"context"
	"slices"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/i18n"
)

// Narrowing the local activity and the record of the Asana changes to projects (Issue
// #292, openspec/changes/archive/2026-12-18-approval-events design 6 章): the entry points take projects by
// name or gid (watch・local activity・task changes --project, list_local_activity・
// list_task_changes projects), resolve them once with ResolveActivityProjects and pass the
// gids as LocalActivityInput.Projects / AsanaChangesInput.Projects. A row is kept when one
// of its project gids, or of the local projects listing its task (Issue #319), is one of them.

// The limits of the projects given (design 10 章).
const (
	ActivityProjectsMax  = 10
	activityProjectBytes = 256
)

// CheckActivityProjects refuses what ResolveActivityProjects does not look for: more than
// ActivityProjectsMax, an empty one, one over 256 bytes or not UTF-8, one with a control
// character. The entry points call it before they open the store.
func CheckActivityProjects(args []string) error {
	if len(args) > ActivityProjectsMax {
		return i18n.Errorf(tActivityProjectsMany, ActivityProjectsMax, len(args))
	}
	for _, a := range args {
		switch {
		case a == "":
			return i18n.Errorf(tActivityProjectEmpty)
		case len(a) > activityProjectBytes:
			return i18n.Errorf(tActivityProjectLong, activityProjectBytes, len(a))
		case !utf8.ValidString(a) || slices.ContainsFunc([]rune(a), unicode.IsControl):
			return i18n.Errorf(tActivityProjectBad)
		}
	}
	return nil
}

// ResolveActivityProjects resolves projects by name or gid to their gids, once each, among
// Asana's projects and the local-only ones (not GitHub's Projects), as ResolveProjectWhere
// does: Asana's first for a name both have. A desk: gid must be of a local-only project,
// one sent to Asana too (its rows before the send are of it). One not found is an error.
func (q Query) ResolveActivityProjects(ctx context.Context, args []string) ([]string, error) {
	if err := CheckActivityProjects(args); err != nil {
		return nil, err
	}
	var out []string
	for _, a := range args {
		g, err := q.resolveActivityProject(ctx, a)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	return out, nil
}

func (q Query) resolveActivityProject(ctx context.Context, arg string) (string, error) {
	if !isDesk(arg) {
		return q.ResolveProjectWhere(ctx, arg, WhereWritable)
	}
	if q.Desk == nil {
		return "", errNoDesk
	}
	// (DeskProject finds a sent one too, which DeskProjects does not list)
	if _, err := q.Desk.DeskProject(ctx, arg); err != nil {
		return "", err
	}
	return arg, nil
}

// rowIn says whether a row of projects, listed in locals by reference (Issue #319), is one
// of want's (always, when want is empty).
func rowIn(projects, locals, want []string) bool {
	return inProjects(projects, want) || inProjects(locals, want)
}

// inProjects says whether one of gids is one of want (always, when want is empty).
func inProjects(gids, want []string) bool {
	if len(want) == 0 {
		return true
	}
	for _, g := range gids {
		if slices.Contains(want, g) {
			return true
		}
	}
	return false
}

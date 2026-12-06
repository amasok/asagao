package app

import (
	"context"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/termsafe"
)

// TemplatesOffered reports whether making tasks or projects from templates (feature is
// plan.TaskTemplates or plan.ProjectTemplates) is offered in workspace
// workspaceGID at now: unless a recent 402 hides it there (planOffered). A record that
// cannot be read does not hide it (Asana says again if it is unavailable).
func TemplatesOffered(ctx context.Context, st interface {
	PlanRefusedAt(ctx context.Context, feature, workspaceGID string) (time.Time, bool, error)
}, feature, workspaceGID string, now time.Time) bool {
	return !IsPlanUnavailable(planOffered(ctx, st, feature, workspaceGID, now))
}

// PickTemplate finds a template by key in a list: its gid, its exact name, or the one
// name that contains key (ignoring case). name returns a template's name.
func PickTemplate[T any](list []T, key string, gid, name func(T) string) (T, error) {
	var zero T
	key = strings.TrimSpace(key)
	if key == "" {
		return zero, i18n.Errorf(tTemplateNone)
	}
	for _, t := range list {
		if gid(t) == key {
			return t, nil
		}
	}
	for _, t := range list {
		if name(t) == key {
			return t, nil
		}
	}
	var found []T
	lower := strings.ToLower(key)
	for _, t := range list {
		if strings.Contains(strings.ToLower(name(t)), lower) {
			found = append(found, t)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return zero, i18n.Errorf(tTemplateNotFound, termsafe.String(key))
	}
	names := make([]string, len(found))
	for i, t := range found {
		names[i] = name(t)
	}
	return zero, i18n.Errorf(tTemplateAmbiguous, termsafe.String(key), strings.Join(names, " / "))
}

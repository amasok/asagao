package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/plan"
)

type syncStateMap map[string]string

func (m syncStateMap) PlanRefusedAt(_ context.Context, feature, workspaceGID string) (time.Time, bool, error) {
	if v, ok := m["err"]; ok {
		return time.Time{}, false, errors.New(v)
	}
	v := m[feature+":"+workspaceGID]
	if v == "" {
		return time.Time{}, false, nil
	}
	at, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}, false, nil
	}
	return at, true, nil
}

func TestTemplatesOffered(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	key := plan.TaskTemplates + ":w1"
	for _, tc := range []struct {
		state map[string]string
		want  bool
	}{
		{map[string]string{}, true},
		{map[string]string{key: now.Add(-time.Hour).Format(time.RFC3339)}, false},
		{map[string]string{key: now.Add(-plan.RecheckAfter + time.Second).Format(time.RFC3339)}, false},
		{map[string]string{key: now.Add(-plan.RecheckAfter).Format(time.RFC3339)}, true},
		{map[string]string{key: now.Add(time.Minute).Format(time.RFC3339)}, true}, // from the future: tried again
		{map[string]string{key: now.Add(48 * time.Hour).Format(time.RFC3339)}, true},
		{map[string]string{key: "garbage"}, true},
		{map[string]string{plan.ProjectTemplates + ":w1": now.Format(time.RFC3339)}, true},
		{map[string]string{plan.TaskTemplates + ":w2": now.Format(time.RFC3339)}, true}, // another workspace
		{map[string]string{plan.TaskTemplates: now.Format(time.RFC3339)}, true},         // workspace-less
		{map[string]string{"err": "locked"}, true},
	} {
		if got := TemplatesOffered(ctx, syncStateMap(tc.state), plan.TaskTemplates, "w1", now); got != tc.want {
			t.Errorf("%v: offered = %v, want %v", tc.state, got, tc.want)
		}
	}
}

func TestPickTemplate(t *testing.T) {
	list := []model.TaskTemplate{{GID: "1", Name: "週次レビュー"}, {GID: "2", Name: "月次レビュー"}, {GID: "3", Name: "Review"}}
	pick := func(key string) (string, error) {
		t, err := PickTemplate(list, key, func(t model.TaskTemplate) string { return t.GID }, func(t model.TaskTemplate) string { return t.Name })
		return t.GID, err
	}
	for key, want := range map[string]string{"2": "2", "週次レビュー": "1", "週次": "1", "review": "3", " 月次 ": "2"} {
		if got, err := pick(key); err != nil || got != want {
			t.Errorf("%q = %q %v, want %q", key, got, err, want)
		}
	}
	for _, key := range []string{"", "レビュー", "無い"} {
		if got, err := pick(key); err == nil {
			t.Errorf("%q = %q, want an error", key, got)
		}
	}
}

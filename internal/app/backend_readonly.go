package app

import (
	"context"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// readOnly is the backend of a place asagao only reads (GitHub, #104): every write is
// refused with ErrReadOnlyPlace, before anything is written here or queued in an outbox.
// It is the one backend for the places without a backend of their own (PP design 7 章),
// so a write to them is refused the same way whichever use case it came through.
type readOnly struct{ place gid.Place }

func (r readOnly) refuse(g string) error { return &ReadOnlyPlaceError{Place: r.place, GID: g} }

// taskOpsBackend
func (r readOnly) planDelete(_ context.Context, g string) (readmodel.DeletePlan, error) {
	return readmodel.DeletePlan{}, r.refuse(g)
}
func (r readOnly) deleteTask(_ context.Context, g string, _ int) (readmodel.DeletePlan, error) {
	return readmodel.DeletePlan{}, r.refuse(g)
}
func (r readOnly) setParent(_ context.Context, g, _ string, _ model.Position) error {
	return r.refuse(g)
}

// taskBackend
func (r readOnly) createTask(_ context.Context, in CreateTaskInput, _ time.Time) (string, error) {
	return "", r.refuse(firstOf(in.Parent, in.Project, in.Section))
}
func (r readOnly) resolveUpdate(_ context.Context, g string, _ UpdateTaskInput) (TaskUpdate, error) {
	return TaskUpdate{}, r.refuse(g)
}
func (r readOnly) editTask(_ context.Context, _ *Relations, g string, _ TaskEdit) error {
	return r.refuse(g)
}

// sectionBackend
func (r readOnly) createSection(_ context.Context, projectGID, _, _, _ string) (string, error) {
	return "", r.refuse(projectGID)
}
func (r readOnly) renameSection(_ context.Context, g, _ string) error { return r.refuse(g) }
func (r readOnly) deleteSection(_ context.Context, g string) error    { return r.refuse(g) }
func (r readOnly) checkDelete(_ context.Context, g string) (readmodel.SectionOf, error) {
	return readmodel.SectionOf{}, r.refuse(g)
}
func (r readOnly) moveSection(_ context.Context, g, _, _ string) error { return r.refuse(g) }
func (r readOnly) placeSection(_ context.Context, projectGID string, _ SectionPlace) (string, string, error) {
	return "", "", r.refuse(projectGID)
}
func (r readOnly) resolveMove(_ context.Context, taskGID, _, _ string) (string, string, error) {
	return "", "", r.refuse(taskGID)
}
func (r readOnly) moveTask(_ context.Context, taskGID, _, _ string) error { return r.refuse(taskGID) }
func (r readOnly) moveTaskAt(_ context.Context, taskGID, _, _ string, _ model.Position) error {
	return r.refuse(taskGID)
}

// commentBackend
func (r readOnly) add(_ context.Context, taskGID, _ string) (string, error) {
	return "", r.refuse(taskGID)
}
func (r readOnly) edit(_ context.Context, storyGID, _ string) error { return r.refuse(storyGID) }
func (r readOnly) delete(_ context.Context, storyGID string) error  { return r.refuse(storyGID) }

// projectBackend
func (r readOnly) updateProject(_ context.Context, g string, _ ProjectUpdate) error {
	return r.refuse(g)
}

func firstOf(s ...string) string {
	for _, x := range s {
		if route(x) == gid.PlaceGitHub {
			return x
		}
	}
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

var (
	_ taskOpsBackend = readOnly{}
	_ taskBackend    = readOnly{}
	_ sectionBackend = readOnly{}
	_ commentBackend = readOnly{}
	_ projectBackend = readOnly{}
)

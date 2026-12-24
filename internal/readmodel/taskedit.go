package readmodel

import "github.com/amasok/asagao/internal/domain/task"

// TaskEdit is a change to a task of Asana with every name resolved, for EditTaskLocal
// (Issue #387): its fields (Changes, by Asana's names, as UpdateTaskLocal takes them), tags,
// custom fields, dependencies, followers and projects. What is empty is left as it is.
type TaskEdit struct {
	Changes      map[string]any
	Tags         task.TagEdit
	Fields       []FieldWrite
	Dependencies []TaskDependency
	Followers    []TaskRelation
	Projects     []TaskRelation
}

// TaskRelation is a user or a project (its gid) to add to a task (On) or to take off it.
type TaskRelation struct {
	GID string
	On  bool
}

// TaskDependency is a dependency to add (Add) or remove: Task waits for Dependency. One of
// the two is the task edited.
type TaskDependency struct {
	Task, Dependency string
	Add              bool
}

// Empty reports whether e changes nothing.
func (e TaskEdit) Empty() bool {
	return len(e.Changes)+len(e.Fields)+len(e.Dependencies)+len(e.Followers)+len(e.Projects) == 0 && e.Tags.Empty()
}

package outbox

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/domain/gid"
)

// ErrDeskInOutbox reports an entry that names a local-only (desk) gid: local-only things
// never go to Asana, so such an entry is a bug and is neither queued nor sent (Issue #99,
// design.md 2 章 "outbox と Asana に出さない保証").
var ErrDeskInOutbox = errors.New("local-only (desk:) gids are never sent to Asana")

// gidKeys are, for each kind, the payload keys that hold gids (a string, or a list of
// strings): what the entry is sent to, created under, put next to, linked to. The keys
// that hold text (name, notes, html_notes, text, title, ...) are not here: what a user or
// an agent writes may mention a desk gid, and that is sent as written.
// TestEveryKindListsItsGIDKeys checks that every kind is here and that every key is one
// of its payload's.
var gidKeys = map[Kind][]string{
	KindUpdateTask:         {"assignee", "custom_type", "custom_type_status_option"},
	KindCreateTask:         {"workspace", "parent", "project", "section", "assignee", "custom_type", "custom_type_status_option"},
	KindDuplicateTask:      {"source"},
	KindAddComment:         {"story_gid"},
	KindMoveTask:           {"project", "section", "insert_before", "insert_after"},
	KindDeleteTask:         {},
	KindSetParent:          {"parent", "insert_before", "insert_after"},
	KindRenameSection:      {},
	KindCreateSection:      {"project", "before", "after", "existing"},
	KindDeleteSection:      {"project"},
	KindInsertSection:      {"project", "before", "after"},
	KindUpdateTag:          {"workspace"},
	KindDeleteTag:          {"workspace", "tasks"},
	KindAddTag:             {"tag", "workspace"},
	KindRemoveTag:          {"tag"},
	KindAddFollower:        {"user"},
	KindRemoveFollower:     {"user"},
	KindAddProject:         {"project", "section"},
	KindRemoveProject:      {"project", "section"},
	KindAddDependency:      {"dependency"},
	KindRemoveDependency:   {"dependency"},
	KindCreateStatus:       {"status"},
	KindUploadAttachment:   {"attachment"},
	KindSetCustomField:     {"field"},
	KindMarkNotification:   {"workspace"},
	KindUpdateStory:        {"story"},
	KindDeleteStory:        {"story"},
	KindDeleteAttachment:   {"attachment"},
	KindMoveMySection:      {"section", "workspace"},
	KindUpdateProject:      {"owner"},
	KindUpdateProjectBrief: {},
	KindAddTimeEntry:       {"entry"},
	KindUpdateTimeEntry:    {"entry"},
	KindDeleteTimeEntry:    {"entry"},
	KindCreateEnumOption:   {"field", "workspace"},
	KindAddFieldSetting:    {"field", "workspace"},
	KindRemoveFieldSetting: {"field", "workspace"},
}

// GIDKeys returns the payload keys of kind k that hold gids (nil for an unknown kind).
func GIDKeys(k Kind) []string { return slices.Clone(gidKeys[k]) }

// DeskRefs returns the desk gids op names: its task_gid, and the values of its kind's
// gid keys (GIDKeys). The keys of an unknown kind are not known, so all of its payload's
// string values are looked at. Text (a name, a description, a comment) is not looked at.
func DeskRefs(op Op) []string {
	var out []string
	add := func(v any) {
		switch v := v.(type) {
		case string:
			if gid.IsDesk(v) {
				out = append(out, v)
			}
		case []any:
			for _, e := range v {
				if s, ok := e.(string); ok && gid.IsDesk(s) {
					out = append(out, s)
				}
			}
		case []string:
			for _, s := range v {
				if gid.IsDesk(s) {
					out = append(out, s)
				}
			}
		}
	}
	add(op.TaskGID)
	keys, known := gidKeys[op.Kind]
	if !known {
		for _, k := range slices.Sorted(maps.Keys(op.Payload)) {
			add(op.Payload[k])
		}
		return out
	}
	for _, k := range keys {
		add(op.Payload[k])
	}
	return out
}

// CheckNoDesk returns ErrDeskInOutbox (with the gids) when op names a desk gid (DeskRefs).
func CheckNoDesk(op Op) error {
	refs := DeskRefs(op)
	if len(refs) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %s %s", ErrDeskInOutbox, op.Kind, strings.Join(refs, ", "))
}

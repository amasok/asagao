package outbox

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/amasok/asagao/internal/domain/gid"
)

// ErrNotAsanaInOutbox reports an entry that names a gid that is not Asana's: a
// local-only (desk) gid, an id of another service ("gh:…", "PVTI_…"), anything that is not
// an Asana gid or a local one (gid.PlaceOf). Only Asana's things go to Asana, so such an
// entry is a bug and is neither queued nor sent (Issue #99, design.md 2 章 "outbox と
// Asana に出さない保証"; an allow list since Issue #107).
var ErrNotAsanaInOutbox = errors.New("only Asana gids are sent to Asana (local-only and other ids never are)")

// gidKeys are, for each kind, the payload keys that hold gids (a string, or a list of
// strings): what the entry is sent to, created under, put next to, linked to. The keys
// that hold text (name, notes, html_notes, text, title, ...) are not here: what a user or
// an agent writes may mention any id, and that is sent as written.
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

// ForeignRefs returns the gids op names that are not Asana's (gid.PlaceOf is not
// PlaceAsana): of its task_gid and of the values of its kind's gid keys (GIDKeys), each
// set one must be an Asana gid or a local one (an allow list); an empty one names nothing.
// The keys of an unknown kind are not known, so all of its payload's string values are
// looked at, and those that name another place by a prefix ("desk:", "gh:", …; not
// "local:") are returned: its text cannot be told from its gids. Text (a name, a
// description, a comment) is not looked at.
//
// The custom fields' values are looked at as the client looks at a request's body
// (asana/model.CheckAsanaBody): the keys of a task's custom_fields are field gids, and a
// list (a multi-enum's options, a people field's users), there or as set_custom_field's
// value, is of gids. A string value may be text (a text field), so it is not looked at;
// a single enum's option, a string too, cannot be told from text and is not either.
func ForeignRefs(op Op) []string {
	var out []string
	foreign := func(s string) bool { return s != "" && gid.PlaceOf(s) != gid.PlaceAsana }
	keys, known := gidKeys[op.Kind]
	if !known {
		foreign = func(s string) bool { p := gid.PrefixOf(s); return p != "" && p != gid.Prefix }
	}
	add := func(v any) {
		switch v := v.(type) {
		case string:
			if foreign(v) {
				out = append(out, v)
			}
		case []any:
			for _, e := range v {
				if s, ok := e.(string); ok && foreign(s) {
					out = append(out, s)
				}
			}
		case []string:
			for _, s := range v {
				if foreign(s) {
					out = append(out, s)
				}
			}
		}
	}
	if op.TaskGID != "" && gid.PlaceOf(op.TaskGID) != gid.PlaceAsana {
		out = append(out, op.TaskGID)
	}
	if !known {
		for _, k := range slices.Sorted(maps.Keys(op.Payload)) {
			add(op.Payload[k])
		}
		return out
	}
	for _, k := range keys {
		add(op.Payload[k])
	}
	if fields, ok := op.Payload["custom_fields"].(map[string]any); ok {
		for _, k := range slices.Sorted(maps.Keys(fields)) {
			if gid.PlaceOf(k) != gid.PlaceAsana {
				out = append(out, k)
			}
			if _, text := fields[k].(string); !text {
				add(fields[k])
			}
		}
	}
	if op.Kind == KindSetCustomField {
		if _, text := op.Payload["value"].(string); !text {
			add(op.Payload["value"])
		}
	}
	return out
}

// CheckAsanaOnly returns ErrNotAsanaInOutbox (with the gids) when op names a gid that is
// not Asana's (ForeignRefs).
func CheckAsanaOnly(op Op) error {
	refs := ForeignRefs(op)
	if len(refs) == 0 {
		return nil
	}
	quoted := make([]string, len(refs))
	for i, r := range refs {
		quoted[i] = strconv.Quote(r) // as written, control characters escaped
	}
	return fmt.Errorf("%w: %s %s", ErrNotAsanaInOutbox, op.Kind, strings.Join(quoted, ", "))
}

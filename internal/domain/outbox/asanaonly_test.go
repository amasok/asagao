package outbox

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/gid"
)

// Every kind lists the keys of its payload that hold gids, and each of them is a key its
// payload struct has: a kind added later, or a key renamed, cannot slip past the check.
func TestEveryKindListsItsGIDKeys(t *testing.T) {
	for _, k := range KindsOf(gid.PlaceAsana) { // GitHub's entries are checked by CheckGitHubOnly

		keys, ok := gidKeys[k]
		if !ok {
			t.Errorf("%s: no gid keys listed (add it to gidKeys in asanaonly.go, [] when it names no gid)", k)
			continue
		}
		pt, ok := PayloadType(k)
		if !ok {
			t.Errorf("%s: no payload type", k)
			continue
		}
		var jsonKeys []string
		for f := range pt.Fields() {
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			jsonKeys = append(jsonKeys, name)
		}
		for _, key := range keys {
			if !slices.Contains(jsonKeys, key) {
				t.Errorf("%s: gid key %q is not a key of %s (%v)", k, key, pt.Name(), jsonKeys)
			}
		}
	}
	for k := range gidKeys {
		if !k.Known() {
			t.Errorf("gidKeys lists %s, which is not a kind", k)
		}
	}
}

func TestForeignRefs(t *testing.T) {
	const d = "desk:0123456789abcdef"
	const gh = "gh:PVTI_lADOABCD1234"
	const bare = "PVTI_lADOABCD1234" // GitHub's own id, without the prefix
	for _, tc := range []struct {
		name string
		op   Op
		want []string
	}{
		{"task gid", Op{Kind: KindUpdateTask, TaskGID: d, Payload: map[string]any{"name": "x"}}, []string{d}},
		{"parent of a create", Op{Kind: KindCreateTask, TaskGID: "local:1", Payload: map[string]any{"name": "x", "parent": d}}, []string{d}},
		{"project of a create", Op{Kind: KindCreateTask, TaskGID: "local:1", Payload: map[string]any{"project": d}}, []string{d}},
		{"section of a move", Op{Kind: KindMoveTask, TaskGID: "1", Payload: map[string]any{"project": "2", "section": d}}, []string{d}},
		{"insert_after", Op{Kind: KindSetParent, TaskGID: "1", Payload: map[string]any{"parent": "2", "insert_after": d}}, []string{d}},
		{"dependency", Op{Kind: KindAddDependency, TaskGID: "1", Payload: map[string]any{"dependency": d}}, []string{d}},
		{"a list", Op{Kind: KindDeleteTag, TaskGID: "9", Payload: map[string]any{"tasks": []any{"1", d}}}, []string{d}},
		{"a []string", Op{Kind: KindDeleteTag, TaskGID: "9", Payload: map[string]any{"tasks": []string{gh, "1"}}}, []string{gh}},
		// Issue #107: an allow list, not a list of the prefixes to refuse.
		{"a github task gid", Op{Kind: KindUpdateTask, TaskGID: gh, Payload: map[string]any{"name": "x"}}, []string{gh}},
		{"a bare github task gid", Op{Kind: KindUpdateTask, TaskGID: bare, Payload: map[string]any{"name": "x"}}, []string{bare}},
		{"a github project", Op{Kind: KindCreateTask, TaskGID: "local:1", Payload: map[string]any{"project": gh, "section": bare}}, []string{gh, bare}},
		{"a github dependency", Op{Kind: KindAddDependency, TaskGID: "1", Payload: map[string]any{"dependency": bare}}, []string{bare}},
		{"an unknown prefix", Op{Kind: KindMoveTask, TaskGID: "1", Payload: map[string]any{"project": "jira:ABC-1"}}, []string{"jira:ABC-1"}},
		{"a local gid of a path", Op{Kind: KindMoveTask, TaskGID: "local:../x", Payload: map[string]any{}}, []string{"local:../x"}},
		{"a path", Op{Kind: KindSetParent, TaskGID: "1", Payload: map[string]any{"parent": "2/../3"}}, []string{"2/../3"}},
		{"notes are text", Op{Kind: KindCreateTask, TaskGID: "local:1", Payload: map[string]any{"name": d, "notes": "see " + gh, "html_notes": "<body>" + bare + "</body>"}}, nil},
		{"comment text", Op{Kind: KindAddComment, TaskGID: "1", Payload: map[string]any{"text": d, "html_text": gh}}, nil},
		{"dependency name", Op{Kind: KindAddDependency, TaskGID: "1", Payload: map[string]any{"dependency": "2", "dependency_name": d}}, nil},
		{"none", Op{Kind: KindMoveTask, TaskGID: "1", Payload: map[string]any{"project": "2", "section": "local:3"}}, nil},
		{"empty names nothing", Op{Kind: KindUpdateTask, TaskGID: "1", Payload: map[string]any{"assignee": ""}}, nil},
		{"no task", Op{Kind: KindUpdateTag, TaskGID: "", Payload: map[string]any{"workspace": "1"}}, nil},
		{"custom_fields key", Op{Kind: KindCreateTask, TaskGID: "local:1", Payload: map[string]any{"custom_fields": map[string]any{"2": "PVTI_x is text", gh: "1"}}}, []string{gh}},
		{"custom_fields list", Op{Kind: KindUpdateTask, TaskGID: "1", Payload: map[string]any{"custom_fields": map[string]any{"2": []any{"3", bare}, "4": 1.5, "5": nil}}}, []string{bare}},
		{"set_custom_field list", Op{Kind: KindSetCustomField, TaskGID: "1", Payload: map[string]any{"field": "2", "value": []any{"3", d}}}, []string{d}},
		{"set_custom_field text", Op{Kind: KindSetCustomField, TaskGID: "1", Payload: map[string]any{"field": "2", "value": gh}}, nil},
		{"unknown kind: every string", Op{Kind: "from_the_future", TaskGID: "1", Payload: map[string]any{"b": d, "a": "x"}}, []string{d}},
		{"unknown kind: any prefix", Op{Kind: "from_the_future", TaskGID: "1", Payload: map[string]any{"b": gh, "c": "local:1", "a": "x y"}}, []string{gh}},
		{"unknown kind: task gid", Op{Kind: "from_the_future", TaskGID: bare}, []string{bare}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ForeignRefs(tc.op); !slices.Equal(got, tc.want) {
				t.Errorf("ForeignRefs = %v, want %v", got, tc.want)
			}
			err := CheckAsanaOnly(tc.op)
			if (err != nil) != (tc.want != nil) || (err != nil && !errors.Is(err, ErrNotAsanaInOutbox)) {
				t.Errorf("CheckAsanaOnly = %v", err)
			}
		})
	}
}

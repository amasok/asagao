package outbox

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// Every kind lists the keys of its payload that hold gids, and each of them is a key its
// payload struct has: a kind added later, or a key renamed, cannot slip past the check.
func TestEveryKindListsItsGIDKeys(t *testing.T) {
	for _, k := range AllKinds() {
		keys, ok := gidKeys[k]
		if !ok {
			t.Errorf("%s: no gid keys listed (add it to gidKeys in desk.go, [] when it names no gid)", k)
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

func TestDeskRefs(t *testing.T) {
	const d = "desk:0123456789abcdef"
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
		{"notes are text", Op{Kind: KindCreateTask, TaskGID: "local:1", Payload: map[string]any{"name": d, "notes": "see " + d, "html_notes": "<body>" + d + "</body>"}}, nil},
		{"comment text", Op{Kind: KindAddComment, TaskGID: "1", Payload: map[string]any{"text": d, "html_text": d}}, nil},
		{"dependency name", Op{Kind: KindAddDependency, TaskGID: "1", Payload: map[string]any{"dependency": "2", "dependency_name": d}}, nil},
		{"none", Op{Kind: KindMoveTask, TaskGID: "1", Payload: map[string]any{"project": "2", "section": "local:3"}}, nil},
		{"unknown kind: every string", Op{Kind: "from_the_future", TaskGID: "1", Payload: map[string]any{"b": d, "a": "x"}}, []string{d}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := DeskRefs(tc.op); !slices.Equal(got, tc.want) {
				t.Errorf("DeskRefs = %v, want %v", got, tc.want)
			}
			err := CheckNoDesk(tc.op)
			if (err != nil) != (tc.want != nil) || (err != nil && !errors.Is(err, ErrDeskInOutbox)) {
				t.Errorf("CheckNoDesk = %v", err)
			}
		})
	}
}

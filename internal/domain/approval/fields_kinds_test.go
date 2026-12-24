package approval

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// The fields of every kind (Issue #387, openspec/changes/outbox-core design-edit.md 3 章):
// what the functions on them answer, pinned.

// everyField is a payload that holds every doc field any kind has, and what is none.
func everyField() map[string]any {
	p := map[string]any{"html_notes": "x", "html_text": "x", "marker": "x", "field": "cf1", "workspace": "w1", "zzz": "x",
		"custom_fields": map[string]any{"cf2": "x", "cf1": "x"}}
	for _, f := range []string{"name", "title", "notes", "text", "body", "due_on", "start_on", "entered_on", "completed", "liked",
		"assignee", "user", "owner", "color", "status_type", "duration_minutes", "repo", "project", "section", "parent", "dependency",
		"insert_before", "insert_after", "before", "after", "tag", "resource_subtype", "approval_status", "custom_type",
		"custom_type_status_option", "value"} {
		p[f] = "x"
	}
	return p
}

// kindsAndUnknown is every kind and one of a newer version.
func kindsAndUnknown() []outbox.Kind { return append(outbox.AllKinds(), "made_up") }

// fieldsAsked is what the functions answer of kind k: its fields with their types, those
// that may be added to an entry without any, those removed from one with all, and the
// payload keys (a line each, when there are any).
func fieldsAsked(k outbox.Kind) string {
	full, empty := outbox.Op{Kind: k, Payload: everyField()}, outbox.Op{Kind: k}
	var doc, drop []string
	for _, f := range DocFields(full) {
		doc = append(doc, f+":"+string(TypeOf(k, f)))
	}
	for f := range everyField() {
		if Removable(full, f) {
			drop = append(drop, f)
		}
	}
	if Removable(full, CustomFieldPrefix+"cf1") {
		drop = append(drop, CustomFieldPrefix+"cf1")
	}
	slices.Sort(drop)
	out := string(k) + "\n"
	for _, l := range []struct {
		what string
		fs   []string
	}{{"has", doc}, {"add", AddableFields(empty)}, {"remove", drop}, {"keys", EditableFields(full)}} {
		if len(l.fs) > 0 {
			out += "  " + l.what + " " + strings.Join(l.fs, " ") + "\n"
		}
	}
	return out
}

func TestFieldsOfEveryKind(t *testing.T) {
	var b strings.Builder
	for _, k := range kindsAndUnknown() {
		full, empty := outbox.Op{Kind: k, Payload: everyField()}, outbox.Op{Kind: k}
		if len(DocFields(empty)) > 0 || len(AddableFields(full)) > 0 {
			t.Errorf("%s: holds %v of nothing, lacks %v of all", k, DocFields(empty), AddableFields(full))
		}
		for f := range everyField() {
			if Removable(empty, f) {
				t.Errorf("%s: %s may be removed, which it does not hold", k, f)
			}
		}
		b.WriteString(fieldsAsked(k))
	}
	want, err := os.ReadFile("testdata/fields.golden")
	if err != nil {
		t.Fatal(err)
	}
	if got := b.String(); got != string(want) {
		t.Errorf("fields, now:\n%s", got)
	}
}

// The kinds listed to add are those the table says so of, once each; the table has kinds
// domain/outbox knows, and what may be added to one or removed is a field of it.
func TestKindSpecs(t *testing.T) {
	var rows []outbox.Kind
	for k, s := range kinds {
		if !k.Known() {
			t.Errorf("%s is no kind", k)
		}
		if s.row {
			rows = append(rows, k)
		}
		for _, f := range s.optional {
			if !slices.Contains(s.doc, f) {
				t.Errorf("%s: %s is optional, but no field", k, f)
			}
		}
		if s.addOnly && len(s.optional) == 0 {
			t.Errorf("%s: only added, but nothing is", k)
		}
	}
	listed := slices.Sorted(slices.Values(RowKinds))
	slices.Sort(rows)
	if !slices.Equal(rows, listed) {
		t.Errorf("row of %v, RowKinds %v", rows, listed)
	}
}

// The kinds about a task are those next to which a person adds a change of it.
func TestTargetIsTaskOfEveryKind(t *testing.T) {
	want := []outbox.Kind{outbox.KindAddComment, outbox.KindAddFieldSetting, outbox.KindAddDependency, outbox.KindAddFollower,
		outbox.KindAddProject, outbox.KindAddTag, outbox.KindAddTimeEntry, outbox.KindCreateTask, outbox.KindDeleteAttachment,
		outbox.KindDeleteSection, outbox.KindDeleteStory, outbox.KindDeleteTag, outbox.KindDeleteTask, outbox.KindDeleteTimeEntry,
		outbox.KindDuplicateTask, outbox.KindMarkNotification, outbox.KindMoveMySection, outbox.KindMoveTask,
		outbox.KindRemoveDependency, outbox.KindRemoveFieldSetting, outbox.KindRemoveFollower, outbox.KindRemoveProject,
		outbox.KindRemoveTag, outbox.KindSetCustomField, outbox.KindSetParent, outbox.KindUpdateStory, outbox.KindUpdateTask,
		outbox.KindUpdateTimeEntry, outbox.KindUploadAttachment, "made_up"}
	for _, k := range kindsAndUnknown() {
		if got := TargetIsTask(k); got != slices.Contains(want, k) {
			t.Errorf("%s is about a task: %v", k, got)
		}
	}
	for _, k := range RowKinds {
		if !TargetIsTask(k) {
			t.Errorf("%s may be added, but is not about a task", k)
		}
	}
}

// TypeOf answers for a field its kind does not have too: by the name alone.
func TestTypeOfByName(t *testing.T) {
	want := map[string]FieldType{"section": TypeSection, "before": TypeText, "after": TypeText, "value": TypeFieldValue,
		"custom_fields.cf1": TypeFieldValue, "name": TypeText, "zzz": TypeText, "": TypeText, "body": TypeLong, "project": TypeProject}
	for f, w := range want {
		if got := TypeOf("made_up", f); got != w {
			t.Errorf("%s = %s, want %s", f, got, w)
		}
	}
}

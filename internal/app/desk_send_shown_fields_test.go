package app

import (
	"reflect"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
)

// Every field a send reads or writes is told here sent (true: it is in the fingerprint of
// what a confirmation showed) or not. A new field fails these tests until it is.

// set gives field i of the struct v points to another value than it has.
func setField(t *testing.T, v reflect.Value, i int) {
	t.Helper()
	switch f := v.Field(i); f.Kind() {
	case reflect.String:
		f.SetString(f.String() + "x")
	case reflect.Bool:
		f.SetBool(!f.Bool())
	case reflect.Int, reflect.Int64:
		f.SetInt(f.Int() + 1)
	case reflect.Interface:
		f.Set(reflect.ValueOf("x"))
	case reflect.Slice:
		f.Set(reflect.ValueOf([]string{"x"}))
	default:
		t.Fatalf("%s.%s: a %s, which this test cannot change", v.Type(), v.Type().Field(i).Name, f.Kind())
	}
}

// checkFields changes each field of a row and compares print, which takes the row.
func checkFields[T any](t *testing.T, row T, sent map[string]bool, print func(T) string) {
	t.Helper()
	was, typ := print(row), reflect.TypeFor[T]()
	for i := range typ.NumField() {
		name := typ.Field(i).Name
		want, known := sent[name]
		if !known {
			t.Errorf("%s.%s: is it sent to Asana? Say so here (and blank it in desk_send_shown.go when it is not)", typ, name)
			continue
		}
		c := row
		setField(t, reflect.ValueOf(&c).Elem(), i)
		if name == "ResourceSubtype" { // (a kind it does not know is the ordinary one)
			reflect.ValueOf(&c).Elem().Field(i).SetString(desk.SubtypeMilestone)
		}
		if changed := print(c) != was; changed != want {
			t.Errorf("%s.%s: the fingerprint changed %v, want %v", typ, name, changed, want)
		}
	}
	if len(sent) != typ.NumField() {
		t.Errorf("%s: %d fields told, it has %d", typ, len(sent), typ.NumField())
	}
}

func checkNames(t *testing.T, typ reflect.Type, known map[string]string) {
	t.Helper()
	for i := range typ.NumField() {
		if name := typ.Field(i).Name; known[name] == "" {
			t.Errorf("%s.%s: does the fingerprint of what is sent have it? Say so here", typ, name)
		}
	}
}

func TestShownFingerprintFields(t *testing.T) {
	t.Parallel()
	root := readmodel.DeskTaskRow{GID: "desk:1", Name: "親"}
	taskFields := func() map[string]bool {
		return map[string]bool{
			"GID": true, "Name": true, "NotesMD": true, "Completed": true, "DueOn": true, "StartOn": true, "ResourceSubtype": true,
			"ParentGID": true, "SectionGID": false,
			"ProjectGID": false, "Position": false, "CompletedAt": false, "CreatedAt": false, "CreatedBy": false, "ChangedAt": false,
			"ChangedBy": false, "SentTo": false, "SentAt": false, "SendTarget": false, "SentValues": false, "MaybeInAsanaSince": false,
			"MaybePlace": false, "ReturnedAt": false, "MemoFor": false, "Assignee": false, "AssigneeBy": false, "AssigneeAt": false,
		}
	}
	for _, inProject := range []bool{false, true} {
		checkFields(t, readmodel.DeskTaskRow{GID: "desk:2", ParentGID: "desk:1", Name: "子"}, taskFields(), func(r readmodel.DeskTaskRow) string {
			return printTasks(readmodel.DeskSendPlan{Tasks: []readmodel.DeskTaskRow{root, r}}, inProject)
		})
		// the task itself: the target says where it goes, in a project its section does
		sent := taskFields()
		sent["ParentGID"], sent["SectionGID"] = false, inProject
		checkFields(t, root, sent, func(r readmodel.DeskTaskRow) string {
			return printTasks(readmodel.DeskSendPlan{Tasks: []readmodel.DeskTaskRow{r}}, inProject)
		})
	}

	target := map[string]bool{"Project": true, "Section": true, "Parent": true, "MyTasks": true, "Workspace": true, "Assignee": true, "ParentDesk": true}
	checkFields(t, readmodel.DeskSendTarget{}, target, func(r readmodel.DeskSendTarget) string {
		return printTasks(readmodel.DeskSendPlan{Target: r}, false)
	})
	checkFields(t, readmodel.DeskSentField{}, map[string]bool{"TaskGID": true, "FieldGID": true, "API": true, "Field": false, "Display": false, "Text": false},
		func(r readmodel.DeskSentField) string {
			return printTasks(readmodel.DeskSendPlan{Fields: []readmodel.DeskSentField{r}}, false)
		})
	checkFields(t, readmodel.DeskSubtaskProject{}, map[string]bool{"TaskGID": true, "ProjectGID": true, "TaskName": false, "ProjectName": false},
		func(r readmodel.DeskSubtaskProject) string {
			return printTasks(readmodel.DeskSendPlan{SubtaskProjects: []readmodel.DeskSubtaskProject{r}}, false)
		})
	checkFields(t, readmodel.DeskCommentRow{}, map[string]bool{"GID": true, "TaskGID": true, "TextMD": true, "CreatedBy": true,
		"CreatedAt": false, "ChangedAt": false, "SourceBy": false, "ReplyWaivedAt": false, "SentTo": false, "MaybeInAsanaSince": false,
		"SentAt": false, "SentBy": false, "ReturnedAt": false},
		func(r readmodel.DeskCommentRow) string { return printComments([]readmodel.DeskCommentRow{r}) })
	checkFields(t, readmodel.DeskSectionRow{}, map[string]bool{"GID": true, "Name": true, "ProjectGID": false, "Position": false},
		func(r readmodel.DeskSectionRow) string { return printSections([]readmodel.DeskSectionRow{r}) })
	checkFields(t, readmodel.DeskLinkRow{}, map[string]bool{"TaskGID": true, "SectionName": true, "Missing": true, "ProjectGID": false,
		"SectionGID": false, "Position": false, "Name": false, "CreatedBy": false, "CreatedAt": false, "AsanaProjects": false}, printLink)
	// a link counts by its two sides
	two := []readmodel.DeskTaskRow{{GID: "desk:1"}, {GID: "desk:2"}, {GID: "desk:1x"}, {GID: "desk:2x"}}
	checkFields(t, readmodel.DeskDepRow{TaskGID: "desk:1", DependencyGID: "desk:2"},
		map[string]bool{"TaskGID": true, "DependencyGID": true, "CreatedAt": false, "CreatedBy": false}, func(r readmodel.DeskDepRow) string {
			return printTasks(readmodel.DeskSendPlan{Tasks: two, Deps: []readmodel.DeskDepRow{r}}, false)
		})

	checkNames(t, reflect.TypeFor[readmodel.DeskSendPlan](), map[string]string{"Target": "printTasks", "Tasks": "printTasks",
		"Fields": "printTasks", "SubtaskProjects": "printTasks", "Deps": "printTasks", "Comments": "printComments", "DroppedFields": "not sent"})
	checkNames(t, reflect.TypeFor[readmodel.DeskProjectSendPlan](), map[string]string{"Name": "title", "Sections": "sections",
		"Tasks": "tasks", "Links": "links", "Deps": "deps",
		"SentTo":     "sentTo (made already: what is left is a part of what was shown, DeskProjectSendShown.check)",
		"SentToTeam": "compared with the team told (DeskProjectSendShown.check)"})
}

// What the send writes (the new task, the record of what was sent) comes from what the
// fingerprint has: a value sent from elsewhere fails here.
func TestShownFingerprintHasWhatIsWritten(t *testing.T) {
	t.Parallel()
	checkNames(t, reflect.TypeFor[task.NewTask](), map[string]string{"ParentGID": "Target.Parent, ParentGID", "WorkspaceGID": "Target.Workspace",
		"ProjectGID": "Target.Project, SubtaskProjects", "SectionGID": "Target.Section", "Name": "Name", "Notes": "NotesMD", "HTMLNotes": "NotesMD",
		"DueOn": "DueOn", "StartOn": "StartOn", "AssigneeGID": "Target.Assignee", "Subtype": "ResourceSubtype", "CustomType": "never set by a send",
		"Fields": "never set by a send (DeskSendPlan.Fields are put in the create)"})
	checkNames(t, reflect.TypeFor[readmodel.DeskSentValues](), map[string]string{"Name": "Name", "HTMLNotes": "NotesMD", "Notes": "NotesMD",
		"NotesMD": "NotesMD", "Completed": "Completed", "DueOn": "DueOn", "StartOn": "StartOn", "ResourceSubtype": "ResourceSubtype",
		"Fields": "Fields", "KeptFields": "not sent"})
}

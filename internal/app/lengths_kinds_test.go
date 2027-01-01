package app_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
)

// Every text and name that is sent to Asana has a limit (Issues #385, #393). The fields
// are read from the payload structs of the outbox, so a kind or a field added later fails
// here until it says how it is written, or why it needs no limit.

// field is one field of the payload of an outbox kind, by its JSON key.
type field struct {
	kind outbox.Kind
	key  string
}

// notWritten are the keys, of any kind, that hold no text of the writer's.
var notWritten = map[string]string{
	"due_on": "a date", "start_on": "a date", "entered_on": "a date",
	"resource_subtype": "one of Asana's", "approval_status": "one of Asana's", "status_type": "one of Asana's",
	"type": "one of Asana's", "color": "one of Asana's",
	"workspace": "a gid", "parent": "a gid", "project": "a gid", "section": "a gid", "assignee": "a gid", "owner": "a gid",
	"custom_type": "a gid", "custom_type_status_option": "a gid", "insert_before": "a gid", "insert_after": "a gid",
	"before": "a gid", "after": "a gid", "existing": "gids", "tag": "a gid", "tasks": "gids", "user": "a gid",
	"dependency": "a gid", "status": "a gid", "attachment": "a gid", "field": "a gid", "source": "a gid or a path",
	"story": "a gid", "story_gid": "a gid", "entry": "a gid",
	"section_name": "a name there is", "parent_name": "a name there is", "project_name": "a name there is",
	"user_name": "a name there is", "dependency_name": "a name there is", "field_name": "a name there is",
	"html_notes": "converted from notes", "html_text": "converted from text",
	"path": "a file's", "size": "a file's", "sha256": "a file's",
}

// notLimited are the fields that hold a text and have no limit of domain/task.
var notLimited = map[field]string{
	{outbox.KindDeleteTask, "name"}:            "the task's, to show",
	{outbox.KindDeleteSection, "name"}:         "the section's, to show",
	{outbox.KindInsertSection, "name"}:         "the section's, to show",
	{outbox.KindDeleteTag, "name"}:             "the tag's, to restore",
	{outbox.KindRemoveTag, "tag_name"}:         "the tag's, to show",
	{outbox.KindUploadAttachment, "name"}:      "a file's name",
	{outbox.KindDeleteAttachment, "name"}:      "a file's name",
	{outbox.KindMarkNotification, "name"}:      "the notification's, to show",
	{outbox.KindDeleteStory, "text"}:           "the comment's, to show",
	{outbox.KindSetCustomField, "value"}:       "a custom field's value",
	{outbox.KindSetCustomField, "display"}:     "a custom field's value",
	{outbox.KindSetCustomField, "append"}:      "a custom field's value",
	{outbox.KindSetCustomField, "append_seps"}: "a custom field's value",
	{outbox.KindCreateTask, "custom_fields"}:   "custom fields' values",
	{outbox.KindCreateEnumOption, "name"}:      "an option of a custom field",
}

func TestEveryAsanaTextHasALimit(t *testing.T) {
	e := newDeskEnv(t)
	e.must(e.st.UpsertTags(e.ctx, []model.Tag{{GID: "g1", Name: "急ぎ", Workspace: &model.Ref{GID: "w1"}}}))
	added, err := e.comments().Add(e.ctx, "t1", "元の本文")
	e.must(err)
	status := func(title, text string) error {
		_, err := e.uc.Status(e.clock).CreateHere(e.ctx, app.StatusInput{Project: "p1", Status: "on_track", Title: title, Text: text})
		return err
	}
	brief := func(in app.BriefInput) error {
		_, err := e.uc.Briefs(e.clock).SaveHere(e.ctx, "p1", in)
		return err
	}
	update := func(u app.TaskUpdate) error {
		_, err := e.tasks().UpdateHere(e.ctx, "t1", u)
		return err
	}
	create := func(in app.CreateHereInput) error {
		_, err := e.tasks().CreateHere(e.ctx, in)
		return err
	}
	// how each is written, with a value one character too long
	writes := map[field]func() error{
		{outbox.KindUpdateTask, "name"}:  func() error { return update(app.TaskUpdate{Name: &longName}) },
		{outbox.KindUpdateTask, "notes"}: func() error { return update(app.TaskUpdate{Notes: &longText}) },
		{outbox.KindCreateTask, "name"}:  func() error { return create(app.CreateHereInput{Name: longName, Project: "p1"}) },
		{outbox.KindCreateTask, "notes"}: func() error {
			_, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "x", Notes: longText, Project: "p1"})
			return err
		},
		{outbox.KindDuplicateTask, "name"}: func() error {
			_, err := e.uc.Copies(t.TempDir(), e.clock).Duplicate(e.ctx, "t1", longName)
			return err
		},
		{outbox.KindAddComment, "text"}: func() error {
			_, err := e.comments().Add(e.ctx, "t1", longText)
			return err
		},
		{outbox.KindUpdateStory, "text"}: func() error {
			_, err := e.comments().Edit(e.ctx, added.GID(), longText)
			return err
		},
		{outbox.KindRenameSection, "name"}: func() error {
			_, err := e.sections().RenameHere(e.ctx, "s1", longName)
			return err
		},
		{outbox.KindCreateSection, "name"}: func() error {
			_, err := e.sections().CreateHere(e.ctx, "p1", longName, "", "")
			return err
		},
		{outbox.KindUpdateTag, "name"}:     func() error { return e.uc.Tags(e.clock).Rename(e.ctx, "g1", longName) },
		{outbox.KindAddTag, "tag_name"}:    func() error { return e.relations().AddNewTag(e.ctx, "t1", longName) },
		{outbox.KindCreateStatus, "title"}: func() error { return status(longName, "x") },
		{outbox.KindCreateStatus, "text"}:  func() error { return status("x", longLink) },
		{outbox.KindUpdateProject, "notes"}: func() error {
			_, err := e.projects().UpdateHere(e.ctx, "p1", app.ProjectUpdate{Notes: &longText})
			return err
		},
		{outbox.KindUpdateProjectBrief, "title"}: func() error { return brief(app.BriefInput{Title: &longName}) },
		{outbox.KindUpdateProjectBrief, "text"}:  func() error { return brief(app.BriefInput{Markdown: &longLink}) },
	}
	before := e.unsent()
	for _, k := range outbox.KindsOf(gid.PlaceAsana) {
		typ, ok := outbox.PayloadType(k)
		if !ok {
			t.Fatalf("%s has no payload", k)
		}
		for i := range typ.NumField() {
			f := typ.Field(i)
			if !holdsText(f.Type) {
				continue
			}
			key, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			at := field{k, key}
			write := writes[at]
			delete(writes, at)
			if write == nil {
				if notWritten[key] == "" && notLimited[at] == "" {
					t.Errorf("%s of %s: say here how it is written, so that its limit is checked, or why it has none", key, k)
				}
				continue
			}
			err := write()
			if !errors.Is(err, task.ErrTooLong) {
				t.Errorf("%s of %s: err = %.200v, want ErrTooLong", key, k, err)
				continue
			}
			for l, want := range map[i18n.Lang]string{i18n.Ja: "長すぎます", i18n.En: "too long"} {
				if msg := i18n.Message(l, err); !strings.Contains(msg, want) || len(msg) > 300 {
					t.Errorf("%s of %s: %v: %.300q", key, k, l, msg)
				}
			}
		}
	}
	for at := range writes {
		t.Errorf("%s has no %s", at.kind, at.key)
	}
	if n := e.unsent(); n != before {
		t.Errorf("the outbox has %d entries, had %d", n, before)
	}
}

// holdsText reports whether a field of type typ can hold text.
func holdsText(typ reflect.Type) bool {
	switch typ.Kind() {
	case reflect.Pointer, reflect.Slice:
		return holdsText(typ.Elem())
	case reflect.String, reflect.Interface, reflect.Map, reflect.Struct:
		return true
	}
	return false
}

// What is made in Asana at once has the limits too: each method of OnlineWriter that takes
// a name.
func TestEveryOnlineNameHasALimit(t *testing.T) {
	e := newDeskEnv(t)
	w := &onlineFake{}
	o := e.uc.Online(e.clock, w)
	writes := map[string]func(name string) error{
		"CreateProject": func(name string) error {
			_, _, err := o.NewProject(e.ctx, name, "", false)
			return err
		},
		"InstantiateTask": func(name string) error {
			_, err := o.TaskFromTemplate(e.ctx, model.TaskTemplate{GID: "tt", Name: longName}, name)
			return err
		},
		"InstantiateProject": func(name string) error {
			_, err := o.ProjectFromTemplate(e.ctx, model.ProjectTemplate{GID: "pt", Name: longName}, readmodel.ProjectInput{Name: name})
			return err
		},
		"DuplicateProject": func(name string) error {
			_, err := o.CopyProject(e.ctx, "p1", name, "")
			return err
		},
		"SetProjectArchived": nil, // (no text)
		"SetProjectMembers":  nil, // (gids)
	}
	typ := reflect.TypeFor[app.OnlineWriter]()
	for i := range typ.NumMethod() {
		m := typ.Method(i).Name
		write, ok := writes[m]
		if !ok {
			t.Errorf("%s: say here how it is called with a name, or that it takes none", m)
		}
		if write == nil {
			continue
		}
		if err := write(longName + "い"); !errors.Is(err, task.ErrTooLong) || len(w.calls) > 0 {
			t.Errorf("%s: err = %.200v, %d calls", m, err, len(w.calls))
		}
		if err := write(okName); err != nil {
			t.Errorf("%s with the longest name: %.200v", m, err)
		}
		w.calls = nil
	}
	// a template's own name, longer in Asana, is not refused
	for _, m := range []string{"InstantiateTask", "InstantiateProject"} {
		if err := writes[m](longName); err != nil {
			t.Errorf("%s with the template's name: %.200v", m, err)
		}
	}
}

// What came from Asana longer stays, and is not refused when it is given again.
func TestLongAsanaValuesGivenAgain(t *testing.T) {
	e := newDeskEnv(t)
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	e.must(e.st.UpsertProjects(e.ctx, "w1", []asana.Project{{GID: "p9", Name: longName, Notes: longText, Members: []asana.Ref{{GID: "me"}}}}, "me"))
	e.must(e.st.ReplaceSections(e.ctx, "p9", []asana.Section{{GID: "s9", Name: longName}}))
	e.must(e.st.UpsertTags(e.ctx, []model.Tag{{GID: "g9", Name: longName, Workspace: &model.Ref{GID: "w1"}}}))
	e.must(e.st.SaveProjectOverview(e.ctx, "p9", nil, readmodel.BriefAvailable,
		&model.ProjectBrief{GID: "b9", Title: longName, Text: longText, HTMLText: "<body>" + longText + "</body>"}, e.now))
	e.must(e.st.UpsertTasks(e.ctx, []asana.Task{{GID: "t9", Name: "x", Workspace: ref("w1"),
		Memberships: []asana.Membership{{Project: ref("p9"), Section: ref("s9")}}}}))
	e.must(e.st.ReplaceStories(e.ctx, "t9", []asana.Story{{GID: "c9", Type: "comment", Text: longText, CreatedBy: ref("me")}}, e.now))

	_, err := e.sections().RenameHere(e.ctx, "s9", longName)
	e.must(err)
	e.must(e.uc.Tags(e.clock).UpdateHere(e.ctx, "g9", map[string]any{"name": longName, "color": "dark-red"}))
	e.must(e.relations().AddNewTag(e.ctx, "t1", longName)) // (the tag there is, not a new one)
	_, err = e.projects().UpdateHere(e.ctx, "p9", app.ProjectUpdate{Notes: &longText})
	e.must(err)
	title := "短い題"
	_, err = e.uc.Briefs(e.clock).SaveHere(e.ctx, "p9", app.BriefInput{Title: &title, Markdown: &longText})
	e.must(err)

	op := app.CommentOp{Op: app.CommentOpEdit, GID: "c9", MD: longText}
	p, err := e.comments().Plan(e.ctx, op)
	e.must(err)
	_, err = e.comments().Write(e.ctx, op, &p.Confirm)
	e.must(err)

	other := longText + "い"
	op.MD = other
	if _, err := e.comments().Plan(e.ctx, op); !errors.Is(err, task.ErrTooLong) {
		t.Errorf("another long comment: %.200v", err)
	}
	op = app.CommentOp{Op: app.CommentOpAdd, GID: "t9", MD: longText}
	if _, err := e.comments().Plan(e.ctx, op); !errors.Is(err, task.ErrTooLong) {
		t.Errorf("a new long comment: %.200v", err)
	}
	if _, err := e.projects().UpdateHere(e.ctx, "p9", app.ProjectUpdate{Notes: &other}); !errors.Is(err, task.ErrTooLong) {
		t.Errorf("other long notes: %.200v", err)
	}
	if _, err := e.uc.Briefs(e.clock).SaveHere(e.ctx, "p9", app.BriefInput{Markdown: &other}); !errors.Is(err, task.ErrTooLong) {
		t.Errorf("another long brief: %.200v", err)
	}
}

// Asana writes the same content otherwise than we do: what it is edited as, given again, is
// still the same, and one character more is not.
func TestLongRichTextGivenAgain(t *testing.T) {
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	for name, start := range map[string]string{
		"a mention":   `<a data-asana-gid="123" data-asana-type="user" href="https://app.asana.com/0/123">@Ken</a> `,
		"quotes":      `it's "x" &quot;y&quot; `,
		"line breaks": "<ul>\n<li>a</li>\n</ul>\n",
		"references":  "a&#13;\nb&#8232;c ",
	} {
		t.Run(name, func(t *testing.T) {
			e := newDeskEnv(t)
			html := "<body>" + start + longText + "\n</body>"
			e.must(e.st.UpsertProjects(e.ctx, "w1", []asana.Project{{GID: "p9", Name: "P", Notes: longText, HTMLNotes: html, Members: []asana.Ref{{GID: "me"}}}}, "me"))
			e.must(e.st.UpsertTasks(e.ctx, []asana.Task{{GID: "t9", Name: "x", Notes: longText, HTMLNotes: html, Workspace: ref("w1"),
				Memberships: []asana.Membership{{Project: ref("p9")}}}}))
			e.must(e.st.ReplaceStories(e.ctx, "t9", []asana.Story{{GID: "c9", Type: "comment", Text: longText, HTMLText: html, CreatedBy: ref("me")}}, e.now))
			writes := map[string]func(md string) error{
				"task": func(md string) error {
					_, err := e.tasks().ResolveUpdateFor(e.ctx, "t9", app.UpdateTaskInput{Notes: &md})
					return err
				},
				"project": func(md string) error {
					_, err := e.projects().UpdateHere(e.ctx, "p9", app.ProjectUpdate{Notes: &md})
					return err
				},
				"comment, planned": func(md string) error {
					_, err := e.comments().Plan(e.ctx, app.CommentOp{Op: app.CommentOpEdit, GID: "c9", MD: md})
					return err
				},
				"comment": func(md string) error {
					_, err := e.comments().Edit(e.ctx, "c9", md)
					return err
				},
			}
			md := richtext.ToEditableMarkdown(richtext.SafeHTML(html)) // (as it is read)
			for what, write := range writes {
				if err := write(md + "い"); !errors.Is(err, task.ErrTooLong) {
					t.Errorf("%s, another: %.200v", what, err)
				}
				if err := write(md); err != nil {
					t.Errorf("%s, the same: %.200v", what, err)
				}
			}
		})
	}
}

// A batch that changes a long name of Asana's and gives it back writes nothing: the second
// write would be refused after the first.
func TestBatchLongNameGivenBack(t *testing.T) {
	e := newDeskEnv(t)
	e.must(e.st.UpsertTasks(e.ctx, []asana.Task{{GID: "t9", Name: longName, Workspace: &asana.Ref{GID: "w1"},
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}))
	_, err := e.uc.Batch(e.clock, nil).Run(e.ctx, app.BatchInput{Writes: []app.BatchWrite{
		w("update_task", "", map[string]any{"gid": "t9", "name": "短く"}),
		w("update_task", "", map[string]any{"gid": "t9", "name": longName}),
	}})
	if !errors.Is(err, task.ErrTooLong) {
		t.Errorf("err = %.200v", err)
	}
	e.noOutbox()
}

// A copy is named after the original within the limit: the original's name is what is cut.
func TestLongNameOfACopy(t *testing.T) {
	e := newDeskEnv(t)
	e.must(e.st.UpsertTasks(e.ctx, []asana.Task{{GID: "t9", Name: okName, Workspace: &asana.Ref{GID: "w1"},
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}))
	g, err := e.uc.Copies(t.TempDir(), e.clock).Duplicate(e.ctx, "t9", "")
	e.must(err)
	d, err := e.st.GetTask(e.ctx, g)
	e.must(err)
	if err := task.CheckNameLen(d.Name); err != nil || d.Name != task.CopyName(i18n.Default(), okName) {
		t.Errorf("the copy's name: %v, %d characters", err, len([]rune(d.Name)))
	}
}

// A new tag whose name is too long is found before its task is made.
func TestNewTagTooLongLeavesNoTask(t *testing.T) {
	e := newDeskEnv(t)
	_, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "x", Project: "p1", Tags: []string{longName}})
	if !errors.Is(err, task.ErrTooLong) {
		t.Errorf("err = %.200v", err)
	}
	e.noOutbox()
}

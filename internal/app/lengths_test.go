package app_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
)

// Issue #383: what is written to Asana one at a time has the limits of the local-only data
// and of write_batch: 1,024 characters for a name, 65,000 for a text. Nothing is written
// over them.

var (
	longName, okName = strings.Repeat("あ", desk.MaxNameLen+1), strings.Repeat("あ", desk.MaxNameLen)
	longText, okText = strings.Repeat("あ", desk.MaxTextLen+1), strings.Repeat("あ", desk.MaxTextLen)
	// (a link's URL is not in the plain text: the Markdown is what is counted)
	longLink = "[x](https://example.com/" + strings.Repeat("a", desk.MaxTextLen) + ")"
)

func TestAsanaWritesRefuseLongTexts(t *testing.T) {
	e := newDeskEnv(t)
	added, err := e.comments().Add(e.ctx, "t1", "元の本文")
	e.must(err)
	me := added.GID()
	before := e.unsent()
	copies := e.uc.Copies(t.TempDir(), e.clock)
	for name, write := range map[string]func() error{
		"create, the name": func() error {
			_, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: longName, Project: "p1"})
			return err
		},
		"create, the notes": func() error {
			_, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "x", Notes: longText, Project: "p1"})
			return err
		},
		"create, a link in the notes": func() error {
			_, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "x", Notes: longLink, Project: "p1"})
			return err
		},
		"quick add, the name": func() error {
			_, err := e.tasks().CreateHere(e.ctx, app.CreateHereInput{Name: longName, Project: "p1"})
			return err
		},
		"update, the name": func() error {
			_, _, err := e.tasks().Update(e.ctx, "t1", app.UpdateTaskInput{Name: &longName})
			return err
		},
		"update, the notes": func() error {
			_, _, err := e.tasks().Update(e.ctx, "t1", app.UpdateTaskInput{Notes: &longText})
			return err
		},
		"update as resolved, the notes": func() error {
			_, err := e.tasks().UpdateHere(e.ctx, "t1", app.TaskUpdate{Notes: &longText})
			return err
		},
		"resolving the edit of a screen": func() error { // (before it moves the task)
			_, err := e.tasks().ResolveUpdate(e.ctx, app.UpdateTaskInput{Notes: &longText})
			return err
		},
		"duplicate, the name": func() error {
			_, err := copies.Duplicate(e.ctx, "t1", longName)
			return err
		},
		"add a comment": func() error {
			_, err := e.comments().Add(e.ctx, "t1", longText)
			return err
		},
		"edit a comment": func() error {
			_, err := e.comments().Edit(e.ctx, me, longText)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := write()
			if !errors.Is(err, desk.ErrTooLong) {
				t.Fatalf("err = %.200v, want ErrTooLong", err)
			}
			for l, want := range map[i18n.Lang]string{i18n.Ja: "長すぎます", i18n.En: "too long"} {
				if msg := i18n.Message(l, err); !strings.Contains(msg, want) || len(msg) > 300 {
					t.Errorf("%v: %.300q", l, msg)
				}
			}
			if n := e.unsent(); n != before {
				t.Errorf("the outbox has %d entries, had %d", n, before)
			}
		})
	}
}

func TestAsanaWritesTakeTheLongestTexts(t *testing.T) {
	e := newDeskEnv(t)
	r, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: okName, Notes: okText, Project: "p1"})
	e.must(err)
	if d, err := e.st.GetTask(e.ctx, r.GID()); err != nil || d.Name != okName || d.Notes != okText {
		t.Fatalf("the task was not made whole: %v", err)
	}
	_, _, err = e.tasks().Update(e.ctx, "t1", app.UpdateTaskInput{Name: &okName, Notes: &okText})
	e.must(err)
	_, err = e.comments().Add(e.ctx, "t1", okText)
	e.must(err)
}

// What came from Asana longer stays: the other fields can be changed, and the same value
// given again changes nothing and is not refused.
func TestLongTextsOfAsanaStay(t *testing.T) {
	e := newDeskEnv(t)
	e.must(e.st.UpsertTasks(e.ctx, []asana.Task{{GID: "t9", Name: longName, Notes: longText, Workspace: &asana.Ref{GID: "w1"},
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}))
	e.must(e.st.ReplaceStories(e.ctx, "t9", []asana.Story{{GID: "c9", Type: "comment", Text: longText, CreatedBy: &asana.Ref{GID: "me"}}}, e.now))
	done := true
	_, _, err := e.tasks().Update(e.ctx, "t9", app.UpdateTaskInput{Completed: &done})
	e.must(err)
	_, _, err = e.tasks().Update(e.ctx, "t9", app.UpdateTaskInput{Name: &longName, Notes: &longText})
	e.must(err)
	_, err = e.comments().Edit(e.ctx, "c9", longText)
	e.must(err)
	d, err := e.st.GetTask(e.ctx, "t9")
	e.must(err)
	if d.Name != longName || d.Notes != longText || !d.Completed {
		t.Error("the task's own texts changed")
	}
	_, err = e.uc.Copies(t.TempDir(), e.clock).Duplicate(e.ctx, "t9", "") // (named after it)
	e.must(err)
	other := longName + "い"
	if _, _, err := e.tasks().Update(e.ctx, "t9", app.UpdateTaskInput{Name: &other}); !errors.Is(err, desk.ErrTooLong) {
		t.Errorf("another long name: %.200v", err)
	}
}

// The agent's footer counts in the length, as in a dry run, and write_batch refuses such a
// comment before it writes anything.
func TestLongCommentWithFooter(t *testing.T) {
	e := footerEnv(t, "AI が書きました")
	md := strings.Repeat("a", desk.MaxTextLen-2)
	if _, err := e.comments().Add(e.ctx, "t1", md); !errors.Is(err, desk.ErrTooLong) {
		t.Errorf("err = %.200v", err)
	}
	_, err := e.uc.Batch(e.clock, nil).Run(e.ctx, app.BatchInput{Writes: []app.BatchWrite{
		w("create_task", "a", map[string]any{"name": "x", "project": "p1"}),
		w("add_comment", "", map[string]any{"gid": "t1", "text": md}),
	}})
	if !errors.Is(err, desk.ErrTooLong) {
		t.Errorf("batch: err = %.200v", err)
	}
	e.noOutbox()
}

package app_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/richtext"
)

// countedText is richtext.Converter, counting the conversions to rich text and the longest
// Markdown converted.
type countedText struct {
	richtext.Converter
	n, longest int
}

func (c *countedText) count(md string) { c.n, c.longest = c.n+1, max(c.longest, len(md)) }

func (c *countedText) TaskNotes(md string) (html, plain string) {
	c.count(md)
	return c.Converter.TaskNotes(md)
}

func (c *countedText) Comment(md string) (html, plain string) {
	c.count(md)
	return c.Converter.Comment(md)
}

// Converting can take the square of the length: a Markdown far longer than the long text
// there is now is refused without converting anything.
func TestLongTextRefusedWithoutConverting(t *testing.T) {
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	for name, html := range map[string]string{
		"rich":  "<body>" + longText + "</body>",
		"plain": "", // (rich text not in the cache)
		// long as rich text, short as Markdown
		"tags": "<body>" + strings.Repeat("<strong>a</strong> ", 5000) + "</body>",
	} {
		t.Run(name, func(t *testing.T) {
			e := newDeskEnv(t)
			e.must(e.st.UpsertProjects(e.ctx, "w1", []asana.Project{{GID: "p9", Name: "P", Notes: longText, HTMLNotes: html, Members: []asana.Ref{{GID: "me"}}}}, "me"))
			e.must(e.st.UpsertTasks(e.ctx, []asana.Task{{GID: "t9", Name: "x", Notes: longText, HTMLNotes: html, Workspace: ref("w1"),
				Memberships: []asana.Membership{{Project: ref("p9")}}}}))
			e.must(e.st.ReplaceStories(e.ctx, "t9", []asana.Story{{GID: "c9", Type: "comment", Text: longText, HTMLText: html, CreatedBy: ref("me")}}, e.now))
			text := &countedText{}
			tasks, projects, comments := e.tasks(), e.projects(), e.comments()
			tasks.Text, projects.Text, comments.Text = text, text, text
			for _, md := range []string{strings.Repeat("a", 2*task.MaxTextLen), strings.Repeat("a", len([]rune(longText))+1001)} {
				_, err := tasks.ResolveUpdateFor(e.ctx, "t9", app.UpdateTaskInput{Notes: &md})
				_, err2 := tasks.UpdateHere(e.ctx, "t9", app.TaskUpdate{Notes: &md})
				_, err3 := projects.UpdateHere(e.ctx, "p9", app.ProjectUpdate{Notes: &md})
				_, err4 := comments.Edit(e.ctx, "c9", md)
				_, err5 := comments.Plan(e.ctx, app.CommentOp{Op: app.CommentOpEdit, GID: "c9", MD: md})
				for i, err := range []error{err, err2, err3, err4, err5} {
					if !errors.Is(err, task.ErrTooLong) {
						t.Errorf("%d: %.200v", i, err)
					}
				}
			}
			if text.n != 0 {
				t.Errorf("%d conversions, the longest of %d bytes", text.n, text.longest)
			}
		})
	}
}

// A deep quote of many lines is edited as a Markdown a hundred times longer than it was
// written: that opens the way to no conversion of such a length, of what is given or of
// what there is now. That Markdown itself, given again, changes nothing.
func TestLongQuoteOpensNoConversion(t *testing.T) {
	e := newDeskEnv(t)
	notes := strings.Repeat("> ", 100) + "a\n" + strings.Repeat("b\n", 32000)
	_, _, err := e.tasks().Update(e.ctx, "t1", app.UpdateTaskInput{Notes: &notes})
	e.must(err)
	before, err := e.st.GetTask(e.ctx, "t1")
	e.must(err)
	asRead := richtext.ToEditableMarkdown(before.HTMLNotes)
	if len(asRead) < 1_000_000 {
		t.Fatalf("edited as %d bytes only", len(asRead))
	}
	text := &countedText{}
	tasks := e.tasks()
	tasks.Text = text
	_, err = tasks.UpdateHere(e.ctx, "t1", app.TaskUpdate{Notes: &asRead})
	e.must(err)
	if text.n != 0 {
		t.Errorf("%d conversions of what there is now", text.n)
	}
	for _, n := range []int{100_001, 1_000_000} {
		md := strings.Repeat("a", n)
		if _, err := tasks.UpdateHere(e.ctx, "t1", app.TaskUpdate{Notes: &md}); !errors.Is(err, task.ErrTooLong) {
			t.Errorf("%d: %.200v", n, err)
		}
	}
	if text.n != 0 {
		t.Errorf("%d conversions of a far longer text", text.n)
	}
	md := strings.Repeat("a", task.MaxTextLen+1)
	if _, err := tasks.UpdateHere(e.ctx, "t1", app.TaskUpdate{Notes: &md}); !errors.Is(err, task.ErrTooLong) {
		t.Errorf("just over: %.200v", err)
	}
	if text.longest > len(md) {
		t.Errorf("%d bytes converted", text.longest)
	}
	if after, err := e.st.GetTask(e.ctx, "t1"); err != nil || after.HTMLNotes != before.HTMLNotes || after.Notes != before.Notes {
		t.Errorf("the notes changed (%v)", err)
	}
}

// The long text there is now can be given again as it is read, whatever makes its Markdown
// longer than the text: escapes, line breaks of Windows, spaces around it.
func TestLongTextGivenAgainAsRead(t *testing.T) {
	lines := strings.Repeat("a*b_cdefghi\n", 6000) // (its Markdown has "\" before the marks)
	for name, html := range map[string]string{"rich": "<body>" + lines + "</body>", "plain": ""} {
		t.Run(name, func(t *testing.T) {
			e := newDeskEnv(t)
			e.must(e.st.UpsertTasks(e.ctx, []asana.Task{{GID: "t9", Name: "x", Notes: lines, HTMLNotes: html, Workspace: &asana.Ref{GID: "w1"},
				Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}))
			md := richtext.ToEditableMarkdown("<body>" + lines + "</body>")
			if len(md) < len(lines)+6000 {
				t.Fatalf("%d bytes of Markdown for %d", len(md), len(lines))
			}
			for what, md := range map[string]string{"as read": md, "CRLF": strings.ReplaceAll(md, "\n", "\r\n"), "spaces around": "\n\n" + md + "\n\n"} {
				if _, err := e.tasks().ResolveUpdateFor(e.ctx, "t9", app.UpdateTaskInput{Notes: &md}); err != nil {
					t.Errorf("%s: %.200v", what, err)
				}
			}
			md += "い"
			if _, err := e.tasks().ResolveUpdateFor(e.ctx, "t9", app.UpdateTaskInput{Notes: &md}); !errors.Is(err, task.ErrTooLong) {
				t.Errorf("another: %.200v", err)
			}
		})
	}
}

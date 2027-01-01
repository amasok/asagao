package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
)

// What someone else may have written is in none of the lines an editor may read as its own
// settings (the first and the last 5), and comes back as it was.
func TestEditorFilesKeepTextOffTheEdges(t *testing.T) {
	t.Parallel()
	const other = "OTHER"
	edges := func(what, file string) {
		t.Helper()
		lines := strings.Split(strings.TrimSuffix(file, "\n"), "\n")
		if len(lines) <= 2*editorEdge || !strings.Contains(file, other) {
			t.Fatalf("%s: %q", what, file)
		}
		for _, line := range append(lines[:editorEdge:editorEdge], lines[len(lines)-editorEdge:]...) {
			if strings.Contains(line, other) {
				t.Errorf("%s: %q is at the edge of\n%s", what, line, file)
			}
		}
	}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, body := range []string{"", other, other + "\n\n" + other} {
			for _, d := range []taskDoc{
				{Name: other, Due: other, Assignee: other, HasSection: true, Section: other, Body: body},
				{Name: other, Local: true, Body: body},
				{Name: other, Body: body, Awaiting: "# " + other},
			} {
				edges("task", d.Text(l))
				want := d.asRead()
				want.Local, want.Awaiting = false, "" // (not in the file)
				if got, err := parseTaskDoc(d.Text(l)); err != nil || got != want {
					t.Errorf("task read back as %+v, %v", got, err)
				}
			}
			brief := briefDoc{Title: other, Body: body}
			edges("brief", brief.Text(l))
			if got, err := parseBriefDoc(brief.Text(l)); err != nil || got != brief {
				t.Errorf("brief read back as %+v, %v", got, err)
			}
			project := projectDoc{Owner: other, Color: other, Body: body}
			edges("project", project.Text(l))
			if got, err := parseProjectDoc(project.Text(l)); err != nil || got != project {
				t.Errorf("project read back as %+v, %v", got, err)
			}
			change := taskEdit(app.EditDoc{"name": other, "notes": body})
			edges("approval", apvDocText(l, editApvID, change))
			if got, err := parseApvDoc(apvDocText(l, editApvID, change), change); err != nil || got["name"] != other || got["notes"] != body {
				t.Errorf("approval read back as %+v, %v", got, err)
			}
		}
		text := other + "\n" + other
		comment := &apvEdit{seq: 1, kind: outbox.KindAddComment, fields: []string{"text"}, draft: map[string]string{"text": text}}
		edges("approval's comment", apvDocText(l, editApvID, comment))
		if got, err := parseApvDoc(apvDocText(l, editApvID, comment), comment); err != nil || got["text"] != text {
			t.Errorf("approval's comment read back as %+v, %v", got, err)
		}
		file := EditorText(l, commentTemplate(l), text)
		edges("comment", file)
		if got := stripCommentTemplate(file); got != text {
			t.Errorf("comment read back as %q", got)
		}
		file = EditorText(l, tAnchorTemplate.In(l)+"\n\n", text)
		edges("local comment", file)
		if got := dropAnchorTemplate(file); got != text {
			t.Errorf("local comment read back as %q", got)
		}
	}
	edges("no head", EditorText(i18n.Ja, "", other))
}

// The lines put in the file go whatever the user does around them, and only those: a text
// that has the same lines keeps its own.
func TestReadEditorText(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		edge := tEditEdge.In(l)
		for _, head := range []string{"", "# a\n# b\n", "1\n2\n3\n4\n5\n"} {
			for _, text := range []string{"", "a\n\n\nb", edge, edge + "\na\n" + edge, strings.Repeat(edge+"\n", 7) + "a"} {
				file := EditorText(l, head, text)
				if got := ReadEditorText(head, file); got != head+text+"\n" {
					t.Errorf("%q under %q is read as %q", text, head, got)
				}
				if got := ReadEditorText(head, file+"more\n"); got != head+text+"\nmore\n" {
					t.Errorf("added below %q: %q", text, got)
				}
			}
			file := EditorText(l, head, "a")
			if got := ReadEditorText(head, strings.ReplaceAll(file, "\n", "\r\n")); got != strings.ReplaceAll(head+"a\n", "\n", "\r\n") {
				t.Errorf("CRLF: %q", got)
			}
		}
		if got := ReadEditorText("", "top\n"+EditorText(l, "", "a")); got != "top\na\n" {
			t.Errorf("added above: %q", got)
		}
		// written between the lines, above and below the text: nothing of them is left
		file := EditorText(l, commentTemplate(l), "a")
		lines := strings.Split(file, "\n")
		for i := range lines {
			if strings.TrimSpace(lines[i]) != edge {
				continue
			}
			for _, typed := range []string{"X", ""} {
				got := stripCommentTemplate(strings.Join(slices.Insert(slices.Clone(lines), i+1, typed), "\n"))
				if strings.Contains(got, "asagao:") || strings.Join(strings.Fields(got), "") != "a"+typed && strings.Join(strings.Fields(got), "") != typed+"a" {
					t.Errorf("%q typed below line %d: %q", typed, i, got)
				}
			}
		}
		// emptied but for a blank line between them: an empty comment
		if got := stripCommentTemplate(commentTemplate(l) + edge + "\n\n" + edge + "\n" + edge + "\n"); got != "" {
			t.Errorf("emptied: %q", got)
		}
	}
	if got := ReadEditorText("", "no such lines\n"); got != "no such lines\n" {
		t.Errorf("%q", got)
	}
}

// A custom field's value is drawn without control characters, on one line.
func TestFieldValueLine(t *testing.T) {
	t.Parallel()
	if got := fieldValueLine("a\x1b[2J\u202eb\nc\rd"); strings.ContainsAny(got, "\x1b\u202e\n\r") || !strings.Contains(got, "⏎") {
		t.Errorf("fieldValueLine = %q", got)
	}
}

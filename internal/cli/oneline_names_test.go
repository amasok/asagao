package cli

import (
	"bytes"
	"io"
	"strings"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// A name with line breaks makes no line of its own in the text output; a text that may have
// several lines keeps them.
func TestNamesStayOnOneLine(t *testing.T) {
	const name = "買う\nFAKE line\r\nFAKE again"
	l := i18n.En
	sum := readmodel.TaskSummary{GID: "t1", Name: name}
	detail := &readmodel.TaskDetail{TaskSummary: sum, Notes: "one\ntwo"}
	detail.Assignee = &readmodel.UserRef{GID: "u1", Name: name}
	detail.Tags = []string{name}
	detail.Subtasks = []readmodel.TaskSummary{sum}
	detail.Stories = []readmodel.StoryView{{GID: "c1", Type: "comment", Text: "three\nfour", CreatedBy: &readmodel.UserRef{Name: name}}}
	detail.Attachments = []readmodel.AttachmentView{{GID: "a1", Name: name}}
	detail.CustomFields = []readmodel.CustomFieldView{{GID: "f1", Name: name, Type: "text", Display: name}}

	for what, print := range map[string]func(io.Writer){
		"table":  func(w io.Writer) { printTable(w, [][]string{{name, "x"}, {"t2", name}}) },
		"detail": func(w io.Writer) { printTaskDetail(w, l, detail) },
		"overview": func(w io.Writer) {
			printProjectOverview(w, l, &readmodel.ProjectOverview{GID: "p1", Name: name, TeamName: name})
		},
		"groups": func(w io.Writer) {
			printGroupedTasks(w, l, []usecase.GroupedTasks{{Name: name, Count: 1, Tasks: []readmodel.TaskSummary{sum}}}, 1)
		},
		"comment": func(w io.Writer) {
			printCommentPlan(w, l, &usecase.CommentPlan{TaskName: name, Text: "three\nfour"}, "")
		},
		"fields": func(w io.Writer) {
			printFieldPlan(w, l, []fieldChangeJSON{{Field: name, Type: "text", Before: name, After: name}}, "")
		},
		"yes": func(w io.Writer) {
			_, _ = io.WriteString(w, i18n.Message(l, yesError(i18n.New("「%s」を消します", "delete %q"), i18n.New("はい", "yes"), name)))
		},
	} {
		var b bytes.Buffer
		print(&b)
		if !strings.Contains(b.String(), "FAKE line") {
			t.Errorf("%s: the name is not shown:\n%s", what, b.String())
		}
		for _, line := range strings.Split(b.String(), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "FAKE") {
				t.Errorf("%s: a name made a line:\n%s", what, b.String())
			}
		}
		if what == "detail" && (!strings.Contains(b.String(), "one\n") || !strings.Contains(b.String(), "three\n")) {
			t.Errorf("the texts lost their lines:\n%s", b.String())
		}
	}
}

package app

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
)

// A brief whose rich text has references to control characters, given back as it is read
// (richtext.SafeHTML), writes nothing; with a word changed, its table stays Asana's.
func TestBriefReadWithControlReferences(t *testing.T) {
	table := `<table class="z"><tr><td>x&#8232;y</td></tr></table>`
	for _, body := range []string{"<body>a&#13;\nb</body>", "<body>a" + table + "</body>"} {
		st, briefs := newBriefs(readmodel.ProjectOverview{GID: "p1", BriefState: readmodel.BriefAvailable,
			Brief: &readmodel.ProjectBrief{Title: "目的", Text: "a", HTMLText: body}})
		briefs.Text = richtext.Converter{}
		read := richtext.BriefToEditableMarkdown(richtext.SafeHTML(body), nil)
		if changed, err := briefs.SaveHere(context.Background(), "p1", BriefInput{Markdown: &read}); err != nil || changed || len(st.edits) != 0 {
			t.Errorf("%q given back: %v %v %+v", body, changed, err, st.edits)
		}
		edited := strings.Replace(read, "a", "c", 1)
		if changed, err := briefs.SaveHere(context.Background(), "p1", BriefInput{Markdown: &edited}); err != nil || !changed {
			t.Errorf("%q edited: %v %v", body, changed, err)
			continue
		}
		if got := st.edits[0].HTMLText; strings.Contains(body, table) && !strings.Contains(got, table) {
			t.Errorf("the table of %q is now %q", body, got)
		}
	}
}

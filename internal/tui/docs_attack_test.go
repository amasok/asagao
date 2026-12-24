package tui

import (
	"strings"
	"testing"
)

// docSection must not end at a "#" line of a code block, nor at a deeper heading, and
// must end at the next heading of the same or a higher level.
func TestDocSectionBoundariesAttack(t *testing.T) {
	doc := "# T\n\n## A\n\ntext\n\n```sh\n# a comment, not a heading\n## nor this\n```\n\n### A1\n\nsub\n\n## B\n\nafter\n"
	got, ok := docSection(doc, "## A")
	if !ok {
		t.Fatal("section ## A not found")
	}
	for _, want := range []string{"# a comment", "## nor this", "### A1", "sub"} {
		if !strings.Contains(got, want) {
			t.Errorf("section lacks %q: %q", want, got)
		}
	}
	if strings.Contains(got, "after") || strings.Contains(got, "## B") {
		t.Errorf("section runs past ## B: %q", got)
	}
	if _, ok := docSection(doc, "## C"); ok {
		t.Error("a missing heading was found")
	}
	// the heading must be the whole line: "## A" is not "## Apple"
	if _, ok := docSection("## Apple\nx\n", "## A"); ok {
		t.Error("## A matched ## Apple")
	}
	// a heading of a higher level ends it too; a last section runs to the end
	if got, _ := docSection("## A\nx\n# Top\ny\n", "## A"); strings.Contains(got, "y") {
		t.Errorf("section runs past a higher heading: %q", got)
	}
	if got, _ := docSection("## A\nx\n", "## A"); !strings.Contains(got, "x") {
		t.Errorf("last section is empty: %q", got)
	}
}

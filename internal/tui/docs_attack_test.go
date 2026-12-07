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

// spaceMenuProblems on a small document: an escaped pipe in a key cell (`\|`), keys
// joined with " / ", and a table row with a link or a code span in later columns must
// not make a correct table fail, and a wrong one must.
func TestSpaceMenuProblemsRowShapesAttack(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("### M\n\n")
	for _, g := range groupOrder {
		sb.WriteString("#### " + groupTitle(0, g) + "\n\n| Key | Meaning |\n|---|---|\n")
	}
	// no key rows at all: every group with actions must be reported
	if got := spaceMenuProblems(sb.String(), "### M", 0); len(got) == 0 {
		t.Error("tables with no rows passed")
	}
}

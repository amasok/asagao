package tui

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// The editor's file is written in the language of the screen, and read back in either:
// completed takes 完了 / 未完了 in English too (design 3.1, input words).
func TestEditDocLanguage(t *testing.T) {
	en := taskDoc{Name: "Buy a sofa", Due: "2026-11-20", Assignee: "me"}.Text(i18n.En)
	if i18n.HasJapanese(en) {
		t.Fatalf("Japanese in the English file:\n%s", en)
	}
	for _, c := range []struct {
		word string
		want bool
	}{{"完了", true}, {"未完了", false}, {"true", true}, {"false", false}} {
		s := strings.Replace(en, "completed: false", "completed: "+c.word, 1)
		d, err := parseTaskDoc(s)
		if err != nil || d.Completed != c.want || d.Name != "Buy a sofa" {
			t.Errorf("completed: %s: got %+v, %v; want completed %v", c.word, d, err, c.want)
		}
	}
	// a file written in Japanese reads the same
	if d, err := parseTaskDoc(taskDoc{Name: "a", Completed: true}.Text(i18n.Ja)); err != nil || !d.Completed {
		t.Errorf("Japanese file: %+v, %v", d, err)
	}
	// the errors are said in the language asked for
	_, err := parseTaskDoc("---\nname: a\ncolor: red\n---\n")
	if got := i18n.Message(i18n.En, err); i18n.HasJapanese(got) || !strings.Contains(got, "color") {
		t.Errorf("English error: %q", got)
	}
}

// A comment's file has its head in the language of the screen; the head is taken off in
// either language.
func TestCommentTemplateLanguage(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		if got := stripCommentTemplate(commentTemplate(l) + "hello"); got != "hello" {
			t.Errorf("written in %v: %q", l, got)
		}
	}
	if i18n.HasJapanese(commentTemplate(i18n.En)) {
		t.Errorf("Japanese in the English head: %q", commentTemplate(i18n.En))
	}
}

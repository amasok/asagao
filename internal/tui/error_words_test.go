package tui

import (
	"errors"
	"go/ast"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// bothWays is an error with words in both languages, and a control character.
type bothWays struct{}

func (bothWays) Error() string { return "neither" }
func (bothWays) Localize(l i18n.Lang) string {
	return map[i18n.Lang]string{i18n.Ja: "だめ\x1b[2J", i18n.En: "broken\x1b[2J"}[l]
}

// The errors a screen shows are in its language, without control characters, whatever
// brought them (Issue #386).
func TestErrorsInTheLanguageOfTheScreen(t *testing.T) {
	t.Parallel()
	bad := bothWays{}
	for name, msg := range map[string]func(*Model) tea.Msg{
		"the calendar": func(*Model) tea.Msg { return calendarLoadedMsg{err: bad} },
		"the sidebar":  func(m *Model) tea.Msg { return scopesLoadedMsg{seq: m.scopesSeq, err: bad} },
		"the list":     func(m *Model) tea.Msg { return tasksLoadedMsg{seq: m.list.seq, err: bad} },
		"the teams":    func(*Model) tea.Msg { return teamChoiceMsg{err: bad} },
		"a brief":      func(*Model) tea.Msg { return briefEditReadyMsg{err: bad} },
		"a project":    func(*Model) tea.Msg { return projectEditReadyMsg{err: bad} },
		"the images":   func(*Model) tea.Msg { return imagesReadyMsg{err: bad} },
		"the details":  func(m *Model) tea.Msg { return detailFetchedMsg{gid: m.detailGID(), err: bad} },
		"an attachment": func(m *Model) tea.Msg {
			return detailFetchedMsg{gid: m.detailGID(), err: &readmodel.AttachmentsError{Err: bad}}
		},
		"a named reason": func(*Model) tea.Msg { return writeDoneMsg{err: i18n.Errorf(tErrorOf, "section", bad)} },
	} {
		for l, want := range map[i18n.Lang]string{i18n.Ja: "だめ", i18n.En: "broken"} {
			h := newHarness(t, 140, 40)
			h.m.lang = l
			h.m.Update(msg(h.m))
			if s := h.m.status; !strings.Contains(s, want) || strings.Contains(s, "\x1b") {
				t.Errorf("%s: %q does not say %q", name, s, want)
			}
		}
	}
}

// Where what was written is kept is said, whatever the error.
func TestKeptPathStaysWithDeskErrors(t *testing.T) {
	t.Parallel()
	err := &leftError{errors.New(tProjectEditKept.F(i18n.En, errText(i18n.En, readmodel.ErrDeskSending), "/x/y.md"))}
	if s := errText(i18n.En, err); !strings.Contains(s, "/x/y.md") {
		t.Errorf("the path is lost: %q", s)
	}
}

// The name typed for a new project is told when the teams cannot be read: nothing else has it.
func TestNewProjectNameKeptWithoutTeams(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 140, 40)
	h.send(teamChoiceMsg{name: "新しい計画", err: errors.New("locked")})
	if s := h.m.status; !strings.Contains(s, "新しい計画") || !strings.Contains(s, "locked") || !h.m.leftSaid {
		t.Errorf("status %q, told as left: %v", s, h.m.leftSaid)
	}
}

// errText (desk.go) is the only way from an error to the words of a screen.
func TestErrorsAreSaidByErrText(t *testing.T) {
	t.Parallel()
	set, files := tuiFiles(t)
	words := []string{"errWords", "Error", "Localize"} // (errText, and the errors defined here)
	isErr := func(e ast.Expr) bool {
		name := ""
		switch e := e.(type) {
		case *ast.Ident:
			name = e.Name
		case *ast.SelectorExpr:
			name = e.Sel.Name
		}
		return name == "err" || name == "fetch" || strings.HasSuffix(name, "Err")
	}
	seen := false
	walkFuncs(files, func(fn string, in []ast.Node, n ast.Node) {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok {
			return
		}
		pkg, _ := sel.X.(*ast.Ident)
		say := func(what string) {
			t.Errorf("%s: %s in %s: use errText (desk.go), in the language of the screen and without control characters", set.Position(c.Pos()), what, fn)
		}
		switch {
		case sel.Sel.Name == "Message" && pkg != nil && pkg.Name == "i18n":
			seen = true
			if !slices.Contains(words, fn) {
				say("i18n.Message")
			}
		case sel.Sel.Name == "Error" && len(c.Args) == 0:
			// (looked into, not shown)
			if !slices.Contains(words, fn) && (len(in) == 0 || calls(in[len(in)-1]) != "Contains") {
				say("Error()")
			}
		case pkg != nil && pkg.Name == "fmt" && sel.Sel.Name == "Errorf":
			say("fmt.Errorf (its text is in one language: i18n.Errorf)")
		case sel.Sel.Name == "F" || sel.Sel.Name == "N" || pkg != nil && pkg.Name == "fmt":
			if slices.ContainsFunc(c.Args, isErr) {
				say("an error as an argument of " + sel.Sel.Name)
			}
		}
	})
	if !seen {
		t.Error("i18n.Message is called nowhere: this test looks at nothing")
	}
}

package archtest

import (
	"fmt"
	"go/ast"
	"go/token"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// Which outbox entries a query of the store takes is said by a set of states
// (outbox.Reapplied, …), written as SQL by stateSQL in outbox_states.go (Issue #387). So no
// other file of internal/store compares a state column with a state's name in its SQL.
// The states of other tables have some of the same names: those are listed in
// stateNameExceptions, with why. Setting the column (SET state = 'pending') is not a
// comparison, nor is one with a parameter (state = ?), whose value has the type. Tests are
// not checked. Not seen: a comparison cut in two literals, unless it is cut at the name, and
// one written in another way (CASE state WHEN 'sent', 'sent' = state, state LIKE 'sent').

// stateNameException is a declaration that compares another table's state with n names.
type stateNameException struct {
	file, decl string
	n          int
	why        string
}

var stateNameExceptions = []stateNameException{
	{"approvals_view.go", "approvalListCols", 2, "approvals: the approval's own state (domain/approval)"},
	{"desk_awaiting.go", "replyByExpr", 1, "item_links: a comment's send"},
	{"links.go", "deskRefTargetsTx", 1, "item_links: sent, by the constant sendDone"},
	{"links_send.go", "sentToExpr", 1, "item_links: where a desk item was sent"},
	{"links_send.go", "deskProjectSendColumns", 2, "item_links: a desk project's send"},
	{"links_send.go", "sendIn", 1, "item_links: a send, in the states given"},
	{"links_send.go", "sentToAsanaIn", 1, "item_links: a send, in the states given"},
	{"links_send.go", "deskSentToGitHubAs", 1, "item_links: what was sent as an id"},
	{"links_send.go", "deskSentAs", 1, "item_links: what was sent as an id"},
	{"links_send.go", "returnSendTx", 1, "item_links: a send that came back"},
	{"links_send.go", "retrySendTx", 1, "item_links: a send taken again"},
	{"links_send.go", "sendCheckedTx", 1, "item_links: a send looked for"},
}

// stateNameFree are the files that make the conditions (and the moves, from the next stage).
var stateNameFree = []string{"outbox_states.go", "outbox_move.go"}

// stateCompare is a comparison of a state column with one of the names, or with a name put
// in the text by the code around it ("state = '" + …, "state = '%s'").
var stateCompare = func() *regexp.Regexp {
	names := make([]string, len(outbox.States))
	for i, s := range outbox.States {
		names[i] = regexp.QuoteMeta(string(s))
	}
	name := `'(?:(?:` + strings.Join(names, "|") + `)'|%|$)`
	return regexp.MustCompile(`(?is)\bstate["` + "`" + `\]]?\s*(?:(?:==?|<>|!=|\bIS(?:\s+NOT)?\b)\s*` + name + `|(?:NOT\s+)?IN\s*\([^)]*?` + name + `)`)
}()

var (
	stateSetEnd  = regexp.MustCompile(`(?i)(?:\bSET\s+|,\s*)$`)
	stateClauses = regexp.MustCompile(`(?i)\b(?:SET|WHERE|SELECT)\b`)
)

// stateComparisons are the comparisons in one SQL text.
func stateComparisons(sql string) []string {
	var out []string
	for _, m := range stateCompare.FindAllStringIndex(sql, -1) {
		before := sql[:m[0]]
		if stateSetEnd.MatchString(before) { // an assignment, in the list of a SET
			if c := stateClauses.FindAllString(before, -1); len(c) > 0 && strings.EqualFold(c[len(c)-1], "SET") {
				continue
			}
		}
		out = append(out, sql[m[0]:m[1]])
	}
	return out
}

type stateNameUse struct {
	file, decl, text string
	line             int
}

// stateNameUses are the comparisons in the string literals of f, with the function or the
// variable each is in.
func stateNameUses(fset *token.FileSet, file string, f *ast.File) []stateNameUse {
	var out []stateNameUse
	in := func(n ast.Node, decl string) {
		ast.Inspect(n, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			text, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			for _, c := range stateComparisons(text) {
				out = append(out, stateNameUse{file, decl, c, fset.Position(lit.Pos()).Line})
			}
			return true
		})
	}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok {
			in(d, declName(d))
			continue
		}
		for _, s := range g.Specs {
			name := declName(d)
			if v, ok := s.(*ast.ValueSpec); ok {
				name = v.Names[0].Name
			}
			in(s, name)
		}
	}
	return out
}

func stateNameProblems(found []stateNameUse, exceptions []stateNameException) []string {
	type key struct{ file, decl string }
	uses := map[key][]stateNameUse{}
	for _, u := range found {
		k := key{u.file, u.decl}
		uses[k] = append(uses[k], u)
	}
	var out []string
	for _, e := range exceptions {
		k := key{e.file, e.decl}
		if e.why == "" {
			out = append(out, fmt.Sprintf("%s %s: an exception without a reason", e.file, e.decl))
		}
		if n := len(uses[k]); n != e.n {
			out = append(out, fmt.Sprintf("%s %s: %d comparisons, the exception is of %d", e.file, e.decl, n, e.n))
		}
		delete(uses, k)
	}
	for _, k := range slices.Collect(maps.Keys(uses)) {
		for _, u := range uses[k] {
			out = append(out, fmt.Sprintf("%s:%d %s: %s", u.file, u.line, u.decl, u.text))
		}
	}
	return out
}

func TestOutboxStatesAreComparedBySets(t *testing.T) {
	fset, files := storeFiles(t)
	var found []stateNameUse
	for name, f := range files {
		if !slices.Contains(stateNameFree, name) {
			found = append(found, stateNameUses(fset, name, f)...)
		}
	}
	report(t, stateNameProblems(found, stateNameExceptions),
		"a state of the outbox written in SQL (use stateSQL with a set of domain/outbox):")
}

func TestStateComparisons(t *testing.T) {
	for sql, want := range map[string]int{
		"SELECT id FROM outbox WHERE state = 'pending'":                              1,
		"kind = ? AND o.state <> 'sent'":                                             1,
		"kind = ? AND state != 'sent'":                                               1,
		"state IS NOT 'sent'":                                                        1,
		"state NOT IN ('failed', 'sent') AND state\n\t= 'sending'":                   2,
		"state in ('done', 'sending')":                                               1, // not the first
		"SELECT SUM(state = 'conflict'), SUM(state IN('failed'))":                    2,
		"SELECT gid, state = 'conflict' FROM outbox":                                 1, // no SET before the comma
		"UPDATE outbox SET verify = 1 WHERE id IN (1, 2) AND state = 'sending'":      1,
		"UPDATE outbox SET state = 'pending' WHERE id = ? AND state = 'sending'":     1,
		"UPDATE outbox SET verify = CASE WHEN state = 'sending' THEN 1 ELSE 0 END":   1,
		"UPDATE outbox SET verify = 1, state = 'pending', last_error = ?":            0,
		"UPDATE outbox SET verify = 1 WHERE id = (SELECT max(id), state = 'pending'": 1,
		"state = '":                   1, // … + name
		"state = '%s'":                1,
		"state IN (?, ?)":             0,
		"state = ?":                   0,
		"o.state NOT IN ('closed')":   0,
		"brief_state = 'pending'":     0, // another column
		"state, 'pending'":            0,
		"the state 'pending' is":      0,
		"state IN (?) AND x = 'sent'": 0,
	} {
		if got := stateComparisons(sql); len(got) != want {
			t.Errorf("%q: %q, want %d", sql, got, want)
		}
	}
}

func TestStateNameProblems(t *testing.T) {
	fset, f := parseSrc(t, `package store
const cols = "id, state <> 'sent'"
var (
	a = 1
	list = "x" + f("state = 'pending'")
)
func (s *Store) read() {
	s.q("state = 'failed' OR state = 'conflict'")
	s.q("UPDATE outbox SET state = 'pending' WHERE id = ?")
}
`)
	found := stateNameUses(fset, "x.go", f)
	if got := stateNameProblems(found, nil); len(got) != 4 {
		t.Errorf("found %q", got)
	}
	all := []stateNameException{{"x.go", "cols", 1, "y"}, {"x.go", "list", 1, "y"}, {"x.go", "read", 2, "y"}}
	if got := stateNameProblems(found, all); len(got) != 0 {
		t.Errorf("excepted: %q", got)
	}
	for what, e := range map[string]stateNameException{
		"one more than excepted": {"x.go", "read", 1, "y"},
		"no reason":              {"x.go", "read", 2, ""},
	} {
		if got := stateNameProblems(found, []stateNameException{all[0], all[1], e}); len(got) != 1 {
			t.Errorf("%s: %q", what, got)
		}
	}
	if got := stateNameProblems(found, append(slices.Clone(all), stateNameException{"gone.go", "read", 1, "y"})); len(got) != 1 {
		t.Errorf("an exception not used: %q", got)
	}
}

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

// stateNameFree are the files that make the conditions, and the moves.
var stateNameFree = []string{"outbox_states.go", "outbox_move.go"}

// The state of an entry, and of an approval, is changed in one place each, by the table of
// its domain package (Next, Issue #387): moveOpTx of outbox_move.go, moveApprovalTx of
// approvals_move.go. No other file of internal/store sets the column, to a name or a
// parameter: in an UPDATE of the table, in what an INSERT does on a conflict, or by
// replacing the row. An UPDATE whose literal ends where an assignment is to come (SET " + …,
// or a comma) is taken for one that does. (A row's first state is its INSERT's.) Not seen:
// a table's name, or assignments, put in the text by the code around it ("SET %s", or
// "SET verify = 1" + rest).
var stateMoveFiles = map[string]string{"outbox": "outbox_move.go", "approvals": "approvals_move.go"}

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
	stateSet = regexp.MustCompile(`(?i)\bSET\s`)
	// stateAssign is an assignment to the state column at the start of one of a SET's.
	stateAssign = regexp.MustCompile("(?is)^\\s*(?:[\"`\\[]?state[\"`\\]]?\\s*=|\\([^()]*\\bstate\\b[^()]*\\)\\s*=)")
	stateSetEnd = regexp.MustCompile(`(?i)^(?:WHERE|FROM|RETURNING)\b`)
	stateWord   = regexp.MustCompile(`(?i)\bstate\b`)
	// tableSet is, by table, what comes before a SET of its columns: its UPDATE's, or that
	// of an INSERT's ON CONFLICT … DO UPDATE.
	tableSet = tableRegexps("(?is)(?:\\bUPDATE\\s+(?:OR\\s+\\w+\\s+)?%s\\s+(?:AS\\s+\\w+\\s+|\\w+\\s+)?|\\bINTO\\s+%[1]s\\b[^;]*\\bDO\\s+UPDATE\\s+)$")
	// tableReplace is, by table, a statement that replaces its rows.
	tableReplace = tableRegexps(`(?is)\bREPLACE\s+INTO\s+%s(?:\W|$)`)
)

// tableRegexps makes, for each table whose state is checked, the regexp of format, whose %s
// is the table's name as SQL writes it.
func tableRegexps(format string) map[string]*regexp.Regexp {
	out := map[string]*regexp.Regexp{}
	for table := range stateMoveFiles {
		out[table] = regexp.MustCompile(fmt.Sprintf(format, "(?:main\\s*\\.\\s*)?[\"`\\[]?"+table+"[\"`\\]]?"))
	}
	return out
}

// setAssignments are the starts of the assignments of the SET whose list starts at from:
// up to its WHERE, not the commas within parentheses or quotes.
func setAssignments(sql string, from int) []int {
	out, depth := []int{from}, 0
	for i := from; i < len(sql); i++ {
		switch c := sql[i]; {
		case c == '\'':
			for i++; i < len(sql) && sql[i] != '\''; i++ {
			}
		case c == '(':
			depth++
		case c == ')':
			if depth--; depth < 0 { // the end of what the SET is in
				return out
			}
		case depth > 0:
		case c == ';':
			return out
		case c == ',':
			out = append(out, i+1)
		case strings.ContainsRune(" \t\n)'", rune(sql[i-1])) && stateSetEnd.MatchString(sql[i:]):
			return out
		}
	}
	return out
}

// stateAssignments are where one SQL text sets a state column: any table's, or (table not
// "") that table's only, and where its SET goes on in another text.
func stateAssignments(sql, table string) (at []int) {
	for _, m := range stateSet.FindAllStringIndex(sql, -1) {
		if table != "" && !tableSet[table].MatchString(sql[:m[0]]) {
			continue
		}
		for _, a := range setAssignments(sql, m[1]) {
			if s := stateAssign.FindString(sql[a:]); s != "" {
				at = append(at, a+stateWord.FindStringIndex(s)[0])
			} else if table != "" && strings.TrimSpace(sql[a:]) == "" {
				at = append(at, m[0])
			}
		}
	}
	return at
}

// stateWrites finds the writes of table's state column in one SQL text.
func stateWrites(table string) func(sql string) []string {
	return func(sql string) []string {
		var out []string
		for _, at := range stateAssignments(sql, table) {
			out = append(out, strings.TrimSpace(sql[at:min(len(sql), at+20)]))
		}
		for _, m := range tableReplace[table].FindAllString(sql, -1) {
			out = append(out, strings.TrimSpace(m))
		}
		return out
	}
}

// stateComparisons are the comparisons in one SQL text.
func stateComparisons(sql string) []string {
	set := stateAssignments(sql, "")
	var out []string
	for _, m := range stateCompare.FindAllStringIndex(sql, -1) {
		if !slices.Contains(set, m[0]) {
			out = append(out, sql[m[0]:m[1]])
		}
	}
	return out
}

type stateNameUse struct {
	file, decl, text string
	line             int
}

// stateNameUses are what find finds (stateComparisons, stateWrites) in the string literals of
// f, with the function or the variable each is in.
func stateNameUses(fset *token.FileSet, file string, f *ast.File, find func(sql string) []string) []stateNameUse {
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
			for _, c := range find(text) {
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
			out = append(out, fmt.Sprintf("%s %s: %d found, the exception is of %d", e.file, e.decl, n, e.n))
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
			found = append(found, stateNameUses(fset, name, f, stateComparisons)...)
		}
	}
	report(t, stateNameProblems(found, stateNameExceptions),
		"a state of the outbox written in SQL (use stateSQL with a set of domain/outbox):")
}

func TestStatesAreSetInOnePlace(t *testing.T) {
	fset, files := storeFiles(t)
	for table, only := range stateMoveFiles {
		if files[only] == nil {
			t.Fatalf("no %s", only)
		}
		if len(stateNameUses(fset, only, files[only], stateWrites(table))) == 0 {
			t.Errorf("%s: no write of the state of %s found", only, table)
		}
		var found []stateNameUse
		for name, f := range files {
			if name != only {
				found = append(found, stateNameUses(fset, name, f, stateWrites(table))...)
			}
		}
		report(t, stateNameProblems(found, nil),
			"the state of a row of "+table+" set outside "+only+" (use an event of its domain package):")
	}
}

// The writes of a table's state are found whatever the table is.
func TestStateWritesOfApprovals(t *testing.T) {
	for sql, want := range map[string]int{
		"UPDATE approvals SET state = ?, reason = ? WHERE id = ?":                               1,
		"UPDATE approvals SET ":                                                                 1,
		"UPDATE approvals SET building = ? WHERE id = ? AND state = ?":                          0,
		"INSERT INTO approvals(id, state) VALUES(?, ?) ON CONFLICT(id) DO UPDATE SET state = 1": 1,
		"UPDATE outbox SET state = ?":                                                           0,
		"UPDATE outbox SET approvals = 1, state = ?":                                            0,
	} {
		if got := stateWrites("approvals")(sql); len(got) != want {
			t.Errorf("%q: %q, want %d", sql, got, want)
		}
	}
}

func TestStateWrites(t *testing.T) {
	for sql, want := range map[string]int{
		"UPDATE outbox SET state = 'pending' WHERE id = ?":                                1,
		"UPDATE outbox SET verify = 1,\n\t\tstate = ?, last_error = '' WHERE id = ?":      1,
		"update  outbox\nset state='sent'":                                                1,
		"UPDATE OR IGNORE outbox AS o SET \"state\" = ?":                                  1,
		"UPDATE outbox SET (verify, state) = (1, 'pending')":                              1,
		"UPDATE outbox SET base = (SELECT a, b FROM x WHERE y = 1), state = 'pending'":    1,
		"UPDATE outbox SET last_error = 'a, state = (', state = ?":                        1,
		"UPDATE outbox SET verify = 1; UPDATE outbox SET state = ?":                       1,
		"UPDATE outbox SET state = ":                                                      1, // … + name
		"UPDATE outbox SET verify = 0 WHERE id = ? AND state = ?":                         0,
		"UPDATE outbox SET verify = 0 WHERE id IN (1, 2) AND approval_id = '', state = 1": 0,
		"UPDATE outbox SET verify = CASE WHEN state = 'sending' THEN 1 ELSE 0 END":        0,
		"UPDATE outbox SET base = 'x, state = 1'":                                         0,
		"UPDATE outbox SET brief_state = 1, x = state = 'sent'":                           0,
		"UPDATE approvals SET state = ?":                                                  0,
		"UPDATE outbox_old SET state = ?":                                                 0,
		"INSERT INTO outbox(state) VALUES(?)":                                             0,
		"SELECT state = 'sent' FROM outbox":                                               0,
		// put together from more than one text
		"UPDATE outbox SET ":               1,
		"UPDATE outbox SET verify = 1,\n ": 1,
		"UPDATE outbox SET verify = ":      0, // the value of verify
		"UPDATE item_links SET ":           0,
		// an INSERT that finds the row there
		"INSERT INTO outbox(id, state) VALUES(?, ?) ON CONFLICT(id) DO UPDATE SET verify = 1, state = excluded.state": 1,
		"INSERT INTO outbox(id, state) VALUES(?, ?) ON CONFLICT DO UPDATE SET verify = 1":                             0,
		"INSERT INTO item_links(state) SELECT id FROM outbox ON CONFLICT DO UPDATE SET state = excluded.state":        0,
		"INSERT INTO outbox(id) VALUES(1); INSERT INTO x(id) VALUES(1) ON CONFLICT DO UPDATE SET state = 1":           0,
		"INSERT OR REPLACE INTO outbox(id, state) VALUES(?, ?)":                                                       1,
		"REPLACE INTO \"outbox\" VALUES(?)":                                                                           1,
		"INSERT OR REPLACE INTO outbox_old(state) VALUES(?)":                                                          0,
		"UPDATE outbox SET payload = replace(payload, ?1, ?2) WHERE id = ?":                                           0,
	} {
		if got := stateWrites("outbox")(sql); len(got) != want {
			t.Errorf("%q: %q, want %d", sql, got, want)
		}
	}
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
		"UPDATE outbox SET base = (SELECT a FROM x WHERE y = 1), state = 'pending'":  0,
		"UPDATE approvals SET base = ?, state = 'held' WHERE state = 'sending'":      1, // the condition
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
	if got := stateNameUses(fset, "x.go", f, stateWrites("outbox")); len(got) != 1 || got[0].decl != "read" {
		t.Errorf("writes: %+v", got)
	}
	found := stateNameUses(fset, "x.go", f, stateComparisons)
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

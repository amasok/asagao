package outbox

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"testing"
)

// Which states each named set has: every state in every set, so that one added is decided
// for each of them.
func TestStateSets(t *testing.T) {
	sets := []struct {
		name string
		set  StateSet
	}{{"Reapplied", Reapplied}, {"Undelivered", Undelivered}, {"Waiting", Waiting}, {"Marked", Marked},
		{"Overlaid", Overlaid}, {"Foldable", Foldable}, {"NotSending", NotSending}}
	const y, n = true, false
	want := map[State][7]bool{
		//                   Reapplied, Undelivered, Waiting, Marked, Overlaid, Foldable, NotSending
		"pending":           {y, y, y, y, y, y, y},
		"sending":           {y, y, y, y, y, n, n},
		"conflict":          {y, y, n, y, y, y, y},
		"failed":            {n, y, n, y, n, n, y},
		"awaiting_approval": {y, y, n, n, n, n, y},
		"sent":              {n, n, n, n, n, n, y},
	}
	if len(want) != len(States) {
		t.Errorf("%d states in the table, %d in States", len(want), len(States))
	}
	for _, st := range States {
		row, ok := want[st]
		if !ok {
			t.Errorf("state %q is not in the table: decide which sets have it", st)
			continue
		}
		for i, s := range sets {
			if got := s.set.Has(st); got != row[i] {
				t.Errorf("%s has %q = %v, want %v", s.name, st, got, row[i])
			}
		}
	}
	for _, s := range sets {
		seen := map[State]bool{}
		for _, st := range s.set {
			if _, ok := want[st]; !ok || seen[st] {
				t.Errorf("%s: %q is not a state, or twice in it", s.name, st)
			}
			seen[st] = true
		}
	}
}

// States has every constant of type State.
func TestStatesIsComplete(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "state.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	ast.Inspect(f, func(node ast.Node) bool {
		v, ok := node.(*ast.ValueSpec)
		if !ok || len(v.Values) != 1 {
			return true
		}
		if typ, ok := v.Type.(*ast.Ident); !ok || typ.Name != "State" {
			return true
		}
		n++
		text, err := strconv.Unquote(v.Values[0].(*ast.BasicLit).Value)
		if err != nil {
			t.Fatal(err)
		}
		if !StateSet(States).Has(State(text)) {
			t.Errorf("States lacks %s", v.Names[0].Name)
		}
		return true
	})
	if n != len(States) {
		t.Errorf("%d constants, %d in States", n, len(States))
	}
}

// The state's type changes nothing in an entry's JSON.
func TestStateJSON(t *testing.T) {
	b, err := json.Marshal(Op{State: StateAwaitingApproval})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil || m["state"] != "awaiting_approval" {
		t.Fatalf("%s, %v", b, err)
	}
	var op Op
	if err := json.Unmarshal(b, &op); err != nil || op.State != StateAwaitingApproval {
		t.Fatalf("read back %+v, %v", op, err)
	}
}

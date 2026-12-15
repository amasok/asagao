package commitref

import (
	"reflect"
	"strings"
	"testing"
)

// Desk tasks referred to by a pull request (Issue #263, design 3.1).

const dk = "8f3a1c0e5b7d2a94"

func TestParseTextDesk(t *testing.T) {
	d := Ref{DeskID: "desk:" + dk}
	for _, tc := range []struct {
		name, text string
		want       []Ref
	}{
		{"alone", "desk:" + dk, []Ref{d}},
		{"in a sentence", "for (desk:" + dk + ").", []Ref{d}},
		{"once, in order", "#" + a + " desk:" + dk + " desk:" + dk, []Ref{{TaskGID: a}, d}},
		{"17 digits", "desk:" + dk + "0", nil},
		{"15 digits", "desk:" + dk[:15], nil},
		{"runs into a letter", "desk:" + dk + "x", nil},
		{"runs into _", "desk:" + dk + "_", nil},
		{"after a letter", "xdesk:" + dk, nil},
		{"after a digit", "1desk:" + dk, nil},
		{"after _", "_desk:" + dk, nil},
		{"after :", "a:desk:" + dk, nil},
		{"upper-case hex", "desk:" + strings.ToUpper(dk), nil},
		{"DESK:", "DESK:" + dk, nil},
		{"Desk:", "Desk:" + dk, nil},
		{"digits only", "desk:1234567890123456", []Ref{{DeskID: "desk:1234567890123456"}}},
	} {
		if got := ParseText(tc.text); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: ParseText(%q) = %+v, want %+v", tc.name, tc.text, got, tc.want)
		}
	}
}

func TestParseBranchDesk(t *testing.T) {
	d := Ref{DeskID: "desk:" + dk}
	for _, tc := range []struct {
		branch string
		want   []Ref
	}{
		{"x/desk-" + dk + "-y", []Ref{d}},
		{"x/DESK-" + dk, []Ref{d}},
		{"Desk_" + dk, []Ref{d}},
		{"desk." + dk, []Ref{d}},
		{"desk/" + dk, []Ref{d}},
		{"x/" + dk, nil},                       // no "desk" before it
		{"x/desk-" + strings.ToUpper(dk), nil}, // upper-case hex
		{"x/desk-" + dk + "0", nil},            // 17 digits
		{"x/mydesk-" + dk, nil},                // the part is not "desk"
		{"x/desk-" + dk + "-eng-42", []Ref{d, {CustomID: "eng-42", Candidate: true}}},
		// digits only: a desk task, and neither a gid nor the custom ID "desk-…"
		{"x/desk-1234567890123456", []Ref{{DeskID: "desk:1234567890123456"}}},
		// a desk id's part is not a custom ID's prefix either
		{"desk-abcdef0123456789-42", []Ref{{DeskID: "desk:abcdef0123456789"}}},
	} {
		if got := ParseBranch(tc.branch); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("ParseBranch(%q) = %+v, want %+v", tc.branch, got, tc.want)
		}
	}
}

// The text and the branch name give the desk task once; a commit message never gives one.
func TestParsePullDesk(t *testing.T) {
	got := ParsePull("desk:"+dk, "", "feat/desk-"+dk)
	if want := []Ref{{DeskID: "desk:" + dk}}; !reflect.DeepEqual(got, want) {
		t.Errorf("ParsePull = %+v, want %+v", got, want)
	}
	if got := Parse("fixes desk:" + dk + " desk-" + dk); len(got) != 0 {
		t.Errorf("Parse read a desk task: %+v", got)
	}
}

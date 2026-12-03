package outbox

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/gid"
)

func githubOp(p GitHubSetField) Op {
	op := Op{Kind: KindGitHubSetField, TaskGID: "gh:PVTI_1", Place: PlaceGitHub, Base: map[string]any{"value": nil}}
	if err := SetPayload(&op, p); err != nil {
		panic(err)
	}
	return op
}

func okField() GitHubSetField {
	return GitHubSetField{Project: "gh:PVT_1", Field: "PVTSSF_1", FieldName: "Status", Type: FieldSingleSelect, Value: "opt1"}
}

func TestGitHubKindIsGitHubs(t *testing.T) {
	if PlaceOfKind(KindGitHubSetField) != gid.PlaceGitHub || PlaceOfKind(KindUpdateTask) != gid.PlaceAsana {
		t.Fatal("places of the kinds")
	}
	if PlaceOfKind("from_the_future") != gid.PlaceUnknown {
		t.Error("an unknown kind has no place")
	}
	for _, k := range KindsOf(gid.PlaceAsana) {
		if k == KindGitHubSetField {
			t.Error("GitHub's kind among Asana's")
		}
	}
	if ks := KindsOf(gid.PlaceGitHub); len(ks) != 4 || ks[3] != KindGitHubSetField {
		t.Errorf("GitHub's kinds %v", ks)
	}
	if len(KindsOf(gid.PlaceAsana))+len(KindsOf(gid.PlaceGitHub)) != len(AllKinds()) {
		t.Error("every kind is Asana's or GitHub's")
	}
	if ok, _ := SafeToResend(githubOp(okField()), nil); !ok {
		t.Error("setting a field twice is setting it once")
	}
}

func TestCheckPlace(t *testing.T) {
	op := githubOp(okField())
	if err := CheckPlace(op); err != nil {
		t.Fatal(err)
	}
	op.Place = ""
	if err := CheckPlace(op); !errors.Is(err, ErrNotGitHubInOutbox) {
		t.Errorf("GitHub's kind in Asana's queue: %v", err)
	}
	if err := CheckPlace(Op{Kind: KindUpdateTask, TaskGID: "1", Place: PlaceGitHub}); !errors.Is(err, ErrNotGitHubInOutbox) {
		t.Errorf("Asana's kind in GitHub's queue: %v", err)
	}
	if err := CheckPlace(Op{Kind: KindUpdateTask, TaskGID: "1"}); err != nil {
		t.Error(err)
	}
}

func TestCheckGitHubOnly(t *testing.T) {
	if err := CheckGitHubOnly(githubOp(okField())); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Op){
		"asana's place":     func(op *Op) { op.Place = "" },
		"an asana task":     func(op *Op) { op.TaskGID = "1234" },
		"a desk task":       func(op *Op) { op.TaskGID = "desk:abc" },
		"a placeholder":     func(op *Op) { op.TaskGID = "gh:new:abc" },
		"a project":         func(op *Op) { op.Payload["project"] = "1234" },
		"a field with ':'":  func(op *Op) { op.Payload["field"] = "a:b" },
		"an empty field":    func(op *Op) { op.Payload["field"] = "" },
		"an option":         func(op *Op) { op.Payload["value"] = "opt 1" },
		"a type":            func(op *Op) { op.Payload["type"] = "user" },
		"a number as text":  func(op *Op) { op.Payload["type"] = FieldNumber },
		"a bad base":        func(op *Op) { op.Base["value"] = "x y" },
		"an asana kind":     func(op *Op) { op.Kind = KindUpdateTask },
		"a kind from later": func(op *Op) { op.Kind = "github.from_the_future" },
	} {
		op := githubOp(okField())
		change(&op)
		if err := CheckGitHubOnly(op); !errors.Is(err, ErrNotGitHubInOutbox) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCheckGitHubValue(t *testing.T) {
	good := []struct {
		typ string
		v   any
	}{
		{FieldSingleSelect, "47fc9ee4"}, {FieldIteration, "cfc16e4d"}, {FieldDate, "2026-12-10"},
		{FieldNumber, 3.5}, {FieldNumber, -1.0}, {FieldText, "設計のあとで分ける"}, {FieldText, ""},
		{FieldText, strings.Repeat("a", MaxGitHubText)}, {FieldDate, nil}, {FieldText, nil},
	}
	for _, g := range good {
		if err := CheckGitHubValue(g.typ, g.v); err != nil {
			t.Errorf("%s %v: %v", g.typ, g.v, err)
		}
	}
	bad := []struct {
		typ string
		v   any
	}{
		{FieldDate, "2026-13-01"}, {FieldDate, "2026-1-1"}, {FieldDate, "+7d"}, {FieldNumber, math.NaN()},
		{FieldNumber, math.Inf(1)}, {FieldNumber, "3"}, {FieldText, "a\nb"}, {FieldText, "a\x1b[31mb"},
		{FieldText, "a b"}, {FieldText, strings.Repeat("a", MaxGitHubText+1)}, {FieldText, "\xff"},
		{FieldSingleSelect, ""}, {FieldSingleSelect, strings.Repeat("a", 101)}, {"user", "x"}, {"user", nil},
		{FieldText, 3.0},
	}
	for _, b := range bad {
		if err := CheckGitHubValue(b.typ, b.v); err == nil {
			t.Errorf("%s %q taken", b.typ, b.v)
		}
	}
}

func TestSameGitHubValue(t *testing.T) {
	for _, c := range []struct {
		a, b any
		same bool
	}{
		{nil, nil, true}, {"a", "a", true}, {3.0, 3.0, true}, {"a", nil, false}, {nil, "", false},
		{3.0, "3", false}, {"a", "b", false},
	} {
		if SameGitHubValue(c.a, c.b) != c.same {
			t.Errorf("%v %v", c.a, c.b)
		}
	}
}

func TestSentTo(t *testing.T) {
	for place, want := range map[string]gid.Place{"": gid.PlaceAsana, "github": gid.PlaceGitHub, "linear": gid.PlaceUnknown} {
		if got := (Op{Place: place}).SentTo(); got != want {
			t.Errorf("%q: %v", place, got)
		}
	}
}

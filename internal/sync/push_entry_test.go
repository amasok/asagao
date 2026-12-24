package sync

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// Every answer of reconcile (an error or not, with each match) has one meaning, and only
// "not there" without an error sends the entry again (Issue #387).
func TestLookOf(t *testing.T) {
	status := func(n int) error { return fmt.Errorf("wrapped: %w", &model.Error{Status: n}) }
	matches := []match{notFound, matched, ambiguous, tooEarly, match(99)}
	same := func(k lookKind) []lookKind { return []lookKind{k, k, k, k, k} }
	for _, tc := range []struct {
		name string
		err  error
		want []lookKind // for each of matches
	}{
		{"no error", nil, []lookKind{lookMissing, lookFound, lookAmbiguous, lookTooEarly, lookAmbiguous}},
		{"no start date", &startOnIgnored{start: "2026-12-30"}, []lookKind{lookUnknown, lookFoundPart, lookUnknown, lookUnknown, lookUnknown}},
		{"404", status(404), same(lookGone)},
		{"401", status(401), same(lookLoggedOut)},
		{"400", status(400), same(lookRefused)},
		{"402", status(402), same(lookRefused)},
		{"403", status(403), same(lookRefused)},
		{"429", status(429), same(lookUnknown)},
		{"500", status(500), same(lookUnknown)},
		{"cancelled", context.Canceled, same(lookUnknown)},
		{"the store", errors.New("disk full"), same(lookUnknown)},
	} {
		for i, m := range matches {
			got := lookOf(followUp, m, tc.err)
			if got.kind != tc.want[i] || got.out != followUp || got.err != tc.err {
				t.Errorf("%s, match %d: %+v, want kind %d", tc.name, m, got, tc.want[i])
			}
		}
	}
	if (lookResult{}).kind != lookAmbiguous {
		t.Error("the zero lookResult is not the one left to the user")
	}
}

// Every type of the package that takes a part out of an entry (…Withdrawn, by its name, and
// fieldBeforeChanged) is a withdrawal: one that is not would be recorded as another error,
// and an approval's entry would not hold its approval.
func TestWithdrawals(t *testing.T) {
	withdrawals := map[string]withdrawal{
		"customTypeWithdrawn": &customTypeWithdrawn{reason: "why"},
		"fieldsWithdrawn":     &fieldsWithdrawn{reason: "why", answer: "why"},
		"milestoneWithdrawn":  &milestoneWithdrawn{reason: "why"},
		"startOnWithdrawn":    &startOnWithdrawn{reason: "why"},
		"fieldBeforeChanged":  &fieldBeforeChanged{d: readmodel.Discard{Reason: "why"}},
	}
	names := map[string]bool{"fieldBeforeChanged": true}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if s, ok := n.(*ast.TypeSpec); ok && strings.HasSuffix(s.Name.Name, "Withdrawn") {
				names[s.Name.Name] = true
			}
			return true
		})
	}
	for name := range names {
		if withdrawals[name] == nil {
			t.Errorf("%s is not among the withdrawals of this test: it has to be one", name)
		}
	}
	for name, w := range withdrawals {
		if !names[name] {
			t.Errorf("no type %s", name)
		}
		if !strings.Contains(w.approvalReason(), "why") || !holdsApproval(fmt.Errorf("wrapped: %w", w)) {
			t.Errorf("%s: %q does not hold an approval", name, w.approvalReason())
		}
	}
	for _, err := range []error{nil, &startOnIgnored{}, fieldWaits{}, &model.Error{Status: 400}} {
		if holdsApproval(err) {
			t.Errorf("%T holds an approval", err)
		}
	}
	if !holdsApproval(&approvalHeld{reason: "x"}) {
		t.Error("approvalHeld does not hold the approval")
	}
}

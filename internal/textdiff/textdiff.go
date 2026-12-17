// Package textdiff computes character (grapheme) and line differences between two texts,
// for showing what an approval would change (#290, openspec tui-charm design-diff.md).
//
// It is pure: no time, no os, no terminal. The work is bounded by the number of edits
// (Myers' D) and by a step budget, not by a clock, so the same input always gives the
// same result. The results only ever contain text that was in the input.
package textdiff

import (
	"strings"

	"github.com/clipperhouse/uax29/v2/graphemes"
)

// Op is the kind of a piece of a difference.
type Op int

const (
	Equal Op = iota
	Delete
	Insert
)

// Span is a run of graphemes with the same Op.
type Span struct {
	Op   Op
	Text string
}

// Line is one line of a line difference.
type Line struct {
	Op   Op
	Text string
	// Spans, on Delete and Insert lines, is the character difference against the paired
	// line (Equal and Delete spans on a Delete line, Equal and Insert on an Insert line).
	// nil: color the whole line.
	Spans []Span
}

// The limits (design-diff.md 4.3).
const (
	// MaxCharGraphemes is the most graphemes of each value Chars compares.
	MaxCharGraphemes = 2000
	// MaxCharEdits is the most edits (D) Chars looks for.
	MaxCharEdits = 256
	// MaxLines is the most lines of each text Lines compares.
	MaxLines = 5000
	// MaxLineBytes is the most bytes of each text Lines compares.
	MaxLineBytes = 256 << 10
	// MaxLineEdits is the most edits (D) Lines looks for.
	MaxLineEdits = 512
	// LinesCharSteps is the most steps the character differences of one Lines may take.
	LinesCharSteps = 2_000_000
	// ApprovalSteps is the most steps the character differences of one approval may take.
	ApprovalSteps = 4_000_000
)

// changedRatio: Chars gives up when the changed graphemes are more than 6/10 of all.
const (
	ratioNum = 6
	ratioDen = 10
)

// Budget counts the steps (cells Myers visits) of the character and line differences, and
// stops the character differences when the limit is spent. The line differences are
// bounded by MaxLineEdits and are not stopped, but their steps draw on the limit: what is
// left after them colors the characters, and past it the lines are colored whole.
// A nil *Budget has no limit.
type Budget struct {
	limit     int
	charSteps int
	lineSteps int
}

// NewBudget returns a budget of limit steps for the character differences.
func NewBudget(limit int) *Budget { return &Budget{limit: limit} }

// Steps is every step counted so far: of the character and of the line differences.
func (b *Budget) Steps() int {
	if b == nil {
		return 0
	}
	return b.charSteps + b.lineSteps
}

// CharSteps is the steps the character differences took.
func (b *Budget) CharSteps() int {
	if b == nil {
		return 0
	}
	return b.charSteps
}

// Left is the steps left for the character differences (the limit less every step taken,
// of the line differences too).
func (b *Budget) Left() int {
	if b == nil {
		return int(^uint(0) >> 1)
	}
	if used := b.charSteps + b.lineSteps; used < b.limit {
		return b.limit - used
	}
	return 0
}

// Chars is the difference of a and b by graphemes. ok is false when they had better not be
// compared by characters (over a limit, or mostly different): color the whole value.
func Chars(a, b string) (spans []Span, ok bool) { return CharsIn(nil, a, b) }

// CharsIn is Chars, drawing its steps from bud.
func CharsIn(bud *Budget, a, b string) (spans []Span, ok bool) {
	if a == b {
		if a == "" {
			return nil, true
		}
		return []Span{{Equal, a}}, true
	}
	ga, gb := splitGraphemes(a, MaxCharGraphemes+1), splitGraphemes(b, MaxCharGraphemes+1)
	if len(ga) > MaxCharGraphemes || len(gb) > MaxCharGraphemes {
		return nil, false
	}
	ta, tb := intern(ga, gb)
	steps := &stepper{left: bud.Left()}
	ops, found := diff(ta, tb, MaxCharEdits, steps)
	if bud != nil {
		bud.charSteps += steps.used
	}
	if !found {
		return nil, false
	}
	runs := cleanup(group(ops))
	changed := 0
	for _, r := range runs {
		if r.op != Equal {
			changed += r.len()
		}
	}
	if changed*ratioDen > (len(ga)+len(gb))*ratioNum {
		return nil, false
	}
	return toSpans(runs, ga, gb), true
}

// Lines is the difference of a and b by lines (split on "\n"). In each run of changes the
// deleted lines come first. ok is false when it went over a limit: then every line of a is
// a Delete and every line of b an Insert (nothing is left out).
func Lines(a, b string) (lines []Line, ok bool) { return LinesIn(nil, a, b) }

// LinesIn is Lines, drawing the steps of its character differences from bud (and at most
// LinesCharSteps of them).
func LinesIn(bud *Budget, a, b string) (lines []Line, ok bool) {
	la, lb := splitLines(a), splitLines(b)
	if len(a) > MaxLineBytes || len(b) > MaxLineBytes || len(la) > MaxLines || len(lb) > MaxLines {
		return wholeLines(la, lb), false
	}
	ta, tb := intern(la, lb)
	steps := &stepper{left: int(^uint(0) >> 1)}
	ops, found := diff(ta, tb, MaxLineEdits, steps)
	if bud != nil {
		bud.lineSteps += steps.used
	}
	if !found {
		return wholeLines(la, lb), false
	}
	sub := NewBudget(min(LinesCharSteps, bud.Left()))
	for _, r := range group(ops) {
		switch r.op {
		case Equal:
			for _, i := range r.a {
				lines = append(lines, Line{Op: Equal, Text: la[i]})
			}
		case Delete:
			for _, i := range r.a {
				lines = append(lines, Line{Op: Delete, Text: la[i]})
			}
		case Insert:
			// The deletes just before are this run's pair (group puts deletes first).
			start := len(lines)
			for _, i := range r.b {
				lines = append(lines, Line{Op: Insert, Text: lb[i]})
			}
			pairLines(sub, lines, start)
		}
	}
	if bud != nil {
		bud.charSteps += sub.charSteps
	}
	return lines, true
}

// pairLines pairs the Delete lines just before lines[start:] with its Insert lines, in
// order, and gives each pair its character difference when Chars allows.
func pairLines(bud *Budget, lines []Line, start int) {
	del := start
	for del > 0 && lines[del-1].Op == Delete {
		del--
	}
	n := min(start-del, len(lines)-start)
	for i := 0; i < n; i++ {
		d, in := &lines[del+i], &lines[start+i]
		if bud.Left() == 0 {
			return
		}
		spans, ok := CharsIn(bud, d.Text, in.Text)
		if !ok {
			continue
		}
		for _, s := range spans {
			if s.Op != Insert {
				d.Spans = append(d.Spans, s)
			}
			if s.Op != Delete {
				in.Spans = append(in.Spans, s)
			}
		}
	}
}

// Count is the number of deleted and inserted lines.
func Count(lines []Line) (deleted, inserted int) {
	for _, l := range lines {
		switch l.Op {
		case Delete:
			deleted++
		case Insert:
			inserted++
		}
	}
	return deleted, inserted
}

func wholeLines(la, lb []string) []Line {
	out := make([]Line, 0, len(la)+len(lb))
	for _, l := range la {
		out = append(out, Line{Op: Delete, Text: l})
	}
	for _, l := range lb {
		out = append(out, Line{Op: Insert, Text: l})
	}
	return out
}

// Graphemes is s split into graphemes (for drawing a difference: lines are wrapped
// between graphemes, never inside one).
func Graphemes(s string) []string { return splitGraphemes(s, len(s)+1) }

// EachGrapheme calls f with each grapheme of s in order, until f returns false (so a
// huge text need not be split whole to draw its beginning).
func EachGrapheme(s string, f func(g string) bool) {
	it := graphemes.FromString(s)
	for it.Next() {
		if !f(it.Value()) {
			return
		}
	}
}

// splitGraphemes splits s into graphemes, stopping after max of them.
func splitGraphemes(s string, max int) []string {
	var out []string
	it := graphemes.FromString(s)
	for it.Next() {
		out = append(out, it.Value())
		if len(out) >= max {
			break
		}
	}
	return out
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// intern numbers the pieces of a and b so that equal pieces get the same number.
func intern(a, b []string) (ta, tb []int) {
	ids := make(map[string]int, len(a)+len(b))
	num := func(xs []string) []int {
		out := make([]int, len(xs))
		for i, x := range xs {
			id, ok := ids[x]
			if !ok {
				id = len(ids)
				ids[x] = id
			}
			out[i] = id
		}
		return out
	}
	return num(a), num(b)
}

func toSpans(runs []run, ga, gb []string) []Span {
	spans := make([]Span, 0, len(runs))
	for _, r := range runs {
		var sb strings.Builder
		src, idx := ga, r.a
		if r.op == Insert {
			src, idx = gb, r.b
		}
		for _, i := range idx {
			sb.WriteString(src[i])
		}
		spans = append(spans, Span{Op: r.op, Text: sb.String()})
	}
	return spans
}

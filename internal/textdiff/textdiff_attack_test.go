package textdiff

import (
	"math/rand"
	"strings"
	"testing"
)

func graphemeCount(s string) int { return len(Graphemes(s)) }

// A value of exactly MaxCharGraphemes is compared; one more is not.
func TestAttackCharsGraphemeBoundary(t *testing.T) {
	a := strings.Repeat("a", MaxCharGraphemes)
	b := a[:MaxCharGraphemes-1] + "b"
	if _, ok := Chars(a, b); !ok {
		t.Error("2000 graphemes: ok = false")
	}
	if _, ok := Chars(a+"a", b); ok {
		t.Error("2001 graphemes (a): ok = true")
	}
	if _, ok := Chars(a, b+"a"); ok {
		t.Error("2001 graphemes (b): ok = true")
	}
	// combining marks count as one grapheme: 2000 of "e + acute" is still within the limit.
	e := strings.Repeat("é", MaxCharGraphemes)
	if _, ok := Chars(e, e[:len(e)-3]+"x"); !ok {
		t.Error("2000 combined graphemes: ok = false")
	}
}

// Exactly MaxCharEdits edits is found, one more is not.
func TestAttackCharsEditBoundary(t *testing.T) {
	long := strings.Repeat("abcdefghij", 100) // lots of equal text so the ratio holds
	mk := func(n int) string {
		r := []byte(long)
		for i := 0; i < n; i++ {
			r[i*3] = 'Z'
		}
		return string(r)
	}
	// n substitutions = 2n edits.
	if _, ok := Chars(long, mk(MaxCharEdits/2)); !ok {
		t.Error("D = 256: ok = false")
	}
	if _, ok := Chars(long, mk(MaxCharEdits/2+1)); ok {
		t.Error("D = 258: ok = true")
	}
}

// Never split a grapheme, including ZWJ, flags, Hangul, CRLF.
func TestAttackGraphemesNotSplit(t *testing.T) {
	pieces := []string{"👨‍👩‍👧", "🇯🇵", "🇺🇸", "é", "\r\n", "각", "각", "a", "👍🏽", "‮", "‍"}
	r := rand.New(rand.NewSource(7))
	gen := func() string {
		var sb strings.Builder
		for n := r.Intn(12); n > 0; n-- {
			sb.WriteString(pieces[r.Intn(len(pieces))])
		}
		return sb.String()
	}
	for i := 0; i < 3000; i++ {
		a, b := gen(), gen()
		spans, ok := Chars(a, b)
		if !ok {
			continue
		}
		if join(spans, Delete) != a || join(spans, Insert) != b {
			t.Fatalf("rebuild failed for %q %q", a, b)
		}
		// every span, taken from the start of its side, must be a whole number of graphemes:
		// grapheme count of each side == sum of span grapheme counts.
		for _, side := range []struct {
			keep Op
			src  string
		}{{Delete, a}, {Insert, b}} {
			sum := 0
			for _, s := range spans {
				if s.Op == Equal || s.Op == side.keep {
					sum += graphemeCount(s.Text)
				}
			}
			if sum != graphemeCount(side.src) {
				t.Fatalf("grapheme split: %q -> %q spans %v", a, b, spans)
			}
		}
	}
}

// Equal+Delete = a, Equal+Insert = b for Chars and Lines on random input; Lines with a
// budget never exceeds it and never loses text.
func TestAttackPropertyLinesBudget(t *testing.T) {
	r := rand.New(rand.NewSource(99))
	alpha := []string{"a", "b", "c", "\n", "\n", "é", "あ", "🇯🇵", "[-", "-]", "{+", "+}", "→", "\x1b[31m", "‮", "\r", "\t"}
	gen := func(n int) string {
		var sb strings.Builder
		for ; n > 0; n-- {
			sb.WriteString(alpha[r.Intn(len(alpha))])
		}
		return sb.String()
	}
	for i := 0; i < 1500; i++ {
		a, b := gen(r.Intn(80)), gen(r.Intn(80))
		bud := NewBudget(r.Intn(300))
		limit := bud.Left()
		lines, _ := LinesIn(bud, a, b)
		if bud.CharSteps() > limit {
			t.Fatalf("budget %d exceeded: %d", limit, bud.CharSteps())
		}
		var la, lb []string
		for _, l := range lines {
			if l.Op != Insert {
				la = append(la, l.Text)
			}
			if l.Op != Delete {
				lb = append(lb, l.Text)
			}
		}
		wantA, wantB := a, b
		if got := strings.Join(la, "\n"); got != wantA {
			t.Fatalf("a lost: %q != %q", got, wantA)
		}
		if got := strings.Join(lb, "\n"); got != wantB {
			t.Fatalf("b lost: %q != %q", got, wantB)
		}
	}
}

// Deletes come first in every change run (Lines contract).
func TestAttackLinesDeletesBeforeInserts(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	for i := 0; i < 500; i++ {
		var x, y []string
		for n := r.Intn(10); n > 0; n-- {
			x = append(x, string(rune('a'+r.Intn(4))))
		}
		for n := r.Intn(10); n > 0; n-- {
			y = append(y, string(rune('a'+r.Intn(4))))
		}
		lines, _ := Lines(strings.Join(x, "\n"), strings.Join(y, "\n"))
		for j := 1; j < len(lines); j++ {
			if lines[j].Op == Delete && lines[j-1].Op == Insert {
				t.Fatalf("insert before delete in %v", lines)
			}
		}
	}
}

// One approval: many Lines calls on a shared budget never spend more than 4,000,000, and
// a single Lines never more than 2,000,000 characters' steps, even for adversarial input.
func TestAttackApprovalBudget(t *testing.T) {
	mkText := func(seed int64, lines, width int) string {
		r := rand.New(rand.NewSource(seed))
		out := make([]string, lines)
		for i := range out {
			b := make([]byte, width)
			for j := range b {
				b[j] = "abcd"[r.Intn(4)]
			}
			out[i] = string(b)
		}
		return strings.Join(out, "\n")
	}
	bud := NewBudget(ApprovalSteps)
	for k := 0; k < 8; k++ {
		before := bud.CharSteps()
		LinesIn(bud, mkText(int64(k), 200, 250), mkText(int64(k+100), 200, 250))
		if d := bud.CharSteps() - before; d > LinesCharSteps {
			t.Fatalf("one Lines took %d char steps", d)
		}
		if bud.CharSteps() > ApprovalSteps {
			t.Fatalf("approval budget exceeded: %d", bud.CharSteps())
		}
	}
	// Exhausted budget: nothing more is spent, and lines are still all there.
	bud = NewBudget(0)
	lines, ok := LinesIn(bud, "abc\nxyz", "abd\nxyw")
	if !ok || bud.CharSteps() != 0 {
		t.Errorf("budget 0: ok=%v steps=%d", ok, bud.CharSteps())
	}
	for _, l := range lines {
		if l.Spans != nil {
			t.Errorf("spans with budget 0: %+v", l)
		}
	}
}

// 5,001 lines in a (and in b) falls back to whole lines with nothing lost.
func TestAttackLines5001(t *testing.T) {
	a := strings.Repeat("x\n", MaxLines) + "x"
	lines, ok := Lines(a, "y")
	if ok {
		t.Fatal("ok = true for 5001 lines")
	}
	if d, i := Count(lines); d != MaxLines+1 || i != 1 {
		t.Errorf("Count = %d, %d", d, i)
	}
	lines, ok = Lines("y", a)
	if ok {
		t.Fatal("ok = true for 5001 lines (b)")
	}
	if d, i := Count(lines); d != 1 || i != MaxLines+1 {
		t.Errorf("Count = %d, %d", d, i)
	}
}

// Empty and one-sided inputs.
func TestAttackLinesEmpty(t *testing.T) {
	if lines, ok := Lines("", ""); !ok || len(lines) != 0 {
		t.Errorf("empty/empty: %v %v", lines, ok)
	}
	lines, ok := Lines("", "a")
	if !ok || len(lines) != 1 || lines[0].Op != Insert {
		t.Errorf("empty/a: %+v", lines)
	}
	lines, ok = Lines("a\n", "a")
	if !ok {
		t.Fatal("not ok")
	}
	if d, i := Count(lines); d != 1 || i != 0 {
		t.Errorf("trailing newline: %+v", lines)
	}
	if bud := (*Budget)(nil); bud.Steps() != 0 || bud.CharSteps() != 0 {
		t.Error("nil budget")
	}
}

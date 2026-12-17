package textdiff

import (
	"math/rand"
	"strings"
	"testing"
)

func join(spans []Span, keep Op) string {
	var sb strings.Builder
	for _, s := range spans {
		if s.Op == Equal || s.Op == keep {
			sb.WriteString(s.Text)
		}
	}
	return sb.String()
}

func marked(spans []Span) string {
	var sb strings.Builder
	for _, s := range spans {
		switch s.Op {
		case Equal:
			sb.WriteString(s.Text)
		case Delete:
			sb.WriteString("[-" + s.Text + "-]")
		case Insert:
			sb.WriteString("{+" + s.Text + "+}")
		}
	}
	return sb.String()
}

func TestCharsName(t *testing.T) {
	spans, ok := Chars("ボタンの文言を直す", "ログイン画面の文言を直す")
	if !ok {
		t.Fatal("ok = false")
	}
	if got, want := marked(spans), "[-ボタン-]{+ログイン画面+}の文言を直す"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	spans, ok = Chars("ボタンの文言は「送信」にする。", "ボタンの文言は「ログイン」にする。")
	if !ok {
		t.Fatal("ok = false")
	}
	if got, want := marked(spans), "ボタンの文言は「[-送信-]{+ログイン+}」にする。"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCharsGraphemes(t *testing.T) {
	cases := []struct{ a, b string }{
		{"café au lait", "cafe au lait"}, // combining accent
		{"家族👨‍👩‍👧です", "家族👨‍👩‍👦です"},        // ZWJ sequence
		{"旗🇯🇵です", "旗🇺🇸です"},                // flags
		{"全角ＡＢＣ", "全角ＡＢＤ"},
	}
	for _, c := range cases {
		spans, _ := Chars(c.a, c.b)
		for _, side := range []struct {
			text string
			skip Op
		}{{c.a, Insert}, {c.b, Delete}} {
			bounds := map[int]bool{}
			off := 0
			for _, g := range splitGraphemes(side.text, 1<<20) {
				bounds[off] = true
				off += len(g)
			}
			off = 0
			for _, s := range spans {
				if s.Op == side.skip {
					continue
				}
				if !bounds[off] {
					t.Errorf("%q→%q: span %q starts inside a grapheme", c.a, c.b, s.Text)
				}
				off += len(s.Text)
			}
		}
		if spans != nil {
			if join(spans, Delete) != c.a || join(spans, Insert) != c.b {
				t.Errorf("%q→%q: spans do not rebuild the texts: %v", c.a, c.b, spans)
			}
		}
	}
	// The whole family emoji is one grapheme: changing the last member replaces it all.
	spans, ok := Chars("x👨‍👩‍👧y", "x👨‍👩‍👦y")
	if ok {
		if got := marked(spans); got != "x[-👨‍👩‍👧-]{+👨‍👩‍👦+}y" {
			t.Errorf("got %q", got)
		}
	}
}

func TestCharsEdges(t *testing.T) {
	if s, ok := Chars("", ""); !ok || s != nil {
		t.Errorf("empty: %v %v", s, ok)
	}
	if s, ok := Chars("同じ", "同じ"); !ok || len(s) != 1 || s[0].Op != Equal {
		t.Errorf("same: %v %v", s, ok)
	}
	if _, ok := Chars("abcdef", "uvwxyz"); ok {
		t.Error("all different: ok = true")
	}
	if _, ok := Chars("", "abc"); ok {
		t.Error("from empty: ok = true")
	}
}

func TestCharsRatio(t *testing.T) {
	// a=10, b=10 graphemes: 12 changed is exactly 6/10 (ok), 14 is over.
	if _, ok := Chars("aaaaaaaaaa", "aaaabbbbbb"); !ok { // 6 del + 6 ins = 12 of 20
		t.Error("6/10: ok = false")
	}
	if _, ok := Chars("aaaaaaaaaa", "aaabbbbbbb"); ok { // 14 of 20
		t.Error("7/10: ok = true")
	}
}

func TestCharsLimits(t *testing.T) {
	base := strings.Repeat("a", MaxCharGraphemes-1)
	if _, ok := Chars(base+"b", base+"c"); !ok {
		t.Error("2000 graphemes: ok = false")
	}
	if _, ok := Chars(base+"bb", base+"cc"); ok {
		t.Error("2001 graphemes: ok = true")
	}
	// D: alternate the changes so that the head and tail do not take them off.
	mk := func(n int, c byte) (string, string) {
		var a, b strings.Builder
		for i := 0; i < n; i++ {
			a.WriteString("xxx")
			a.WriteByte('a')
			b.WriteString("xxx")
			b.WriteByte(c)
		}
		return a.String(), b.String()
	}
	a, b := mk(MaxCharEdits/2, 'b') // 128 replacements: D = 256
	if _, ok := Chars(a, b); !ok {
		t.Error("D 256: ok = false")
	}
	a, b = mk(MaxCharEdits/2+1, 'b') // D = 258
	if _, ok := Chars(a, b); ok {
		t.Error("D 258: ok = true")
	}
}

func TestLinesBasic(t *testing.T) {
	a := "ログイン画面の文言をそろえる。\nボタンの文言は「送信」にする。"
	b := "ログイン画面の文言をそろえる。\nボタンの文言は「送信」から「ログイン」に直す。\n英語の画面は「Sign in」にそろえる。"
	lines, ok := Lines(a, b)
	if !ok {
		t.Fatal("ok = false")
	}
	ops := []Op{Equal, Delete, Insert, Insert}
	if len(lines) != len(ops) {
		t.Fatalf("lines = %+v", lines)
	}
	for i, op := range ops {
		if lines[i].Op != op {
			t.Errorf("line %d op = %v, want %v", i, lines[i].Op, op)
		}
	}
	if lines[1].Spans == nil || lines[2].Spans == nil {
		t.Error("paired lines have no spans")
	}
	if join(lines[1].Spans, Delete) != lines[1].Text || join(lines[2].Spans, Insert) != lines[2].Text {
		t.Error("spans do not rebuild the lines")
	}
	if d, i := Count(lines); d != 1 || i != 2 {
		t.Errorf("Count = %d, %d", d, i)
	}
}

func TestLinesDeletesFirst(t *testing.T) {
	lines, ok := Lines("a\nx\nb", "a\ny\nz\nb")
	if !ok {
		t.Fatal("ok = false")
	}
	var got []Op
	for _, l := range lines {
		got = append(got, l.Op)
	}
	want := []Op{Equal, Delete, Insert, Insert, Equal}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestLinesLimits(t *testing.T) {
	many := func(n int, p string) string {
		var sb strings.Builder
		for i := 0; i < n; i++ {
			if i > 0 {
				sb.WriteByte('\n')
			}
			sb.WriteString(p)
		}
		return sb.String()
	}
	if _, ok := Lines(many(MaxLines, "a"), many(MaxLines, "a")+"x"); !ok {
		t.Error("5000 lines: ok = false")
	}
	a, b := many(MaxLines+1, "a"), many(MaxLines+1, "b")
	lines, ok := Lines(a, b)
	if ok {
		t.Error("5001 lines: ok = true")
	}
	if d, i := Count(lines); d != MaxLines+1 || i != MaxLines+1 {
		t.Errorf("over the limit: Count = %d, %d (lines left out)", d, i)
	}
	big := strings.Repeat("a", MaxLineBytes)
	if _, ok := Lines(big, big[1:]+"\n"); !ok {
		t.Error("256 KiB: ok = false")
	}
	if _, ok := Lines(big+"b", big); ok {
		t.Error("256 KiB + 1: ok = true")
	}
	// D: every other line changes.
	mk := func(n int) (string, string) {
		var x, y []string
		for i := 0; i < n; i++ {
			x = append(x, "same", "a")
			y = append(y, "same", "b")
		}
		return strings.Join(x, "\n"), strings.Join(y, "\n")
	}
	x, y := mk(MaxLineEdits / 2)
	if _, ok := Lines(x, y); !ok {
		t.Error("D 512: ok = false")
	}
	x, y = mk(MaxLineEdits/2 + 1)
	if _, ok := Lines(x, y); ok {
		t.Error("D 514: ok = true")
	}
}

func TestStepsWithinBudget(t *testing.T) {
	// One line of 100,000 characters.
	bud := NewBudget(ApprovalSteps)
	long := strings.Repeat("abcde", 20000)
	if _, ok := LinesIn(bud, long, long[:len(long)-1]+"x"); !ok {
		t.Error("long line: ok = false")
	}
	if bud.Steps() > ApprovalSteps {
		t.Errorf("long line: %d steps", bud.Steps())
	}
	// 5,000 lines, all different.
	var x, y []string
	for i := 0; i < MaxLines; i++ {
		x = append(x, "a"+strings.Repeat("x", i%40))
		y = append(y, "b"+strings.Repeat("y", i%40))
	}
	bud = NewBudget(ApprovalSteps)
	LinesIn(bud, strings.Join(x, "\n"), strings.Join(y, "\n"))
	if bud.Steps() > ApprovalSteps {
		t.Errorf("5000 different lines: %d steps", bud.Steps())
	}
	// Many similar pairs: the character differences stop at LinesCharSteps.
	r := rand.New(rand.NewSource(2))
	randLine := func() string {
		b := make([]byte, 1800)
		for i := range b {
			b[i] = "ab"[r.Intn(2)]
		}
		return string(b)
	}
	x, y = nil, nil
	for i := 0; i < 100; i++ {
		x = append(x, "x"+randLine())
		y = append(y, "y"+randLine())
	}
	bud = NewBudget(ApprovalSteps)
	lines, ok := LinesIn(bud, strings.Join(x, "\n"), strings.Join(y, "\n"))
	if !ok {
		t.Fatal("similar pairs: ok = false")
	}
	if bud.CharSteps() > LinesCharSteps {
		t.Errorf("char steps %d > %d", bud.CharSteps(), LinesCharSteps)
	}
	if lines[len(lines)-1].Spans != nil {
		t.Error("the last pair has spans after the budget ran out")
	}
	// The approval's budget is shared: a second Lines gets only what is left.
	before := bud.CharSteps()
	LinesIn(bud, strings.Join(x, "\n"), strings.Join(y, "\n"))
	LinesIn(bud, strings.Join(x, "\n"), strings.Join(y, "\n"))
	if bud.CharSteps() > ApprovalSteps || bud.CharSteps() < before {
		t.Errorf("approval char steps %d > %d", bud.CharSteps(), ApprovalSteps)
	}
}

// Security review of #290 (L5): the steps of the line difference draw on the budget too:
// with no more than them, the lines are colored whole; with more, by characters.
func TestBudgetCountsLineSteps(t *testing.T) {
	a, b := "a\nkeep x\nb\nc", "a\nkeep y\nb\nd"
	free := NewBudget(ApprovalSteps)
	LinesIn(free, a, b)
	lineSteps := free.Steps() - free.CharSteps()
	if lineSteps == 0 || free.CharSteps() == 0 {
		t.Fatalf("steps: line %d char %d", lineSteps, free.CharSteps())
	}
	spans := func(lines []Line) bool {
		for _, l := range lines {
			if l.Spans != nil {
				return true
			}
		}
		return false
	}
	bud := NewBudget(lineSteps)
	lines, ok := LinesIn(bud, a, b)
	if !ok || spans(lines) || bud.Left() != 0 {
		t.Errorf("budget of the line steps only: ok=%v spans=%v left=%d", ok, spans(lines), bud.Left())
	}
	bud = NewBudget(lineSteps + free.CharSteps())
	if lines, _ := LinesIn(bud, a, b); !spans(lines) {
		t.Errorf("budget enough for both: no spans")
	}
}

func TestBudgetStopsChars(t *testing.T) {
	bud := NewBudget(10)
	if _, ok := CharsIn(bud, "axbxcxdxex", "aybycydyey"); ok {
		t.Error("ok with an exhausted budget")
	}
	if bud.CharSteps() > 10 {
		t.Errorf("steps %d > 10", bud.CharSteps())
	}
	if _, ok := CharsIn(bud, "ab", "ac"); ok {
		t.Error("ok after the budget ran out")
	}
}

func TestProperty(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	alpha := []string{"a", "b", "c", "あ", "い", "é", "🇯🇵", "\n"}
	gen := func() string {
		var sb strings.Builder
		for n := r.Intn(30); n > 0; n-- {
			sb.WriteString(alpha[r.Intn(len(alpha))])
		}
		return sb.String()
	}
	for i := 0; i < 2000; i++ {
		a, b := gen(), gen()
		if spans, ok := Chars(a, b); ok {
			if join(spans, Delete) != a || join(spans, Insert) != b {
				t.Fatalf("Chars(%q, %q) = %v", a, b, spans)
			}
		}
		lines, _ := Lines(a, b)
		var la, lb []string
		for _, l := range lines {
			if l.Op != Insert {
				la = append(la, l.Text)
			}
			if l.Op != Delete {
				lb = append(lb, l.Text)
			}
			if l.Spans != nil {
				keep := Delete
				if l.Op == Insert {
					keep = Insert
				}
				if join(l.Spans, keep) != l.Text {
					t.Fatalf("line spans %v do not rebuild %q", l.Spans, l.Text)
				}
			}
		}
		if strings.Join(la, "\n") != a || strings.Join(lb, "\n") != b {
			t.Fatalf("Lines(%q, %q) = %+v", a, b, lines)
		}
	}
}

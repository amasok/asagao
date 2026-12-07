package i18n

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync"
	"testing"
	"time"
)

// verbs / ArgCount must agree with what fmt really consumes. Build formats from pieces
// and compare ArgCount with the arguments fmt asks for.
func TestArgCountAgreesWithFmt(t *testing.T) {
	flags := []string{"", "-", "+", "0", " ", "#", "-0"}
	widths := []string{"", "5", "*", "[2]*", "12"}
	precs := []string{"", ".2", ".*", ".[1]*", "."}
	idx := []string{"", "[1]", "[2]", "[3]"}
	verbsList := []string{"d", "s", "v", "q", "x", "f", "w", "t", "c"}
	for _, f := range flags {
		for _, w := range widths {
			for _, p := range precs {
				for _, ix := range idx {
					for _, v := range verbsList {
						format := "%" + f + w + p + ix + v
						checkAgainstFmt(t, format)
						checkAgainstFmt(t, "x"+format+" %s")
					}
				}
			}
		}
	}
}

func checkAgainstFmt(t *testing.T, format string) {
	t.Helper()
	n := ArgCount(format)
	args := make([]any, n)
	for i := range args {
		args[i] = 1
	}
	out := fmt.Sprintf(strings.ReplaceAll(format, "%w", "%v"), args...)
	for _, bad := range []string{"MISSING", "BADINDEX", "BADWIDTH", "BADPREC", "NOVERB"} {
		if strings.Contains(out, bad) {
			t.Errorf("ArgCount(%q) = %d but fmt wants more or sees a bad index: %q", format, n, out)
			return
		}
	}
	// Without the last argument fmt must miss one (only when the arguments are in order:
	// with an index, fmt does not report extra, but MISSING still shows for too few).
	if n > 0 && !strings.Contains(format, "[") {
		out := fmt.Sprintf(strings.ReplaceAll(format, "%w", "%v"), args[:n-1]...)
		if !strings.Contains(out, "MISSING") {
			t.Errorf("ArgCount(%q) = %d but fmt is satisfied with %d: %q", format, n, n-1, out)
		}
	}
}

func TestArgCountSpecials(t *testing.T) {
	for f, want := range map[string]int{
		"%%":          0,
		"%%%s":        1,
		"%%%%s":       0,
		"100%%":       0,
		"%-5s%5d":     2,
		"%[1]*d":      2, // width from arg 1, then d takes arg 2
		"%.*f":        2,
		"%[2]s%s":     3,
		"%[1]s%[1]s":  1,
		"%[3]d":       3,
		"%s%%%s":      2,
		"%":           0,
		"%[":          0,
		"%[]d":        1,
		"%[x]d":       1,
		"%[0]d":       1,
		"日本語 %d 件":    1,
		"%d%%の%s":     2,
		"%[1]w %[2]v": 2,
	} {
		if got := ArgCount(f); got != want {
			t.Errorf("ArgCount(%q) = %d, want %d", f, got, want)
		}
	}
}

// An argument used by different kinds in the two languages is a problem; the same kind
// in a different order is not.
func TestProblemsKindsAndIndexes(t *testing.T) {
	for _, c := range []struct {
		name string
		t    Text
		bad  bool
	}{
		{"star width both", newText("%*d", "%*d"), false},
		{"star in one", newText("%*d", "%d"), true},
		{"precision star", newText("%.*f", "%.*f"), false},
		{"flags and width ignored", newText("%-8s|", "%8s|"), false},
		{"unused arg", newText("%[2]s", "%[1]s %[2]s"), true},
		{"repeat", newText("%s %[1]s", "%s"), false},
		{"v and s same kind", newText("%v", "%s"), false},
		{"d and x differ", newText("%d", "%x"), true},
		{"q is string kind", newText("%q", "%s"), false},
		{"f and g same kind", newText("%.1f", "%g"), false},
		{"broken ja", newText("%[2", "%[2"), false},
		{"percent literal both", newText("100%%", "100%%"), false},
		{"percent literal one", newText("100%%", "100"), false},
	} {
		got := problems([]Text{c.t}, nil)
		if (len(got) > 0) != c.bad {
			t.Errorf("%s: problems = %q, bad=%v", c.name, got, c.bad)
		}
	}
}

func TestErrorfWrapPositions(t *testing.T) {
	a, b := errors.New("a"), errors.New("b")
	t.Run("%[n]w picks the right arg", func(t *testing.T) {
		err := Errorf(newText("%[2]s / %[1]w", "%[1]w / %[2]s"), a, "txt")
		if !errors.Is(err, a) {
			t.Error("Is a failed")
		}
		if got := Message(En, err); got != "a / txt" {
			t.Errorf("En = %q", got)
		}
		if got := Message(Ja, err); got != "txt / a" {
			t.Errorf("Ja = %q", got)
		}
	})
	t.Run("%[2]w with other error first", func(t *testing.T) {
		err := Errorf(newText("%[2]w <- %[1]v", "%[2]w <- %[1]v"), a, b)
		if errors.Is(err, a) || !errors.Is(err, b) {
			t.Error("only b is wrapped")
		}
		if errors.Unwrap(err) != b {
			t.Error("Unwrap should be b")
		}
	})
	t.Run("same arg twice with %w", func(t *testing.T) {
		err := Errorf(newText("%[1]w %[1]w", "%[1]w %[1]w"), a)
		if !errors.Is(err, a) {
			t.Error("Is a failed")
		}
		if got := Message(En, err); got != "a a" {
			t.Errorf("En = %q", got)
		}
	})
	t.Run("three wraps with a plain arg between", func(t *testing.T) {
		err := Errorf(newText("%w %s %w %w", "%w %s %w %w"), a, "x", b, fs.ErrNotExist)
		for _, e := range []error{a, b, fs.ErrNotExist} {
			if !errors.Is(err, e) {
				t.Errorf("Is %v failed", e)
			}
		}
		if got := Message(En, err); got != "a x b file does not exist" {
			t.Errorf("En = %q", got)
		}
	})
	t.Run("%w with nil error", func(t *testing.T) {
		err := Errorf(newText("失敗: %w", "failed: %w"), nil)
		if errors.Unwrap(err) != nil {
			t.Error("Unwrap should be nil")
		}
		_ = err.Error() // must not panic
	})
	t.Run("%w given a non-error", func(t *testing.T) {
		err := Errorf(newText("失敗: %w", "failed: %w"), "str")
		if errors.Unwrap(err) != nil {
			t.Error("Unwrap should be nil")
		}
		_ = Message(En, err)
	})
	t.Run("too few args does not panic", func(t *testing.T) {
		err := Errorf(newText("%w と %w", "%w and %w"), a)
		_ = Message(En, err)
		_ = err.Error()
		if !errors.Is(err, a) {
			t.Error("Is a failed")
		}
	})
	t.Run("only the Japanese text decides what is wrapped", func(t *testing.T) {
		// problems() rejects this pair, but Errorf must not crash on it.
		err := Errorf(newText("失敗: %w", "failed: %v"), a)
		if !errors.Is(err, a) {
			t.Error("Is a failed")
		}
		if got := Message(En, err); got != "failed: a" {
			t.Errorf("En = %q", got)
		}
	})
	t.Run("percent w with width and flags", func(t *testing.T) {
		err := Errorf(newText("[%-6w]", "[%-6w]"), a)
		if got := Message(En, err); got != "[a     ]" {
			t.Errorf("En = %q", got)
		}
		if !errors.Is(err, a) {
			t.Error("Is a failed")
		}
	})
	t.Run("literal percent before w", func(t *testing.T) {
		err := Errorf(newText("100%%w %w", "100%%w %w"), a)
		if got := Message(En, err); got != "100%w a" {
			t.Errorf("En = %q", got)
		}
	})
}

func TestMultiErrorIsAndAs(t *testing.T) {
	pe := &pathErr{"/p"}
	err := Errorf(newText("%w と %w", "%w and %w"), errInner, pe)
	var got *pathErr
	if !errors.As(err, &got) || got != pe {
		t.Error("As failed through the multi error")
	}
	l, ok := err.(Localizer)
	if !ok {
		t.Fatal("multi error is not a Localizer")
	}
	if l.Localize(En) != "inner and bad path /p" {
		t.Errorf("Localize(En) = %q", l.Localize(En))
	}
	// wrapped by a standard error, still found
	outer := fmt.Errorf("x: %w", err)
	if !errors.Is(outer, errInner) {
		t.Error("Is through fmt.Errorf failed")
	}
}

// A nested pair in a multi error is written in the language asked for.
func TestNestedLocalizeInMultiError(t *testing.T) {
	in1 := Errorf(newText("甲", "first"))
	in2 := Errorf(newText("乙 %s", "second %s"), "z")
	err := Errorf(newText("%w と %w", "%w and %w"), in1, in2)
	if got := Message(En, err); got != "first and second z" {
		t.Errorf("En = %q", got)
	}
	if got := Message(Ja, err); got != "甲 と 乙 z" {
		t.Errorf("Ja = %q", got)
	}
}

// An error argument that is not wrapped (%v) is still written in the language.
func TestLocalizeTranslatesErrorArgs(t *testing.T) {
	in := Errorf(newText("内側", "inner pair"))
	err := Errorf(newText("外側 (%v)", "outer (%v)"), in)
	if got := Message(En, err); got != "outer (inner pair)" {
		t.Errorf("En = %q", got)
	}
	if errors.Is(err, in) {
		t.Error("a v verb must not wrap")
	}
	// %q of an error is quoted
	err = Errorf(newText("外側 %q", "outer %q"), in)
	if got := Message(En, err); got != `outer "inner pair"` {
		t.Errorf("En = %q", got)
	}
	// error argument used with a non-string verb does not panic
	_ = Message(En, Errorf(newText("%d", "%d"), in))
}

// fmt prints <nil> for a nil pointer whose Error method panics; Message should too.
type nilPtrErr struct{ s string }

func (e *nilPtrErr) Error() string { return e.s }

func TestLocalizeTypedNilErrorArg(t *testing.T) {
	var np *nilPtrErr
	err := Errorf(newText("失敗: %v", "failed: %v"), np)
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("Localize panicked on a typed nil error argument: %v", r)
		}
	}()
	got := Message(En, err)
	want := fmt.Sprintf("failed: %v", np)
	if got != want {
		t.Errorf("En = %q, want %q (what fmt prints)", got, want)
	}
}

type panicErr struct{}

func (panicErr) Error() string { panic("boom") }

func TestMessageOfTypedNilError(t *testing.T) {
	var np *nilPtrErr
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("Message panicked on a typed nil error: %v", r)
		}
	}()
	_ = Message(En, error(np))
}

func TestHasJapaneseRanges(t *testing.T) {
	yes := []string{
		"ぁ", "ゟ", "ァ", "ヿ", "一", "龥", "々", "〆", "、", "。", "〒", "〜", "・", "ー", "ヽ",
		"！", "～", "ｱ", "ﾟ", "￥", "𠮷", "㐀", "豈",
	}
	for _, s := range yes {
		if !HasJapanese(s) {
			t.Errorf("HasJapanese(%q) = false, want true (U+%04X)", s, []rune(s)[0])
		}
	}
	no := []string{
		"", "abc", "…", "→", "✓", "—", "–", "é", "ñ", "€", "©", "�", "😀", "1,2.3", "한", "Ω", "·", "•",
		"‘’", "“”", " ",
	}
	for _, s := range no {
		if HasJapanese(s) {
			t.Errorf("HasJapanese(%q) = true, want false (U+%04X)", s, []rune(s + "?")[0])
		}
	}
	// invalid UTF-8 must not panic or count
	if HasJapanese("\xff\xfe") {
		t.Error("invalid UTF-8 counted as Japanese")
	}
	if !HasJapanese("abc\xffあ") {
		t.Error("あ after invalid byte not found")
	}
}

func TestWeekdayBounds(t *testing.T) {
	for _, d := range []int{-1, 7, 100, -100} {
		for _, l := range []Lang{Ja, En} {
			if got := Weekday(l, time.Weekday(d)); got != "" {
				t.Errorf("Weekday(%v, %d) = %q, want empty", l, d, got)
			}
		}
	}
}

func TestLangString(t *testing.T) {
	if Ja.String() != "ja" || En.String() != "en" || Lang(7).String() != "ja" {
		t.Error("Lang.String")
	}
}

func TestNBoundaries(t *testing.T) {
	x := newTextN("%d 件", "%d task", "%d tasks")
	for n, want := range map[int]string{0: "0 tasks", 1: "1 task", 2: "2 tasks", -1: "-1 tasks", 11: "11 tasks"} {
		if got := x.N(En, n, n); got != want {
			t.Errorf("N(%d) = %q, want %q", n, got, want)
		}
	}
	if got := x.N(Ja, 1, 1); got != "1 件" {
		t.Errorf("Ja N(1) = %q", got)
	}
	// n is not the argument
	if got := x.N(En, 1, 5); got != "5 task" {
		t.Errorf("N(1, 5) = %q", got)
	}
	// non-plural text with N keeps the same English for 1
	one := newText("同期", "Sync")
	if got := one.N(En, 1); got != "Sync" {
		t.Errorf("non plural N(1) = %q", got)
	}
}

func TestDetectWeirdValues(t *testing.T) {
	for _, c := range []struct {
		env     map[string]string
		setting string
		want    Lang
	}{
		{map[string]string{"ASAGAO_LANG": "\ten\n"}, "", En},
		{map[string]string{"ASAGAO_LANG": "en_US"}, "ja", Ja}, // not "en": ignored, setting wins
		{map[string]string{"ASAGAO_LANG": ""}, "en", En},
		{map[string]string{"ASAGAO_LANG": "auto"}, "en", En}, // "auto" in env falls through
		{nil, " EN ", En},
		{nil, "Ja", Ja},
		{nil, "english", En}, // not a value: auto, no locale
		{map[string]string{"LANG": "ja_JP.UTF-8"}, "english", Ja}, // not a value: auto, the locale
	} {
		if got := Detect(env(c.env), c.setting); got != c.want {
			t.Errorf("Detect(%v, %q) = %v, want %v", c.env, c.setting, got, c.want)
		}
	}
	// A getenv that panics on unexpected keys: Detect asks only for what it needs.
	asked := map[string]bool{}
	Detect(func(k string) string { asked[k] = true; return "" }, "en")
	if len(asked) != 1 || !asked["ASAGAO_LANG"] {
		t.Errorf("Detect with a setting asked for %v, want only ASAGAO_LANG", asked)
	}
}

func TestLocaleLangMore(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want Lang
	}{
		{map[string]string{"LANG": "JA_JP.eucJP"}, Ja},
		{map[string]string{"LANG": " ja_JP "}, Ja},
		{map[string]string{"LANG": "jam_JM"}, En}, // the language is "jam", not "ja"
		{map[string]string{"LANG": "JA-jp"}, Ja},
		{map[string]string{"LANG": "japanese"}, En},
		{map[string]string{"LC_ALL": "C", "LC_MESSAGES": "ja_JP", "LANG": "ja_JP"}, En},
		{map[string]string{"LC_ALL": "  ", "LANG": "ja_JP"}, Ja},
		{map[string]string{"LANG": "C.UTF-8"}, En},
	} {
		if got := localeLang(env(c.env)); got != c.want {
			t.Errorf("localeLang(%v) = %v, want %v", c.env, got, c.want)
		}
	}
}

// Default is read and written from many goroutines, Errors are written while the
// language changes, and pairs are made while Problems reads the registry (go test -race).
func TestConcurrentUse(t *testing.T) {
	t.Cleanup(func() { SetDefault(Ja) })
	err := Errorf(newText("失敗: %w", "failed: %w"), errInner)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(4)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				SetDefault(Lang((i + j) % 2))
			}
		}(i)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				s := err.Error()
				if s != "失敗: inner" && s != "failed: inner" {
					t.Errorf("Error() = %q", s)
					return
				}
				_ = Default()
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				_ = Problems()
			}
		}()
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				_ = New(fmt.Sprintf("甲%d-%d", i, j), "x")
			}
		}(i)
	}
	wg.Wait()
	// the registry is still sound after the concurrent writes
	if len(Problems()) != 0 {
		t.Errorf("Problems = %q", Problems())
	}
}

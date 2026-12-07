package i18n

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"
)

func TestInFAndN(t *testing.T) {
	x := newText("印 %d 件", "%d marked")
	if got := x.In(Ja); got != "印 %d 件" {
		t.Errorf("In(Ja) = %q", got)
	}
	if got := x.F(En, 3); got != "3 marked" {
		t.Errorf("F(En) = %q", got)
	}
	n := newTextN("タスク %d 件", "%d task", "%d tasks")
	for _, c := range []struct {
		l    Lang
		n    int
		want string
	}{
		{En, 1, "1 task"},
		{En, 2, "2 tasks"},
		{En, 0, "0 tasks"},
		{Ja, 1, "タスク 1 件"},
		{Ja, 2, "タスク 2 件"},
	} {
		if got := n.N(c.l, c.n, c.n); got != c.want {
			t.Errorf("N(%v, %d) = %q, want %q", c.l, c.n, got, c.want)
		}
	}
	// New used with N has one English form.
	if got := x.N(En, 1, 1); got != "1 marked" {
		t.Errorf("New.N(En, 1) = %q", got)
	}
	// Reordered arguments.
	r := newText("%[2]s の %[1]s", "%[1]s of %[2]s")
	if got := r.F(Ja, "a", "b"); got != "b の a" {
		t.Errorf("F(Ja) = %q", got)
	}
}

func TestNewRegisters(t *testing.T) {
	before := len(Problems())
	registryMu.Lock()
	n := len(registry)
	registryMu.Unlock()
	New("x", "")
	NewN("y", "", "ys")
	registryMu.Lock()
	added := registry[n:]
	registry = registry[:n] // keep the registry clean for other tests
	registryMu.Unlock()
	if len(added) != 2 || added[0].ja != "x" || !added[1].plural {
		t.Fatalf("registered %+v", added)
	}
	if got := len(Problems()); got != before {
		t.Errorf("Problems after restoring = %d, want %d", got, before)
	}
}

func TestProblems(t *testing.T) {
	cases := []struct {
		name string
		t    Text
		want string // part of the one problem; "" means no problem
	}{
		{"ok", newText("同期 %s", "Sync %s"), ""},
		{"ok reordered", newText("%[2]s の %[1]d 件", "%[1]d of %[2]s"), ""},
		{"ok %w as one argument", newText("送れません: %w", "cannot send: %w"), ""},
		{"ok %w not last", newText("%w (書き残せません: %v)", "%w (could not write it down: %v)"), ""},
		{"ok percent", newText("%d%% 済み", "%d%% done"), ""},
		{"ok plural", newTextN("%d 件", "%d task", "%d tasks"), ""},
		{"ok allowed data name", newText("作業メモ に移す", "move to 作業メモ"), ""},
		{"empty Japanese", newText("", "Sync"), "Japanese text is empty"},
		{"empty English", newText("同期", ""), "English text is empty"},
		{"empty English singular", newTextN("%d 件", "", "%d tasks"), "English text is empty"},
		{"Japanese in English", newText("同期", "Sync 今"), "has Japanese"},
		{"full-width in English", newText("同期", "Sync（now）"), "has Japanese"},
		{"different kinds", newText("%d 件", "%s items"), "arguments differ"},
		{"different counts", newText("%s と %s", "%s"), "arguments differ"},
		{"reorder mismatch", newText("%[2]d の %[1]s", "%[1]d of %[2]s"), "arguments differ"},
		{"%w against %v", newText("送れません: %w", "cannot send: %v"), "arguments differ"},
		{"plural forms differ", newTextN("%d 件", "one task", "%d tasks"), "singular"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := problems([]Text{c.t}, []string{"作業メモ"})
			if c.want == "" {
				if len(got) != 0 {
					t.Fatalf("problems = %q, want none", got)
				}
				return
			}
			if len(got) == 0 || !strings.Contains(strings.Join(got, "\n"), c.want) {
				t.Fatalf("problems = %q, want one with %q", got, c.want)
			}
			// The problem names the Japanese text so it can be found.
			if c.t.ja != "" && !strings.Contains(got[0], fmt.Sprintf("%q", c.t.ja)) {
				t.Errorf("problem %q does not show the Japanese text", got[0])
			}
		})
	}
}

func TestArgCount(t *testing.T) {
	for f, want := range map[string]int{
		"":                 0,
		"no args":          0,
		"%s":               1,
		"%d%%":             1,
		"%[2]s %[1]s":      2,
		"%[3]s":            3,
		"%*d":              2,
		"%-10s|%5.2f":      2,
		"%w (%v)":          2,
		"%s %[1]q":         1,
		"trailing %":       0,
		"%[2]s then %s":    3,
		"broken %[2":       0,
		"%+v and %#x %08b": 3,
	} {
		if got := ArgCount(f); got != want {
			t.Errorf("ArgCount(%q) = %d, want %d", f, got, want)
		}
	}
}

func TestHasJapanese(t *testing.T) {
	for _, s := range []string{"ひらがな", "カタカナ", "漢字", "ｶﾀｶﾅ", "全角Ａ", "句読点、", "「括弧」", "　"} {
		if !HasJapanese(s) {
			t.Errorf("HasJapanese(%q) = false", s)
		}
	}
	for _, s := range []string{"", "ascii", "…", "→", "✓", "✗", "⌂", "·", "—", "é", "▸"} {
		if HasJapanese(s) {
			t.Errorf("HasJapanese(%q) = true", s)
		}
	}
}

func TestWeekday(t *testing.T) {
	if got := Weekday(Ja, time.Sunday); got != "日" {
		t.Errorf("Weekday(Ja, Sunday) = %q", got)
	}
	if got := Weekday(En, time.Saturday); got != "Sat" {
		t.Errorf("Weekday(En, Saturday) = %q", got)
	}
	if got := Weekday(En, time.Weekday(9)); got != "" {
		t.Errorf("Weekday(En, 9) = %q", got)
	}
}

func TestDefault(t *testing.T) {
	if Default() != Ja {
		t.Fatalf("Default() at start = %v, want ja", Default())
	}
	SetDefault(En)
	t.Cleanup(func() { SetDefault(Ja) })
	if Default() != En {
		t.Fatalf("Default() = %v, want en", Default())
	}
}

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestDetect(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		setting string
		want    Lang
	}{
		{"ASAGAO_LANG en", map[string]string{"ASAGAO_LANG": "en"}, "", En},
		{"ASAGAO_LANG beats setting", map[string]string{"ASAGAO_LANG": "en"}, "ja", En},
		{"ASAGAO_LANG ja beats setting en", map[string]string{"ASAGAO_LANG": "ja"}, "en", Ja},
		{"ASAGAO_LANG case and spaces", map[string]string{"ASAGAO_LANG": " EN "}, "", En},
		{"unknown ASAGAO_LANG ignored", map[string]string{"ASAGAO_LANG": "fr"}, "en", En},
		{"setting en", nil, "en", En},
		{"setting ja beats LANG", map[string]string{"LANG": "en_US.UTF-8"}, "ja", Ja},
		{"setting en beats LANG ja", map[string]string{"LANG": "ja_JP.UTF-8"}, "en", En},
		{"unknown setting is auto", map[string]string{"LANG": "ja_JP.UTF-8"}, "fr", Ja},
	}
	for _, c := range cases {
		if got := Detect(env(c.env), c.setting); got != c.want {
			t.Errorf("%s: Detect = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestDetectFollowingLocale checks auto: it follows the locale (design.md
// chapter 2, stage 14), and is English when no locale is set.
func TestDetectFollowingLocale(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		setting string
		want    Lang
	}{
		{"nothing", nil, "", En},
		{"auto with LANG en", map[string]string{"LANG": "en_US.UTF-8"}, "auto", En},
		{"empty with LC_ALL C", map[string]string{"LC_ALL": "C"}, "", En},
		{"unknown setting with LANG en", map[string]string{"LANG": "en_US.UTF-8"}, "fr", En},
		{"LANG ja.UTF-8", map[string]string{"LANG": "ja.UTF-8"}, "", Ja},
		{"LANG ja_JP@x", map[string]string{"LANG": "ja_JP@x"}, "", Ja},
		{"LANG jam_JM is not Japanese", map[string]string{"LANG": "jam_JM"}, "", En},
		{"LANG ja_JP.UTF-8", map[string]string{"LANG": "ja_JP.UTF-8"}, "", Ja},
		{"LANG ja-JP", map[string]string{"LANG": "ja-JP"}, "auto", Ja},
		{"LANG ja", map[string]string{"LANG": "ja"}, "", Ja},
		{"LANG en_US", map[string]string{"LANG": "en_US.UTF-8"}, "", En},
		{"LANG C", map[string]string{"LANG": "C"}, "", En},
		{"LANG POSIX", map[string]string{"LANG": "POSIX"}, "", En},
		{"unknown LANG", map[string]string{"LANG": "xx"}, "", En},
		{"LC_ALL beats LANG", map[string]string{"LC_ALL": "en_US.UTF-8", "LANG": "ja_JP.UTF-8"}, "", En},
		{"LC_ALL ja beats LC_MESSAGES", map[string]string{"LC_ALL": "ja_JP.UTF-8", "LC_MESSAGES": "C"}, "", Ja},
		{"LC_MESSAGES beats LANG", map[string]string{"LC_MESSAGES": "ja_JP.UTF-8", "LANG": "C"}, "", Ja},
		{"empty LC_ALL skipped", map[string]string{"LC_ALL": "", "LANG": "ja_JP.UTF-8"}, "", Ja},
		{"LC_CTYPE alone is not read", map[string]string{"LC_CTYPE": "ja_JP.UTF-8"}, "", En},
		{"setting beats locale", map[string]string{"LANG": "ja_JP.UTF-8"}, "en", En},
		{"ASAGAO_LANG beats all", map[string]string{"ASAGAO_LANG": "ja", "LANG": "C"}, "en", Ja},
	}
	for _, c := range cases {
		if got := Detect(env(c.env), c.setting); got != c.want {
			t.Errorf("%s: Detect = %v, want %v", c.name, got, c.want)
		}
	}
}

var (
	errInner = errors.New("inner")
	errOther = errors.New("other")
)

type pathErr struct{ path string }

func (p *pathErr) Error() string { return "bad path " + p.path }

func TestErrorf(t *testing.T) {
	t.Run("wrap at end", func(t *testing.T) {
		err := Errorf(newText("送れません: %w", "cannot send: %w"), errInner)
		if !errors.Is(err, errInner) {
			t.Error("errors.Is failed")
		}
		if errors.Unwrap(err) != errInner {
			t.Error("Unwrap is not the %w argument")
		}
		if got := Message(En, err); got != "cannot send: inner" {
			t.Errorf("Message(En) = %q", got)
		}
		if got := Message(Ja, err); got != "送れません: inner" {
			t.Errorf("Message(Ja) = %q", got)
		}
	})
	t.Run("wrap at start with another error", func(t *testing.T) {
		err := Errorf(newText("%w (書き残せません: %v)", "%w (could not write it down: %v)"), errInner, errOther)
		if !errors.Is(err, errInner) || errors.Is(err, errOther) {
			t.Error("only the %w argument should be wrapped")
		}
		if got := Message(En, err); got != "inner (could not write it down: other)" {
			t.Errorf("Message(En) = %q", got)
		}
	})
	t.Run("wrap in the middle, reordered in English", func(t *testing.T) {
		err := Errorf(newText("%[1]s を %[2]w で送れません", "cannot send via %[2]w: %[1]s"), "task", &pathErr{"/x"})
		var pe *pathErr
		if !errors.As(err, &pe) || pe.path != "/x" {
			t.Error("errors.As failed")
		}
		if got := Message(En, err); got != "cannot send via bad path /x: task" {
			t.Errorf("Message(En) = %q", got)
		}
	})
	t.Run("two wraps", func(t *testing.T) {
		err := Errorf(newText("%w と %w", "%w and %w"), errInner, errOther)
		if !errors.Is(err, errInner) || !errors.Is(err, errOther) {
			t.Error("errors.Is should see both")
		}
		u, ok := err.(interface{ Unwrap() []error })
		if !ok || len(u.Unwrap()) != 2 {
			t.Fatal("Unwrap() []error with two errors expected")
		}
		if got := Message(En, err); got != "inner and other" {
			t.Errorf("Message(En) = %q", got)
		}
	})
	t.Run("no wrap", func(t *testing.T) {
		err := Errorf(newText("対象がありません", "no target"))
		if errors.Unwrap(err) != nil {
			t.Error("Unwrap should be nil")
		}
		// A sentinel keeps its identity.
		wrapped := fmt.Errorf("outer: %w", err)
		if !errors.Is(wrapped, err) {
			t.Error("errors.Is on a sentinel failed")
		}
	})
	t.Run("nested pairs are localized", func(t *testing.T) {
		inner := Errorf(newText("見つかりません: %s", "not found: %s"), "x")
		err := Errorf(newText("開けません: %w", "cannot open: %w"), inner)
		if got := Message(En, err); got != "cannot open: not found: x" {
			t.Errorf("Message(En) = %q", got)
		}
		if !errors.Is(err, inner) {
			t.Error("errors.Is failed")
		}
	})
	t.Run("wrapped standard error", func(t *testing.T) {
		err := Errorf(newText("読めません: %w", "cannot read: %w"), fs.ErrNotExist)
		if !errors.Is(err, fs.ErrNotExist) {
			t.Error("errors.Is(fs.ErrNotExist) failed")
		}
	})
	t.Run("Error uses Default", func(t *testing.T) {
		err := Errorf(newText("対象がありません", "no target"))
		if err.Error() != "対象がありません" {
			t.Errorf("Error() = %q", err.Error())
		}
		SetDefault(En)
		t.Cleanup(func() { SetDefault(Ja) })
		if err.Error() != "no target" {
			t.Errorf("Error() after SetDefault(En) = %q", err.Error())
		}
	})
}

func TestMessage(t *testing.T) {
	if Message(En, nil) != "" {
		t.Error("Message(nil) should be empty")
	}
	// The outermost error decides: a plain fmt.Errorf is not dug into.
	inner := Errorf(newText("見つかりません", "not found"))
	outer := fmt.Errorf("outer: %w", inner)
	if got := Message(En, outer); got != "outer: 見つかりません" {
		t.Errorf("Message(En, fmt.Errorf) = %q", got)
	}
	if got := Message(En, errInner); got != "inner" {
		t.Errorf("Message(En, plain) = %q", got)
	}
}

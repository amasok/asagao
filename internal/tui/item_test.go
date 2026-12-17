package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// renderItem keeps the number of lines and the width: the bar and the padding are inside
// w, and a line too wide is cut, not wrapped.
func TestRenderItemWidthAndLines(t *testing.T) {
	h := newHarness(t, 100, 30)
	long := strings.Repeat("長い名前", 20)
	for _, st := range []itemState{itemPlain, itemSelected, itemSelectedBlur, itemBare} {
		for _, noColor := range []bool{false, true} {
			h.m.noColor = noColor
			out := h.m.renderItem([]string{"ログイン画面", long, ""}, 30, st)
			if len(out) != 3 {
				t.Fatalf("state %d noColor %v: %d lines", st, noColor, len(out))
			}
			for i, l := range out {
				if w := ansi.StringWidth(l); w != 30 {
					t.Errorf("state %d noColor %v line %d: width %d: %q", st, noColor, i, w, ansi.Strip(l))
				}
			}
			bar := "│ "
			if st == itemSelected || st == itemSelectedBlur {
				bar = "┃ "
			}
			if s := ansi.Strip(out[0]); !strings.HasPrefix(s, bar+"ログイン画面") {
				t.Errorf("state %d noColor %v: %q", st, noColor, s)
			}
			if !strings.Contains(ansi.Strip(out[1]), "…") {
				t.Errorf("a long line is not cut: %q", ansi.Strip(out[1]))
			}
		}
	}
}

// A reset inside a line takes the item's background away: it is put back after it.
func TestRefillBackground(t *testing.T) {
	bg := lipgloss.Color("#112233")
	set := bgSGR(bg)
	for in, want := range map[string]string{
		"a\x1b[0mb":           set + "a\x1b[0m" + set + "b",
		"a\x1b[mb":            set + "a\x1b[m" + set + "b",
		"a\x1b[0;1mb":         set + "a\x1b[0;1m" + set + "b",
		"a\x1b[22;49mb":       set + "a\x1b[22;49m" + set + "b",
		"a\x1b[31mb":          set + "a\x1b[31mb",
		"a\x1b[48;5;49mb":     set + "a\x1b[48;5;49mb",     // 49 is a color here
		"a\x1b[38;2;0;49;0mb": set + "a\x1b[38;2;0;49;0mb", // and here
		"a\x1b[1;38;5;0mb":    set + "a\x1b[1;38;5;0mb",    // 0 is a color here
		"a\x1b[4:3mb":         set + "a\x1b[4:3mb",         // underline style
		"a\x1b[2Kb":           set + "a\x1b[2Kb",           // not an SGR
		"cut\x1b[3":           set + "cut\x1b[3",           // unfinished
	} {
		if got := refillBackground(in, bg); got != want {
			t.Errorf("refillBackground(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestChip(t *testing.T) {
	h := newHarness(t, 100, 30)
	if got := ansi.Strip(h.m.chip("保留", chipDanger)); got != " 保留 " {
		t.Errorf("chip = %q", got)
	}
	h.m.noColor = true
	if got := h.m.chip("保留", chipDanger); got != "[保留]" {
		t.Errorf("chip without colors = %q", got)
	}
}

package tui

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"

	"charm.land/glamour/v2"
	glamourstyles "charm.land/glamour/v2/styles"
	"github.com/charmbracelet/x/ansi"
)

// shownLines are the lines of md as the pane shows them at width, without their colors and
// the spaces they end with.
func shownLines(h *harness, md string, width int) []string {
	lines := strings.Split(ansi.Strip(h.m.markdown(md, width)), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return lines
}

// lettersOf are the characters of rendered Markdown but the spaces and the lines drawn.
func lettersOf(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || strings.ContainsRune("│─┼", r) {
			return -1
		}
		return r
	}, ansi.Strip(s))
}

var wrapTexts = map[string]string{
	"japanese":  "これは長い文で、二行目から「縦棒」が付くかを確かめます。小さい字（っ、ゃ、ー）は行の頭に来ません。",
	"mixed":     "asagao の画面で API を呼ぶと、 TUI に well-known な error が出る (なし)。v0.26.1 では直っています!",
	"emoji":     "家族👨‍👩‍👧‍👦と旗🇯🇵と👍🏽を並べて、がぎ\u3099のような結合文字も❤️も切らないことを確かめる文です",
	"url":       "詳しくは https://example.com/a/very/long/path/that/does/not/fit?query=日本語の値&x=1 を見てください。",
	"link":      "手順は[社内の長い名前の手順書](https://example.com/手順/book?a=1)に書いてあり、<https://example.com/b> も見ます。",
	"bold":      "この文は**太字の途中で折り返すことがある長い強調**と*斜体の文字*と~~取り消した文~~を含みます。",
	"code":      "設定は `[write] approval = \"required\"` と`日本語の入った長いコードの断片です`で決めます。",
	"escape":    "記号\\*は\\_そのまま\\[出て\\]、&lt;あ&gt;&amp;い も &#12354;も出ます。C:\\path\\名前",
	"english":   "a sentence of english words that is long enough to wrap, well-known and plain",
	"wide-word": "supercalifragilisticexpialidocious",
}

func wrapForms(text string) map[string]string {
	return map[string]string{
		"plain":       text,
		"quote":       "> " + text,
		"quotes":      "> " + text + "\n>\n> > " + text + "\n\nあと",
		"list":        "- " + text + "\n  - " + text + "\n    - " + text + "\n- [ ] " + text,
		"numbered":    "9. " + text + "\n10. " + text,
		"quoted list": "> - " + text + "\n>   1. " + text,
		"listed":      "- 一\n\n  > " + text,
		"heading":     "## " + text + "\n\n" + text + "\n" + text,
		"table":       "| 名前 | 説明 |\n|---|---|\n| 一 | " + strings.ReplaceAll(text, "|", "") + " |",
		"fence":       "```\n短い行\n```\n\n" + text,
	}
}

// Whatever the text and the width, no line is wider than the pane, no character is lost or
// added, every line of a quote has its bar, and a mark of a list is never alone on its line
// when Japanese follows it.
func TestMarkdownWrap(t *testing.T) {
	h := newHarness(t, 100, 30)
	alone := regexp.MustCompile(`^[│ ]*(•|\d+\.|\[ \])$`)
	for name, text := range wrapTexts {
		for form, md := range wrapForms(text) {
			want := lettersOf(byGlamour(t, md, 2000))
			for w := 20; w <= 100; w += 1 + w/40*2 { // (every width to 40, then by 3 and 5: odd and even)
				out := h.m.markdown(md, w)
				if strings.ContainsAny(out, strings.Join(append(append([]string{}, wrapMarks...), quoteMarks...), "")) {
					t.Errorf("%s/%s at %d: a mark is left: %q", name, form, w, out)
				}
				lines := shownLines(h, md, w)
				for i, l := range lines {
					if ansi.StringWidth(l) > w {
						t.Errorf("%s/%s at %d: line %d is %d wide: %q", name, form, w, i, ansi.StringWidth(l), l)
					}
					if form == "quote" && l != "" && !strings.HasPrefix(l, "│ ") {
						t.Errorf("%s/%s at %d: line %d has no bar: %q", name, form, w, i, l)
					}
					if name != "wide-word" && alone.MatchString(l) {
						t.Errorf("%s/%s at %d: a mark alone: %q", name, form, w, lines)
					}
				}
				if got := lettersOf(out); got != want && form != "table" {
					t.Errorf("%s/%s at %d: the characters changed:\n%q\n%q", name, form, w, got, want)
				}
			}
		}
	}
}

// byGlamour is md as glamour itself renders it, in the colors of the pane.
func byGlamour(t *testing.T, md string, width int) string {
	t.Helper()
	cfg, zero := glamourstyles.DarkStyleConfig, uint(0)
	cfg.Document.Margin, cfg.Document.BlockPrefix, cfg.Document.BlockSuffix = &zero, "", ""
	cfg.CodeBlock.Chroma = nil // (code in one color: markdownStyle)
	r, err := glamour.NewTermRenderer(glamour.WithStyles(cfg), glamour.WithWordWrap(width))
	if err != nil {
		t.Fatal(err)
	}
	s, err := r.Render(md)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Trim(s, "\n")
}

// English is drawn as glamour draws it, its colors too, where glamour keeps within the
// width (a quote is a cell too wide to it).
func TestMarkdownWrapEnglish(t *testing.T) {
	h := newHarness(t, 100, 30)
	h.m.dark = true
	text := "See [the guide](https://example.com/a) and **the bold words** of `some code`, which are well-known; \\*plain\\* &amp; ~~old~~ https://example.com/b."
	same := 0
	for form, md := range wrapForms(text) {
		if strings.Contains(form, "quote") || form == "listed" {
			continue
		}
		for w := 20; w <= 100; w++ {
			want := byGlamour(t, md, w)
			if slices.ContainsFunc(strings.Split(want, "\n"), func(l string) bool {
				return ansi.StringWidth(strings.TrimRight(ansi.Strip(l), " ")) > w
			}) {
				continue
			}
			same++
			if got := h.m.markdown(md, w); got != want {
				t.Errorf("%s at %d:\n%s\nwant\n%s", form, w, got, want)
			}
		}
	}
	if same < 200 {
		t.Errorf("only %d were compared", same)
	}
}

// How the lines end, at widths the whole lines showed wrong at.
func TestMarkdownWrapLines(t *testing.T) {
	h := newHarness(t, 100, 30)
	for _, c := range []struct {
		md   string
		w    int
		want string
	}{
		{"> 長い日本語の引用は、幅が奇数のときも一行目から縦棒が付きます", 31,
			"│ 長い日本語の引用は、幅が奇数|│ のときも一行目から縦棒が付き|│ ます"},
		{"- 幅が狭くても点と同じ行に出ます", 20, "• 幅が狭くても点と同|じ行に出ます"},
		{"今日は asagao の画面を長めに確かめます", 20, "今日は asagao の画面|を長めに確かめます"},
		{"あいうえおかきくけ、「こさ」", 20, "あいうえおかきくけ、|「こさ」"},
		{"あいうえおかきくけこ、さ", 20, "あいうえおかきくけ|こ、さ"},
		{"あいうえおかきくけ「こさ」", 20, "あいうえおかきくけ|「こさ」"},
		{"> > 入れ子の引用の縦棒は二本です", 21, "│ │ 入れ子の引用の縦|│ │ 棒は二本です"},
	} {
		got := strings.Trim(strings.Join(shownLines(h, c.md, c.w), "|"), "|")
		if got != c.want {
			t.Errorf("%q at %d:\n%s\nwant\n%s", c.md, c.w, got, c.want)
		}
	}
}

// The characters the marks are made of stay when the text has them, as they are or as
// entities, and the text is still drawn. (Those termsafe drops, the marks of the places to
// wrap, never come out.)
func TestMarkdownWrapKeepsItsMarks(t *testing.T) {
	h := newHarness(t, 100, 30)
	for _, c := range append(append([]string{}, ampMarks...), quoteMarks...) {
		if out := h.m.markdown("> あ"+c+"い&う", 40); !strings.Contains(out, c) || !strings.Contains(out, "い&う") || !strings.Contains(out, "│") {
			t.Errorf("%q went: %q", c, out)
		}
	}
	for _, c := range wrapMarks {
		if out := h.m.markdown("> あ"+c+"い", 40); strings.Contains(out, c) || !strings.Contains(out, "い") || !strings.Contains(out, "│") {
			t.Errorf("%q stayed: %q", c, out)
		}
	}
	if out := h.m.markdown("> あ&#x2028;い&#xf8fe;う&#xf8fa;&amp;", 40); !strings.Contains(out, "あ\ufffdい\uf8feう\uf8fa&") || strings.Contains(out, "\u2028") {
		t.Errorf("an entity went: %q", out)
	}
	all := strings.Join(wrapMarks, "あ") + strings.Join(quoteMarks, "い") + strings.Join(ampMarks, "&")
	if got := lettersOf(h.m.markdown("> 一"+all+"二", 40)); !strings.HasPrefix(got, "一") || !strings.HasSuffix(got, "二") {
		t.Errorf("with all of them: %q", got)
	}
}

// Where a link goes is not changed by the marks, and a link that is not of the web is still
// not one to click.
func TestMarkdownWrapLinks(t *testing.T) {
	h := newHarness(t, 100, 30)
	out := h.m.markdown("これは[長い名前のリンクです](https://example.com/手順の道/a)と[別の物](file:///手順/a)です", 20)
	uris := map[string]bool{}
	for _, mm := range osc8Re.FindAllStringSubmatch(out, -1) {
		if mm[1] != "" {
			uris[mm[1]] = true
		}
	}
	if len(uris) != 1 || !uris["https://example.com/手順の道/a"] {
		t.Errorf("links: %v", uris)
	}
}

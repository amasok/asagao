package richtext

import (
	"strings"
	"testing"
)

// What an agent writes in Markdown makes an HTML and a plain text that say the same: the
// Markdown shown says all of both.
func TestTwinOfWhatIsWritten(t *testing.T) {
	t.Parallel()
	for _, md := range []string{
		"",
		"リビング用",
		"## 手順\n\n1. 古い API を止める\n2. 新しい API に替える\n\n- a\n- b\n  - c\n\n**太字** と `code` と [資料](https://example.com/a?b=c&d=e)",
		"確認お願いします [@Hanako](asana:user:900012) さん\n\n> 引用\n> 2 行目\n\n```\nx := 1\n```",
		"a < b & c > d * e _ f",
	} {
		html, plain := (Converter{}).TaskNotes(md)
		if !TaskNotes.Twin(map[string]string{"900012": "Hanako"}, html, plain) {
			t.Errorf("%q: %q and %q are told apart", md, html, plain)
		}
	}
}

// An HTML that says more than its Markdown shows, or a plain text of its own, is told.
func TestTwinTellsWhatDiffers(t *testing.T) {
	t.Parallel()
	for name, c := range map[string][2]string{
		"another text":      {"<body>A</body>", "B"},
		"more in the plain": {"<body>A</body>", "A\nB"},
		"more in the html":  {"<body>A\nB</body>", "A"},
		"an attribute":      {`<body><a href="https://a.example" title="秘密">A</a></body>`, "A"},
		"a comment":         {"<body>A<!-- 秘密 --></body>", "A"},
		"an unknown tag":    {"<body><span>A</span></body>", "A"},
		"another's name":    {`<body><a data-asana-gid="1"/></body>`, "@社長"},
		"a name not known":  {`<body><a data-asana-gid="9"/></body>`, "@田中"},
		"no html":           {"", "A"},
		"too long":          {"<body>" + strings.Repeat("a", maxTwin) + "</body>", strings.Repeat("a", maxTwin)},
	} {
		if TaskNotes.Twin(map[string]string{"1": "田中"}, c[0], c[1]) {
			t.Errorf("%s: %.60q and %.60q are taken for the same", name, c[0], c[1])
		}
	}
}

// An empty code span, which Markdown cannot say, is left out (it stopped the conversion),
// and the text is not said to be all of the HTML.
func TestEmptyCodeSpan(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"<body>a<code></code>b</body>", `<body>a<code><img src="x"/></code>b</body>`} {
		if got := ToEditableMarkdown(s); got != "ab" {
			t.Errorf("%s: %q", s, got)
		}
		if Kept(s) {
			t.Errorf("%s is said to be kept", s)
		}
	}
}

// Quotes in one another make Markdown far longer than the HTML: the HTML is shown then.
func TestShownPairBoundsTheMarkdown(t *testing.T) {
	t.Parallel()
	s := "<body>" + strings.Repeat("<blockquote>", 300) + strings.Repeat("a\n", 20000) + strings.Repeat("</blockquote>", 300) + "</body>"
	if _, got := ShownPair(nil, nil, Source{}, Source{HTML: s}); got != s {
		t.Errorf("%d characters, want the HTML's %d", len(got), len(s))
	}
}

func TestShownPairNamesMentions(t *testing.T) {
	t.Parallel()
	people := map[string]string{"1": "田中", "2": "佐藤 花子", "3": "鈴木", "4": "鈴木", "5": "山", "6": "山田"}
	html := func(md string) Source { h, p := (Converter{}).Comment(md); return Source{HTML: h, Plain: p} }
	all := []string{"1", "2", "3", "4", "5", "6", "9"}
	for name, c := range map[string]struct {
		before, after Source
		listed        []string
		want          string
	}{
		"named":                  {after: html("[@x](asana:user:1) さん、[@y](asana:user:2) さん"), listed: all, want: "@田中 さん、@佐藤 花子 さん"},
		"not in the cache":       {after: html("[@田中](asana:user:9) さん"), listed: all, want: "[@9](asana:user:9) さん"},
		"two of the name":        {after: html("[@x](asana:user:3) さん"), listed: all, want: "[@3](asana:user:3) さん"},
		"another's name's start": {after: html("[@x](asana:user:5)田"), listed: all, want: "[@5](asana:user:5)田"},
		"the text goes on":       {after: html("[@x](asana:user:1)太郎 と [@y](asana:user:2)、"), listed: all, want: "@田中 (1)太郎 と @佐藤 花子、"},
		"said without mention":   {after: html("@田中 [@x](asana:user:1)"), listed: all, want: "@田中 [@1](asana:user:1)"},
		"said before":            {before: Source{Plain: "@田中 さん"}, after: html("[@x](asana:user:1) さん"), listed: all, want: "[@1](asana:user:1) さん"},
		"not listed":             {after: html("[@x](asana:user:1)"), want: "[@1](asana:user:1)"},
		"in code":                {after: html("`[@x](asana:user:1)`"), listed: all, want: "`[@x](asana:user:1)`"},
		"as Asana writes it": {after: Source{HTML: `<body><a href="https://app.asana.com/0/1" data-asana-gid="1" data-asana-type="user">@別人</a></body>`},
			listed: all, want: "@田中"},
	} {
		if _, got := ShownPair(people, c.listed, c.before, c.after); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	b, a := ShownPair(people, all, html("[@x](asana:user:1)"), html("[@x](asana:user:2)"))
	if b != "@田中" || a != "@佐藤 花子" {
		t.Errorf("before %q, after %q", b, a)
	}
}

package tui

import (
	"net/url"
	"strings"

	tea "charm.land/bubbletea/v2"
	glamouransi "charm.land/glamour/v2/ansi"
	glamourstyles "charm.land/glamour/v2/styles"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/rich"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/imageview"
	"github.com/amasok/asagao/internal/richtext"
)

// Descriptions and comments are rendered as Markdown (converted from Asana's rich text).
// Images appear where they were in the text: drawn inline with kitty Unicode placeholders
// when the terminal supports it (Deps.InlineImages), otherwise as an "[画像N]" line.

// --- markdown ---

// renderCache keeps what the detail pane rendered: Markdown by key and the inline images.
type renderCache struct {
	md           drawnCache // (markdownlimit.go)
	texts        agedCache[textKey, string]
	inline       map[string]*inlineImage // by attachment gid
	inlineDirty  bool
	loads        inlineLoads // (inline_load.go)
	nextImageID  int
	cellW, cellH int // terminal cell size in pixels (0 if unknown)
}

// textMarkdown returns Markdown for a description or comment, preferring the rich text.
func textMarkdown(htmlText, plain string) string {
	if htmlText != "" {
		return richtext.ToMarkdown(richtext.SafeHTML(htmlText))
	}
	plain = rich.ReplaceInlineAssets(plain, func(gid string) string {
		return "\n\n" + richtext.ImageToken(gid) + "\n\n"
	})
	return richtext.FromPlain(plain)
}

type mdKey struct {
	text  string
	width int
	dark  bool
	limit int // blocks (0: no limit, or a text within it)
}

// markdownStyle is how Markdown is drawn on a dark or a light terminal.
func markdownStyle(dark bool) glamouransi.StyleConfig {
	cfg := glamourstyles.DarkStyleConfig
	if !dark {
		cfg = glamourstyles.LightStyleConfig
	}
	zero := uint(0)
	cfg.Document.Margin = &zero // the pane already has padding
	cfg.Document.BlockPrefix, cfg.Document.BlockSuffix = "", ""
	// A block of code is drawn in one color: the lexers that color it, and the guess of its
	// language, have no bound on their time, and the text is somebody else's.
	cfg.CodeBlock.Chroma, cfg.CodeBlock.Theme = nil, ""
	return cfg
}

// drawMarkdown renders the first limit blocks of Markdown (0: all) to styled text that fits
// width (cached).
func (m *Model) drawMarkdown(md string, width, limit int) drawnMarkdown {
	if md == "" {
		return drawnMarkdown{}
	}
	key := mdKey{md, width, m.dark, limit}
	if d, ok := m.cache.md.get(key); ok {
		return d
	}
	cfg := markdownStyle(m.dark)
	bar := unusedIn(md, quoteMarks)
	if bar != "" {
		two := uint(2) // as wide as it is drawn ("│ "): glamour counts one cell for its own
		cfg.BlockQuote.Indent, cfg.BlockQuote.IndentToken = &two, &bar
	}
	d := drawnMarkdown{out: md}
	if s, blocks, rest, err := renderMarkdown(md, cfg, width, limit); err == nil {
		d = drawnMarkdown{keepWithin(strings.Trim(s, "\n"), width, bar), blocks, rest}
	}
	if bar != "" {
		d.out = quoteBars(d.out, bar)
	}
	d.out = onlyDrawn(d.out)
	m.cache.md.put(key, d)
	return d
}

// quoteMarks stand for the bar of a quote while Markdown is rendered (private characters
// one cell wide), so that it is told from a │ of the text: two of the first one the text
// does not have are the bar and the space after it.
var quoteMarks = []string{"\uf8fe", "\uf8fd", "\uf8fc", "\uf8fb"}

// quoteBars puts the bars of the quotes in rendered, without the line of only bars glamour
// starts a quote with when a list is the first thing in it. (Those further in stay: they
// are the quote's empty lines.)
func quoteBars(rendered, quoteMark string) string {
	if !strings.Contains(rendered, quoteMark) {
		return rendered
	}
	bars := func(line string) string {
		parts := strings.Split(line, quoteMark)
		var b strings.Builder
		for i, p := range parts {
			b.WriteString(p)
			if i < len(parts)-1 {
				b.WriteString([]string{"│", " "}[i%2])
			}
		}
		return b.String()
	}
	var out []string
	quoted := false // the line before is of the quote
	for line := range strings.SplitSeq(rendered, "\n") {
		if !strings.Contains(line, quoteMark) {
			quoted = false
		} else if text := strings.ReplaceAll(ansi.Strip(line), quoteMark, ""); !quoted && strings.TrimSpace(text) == "" {
			continue
		} else {
			quoted = true
		}
		out = append(out, bars(line))
	}
	return strings.Join(out, "\n")
}

// clickableURI reports whether a link to uri may be clicked in the terminal.
func clickableURI(uri string) bool {
	u, err := url.Parse(uri)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.Host != ""
	case "mailto":
		return true
	}
	return false
}

// withImages replaces image-token lines in rendered Markdown with the images.
func (m *Model) withImages(rendered string, width int, number map[string]int) string {
	if !strings.Contains(rendered, "⟦img:") {
		return rendered
	}
	var out []string
	for _, line := range strings.Split(rendered, "\n") {
		plain := ansi.Strip(line)
		match := richtext.ImageTokenRe.FindStringSubmatch(plain)
		if match == nil {
			out = append(out, line)
			continue
		}
		indent := len(plain) - len(strings.TrimLeft(plain, " "))
		pad := strings.Repeat(" ", indent)
		for _, l := range m.imageBlock(match[1], width-indent, number[match[1]]) {
			out = append(out, pad+l)
		}
	}
	return strings.Join(out, "\n")
}

// --- inline images ---

type inlineImage struct {
	id       int // kitty image id (1-255)
	png      []byte
	pxW, pxH int
	wantCols int // size wanted by the last render
	wantRows int
	sentCols int // size of the virtual placement sent to the terminal
	sentRows int
	loading  bool
	noRoom   bool // not kept (roomForInline): not tried again until the task is left
	err      error
}

// imageBlock returns the lines that show image gid (number n) at most width cells wide.
func (m *Model) imageBlock(gid string, width, n int) []string {
	l := m.lang
	label := m.st.tag.Render(tImgLabel.F(l, n))
	img := m.cache.inline[gid]
	if !m.deps.InlineImages || img == nil || img.png == nil {
		hint := tImgHintShow.In(l)
		switch {
		case m.deps.InlineImages && img != nil && img.loading:
			hint = tImgHintLoading.In(l)
		case m.deps.InlineImages && img != nil && img.err != nil:
			hint = tImgHintError.F(l, shortError(l, img.err, max(10, width-ansi.StringWidth(label)-20)))
		}
		return []string{ansi.Truncate(label+m.st.dim.Render(hint), max(1, width), "…")}
	}
	maxRows := min(imageview.MaxPlaceholderCells, max(4, m.listHeight()-2))
	cw, ch := m.cache.cellW, m.cache.cellH
	cols, rows := imageview.Fit(img.pxW, img.pxH, imageview.Box{Cols: min(width, imageview.MaxPlaceholderCells), Rows: maxRows, CellW: cw, CellH: ch})
	img.wantCols, img.wantRows = cols, rows
	if img.sentCols != cols || img.sentRows != rows {
		m.cache.inlineDirty = true
		return []string{label + m.st.dim.Render(tImgHintPreparing.In(l))}
	}
	return imageview.PlaceholderLines(img.id, cols, rows)
}

// shortError is err's message in l on one line, at most width cells.
func shortError(l i18n.Lang, err error, width int) string {
	msg := strings.Join(strings.Fields(errText(l, err)), " ")
	return ansi.Truncate(msg, width, "…")
}

// flushInline sends images whose placement size changed, then re-renders the detail so the
// placeholders appear. It is called after every update.
func (m *Model) flushInline() tea.Cmd {
	if !m.cache.inlineDirty {
		return nil
	}
	m.cache.inlineDirty = false
	var seq strings.Builder
	for _, img := range m.cache.inline {
		if img.png == nil || img.wantCols == 0 || (img.sentCols == img.wantCols && img.sentRows == img.wantRows) {
			continue
		}
		seq.WriteString(imageview.KittyVirtual(img.id, img.png, img.wantCols, img.wantRows))
		img.sentCols, img.sentRows = img.wantCols, img.wantRows
	}
	m.refreshDetailView()
	if seq.Len() == 0 {
		return nil
	}
	return tea.Raw(seq.String())
}

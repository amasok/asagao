package tui

import (
	"net/url"
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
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
	md           map[mdKey]string
	inline       map[string]*inlineImage // by attachment gid
	inlineDirty  bool
	loads        inlineLoads // (inline_load.go)
	nextImageID  int
	cellW, cellH int // terminal cell size in pixels (0 if unknown)
}

// textMarkdown returns Markdown for a description or comment, preferring the rich text.
func textMarkdown(htmlText, plain string) string {
	if htmlText != "" {
		return richtext.ToMarkdown(htmlText)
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
}

// markdown renders Markdown to styled text that fits width (cached).
func (m *Model) markdown(md string, width int) string {
	if md == "" {
		return ""
	}
	key := mdKey{md, width, m.dark}
	if s, ok := m.cache.md[key]; ok {
		return s
	}
	cfg := glamourstyles.DarkStyleConfig
	if !m.dark {
		cfg = glamourstyles.LightStyleConfig
	}
	zero := uint(0)
	cfg.Document.Margin = &zero // the pane already has padding
	cfg.Document.BlockPrefix, cfg.Document.BlockSuffix = "", ""
	bar := cfg.BlockQuote.IndentToken
	marked := bar != nil && strings.Contains(*bar, "│") && !strings.Contains(md, quoteMark)
	if marked {
		token := strings.ReplaceAll(*bar, "│", quoteMark)
		cfg.BlockQuote.IndentToken = &token
	}
	out := md
	if r, err := glamour.NewTermRenderer(glamour.WithStyles(cfg), glamour.WithWordWrap(width)); err == nil {
		if s, err := r.Render(md); err == nil {
			out = strings.Trim(s, "\n")
		}
	}
	if marked {
		out = quoteBars(out)
	}
	out = clickableLinksOnly(out)
	if m.cache.md == nil || len(m.cache.md) > 300 {
		m.cache.md = map[mdKey]string{}
	}
	m.cache.md[key] = out
	return out
}

// quoteMark stands for the bar of a quote while Markdown is rendered (a private character
// one cell wide), so that it is told from a │ of the text.
const quoteMark = "\uf8fe"

// quoteBars puts the bars of the quotes in rendered, without the line of only bars glamour
// starts a quote with when a list is the first thing in it. (Those further in stay: they
// are the quote's empty lines.)
func quoteBars(rendered string) string {
	if !strings.Contains(rendered, quoteMark) {
		return rendered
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
		out = append(out, strings.ReplaceAll(line, quoteMark, "│"))
	}
	return strings.Join(out, "\n")
}

// osc8Re matches the start (or end, with no URI) of an OSC 8 hyperlink as glamour writes
// it: ESC ] 8 ; params ; URI, ended by BEL or ST.
var osc8Re = regexp.MustCompile("\x1b\\]8;[^;\x07\x1b]*;([^\x07\x1b]*)(?:\x07|\x1b\\\\)")

// clickableLinksOnly drops the OSC 8 hyperlinks of rendered Markdown whose URI is not
// http, https or mailto. glamour makes every link of a description or comment clickable,
// and a link to file:, vscode:, ssh: and the like would run an application with one
// cmd+click (#113). The link's text and its URL are still shown, as plain text.
func clickableLinksOnly(s string) string {
	if !strings.Contains(s, "\x1b]8;") {
		return s
	}
	return osc8Re.ReplaceAllStringFunc(s, func(seq string) string {
		uri := osc8Re.FindStringSubmatch(seq)[1]
		if uri == "" || clickableURI(uri) {
			return seq // the end of a link, or a link that may stay
		}
		return ""
	})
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

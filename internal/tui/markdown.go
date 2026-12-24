package tui

import (
	"net/url"
	"os"
	"path/filepath"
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
	"github.com/amasok/asagao/internal/termsafe"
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
	out := md
	if r, err := glamour.NewTermRenderer(glamour.WithStyles(cfg), glamour.WithWordWrap(width)); err == nil {
		if s, err := r.Render(md); err == nil {
			out = strings.Trim(s, "\n")
		}
	}
	out = clickableLinksOnly(out)
	if m.cache.md == nil || len(m.cache.md) > 300 {
		m.cache.md = map[mdKey]string{}
	}
	m.cache.md[key] = out
	return out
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
	err      error
}

type inlineLoadedMsg struct {
	gid      string
	png      []byte
	pxW, pxH int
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
			hint = tImgHintError.F(l, shortError(img.err, max(10, width-ansi.StringWidth(label)-20)))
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

// prepareInline starts loading the images of the current task for inline display.
func (m *Model) prepareInline() tea.Cmd {
	d := m.detail.task
	if !m.deps.InlineImages || d == nil {
		return nil
	}
	syncer := m.attachments(true) // offline: cached files only
	var cmds []tea.Cmd
	for _, gid := range taskImages(d) {
		if img := m.cache.inline[gid]; img != nil && (img.loading || img.png != nil) {
			continue // loading or loaded; failed images are tried again
		}
		if m.cache.inline == nil {
			m.cache.inline = map[string]*inlineImage{}
		}
		m.cache.inline[gid] = &inlineImage{loading: true}
		gid, taskGID := gid, d.GID
		cmds = append(cmds, func() tea.Msg {
			path, err := syncer.DownloadAttachment(m.ctx, taskGID, gid)
			if err != nil {
				return inlineLoadedMsg{gid: gid, err: err}
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return inlineLoadedMsg{gid: gid, err: err}
			}
			png, w, h, err := imageview.ToPNG(data)
			if err != nil {
				err = i18n.Errorf(tImgUnreadable, filepath.Base(path), err)
			}
			return inlineLoadedMsg{gid: gid, png: png, pxW: w, pxH: h, err: err}
		})
	}
	return m.background(tea.Batch(cmds...))
}

func (m *Model) onInlineLoaded(msg inlineLoadedMsg) {
	img := m.cache.inline[msg.gid]
	if img == nil {
		img = &inlineImage{}
		m.cache.inline[msg.gid] = img
	}
	img.loading, img.err = false, msg.err
	if msg.err != nil {
		// Keep the error so the image line says why; prepareInline tries again next time.
		if d := m.detail.task; d != nil {
			for i, g := range taskImages(d) {
				if g == msg.gid {
					m.status = tImgShowFailed.F(m.lang, i+1, i18n.Message(m.lang, msg.err))
					break
				}
			}
		}
		m.refreshDetailView()
		return
	}
	m.cache.nextImageID = m.cache.nextImageID%255 + 1
	img.id, img.png, img.pxW, img.pxH = m.cache.nextImageID, msg.png, msg.pxW, msg.pxH
	m.refreshDetailView()
}

// shortError is err's message on one line, at most width cells.
func shortError(err error, width int) string {
	msg := strings.Join(strings.Fields(termsafe.String(err.Error())), " ") // (a file name in it: Issue #201)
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

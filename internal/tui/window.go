package tui

import (
	"image/color"
	"regexp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/i18n"
)

// A window is a frame drawn over the panes, which stay seen behind it (Issue #326,
// design.md 4 章): the space window (spacewindow.go), the write windows (writewindow.go).
// The panes behind take no key while one is open. On a small terminal it takes the whole
// body (windowSize).

type windowKind int

const (
	windowNone     windowKind = iota
	windowMore                // space: every other action (spacewindow.go)
	windowSet                 // s: the fields of a task (setwindow.go)
	windowMove                // m: where it goes (movewindow.go)
	windowOut                 // o: the browser, the clipboard (outwindow.go)
	windowFilter              // f: what narrows the list (filterwindow.go)
	windowShow                // v: how the list is shown (viewwindow.go)
	windowProject             // e in the sidebar: what is written of a project (overviewpane.go)
	windowActivity            // f in ローカルの動き: whose changes (activityverbs.go)
)

// window is a window of rows to choose from.
type window struct {
	kind   windowKind
	group  string // windowMore: the group opened ("": all of them)
	cursor int    // the row the cursor is on (-1: none yet)
	top    int    // the first line shown, when they do not fit
	search pickerSearch
}

// windowRow is a row of a window: its key, name and value, and what choosing it does. One
// that cannot be used here is drawn dim with why.
type windowRow struct {
	key, label, value string
	why               string // not usable: why ("": usable)
	act               func(m *Model) tea.Cmd
	tint              *lipgloss.Style // its value's color (nil: dim)
	rule              bool            // a line between groups of rows: nothing to choose
	stays             bool            // what it chooses from is read first: the window waits for it

	id    string // to find it again when the rows change (filterwindow.go)
	still bool   // a heading: the cursor does not stop on it
	open  bool   // the window stays open once it was done
	wide  bool   // drawn without the column of the keys
	// turn chooses the value beside the one now: 1 the next, -1 the one before (← →; enter
	// is the next where act is nil)
	turn func(m *Model, dir int) tea.Cmd
}

// usable reports whether choosing r does something.
func (r windowRow) usable() bool { return r.act != nil || r.turn != nil }

// windowRowLine draws row r w wide: its key and name on the left (keys in a column keyW
// wide), its value on the right.
func (m *Model) windowRowLine(r windowRow, keyW, w int, selected bool) string {
	left := ""
	if keyW > 0 && !r.wide {
		left = strings.Repeat(" ", keyW)
		if r.key != "" {
			left = m.st.keyCap.Render(r.key) + strings.Repeat(" ", max(0, keyW-ansi.StringWidth(r.key)))
		}
		left += "  "
	}
	right, label := r.value, r.label
	if r.why != "" {
		right, label = r.why, m.st.dim.Render(ansi.Strip(r.label))
	}
	room := w - ansi.StringWidth(left)
	if right != "" {
		// the name is whole and the value cut (design.md 4 章)
		right = ansi.Truncate(right, max(0, room-ansi.StringWidth(label)-2), "…")
	}
	label = ansi.Truncate(label, room, "…")
	style := m.st.dim
	if r.tint != nil && r.why == "" {
		style = *r.tint
	}
	s := left + label + strings.Repeat(" ", max(0, room-ansi.StringWidth(label)-ansi.StringWidth(right))) + style.Render(right)
	if !selected {
		return s
	}
	if m.st.windowSel == nil || m.noColor {
		return m.st.selected.Render(ansi.Strip(padRight(s, w)))
	}
	return onBackground(padRight(s, w), m.st.windowSel) // (what is in it keeps its colors, as on the boards)
}

// footRule is the thin line of the boards between a window's rows and the hint under them,
// where it takes no line from either: body and foot are how many they have of room.
func (m *Model) footRule(body, foot, room, inner int) []string {
	if foot == 0 || body+foot+1 > room {
		return nil
	}
	return []string{m.ruleLine(inner)}
}

// ruleLine is a thin line w wide.
func (m *Model) ruleLine(w int) string {
	return lipgloss.NewStyle().Foreground(m.st.line).Render(strings.Repeat("─", max(1, w)))
}

// The sizes at which a window changes how it is drawn (design.md 4.3).
const (
	windowOverWidth  = 60 // narrower: alone in the body
	windowOverHeight = 14 // a body lower than this: alone in it
	windowTop        = 2  // the row of the body a window starts on
)

// windowRect is where a window is drawn in the body.
type windowRect struct {
	x, y, w int
	maxH    int  // the most lines it can have, its frame's too
	alone   bool // it takes the whole body, w×maxH
}

// windowSize is where a window that wants to be want columns wide goes in a body bodyH
// high: one column into the list's pane, the third row from the top.
func (m *Model) windowSize(want, bodyH int) windowRect {
	if m.width < windowOverWidth || bodyH < windowOverHeight {
		return windowRect{w: m.width, maxH: bodyH, alone: true}
	}
	r := windowRect{y: windowTop, w: m.width, maxH: bodyH - windowTop}
	if !m.narrow() {
		r.w = min(want, m.width-4)
		side := sidebarWidth
		if m.sidebarAway() || m.listZoomed() {
			side = 0
		}
		r.x = max(0, min(side+1, m.width-r.w-1))
	}
	return r
}

// layWindow draws box over back, a body bodyH high, at r: alone in the body when r says so,
// moved up when it would go past the bottom.
func (m *Model) layWindow(back, box string, r windowRect, bodyH int) string {
	if r.alone {
		return box
	}
	if m.st.windowBg != nil && !m.noColor {
		lines := strings.Split(box, "\n")
		for i := range lines {
			lines[i] = onBackground(lines[i], m.st.windowBg)
		}
		box = strings.Join(lines, "\n")
	}
	h := lipgloss.Height(box)
	y := max(0, min(r.y, bodyH-h))
	return lipgloss.NewCompositor(
		lipgloss.NewLayer(withoutImages(back)),
		lipgloss.NewLayer(box).X(r.x).Y(y).Z(1),
	).Render()
}

// imageCell is a cell of an inline image (imageview.PlaceholderLines) with its marks of row
// and column.
var imageCell = regexp.MustCompile(`\x{10EEEE}\p{M}*`)

// withoutImages blanks the inline images of s: an image behind a window would show through
// what covers a part of it.
func withoutImages(s string) string { return imageCell.ReplaceAllString(s, " ") }

// box draws lines in a frame w wide and h high (h 0: as high as the lines), its title and
// what is on the right in the frame's top line, in color edge. lines are cut to fit.
func (m *Model) box(title, right string, lines []string, w, h int, edge color.Color) string {
	inner := max(1, w-4)
	if h == 0 {
		h = len(lines) + 2
	}
	line := lipgloss.NewStyle().Foreground(edge)
	b := m.st.border
	top := line.Render(b.TopLeft)
	used := 1
	if title != "" {
		title = ansi.Truncate(flat(title), max(1, w-6), "…")
		name := line
		switch edge { // (a pane's title is not in the color of its frame: titledPane)
		case m.st.line:
			name = m.st.dim
		case m.st.lineFocus:
			name = m.st.paneTitle
		}
		top += " " + name.Bold(true).Render(title) + " "
		used += ansi.StringWidth(title) + 2
	}
	right = flat(right)
	if rw := ansi.StringWidth(right); right != "" && used+rw+5 <= w {
		top += line.Render(strings.Repeat(b.Top, w-used-rw-4)) + " " + right + " " + line.Render(b.Top)
		used = w - 1
	}
	top += line.Render(strings.Repeat(b.Top, max(0, w-used-1)) + b.TopRight)
	out := []string{top}
	for i := range max(0, h-2) {
		s := ""
		if i < len(lines) {
			s = ansi.Truncate(flat(lines[i]), inner, "…")
		}
		out = append(out, line.Render(b.Left)+" "+padRight(s, inner)+" "+line.Render(b.Right))
	}
	out = append(out, line.Render(b.BottomLeft+strings.Repeat(b.Bottom, max(0, w-2))+b.BottomRight))
	return strings.Join(out, "\n")
}

// scrolled is the part of lines, room high, that starts at top and shows line keep (-1:
// none), and the top it settled on. When lines are left below, the last one says how many.
func (m *Model) scrolled(lines []string, top, keep, room int) ([]string, int) {
	room = max(1, room)
	if len(lines) <= room {
		return lines, 0
	}
	body := max(1, room-1) // (the last line says what is left)
	if keep >= 0 {
		top = clamp(top, keep-body+1, keep)
	}
	top = clamp(top, 0, len(lines)-body)
	out := slices.Clone(lines[top : top+body])
	if left := len(lines) - top - body; left > 0 && room > 1 {
		out = append(out, m.st.dim.Render(tMoreMore.F(m.lang, left)))
	}
	return out, top
}

// tabLine draws tabs, the one on in brackets; off are those that cannot be used here.
func (m *Model) tabLine(names []string, on int, off map[int]bool, local bool) string {
	sel := m.st.keyCap // (as the keys of the footer: the boards draw both alike)
	if local {
		sel = lipgloss.NewStyle().Bold(true).Foreground(m.st.chipFg.dark).Background(m.st.local)
	}
	var out []string
	for i, n := range names {
		switch {
		case i == on:
			out = append(out, sel.Render("["+n+"]"))
		case off[i]:
			out = append(out, m.st.dim.Faint(true).Render(" "+n+" "))
		default:
			out = append(out, m.st.dim.Render(" "+n+" "))
		}
	}
	return strings.Join(out, " ")
}

// hintLine is the hints of a footer in one line w wide: at most
// n of them, the keys as key caps. When they do not fit, the last ones are left out but the
// last one when it is "?" or "esc".
func (m *Model) hintLine(hints [][2]string, n, w int) string {
	last := len(hints) - 1
	help := last >= 0 && (hints[last][0] == "?" || hints[last][0] == "esc")
	if len(hints) > n {
		if help {
			hints = append(slices.Clone(hints[:n-1]), hints[last])
		} else {
			hints = hints[:n]
		}
	}
	for {
		parts := make([]string, len(hints))
		for i, k := range hints {
			parts[i] = m.st.keyCap.Render(k[0])
			if k[1] != "" {
				parts[i] += " " + m.st.hintText.Render(k[1])
			}
		}
		s := " " + strings.Join(parts, "   ")
		if ansi.StringWidth(s) <= w || len(hints) <= 1 {
			return ansi.Truncate(s, w, "…")
		}
		cut := len(hints) - 1
		if help && cut > 0 {
			cut--
		}
		hints = slices.Delete(slices.Clone(hints), cut, cut+1)
	}
}

// --- a confirmation just opened ---

// confirmSettle is how long after a confirmation opened the keys that answer it are
// dropped (design.md 6.2): enter pressed in a row to choose a value does not go through the
// question that follows it.
const confirmSettle = 400 * time.Millisecond

// confirmKeys are the keys that answer a confirmation.
var confirmKeys = []string{"enter", "y", "Y", "space"}

// newConfirm is a question asked before something is done: やめる first, where the cursor
// is, then the answers that do it. It is the only way to make one (a test checks it): being
// marked as one keeps a key pressed too early from answering it (tooSoon).
func newConfirm(l i18n.Lang, title string, body []string, answers ...pickerItem) *picker {
	return &picker{title: title, body: body, confirm: true,
		items: append([]pickerItem{{label: tPickCancel.In(l)}}, answers...)}
}

// confirming is the confirmation that takes the keys, to tell a new one from it (nil: none).
// One under what is open now is one again, only just opened, once that closes.
func (m *Model) confirming() any {
	if l := m.top(); l != nil && l.confirm != nil {
		return l.confirm(m)
	}
	return nil
}

// pickerQuestion is the chooser open, when it is a confirmation.
func (m *Model) pickerQuestion() any {
	if m.picker.confirm {
		return m.picker
	}
	return nil
}

// noteConfirm remembers when the confirmation open was opened; before is confirming()
// before what was just handled.
func (m *Model) noteConfirm(before any) {
	if now := m.confirming(); now != nil && now != before && !m.tooLow() {
		m.confirmAt = m.deps.Now()
	}
}

// enterFirst is how long after enter closed a confirmation the next one is taken for the
// same press held down: a key repeats within 660ms with the usual settings (one set to wait
// longer is not told from a press). enterNext is
// how long after one so taken: they repeat well within it, and a person who pressed it again
// is heard at the next press.
const (
	enterFirst = 700 * time.Millisecond
	enterNext  = 250 * time.Millisecond
)

// enterPress is an enter that closed a confirmation, or went on after it: when it was
// pressed, and how long another is of the same press (0: none is held down).
type enterPress struct {
	at   time.Time
	wait time.Duration
}

// noteEnter remembers that key, when it is enter, closed a question.
func (m *Model) noteEnter(key string) {
	if key == "enter" {
		m.lastEnter = enterPress{at: m.deps.Now(), wait: enterFirst}
	}
}

// enterHeld reports whether key is the enter that closed a confirmation, still held down: it
// would open what is under the cursor now (Issue #458). Another key shows that it was let go.
func (m *Model) enterHeld(key string) bool {
	last := m.lastEnter
	m.lastEnter = enterPress{}
	if key != "enter" || last.wait == 0 {
		return false
	}
	now := m.deps.Now()
	if now.Sub(last.at) >= last.wait { // (earlier than it: the clock was set back)
		return false
	}
	m.lastEnter = enterPress{at: now, wait: enterNext}
	return true
}

// tooSoon reports whether key answers a confirmation that was only just opened, or answers
// or closes a chooser that only just came by itself: it was for what closed before it.
func (m *Model) tooSoon(key string) bool {
	late := m.topIs(layerPicker) && m.picker.late
	if !(late && (key == "esc" || key == "q")) &&
		!((late || m.confirming() != nil) && slices.Contains(confirmKeys, key)) {
		return false
	}
	d := m.deps.Now().Sub(m.confirmAt)
	return d >= 0 && d < confirmSettle
}

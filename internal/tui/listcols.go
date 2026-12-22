package tui

import (
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The widest a list column is (#271 design.md 4.2), and what is left for the name.
const (
	listColWhoMax   = 14
	listColDueW     = 7 // at least (12/18, 今日); wider for Yesterday or a date of another year
	listColDueMax   = 10
	listColTagsMax  = 24
	listColFieldMax = 16
	listColGap      = 2  // spaces before each column
	listColNameMin  = 20 // the name (with its marks) keeps at least this much
)

// listCols are the columns of a project's list rows (#271 design.md 4 章); nil: today's row.
type listCols struct {
	items  []string // the items shown, in order ("assignee", "due", "tags", "field:<id>")
	widths []int
	width  int // all the columns with their gaps
}

// listColsCache keeps the columns made for a list, a width and the items shown: they are
// made again only when one of them changes (design.md 4.2).
type listColsCache struct {
	all     []row
	items   string
	w       int
	noColor bool
	lang    i18n.Lang
	oneLine bool // the form: one line (columns that fit w) or two (every item shown)
	cols    *listCols
}

// listColumns are the columns of the list rows w wide (design.md 4 章): only in a
// project's list (not a saved search, a search's words or the timeline). Their widths are
// from every task row of the list (folded ones too), a column no row has a value for is
// left out, and the last ones are left out until the name keeps listColNameMin. In the
// two-line form (openspec tui-charm design-2.md 2.2) they are the second line's items, in
// the same order: none is left out for the width.
func (m *Model) listColumns(w int) *listCols {
	return m.listColumnsIn(w, m.listOneLine())
}

// listColumnsIn is listColumns for the one-line form or the two-line one.
func (m *Model) listColumnsIn(w int, oneLine bool) *listCols {
	if m.currentScope().kind != scopeProject || m.list.saved != nil || m.search.query != "" || m.timelineActive() {
		return nil
	}
	items := m.shownItems()
	key := listColsCache{all: m.list.all, items: strings.Join(items, "\x00"), w: w, noColor: m.noColor, lang: m.lang, oneLine: oneLine}
	if c := m.list.colsCache; c != nil && sameRows(c.all, key.all) && c.items == key.items && c.w == w && c.noColor == key.noColor && c.lang == key.lang && c.oneLine == oneLine {
		return c.cols
	}
	now := m.deps.Now()
	cols := &listCols{}
	for _, it := range items {
		limit := listColFieldMax
		switch it {
		case cardItemAssignee:
			limit = listColWhoMax
		case cardItemDue:
			limit = listColDueMax
		case cardItemTags:
			limit = listColTagsMax
		}
		width := 0
		for _, r := range m.list.all {
			if r.task != nil {
				width = max(width, min(limit, m.colWidth(r.task, it, now)))
			}
		}
		if width == 0 {
			continue
		}
		if it == cardItemDue {
			width = max(width, listColDueW)
		}
		cols.items = append(cols.items, it)
		cols.widths = append(cols.widths, width)
		cols.width += listColGap + width
	}
	avail := w - 2 - listColNameMin // (the check and its space, the name)
	for n := len(cols.items); oneLine && n > 0 && cols.width > avail; n-- {
		cols.width -= listColGap + cols.widths[n-1]
		cols.items, cols.widths = cols.items[:n-1], cols.widths[:n-1]
	}
	key.cols = cols
	m.list.colsCache = &key
	return cols
}

// sameRows reports whether a and b are the same rows (not a copy: a load makes new ones).
func sameRows(a, b []row) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

// colWidth is how wide t's value of item is (0: none).
func (m *Model) colWidth(t *readmodel.TaskSummary, item string, now time.Time) int {
	switch item {
	case cardItemTags:
		if rows := m.cardTags(t, listColTagsMax, 1); len(rows) > 0 {
			return ansi.StringWidth(rows[0].text)
		}
		return 0
	}
	return ansi.StringWidth(m.colText(t, item, now))
}

// colText is the plain text of t's value of item (not the tags: they are chips).
func (m *Model) colText(t *readmodel.TaskSummary, item string, now time.Time) string {
	switch item {
	case cardItemAssignee:
		return cardWho(m.lang, t)
	case cardItemDue:
		return shortDue(m.lang, t.DueOn, now)
	case cardItemTags:
		return ""
	}
	return m.cardFieldTextOf(t, []string{item})
}

// colParts are t's values of the items cols shows but the due date (the second line puts it
// first), in their colors, without gaps or widths (openspec tui-charm design-2.md 2.2): the
// assignee, the tags as chips, the fields' values; muted when faded. None for no value.
func (m *Model) colParts(t *readmodel.TaskSummary, cols *listCols, faded bool) []string {
	if m.verbs() {
		items := m.shownItems()
		if m.narrow() { // (board 9-4: when and who)
			items = slices.DeleteFunc(slices.Clone(items), func(it string) bool { return it != cardItemAssignee })
		}
		return m.rowWords(t, items)
	}
	now := m.deps.Now()
	var out []string
	for _, it := range cols.items {
		switch it {
		case cardItemDue:
			continue
		case cardItemTags:
			if rows := m.cardTags(t, listColTagsMax, 1); len(rows) > 0 {
				out = append(out, m.renderChips(rows[0], listColTagsMax, faded))
			}
			continue
		}
		text := m.colText(t, it, now)
		if text == "" {
			continue
		}
		style := m.st.dim
		if it == cardItemAssignee && !faded {
			style = m.st.who
		}
		out = append(out, style.Render(ansi.Truncate(text, listColFieldMax, "…")))
	}
	return out
}

// colCells are t's columns (each after its gap), in their colors (design.md 5 章): muted
// when faded (done, or being sent). The colors stay on the chosen item's background.
func (m *Model) colCells(t *readmodel.TaskSummary, cols *listCols, faded bool) string {
	now := m.deps.Now()
	today := now.Format(time.DateOnly)
	var b strings.Builder
	gap := strings.Repeat(" ", listColGap)
	for i, it := range cols.items {
		w := cols.widths[i]
		b.WriteString(gap)
		if it == cardItemTags {
			rows := m.cardTags(t, w, 1)
			switch {
			case len(rows) == 0:
				b.WriteString(strings.Repeat(" ", w))
			default:
				b.WriteString(m.renderChips(rows[0], w, faded))
			}
			continue
		}
		text := ansi.Truncate(m.colText(t, it, now), w, "…")
		if it == cardItemDue {
			text = padLeft(text, w)
		} else {
			text = padRight(text, w)
		}
		style := m.st.dim
		switch {
		case it == cardItemDue:
			style = m.listDueStyle(t, today)
		case it == cardItemAssignee && !faded:
			style = m.st.who
		}
		b.WriteString(style.Render(text))
	}
	return b.String()
}

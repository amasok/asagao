package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// styles adapt to the terminal background (detected via tea.RequestBackgroundColor).
type styles struct {
	accent, muted, danger, warn, ok color.Color
	// local is the color of what is local-only (the desk, design.md 4 章): always next to
	// the mark ⌂, never alone (an accent set to blue must not be taken for it).
	local color.Color
	// milestone and approvalColor are the colors of a milestone's and an approval's card
	// border and marks (◆, [承認待ち]; Issue #268 design 4 章).
	milestone, approvalColor color.Color
	// chipFg are the two text colors of a tag's chip: dark (on a light chip) and light.
	chipFg struct{ dark, light color.Color }

	// who (an assignee), due (a due date ahead) and approval (an approval's mark) are the
	// card's and list's text colors (Issue #268 design 2 章); chipGray is the chip of a
	// tag with no Asana color (or a GitHub label).
	who, due, approval, chipGray lipgloss.Style

	header, headerScope, headerFilter lipgloss.Style
	paneTitle                         lipgloss.Style
	selected, selectedBlur            lipgloss.Style
	sectionHeader                     lipgloss.Style
	dim, overdue, today, done, tag    lipgloss.Style
	footer, footerKey, errorText      lipgloss.Style
	label                             lipgloss.Style
	keyCap                            lipgloss.Style // a key, drawn as a key cap (window.go)
	localText, localHead              lipgloss.Style
	// githubText and githubHead are the color of GitHub's Projects (Issue #105): always
	// next to the mark ◇.
	githubText, githubHead lipgloss.Style
	border                 lipgloss.Border

	// The items of a list (item.go, openspec tui-charm design.md 1.1): their backgrounds
	// and bar, their plain text, and the backgrounds of a difference (approvaldiff.go).
	itemBg, itemSelBg, itemBlurBg, itemBar color.Color
	diffDelWord, diffAddWord               color.Color
	chipText                               color.Color
	// chipAsk, chipFix, chipAsked and chipUnsent are the chips (boards 2-1, 3-3, 6-3).
	chipAsk, chipFix, chipAsked, chipUnsent lipgloss.Style

	// bar is the bar and the frame of what is selected in a list, line the frame of a pane
	// without the focus and the rules, lineFocus the frame of the pane with it.
	bar, line, lineFocus color.Color
	// windowBg is the background of a window over the body, windowSel that of the row its
	// cursor is on, markBg and markBar those of an item with a mark.
	windowBg, windowSel, markBg, markBar color.Color
	// tlSel, tlEven and tlOdd are the bars of the timeline: that of the row selected, and
	// those of the sections by turns.
	tlSel, tlEven, tlOdd color.Color
	hintText             lipgloss.Style // what a key does, in the footer
	chipMark             lipgloss.Style // how many are marked, the range asked about (boards 4-1, 7-1)
}

// newStyles are the colors of the boards (Issue #326) on a dark or a light background. [ui]
// accent, when it is set, is used both for the accent and for the bar of what is selected.
func newStyles(dark bool, accent string) styles {
	ld := lipgloss.LightDark(dark)
	c := func(light, night string) color.Color { return ld(lipgloss.Color(light), lipgloss.Color(night)) }
	fg := func(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }
	s := styles{
		accent:        c("#6a4fc4", "#b9a7ff"),
		muted:         c("#666b87", "#8d92b3"),
		danger:        c("#c62828", "#ff9090"),
		warn:          c("#8a6100", "#e9c46a"),
		ok:            c("#2e7d32", "#7fd99a"),
		local:         c("#1f55c4", "#86adff"),
		approvalColor: c("#8e24aa", "#ce93d8"),
		bar:           c("#c2318a", "#ff7ac6"),
		line:          c("#c5c8d8", "#43466a"),
		lineFocus:     c("#9d8fdc", "#6e63b8"),
		border:        lipgloss.RoundedBorder(),
	}
	if accent != "" {
		s.accent = lipgloss.Color(accent)
		s.bar, s.lineFocus = s.accent, s.accent
	}
	s.milestone = s.warn
	text, bright := c("#2b2d3a", "#c8cbe0"), c("#14151f", "#f0f1fa")

	s.header = fg(s.accent).Bold(true)
	s.headerScope = fg(bright).Bold(true)
	s.headerFilter = fg(s.muted)
	s.paneTitle = fg(s.accent) // (bold in the title of a pane: titledPane)
	s.sectionHeader = fg(s.muted)
	s.dim, s.footer, s.label = fg(s.muted), fg(s.muted), fg(s.muted)
	s.done = fg(s.muted).Strikethrough(true)
	s.overdue, s.errorText = fg(s.danger), fg(s.danger)
	s.today, s.tag, s.due = fg(s.warn), fg(s.ok), fg(s.ok)
	s.footerKey = fg(bright).Bold(true)
	s.localText, s.localHead = fg(s.local), fg(s.local)
	github := c("#6f42c1", "#b392f0")
	s.githubText, s.githubHead = fg(github), fg(github).Bold(true)
	s.who = fg(c("#00727f", "#7fd6ea"))
	s.approval = fg(s.approvalColor)
	s.hintText = fg(text)
	s.keyCap = fg(c("#ffffff", "#14151f")).Background(s.accent).Bold(true)

	s.itemBg = c("#f4f4f9", "#1b1c28")
	s.itemSelBg = c("#e6defa", "#2b2145")
	s.itemBlurBg = c("#e8e9f2", "#262840")
	s.itemBar = s.line
	s.markBg, s.markBar = c("#efebfb", "#231f38"), s.lineFocus
	s.windowBg, s.windowSel = c("#f7f7fc", "#1e1f30"), c("#dcd2f8", "#3a2a5c")
	s.tlSel, s.tlEven, s.tlOdd = c("#7a4cc0", "#8a5cc8"), c("#5b72c8", "#4a5fb0"), c("#2f8068", "#2f7d6b")
	s.selected = fg(bright).Background(s.itemSelBg).Bold(true)
	s.selectedBlur = fg(bright).Background(s.itemBlurBg).Bold(true)
	s.diffDelWord = c("#f5b3b3", "#7d2c34")
	s.diffAddWord = c("#a9dfb0", "#2f6b3c")

	s.chipText = text
	s.chipFg.dark, s.chipFg.light = lipgloss.Color("#1a1a1a"), lipgloss.Color("#ffffff")
	chip := func(lightFg, lightBg, darkFg, darkBg string) lipgloss.Style {
		return fg(c(lightFg, darkFg)).Background(c(lightBg, darkBg))
	}
	s.chipGray = chip("#1a1a1a", "#e0e0e0", "#e6e6e6", "#3a3a3a")
	s.chipAsk = chip("#6b4a00", "#ffe7b0", "#ffd98a", "#4a3a14")
	s.chipFix = chip("#8a1230", "#ffd6de", "#ffb8c4", "#4d1f2a")
	s.chipAsked = chip("#0d3f73", "#cfe6ff", "#b2d8ff", "#173554")
	s.chipUnsent = chip("#0b4a36", "#cdf3e4", "#9cf2d1", "#123d31")
	s.chipMark = chip("#3d2f86", "#dcd2f8", "#d9d1ff", "#3d3270")
	return s
}

// text is the plain text's style.
func (s styles) text() lipgloss.Style { return lipgloss.NewStyle().Foreground(s.chipText) }

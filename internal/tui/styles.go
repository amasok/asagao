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
	// github is the color of GitHub's Projects (Issue #105): always next to the mark ◇.
	github color.Color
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
	githubText, githubHead            lipgloss.Style
	border                            lipgloss.Border

	// The items of a list (item.go, openspec tui-charm design.md 1.1): their backgrounds
	// and bar, and the backgrounds of a difference (approvaldiff.go).
	itemBg, itemSelBg, itemBlurBg, itemBar  color.Color
	diffDelLine, diffDelWord                color.Color
	diffAddLine, diffAddWord                color.Color
	chipText, chipDanger, chipWarn, chipDim color.Color
	// chipAsk, chipFix, chipAsked and chipUnsent are the chips of verbs (boards 2-1, 3-3, 6-3).
	chipAsk, chipFix, chipAsked, chipUnsent lipgloss.Style

	// bar is the bar and the frame of what is selected in a list, line the frame of a pane
	// without the focus and the rules, lineFocus the frame of the pane with it.
	bar, line, lineFocus color.Color
	// windowBg is the background of a window over the body, windowSel that of the row its
	// cursor is on, markBg and markBar those of an item with a mark (nil: none; verbs only).
	windowBg, windowSel, markBg, markBar color.Color
	// tlSel, tlEven and tlOdd are the bars of the timeline: that of the row selected, and
	// those of the sections by turns.
	tlSel, tlEven, tlOdd color.Color
	hintText             lipgloss.Style // what a key does, in the footer
	chipMark             lipgloss.Style // how many are marked, the range asked about (boards 4-1, 7-1)
}

// stylesNow are the colors of the keymap in force on the terminal's background.
func (m *Model) stylesNow() styles {
	if m.verbs() {
		return newVerbStyles(m.dark, m.deps.Accent)
	}
	return newStyles(m.dark, m.deps.Accent)
}

// newVerbStyles are the colors of verbs: those of the boards (Issue #326). [ui] accent, when
// it is set, is used both for the accent and for the bar of what is selected.
func newVerbStyles(dark bool, accent string) styles {
	ld := lipgloss.LightDark(dark)
	c := func(light, night string) color.Color { return ld(lipgloss.Color(light), lipgloss.Color(night)) }
	s := newStyles(dark, accent)
	if accent == "" {
		s.accent = c("#6a4fc4", "#b9a7ff")
		s.bar = c("#c2318a", "#ff7ac6")
	}
	s.muted = c("#666b87", "#8d92b3")
	s.danger = c("#c62828", "#ff9090")
	s.warn = c("#8a6100", "#e9c46a")
	s.ok = c("#2e7d32", "#7fd99a")
	s.local = c("#1f55c4", "#86adff")
	s.milestone = s.warn
	s.line = c("#c5c8d8", "#43466a")
	s.lineFocus = c("#9d8fdc", "#6e63b8")
	if accent != "" {
		s.lineFocus = s.accent
	}
	text, bright := c("#2b2d3a", "#c8cbe0"), c("#14151f", "#f0f1fa")
	fg := func(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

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
	s.who = fg(c("#00727f", "#7fd6ea"))
	s.hintText = fg(text)
	s.keyCap = fg(c("#ffffff", "#14151f")).Background(s.accent).Bold(true)
	s.chipText, s.chipDanger, s.chipWarn, s.chipDim = text, s.danger, s.warn, s.muted

	s.itemBg = c("#f4f4f9", "#1b1c28")
	s.itemSelBg = c("#e6defa", "#2b2145")
	s.itemBlurBg = c("#e8e9f2", "#262840")
	s.itemBar = s.line
	s.markBg, s.markBar = c("#efebfb", "#231f38"), s.lineFocus
	s.windowBg, s.windowSel = c("#f7f7fc", "#1e1f30"), c("#dcd2f8", "#3a2a5c")
	s.tlSel, s.tlEven, s.tlOdd = c("#7a4cc0", "#8a5cc8"), c("#5b72c8", "#4a5fb0"), c("#2f8068", "#2f7d6b")
	s.selected = fg(bright).Background(s.itemSelBg).Bold(true)
	s.selectedBlur = fg(bright).Background(s.itemBlurBg).Bold(true)
	return s
}

func newStyles(dark bool, accent string) styles {
	ld := lipgloss.LightDark(dark)
	s := styles{
		accent: ld(lipgloss.Color("#d1407a"), lipgloss.Color("#f06a99")), // Asana-ish coral pink
		muted:  ld(lipgloss.Color("#8a8a8a"), lipgloss.Color("#6c6c6c")),
		danger: ld(lipgloss.Color("#c62828"), lipgloss.Color("#ff6b6b")),
		warn:   ld(lipgloss.Color("#b26a00"), lipgloss.Color("#ffb74d")),
		ok:     ld(lipgloss.Color("#2e7d32"), lipgloss.Color("#81c784")),
		local:  ld(lipgloss.Color("#1565c0"), lipgloss.Color("#64b5f6")),
		github: ld(lipgloss.Color("#6f42c1"), lipgloss.Color("#b392f0")),
		border: lipgloss.RoundedBorder(),
	}
	if accent != "" {
		s.accent = lipgloss.Color(accent)
	}
	fg := ld(lipgloss.Color("#1a1a1a"), lipgloss.Color("#e6e6e6"))
	selBg := ld(lipgloss.Color("#f8d7e3"), lipgloss.Color("#4a2433"))
	blurBg := ld(lipgloss.Color("#e8e8e8"), lipgloss.Color("#303030"))

	s.header = lipgloss.NewStyle().Bold(true).Foreground(s.accent)
	s.headerScope = lipgloss.NewStyle().Bold(true).Foreground(fg)
	s.headerFilter = lipgloss.NewStyle().Foreground(s.muted)
	s.paneTitle = lipgloss.NewStyle().Bold(true).Foreground(s.accent)
	s.selected = lipgloss.NewStyle().Background(selBg).Foreground(fg).Bold(true)
	s.selectedBlur = lipgloss.NewStyle().Background(blurBg).Foreground(fg)
	s.sectionHeader = lipgloss.NewStyle().Bold(true).Foreground(s.muted)
	s.dim = lipgloss.NewStyle().Foreground(s.muted)
	s.overdue = lipgloss.NewStyle().Foreground(s.danger)
	s.today = lipgloss.NewStyle().Foreground(s.warn)
	s.done = lipgloss.NewStyle().Foreground(s.muted).Strikethrough(true)
	s.tag = lipgloss.NewStyle().Foreground(s.ok)
	s.footer = lipgloss.NewStyle().Foreground(s.muted)
	s.footerKey = lipgloss.NewStyle().Foreground(fg).Bold(true)
	s.errorText = lipgloss.NewStyle().Foreground(s.danger)
	s.label = lipgloss.NewStyle().Foreground(s.muted)
	s.localText = lipgloss.NewStyle().Foreground(s.local)
	s.localHead = lipgloss.NewStyle().Bold(true).Foreground(s.local)
	s.githubText = lipgloss.NewStyle().Foreground(s.github)
	s.githubHead = lipgloss.NewStyle().Bold(true).Foreground(s.github)

	s.milestone = ld(lipgloss.Color("#7a6a00"), lipgloss.Color("#f5d742"))
	s.approvalColor = ld(lipgloss.Color("#8e24aa"), lipgloss.Color("#ce93d8"))
	s.chipFg.dark, s.chipFg.light = lipgloss.Color("#1a1a1a"), lipgloss.Color("#ffffff")
	s.keyCap = lipgloss.NewStyle().Bold(true).Foreground(ld(s.chipFg.light, s.chipFg.dark)).Background(s.accent)
	s.who = lipgloss.NewStyle().Foreground(ld(lipgloss.Color("#00838f"), lipgloss.Color("#4dd0e1")))
	s.due = lipgloss.NewStyle().Foreground(s.ok)
	s.approval = lipgloss.NewStyle().Foreground(s.approvalColor)
	s.chipGray = lipgloss.NewStyle().Foreground(fg).Background(ld(lipgloss.Color("#e0e0e0"), lipgloss.Color("#3a3a3a")))

	s.itemBg = ld(lipgloss.Color("#f6f4f9"), lipgloss.Color("#1f1c25"))
	s.itemSelBg = ld(lipgloss.Color("#ebe2f7"), lipgloss.Color("#34284a"))
	s.itemBlurBg = ld(lipgloss.Color("#efedf2"), lipgloss.Color("#28252e"))
	s.itemBar = ld(lipgloss.Color("#c9c6cf"), lipgloss.Color("#4a4652"))
	s.diffDelLine = ld(lipgloss.Color("#fde9e9"), lipgloss.Color("#3b1f23"))
	s.diffDelWord = ld(lipgloss.Color("#f5b3b3"), lipgloss.Color("#7d2c34"))
	s.diffAddLine = ld(lipgloss.Color("#e7f6e9"), lipgloss.Color("#1c3323"))
	s.diffAddWord = ld(lipgloss.Color("#a9dfb0"), lipgloss.Color("#2f6b3c"))
	s.bar, s.line, s.lineFocus = s.accent, s.muted, s.accent
	s.tlSel, s.tlEven, s.tlOdd = s.approvalColor, s.local, s.ok
	s.hintText = s.footer
	s.chipText = fg
	s.chipDanger, s.chipWarn, s.chipDim = s.danger, s.warn, s.muted
	chip := func(lightFg, lightBg, darkFg, darkBg string) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(ld(lipgloss.Color(lightFg), lipgloss.Color(darkFg))).
			Background(ld(lipgloss.Color(lightBg), lipgloss.Color(darkBg)))
	}
	s.chipAsk = chip("#6b4a00", "#ffe7b0", "#ffd98a", "#4a3a14")
	s.chipFix = chip("#8a1230", "#ffd6de", "#ffb8c4", "#4d1f2a")
	s.chipAsked = chip("#0d3f73", "#cfe6ff", "#b2d8ff", "#173554")
	s.chipUnsent = chip("#0b4a36", "#cdf3e4", "#9cf2d1", "#123d31")
	s.chipMark = chip("#3d2f86", "#dcd2f8", "#d9d1ff", "#3d3270")
	return s
}

// text is the plain text's style.
func (s styles) text() lipgloss.Style { return lipgloss.NewStyle().Foreground(s.chipText) }

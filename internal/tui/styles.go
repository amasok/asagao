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
	return s
}

// text is the plain text's style.
func (s styles) text() lipgloss.Style { return lipgloss.NewStyle().Foreground(s.chipText) }

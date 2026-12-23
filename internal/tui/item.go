package tui

import (
	"image/color"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/pullreq"
	"github.com/amasok/asagao/internal/readmodel"
)

// One item of a list drawn as a block: a bar on its left and a background over it all
// (openspec tui-charm design.md 1 章). Stage 1 uses it for the approvals above the
// preview; stages 2 and 3 for the list and the other screens.

// itemState is how an item is drawn: chosen or not, in a pane with the focus or not.
type itemState int

const (
	itemPlain        itemState = iota // the thin bar, the item's background
	itemSelected                      // the thick bar in the accent, the chosen background
	itemSelectedBlur                  // the thick bar, muted, in a pane without the focus
	itemBare                          // the thin bar and no background (the one-line form)
	itemMarked                        // one with a mark, not chosen (verbs, board 4-1)
)

// selectedBar is the thick bar of the item selected.
const selectedBar = "┃"

// renderItem draws lines (each at most w-2 wide; colored is fine) with a bar on the left
// and a background over the whole of w. The number of lines is kept: a line too wide is
// cut (…), never wrapped. The blank lines between items are the caller's (no background).
func (m *Model) renderItem(lines []string, w int, st itemState) []string {
	inner := max(1, w-2)
	if m.noColor { // the bar is a character and stays; the chosen one is thick and bold
		out := make([]string, len(lines))
		for i, l := range lines {
			l = ansi.Truncate(flat(l), inner, "…")
			bar := "│"
			if st == itemSelected || st == itemSelectedBlur {
				bar = selectedBar
				if i == 0 {
					l = lipgloss.NewStyle().Bold(true).Render(l)
				}
			}
			out[i] = bar + " " + l + strings.Repeat(" ", max(0, inner-ansi.StringWidth(l)))
		}
		return out
	}
	border, barColor, bg := lipgloss.NormalBorder(), m.st.itemBar, m.st.itemBg
	switch st {
	case itemSelected:
		border, barColor, bg = lipgloss.ThickBorder(), m.st.bar, m.st.itemSelBg
	case itemSelectedBlur:
		border, barColor, bg = lipgloss.ThickBorder(), m.st.muted, m.st.itemBlurBg
	case itemBare:
		bg = nil
	case itemMarked:
		if m.st.markBg != nil {
			barColor, bg = m.st.markBar, m.st.markBg
		}
	}
	style := lipgloss.NewStyle().Border(border, false, false, false, true).BorderForeground(barColor).
		PaddingLeft(1).Width(w)
	if bg != nil {
		style = style.Background(bg).BorderBackground(bg)
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		l = ansi.Truncate(flat(l), inner, "…")
		if bg != nil {
			l = refillBackground(l, bg)
		}
		out[i] = style.Render(l)
	}
	return out
}

// bgSGR is the escape sequence that sets the background to c.
func bgSGR(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return "\x1b[48;2;" + strconv.Itoa(int(r>>8)) + ";" + strconv.Itoa(int(g>>8)) + ";" + strconv.Itoa(int(b>>8)) + "m"
}

// refillBackground puts the background bg back after every SGR in s that takes the
// background away (no parameters, a 0, or a 49): the colors a line already has (a due
// date in red, a chip's background) are kept, and the item's background goes on after
// them. Only SGR sequences are read; the rest of s is left as it is.
func refillBackground(s string, bg color.Color) string {
	set := bgSGR(bg)
	var sb strings.Builder
	sb.WriteString(set)
	for i := 0; i < len(s); {
		if s[i] != 0x1b || i+1 >= len(s) || s[i+1] != '[' {
			sb.WriteByte(s[i])
			i++
			continue
		}
		j := i + 2
		for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == ';' || s[j] == ':') {
			j++
		}
		if j >= len(s) {
			sb.WriteString(s[i:])
			break
		}
		seq := s[i : j+1]
		sb.WriteString(seq)
		if s[j] == 'm' && clearsBackground(s[i+2:j]) {
			sb.WriteString(set)
		}
		i = j + 1
	}
	return sb.String()
}

// clearsBackground reports whether the SGR parameters params take the background away.
func clearsBackground(params string) bool {
	if params == "" {
		return true
	}
	ps := strings.Split(params, ";")
	for i := 0; i < len(ps); i++ {
		p := ps[i]
		if c := strings.IndexByte(p, ':'); c >= 0 { // 38:2:r:g:b and such: one parameter
			p = p[:c]
			if p == "38" || p == "48" || p == "58" {
				continue
			}
		}
		switch p {
		case "", "0", "49":
			return true
		case "38", "48", "58": // a color: 5;n or 2;r;g;b follow
			if i+1 < len(ps) {
				switch ps[i+1] {
				case "5":
					i += 2
				case "2":
					i += 4
				}
			}
		}
	}
	return false
}

// chipKind is the color of a chip (design.md 1.2).
type chipKind int

const (
	chipApprove chipKind = iota // needs the user's approval: purple
	chipPending                 // Asana's approval not decided yet: purple text
	chipDanger                  // held, failed, a PR to fix: red
	chipWarn                    // a conflict, awaiting a reply: yellow
	chipMuted                   // unsent: gray
	chipDim                     // sent: faint text, no background

	// Those of verbs (boards 2-1, 3-3 and 8-4).
	chipAsk    // an agent's change to approve
	chipFix    // a pull request to fix
	chipAsked  // a question awaiting the reply, a review under way
	chipUnsent // a change not sent yet (board 6-3)
	chipGood   // the CI passed: green text, no background
)

// taskChip is a chip of what the user should do about a task.
type taskChip struct {
	text string
	kind chipKind
}

// taskChips are t's chips in their order (design.md 1.2): 要承認 (an agent's change awaits
// the user's approval), 承認待ち (an Asana approval not decided yet), PR 要修正 (a linked
// pull request asks for changes or its CI failed), 返事待ち (an agent awaits the user's
// reply on a local-only task). The list shows the first on the right of the first line.
func (m *Model) taskChips(t *readmodel.TaskSummary) []taskChip {
	if m.verbs() {
		return m.verbChips(t)
	}
	var out []taskChip
	if t.AwaitingApproval {
		out = append(out, taskChip{tChipApprove.In(m.lang), chipApprove})
	}
	if t.GitHub == nil && t.ResourceSubtype == "approval" && !t.Completed && approvalUndecided(t) {
		out = append(out, taskChip{tChipPending.In(m.lang), chipPending})
	}
	if pr, ok := m.list.pulls[t.GID]; ok && pr.NeedsFix {
		out = append(out, taskChip{tChipPRFix.In(m.lang), chipDanger})
	}
	if t.AwaitingReply && t.Place.IsDesk() {
		out = append(out, taskChip{tChipReply.In(m.lang), chipWarn})
	}
	return out
}

// verbChips are t's chips in verbs: those of taskChips, an agent's question on an Asana
// task too, and when there is nothing for the user to do, how its pull request is
// (レビュー中, CI 成功). On a narrow terminal a pull request to fix is just PR (board 9-4).
func (m *Model) verbChips(t *readmodel.TaskSummary) []taskChip {
	l := m.lang
	var out []taskChip
	if t.AwaitingApproval {
		out = append(out, taskChip{tChipApprove.In(l), chipAsk})
	}
	if t.GitHub == nil && t.ResourceSubtype == "approval" && !t.Completed && approvalUndecided(t) {
		out = append(out, taskChip{tChipPending.In(l), chipPending})
	}
	pr, ok := m.list.pulls[t.GID]
	if ok && pr.NeedsFix {
		fix := tChipPRFix
		if m.narrow() {
			fix = tTabPulls
		}
		out = append(out, taskChip{fix.In(l), chipFix})
	}
	if t.AwaitingReply && t.Place.IsDesk() || m.list.anchors[t.GID].AwaitingReply {
		out = append(out, taskChip{tChipReply.In(l), chipAsked})
	}
	if len(out) == 0 && ok {
		switch {
		case pr.Status == pullreq.InReview:
			out = append(out, taskChip{pr.Status.Label(l), chipAsked})
		case pr.CIPassed && (pr.Status == pullreq.Open || pr.Status == pullreq.ApprovedStatus):
			out = append(out, taskChip{tChipCIPassed.In(l), chipGood})
		}
	}
	return out
}

// chipSaysPull reports whether t's chips say how its pull request is (verbs), so that its
// mark is not written again.
func (m *Model) chipSaysPull(t *readmodel.TaskSummary) bool {
	pr, ok := m.list.pulls[t.GID]
	if !m.verbs() || !ok {
		return false
	}
	return pr.NeedsFix || slices.ContainsFunc(m.verbChips(t), func(c taskChip) bool {
		return c.kind == chipGood && pr.Status == pullreq.Open || c.kind == chipAsked && c.text == pr.Status.Label(m.lang)
	})
}

// chip is a short word with a background (" 保留 "); without colors, in brackets.
func (m *Model) chip(text string, kind chipKind) string {
	if kind == chipGood {
		return m.st.due.Render(text)
	}
	if m.noColor {
		return "[" + text + "]"
	}
	st := lipgloss.NewStyle()
	switch kind {
	case chipApprove:
		st = st.Background(m.st.approvalColor).Foreground(m.st.chipFg.light)
	case chipPending:
		st = m.st.approval
	case chipDanger:
		st = st.Background(m.st.chipDanger).Foreground(m.st.chipFg.light)
	case chipWarn:
		st = st.Background(m.st.chipWarn).Foreground(m.st.chipFg.dark)
	case chipAsk:
		st = m.st.chipAsk
	case chipFix:
		st = m.st.chipFix
	case chipAsked:
		st = m.st.chipAsked
	case chipUnsent:
		st = m.st.chipUnsent
	case chipMuted:
		st = m.st.chipGray
	case chipDim:
		return m.st.dim.Render(text)
	}
	return st.Render(" " + text + " ")
}

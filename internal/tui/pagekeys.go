package tui

// pageDelta is how far a paging key moves: ctrl+f / ctrl+b a page, ctrl+d / pgdown and
// ctrl+u / pgup half a page (both at least 1). ok is false for any other key.
//
// half is how far ctrl+d moves on that screen (unchanged by Issue #244); page is the
// number of lines seen there, from the same count as the drawing (bodyHeight, boardRows,
// pickerRows, sidebarRows, and the overlays' own).
func pageDelta(key string, half, page int) (delta int, ok bool) {
	half, page = max(1, half), max(1, page)
	switch key {
	case "ctrl+f":
		return page, true
	case "ctrl+b":
		return -page, true
	case "ctrl+d", "pgdown":
		return half, true
	case "ctrl+u", "pgup":
		return -half, true
	}
	return 0, false
}

// cursorKey is where a key that moves by one, or to an end, puts the cursor that is at item
// at of n (it may be one outside: the caller keeps it in). ok is false for any other key.
func cursorKey(key string, at, n int) (to int, ok bool) {
	switch key {
	case "j", "down":
		return at + 1, true
	case "k", "up":
		return at - 1, true
	case "g", "home":
		return 0, true
	case "G", "end":
		return n - 1, true
	}
	return 0, false
}

// overlayRows is the number of lines an overlay drawn as one pane h high shows (less its
// border and title): the ; screen, the AI answer, the overview, the status updates, the
// pull request reviews and the goals.
func overlayRows(h int) int { return max(1, h-3) }

// overlayHeight is overlayRows for the screen now: a page for ctrl+f in those overlays.
func (m *Model) overlayHeight() int { return overlayRows(m.bodyHeight()) }

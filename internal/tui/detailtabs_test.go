package tui

// showTab turns the detail to tab t.
func (h *harness) showTab(t detailTab) {
	h.t.Helper()
	h.run(h.m.showDetailTab(t))
	if h.m.shownTab() != t {
		h.t.Fatalf("no tab %d in the detail:\n%s", t, h.screen())
	}
}

// showTabOf turns the detail to the tab the items of kind are in.
func (h *harness) showTabOf(kind itemKind) {
	h.t.Helper()
	switch kind {
	case itemComment, itemAddComment:
		h.showTab(tabTalk)
	case itemPull, itemAddPull, itemPullsRemoved:
		h.showTab(tabPulls)
	default:
		h.showTab(tabFields)
	}
}

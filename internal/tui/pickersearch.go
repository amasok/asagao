package tui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/termsafe"
)

// Narrowing a chooser's items by typing (Issue #261): / starts typing, the items whose
// shown name has the words (case ignored) stay, with those already chosen (checked) and
// the items kept whatever is typed (keep: 絞り込みを外す). enter ends the typing, to move
// through what is left with j/k; esc clears the words first, then closes.

// pickerQueryMax is the most runes the words to narrow by hold.
const pickerQueryMax = 100

// pickerSearch is what the chooser is narrowed by. A chooser read again while open keeps it
// (carrySearch).
type pickerSearch struct {
	query  string
	typing bool
}

// matches reports whether item it has the words q in its shown name, case ignored.
func (it pickerItem) matches(q string) bool {
	name := it.name
	if name == "" { // the label without its check box: "[ ] " would match every item
		name = strings.TrimPrefix(strings.TrimPrefix(it.label, checkbox(true)), checkbox(false))
	}
	return strings.Contains(strings.ToLower(name), strings.ToLower(q))
}

// stays reports whether item it is shown whatever is typed: chosen already, or kept.
func (it pickerItem) stays() bool { return it.keep || it.checked }

// shown reports whether item i is shown under the words typed. A heading is shown when an
// item under it is.
func (p *picker) shown(i int) bool {
	q := p.search.query
	if q == "" {
		return true
	}
	it := p.items[i]
	if !it.header {
		return it.stays() || it.matches(q)
	}
	for j := i + 1; j < len(p.items) && !p.items[j].header; j++ {
		if p.shown(j) {
			return true
		}
	}
	return false
}

// selectable reports whether the cursor can stop on item i.
func (p *picker) selectable(i int) bool {
	return i >= 0 && i < len(p.items) && p.items[i].choosable() && p.shown(i)
}

// matched reports whether an item (not one that only stays) has the words typed.
func (p *picker) matched() bool {
	for _, it := range p.items {
		if !it.header && it.matches(p.search.query) {
			return true
		}
	}
	return false
}

// next is the first item the cursor can stop on at or after i in direction dir, or the
// nearest one the other way, or i when there is none (nextChoosable, under the words).
func (p *picker) next(i, dir int) int {
	if p.search.query == "" {
		return nextChoosable(p.items, i, dir)
	}
	for j := i; j >= 0 && j < len(p.items); j += dir {
		if p.selectable(j) {
			return j
		}
	}
	for j := i; j >= 0 && j < len(p.items); j -= dir {
		if p.selectable(j) {
			return j
		}
	}
	return clamp(i, 0, max(0, len(p.items)-1))
}

// settle puts the cursor on an item it can stop on, after the items or the words changed.
func (p *picker) settle() {
	if p.search.query != "" && !p.selectable(p.cursor) {
		p.cursor = p.next(clamp(p.cursor, 0, max(0, len(p.items)-1)), 1)
	}
}

// carrySearch gives p, the chooser read again while open (old), the words it was
// narrowed by.
func (p *picker) carrySearch(old *picker) {
	if old == nil {
		return
	}
	p.search = old.search
	p.settle()
}

// setQuery narrows by q, the cursor going to the first item that has the words (to the
// first it can stop on when none has).
func (p *picker) setQuery(q string) {
	p.search.query = q
	if q == "" {
		return
	}
	for i, it := range p.items {
		if p.selectable(i) && !it.header && it.matches(q) {
			p.cursor = i
			return
		}
	}
	p.cursor = p.next(0, 1)
}

// typed is the text a key types into the words, without control characters ("" for a
// key that types nothing).
func typed(msg tea.KeyPressMsg) string {
	if msg.Text == "" || msg.Mod&(tea.ModCtrl|tea.ModAlt|tea.ModSuper|tea.ModMeta|tea.ModHyper) != 0 {
		return ""
	}
	s := termsafe.String(msg.Text)
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
}

// handlePickerTyping handles a key while the words are typed; ok is false for a key it
// leaves to the chooser (moving the cursor).
func (m *Model) handlePickerTyping(p *picker, msg tea.KeyPressMsg) (ok bool) {
	switch msg.String() {
	case "esc":
		if p.search.query == "" {
			m.picker = nil
			return true
		}
		p.search.typing = false
		p.setQuery("")
	case "enter":
		p.search.typing = false
	case "backspace", "ctrl+h":
		if q := p.search.query; q != "" {
			_, n := utf8.DecodeLastRuneInString(q)
			p.setQuery(q[:len(q)-n])
		}
	case "ctrl+w", "ctrl+u":
		p.setQuery("")
	case "up", "down", "ctrl+n", "ctrl+p", "pgup", "pgdown", "home", "end":
		return false
	default:
		t := typed(msg)
		if t == "" {
			return true
		}
		q := p.search.query + t
		if utf8.RuneCountInString(q) > pickerQueryMax {
			q = string([]rune(q)[:pickerQueryMax])
		}
		p.setQuery(q)
	}
	return true
}

// pickerSearchLine is the line that shows the words typed ("" when there are none).
func (m *Model) pickerSearchLine() string {
	s := m.picker.search
	switch {
	case s.typing:
		return "/" + s.query + "▏" + m.st.dim.Render(tPickerTyping.In(m.lang))
	case s.query != "":
		return "/" + s.query + m.st.dim.Render(tPickerSearched.In(m.lang))
	}
	return ""
}

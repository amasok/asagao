package tui

import (
	"sync"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// auditTellEvery is how often the same thing the record of the writes could not write is
// told again (design.md 5: once a minute at most).
const auditTellEvery = time.Minute

// auditNotes is what the record of the writes (Issue #190) could not write, told in the
// status line at the next update: the writes run in commands, off the update loop.
type auditNotes struct {
	now func() time.Time

	mu      sync.Mutex
	pending error
	told    map[string]time.Time // a message, and when it was last told
}

// add keeps err to tell (the record's WithNotify; nil: nothing).
func (n *auditNotes) add(err error) {
	if n == nil || err == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.pending = err
}

// take is what to tell now, in l ("" when nothing, or the same was told within a minute).
func (n *auditNotes) take(l i18n.Lang) string {
	if n == nil {
		return ""
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.pending == nil {
		return ""
	}
	msg := i18n.Message(l, n.pending)
	n.pending = nil
	now := n.now()
	if t, ok := n.told[msg]; ok && now.Sub(t) < auditTellEvery {
		return ""
	}
	if n.told == nil {
		n.told = map[string]time.Time{}
	}
	n.told[msg] = now
	return msg
}

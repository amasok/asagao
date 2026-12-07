package tui

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// The TUI's writes are the TUI's: New puts its Who in the context its writes use, and
// where to tell what the record could not write.
func TestAuditTUIWritesAreTheTUIs(t *testing.T) {
	m := New(context.Background(), Deps{Now: func() time.Time { return testNow }})
	w, ok := audit.WhoFrom(m.ctx)
	if !ok || w.By != "tui" || w.Tool != "" {
		t.Fatalf("who = %+v, %v", w, ok)
	}
}

// A record that cannot be written is said in the status line (when the TUI starts, and
// after a write), the same thing once a minute at most.
func TestAuditTUICannotWriteIsInTheStatusLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "no-such-folder", "audit.log")
	log := audit.New("tui", func() (settings.AuditConfig, error) { return settings.AuditConfig{File: path}, nil })
	cur := testNow
	m := New(context.Background(), Deps{Now: func() time.Time { return cur }, Audit: log})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if !strings.Contains(m.status, path) {
		t.Fatalf("status = %q", m.status)
	}

	m.status = ""
	failed := errors.New("disk full")
	m.auditNotes.add(failed)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if m.status != "disk full" {
		t.Fatalf("status = %q", m.status)
	}
	m.status = ""
	m.auditNotes.add(failed)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if m.status != "" {
		t.Fatalf("told again within a minute: %q", m.status)
	}
	cur = cur.Add(time.Minute)
	m.auditNotes.add(failed)
	if got := m.auditNotes.take(i18n.Ja); got != "disk full" {
		t.Fatalf("after a minute: %q", got)
	}
}

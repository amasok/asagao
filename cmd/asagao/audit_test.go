package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// The port the commands get from the wiring records the writes sent to Asana at once
// (wire.AuditedPort, Issue #202): wired with wire.Port instead, they would write no line,
// and nothing would tell.
func TestWiringPortIsAudited(t *testing.T) {
	ctx := context.Background()
	l, err := wiring().OpenStore(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	st, ok := l.Store.(*store.Store)
	if !ok {
		t.Fatalf("store = %T", l.Store)
	}
	t.Cleanup(func() { _ = st.Close() })
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	st.SetAudit(audit.New("cli", func() (settings.AuditConfig, error) { return settings.AuditConfig{File: path}, nil }))

	p, err := l.Port(nil, config.Default(), "")
	if err != nil {
		t.Fatal(err)
	}
	w, ok := p.(app.OnlineWriter)
	if !ok {
		t.Fatalf("port %T is no OnlineWriter", p)
	}
	ctx = audit.WithWho(ctx, audit.Who{By: "cli", Tool: "project archive"})
	if err := w.SetProjectArchived(ctx, "p1", true); err == nil {
		t.Fatal("archived with no client")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no line written: %v", err)
	}
	if lines := strings.Split(strings.TrimSpace(string(b)), "\n"); len(lines) != 1 ||
		!strings.Contains(lines[0], `"event":"result"`) || !strings.Contains(lines[0], `"set_project_archived"`) {
		t.Fatalf("lines = %q", lines)
	}
}

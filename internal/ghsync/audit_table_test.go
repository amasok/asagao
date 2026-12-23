package ghsync

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
)

// The wrapper's methods (design-record.md 2.2) on a store that only remembers what it was
// given: the line, written before the store completes the entry, and the mark
// (audit.PushDrop) for what the store drops with it.

type tableStore struct {
	Store
	log    *audit.Log
	path   string
	op     outbox.Op
	seen   int
	drop   audit.PushDrop
	dropOK bool
}

func (f *tableStore) lines(t *testing.T) []map[string]any {
	t.Helper()
	file, err := os.Open(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var out []map[string]any
	sc := bufio.NewScanner(file)
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

func (f *tableStore) inner(ctx context.Context) {
	if b, err := os.ReadFile(f.path); err == nil {
		for _, c := range b {
			if c == '\n' {
				f.seen++
			}
		}
	}
	f.drop, f.dropOK = audit.PushDropFrom(ctx)
}

func (f *tableStore) AuditLog() *audit.Log { return f.log }
func (f *tableStore) GetOp(context.Context, int64) (*outbox.Op, error) {
	c := f.op
	return &c, nil
}
func (f *tableStore) ResultRecord(_ context.Context, op outbox.Op) audit.Record {
	return audit.Record{Event: audit.EventResult, Op: op.ID, Place: "github"}
}
func (f *tableStore) GitHubCommentMade(ctx context.Context, _ int64) error {
	f.inner(ctx)
	return nil
}
func (f *tableStore) GitHubCreateMade(ctx context.Context, _ int64, _ ghmodel.Made, _ time.Time) error {
	f.inner(ctx)
	return nil
}
func (f *tableStore) CompleteGitHubField(ctx context.Context, _ int64, _ time.Time) error {
	f.inner(ctx)
	return nil
}
func (f *tableStore) MarkGitHubOpFailed(ctx context.Context, _ int64, _ string) error {
	f.inner(ctx)
	return nil
}
func (f *tableStore) DiscardGitHubGoneOp(ctx context.Context, _ int64, _ string, _ bool, _ time.Time) (readmodel.Discard, error) {
	f.inner(ctx)
	return readmodel.Discard{}, nil
}

func TestAuditGitHubWrapperTable(t *testing.T) {
	ctx := audit.Internal(context.Background())
	cases := []struct {
		name   string
		call   func(Store) error
		result string
		reason string
		drop   *audit.PushDrop
	}{
		{"GitHubCreateMade", func(w Store) error { return w.GitHubCreateMade(ctx, 7, ghmodel.Made{}, time.Now()) }, "sent", "", nil},
		{"GitHubCommentMade", func(w Store) error { return w.GitHubCommentMade(ctx, 7) }, "sent", "", nil},
		{"CompleteGitHubField", func(w Store) error { return w.CompleteGitHubField(ctx, 7, time.Now()) }, "sent", "", nil},
		{"MarkGitHubOpFailed", func(w Store) error { return w.MarkGitHubOpFailed(ctx, 7, "表示の言語の文") }, "failed", "other", nil},
		{"DiscardGitHubGoneOp", func(w Store) error {
			_, err := w.DiscardGitHubGoneOp(ctx, 7, "", false, time.Now())
			return err
		}, "discarded", "gone",
			&audit.PushDrop{Reason: audit.Reason{Code: "gone", Message: msgWithItemGone}, By: "cli", Tool: "push", Self: 7}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "audit.log")
			f := &tableStore{path: path, op: outbox.Op{ID: 7, Kind: outbox.KindGitHubSetField, Place: outbox.PlaceGitHub},
				log: audit.New("cli", func() (settings.AuditConfig, error) {
					return settings.AuditConfig{File: path, Text: settings.AuditTextFull}, nil
				})}
			if err := c.call(withAudit(f)); err != nil {
				t.Fatal(err)
			}
			ls := f.lines(t)
			if len(ls) != 1 || f.seen != 1 {
				t.Fatalf("lines = %v (%d when the store ran)", ls, f.seen)
			}
			l := ls[0]
			r, _ := l["reason"].(map[string]any)
			if l["result"] != c.result || l["op"] != float64(7) || l["by"] != "cli" || l["tool"] != "push" ||
				(c.reason != "" && r["code"] != c.reason) || (c.reason == "" && r != nil) || (r != nil && r["message"] != nil && c.result == "failed") {
				t.Fatalf("line = %v", l)
			}
			switch {
			case c.drop == nil && f.dropOK:
				t.Fatalf("mark = %+v", f.drop)
			case c.drop != nil && (!f.dropOK || f.drop != *c.drop):
				t.Fatalf("mark = %+v (%v), want %+v", f.drop, f.dropOK, *c.drop)
			}
		})
	}
}

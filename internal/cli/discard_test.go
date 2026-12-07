package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/ui/format"
)

func TestTakeDiscards(t *testing.T) {
	ctx := context.Background()
	st := createStore(t)
	now := time.Date(2026, 11, 13, 10, 0, 0, 0, time.Local)
	gid, err := createTaskGID(ctx, localFor(st), createOpts{name: "牛乳を買う"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DiscardDeletedTask(ctx, gid, "deleted", now); err != nil {
		t.Fatal(err)
	}

	var b bytes.Buffer
	ds := (&app{}).takeDiscards(ctx, localFor(st), &b, true)
	if len(ds) != 1 || !strings.Contains(b.String(), format.DiscardNotice(i18n.Ja)) || !strings.Contains(b.String(), "牛乳を買う") {
		t.Fatalf("discards = %+v, output %q", ds, b.String())
	}
	b.Reset()
	if ds := (&app{}).takeDiscards(ctx, localFor(st), &b, true); len(ds) != 0 || b.Len() != 0 {
		t.Fatalf("shown twice: %+v %q", ds, b.String())
	}

	// --json: not printed, but returned and marked
	gid, _ = createTaskGID(ctx, localFor(st), createOpts{name: "パンを買う"}, now)
	_, _ = st.DiscardDeletedTask(ctx, gid, "deleted", now)
	if ds := (&app{}).takeDiscards(ctx, localFor(st), &b, false); len(ds) != 1 || b.Len() != 0 {
		t.Fatalf("json mode: %+v %q", ds, b.String())
	}
	if ds, _ := st.PendingDiscards(ctx); len(ds) != 0 {
		t.Fatalf("still pending: %+v", ds)
	}
}

func TestPrintDiscardShowsFullText(t *testing.T) {
	var b bytes.Buffer
	printDiscard(&b, i18n.Ja, store.Discard{Kind: store.OpAddComment, TaskName: "ソファ", Summary: "コメント「1行目 2行目」",
		DiscardedAt: "2026-11-13T01:00:00Z", Payload: map[string]any{"text": "1行目\n2行目\n"}})
	out := b.String()
	for _, want := range []string{"「ソファ」: コメント「1行目 2行目」", "コメント:", "        1行目\n        2行目\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

// A send of a local-only task that Asana refused went back to the desk: it is told under
// its own heading, not as a change to something deleted in Asana.
func TestPrintAnnouncedReturnedToDesk(t *testing.T) {
	var b bytes.Buffer
	printAnnounced(&b, i18n.Ja, []readmodel.Discard{
		{Kind: outbox.KindCreateTask, TaskName: "下書き", Summary: "タスクを作成", Reason: readmodel.DiscardReasonRejected, DiscardedAt: "2026-11-13T01:00:00Z"},
	})
	out := b.String()
	if strings.Contains(out, format.DiscardNotice(i18n.Ja)) || !strings.Contains(out, format.DiscardReturnedNotice(i18n.Ja)) || !strings.Contains(out, "下書き") {
		t.Errorf("a refused send:\n%s", out)
	}
	b.Reset()
	printAnnounced(&b, i18n.Ja, []readmodel.Discard{
		{Kind: outbox.KindUpdateTask, TaskName: "牛乳", Summary: "名前を変更", Reason: "deleted", DiscardedAt: "2026-11-13T01:00:00Z"},
		{Kind: outbox.KindCreateTask, TaskName: "下書き", Summary: "タスクを作成", Reason: readmodel.DiscardReasonRejected, DiscardedAt: "2026-11-13T01:00:00Z"},
	})
	out = b.String()
	deleted, returned := strings.Index(out, format.DiscardNotice(i18n.Ja)), strings.Index(out, format.DiscardReturnedNotice(i18n.Ja))
	if deleted < 0 || returned < 0 || !strings.Contains(out[deleted:returned], "牛乳") || !strings.Contains(out[returned:], "下書き") || strings.Contains(out[returned:], "牛乳") {
		t.Errorf("both kinds:\n%s", out)
	}
}

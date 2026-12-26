package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// Sending one change of the tab alone (unsentsend.go, Issue #331).

// onlyPort is an Asana that takes what is sent, and keeps how it was asked to.
type onlyPort struct {
	boardPort
	mu    sync.Mutex
	st    *store.Store
	only  [][]int64
	syncs int
	err   error
}

func (p *onlyPort) RunWith(context.Context, readmodel.SyncOptions) (readmodel.SyncResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.syncs++
	return readmodel.SyncResult{}, context.Canceled // (as boardPort: nothing is read after it)
}

func (p *onlyPort) PushOnly(ctx context.Context, ids []int64) (readmodel.SendOnly, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.only = append(p.only, slices.Clone(ids))
	var out readmodel.SendOnly
	if p.err != nil {
		return out, p.err
	}
	ops, err := p.st.UnsentOps(ctx)
	if err != nil {
		return out, err
	}
	for _, op := range outbox.Needs(ops, ids).Send {
		if err := p.st.CompleteOp(ctx, op.ID); err != nil {
			return out, err
		}
		out.Sent++
		out.Ops = append(out.Ops, readmodel.SentOp{Op: op, State: readmodel.SendSent})
	}
	return out, nil
}

func onlyHand(t *testing.T, l i18n.Lang) (*harness, *store.Store, *onlyPort) {
	t.Helper()
	st := waitingStore(t)
	p := &onlyPort{st: st}
	remote := connecting(func(context.Context) (app.AsanaPort, error) { return p, nil })
	h := verbsOn(t, st, l, settings.KeymapVerbs, 160, 40, Deps{Now: (&clock{at: boardNow}).now, Remote: remote})
	p.syncs = 0
	return h, st, p
}

// queueNeeding queues, in the order they are sent: a due date of release, a task made and a
// comment on it. It gives the task.
func (h *harness) queueNeeding() string {
	h.t.Helper()
	st, ctx := h.m.deps.App.Outbox().Store.(*store.Store), context.Background()
	if err := st.UpdateTaskLocal(ctx, "release", map[string]any{"due_on": "2026-12-30"}, boardNow); err != nil {
		h.t.Fatal(err)
	}
	g, err := st.CreateTaskLocal(ctx, store.NewTask{Name: "API の移行案をまとめる", WorkspaceGID: "w1"}, boardNow)
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := st.AddCommentLocal(ctx, g, "下書きを付けました", store.UserRef{GID: "me"}, boardNow); err != nil {
		h.t.Fatal(err)
	}
	h.run(h.m.loadOutbox())
	return g
}

func TestUnsentSendsOneAlone(t *testing.T) {
	h, st, p := onlyHand(t, i18n.Ja)
	g := h.queueNeeding()
	h.onUnsent(g)
	for h.m.unsentOp().Kind != outbox.KindAddComment {
		h.key("j")
	}
	id := h.m.unsentOp().ID
	s := h.screen()
	for _, want := range []string{"先に送るもの  ", "API の移行案をまとめる", "残りの 2 件は、次の同期で送ります", "この 1 件を送る"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	h.key("y")
	if len(p.only) != 1 || !slices.Equal(p.only[0], []int64{id}) || p.syncs != 0 {
		t.Fatalf("sent %v, synced %d", p.only, p.syncs)
	}
	if want := "1 件と、先に要る 1 件を送りました。残り 2 件"; h.m.status != want {
		t.Errorf("said %q, want %q", h.m.status, want)
	}
	if opOf(t, st, "form") == nil || opOf(t, st, "release") == nil || h.m.outboxView.send.running {
		t.Error("the others went, or it still says it is sending")
	}
}

// The marked ones alone are sent, without a question when nothing is overwritten; with a
// failure among them they are settled first, after enter.
func TestUnsentSendsTheMarked(t *testing.T) {
	h, st, p := onlyHand(t, i18n.Ja)
	h.queueNeeding()
	h.onUnsent("release")
	h.key("V")
	h.onUnsent("form")
	h.key("V", "y")
	if len(p.only) != 1 || len(p.only[0]) != 2 || h.m.waiting.ask != nil {
		t.Fatalf("sent %v, want two: %s", p.only, h.m.status)
	}
	if opOf(t, st, "form") != nil || opOf(t, st, "release") != nil || len(h.m.outboxView.ops) != 4 {
		t.Errorf("left %+v", h.m.outboxView.ops)
	}

	h, st, p = onlyHand(t, i18n.Ja)
	h.queueNeeding()
	h.onUnsent("news")
	h.key("V")
	h.onUnsent("form")
	h.key("V", "y")
	if h.m.waiting.ask == nil || len(p.only) != 0 {
		t.Fatalf("not asked: %v", p.only)
	}
	h.key("enter")
	if len(p.only) != 1 || len(p.only[0]) != 2 || p.syncs != 0 {
		t.Fatalf("sent %v, synced %d: %s", p.only, p.syncs, h.m.status)
	}
	if opOf(t, st, "news") != nil || opOf(t, st, "form") != nil || opOf(t, st, "release") == nil {
		t.Errorf("not the marked ones: %s", h.m.status)
	}
}

// r sends everything, as a sync does.
func TestUnsentSendsAll(t *testing.T) {
	h, _, p := onlyHand(t, i18n.Ja)
	h.onUnsent("form")
	h.key("r")
	if p.syncs != 1 || len(p.only) != 0 {
		t.Errorf("synced %d, sent %v", p.syncs, p.only)
	}
}

// What must go first waits for the user: nothing is sent, and the tab says what to settle.
func TestUnsentSendStopped(t *testing.T) {
	h, st, p := onlyHand(t, i18n.Ja)
	g := h.queueNeeding()
	if err := st.MarkOpFailed(context.Background(), opOf(t, st, g).ID, errors.New("x")); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadOutbox())
	h.openTab(sectionUnsent)
	h.key("g")
	for range h.m.outboxView.ops {
		if op := h.m.unsentOp(); op.TaskGID == g && op.Kind == outbox.KindAddComment {
			break
		}
		h.key("j")
	}
	if s := h.screen(); !strings.Contains(s, "を片付けてください") {
		t.Errorf("not said before a:\n%s", s)
	}
	h.key("y")
	if len(p.only) != 0 || !strings.Contains(h.m.status, "を片付けてください") {
		t.Errorf("sent %v, said %q", p.only, h.m.status)
	}
}

// While a sync of this asagao runs, it waits for its end; a second a is not a second send.
func TestUnsentSendWaitsForTheSync(t *testing.T) {
	was := unsentSendRetry
	unsentSendRetry = time.Millisecond
	defer func() { unsentSendRetry = was }()
	h, _, p := onlyHand(t, i18n.Ja)
	h.onUnsent("form")
	h.m.syncState.running = true
	id := h.m.unsentOp().ID
	cmd := h.m.sendAlone([]int64{id}, nil)
	if cmd == nil || h.m.status != tUnsentAfterSync.In(i18n.Ja) {
		t.Fatalf("said %q", h.m.status)
	}
	if again := h.m.sendAlone([]int64{id}, nil); again != nil {
		t.Error("a second send started")
	}
	if _, later := cmd().(unsentSendLaterMsg); !later || len(p.only) != 0 {
		t.Fatal("sent during the sync")
	}
	h.m.syncState.running = false
	h.send(unsentSendLaterMsg{ids: []int64{id}})
	if len(p.only) != 1 {
		t.Errorf("sent %v: %s", p.only, h.m.status)
	}
}

// The sync it waited for sent the change (or one of them): said so, not as an error nor as
// dropped, and the others go.
func TestUnsentSendAfterTheSyncSentIt(t *testing.T) {
	for _, c := range []struct {
		name          string
		ids, requeued []string
		want          string
		only          int
	}{
		{"chosen", []string{"form"}, nil, "もう未送信にありません", 0},
		{"put back", nil, []string{"form"}, "もう未送信にありません", 0},
		{"one of two", []string{"form", "release"}, nil, "2 件のうち 1 件を送りました。残りは: もう未送信にありません", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, st, p := onlyHand(t, i18n.Ja)
			h.queueNeeding()
			var msg unsentSendLaterMsg
			for _, g := range c.ids {
				msg.ids = append(msg.ids, opOf(t, st, g).ID)
			}
			for _, g := range c.requeued {
				msg.requeued = append(msg.requeued, opOf(t, st, g).ID)
			}
			if err := st.CompleteOp(context.Background(), opOf(t, st, "form").ID); err != nil {
				t.Fatal(err)
			}
			h.m.outboxView.send.running = true
			h.send(msg)
			if !strings.HasPrefix(h.m.status, c.want) || len(p.only) != c.only || h.m.outboxView.send.running {
				t.Errorf("said %q, sent %v", h.m.status, p.only)
			}
		})
	}
}

// Marked ones settled while another is being sent go once that one is over; what was left
// as it is is still said after the send.
func TestUnsentSettledWhileSending(t *testing.T) {
	h, st, p := onlyHand(t, i18n.Ja)
	ctx := context.Background()
	id := opOf(t, st, "news").ID
	if err := st.RetryOp(ctx, id); err != nil {
		t.Fatal(err)
	}
	h.m.outboxView.send.running = true
	h.send(unsentDoneMsg{done: 1, left: 1, alone: true, requeued: []int64{id}})
	if len(p.only) != 0 {
		t.Fatalf("sent %v", p.only)
	}
	h.send(unsentSentMsg{})
	if len(p.only) != 1 || !slices.Equal(p.only[0], []int64{id}) {
		t.Errorf("sent %v (%s)", p.only, h.m.status)
	}

	h, st, p = onlyHand(t, i18n.Ja)
	id = opOf(t, st, "form").ID
	h.send(unsentDoneMsg{done: 1, left: 1, alone: true, also: []int64{id}})
	if len(p.only) != 1 || !strings.HasSuffix(h.m.status, "(1 件を進めました。1 件はそのままです)") {
		t.Errorf("said %q", h.m.status)
	}
}

func TestUnsentSendDoesNotArrive(t *testing.T) {
	h, st, p := onlyHand(t, i18n.En)
	p.err = errors.New("dial tcp: no route")
	h.onUnsent("form")
	h.key("y")
	if !strings.HasPrefix(h.m.status, "Not sent: ") || opOf(t, st, "form") == nil || h.m.outboxView.send.running {
		t.Errorf("said %q", h.m.status)
	}
}

// The footer offers e only for a change e can rewrite.
func TestUnsentFooterRewrite(t *testing.T) {
	h, _, _ := onlyHand(t, i18n.Ja)
	h.onUnsent("top")
	if f := h.footer(); !strings.Contains(f, "e 直す") || !strings.Contains(f, "tab 次のタブ") {
		t.Errorf("a due date: %s", f)
	}
	h.onUnsent("form")
	if f := h.footer(); strings.Contains(f, "e 直す") || !strings.Contains(f, "r 全部送る") {
		t.Errorf("a completion: %s", f)
	}
}

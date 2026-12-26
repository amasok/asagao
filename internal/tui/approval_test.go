package tui

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	gosync "sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/wire"
)

// The approvals of the agents' writes in the TUI (Issue #246 段 2b, tasks.md 2b.3).

const tuiApvID = "apv_abcdefghijklmnopqrst"

// agentCall writes what f writes as one call of an agent whose writes wait for approval
// (approval id), and seals it.
func agentCall(t *testing.T, st *store.Store, id string, f func(ctx context.Context) error) {
	t.Helper()
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:claude", Tool: "update_task"})
	ctx = approval.WithDecision(ctx, approval.Queue(id, "mcp:claude", "update_task"))
	if err := f(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.SealApproval(context.Background(), id, testNow); err != nil {
		t.Fatal(err)
	}
}

// storeHarness is a harness over st (as newHarness, over the fixture's store made first).
func storeHarness(t *testing.T, st *store.Store, w, h int) *harness {
	t.Helper()
	hs := &harness{t: t, m: New(context.Background(), onStore(st, Deps{Now: func() time.Time { return testNow }}))}
	hs.send(tea.WindowSizeMsg{Width: w, Height: h})
	hs.run(hs.m.Init())
	return hs
}

func approvalState(t *testing.T, st *store.Store, id string) approval.State {
	t.Helper()
	rec, err := st.GetApprovalRecord(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return rec.State
}

// openApprovals opens ! (the approvals' section first) and reads what it lists.
func (h *harness) openApprovals() {
	h.t.Helper()
	h.key("!")
	if !h.m.showApprovals() {
		h.t.Fatalf("! does not show the approvals: %+v\n%s", h.m.apv.items, h.screen())
	}
}

// visible shows the controls, the characters that change the direction of text and the
// invisible ones as their code, and leaves no escape to the terminal.
func TestApprovalVisible(t *testing.T) {
	for in, want := range map[string]string{
		"a\u202eb":        "a⟨U+202E⟩b",
		"x\x1b[31my":      "x⟨U+001B⟩[31my",
		"z\u200bw":        "z⟨U+200B⟩w",
		"tag\U000E0041":   "tag⟨U+E0041⟩",
		"\u2066iso\u2069": "⟨U+2066⟩iso⟨U+2069⟩",
		"c1\u009bq":       "c1⟨U+009B⟩q",
		"bad\xffutf":      "bad\uFFFDutf",
		"line1\nline2\tx": "line1\nline2    x",
		"❤️ ok":           "❤️ ok",
		"a️":              "a⟨U+FE0F⟩",
		"❤️️":             "❤️⟨U+FE0F⟩",
		"vs︁︂":            "vs⟨U+FE01⟩⟨U+FE02⟩",
		"x\U000E0100":     "x⟨U+E0100⟩",
		"fㅤᅟ":             "f⟨U+3164⟩⟨U+115F⟩",
		"g͏h":             "g⟨U+034F⟩h",
		"m᠋n":             "m⟨U+180B⟩n",
		"s⁪t":             "s⟨U+206A⟩t",
		"p q":             "p⟨U+2028⟩q",
		"u\U0001D173v":    "u⟨U+1D173⟩v",
		"👨\u200d👩 family": "👨\u200d👩 family",
	} {
		if got := visible(in); got != want {
			t.Errorf("visible(%q) = %q, want %q", in, got, want)
		}
	}
}

// The screen of an approval shows an agent's text with its hidden characters as their
// code: no escape sequence nor bidi override reaches the terminal.
func TestApprovalScreenTermsafe(t *testing.T) {
	st := fixtureStore(t)
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		_, err := st.AddRichCommentLocal(ctx, "t1", "ok\u202eevil\x1b]52;c;AAAA\x07",
			`<body>ok<a href="javascript:alert(1)">見て</a></body>`, store.UserRef{GID: "me", Name: "Me"}, testNow)
		return err
	})
	h := storeHarness(t, st, 120, 40)
	h.openApprovals()
	h.key("enter")
	if h.m.apv.screen == nil || h.m.apv.screen.phase == apvLoading {
		t.Fatalf("enter does not show the approval: %+v", h.m.apv.screen)
	}
	raw := h.m.render()
	for _, bad := range []string{"\u202e", "\x1b]52", "\x07"} {
		if strings.Contains(raw, bad) {
			t.Errorf("the screen passes %q to the terminal", bad)
		}
	}
	s := h.screen()
	for _, want := range []string{"見て → javascript:alert(1)", markConflict} {
		if !strings.Contains(s, want) {
			t.Errorf("lacks %q:\n%s", want, s)
		}
	}
}

// A long text is never cut: every line of it is on the screen, wrapped, as it scrolls,
// and the screen says how many lines are left below.
func TestApprovalScreenLongBodyNotCut(t *testing.T) {
	st := fixtureStore(t)
	var b strings.Builder
	for i := range 80 {
		fmt.Fprintf(&b, "行%03d ", i)
		if i == 40 {
			b.WriteString(strings.Repeat("長", 150) + "終わり")
		}
		b.WriteString("\n")
	}
	text := b.String()
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		_, err := st.AddCommentLocal(ctx, "t1", text, store.UserRef{GID: "me", Name: "Me"}, testNow)
		return err
	})
	h := storeHarness(t, st, 100, 30)
	h.openApprovals()
	h.key("enter")
	if !strings.Contains(h.screen(), "↓ あと ") {
		t.Errorf("does not say that lines are left below:\n%s", h.screen())
	}
	v := h.m.apv.screen
	lines := h.m.approvalScreenLines(v, 96)
	all := ansi.Strip(strings.Join(lines, "\n"))
	for i := range 80 {
		if !strings.Contains(all, fmt.Sprintf("行%03d", i)) {
			t.Errorf("line %d of the text is not shown", i)
		}
	}
	if !strings.Contains(strings.ReplaceAll(strings.ReplaceAll(all, "\n", ""), "│", ""), strings.Repeat("長", 150)+"終わり") {
		t.Error("the long line is cut")
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > 96 {
			t.Errorf("a line is wider than the pane (it would be cut): %q", l)
		}
	}
	// scrolled to the end, the last line is on the screen
	for range 200 {
		h.key("j")
	}
	if strings.Contains(h.screen(), "↓ あと ") {
		t.Errorf("at the end, it still says that lines are left below:\n%s", h.screen())
	}
	if !strings.Contains(h.screen(), "行079") {
		t.Errorf("the end is not reached by scrolling:\n%s", h.screen())
	}
}

// apvAsana is a fake Asana with the task t1, counting its updates.
type apvAsana struct {
	mu   gosync.Mutex
	due  string
	puts int
}

func fakeApvAsana(t *testing.T, st *store.Store) (*sync.Syncer, *apvAsana) {
	t.Helper()
	f := &apvAsana{due: "2026-11-20"}
	srv := fakeasana.New(t)
	srv.Me("me", "Me")
	task := func() map[string]any {
		return map[string]any{"gid": "t1", "name": "ソファを買う", "due_on": f.due, "completed": false, "notes": "リビング用",
			"html_notes": "<body>リビング用</body>", "resource_subtype": "default_task", "workspace": map[string]any{"gid": "w1"},
			"memberships": []any{}, "tags": []any{}, "followers": []any{}, "custom_fields": []any{}, "dependencies": []any{}}
	}
	srv.Handle("GET /tasks/t1", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		fakeasana.WriteValue(w, http.StatusOK, task())
	})
	srv.Handle("PUT /tasks/t1", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.puts++
		if v, ok := fakeasana.Body(r)["due_on"].(string); ok {
			f.due = v
		}
		fakeasana.WriteValue(w, http.StatusOK, task())
	})
	api := asana.NewClient(srv.Client())
	api.BaseURL, api.MaxRetries = srv.URL, 0
	return &sync.Syncer{API: api, Store: st, RichText: richtext.Converter{}, ApprovalKey: wire.ApprovalKey()}, f
}

// y approves only after the screen was shown, and once: a second y while the first is
// approved does nothing, and the change is sent to Asana once.
func TestApprovalApproveOnce(t *testing.T) {
	st := fixtureStore(t)
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow)
	})
	h := storeHarness(t, st, 120, 40)
	syncer, f := fakeApvAsana(t, st)
	goOnline(h.m, syncer)
	h.openApprovals()
	h.key("y") // what it holds is drawn first (the preview below the list)
	if got := approvalState(t, st, tuiApvID); got != approval.StateAwaiting {
		t.Fatalf("approved before it was shown: %s", got)
	}
	if !strings.Contains(h.m.status, "中身を確かめてから承認します") {
		t.Errorf("status = %q", h.m.status)
	}
	s := h.screen()
	if !strings.Contains(s, "[承認待ち 1]") {
		t.Errorf("the tab does not count it:\n%s", s)
	}
	for _, want := range []string{"期日", "11/20 (金) → 12/24 (木)", "前 (Asana "} {
		if !strings.Contains(s, want) {
			t.Errorf("the preview lacks %q:\n%s", want, s)
		}
	}
	key := tea.KeyPressMsg{Code: 'y', Text: "y"}
	h.settle() // (a second after the y before: sendHeld)
	_, first := h.m.Update(key)
	h.settle() // (so that what stops the second is that the first is under way)
	_, second := h.m.Update(key)
	if first == nil {
		t.Fatal("a on the list does not approve what the preview showed")
	}
	if second != nil {
		t.Error("a second a while approving does something")
	}
	h.run(first)
	if got := approvalState(t, st, tuiApvID); got != approval.StateSending {
		t.Fatalf("state after a = %s", got)
	}
	if h.m.apv.screen != nil {
		t.Error("a screen is open after approving")
	}
	if _, err := syncer.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := syncer.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	puts, due := f.puts, f.due
	f.mu.Unlock()
	if puts != 1 || due != "2026-12-24" {
		t.Errorf("sent %d times, Asana's due = %s", puts, due)
	}
	// the list tells what happened, once read again
	h.send(h.m.loadApprovals()())
	if !strings.Contains(h.m.status, "送りました") {
		t.Errorf("status = %q", h.m.status)
	}
	h.key("y")
	if h.m.apv.screen != nil {
		t.Error("a done approval can be shown to approve again")
	}
	// it stays listed (read again later too), and enter shows what was read back
	h.send(h.m.loadApprovals()())
	if i := h.m.approvalIndex(tuiApvID); i < 0 {
		t.Fatal("the approval done here is no longer listed")
	} else {
		h.m.apv.cursor = i
	}
	h.key("enter")
	if v := h.m.apv.screen; v == nil || v.kind != apvDone {
		t.Fatalf("enter on a done approval does not show it: %+v", v)
	}
	if s := h.screen(); !strings.Contains(s, "読み直した値: 2026-12-24") {
		t.Errorf("the read back is not shown:\n%s", s)
	}
	h.key("y")
	h.key("x")
	if h.m.apv.asking || h.m.waiting.ask != nil || h.m.apv.screen == nil || h.m.apv.screen.kind != apvDone {
		t.Error("a or d act on a done approval")
	}
}

// The screen of an approval names a task by Asana's name, not by one an agent's other
// change awaiting approval put in the cache; one-line values cannot make up lines.
func TestApprovalScreenTaskNameNotSpoofed(t *testing.T) {
	st := fixtureStore(t)
	const other = "apv_zzzzzzzzzzzzzzzzzzzz"
	agentCall(t, st, other, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "安全なタスク"}, testNow)
	})
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		_, err := st.AddRichCommentLocal(ctx, "t1", "見て\u200b", "<body>見て​"+`<a href="https://x.example/">リンク`+"\n"+`欄 前 後</a></body>`,
			store.UserRef{GID: "me", Name: "Me"}, testNow)
		return err
	})
	h := storeHarness(t, st, 140, 40)
	h.openApprovals()
	h.m.apv.cursor = h.m.approvalIndex(tuiApvID)
	h.key("enter")
	s := h.screen()
	for _, want := range []string{"タスク  ソファを買う (t1)", "安全なタスク", "⟨U+200B⟩", "リンク⏎欄 前 後 → https://x.example/"} {
		if !strings.Contains(s, want) {
			t.Errorf("lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "タスク  安全なタスク") {
		t.Errorf("the task is named by the agent's name:\n%s", s)
	}
}

// The body's form shows every item of the payload (a status update's color) and, for a
// rewrite, the text before.
func TestApprovalBodyShowsEverything(t *testing.T) {
	h := newHarness(t, 120, 40)
	status := readmodel.ApprovalEntry{Op: outbox.Op{Kind: outbox.KindCreateStatus, TaskGID: "p1", Payload: map[string]any{
		"status": "off_track", "status_type": "off_track", "title": "週報", "text": "遅れています"}}}
	s := ansi.Strip(strings.Join(h.m.bodyLines(&approvalView{}, 0, status, 100), "\n"))
	for _, want := range []string{"status: off_track", "status_type: off_track", "週報", "遅れています"} {
		if !strings.Contains(s, want) {
			t.Errorf("create_status lacks %q:\n%s", want, s)
		}
	}
	story := readmodel.ApprovalEntry{Op: outbox.Op{Kind: outbox.KindUpdateStory, TaskGID: "t1", Payload: map[string]any{
		"story": "st1", "text": "反対です"}}, Before: map[string]any{"text": "賛成です"}}
	s = ansi.Strip(strings.Join(h.m.bodyLines(&approvalView{}, 0, story, 100), "\n"))
	for _, want := range []string{"賛成です", "反対です", "story: st1"} {
		if !strings.Contains(s, want) {
			t.Errorf("update_story lacks %q:\n%s", want, s)
		}
	}
}

// A value shown in full under its field cannot make up another field: its lines start
// under the values' column with their mark (+ here), while a field's name starts at the
// left edge (an agent's notes with lines indented like a field's name and its values).
func TestApprovalFieldValueNotAField(t *testing.T) {
	h := newHarness(t, 120, 40)
	fake := "ok\n期日\n  前\n    2026-01-01\n  後\n    2026-12-31"
	e := readmodel.ApprovalEntry{Op: outbox.Op{Kind: outbox.KindUpdateTask, TaskGID: "t1", Payload: map[string]any{
		"notes": fake}}, Before: map[string]any{"notes": "x"}}
	lines := h.m.changeLines(h.m.fieldChanges(&approvalView{}, e), 100)
	indent := strings.Repeat(" ", 8)
	var inValue int
	for _, ln := range lines {
		s := ansi.Strip(ln)
		for _, part := range []string{"期日", "2026-01-01", "2026-12-31", "ok"} {
			if strings.Contains(s, part) {
				inValue++
				if !strings.HasPrefix(s, indent+"+ ") {
					t.Errorf("a value's line %q does not start with its mark:\n%s", s, ansi.Strip(strings.Join(lines, "\n")))
				}
			}
		}
	}
	if inValue < 4 {
		t.Errorf("the value is not shown in full:\n%s", ansi.Strip(strings.Join(lines, "\n")))
	}
}

// The user's change of a field awaiting approval starts from Asana's value and is based on
// it; discarding the approval puts the cache back to the user's value, not the agent's.
func TestApprovalDiscardKeepsHumanValue(t *testing.T) {
	st := fixtureStore(t)
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow)
	})
	h := storeHarness(t, st, 120, 40)
	h.m.selectInList("t1")
	h.send(h.m.loadDetail("t1")())
	if h.m.detail.task == nil || h.m.detail.task.AwaitingFields["due_on"].ApprovalID != tuiApvID {
		t.Fatalf("the detail does not know the field awaits approval: %+v", h.m.detail.task)
	}
	if !strings.Contains(h.screen(), "ソファを買う  要承認") && !strings.Contains(h.flat(), "ソファを買う  要承認") {
		t.Errorf("not said on the task:\n%s", h.screen())
	}
	tk := h.m.selectedTask()
	h.run(h.m.startDuePrompt(*tk))
	if got := h.m.prompt.input.Value(); got != "2026-11-20" {
		t.Errorf("the input starts from %q, not Asana's value", got)
	}
	if !strings.Contains(h.screen(), "Asana の今の値から編集します") {
		t.Errorf("no notice above the input:\n%s", h.screen())
	}
	h.m.prompt.input.SetValue("2026-12-01")
	h.key("enter")

	var human *store.Op
	ops, err := st.ListOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for i := range ops {
		if ops[i].Kind == outbox.KindUpdateTask && ops[i].ApprovalID == "" {
			human = &ops[i]
		}
	}
	if human == nil || human.Payload["due_on"] != "2026-12-01" || human.Base["due_on"] != "2026-11-20" {
		t.Fatalf("the user's entry = %+v (its base must be Asana's value)", human)
	}

	h.openApprovals()
	h.key("x")
	if !strings.Contains(h.screen(), tApvDiscardTitle.N(h.m.lang, 1, 1)) {
		t.Errorf("no question:\n%s", h.screen())
	}
	h.key("y")
	if got := approvalState(t, st, tuiApvID); got != approval.StateDiscarded {
		t.Fatalf("state = %s", got)
	}
	d, err := st.GetTask(context.Background(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	if d.DueOn != "2026-12-01" || d.AwaitingApproval || len(d.AwaitingFields) != 0 {
		t.Errorf("after discarding: due %s, awaiting %v %v", d.DueOn, d.AwaitingApproval, d.AwaitingFields)
	}
	if ops, _ := st.ListOps(context.Background()); len(ops) != 1 || ops[0].ID != human.ID {
		t.Errorf("the user's entry is not left alone: %+v", ops)
	}
}

package app_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/store"
)

// Issue #267 (design 2・3・5.3 章): the local activity read from outside by seq.

type actEnv struct {
	t    *testing.T
	ctx  context.Context
	path string
	st   *store.Store
	db   *sql.DB
	q    app.Query
}

func newActEnv(t *testing.T) *actEnv {
	t.Helper()
	path := filepath.Join(t.TempDir(), "store.db")
	st := openNewStore(t, path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &actEnv{t: t, ctx: context.Background(), path: path, st: st, db: db, q: app.Query{Desk: st}}
}

// put adds an activity row as it is (no row dropped), returning its seq.
func (e *actEnv) put(at string, action desk.Action, by, name string) int64 {
	e.t.Helper()
	r, err := e.db.Exec(`INSERT INTO desk_activity(at, by, action, target_gid, project_gid, name)
		VALUES(?, ?, ?, 'desk:t', 'desk:p', ?)`, at, by, string(action), name)
	if err != nil {
		e.t.Fatal(err)
	}
	id, _ := r.LastInsertId()
	return id
}

func (e *actEnv) read(in app.LocalActivityInput) app.LocalActivityPage {
	e.t.Helper()
	if in.Limit == 0 {
		in.Limit = app.LocalActivityDefaultLimit
	}
	p, err := e.q.LocalActivity(e.ctx, in)
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func after(n int64) *int64 { return &n }

func seqs(p app.LocalActivityPage) []int64 {
	var out []int64
	for _, it := range p.Items {
		out = append(out, it.Seq)
	}
	return out
}

// readOn reads with next_after from after until has_more is false, returning every seq.
func (e *actEnv) readOn(from int64, limit int) []int64 {
	e.t.Helper()
	var out []int64
	for range 1000 {
		p := e.read(app.LocalActivityInput{After: after(from), Limit: limit})
		if p.Gap {
			e.t.Fatalf("gap after %d", from)
		}
		s := seqs(p)
		slices.Reverse(s)
		out = append(out, s...)
		from = p.NextAfter
		if !p.HasMore {
			return out
		}
	}
	e.t.Fatal("has_more for ever")
	return nil
}

const actAt = "2026-12-15T00:00:00Z"

// 1, 3, 3b: after n returns the rows after it newest first, has_more while more follow.
func TestLocalActivityAfter(t *testing.T) {
	e := newActEnv(t)
	var ids []int64
	for range 5 {
		ids = append(ids, e.put(actAt, desk.ActionCreateTask, "tui", "n"))
	}
	p := e.read(app.LocalActivityInput{After: after(ids[1])})
	if !slices.Equal(seqs(p), []int64{ids[4], ids[3], ids[2]}) || p.NextAfter != ids[4] || p.HasMore || p.Gap {
		t.Fatalf("after %d: %+v", ids[1], p)
	}
	// rows of one time, read 2 at a time: 2 reads, has_more on the first only
	p = e.read(app.LocalActivityInput{After: after(ids[1]), Limit: 2})
	if !slices.Equal(seqs(p), []int64{ids[3], ids[2]}) || p.NextAfter != ids[3] || !p.HasMore {
		t.Fatalf("limit 2, first: %+v", p)
	}
	p = e.read(app.LocalActivityInput{After: after(p.NextAfter), Limit: 2})
	if !slices.Equal(seqs(p), []int64{ids[4]}) || p.NextAfter != ids[4] || p.HasMore {
		t.Fatalf("limit 2, second: %+v", p)
	}
	// exactly limit left: no more
	p = e.read(app.LocalActivityInput{After: after(ids[2]), Limit: 2})
	if len(p.Items) != 2 || p.HasMore {
		t.Fatalf("exactly limit left: %+v", p)
	}
	// nothing new: the after given back
	p = e.read(app.LocalActivityInput{After: after(ids[4])})
	if len(p.Items) != 0 || p.Items == nil || p.NextAfter != ids[4] || p.Gap {
		t.Fatalf("nothing new: %+v", p)
	}
}

// 2: a write that started first and finished later (an older at, a newer seq) is read
// once, after the others.
func TestLocalActivityOlderTimeLater(t *testing.T) {
	e := newActEnv(t)
	start := e.put("2026-12-15T00:00:05Z", desk.ActionCreateTask, "tui", "n")
	p := e.read(app.LocalActivityInput{})
	from := p.NextAfter
	var want []int64
	for i := range 4 { // each written later with an older time
		want = append(want, e.put(fmt.Sprintf("2026-12-15T00:00:0%dZ", 4-i), desk.ActionAddComment, "mcp:x", "n"))
	}
	if from != start {
		t.Fatalf("next_after %d, want %d", from, start)
	}
	if got := e.readOn(from, 1); !slices.Equal(got, want) {
		t.Fatalf("read %v, want %v", got, want)
	}
}

// 2b: two Stores on one file writing at once while a watcher reads on: every seq once.
func TestLocalActivityConcurrentWriters(t *testing.T) {
	e := newActEnv(t)
	other, err := store.Open(e.ctx, e.path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i, s := range []*store.Store{e.st, other} {
		wg.Go(func() {
			for j := range 60 {
				now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC).Add(time.Duration(j) * time.Millisecond)
				if _, err := s.DeskCreateTask(e.ctx, desk.NewTask{Name: fmt.Sprintf("w%d-%d", i, j)}, desk.ByTUI, now); err != nil {
					errs <- err
					return
				}
			}
		})
	}
	var got []int64
	var from int64
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	for finished := false; !finished; {
		select {
		case <-done:
			finished = true
		default:
		}
		s := e.readOn(from, 7)
		got = append(got, s...)
		if len(s) > 0 {
			from = s[len(s)-1]
		}
	}
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	got = append(got, e.readOn(from, 7)...)
	rows, err := e.db.Query("SELECT id FROM desk_activity ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var all []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		all = append(all, id)
	}
	if !slices.Equal(got, all) {
		t.Fatalf("read %d rows %v\nthere are %d %v", len(got), got, len(all), all)
	}
}

// 4, 6b: rows not read and dropped make gap; rows read and dropped, or an agent's send kept
// out of turn, do not. Leaving after out is not after 0.
func TestLocalActivityGap(t *testing.T) {
	e := newActEnv(t)
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	g, err := e.st.DeskCreateTask(e.ctx, desk.NewTask{Name: "t"}, desk.ByTUI, now)
	if err != nil {
		t.Fatal(err)
	}
	send := e.put(now.Format(time.RFC3339Nano), desk.ActionSendCommentAuto, "mcp:x", "") // kept for an hour
	first := e.read(app.LocalActivityInput{}).NextAfter
	for i := range desk.ActivityKept + 1 {
		n := fmt.Sprintf("t%d", i%2)
		if _, err := e.st.DeskUpdateTask(e.ctx, g, desk.TaskChanges{Name: &n}, desk.ByTUI, now.Add(time.Duration(i+1)*time.Millisecond), nil); err != nil {
			t.Fatal(err)
		}
	}
	if p := e.read(app.LocalActivityInput{After: after(first)}); !p.Gap {
		t.Fatalf("rows after %d were dropped unread, gap false: next %d", first, p.NextAfter)
	}
	if p := e.read(app.LocalActivityInput{After: after(0)}); !p.Gap {
		t.Fatal("after 0 with rows dropped: gap false")
	}
	p := e.read(app.LocalActivityInput{})
	if p.Gap || p.HasMore || len(p.Items) != app.LocalActivityDefaultLimit {
		t.Fatalf("after left out: gap %v, has_more %v, %d items", p.Gap, p.HasMore, len(p.Items))
	}
	var oldest, newest int64
	if err := e.db.QueryRow("SELECT MIN(id), MAX(id) FROM desk_activity WHERE id != ?", send).Scan(&oldest, &newest); err != nil {
		t.Fatal(err)
	}
	if p.NextAfter != newest || p.Items[0].Seq != newest {
		t.Fatalf("after left out: next_after %d, newest item %d; newest %d", p.NextAfter, p.Items[0].Seq, newest)
	}
	// read up to just before the oldest kept: nothing lost (the send kept below it aside)
	if p := e.read(app.LocalActivityInput{After: after(oldest - 1), Limit: 1}); p.Gap {
		t.Fatalf("after %d: gap, though no row after it was dropped", oldest-1)
	}
	if p := e.read(app.LocalActivityInput{After: after(oldest - 2), Limit: 1}); !p.Gap {
		t.Fatalf("after %d: no gap, though row %d was dropped", oldest-2, oldest-1)
	}
}

// 6: since reads every row kept (the 500 and an agent's send kept), not only the oldest 500.
func TestLocalActivitySinceReadsAllKept(t *testing.T) {
	e := newActEnv(t)
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	g, err := e.st.DeskCreateTask(e.ctx, desk.NewTask{Name: "t"}, desk.ByTUI, now)
	if err != nil {
		t.Fatal(err)
	}
	e.put(now.Format(time.RFC3339Nano), desk.ActionSendCommentAuto, "mcp:x", "") // kept for an hour
	var last time.Time
	for i := range desk.ActivityKept + 1 {
		n := fmt.Sprintf("t%d", i%2)
		last = now.Add(time.Duration(i+1) * time.Millisecond)
		if _, err := e.st.DeskUpdateTask(e.ctx, g, desk.TaskChanges{Name: &n}, desk.ByTUI, last, nil); err != nil {
			t.Fatal(err)
		}
	}
	var kept, newest int64
	if err := e.db.QueryRow("SELECT count(*), MAX(id) FROM desk_activity").Scan(&kept, &newest); err != nil {
		t.Fatal(err)
	}
	if kept != desk.ActivityKept+1 {
		t.Fatalf("%d rows kept, want the 500 and the send", kept)
	}
	since := last.Add(-time.Nanosecond)
	p := e.read(app.LocalActivityInput{Since: &since})
	if !slices.Equal(seqs(p), []int64{newest}) || p.NextAfter != newest || p.HasMore {
		t.Fatalf("since just before the newest: %+v", p)
	}
}

// 5: an after beyond the newest seq (the store made again) reads from the start, with gap.
func TestLocalActivityStoreMadeAgain(t *testing.T) {
	e := newActEnv(t)
	if p := e.read(app.LocalActivityInput{After: after(42)}); !p.Gap || p.NextAfter != 0 || len(p.Items) != 0 {
		t.Fatalf("empty store, after 42: %+v", p)
	}
	a := e.put(actAt, desk.ActionCreateTask, "tui", "n")
	b := e.put(actAt, desk.ActionCreateTask, "tui", "n")
	p := e.read(app.LocalActivityInput{After: after(b + 100), Limit: 1})
	if !p.Gap || !slices.Equal(seqs(p), []int64{a}) || p.NextAfter != a || !p.HasMore {
		t.Fatalf("after %d: %+v", b+100, p)
	}
}

// 6: since compares times (not the strings, whose trailing zeros are left out), reads every
// row kept, and next_after is the newest seq read, so that a row with an older time written
// after it is not read by the next after.
func TestLocalActivitySince(t *testing.T) {
	e := newActEnv(t)
	e.put("2026-12-15T00:00:00Z", desk.ActionCreateTask, "tui", "n")
	half := e.put("2026-12-15T00:00:00.5Z", desk.ActionCreateTask, "tui", "n")
	e.put("", desk.ActionCreateTask, "tui", "n") // (no time: never since)
	since := time.Date(2026, 12, 15, 0, 0, 0, 200_000_000, time.UTC)
	p := e.read(app.LocalActivityInput{Since: &since})
	if !slices.Equal(seqs(p), []int64{half}) || p.Gap || p.HasMore {
		t.Fatalf("since 00:00:00.2: %+v", p)
	}
	var maxID int64
	_ = e.db.QueryRow("SELECT MAX(id) FROM desk_activity").Scan(&maxID)
	if p.NextAfter != maxID {
		t.Fatalf("next_after %d, want the newest seq %d", p.NextAfter, maxID)
	}
	late := e.put("2026-12-14T00:00:00Z", desk.ActionCreateTask, "tui", "n") // older time, written after
	next := e.read(app.LocalActivityInput{After: after(p.NextAfter)})
	if !slices.Equal(seqs(next), []int64{late}) {
		t.Fatalf("after next_after: %v", seqs(next))
	}
	// more than limit since: next_after is the last returned
	b := e.put("2026-12-16T00:00:00Z", desk.ActionCreateTask, "tui", "n")
	c := e.put("2026-12-16T00:00:01Z", desk.ActionCreateTask, "tui", "n")
	p = e.read(app.LocalActivityInput{Since: &since, Limit: 2})
	if !slices.Equal(seqs(p), []int64{b, half}) || !p.HasMore || p.NextAfter != b {
		t.Fatalf("since, limit 2: %+v", p)
	}
	p = e.read(app.LocalActivityInput{After: after(p.NextAfter), Limit: 2})
	if !slices.Equal(seqs(p), []int64{c}) {
		t.Fatalf("after since's next_after: %+v", p)
	}
}

// 6c, 7, 5.1: what an item says: op as recorded, the one gid by its kind, by cut to 64
// characters; never the name.
func TestLocalActivityItems(t *testing.T) {
	e := newActEnv(t)
	long := desk.ByMCPClient(strings.Repeat("長", 100))
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := e.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	ins := `INSERT INTO desk_activity(at, by, action, target_gid, project_gid, name) VALUES(?, ?, ?, ?, ?, 'NAME-MARK')`
	exec(ins, actAt, long, "add_comment", "1209876543210", "")
	exec(ins, actAt, "tui", "create_section", "desk:s", "desk:p")
	exec(ins, actAt, "cli", "update_project", "desk:p", "desk:p")
	exec(ins, actAt, "system", "made_up", "desk:x", "desk:p")
	p := e.read(app.LocalActivityInput{})
	// (rows written as before migration 39: their projects are [project_gid], design 12 章 8)
	want := []app.LocalActivityItem{
		{Seq: 4, At: actAt, By: "system", Op: "made_up", TaskGID: "desk:x", ProjectGID: "desk:p", ProjectGIDs: []string{"desk:p"}},
		{Seq: 3, At: actAt, By: "cli", Op: "update_project", ProjectGID: "desk:p", ProjectGIDs: []string{"desk:p"}},
		{Seq: 2, At: actAt, By: "tui", Op: "create_section", SectionGID: "desk:s", ProjectGID: "desk:p", ProjectGIDs: []string{"desk:p"}},
		{Seq: 1, At: actAt, By: string([]rune(long)[:64]), Op: "add_comment", TaskGID: "1209876543210", ProjectGIDs: []string{}},
	}
	if !reflect.DeepEqual(p.Items, want) {
		t.Fatalf("items\n%+v\nwant\n%+v", p.Items, want)
	}
	if n := utf8.RuneCountInString(p.Items[3].By); n != 64 || !utf8.ValidString(p.Items[3].By) {
		t.Fatalf("by of %d characters", n)
	}
	b, _ := json.Marshal(p)
	if strings.Contains(string(b), "NAME-MARK") || strings.Contains(string(b), `"name"`) {
		t.Fatalf("the name is out: %s", b)
	}
	if !strings.Contains(string(b), `"seq":2,"at":"`+actAt+`","by":"tui","op":"create_section","section_gid":"desk:s","project_gid":"desk:p","project_gids":["desk:p"]`) {
		t.Fatalf("json: %s", b)
	}
}

// Issue #292 (design 3.1・12 章 7): an approval's row gives its id, kind, task, where it
// went and its projects; not its summary (the name) nor any project_gid.
func TestLocalActivityApprovalItem(t *testing.T) {
	e := newActEnv(t)
	if _, err := e.db.Exec(`INSERT INTO desk_activity(at, by, action, target_gid, project_gid, name, project_gids, sent_to,
		approval_id, approval_kind) VALUES(?, 'tui', 'approval_sent', 'desk:t', '', 'SUMMARY-MARK', '["desk:p","1201"]', '777',
		'apv_abcdefghijklmnopqrst', 'send_to_asana')`, actAt); err != nil {
		t.Fatal(err)
	}
	p := e.read(app.LocalActivityInput{})
	want := []app.LocalActivityItem{{Seq: 1, At: actAt, By: "tui", Op: "approval_sent", ApprovalID: "apv_abcdefghijklmnopqrst",
		Kind: "send_to_asana", TaskGID: "desk:t", SentTo: "777", ProjectGIDs: []string{"desk:p", "1201"}}}
	if !reflect.DeepEqual(p.Items, want) {
		t.Fatalf("items\n%+v\nwant\n%+v", p.Items, want)
	}
	b, _ := json.Marshal(p)
	if strings.Contains(string(b), "SUMMARY-MARK") || strings.Contains(string(b), `"project_gid"`) {
		t.Fatalf("json: %s", b)
	}
}

// 8: wrong input is refused before anything is read; no desk is no rows.
func TestLocalActivityInput(t *testing.T) {
	now := time.Now()
	q := app.Query{}
	for _, in := range []app.LocalActivityInput{
		{Limit: 0}, {Limit: 501}, {Limit: -1},
		{After: after(-1), Limit: 1},
		{After: after(0), Since: &now, Limit: 1},
	} {
		if _, err := q.LocalActivity(context.Background(), in); err == nil {
			t.Errorf("%+v accepted", in)
		} else if msg := i18n.Message(i18n.En, err); msg == "" {
			t.Errorf("%+v: no message", in)
		}
	}
	if _, err := app.ParseLocalActivitySince("yesterday"); err == nil {
		t.Error("since yesterday accepted")
	}
	if got, err := app.ParseLocalActivitySince("2026-12-15T09:00:00.5+09:00"); err != nil || !got.Equal(time.Date(2026, 12, 15, 0, 0, 0, 500_000_000, time.UTC)) {
		t.Errorf("since = %v, %v", got, err)
	}
	p, err := q.LocalActivity(context.Background(), app.LocalActivityInput{After: after(5), Limit: 500})
	if err != nil || p.Items == nil || len(p.Items) != 0 || p.NextAfter != 0 {
		t.Fatalf("no desk: %+v, %v", p, err)
	}
	var e *i18n.Error
	_, err = q.LocalActivity(context.Background(), app.LocalActivityInput{Limit: 0})
	if !errors.As(err, &e) {
		t.Errorf("not an i18n error: %v", err)
	}
}

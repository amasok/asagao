package app_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
)

// Issue #267 attack tests (design 9 章).

// since is strict (an equal time is not after), compares offsets as times, and an empty
// store or no match gives next_after = the newest seq (0 when none).
func TestAttackLocalActivitySinceBoundaries(t *testing.T) {
	e := newActEnv(t)
	if p := e.read(app.LocalActivityInput{Since: ptrTime(time.Unix(0, 0))}); p.NextAfter != 0 || len(p.Items) != 0 || p.Gap {
		t.Fatalf("empty store: %+v", p)
	}
	eq := e.put("2026-12-15T00:00:00Z", desk.ActionCreateTask, "tui", "n")
	off := e.put("2026-12-15T09:00:00.000000001+09:00", desk.ActionCreateTask, "tui", "n") // 1ns after eq
	bad := e.put("not a time", desk.ActionCreateTask, "tui", "n")
	since := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	p := e.read(app.LocalActivityInput{Since: &since})
	if !slices.Equal(seqs(p), []int64{off}) {
		t.Fatalf("since == eq: %v (eq %d, off %d)", seqs(p), eq, off)
	}
	if p.NextAfter != bad {
		t.Fatalf("next_after %d, want the newest seq %d (a row with an unreadable time counts)", p.NextAfter, bad)
	}
	// no row after
	future := since.Add(24 * time.Hour)
	p = e.read(app.LocalActivityInput{Since: &future})
	if len(p.Items) != 0 || p.Items == nil || p.NextAfter != bad || p.HasMore {
		t.Fatalf("future since: %+v", p)
	}
	// exactly limit matches: no more, next_after still the newest seq in the store
	old := since.Add(-time.Hour)
	late := e.put("2020-01-01T00:00:00Z", desk.ActionCreateTask, "tui", "n")
	p = e.read(app.LocalActivityInput{Since: &old, Limit: 2})
	if len(p.Items) != 2 || p.HasMore || p.NextAfter != late {
		t.Fatalf("since, exactly limit: %+v (want next_after %d)", p, late)
	}
}

func ptrTime(t time.Time) *time.Time { return &t }

// Since never reports a gap, even when rows were dropped.
func TestAttackLocalActivitySinceNoGap(t *testing.T) {
	e := newActEnv(t)
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	g, err := e.st.DeskCreateTask(e.ctx, desk.NewTask{Name: "t"}, desk.ByTUI, now)
	if err != nil {
		t.Fatal(err)
	}
	for i := range desk.ActivityKept + 5 {
		n := "x" + strings.Repeat("y", i%3)
		if _, err := e.st.DeskUpdateTask(e.ctx, g, desk.TaskChanges{Name: &n}, desk.ByTUI, now.Add(time.Duration(i+1)*time.Second), nil); err != nil {
			t.Fatal(err)
		}
	}
	since := now.Add(-time.Hour)
	p := e.read(app.LocalActivityInput{Since: &since, Limit: app.LocalActivityMaxLimit})
	if p.Gap || len(p.Items) != desk.ActivityKept || p.HasMore {
		t.Fatalf("since with rows dropped: gap %v, %d items, more %v", p.Gap, len(p.Items), p.HasMore)
	}
}

// after == the dropped mark is not a gap, after == newest is not, after > newest is (from 0),
// and after 0 with nothing dropped is not.
func TestAttackLocalActivityGapEdges(t *testing.T) {
	e := newActEnv(t)
	for range 3 {
		e.put(actAt, desk.ActionCreateTask, "tui", "n")
	}
	if p := e.read(app.LocalActivityInput{After: after(0)}); p.Gap || len(p.Items) != 3 {
		t.Fatalf("after 0, nothing dropped: %+v", p)
	}
	if p := e.read(app.LocalActivityInput{After: after(3)}); p.Gap || p.NextAfter != 3 {
		t.Fatalf("after newest: %+v", p)
	}
	if p := e.read(app.LocalActivityInput{After: after(4)}); !p.Gap || p.NextAfter != 3 || len(p.Items) != 3 {
		t.Fatalf("after newest+1: %+v", p)
	}
	// a key that says rows up to 2 are gone: after 2 is fine, after 1 is a gap
	if _, err := e.db.Exec(`INSERT INTO desk_meta(key, value) VALUES('activity_dropped', '2')`); err != nil {
		t.Fatal(err)
	}
	if p := e.read(app.LocalActivityInput{After: after(2)}); p.Gap {
		t.Fatalf("after == dropped: gap")
	}
	if p := e.read(app.LocalActivityInput{After: after(1)}); !p.Gap {
		t.Fatalf("after < dropped: no gap")
	}
	// the key beyond the newest is a recreated store only when after > newest; a key alone
	// does not make the no-argument read a gap
	if p := e.read(app.LocalActivityInput{}); p.Gap {
		t.Fatalf("no argument: gap")
	}
}

// A store from before the key: the sends kept aside do not make a gap (design 2.3).
func TestAttackLocalActivityNoKeySendsDoNotGap(t *testing.T) {
	e := newActEnv(t)
	now := "2026-12-15T00:00:00Z"
	e.put(now, desk.ActionSendCommentAuto, "mcp:x", "") // 1: kept send
	for range 2 {
		e.put(now, desk.ActionCreateTask, "tui", "n") // 2, 3
	}
	if p := e.read(app.LocalActivityInput{After: after(1)}); p.Gap {
		t.Fatalf("rows after 1 were all kept: gap")
	}
	// (after 0 with the first row a send is gap: true by the fallback, MIN(non-send id)-1 = 1;
	// design 2.3 calls it "about" for a store from before the key, so it is not asserted.)
}

// by: exactly 64 stays, 65 is cut, an empty by is left out, a multi-byte name is cut on a
// character boundary, and an invalid byte does not break the JSON.
func TestAttackLocalActivityByCut(t *testing.T) {
	e := newActEnv(t)
	by64 := strings.Repeat("a", 64)
	by65 := strings.Repeat("b", 65)
	e.put(actAt, desk.ActionCreateTask, by64, "")
	e.put(actAt, desk.ActionCreateTask, by65, "")
	e.put(actAt, desk.ActionCreateTask, "", "")
	e.put(actAt, desk.ActionCreateTask, strings.Repeat("😀", 64), "")
	e.put(actAt, desk.ActionCreateTask, strings.Repeat("😀", 65), "")
	e.put(actAt, desk.ActionCreateTask, "mcp:"+strings.Repeat("\xff", 70), "")
	p := e.read(app.LocalActivityInput{})
	got := map[int64]string{}
	for _, it := range p.Items {
		got[it.Seq] = it.By
	}
	if got[1] != by64 || got[2] != by65[:64] || got[3] != "" {
		t.Fatalf("by: %q %q %q", got[1], got[2], got[3])
	}
	if n := utf8.RuneCountInString(got[4]); n != 64 || got[4] != strings.Repeat("😀", 64) {
		t.Fatalf("64 emoji: %d runes", n)
	}
	if n := utf8.RuneCountInString(got[5]); n != 64 {
		t.Fatalf("65 emoji: %d runes", n)
	}
	if !utf8.ValidString(got[5]) {
		t.Fatal("cut in the middle of a character")
	}
	b, err := json.Marshal(p)
	if err != nil || !json.Valid(b) {
		t.Fatalf("json: %v %s", err, b)
	}
	var back app.LocalActivityPage
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	for _, it := range back.Items {
		if utf8.RuneCountInString(it.By) > 64 {
			t.Fatalf("by of %d runes after JSON", utf8.RuneCountInString(it.By))
		}
	}
	// an empty by is out of the JSON
	if strings.Contains(string(b), `"by":""`) {
		t.Fatalf("empty by in JSON: %s", b)
	}
}

// No name nor text through any path: the project rows with an empty target, a restore of
// a project, a named thread row; the JSON has no field for them.
func TestAttackLocalActivityNoNameAnywhere(t *testing.T) {
	e := newActEnv(t)
	ins := `INSERT INTO desk_activity(at, by, action, target_gid, project_gid, name) VALUES(?, 'tui', ?, ?, ?, 'SECRET-NAME')`
	for _, r := range [][3]string{
		{"create_project", "", "desk:p"},
		{"restore", "desk:p", "desk:p"},
		{"restore", "desk:t", "desk:p"},
		{"delete_comment", "1209", ""},
		{"move_section", "desk:s", "desk:p"},
		{"send_comment_auto", "1209", ""},
	} {
		if _, err := e.db.Exec(ins, actAt, r[0], r[1], r[2]); err != nil {
			t.Fatal(err)
		}
	}
	p := e.read(app.LocalActivityInput{})
	b, _ := json.Marshal(p)
	if strings.Contains(string(b), "SECRET") || strings.Contains(string(b), "name") {
		t.Fatalf("name out: %s", b)
	}
	byOp := map[string]app.LocalActivityItem{}
	for _, it := range p.Items {
		byOp[it.Op+"|"+it.TaskGID+it.ProjectGID+it.SectionGID] = it
	}
	if it := p.Items[5]; it.Op != "create_project" || it.ProjectGID != "desk:p" || it.TaskGID != "" {
		t.Fatalf("create_project with an empty target: %+v", it)
	}
	if it := p.Items[4]; it.ProjectGID != "desk:p" || it.TaskGID != "" {
		t.Fatalf("restore of a project: %+v", it)
	}
	if it := p.Items[3]; it.TaskGID != "desk:t" || it.ProjectGID != "desk:p" {
		t.Fatalf("restore of a task: %+v", it)
	}
	if it := p.Items[1]; it.SectionGID != "desk:s" || it.TaskGID != "" {
		t.Fatalf("move_section: %+v", it)
	}
}

// The limits themselves are accepted; errors read nothing even with a desk; an error and
// both set do not depend on the order checked.
func TestAttackLocalActivityLimitEdges(t *testing.T) {
	e := newActEnv(t)
	e.put(actAt, desk.ActionCreateTask, "tui", "n")
	for _, l := range []int{1, 2, 499, 500} {
		if _, err := e.q.LocalActivity(e.ctx, app.LocalActivityInput{Limit: l}); err != nil {
			t.Errorf("limit %d refused: %v", l, err)
		}
	}
	for _, l := range []int{0, -1, 501, 1 << 30} {
		if _, err := e.q.LocalActivity(e.ctx, app.LocalActivityInput{Limit: l}); err == nil {
			t.Errorf("limit %d accepted", l)
		}
	}
	now := time.Now()
	if _, err := e.q.LocalActivity(e.ctx, app.LocalActivityInput{After: after(-1), Since: &now, Limit: 1}); err == nil {
		t.Error("negative after with since accepted")
	}
	if _, err := e.q.LocalActivity(e.ctx, app.LocalActivityInput{After: after(-1 << 62), Limit: 1}); err == nil {
		t.Error("very negative after accepted")
	}
	if p, err := e.q.LocalActivity(e.ctx, app.LocalActivityInput{After: after(1<<63 - 1), Limit: 1}); err != nil || !p.Gap || len(p.Items) != 1 {
		t.Errorf("after MaxInt64: %+v, %v", p, err)
	}
	for _, s := range []string{"", "2026-12-15", "2026-12-15 00:00:00", "1e3", "2026-12-15T00:00:00"} {
		if _, err := app.ParseLocalActivitySince(s); err == nil {
			t.Errorf("since %q accepted", s)
		}
	}
	for _, s := range []string{"2026-12-15T00:00:00Z", "2026-12-15T00:00:00.123456789Z", "2026-12-15T00:00:00+09:00"} {
		if _, err := app.ParseLocalActivitySince(s); err != nil {
			t.Errorf("since %q refused: %v", s, err)
		}
	}
}

// With no argument and more than limit rows, items are the newest `limit`, next_after is the
// newest seq, has_more is false (the watcher goes on from there).
func TestAttackLocalActivityNoArgumentWindow(t *testing.T) {
	e := newActEnv(t)
	var ids []int64
	for range 6 {
		ids = append(ids, e.put(actAt, desk.ActionCreateTask, "tui", "n"))
	}
	p := e.read(app.LocalActivityInput{Limit: 4})
	if !slices.Equal(seqs(p), []int64{ids[5], ids[4], ids[3], ids[2]}) || p.NextAfter != ids[5] || p.HasMore || p.Gap {
		t.Fatalf("%+v", p)
	}
	if p := e.read(app.LocalActivityInput{Limit: 6}); len(p.Items) != 6 {
		t.Fatalf("limit == rows: %+v", p)
	}
	if p := e.read(app.LocalActivityInput{Limit: 1}); !slices.Equal(seqs(p), []int64{ids[5]}) {
		t.Fatalf("limit 1: %+v", p)
	}
}

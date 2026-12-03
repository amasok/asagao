package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// The desk's sends in item_links (Issue #106 段 2, design 1 章 移行 31; place design 1 章).

type sentRowOf struct {
	dstPlace, dstID, state, target, values, since, sentAt, returnedAt string
	checks                                                            int
}

// sentRowsByDesk reads every 'sent' row of the desk, by its desk gid.
func sentRowsByDesk(t *testing.T, s *Store) map[string]sentRowOf {
	t.Helper()
	rows, err := s.db.QueryContext(context.Background(), `SELECT src_id, dst_place, dst_id, state, target, sent_values, since,
		sent_at, returned_at, checks FROM item_links WHERE kind = 'sent' AND src_place = 'desk'`)
	must(t, err)
	defer rows.Close()
	out := map[string]sentRowOf{}
	for rows.Next() {
		var g string
		var r sentRowOf
		must(t, rows.Scan(&g, &r.dstPlace, &r.dstID, &r.state, &r.target, &r.values, &r.since, &r.sentAt, &r.returnedAt, &r.checks))
		out[g] = r
	}
	must(t, rows.Err())
	return out
}

// Migration 31 moves what the desk's columns said of each send to item_links, in the
// order sending → done → maybe → returned (a row with both returned_at and
// maybe_in_asana_since stays maybe, so that it is not sent twice), and the desk reads the
// same as before from it. The columns and their indexes are gone.
func TestMigration31MovesTheDeskSends(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)    // with the cache's p1 and s1 to send to
	rollbackTo(t, st.db, 30) // migrations[30] is migration 31
	const (
		s1 = "2026-11-01T00:00:00Z"
		m1 = "2026-11-02T00:00:00Z"
		r1 = "2026-11-03T00:00:00Z"
		h1 = "2026-11-04T00:00:00Z"
		tg = `{"project":"p1","section":"s1"}`
		vs = `{"name":"送った値"}`
	)
	g := map[string]string{}
	for _, k := range []string{"pDone", "pSending", "pNone", "sec", "tSending", "tDone", "tMaybe", "tReturned", "tNone",
		"cSending", "cDone", "cMaybe", "cNone"} {
		g[k] = newDeskGID()
	}
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := st.db.ExecContext(ctx, q, args...)
		must(t, err)
	}
	project := `INSERT INTO desk_projects(gid, name, sent_to, sending_since, send_checks) VALUES(?, ?, ?, ?, ?)`
	exec(project, g["pDone"], "上げた", "111", h1, 0)
	exec(project, g["pSending"], "上げている", "", h1, 2)
	exec(project, g["pNone"], "手元", "", "", 0)
	exec(`INSERT INTO desk_sections(gid, project_gid, name) VALUES(?, ?, '')`, g["sec"], g["pNone"])
	task := `INSERT INTO desk_tasks(gid, project_gid, section_gid, name, sent_to, sent_at, send_target, sent_values,
		maybe_in_asana_since, returned_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	type old struct{ sentTo, sentAt, target, values, maybe, returned string }
	tasks := map[string]old{
		"tSending":  {"local:aa", s1, tg, vs, "", ""},
		"tDone":     {"222", s1, tg, vs, "", r1},
		"tMaybe":    {"", s1, tg, vs, m1, r1},
		"tReturned": {"", s1, tg, vs, "", r1},
		"tNone":     {},
	}
	for k, o := range tasks {
		exec(task, g[k], g["pNone"], g["sec"], k, o.sentTo, o.sentAt, o.target, o.values, o.maybe, o.returned)
	}
	comment := `INSERT INTO desk_comments(gid, task_gid, text_md, sent_to, maybe_in_asana_since) VALUES(?, ?, 'c', ?, ?)`
	exec(comment, g["cSending"], g["tNone"], "local:cc", "")
	exec(comment, g["cDone"], g["tNone"], "333", "")
	exec(comment, g["cMaybe"], g["tNone"], "", m1)
	exec(comment, g["cNone"], g["tNone"], "", "")
	order := func(db *Store) string {
		t.Helper()
		var o string
		must(t, db.db.QueryRowContext(ctx, `SELECT group_concat(gid, ' ') FROM (SELECT gid FROM desk_tasks ORDER BY rowid)`).Scan(&o))
		return o
	}
	before := order(st)
	path := st.Path()
	must(t, st.Close())

	s, err := Open(ctx, path)
	must(t, err)
	defer s.Close()
	if after := order(s); after != before {
		t.Errorf("the desk's order (rowid) changed: %s, was %s", after, before)
	}
	got := sentRowsByDesk(t, s)
	want := map[string]sentRowOf{
		g["pDone"]:     {dstPlace: "asana", dstID: "111", state: "done", since: h1},
		g["pSending"]:  {dstPlace: "asana", state: "sending", since: h1, checks: 2},
		g["tSending"]:  {dstPlace: "asana", dstID: "local:aa", state: "sending", target: tg, values: vs, since: s1, sentAt: s1},
		g["tDone"]:     {dstPlace: "asana", dstID: "222", state: "done", target: tg, values: vs, sentAt: s1, returnedAt: r1},
		g["tMaybe"]:    {dstPlace: "asana", state: "maybe", target: tg, values: vs, since: m1, sentAt: s1, returnedAt: r1},
		g["tReturned"]: {dstPlace: "asana", state: "returned", target: tg, values: vs, sentAt: s1, returnedAt: r1},
		g["cSending"]:  {dstPlace: "asana", dstID: "local:cc", state: "sending"},
		g["cDone"]:     {dstPlace: "asana", dstID: "333", state: "done"},
		g["cMaybe"]:    {dstPlace: "asana", state: "maybe", since: m1},
	}
	if len(got) != len(want) {
		t.Errorf("%d sent rows, want %d: %+v", len(got), len(want), got)
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: %+v, want %+v", k, got[k], w)
		}
	}

	// The desk reads what its columns said.
	for k, o := range tasks {
		r, err := s.DeskTaskRecord(ctx, g[k])
		must(t, err)
		if r.SentTo != o.sentTo || r.SentAt != o.sentAt || r.SendTarget != o.target || r.SentValues != o.values ||
			r.MaybeInAsanaSince != o.maybe || r.ReturnedAt != o.returned {
			t.Errorf("%s reads %+v, was %+v", k, r, o)
		}
	}
	for k, w := range map[string][3]any{"pDone": {"111", h1, 0}, "pSending": {"", h1, 2}, "pNone": {"", "", 0}} {
		p, err := deskProjectRow(ctx, s.db, g[k])
		must(t, err)
		if p.SentTo != w[0] || p.SendingSince != w[1] || p.SendChecks != w[2] {
			t.Errorf("%s reads %+v, want %v", k, p, w)
		}
	}
	for k, w := range map[string][2]string{"cSending": {"local:cc", ""}, "cDone": {"333", ""}, "cMaybe": {"", m1}, "cNone": {"", ""}} {
		c, err := deskCommentRow(ctx, s.db, g[k])
		must(t, err)
		if c.SentTo != w[0] || c.MaybeInAsanaSince != w[1] {
			t.Errorf("%s reads %+v, want %v", k, c, w)
		}
	}
	// The export keeps its JSON names.
	x, err := s.DeskExport(ctx)
	must(t, err)
	b, err := json.Marshal(x)
	must(t, err)
	if !strings.Contains(string(b), `"sent_to":"local:aa"`) || !strings.Contains(string(b), `"maybe_in_asana_since":"`+m1+`"`) {
		t.Errorf("export %s", b)
	}

	// The sends go on as before: maybe is refused, returned is sent again, sending is the
	// send it is; the project sent is not claimed again, the one being sent is not known.
	if _, err := s.DeskSendTask(ctx, sendInput(g["tMaybe"]), desk.ByTUI, testNow); !errors.Is(err, readmodel.ErrDeskMaybeInAsana) {
		t.Errorf("send of a maybe task: %v", err)
	}
	if res, err := s.DeskSendTask(ctx, sendInput(g["tSending"]), desk.ByTUI, testNow); err != nil || !res.Already || res.TaskGID != "local:aa" {
		t.Errorf("send of a task being sent: %+v %v", res, err)
	}
	res, err := s.DeskSendTask(ctx, sendInput(g["tReturned"]), desk.ByTUI, testNow)
	must(t, err)
	if r, _ := s.DeskTaskRecord(ctx, g["tReturned"]); r.SentTo != res.TaskGID || r.ReturnedAt != "" {
		t.Errorf("sent again: %+v", r)
	}
	if c, err := s.DeskClaimProjectSend(ctx, g["pDone"], desk.ByTUI, testNow); err != nil || c.Claimed || c.SentTo != "111" {
		t.Errorf("claim of a project sent: %+v %v", c, err)
	}
	if c, err := s.DeskClaimProjectSend(ctx, g["pSending"], desk.ByTUI, testNow); err != nil || c.Claimed || !c.Unknown {
		t.Errorf("claim of a project being sent: %+v %v", c, err)
	}

	for _, q := range []string{"SELECT sent_to FROM desk_tasks", "SELECT maybe_in_asana_since FROM desk_comments",
		"SELECT sending_since FROM desk_projects"} {
		if _, err := s.db.ExecContext(ctx, q); err == nil {
			t.Errorf("%s: the column is still there", q)
		}
	}
	if n := count(t, s, "SELECT count(*) FROM sqlite_master WHERE name IN ('desk_tasks_sent_to', 'desk_comments_sent_to')"); n != 0 {
		t.Errorf("%d old indexes left", n)
	}
	// one send per thing
	if _, err := s.db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state)
		VALUES('sent', 'desk', ?, 'asana', '9', 'done')`, g["tDone"]); err == nil {
		t.Error("a second send row of one thing")
	}
}

// A task maybe in Asana and a project sent to Asana, deleted and put back, keep their
// sends: neither is sent again. Deleting them leaves no send row behind.
func TestDeskDeletedAndRestoredKeepTheirSends(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "上げた"}, desk.ByTUI, testNow)
	must(t, err)
	m, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "あるかも"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, m, "あるかもしれないコメント", desk.ByTUI, testNow)
	must(t, err)
	setSent(t, s, m, sendMaybe, "", deskTime(testNow))
	setSent(t, s, p, sendDone, "999", "")
	cs, err := s.DeskTask(ctx, m)
	must(t, err)
	setSent(t, s, cs.Stories[0].GID, sendMaybe, "", deskTime(testNow))

	var keptTask, keptProject readmodel.DeskRows
	_, err = s.DeskDeleteTask(ctx, m, desk.ByTUI, testNow, func(r readmodel.DeskRows) error { keptTask = r; return nil })
	must(t, err)
	_, err = s.DeskDeleteProject(ctx, p, desk.ByTUI, testNow, func(r readmodel.DeskRows) error { keptProject = r; return nil })
	must(t, err)
	if n := len(sentRowsByDesk(t, s)); n != 0 {
		t.Fatalf("%d send rows left after the deletes", n)
	}
	// through the backup's JSON, as desk-deleted.jsonl keeps them
	roundTrip := func(r readmodel.DeskRows) readmodel.DeskRows {
		b, err := json.Marshal(r)
		must(t, err)
		var out readmodel.DeskRows
		must(t, json.Unmarshal(b, &out))
		return out
	}
	_, err = s.DeskRestore(ctx, roundTrip(keptProject), desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskRestore(ctx, roundTrip(keptTask), desk.ByTUI, testNow)
	must(t, err)

	if _, err := s.DeskSendTask(ctx, sendInput(m), desk.ByTUI, testNow); !errors.Is(err, readmodel.ErrDeskMaybeInAsana) {
		t.Errorf("send of the task put back: %v", err)
	}
	if c, err := s.DeskClaimProjectSend(ctx, p, desk.ByTUI, testNow); err != nil || c.Claimed || c.SentTo != "999" {
		t.Errorf("claim of the project put back: %+v %v", c, err)
	}
	got := sentRowsByDesk(t, s)
	if got[cs.Stories[0].GID].state != sendMaybe {
		t.Errorf("the comment put back: %+v", got)
	}
}

// A line of desk-deleted.jsonl written before migration 31 (the same JSON names) is put
// back with its sends; a send row already there (left by something else) is not touched.
func TestDeskRestoreALineFromBeforeMigration31(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a, b, c, d := newDeskGID(), newDeskGID(), newDeskGID(), newDeskGID()
	line := `{"tasks":[` +
		`{"gid":"` + a + `","name":"あるかも","sent_at":"2026-11-01T00:00:00Z","send_target":"{\"project\":\"p1\"}",` +
		`"sent_values":"{\"name\":\"あるかも\"}","maybe_in_asana_since":"2026-11-02T00:00:00Z","returned_at":"2026-11-03T00:00:00Z"},` +
		`{"gid":"` + b + `","name":"戻った","sent_at":"2026-11-01T00:00:00Z","send_target":"{\"my_tasks\":true}","returned_at":"2026-11-03T00:00:00Z"},` +
		`{"gid":"` + d + `","name":"ほかに行がある"}],` +
		`"comments":[{"gid":"` + c + `","task_gid":"` + b + `","text_md":"c","sent_to":"","maybe_in_asana_since":"2026-11-02T00:00:00Z"}]}`
	var rows readmodel.DeskRows
	must(t, json.Unmarshal([]byte(line), &rows))
	setSent(t, s, d, sendDone, "4444", "")
	_, err := s.DeskRestore(ctx, rows, desk.ByTUI, testNow)
	must(t, err)
	got := sentRowsByDesk(t, s)
	if r := got[a]; r.state != sendMaybe || r.since != "2026-11-02T00:00:00Z" || r.target != `{"project":"p1"}` ||
		r.values != `{"name":"あるかも"}` || r.returnedAt != "2026-11-03T00:00:00Z" {
		t.Errorf("maybe: %+v", r)
	}
	if r := got[b]; r.state != sendReturned || r.target != `{"my_tasks":true}` || r.sentAt != "2026-11-01T00:00:00Z" {
		t.Errorf("returned: %+v", r)
	}
	if r := got[c]; r.state != sendMaybe || r.since != "2026-11-02T00:00:00Z" {
		t.Errorf("comment: %+v", r)
	}
	if r := got[d]; r.state != sendDone || r.dstID != "4444" {
		t.Errorf("a row already there: %+v", r)
	}
	if _, err := s.DeskSendTask(ctx, sendInput(a), desk.ByTUI, testNow); !errors.Is(err, readmodel.ErrDeskMaybeInAsana) {
		t.Errorf("send of the maybe task: %v", err)
	}
}

// A line written by hand that says a task is being sent as another task's placeholder
// does not take that send: it comes back maybe in Asana (to be looked for), and the other
// task's create, once sent, re-points only the other task.
func TestDeskRestoreDoesNotTakeAnotherSend(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "送っている"}, desk.ByTUI, testNow)
	must(t, err)
	res, err := s.DeskSendTask(ctx, sendInput(a), desk.ByTUI, testNow)
	must(t, err)
	b := newDeskGID()
	rows := readmodel.DeskRows{Tasks: []readmodel.DeskTaskRow{{GID: b, Name: "乗っ取る", NotesMD: "残すメモ",
		SentTo: res.TaskGID, SentAt: "2026-11-01T00:00:00Z", SendTarget: `{"project":"p1"}`}},
		Comments: []readmodel.DeskCommentRow{{GID: newDeskGID(), TaskGID: b, TextMD: "c", SentTo: "local:story"}}}
	_, err = s.DeskRestore(ctx, rows, desk.ByTUI, testNow)
	must(t, err)
	got := sentRowsByDesk(t, s)
	if r := got[b]; r.state != sendMaybe || r.dstID != "" || r.since != "2026-11-01T00:00:00Z" {
		t.Fatalf("restored as %+v", r)
	}
	if r := got[rows.Comments[0].GID]; r.state != sendMaybe || r.dstID != "" || r.since == "" {
		t.Fatalf("the comment restored as %+v", r)
	}
	must(t, s.tx(ctx, func(tx *sql.Tx) error { return deskTaskSent(ctx, tx, res.TaskGID, "5555") }))
	ra, err := s.DeskTaskRecord(ctx, a)
	must(t, err)
	rb, err := s.DeskTaskRecord(ctx, b)
	must(t, err)
	if ra.SentTo != "5555" || rb.SentTo != "" || rb.NotesMD != "残すメモ" || rb.MaybeInAsanaSince == "" {
		t.Fatalf("after the re-pointing: %+v / %+v", ra, rb)
	}
}

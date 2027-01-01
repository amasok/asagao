package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests of the desk's sends in item_links (Issue #106 段 2, migration 31).

// seedV30 turns the store (just made, with the cache's p1 and s1) into one at version 30
// holding a desk task, comment and project in each state of send, and returns their gids
// by name.
func seedV30(t *testing.T, st *Store) map[string]string {
	t.Helper()
	ctx := context.Background()
	rollbackTo(t, st.db, 30)
	g := map[string]string{}
	for _, k := range []string{"pDone", "pDoneShown", "pSending", "pNone", "sec", "tSending", "tDone", "tMaybe", "tReturned",
		"tNone", "tShownInDone", "cSending", "cDone", "cMaybe", "cNone"} {
		g[k] = newDeskGID()
	}
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := st.db.ExecContext(ctx, q, args...)
		must(t, err)
	}
	const (
		at = "2026-11-01T00:00:00Z"
		m1 = "2026-11-02T00:00:00Z"
		r1 = "2026-11-03T00:00:00Z"
		tg = `{"project":"p1","section":"s1"}`
	)
	project := `INSERT INTO desk_projects(gid, name, sent_to, sending_since, send_checks) VALUES(?, ?, ?, ?, ?)`
	exec(project, g["pDone"], "pDone", "111", at, 0)
	exec(project, g["pDoneShown"], "pDoneShown", "112", "", 0)
	exec(project, g["pSending"], "pSending", "", at, 3)
	exec(project, g["pNone"], "pNone", "", "", 0)
	exec(`INSERT INTO desk_sections(gid, project_gid, name) VALUES(?, ?, '')`, g["sec"], g["pNone"])
	task := `INSERT INTO desk_tasks(gid, project_gid, section_gid, name, sent_to, sent_at, send_target, sent_values,
		maybe_in_asana_since, returned_at, completed) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	for k, o := range map[string][]any{
		"tSending":     {"local:aa", at, tg, `{}`, "", "", 0},
		"tDone":        {"222", at, tg, `{}`, "", r1, 0},
		"tMaybe":       {"", at, tg, `{}`, m1, r1, 1},
		"tReturned":    {"", at, tg, `{}`, "", r1, 0},
		"tNone":        {"", "", "", "", "", "", 0},
		"tShownInDone": {"local:bb", at, tg, `{}`, "", "", 1},
	} {
		proj := g["pNone"]
		if k == "tShownInDone" {
			proj = g["pDoneShown"]
		}
		exec(task, append([]any{g[k], proj, g["sec"], k}, o...)...)
	}
	comment := `INSERT INTO desk_comments(gid, task_gid, text_md, sent_to, maybe_in_asana_since) VALUES(?, ?, 'c', ?, ?)`
	exec(comment, g["cSending"], g["tNone"], "local:cc", "")
	exec(comment, g["cDone"], g["tNone"], "333", "")
	exec(comment, g["cMaybe"], g["tNone"], "", m1)
	exec(comment, g["cNone"], g["tNone"], "", "")
	return g
}

func versionOf(t *testing.T, db *sql.DB) int {
	t.Helper()
	var v int
	must(t, db.QueryRow("PRAGMA user_version").Scan(&v))
	return v
}

func hasColumn(t *testing.T, db *sql.DB, table, col string) bool {
	t.Helper()
	rows, err := db.Query("SELECT name FROM pragma_table_info(?)", table)
	must(t, err)
	defer rows.Close()
	for rows.Next() {
		var n string
		must(t, rows.Scan(&n))
		if n == col {
			return true
		}
	}
	must(t, rows.Err())
	return false
}

// A failure at any statement of migration 31 leaves the version, the columns, their
// indexes and their data as they were, and nothing in item_links: migrating again with
// the right statements then gives the same result as one run.
func TestMigration31FailureAtAnyStatementKeepsTheStore(t *testing.T) {
	ctx := context.Background()
	t.Setenv(SkipMigrationBackupEnv, "1")
	real := migrations[30]
	stmts := strings.Split(strings.TrimSpace(real), ";\n")
	if len(stmts) < 20 {
		t.Fatalf("migration 31 split into %d statements", len(stmts))
	}
	old := migrations
	t.Cleanup(func() { migrations = old })
	for i := 0; i <= len(stmts); i++ {
		// every few statements, and the last ones (the drops): each try makes a store
		if i%4 != 0 && i < len(stmts)-3 {
			continue
		}
		st := newTestStore(t)
		g := seedV30(t, st)
		path := st.Path()
		must(t, st.Close())

		broken := slices.Clone(stmts)
		broken = slices.Insert(broken, i, "INSERT INTO no_such_table VALUES(1)")
		migrations = slices.Clone(old)
		migrations[30] = strings.Join(broken, ";\n") + ";"
		if _, err := Open(ctx, path); err == nil {
			t.Fatalf("failure before statement %d: Open succeeded", i)
		}
		migrations = old

		db, err := sql.Open("sqlite", path)
		must(t, err)
		if v := versionOf(t, db); v != 30 {
			t.Errorf("failure before statement %d: version %d", i, v)
		}
		for _, c := range [][2]string{{"desk_tasks", "sent_to"}, {"desk_tasks", "returned_at"}, {"desk_comments", "sent_to"},
			{"desk_projects", "sending_since"}} {
			if !hasColumn(t, db, c[0], c[1]) {
				t.Errorf("failure before statement %d: %s.%s is gone", i, c[0], c[1])
			}
		}
		for _, c := range []string{"target", "since", "checks", "sent_at"} {
			if hasColumn(t, db, "item_links", c) {
				t.Errorf("failure before statement %d: item_links.%s was kept", i, c)
			}
		}
		var sentTo string
		must(t, db.QueryRow("SELECT sent_to FROM desk_tasks WHERE gid = ?", g["tDone"]).Scan(&sentTo))
		if sentTo != "222" {
			t.Errorf("failure before statement %d: sent_to %q", i, sentTo)
		}
		var n int
		must(t, db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name IN ('desk_tasks_sent_to', 'desk_comments_sent_to', 'item_links_sent')").Scan(&n))
		if n != 2 {
			t.Errorf("failure before statement %d: %d of the indexes (want the 2 old ones)", i, n)
		}
		db.Close()

		s, err := Open(ctx, path) // the real migration works after the failure
		must(t, err)
		if n := len(sentRowsByDesk(t, s)); n != 11 {
			t.Errorf("failure before statement %d: %d sent rows after migrating", i, n)
		}
		s.Close()
		if testing.Short() {
			break
		}
	}
}

// The copy before migration 31 is taken for a store at version 30 with desk data: it
// holds the old columns and their data, the folder is private, and when it cannot be
// made the migration does not run (the desk is irreplaceable).
func TestMigration31BackupHoldsTheDeskSends(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	g := seedV30(t, st)
	path := st.Path()
	must(t, st.Close())

	s, err := Open(ctx, path)
	must(t, err)
	s.Close()
	copies, err := filepath.Glob(filepath.Join(filepath.Dir(path), "backups", "store-v030-*.db"))
	must(t, err)
	if len(copies) != 1 {
		t.Fatalf("copies: %v", copies)
	}
	db, err := sql.Open("sqlite", "file:"+copies[0]+"?mode=ro")
	must(t, err)
	defer db.Close()
	if v := versionOf(t, db); v != 30 {
		t.Errorf("copy at version %d", v)
	}
	var sentTo, maybe string
	must(t, db.QueryRow("SELECT sent_to FROM desk_tasks WHERE gid = ?", g["tDone"]).Scan(&sentTo))
	must(t, db.QueryRow("SELECT maybe_in_asana_since FROM desk_comments WHERE gid = ?", g["cMaybe"]).Scan(&maybe))
	if sentTo != "222" || maybe != "2026-11-02T00:00:00Z" {
		t.Errorf("copy holds %q %q", sentTo, maybe)
	}
}

func TestMigration31StopsWithoutACopyWhenTheDeskHasData(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	seedV30(t, st)
	path := st.Path()
	must(t, st.Close())
	// backups is a file: no copy can be made
	must(t, os.WriteFile(filepath.Join(filepath.Dir(path), "backups"), []byte("x"), 0o600))
	if _, err := Open(ctx, path); err == nil {
		t.Fatal("migrated a store with desk data without a copy")
	}
	db, err := sql.Open("sqlite", path)
	must(t, err)
	defer db.Close()
	if v := versionOf(t, db); v != 30 || !hasColumn(t, db, "desk_tasks", "sent_to") {
		t.Errorf("the store was changed: version %d", v)
	}
}

// What the desk lists, counts and exports from a store migrated is what the old columns
// gave: the same counts, projects, tasks and export for every state of send, the project
// being sent included.
func TestMigration31ReadsLikeTheColumnsDid(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	g := seedV30(t, st)
	// The old queries, on the old columns.
	var oldProjects, oldTasks, oldOpen, oldSending int
	must(t, st.db.QueryRow("SELECT count(*) FROM desk_projects WHERE sent_to = ''").Scan(&oldProjects))
	must(t, st.db.QueryRow(`SELECT COALESCE(sum(CASE WHEN sent_to = '' THEN 1 ELSE 0 END), 0),
		COALESCE(sum(CASE WHEN sent_to = '' AND completed = 0 THEN 1 ELSE 0 END), 0),
		COALESCE(sum(CASE WHEN sent_to LIKE 'local:%' THEN 1 ELSE 0 END), 0) FROM desk_tasks`).Scan(&oldTasks, &oldOpen, &oldSending))
	names := func(q string) []string {
		rows, err := st.db.Query(q)
		must(t, err)
		defer rows.Close()
		var out []string
		for rows.Next() {
			var n string
			must(t, rows.Scan(&n))
			out = append(out, n)
		}
		slices.Sort(out)
		return out
	}
	shown := "(t.sent_to = '' OR t.sent_to LIKE 'local:%')"
	wantProjects := names(`SELECT name FROM desk_projects p WHERE p.sent_to = '' OR EXISTS
		(SELECT 1 FROM desk_tasks t WHERE t.project_gid = p.gid AND ` + shown + `)`)
	wantTasks := names("SELECT name FROM desk_tasks t WHERE " + shown)
	path := st.Path()
	must(t, st.Close())

	s, err := Open(ctx, path)
	must(t, err)
	defer s.Close()
	c, err := s.DeskCounts(ctx)
	must(t, err)
	if c.Projects != oldProjects || c.Tasks != oldTasks || c.OpenTasks != oldOpen || c.Sending != oldSending {
		t.Errorf("counts %+v, were projects %d tasks %d open %d sending %d", c, oldProjects, oldTasks, oldOpen, oldSending)
	}
	ps, err := s.DeskProjects(ctx)
	must(t, err)
	var gotProjects []string
	for _, p := range ps {
		gotProjects = append(gotProjects, p.Name)
	}
	slices.Sort(gotProjects)
	if !slices.Equal(gotProjects, wantProjects) {
		t.Errorf("projects %v, were %v", gotProjects, wantProjects)
	}
	if !slices.Contains(gotProjects, "pSending") {
		t.Errorf("the project being sent is not listed: %v", gotProjects)
	}
	if slices.Contains(gotProjects, "pDone") {
		t.Errorf("a project sent with nothing left is listed: %v", gotProjects)
	}
	ts, err := s.DeskTasks(ctx, readmodel.TaskFilter{})
	must(t, err)
	gotTasks := deskTitles(ts)
	slices.Sort(gotTasks)
	if !slices.Equal(gotTasks, wantTasks) {
		t.Errorf("tasks %v, were %v", gotTasks, wantTasks)
	}
	x, err := s.DeskExport(ctx)
	must(t, err)
	var exported []string
	for _, tk := range x.Tasks {
		exported = append(exported, tk.Name)
	}
	slices.Sort(exported)
	if !slices.Equal(exported, wantTasks) {
		t.Errorf("export tasks %v, were %v", exported, wantTasks)
	}
	var expProjects []string
	for _, p := range x.Projects {
		expProjects = append(expProjects, p.Name)
	}
	slices.Sort(expProjects)
	if !slices.Equal(expProjects, wantProjects) {
		t.Errorf("export projects %v, were %v", expProjects, wantProjects)
	}
	// the export's comments: not sent, or being sent
	var cs []string
	for _, cm := range x.Comments {
		cs = append(cs, cm.GID)
	}
	for _, k := range []string{"cSending", "cMaybe", "cNone"} {
		if !slices.Contains(cs, g[k]) {
			t.Errorf("export lacks comment %s", k)
		}
	}
	if slices.Contains(cs, g["cDone"]) {
		t.Error("export has a comment sent")
	}
}

// A task or comment sent, being sent or maybe there is not sent again, by two calls in a
// row or at once from two connections.
func TestDeskSendTwiceAndAtOnce(t *testing.T) {
	ctx := context.Background()
	a, b := openPair(t)
	must(t, a.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "P"}}, "me"))
	must(t, a.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "S"}}))
	mk := func(name string) string {
		g, err := a.DeskCreateTask(ctx, desk.NewTask{Name: name}, desk.ByTUI, testNow)
		must(t, err)
		_, err = a.DeskAddComment(ctx, g, "コメント "+name, desk.ByTUI, testNow)
		must(t, err)
		return g
	}
	in := func(g string) readmodel.DeskSend {
		i := sendInput(g)
		i.IncludeComments = true
		return i
	}
	const racers = 6
	for _, state := range []string{"fresh", "maybe", "done-then-race"} {
		g := mk(state)
		switch state {
		case "maybe":
			setSent(t, a, g, sendMaybe, "", deskTime(testNow))
		case "done-then-race":
			setSent(t, a, g, sendDone, "777", "")
		}
		var wg sync.WaitGroup
		results := make([]readmodel.DeskSendResult, racers)
		errs := make([]error, racers)
		for i := 0; i < racers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				s := a
				if i%2 == 1 {
					s = b
				}
				results[i], errs[i] = s.DeskSendTask(ctx, in(g), desk.ByTUI, testNow)
			}()
		}
		wg.Wait()
		fresh := 0
		for i := range results {
			switch state {
			case "fresh":
				if errs[i] != nil {
					t.Errorf("%s %d: %v", state, i, errs[i])
				} else if !results[i].Already {
					fresh++
				}
			case "maybe":
				if !errors.Is(errs[i], readmodel.ErrDeskMaybeInAsana) {
					t.Errorf("%s %d: %v", state, i, errs[i])
				}
			default:
				if errs[i] != nil || !results[i].Already {
					t.Errorf("%s %d: %+v %v", state, i, results[i], errs[i])
				}
			}
		}
		if state == "fresh" && fresh != 1 {
			t.Errorf("%d calls sent the task as new", fresh)
		}
	}
	if n := count(t, a, "SELECT count(*) FROM outbox WHERE kind = 'create_task'"); n != 1 {
		t.Errorf("%d creates queued, want 1", n)
	}
	if n := count(t, a, "SELECT count(*) FROM outbox WHERE kind = 'add_comment'"); n != 1 {
		t.Errorf("%d comments queued, want 1", n)
	}
}

// Of two connections claiming one project, one is the one to create it; the other is told
// it is in progress. A project sent, or being sent, is not claimed.
func TestDeskClaimProjectSendAtOnce(t *testing.T) {
	ctx := context.Background()
	a, b := openPair(t)
	p, err := a.DeskCreateProject(ctx, desk.NewProject{Name: "上げる"}, desk.ByTUI, testNow)
	must(t, err)
	var wg sync.WaitGroup
	claims := make([]readmodel.DeskProjectClaim, 8)
	for i := range claims {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := a
			if i%2 == 1 {
				s = b
			}
			var err error
			claims[i], err = s.DeskClaimProjectSend(ctx, p, desk.ByTUI, testNow)
			must(t, err)
		}()
	}
	wg.Wait()
	won := 0
	for _, c := range claims {
		if c.Claimed {
			won++
		} else if !c.InProgress {
			t.Errorf("a claim that lost is not in progress: %+v", c)
		}
	}
	if won != 1 {
		t.Fatalf("%d claims won", won)
	}
	// a second creation by the retry only for the one that looked at that since
	since := testNow
	ok1, err := a.DeskRetryProjectSend(ctx, p, since.Add(time.Hour), desk.ByTUI, testNow)
	must(t, err)
	if ok1 {
		t.Error("retry won with a since that is not the claim's")
	}
	must(t, a.DeskProjectSent(ctx, p, "999", desk.ByTUI, testNow))
	c, err := b.DeskClaimProjectSend(ctx, p, desk.ByTUI, testNow)
	must(t, err)
	if c.Claimed || c.SentTo != "999" {
		t.Errorf("claim of a project sent: %+v", c)
	}
	if err := a.DeskProjectSent(ctx, p, "1000", desk.ByTUI, testNow); err == nil {
		t.Error("a project sent as 999 was sent again as 1000")
	}
}

// A creation that failed after another call took the project over lets go of its own claim
// only: letting go of the other's, still creating, would have the project made once more.
func TestDeskProjectSendFailedKeepsANewerClaim(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "上げる"}, desk.ByTUI, testNow)
	must(t, err)
	first, err := s.DeskClaimProjectSend(ctx, p, desk.ByTUI, testNow)
	must(t, err)
	later := testNow.Add(time.Hour)
	won, err := s.DeskRetryProjectSend(ctx, p, first.Since, desk.ByTUI, later)
	must(t, err)
	if !first.Claimed || !won {
		t.Fatalf("claim %+v, retry %t", first, won)
	}
	must(t, s.DeskProjectSendFailed(ctx, p, first.Since, false, desk.ByTUI, later))
	c, err := s.DeskClaimProjectSend(ctx, p, desk.ByTUI, later)
	must(t, err)
	if c.Claimed || !c.InProgress {
		t.Errorf("claimed again while it is being created: %+v", c)
	}
	// its own failure lets it go
	must(t, s.DeskProjectSendFailed(ctx, p, later, false, desk.ByTUI, later))
	if c, err = s.DeskClaimProjectSend(ctx, p, desk.ByTUI, later); err != nil || !c.Claimed {
		t.Errorf("not claimed after it failed: %+v, %v", c, err)
	}
}

// restoreJSON runs lines the way desk-deleted.jsonl is read: JSON into DeskRows.
func restoreJSON(t *testing.T, s *Store, line string) (readmodel.DeskRestored, error) {
	t.Helper()
	var rows readmodel.DeskRows
	must(t, json.Unmarshal([]byte(line), &rows))
	return s.DeskRestore(context.Background(), rows, desk.ByTUI, testNow)
}

// A hand-written line with strange sent_to values, restored: nothing becomes sent that was
// not, no duplicate row, and a failed restore leaves no send row behind.
func TestDeskRestoreStrangeLines(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	a, b, c := newDeskGID(), newDeskGID(), newDeskGID()

	// the same gid twice: refused whole, no send row left
	_, err := restoreJSON(t, s, `{"tasks":[{"gid":"`+a+`","name":"一","sent_to":"","maybe_in_asana_since":"2026-11-02T00:00:00Z"},`+
		`{"gid":"`+a+`","name":"二"}]}`)
	if !errors.Is(err, ErrDeskExists) {
		t.Fatalf("duplicate gid: %v", err)
	}
	if n := len(sentRowsByDesk(t, s)); n != 0 {
		t.Errorf("%d send rows left by a restore that failed", n)
	}
	if _, err := s.DeskTaskRecord(ctx, a); !errors.Is(err, ErrNotFound) {
		t.Errorf("a task of a failed restore is there: %v", err)
	}

	// control characters and a long string in sent_to: stored as given or refused, never
	// read back with an escape sequence
	evil := "\x1b[2J\x07‮" + strings.Repeat("9", 5000)
	_, err = restoreJSON(t, s, `{"tasks":[{"gid":"`+b+`","name":"変","sent_to":`+mustJSON(t, evil)+`}]}`)
	if err == nil {
		r, err := s.DeskTaskRecord(ctx, b)
		must(t, err)
		if strings.ContainsAny(r.SentTo, "\x1b\x07") {
			t.Errorf("control characters read back: %q", r.SentTo[:20])
		}
	}

	// sent_to "local:..." with no entry in the outbox: it is being sent, so settle returns it
	// or makes it maybe; it must not stay "sending" for ever.
	_, err = restoreJSON(t, s, `{"tasks":[{"gid":"`+c+`","name":"ない","sent_to":"local:nothing"}]}`)
	must(t, err)
	if _, err := s.SettleDeskSends(ctx, testNow.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := sentRowsByDesk(t, s)[c]; got.state == sendSending {
		t.Errorf("a send with nothing in the outbox stays sending: %+v", got)
	}

	// a row already there is kept: a project put back whose gid has a stale send row
	p := newDeskGID()
	setSent(t, s, p, sendDone, "42", "")
	_, err = restoreJSON(t, s, `{"projects":[{"gid":"`+p+`","name":"古い行","sent_to":"43"}]}`)
	must(t, err)
	if got := sentRowsByDesk(t, s)[p]; got.dstID != "42" {
		t.Errorf("a stale row was replaced: %+v", got)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	must(t, err)
	return string(b)
}

// Sends to another place are not the Asana side's: deskTaskSent, deskReturnSend,
// SettleDeskSends and Reset leave a row whose dst_place is not 'asana' as it is.
func TestAsanaSideLeavesOtherPlacesSends(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	other, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "ほかの置き場所", NotesMD: "メモ"}, desk.ByTUI, testNow)
	must(t, err)
	mine, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "Asana へ"}, desk.ByTUI, testNow)
	must(t, err)
	res, err := s.DeskSendTask(ctx, sendInput(mine), desk.ByTUI, testNow)
	must(t, err)
	// a send to another place, being sent as the same local gid
	_, err = s.db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, since, sent_at)
		VALUES('sent', 'desk', ?, 'other', ?, 'sending', '2026-11-01T00:00:00Z', '2026-11-01T00:00:00Z')`, other, res.TaskGID)
	must(t, err)
	want := sentRowsByDesk(t, s)[other]

	must(t, s.tx(ctx, func(tx *sql.Tx) error {
		if err := deskReturnSend(ctx, tx, "local:zzz", desk.ActionReturn, true, testNow); err != nil {
			return err
		}
		return deskCommentSent(ctx, tx, res.TaskGID, "")
	}))
	must(t, s.tx(ctx, func(tx *sql.Tx) error { return deskTaskSent(ctx, tx, res.TaskGID, "9001") }))
	if got := sentRowsByDesk(t, s)[other]; got != want {
		t.Errorf("deskTaskSent changed a send to another place: %+v -> %+v", want, got)
	}
	if got := sentRowsByDesk(t, s)[mine]; got.state != sendDone || got.dstID != "9001" || got.dstPlace != "asana" {
		t.Errorf("the Asana send: %+v", got)
	}
	if r, _ := s.DeskTaskRecord(ctx, other); r.NotesMD != "メモ" {
		t.Errorf("the other task lost its notes: %+v", r)
	}

	// Reset and settle
	_, err = s.ResetUpTo(ctx, AnyUnsent, testNow)
	must(t, err)
	if got := sentRowsByDesk(t, s)[other]; got != want {
		t.Errorf("Reset changed a send to another place: %+v -> %+v", want, got)
	}
	if _, err := s.SettleDeskSends(ctx, testNow.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := sentRowsByDesk(t, s)[other]; got != want {
		t.Errorf("SettleDeskSends changed a send to another place: %+v -> %+v", want, got)
	}
}

// Reset with a task being sent: it comes back to the desk (returned or maybe), not
// sending, and is sent again by the next send.
func TestResetReturnsATaskBeingSent(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "戻る"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, a, "c", desk.ByTUI, testNow)
	must(t, err)
	in := sendInput(a)
	in.IncludeComments = true
	_, err = s.DeskSendTask(ctx, in, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.ResetUpTo(ctx, AnyUnsent, testNow)
	must(t, err)
	for g, r := range sentRowsByDesk(t, s) {
		if r.state == sendSending || r.dstID != "" {
			t.Errorf("%s is still being sent after the reset: %+v", g, r)
		}
	}
	r, err := s.DeskTaskRecord(ctx, a)
	must(t, err)
	if r.SentTo != "" {
		t.Errorf("the task still reads as sent: %+v", r)
	}
	c, err := s.DeskCounts(ctx)
	must(t, err)
	if c.Sending != 0 || c.Tasks == 0 {
		t.Errorf("counts after reset: %+v", c)
	}
}

package cli

import (
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// add_comment of asagao chrome host over a real store (Issue #436, openspec/changes/
// chrome-inline design-write.md 2・6 章).

// commentTask is the Asana task of keepLocal the comments are added to.
const commentTask = "1003"

// addComment runs a host of its own, sends add_comment (version 3) with args, and gives the
// code of the answer ("" when it worked). The host must end by itself and tell nothing but
// the code.
func addComment(t *testing.T, w Wiring, base, args string) string {
	t.Helper()
	h := startChromeHostAt(t, w, base)
	body := `{"v":3,"id":1,"lang":"ja","cmd":"add_comment","args":` + args + `}`
	if _, err := h.in.Write(append(binary.NativeEndian.AppendUint32(nil, uint32(len(body))), body...)); err != nil {
		t.Fatal(err)
	}
	b := h.answer()
	var a hostAnswer
	if err := json.Unmarshal(b, &a); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
	select {
	case err := <-h.done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the host goes on")
	}
	want, log := `{"v":3,"id":1,"ok":true,"data":{}}`, ""
	if !a.OK {
		want = `{"v":3,"id":1,"ok":false,"error":{"code":"` + a.Error.Code + `"}}`
		log = "asagao chrome host: add_comment: " + a.Error.Code + "\n"
	}
	if string(b) != want || h.stderr.String() != log {
		t.Errorf("answer %s, stderr %q", b, h.stderr.String())
	}
	return a.Error.Code
}

// commentJSON are add_comment's arguments for text on task g, seen with mine.
func commentJSON(g, text string, count int, last string) string {
	b, _ := json.Marshal(map[string]any{"url": "https://app.asana.com/0/0/" + g + "/f", "gid": g, "text": text,
		"mine": map[string]any{"count": count, "last": last}})
	return string(b)
}

// chromeComments are the comments on task g written from Chrome, the oldest first.
func chromeComments(t *testing.T, path, g string) (gids, texts []string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query("SELECT gid, text_md FROM desk_comments WHERE task_gid = ? AND created_by = ? ORDER BY rowid", g, desk.ByChrome)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var gid, text string
		if err := rows.Scan(&gid, &text); err != nil {
			t.Fatal(err)
		}
		gids, texts = append(gids, gid), append(texts, text)
	}
	return gids, texts
}

// pageMine is the mine "page" tells of task g.
func pageMine(t *testing.T, g string) (int, string) {
	t.Helper()
	h := startChromeHost(t, testWiring())
	b := h.askWith("page", `{"url":"https://app.asana.com/0/0/`+g+`/f"}`)
	var a struct {
		Data struct {
			Task struct {
				Awaiting bool
				Mine     struct {
					Count int
					Last  string
				}
			}
		}
	}
	if err := json.Unmarshal(b, &a); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
	if err := h.end(); err != nil {
		t.Error(err)
	}
	return a.Data.Task.Mine.Count, a.Data.Task.Mine.Last
}

// A comment is written as "chrome", with its activity row, and nothing else changes: no
// outbox, no request to Asana, no backup. The task no longer awaits a reply.
func TestChromeAddComment(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	keepLocal(t, c.dbPath)
	srv := fakeasana.New(t)
	before := dumpStore(t, c.dbPath)
	if !strings.Contains(before["desk_comments"], "幅は何cmですか") {
		t.Fatal("the made-up store has no question")
	}
	if code := addComment(t, testWiring(), srv.URL, commentJSON(commentTask, "60cm です。\n奥行きは 30cm", 0, "")); code != "" {
		t.Fatal(code)
	}
	after := dumpStore(t, c.dbPath)
	for _, n := range changedTables(before, after) {
		if n != "desk_comments" && n != "desk_activity" && n != "desk_meta" && n != "desk_anchors" {
			t.Errorf("table %s changed:\n%s\n->\n%s", n, before[n], after[n])
		}
	}
	gids, texts := chromeComments(t, c.dbPath, commentTask)
	if len(gids) != 1 || texts[0] != "60cm です。\n奥行きは 30cm" {
		t.Fatalf("comments %q", texts)
	}
	if !strings.Contains(after["desk_activity"], "add_comment") || !strings.Contains(after["desk_activity"], desk.ByChrome) {
		t.Errorf("no activity row of chrome:\n%s", after["desk_activity"])
	}
	if n := len(srv.Requests()); n != 0 {
		t.Errorf("Asana was asked %d times: %v", n, srv.Paths())
	}
	if es, _ := os.ReadDir(filepath.Join(config.DataDir(), "backups")); len(es) > 0 {
		t.Errorf("backups: %v", es)
	}
	if n, last := pageMine(t, commentTask); n != 1 || last != gids[0] {
		t.Errorf("mine = %d %q, want 1 %q", n, last, gids[0])
	}
	// the user answered: the task awaits no reply, and an agent that waits is woken
	out, err := c.run("local", "activity", "--json")
	if err != nil || !strings.Contains(out, `"chrome"`) {
		t.Errorf("activity: %v\n%s", err, out)
	}
}

// The same message sent again (its answer was lost) adds nothing and works; another text
// with the old state is comment_changed; with the new state it is added.
func TestChromeAddCommentOnce(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	keepLocal(t, c.dbPath)
	first := commentJSON(commentTask, "はい", 0, "")
	for i := range 3 {
		if code := addComment(t, testWiring(), "", first); code != "" {
			t.Fatalf("time %d: %s", i+1, code)
		}
	}
	gids, texts := chromeComments(t, c.dbPath, commentTask)
	if len(gids) != 1 {
		t.Fatalf("comments %q", texts)
	}
	if code := addComment(t, testWiring(), "", commentJSON(commentTask, "はい。", 0, "")); code != "comment_changed" {
		t.Errorf("another text on the old state: %q", code)
	}
	// the same text again, on purpose, with the state of now
	if code := addComment(t, testWiring(), "", commentJSON(commentTask, "はい", 1, gids[0])); code != "" {
		t.Error(code)
	}
	gids2, texts := chromeComments(t, c.dbPath, commentTask)
	if fmt.Sprint(texts) != "[はい はい]" {
		t.Fatalf("comments %q", texts)
	}
	// sent again with the state before the second: it worked, and there are still two
	if code := addComment(t, testWiring(), "", commentJSON(commentTask, "はい", 1, gids[0])); code != "" {
		t.Error(code)
	}
	// a state whose last comment is gone cannot be placed: nothing is written
	if code := addComment(t, testWiring(), "", commentJSON(commentTask, "はい", 1, "desk:00000000000000aa")); code != "comment_changed" {
		t.Errorf("a last that is gone: %q", code)
	}
	// nothing is newer than the last one: a count that is not so is not "written already"
	if code := addComment(t, testWiring(), "", commentJSON(commentTask, "はい", 3, gids2[1])); code != "comment_changed" {
		t.Errorf("a count that is not so: %q", code)
	}
	if _, texts := chromeComments(t, c.dbPath, commentTask); len(texts) != 2 {
		t.Errorf("comments %q", texts)
	}
}

// What is refused, with nothing written: a task not in the cache, a host run by an agent, a
// store of another version (which is not migrated), a tab on another task.
func TestChromeAddCommentRefuses(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	keepLocal(t, c.dbPath)
	before := dumpStore(t, c.dbPath)
	if code := addComment(t, testWiring(), "", commentJSON("1209000000000001", "はい", 0, "")); code != "not_found" {
		t.Errorf("a task not in the cache: %q", code)
	}
	moved := `{"url":"https://app.asana.com/0/0/1002/f","gid":"` + commentTask + `","text":"はい","mine":{"count":0,"last":""}}`
	if code := addComment(t, noPull(t), "", moved); code != "moved" {
		t.Errorf("another task's URL: %q", code)
	}
	for _, env := range []string{"CLAUDECODE=1", "GEMINI_CLI=1", "ASAGAO_ACTOR=agent"} {
		k, v, _ := strings.Cut(env, "=")
		t.Setenv(k, v)
		if code := addComment(t, noPull(t), "", commentJSON(commentTask, "はい", 0, "")); code != "agent" {
			t.Errorf("%s: %q", env, code)
		}
		t.Setenv(k, "")
	}
	for _, v := range []struct{ by, code string }{{"-1", "old_store"}, {"+2", "new_store"}} {
		chromeSetVersion(t, c.dbPath, v.by)
		if code := addComment(t, testWiring(), "", commentJSON(commentTask, "はい", 0, "")); code != v.code {
			t.Errorf("version %s: %q", v.by, code)
		}
	}
	chromeSetVersion(t, c.dbPath, "-1")
	if ch := changedTables(before, dumpStore(t, c.dbPath)); len(ch) > 0 {
		t.Errorf("changed: %v", ch)
	}
}

// The eleventh comment in a minute is refused, over all tasks; one sent again that was
// written is not.
func TestChromeAddCommentLimit(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	keepLocal(t, c.dbPath)
	count, last := 0, ""
	for i := range desk.ChromeCommentsPerMinute {
		args := commentJSON(commentTask, fmt.Sprint("返事 ", i), count, last)
		if code := addComment(t, testWiring(), "", args); code != "" {
			t.Fatalf("comment %d: %s", i+1, code)
		}
		gids, _ := chromeComments(t, c.dbPath, commentTask)
		count, last = len(gids), gids[len(gids)-1]
	}
	if code := addComment(t, testWiring(), "", commentJSON(commentTask, "十一件目", count, last)); code != "limit" {
		t.Errorf("the eleventh: %q", code)
	}
	gids, _ := chromeComments(t, c.dbPath, commentTask)
	if len(gids) != desk.ChromeCommentsPerMinute {
		t.Errorf("%d comments", len(gids))
	}
	// the tenth sent again: written already, so it worked and is not the limit
	again := commentJSON(commentTask, fmt.Sprint("返事 ", desk.ChromeCommentsPerMinute-1), count-1, gids[len(gids)-2])
	if code := addComment(t, testWiring(), "", again); code != "" {
		t.Errorf("the tenth again: %q", code)
	}
}

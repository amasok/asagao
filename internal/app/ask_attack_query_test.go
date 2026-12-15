package app_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
)

// AskText on a real store (Issue #173 stage 1, design.md 3 章): what it asks about, and what
// it refuses.

func TestAskTextAttackTargets(t *testing.T) {
	e := newDeskEnv(t)
	q := e.uc.Query()
	ask := func(task string) (string, error) {
		res, err := q.AskText(e.ctx, i18n.Ja, app.AskInput{Task: task, Question: "どうする？"})
		return res.Text, err
	}

	// An Asana task of the cache.
	s, err := ask("t1")
	if err != nil || !strings.Contains(s, "名前: ソファを買う / gid: t1") || !strings.Contains(s, "## 質問\nどうする？\n") {
		t.Fatalf("asana task: %v\n%s", err, s)
	}
	// A local-only task.
	g, err := e.st.DeskCreateTask(e.ctx, desk.NewTask{Name: "手元の用事", NotesMD: "**メモ**です"}, desk.ByTUI, e.now)
	e.must(err)
	s, err = ask(g)
	if err != nil || !strings.Contains(s, "手元の用事") || !strings.Contains(s, "**メモ**です") {
		t.Fatalf("desk task: %v\n%s", err, s)
	}
	// An item of GitHub, and one not in the cache.
	if _, err := ask("gh:PVTI_x"); !errors.Is(err, app.ErrAskGitHub) {
		t.Errorf("gh item: %v", err)
	}
	if _, err := ask("nope"); err == nil || !strings.Contains(err.Error(), "キャッシュ") {
		t.Errorf("uncached: %v", err)
	}
	if _, err := ask("desk:nothere"); err == nil {
		t.Error("a local-only task that is not there")
	}
	// A bad question is refused first, for anything.
	for _, bad := range []string{"", " \x00 ", strings.Repeat("あ", app.MaxAskQuestion+1)} {
		if _, err := q.AskText(e.ctx, i18n.Ja, app.AskInput{Task: "t1", Question: bad}); err == nil {
			t.Errorf("question %.10q accepted", bad)
		}
	}
	e.noOutbox()
}

// The two ReadTask results with no task: a local-only task sent to GitHub, and one sent to
// Asana whose task is not in the cache.
func TestAskTextAttackNoTaskRead(t *testing.T) {
	e := newDeskEnv(t)
	q := e.uc.Query()
	toGH, err := e.st.DeskCreateTask(e.ctx, desk.NewTask{Name: "GitHub へ送った"}, desk.ByTUI, e.now)
	e.must(err)
	markSentTo(e, toGH, "gh:PVTI_made")
	if _, err := q.AskText(e.ctx, i18n.Ja, app.AskInput{Task: toGH, Question: "q"}); !errors.Is(err, app.ErrAskGitHub) {
		t.Errorf("sent to GitHub: %v", err)
	}
	toAsana, err := e.st.DeskCreateTask(e.ctx, desk.NewTask{Name: "Asana へ送った"}, desk.ByTUI, e.now)
	e.must(err)
	markSentTo(e, toAsana, "999000111")
	_, err = q.AskText(e.ctx, i18n.Ja, app.AskInput{Task: toAsana, Question: "q"})
	if err == nil || errors.Is(err, app.ErrAskGitHub) || !strings.Contains(err.Error(), "キャッシュにありません") || !strings.Contains(err.Error(), "999000111") {
		t.Errorf("sent to an uncached Asana task: %v", err)
	}
	// Sent to a cached task: it is asked about as that task.
	cached, err := e.st.DeskCreateTask(e.ctx, desk.NewTask{Name: "t1 へ送った"}, desk.ByTUI, e.now)
	e.must(err)
	markSentTo(e, cached, "t1")
	res, err := q.AskText(e.ctx, i18n.Ja, app.AskInput{Task: cached, Question: "q"})
	if s := res.Text; err != nil || !strings.Contains(s, "gid: t1") {
		t.Errorf("sent to a cached task: %v\n%s", err, s)
	}
	e.noOutbox()
}

// Each question gets its own marker, and the text of a task cannot name it.
func TestAskTextAttackMarkerPerQuestion(t *testing.T) {
	e := newDeskEnv(t)
	q := e.uc.Query()
	seen := map[string]bool{}
	for range 30 {
		res, err := q.AskText(e.ctx, i18n.Ja, app.AskInput{Task: "t1", Question: "q"})
		if err != nil {
			t.Fatal(err)
		}
		s := res.Text
		i := strings.Index(s, "<<<ASAGAO-TASK-")
		m := s[i+3 : strings.Index(s[i:], "\n")+i]
		if len(m) != len("ASAGAO-TASK-")+16 || seen[m] || !strings.HasSuffix(s, m+">>>\n") {
			t.Fatalf("marker %q (seen %v)", m, seen[m])
		}
		seen[m] = true
	}
}

// markSentTo records that desk task g was sent to dst (the 'sent' link of the task).
func markSentTo(e *deskEnv, g, dst string) {
	e.t.Helper()
	if strings.HasPrefix(dst, "gh:") {
		e.sql(`INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, since, target, sent_values, returned_at)
			VALUES('sent', 'desk', ?1, 'github', ?2, 'done', '', '', '', '')`, g, dst)
		return
	}
	e.setSent(g, sentLink{state: "done", dst: dst})
}

package store

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
)

// DeskSendSources reads only the tasks that are being sent (sending): one that was sent
// (done), one that came back maybe in Asana, one returned, a placeholder that is another
// task's real gid, and a thousand placeholders at once are not mixed up (Issue #296).
func TestDeskSendSourcesReadsOnlySending(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mk := func(name string) (string, string) {
		g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: name, Assignee: desk.AssigneeMe}, "mcp:x", testNow)
		must(t, err)
		res, err := s.DeskSendTask(ctx, sendInput(g), desk.ByTUI, testNow)
		must(t, err)
		return g, res.TaskGID
	}
	_, sending := mk("送っている")
	_, done := mk("送った")
	_, lost := mk("行方不明")
	// done: the create went and the desk was told
	_, err := s.db.ExecContext(ctx, "DELETE FROM outbox")
	must(t, err)
	must(t, recordResultDB(ctx, s, resultPrefixTask, done, "12345"))
	// lost: no trace of its create (but the others have one): maybe / returned
	_, err = s.db.ExecContext(ctx, "DELETE FROM sync_state WHERE value = ?", "nothing")
	must(t, err)
	// settle: the mapped one is done, the others come back
	n, err := s.SettleDeskSends(ctx, testNow.Add(time.Hour))
	must(t, err)
	if n < 2 {
		t.Fatalf("settled %d", n)
	}
	asked := []string{sending, done, lost, "local:nothing", "", "12345", "desk:x", "' OR 1=1 --", "%", "local:%"}
	got, err := s.DeskSendSources(ctx, asked)
	must(t, err)
	if len(got) != 0 {
		// after the settle none of them is being sent
		t.Errorf("after settle: %+v", got)
	}
	// a fresh send is read, even among many unknown placeholders
	g, fresh := mk("新しく送る")
	many := make([]string, 0, 5000)
	for i := 0; i < 5000; i++ {
		many = append(many, "local:"+string(rune('a'+i%26))+string(rune('a'+i/26%26))+"x")
	}
	many = append(many, fresh)
	got, err = s.DeskSendSources(ctx, many)
	must(t, err)
	if v, ok := got[fresh]; !ok || len(got) != 1 || v.GID != g || v.Assignee != desk.AssigneeMe || v.AssigneeBy != "mcp:x" {
		t.Errorf("fresh: %+v", got)
	}
}

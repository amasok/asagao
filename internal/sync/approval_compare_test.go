package sync

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// Issue #246 段 3 (a low of 段 2a): a user's mark_notification sends along the others
// queued, but never an approval's (awaiting, or approved and pending: sent alone, checked
// first).
func TestMarkNotificationDoesNotSendApprovalsAlong(t *testing.T) {
	ws, s, _, path := unreadableWorld(t)
	var marked [][]string
	ws.hook = func(rw http.ResponseWriter, r *http.Request) bool {
		if !strings.HasPrefix(r.URL.Path, "/users/me/notifications/mark") {
			return false
		}
		b, _ := io.ReadAll(r.Body)
		var body struct {
			Data struct {
				GIDs []string `json:"notification_gids"`
			}
		}
		_ = json.Unmarshal(b, &body)
		marked = append(marked, body.Data.GIDs)
		rw.Write([]byte(`{"data":{"failed_gids":[]}}`))
		return true
	}
	human := queueRaw(t, path, "mark_notification", "n1", `{"workspace":"w1","name":"a","read":true}`, "pending", false)
	awaiting := queueRaw(t, path, "mark_notification", "n2", `{"workspace":"w1","name":"b","read":true}`, "awaiting_approval", false)
	approved := queueRaw(t, path, "mark_notification", "n3", `{"workspace":"w1","name":"c","read":true}`, "pending", false)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range []int64{awaiting, approved} {
		if _, err := db.Exec("UPDATE outbox SET approval_id = ?, approval_seq = 1 WHERE id = ?",
			[]string{"apv_aaaaaaaaaaaaaaaaaaaa", "apv_bbbbbbbbbbbbbbbbbbbb"}[i], id); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	if _, err := s.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(marked) == 0 {
		t.Fatal("the user's mark was not sent")
	}
	for _, g := range marked {
		for _, x := range g {
			if x == "n2" || x == "n3" {
				t.Errorf("an approval's mark %s was sent along: %v", x, marked)
			}
		}
	}
	if _, err := s.Store.GetOp(context.Background(), human); err == nil {
		t.Error("the user's mark is still queued")
	}
}

// Issue #246 段 3 (a low of 段 2a): an approval's rich notes and a comment's text are
// compared flattened. Asana writes HTML its own way, and derives a comment's text: the
// markup and the white space differ, not the text.
func TestApprovalComparesTextFlattened(t *testing.T) {
	notes := outbox.Op{Kind: outbox.KindUpdateTask, TaskGID: "t1",
		Payload: map[string]any{"html_notes": "<body>新しい <strong>説明</strong></body>"}}
	approved := map[string]any{"html_notes": "<body>古い&nbsp;説明</body>"}
	if k := beforeChanged(notes, approved, map[string]any{"html_notes": "<body>\n古い <em>説明</em>\n</body>"}); k != "" {
		t.Errorf("the same text in other markup is taken as changed (%s)", k)
	}
	if k := beforeChanged(notes, approved, map[string]any{"html_notes": "<body>別の説明</body>"}); k != "html_notes" {
		t.Errorf("another text is not taken as changed (%q)", k)
	}

	story := outbox.Op{Kind: outbox.KindUpdateStory, TaskGID: "t1",
		Payload: map[string]any{"story": "s1", "text": "直しました\n\nPR #2", "html_text": "<body>直しました\n\nPR #2</body>"}}
	if !alreadyAfter(story, map[string]any{"text": "直しました\r\n\r\nPR #2 "}) {
		t.Error("Asana's text of the comment, with other line ends, is not taken as the one sent")
	}
	if alreadyAfter(story, map[string]any{"text": "直しました PR #3"}) {
		t.Error("another text is taken as the one sent")
	}
}

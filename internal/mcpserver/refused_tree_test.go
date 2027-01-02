package mcpserver

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/ui/format"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #472: create_task under a task Asana refuses in the same call's push is not sent:
// the note says it went back to the desk, and apart how many things could not.
func TestCreateUnderARefusedTask(t *testing.T) {
	ctx := context.Background()
	st := seed(t)
	st.SetDescribeChange(format.DescribeChangeNow)
	now := time.Now()
	parent, err := st.DeskCreateTask(ctx, desk.NewTask{Name: "引っ越しの準備"}, desk.ByTUI, now)
	if err != nil {
		t.Fatal(err)
	}
	sent, err := st.DeskSendTask(ctx, readmodel.DeskSend{TaskGID: parent, Target: readmodel.DeskSendTarget{Project: "p1"},
		TaskNotes: func(md string) (string, string) { return "<body>" + md + "</body>", md },
		Comment:   func(md, _ string) (string, string, error) { return "<body>" + md + "</body>", md, nil }}, desk.ByTUI, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTaskLocal(ctx, task.NewTask{Name: "ほかの人の子", ParentGID: sent.TaskGID, WorkspaceGID: "w1", AssigneeGID: "u2"}, now); err != nil {
		t.Fatal(err)
	}
	srv := fakeasana.New(t)
	srv.Me("me", "Me")
	srv.Handle("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			fakeasana.WriteError(w, 400, "refused")
			return
		}
		fakeasana.WriteData(w, `[]`)
	})
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st), Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
		api := asana.NewClient(srv.Client())
		api.BaseURL, api.MaxRetries = srv.URL, 0
		return &sync.Syncer{API: api, Store: st, RichText: richtext.Converter{}}, nil
	}, nil)})
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "3 社に電話する", "parent": sent.TaskGID}, &w)
	creates := 0
	for _, d := range w.Discarded {
		if d.Reason == readmodel.DiscardReasonRejected {
			creates++
		}
	}
	if w.Sent || creates != 3 {
		t.Fatalf("sent %v, %d creates of 3 told: %+v", w.Sent, creates, w.Discarded)
	}
	if !strings.Contains(w.Note, "did not take 3 item(s)") || !strings.Contains(w.Note, "1 thing(s) the desk cannot hold") ||
		strings.Contains(w.Note, "deleted in Asana") {
		t.Errorf("note = %q", w.Note)
	}
}

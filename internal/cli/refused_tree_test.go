package cli

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// Issue #472: a subtask made under a local-only task on its way to Asana, which Asana
// refuses in the push of that very command. The command says it went back to the desk, not
// that it was deleted; the names of who and what could not go back are on the screen; and
// what was written there shows no control character, however it was spelled.
func TestWriteUnderARefusedTask(t *testing.T) {
	path := deskCLIEnv(t)
	t.Setenv(auth.EnvToken, "test-pat")
	ctx := context.Background()
	st, err := openStore(t, ctx, path)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(err)
	must(st.UpsertUser(ctx, asana.User{GID: "u1", Name: "佐藤 花子"}))
	now := time.Now()
	parent, err := st.DeskCreateTask(ctx, desk.NewTask{Name: "引っ越しの準備"}, desk.ByTUI, now)
	must(err)
	sent, err := st.DeskSendTask(ctx, readmodel.DeskSend{TaskGID: parent, Target: readmodel.DeskSendTarget{Project: "p1"},
		TaskNotes: func(md string) (string, string) { return "<body>" + md + "</body>", md },
		Comment:   func(md, _ string) (string, string, error) { return "<body>" + md + "</body>", md, nil }}, desk.ByTUI, now)
	must(err)
	child, err := st.CreateTaskLocal(ctx, task.NewTask{Name: "見積もりを取る", ParentGID: sent.TaskGID, WorkspaceGID: "w1", AssigneeGID: "u1"}, now)
	must(err)
	_, err = st.AddRichCommentLocal(ctx, child, "本文", "<body>本文&#27;]0;evil&#7; &amp;#27;]0;evil</body>", readmodel.UserRef{GID: "me"}, now)
	must(err)
	st.Close()

	srv := fakeasana.New(t)
	srv.Me("me", "Me")
	srv.Handle("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			fakeasana.WriteError(w, 400, "refused")
			return
		}
		fakeasana.WriteData(w, `[]`)
	})
	run := func(args ...string) string {
		t.Helper()
		cmd := newTestRoot(srv.URL)
		var out, errOut bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		cmd.SetArgs(args)
		if err := cmd.ExecuteContext(ctx); err != nil {
			t.Fatalf("%v: %v\n%s%s", args, err, out.String(), errOut.String())
		}
		if strings.Contains(out.String(), "\x1b]") || strings.Contains(out.String(), "\a") {
			t.Errorf("%v shows a control character: %q", args, out.String())
		}
		return out.String()
	}
	out := run("task", "create", "3 社に電話する", "--parent", child)
	for _, want := range []string{"Asana が受け付けなかったので、ローカルに戻しました", "次のものは付いていません", "佐藤 花子",
		"。ただし Asana が受け付けなかったため、ローカルに戻しました\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "削除されていた") || strings.Contains(out, "送信しました") {
		t.Errorf("told as deleted or sent:\n%s", out)
	}
	run("outbox", "discarded")
	st, err = openStore(t, ctx, path)
	must(err)
	rows, err := st.DeskTasks(ctx, readmodel.TaskFilter{ParentGID: parent})
	must(err)
	st.Close()
	if len(rows) != 1 || rows[0].Name != "見積もりを取る" {
		t.Fatalf("back on the desk: %+v", rows)
	}
	if show := run("task", "show", rows[0].GID); !strings.Contains(show, "本文") || !strings.Contains(show, "  system  ") {
		t.Errorf("the task shows:\n%s", show)
	}
}

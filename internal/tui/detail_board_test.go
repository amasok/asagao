package tui

import (
	"context"
	"testing"
	"time"

	asana "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// boardAt is a time of the day of the designs' screens.
func boardAt(day, hour, minute int) time.Time {
	return time.Date(2026, 12, day, hour, minute, 0, 0, time.Local)
}

// detailStore is seeStore with what the detail's tabs and the chips of the rows show
// (boards 2-1, 2-3, 3-3, 5-1, 7-4, 8-4): on login a change awaiting approval, a file, a pull
// request, three local subtasks and three comments, the last a question; top's pull request
// is to be fixed, speed's passed CI, and lazy's thread awaits a reply.
func detailStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st := seeStore(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.ReplaceAttachments(ctx, "login", []asana.Attachment{{GID: "att1", Name: "文言の一覧.png", ResourceSubtype: "asana", Size: 82 << 10, CreatedAt: boardAt(21, 12, 0)}}))

	// what hangs on the tasks on this computer
	ai, other := newDeskWriter(t, st, "mcp:claude", boardAt(22, 13, 50)), newDeskWriter(t, st, desk.ByMCP, boardAt(22, 13, 51))
	me := newDeskWriter(t, st, desk.ByTUI, boardAt(22, 14, 10))
	collected := ai.task(desk.NewTask{ParentGID: "login", Name: "使っている文言を集める"})
	other.task(desk.NewTask{ParentGID: "login", Name: "英語の画面の文言を直す"})
	other.task(desk.NewTask{ParentGID: "login", Name: "文言で探しているテストを直す"})
	say := func(w *deskWriter, at time.Time, on, text string) {
		t.Helper()
		w.now = at
		_, err := w.d.AddComment(ctx, on, text)
		must(err)
	}
	ai.now = boardAt(22, 14, 0)
	ai.complete(collected)
	say(ai, boardAt(22, 14, 2), "login", "使っている文言を集めました。全部で 12 か所です。")
	say(me, boardAt(22, 14, 10), "login", "ありがとう。ヘルプの分は別にしてください。")
	say(ai, boardAt(22, 15, 1), "login", "パスワードの再設定の画面も「Sign in」にしてよいですか。")
	say(ai, boardAt(22, 15, 2), "lazy", "どの画像からにしますか。")

	// GitHub: the pull requests of the tasks, and the items of acme/1
	gen, err := st.GitHubGeneration(ctx)
	must(err)
	status := ghmodel.ProjectField{ID: "F_S", Name: "Status", Type: ghmodel.FieldSingleSelect, Options: []ghmodel.FieldOption{
		{ID: "O_T", Name: "Todo", Color: "GREEN"}, {ID: "O_P", Name: "In Progress", Color: "YELLOW"}}}
	iter := ghmodel.ProjectField{ID: "F_I", Name: "Iteration", Type: ghmodel.FieldIteration, Iterations: []ghmodel.Iteration{{ID: "IT_3", Title: "Iteration 3", Start: "2026-12-14", Days: 14}}}
	w := readmodel.GitHubProjectWrite{Spec: "acme/1", Round: true, Pass: "p2", PassMark: "m2", NewPass: true, Complete: true, Hidden: 2,
		Project: &ghmodel.Project{Spec: "acme/1", ID: "PVT_1", Owner: "acme", OwnerKind: ghmodel.OwnerUser, Number: 1, Title: "開発",
			UpdatedAt: boardNow, CanUpdate: true, Fields: []ghmodel.ProjectField{status, iter}}}
	value := func(option string) map[string]ghmodel.FieldValue {
		return map[string]ghmodel.FieldValue{"F_S": {Option: option}}
	}
	first := ghmodel.ProjectItem{ID: "PVTI_1", Type: ghmodel.ItemIssue, ContentID: "I_1", Repo: "acme/web", Number: 142, Title: "GitHub Projects を読めるようにする",
		State: "open", Author: "me", Assignees: []string{"sato-hanako"}, Labels: []ghmodel.Label{{Name: "enhancement"}}, Values: value("O_T"), UpdatedAt: boardNow}
	first.Values["F_I"] = ghmodel.FieldValue{Iteration: "IT_3"}
	for i, it := range []ghmodel.ProjectItem{first,
		{ID: "PVTI_2", Type: ghmodel.ItemDraft, ContentID: "D_1", Title: "設計を書く", Values: value("O_T"), UpdatedAt: boardNow},
		{ID: "PVTI_3", Type: ghmodel.ItemPull, ContentID: "PR_131", Repo: "acme/web", Number: 131, Title: "決済の API にタイムアウトを付ける", State: "open",
			Author: "yamada-taro", AuthorAssociation: "MEMBER", Assignees: []string{"yamada-taro"}, Values: value("O_P"), UpdatedAt: boardNow},
		{ID: "PVTI_4", Type: ghmodel.ItemIssue, ContentID: "I_4", Repo: "acme/docs", Number: 8, Title: "README を書く", State: "open", Author: "me", UpdatedAt: boardNow},
	} {
		w.Items = append(w.Items, readmodel.GitHubItemWrite{Position: i, Item: it})
	}
	pull := func(id string, n int, task, title, decision, ci string, asked ...ghmodel.Request) readmodel.PulledPR {
		return readmodel.PulledPR{Pull: ghmodel.Pull{ID: id, Repo: "acme/web", Number: n, Title: title, Author: "me", AuthorAssociation: "OWNER", State: "open",
			ReviewDecision: decision, CI: ci, Requests: asked, UpdatedAt: boardNow.Add(-time.Hour)}, Refs: []readmodel.PullRef{{TaskGID: task}}}
	}
	pulls := []readmodel.PulledPR{
		pull("PR_131", 131, "login", "ログイン画面の文言", "review_required", "success", ghmodel.Request{Login: "yamada-taro"}),
		pull("PR_120", 120, "top", "トップページの案", "changes_requested", "success"),
		pull("PR_125", 125, "speed", "画像を小さくする", "", "success"),
	}
	at := boardNow.UTC().Format(time.RFC3339)
	_, err = st.SaveGitHub(ctx, gen, readmodel.GitHubSave{Pulls: pulls, State: map[string]string{"viewer_login": "me", "viewer_id": "U_me", "fetched_at": at, "synced_at": at},
		Projects: &readmodel.GitHubProjectsSave{Specs: []string{"acme/1"}, Projects: []readmodel.GitHubProjectWrite{w}}}, boardNow)
	must(err)
	open, err := st.GitHubOpenRefs(ctx)
	must(err)
	for _, p := range pulls {
		for _, o := range open {
			if o.ID == "gh:"+p.ID {
				must(st.SetGitHubRefs(ctx, o.ID, o.Version, []string{p.Refs[0].TaskGID}, false, "", boardNow))
			}
		}
	}
	comments := []ghmodel.Comment{}
	for i, text := range []string{"一覧の列はどうしますか。", "Asana と同じでよいです。", "読むだけなら権利は要りません。", "では読むところから。"} {
		comments = append(comments, ghmodel.Comment{Author: []string{"yamada-taro", "me"}[i%2], AuthorAssociation: "MEMBER", Body: text, CreatedAt: boardAt(21, 10+i, 0)})
	}
	must(st.SaveGitHubItemDetails(ctx, gen, "gh:PVTI_1", ghmodel.ItemDetails{Body: "Project の Item を、Asana のタスクと同じ一覧で見られるようにする。", Comments: comments, CommentsTotal: 4,
		LinkedPulls: []ghmodel.LinkedPull{{ID: "PR_9", Repo: "acme/web", Number: 143, Title: "Projects を読む", State: "open"}}}, boardNow))

	// an agent's change awaiting approval (it is shown as if made): the name and the due date
	old := verbLogin(seeWeb)
	name, due := old.Name, old.DueOn
	old.Name, old.DueOn = "ログイン画面", "2026-12-23"
	must(st.UpsertTasks(ctx, []asana.Task{old}))
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "login", map[string]any{"name": name, "due_on": due}, boardNow)
	})
	return st
}

// detailOn opens detailStore's Web サイト改修 on login in the keymap given, w×height.
func detailOn(t *testing.T, l i18n.Lang, keymap string, w, height int, d Deps) (*harness, *store.Store) {
	t.Helper()
	files, _ := seeDeps(t)
	d.Views, d.Searches = files.Views, files.Searches
	st := detailStore(t)
	return verbsOn(t, st, l, keymap, w, height, d), st
}

// detailJa is detailOn in verbs, in Japanese, with a clock that goes on.
func detailJa(t *testing.T, w, height int) (*harness, *store.Store) {
	t.Helper()
	return detailOn(t, i18n.Ja, settings.KeymapVerbs, w, height, Deps{Now: (&clock{at: boardNow}).now})
}

// detailBoards are the screens of the detail's tabs and of the chips, as the designs open
// them (TestDumpBoardScreens).
var detailBoards = map[string]func(h *harness){
	"2-1-detail":       func(*harness) {},
	"2-1-detail-focus": func(h *harness) { h.key("tab") },
	"2-3-full":         func(h *harness) { h.key("enter") },
	"2-3-talk":         func(h *harness) { h.key("enter", "]") },
	"2-3-pulls":        func(h *harness) { h.key("enter"); h.showTab(tabPulls) },
	"2-5-behind":       func(h *harness) { h.key("enter", "c") },
	"7-4-local":        func(h *harness) { h.key("enter", "]", "]") },
	"7-4-local-pane":   func(h *harness) { h.key("tab", "]", "]") },
	"7-4-delete":       func(h *harness) { h.key("enter", "]", "]", "g", "d") },
	"3-3-chips":        func(h *harness) { h.key("v", "2") },
	"5-1-detail":       func(h *harness) { h.openTask("API の移行案") },
	"5-1-detail-full":  func(h *harness) { h.openTask("API の移行案"); h.key("enter") },
	"5-1-subtasks":     func(h *harness) { h.openTask("API の移行案"); h.key("enter", "]", "]") },
	"8-4-detail":       func(h *harness) { h.openGitHubProject("acme/1") },
	"8-4-detail-full":  func(h *harness) { h.openGitHubProject("acme/1"); h.key("enter") },
	"8-4-draft": func(h *harness) {
		h.openGitHubProject("acme/1")
		h.m.selectInList("gh:PVTI_2")
		h.run(h.m.loadDetail("gh:PVTI_2"))
		h.key("c")
	},
	"8-4-comment": func(h *harness) {
		h.openGitHubProject("acme/1")
		h.key("c")
		h.typeText("手元でも再現しました。")
	},
	"8-4-comment-full": func(h *harness) { h.openGitHubProject("acme/1"); h.key("enter", "c") },
	"8-4-comment-pull": func(h *harness) {
		h.openGitHubProject("acme/1")
		h.m.selectInList("gh:PVTI_3")
		h.run(h.m.loadDetail("gh:PVTI_3"))
		h.key("c")
	},
	"8-4-talk":       func(h *harness) { h.commentOnGitHub(); h.key("enter"); h.showTab(tabTalk) },
	"8-4-unsent":     func(h *harness) { h.commentOnGitHub(); h.openTab(sectionUnsent) },
	"9-4-list-chips": func(*harness) {},
	"9-4-full": func(h *harness) {
		h.key("enter", "c")
		h.typeText("直します")
		h.key("enter")
	},
}

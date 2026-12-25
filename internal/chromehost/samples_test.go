package chromehost

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/approval"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// The samples of testdata/ are the answers of each command, made here from a made-up store
// and read by the tests of the extension (internal/chromesetup/exttest), so that the two
// sides do not drift apart. After changing an answer on purpose, write them again:
//
//	CHROMEHOST_UPDATE_SAMPLES=1 go test -run TestSamples ./internal/chromehost

// The gids of the made-up store.
const (
	sampleTask    = "1200000000000001"
	sampleOther   = "1200000000000002" // not in the cache, with something on it
	sampleAbsent  = "1200000000000003" // nothing known of it
	sampleProject = "1200000000000009"

	sampleDesk        = "desk:00000000000000a1"
	sampleDeskTask    = "desk:00000000000000b1"
	sampleDeskSent    = "desk:00000000000000b9"
	sampleAnswered    = "req:00000000000000c1"
	sampleReturned    = "req:00000000000000c2"
	sampleExpired     = "req:00000000000000c3"
	sampleAnswerGone  = "req:00000000000000c4"
	sampleProposed    = "req:00000000000000c5" // answered with nothing but proposals
	sampleApproval    = "apv_aaaaaaaaaaaaaaaaaaaa"
	sampleApprovalNew = "apv_bbbbbbbbbbbbbbbbbbbb"
)

func ago(d time.Duration) string { return testNow.Add(-d).Format(time.RFC3339Nano) }

func sampleStore() *fakeStore {
	synced := testNow.Add(-8 * time.Minute)
	watcher := "w:0123456789abcdef0123456789abcdef"
	awaiting := readmodel.AwaitingReply{TaskGID: sampleTask, At: ago(12 * time.Minute), By: "mcp:claude-code", Text: "「Sign in」にそろえてよいですか。"}
	deskTask := func(g, name, assignee, sec, secName string) readmodel.TaskSummary {
		return readmodel.TaskSummary{GID: g, Name: name, LocalAssignee: assignee,
			Memberships: []readmodel.MembershipView{{ProjectGID: sampleDesk, ProjectName: "リリースの準備", SectionGID: sec, SectionName: secName}}}
	}
	first := deskTask(sampleDeskTask, "リリースの手順を書く", "agent", "", "")
	first.NumSubtasks, first.AwaitingReply = 2, true
	before, after := any("2026-12-25"), any("2026-12-27")
	return &fakeStore{
		lastSync: &synced,
		awaiting: []readmodel.AwaitingReply{awaiting},
		list: []readmodel.ApprovalListItem{
			{ApprovalItem: readmodel.ApprovalItem{ID: sampleApprovalNew, State: approval.StateHeld, Sealed: true, CreatedBy: "mcp:claude-code",
				CreatedAt: ago(30 * time.Second), Summary: "create_task: 英語の画面を撮る"},
				Changes: []readmodel.ApprovalChange{{Seq: 1, Op: "create_task", Fields: []readmodel.ApprovalChangeField{{Name: "name", After: "英語の画面を撮る"}}}}},
			{ApprovalItem: readmodel.ApprovalItem{ID: sampleApproval, State: approval.StateAwaiting, Sealed: true, CreatedBy: "mcp:claude-code",
				CreatedAt: ago(time.Minute), Target: "お問い合わせフォームを直す", Others: 1, Summary: "due_on: お問い合わせフォームを直す"},
				Changes: []readmodel.ApprovalChange{{Seq: 1, Op: "update_task", Fields: []readmodel.ApprovalChangeField{{Name: "due_on", Before: &before, After: after}}}}},
		},
		requests: []agentwatch.Request{
			{ID: sampleAnswered, Watcher: watcher, WatcherBy: "mcp:claude-code", State: agentwatch.Answered, TargetName: "ログイン画面の文言を直す",
				Question: "英語の文言の候補を 3 つ出して", ChatID: "chat:00000000000000d1", TurnSeq: 2, ClosedAt: testNow.Add(-4 * time.Minute)},
			{ID: sampleReturned, Watcher: watcher, WatcherBy: "mcp:claude-code", State: agentwatch.Returned, TargetName: "リリースの手順を書く",
				Question: "手順を見直して", Reason: "リポジトリを開けませんでした", ClosedAt: testNow.Add(-20 * time.Minute)},
			{ID: sampleExpired, Watcher: watcher, WatcherBy: "cli:agent", State: agentwatch.Expired, TargetName: "リリースの手順を書く",
				Question: "手順を短くして", ExpiresAt: testNow.Add(-time.Hour), TakenAt: testNow.Add(-25 * time.Hour)},
			{ID: sampleAnswerGone, Watcher: watcher, State: agentwatch.Answered, TargetName: "消した会話", ChatID: "chat:00000000000000d9", TurnSeq: 1,
				ClosedAt: testNow.Add(-48 * time.Hour), SeenAt: testNow},
			{ID: sampleProposed, Watcher: watcher, WatcherBy: "mcp:claude-code", State: agentwatch.Answered, TargetName: "リリースの手順を書く",
				Question: "サブタスクに分けて", ChatID: "chat:00000000000000d2", TurnSeq: 1, ClosedAt: testNow.Add(-72 * time.Hour), SeenAt: testNow},
		},
		chats: map[string]readmodel.AgentChat{"chat:00000000000000d1": {TurnList: []readmodel.AgentChatTurn{
			{Seq: 1, Question: "前の質問", Answer: "前の答え"},
			{Seq: 2, Question: "英語の文言の候補を 3 つ出して", Answer: "1. Sign in\n2. Log in\n3. Continue"}}},
			"chat:00000000000000d2": {TurnList: []readmodel.AgentChatTurn{
				{Seq: 1, Question: "サブタスクに分けて", Answer: "```asagao-proposals\n{\"kind\":\"subtask\",\"name\":\"版を上げる\"}\n```\n"}}}},
		reads: map[string]app.TaskRead{
			sampleTask: {Task: &readmodel.TaskDetail{TaskSummary: readmodel.TaskSummary{GID: sampleTask, Name: "ログイン画面の文言を直す", AwaitingReply: true,
				Memberships: []readmodel.MembershipView{{ProjectGID: sampleProject, ProjectName: "Web サイト改修"}}},
				Notes: "Asana の説明", Stories: []readmodel.StoryView{{Type: "comment", Text: "Asana のコメント"}}}},
			sampleDeskTask: {Task: &readmodel.TaskDetail{TaskSummary: first, Notes: "- 版を上げる\n- 控えを取る",
				Subtasks: []readmodel.TaskSummary{{GID: "desk:00000000000000b2", Name: "版を上げる", Completed: true, LocalAssignee: "agent"},
					{GID: "desk:00000000000000b3", Name: "控えを取る", LocalAssignee: "me"}},
				Stories: []readmodel.StoryView{{Type: "comment", Text: "控えは毎回取りますか。", CreatedBy: &readmodel.UserRef{Name: "mcp:claude-code"}, CreatedAt: ago(3 * time.Hour)}}}},
			sampleDeskSent: {MovedTo: sampleTask},
		},
		anchored: map[string]readmodel.DeskAnchored{
			sampleTask: {TaskGID: sampleTask, Name: "ログイン画面の文言を直す", CommentsTotal: 2,
				Subtasks: []readmodel.TaskSummary{{GID: "desk:00000000000000e1", Name: "文言の一覧を作る", Completed: true, LocalAssignee: "agent"},
					{GID: "desk:00000000000000e2", Name: "英語の画面の文字数を測る", LocalAssignee: "agent"},
					{GID: "desk:00000000000000e3", Name: "レビューで見せる画面を撮る", LocalAssignee: "me"}},
				Comments: []readmodel.DeskCommentRow{{TextMD: "一覧ができたら教えてください。", CreatedBy: "tui", CreatedAt: ago(time.Hour)},
					{TextMD: awaiting.Text, CreatedBy: awaiting.By, CreatedAt: awaiting.At}}},
			sampleOther: {TaskGID: sampleOther, Name: "前に見たときの名前",
				Subtasks: []readmodel.TaskSummary{{GID: "desk:00000000000000e4", Name: "手元で調べる"}}},
		},
		pulls: app.TaskPullsView{GitHub: readmodel.GitHubView{InUse: true}, Pulls: []readmodel.PullDetail{
			{PullSummary: readmodel.PullSummary{ID: "o/r#128", Repo: "example/web", Number: 128, Title: "文言をそろえる", State: "open",
				ReviewDecision: "changes_requested", CI: "failure", Reviews: []ghmodel.Review{{Author: "bob", State: "changes_requested"}}}},
			{PullSummary: readmodel.PullSummary{ID: "example/web#130", Pending: true}},
		}},
		project:  &readmodel.ProjectOverview{GID: sampleProject, Name: "Web サイト改修", Notes: "Asana の概要"},
		sections: []readmodel.SectionView{{GID: "s1", Name: "進行中"}, {GID: "s2", Name: "レビュー"}},
		local: []readmodel.TaskSummary{first,
			deskTask("desk:00000000000000b4", "お知らせの下書き", "me", "s2", "レビュー"),
			deskTask("desk:00000000000000b5", "画面を撮る", "", "s1", "進行中")},
		asana: []readmodel.TaskSummary{{GID: sampleTask, Name: "ログイン画面の文言を直す"}},
		summaries: []readmodel.DeskAnchorSummary{
			{TaskGID: sampleOther, Name: "ほかのプロジェクトのタスク"},
			{TaskGID: sampleTask, Name: "ログイン画面の文言を直す", Found: true, Subtasks: 3, Done: 1, Comments: 2, AwaitingReply: true}},
		projects: []readmodel.ProjectView{{GID: sampleDesk, Name: "リリースの準備", OpenTasks: 4,
			Sections: []readmodel.SectionView{{GID: "s1", Name: "進行中"}, {GID: "s2", Name: "レビュー"}}},
			{GID: "desk:00000000000000a2", Name: "作業メモ"}},
		activity: []readmodel.DeskActivity{
			{At: ago(15 * time.Minute), By: "mcp:claude-code", Action: "complete_task", Name: "ログインの文言の候補"},
			{At: ago(2 * time.Hour), By: "tui", Action: "create_project", Name: "リリースの準備"}},
	}
}

// samples are the message of each file of testdata/.
var samples = map[string]string{
	"hello":            `"cmd":"hello"`,
	"poll":             `"cmd":"poll"`,
	"page-task":        `"cmd":"page","args":{"url":"https://app.asana.com/1/1/project/` + sampleProject + `/task/` + sampleTask + `"}`,
	"page-task-absent": `"cmd":"page","args":{"url":"https://app.asana.com/0/0/` + sampleAbsent + `/f"}`,
	"page-task-other":  `"cmd":"page","args":{"url":"https://app.asana.com/0/0/` + sampleOther + `/f"}`,
	"page-project":     `"cmd":"page","args":{"url":"https://app.asana.com/1/1/project/` + sampleProject + `/list"}`,
	"page-none":        `"cmd":"page","args":{"url":"https://app.asana.com/0/home"}`,
	"local":            `"cmd":"local"`,
	"project":          `"cmd":"project","args":{"gid":"` + sampleDesk + `"}`,
	"task":             `"cmd":"task","args":{"gid":"` + sampleDeskTask + `"}`,
	"task-moved":       `"cmd":"task","args":{"gid":"` + sampleDeskSent + `"}`,
	"queue":            `"cmd":"queue","args":{"answers":["` + sampleReturned + `","` + sampleAnswered + `","req:00000000000000ff"]}`,
	"answer-answered":  `"cmd":"answer","args":{"id":"` + sampleAnswered + `"}`,
	"answer-returned":  `"cmd":"answer","args":{"id":"` + sampleReturned + `"}`,
	"answer-expired":   `"cmd":"answer","args":{"id":"` + sampleExpired + `"}`,
	"answer-proposals": `"cmd":"answer","args":{"id":"` + sampleProposed + `"}`,
	"answer-gone":      `"cmd":"answer","args":{"id":"` + sampleAnswerGone + `"}`,
	"pull-task":        `"cmd":"pull_task","args":{"gid":"` + sampleAbsent + `"}`,
	"add-comment": `"cmd":"add_comment","args":{"url":"https://app.asana.com/1/1/project/` + sampleProject + `/task/` + sampleTask +
		`","gid":"` + sampleTask + `","text":"はい、そろえてください。","mine":{"count":0,"last":""}}`,
}

func TestSamples(t *testing.T) {
	update := os.Getenv("CHROMEHOST_UPDATE_SAMPLES") != ""
	covered := map[string]bool{}
	for name, msg := range samples {
		var m struct{ Cmd string }
		if err := json.Unmarshal([]byte("{"+msg+"}"), &m); err != nil {
			t.Fatal(err)
		}
		covered[m.Cmd] = true
		opt, ask := sampleStore().options(), serve
		if m.Cmd == "pull_task" { // (the end of the input would stop it)
			opt.PullTask, ask = func(context.Context, string) error { return nil }, serveOpen
		}
		v := "1"
		if m.Cmd == "add_comment" { // (it came with version 3)
			v = "3"
			opt.AddComment = func(context.Context, string, string, readmodel.CommentsMine) error { return nil }
		}
		got := ask(t, opt, frame(`{"v":`+v+`,"id":1,"lang":"ja",`+msg+`}`))
		if len(got) != 1 {
			t.Fatalf("%s: %s", name, got)
		}
		var b bytes.Buffer
		if err := json.Indent(&b, []byte(got[0]), "", "  "); err != nil {
			t.Fatal(err)
		}
		b.WriteByte('\n')
		file := filepath.Join("testdata", name+".json")
		if update {
			if err := os.WriteFile(file, b.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(file)
		if err != nil || !bytes.Equal(want, b.Bytes()) {
			t.Errorf("%s (%v): the answer is now\n%s", file, err, b.String())
		}
	}
	for _, c := range commands {
		if !covered[c.name] {
			t.Errorf("no sample of %s", c.name)
		}
	}
	files, err := filepath.Glob(filepath.Join("testdata", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if samples[strings.TrimSuffix(filepath.Base(f), ".json")] == "" {
			t.Errorf("%s is no sample", f)
		}
	}
}

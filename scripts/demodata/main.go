// Command demodata fills a new local store with made-up projects, tasks and people, for the
// screenshots of the documentation (docs/images). It never talks to Asana: it writes the
// cache directly, the way the TUI's tests do, and the local-only data (the desk,
// docs/local.md) through the use cases, as the TUI and an agent through MCP write it.
//
//	tmp=$(mktemp -d)
//	go run ./scripts/demodata -db "$tmp/data/asagao/store.db"
//	XDG_DATA_HOME=$tmp/data XDG_CONFIG_HOME=$tmp/config go run ./cmd/asagao --offline
//
// With -lang en, the data is in English (for the English screenshots, docs/images/en):
// the same projects, tasks and people, in the same order and number, so that the tapes
// move through it with the same keys.
//
// With -article, the store is for the screenshots of an article (scripts/demodata/try.sh
// -article): My Tasks starts with トップページのデザインを確定する, due today, with a question
// from a colleague and the user's own note on the desk, not sent to Asana.
//
// With -watch 2m, it makes no store: for that long it is an agent that watches asagao on a
// store it made before, for the screenshot of the window of @ (ask.tape).
//
// The dates are relative to today, so the screen looks the same whenever it is taken.
// It refuses a store that already exists, so that it cannot touch a real one.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

func main() {
	db := flag.String("db", "", "path of the new store.db (must not exist)")
	article := flag.Bool("article", false, "add the data of the screenshots of an article (a question and a local note on the first task of My Tasks)")
	language := flag.String("lang", "ja", "language of the data: ja or en")
	watchFor := flag.Duration("watch", 0, "instead of making the store, watch the one made before at -db as an agent for this long")
	flag.Parse()
	if *db == "" {
		fmt.Fprintln(os.Stderr, "demodata: -db is required")
		os.Exit(2)
	}
	l, ok := map[string]i18n.Lang{"ja": i18n.Ja, "en": i18n.En}[*language]
	if !ok {
		fmt.Fprintf(os.Stderr, "demodata: -lang must be ja or en, not %q\n", *language)
		os.Exit(2)
	}
	do := func() error { return run(context.Background(), *db, time.Now(), *article, l) }
	if *watchFor > 0 {
		do = func() error { return watch(context.Background(), *db, *watchFor) }
	}
	if err := do(); err != nil {
		fmt.Fprintln(os.Stderr, "demodata:", err)
		os.Exit(1)
	}
}

// lang is the language of the data (-lang), set by run.
var lang = i18n.Ja

// s returns ja in the language of the data: ja itself, or its English (english). Every
// Japanese string of the data goes through it, so that none is left in the English data
// (main_test.go checks it).
func s(ja string) string {
	if lang != i18n.En || ja == "" {
		return ja
	}
	en, ok := english[ja]
	if !ok {
		panic(fmt.Sprintf("demodata: no English for %q", ja))
	}
	return en
}

func run(ctx context.Context, path string, now time.Time, article bool, l i18n.Lang) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists (give the path of a new store)", path)
	}
	lang = l
	// The outbox's entries are queued as the user's at the TUI: the store refuses a write
	// that says no writer.
	ctx = audit.WithWho(ctx, audit.Who{By: desk.ByTUI})
	// The default local project (作業メモ / Work notes) is named in the language of the
	// moment when it is made, as asagao names it on a screen in that language.
	i18n.SetDefault(l)
	defer i18n.SetDefault(i18n.Ja)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	st, err := store.Open(ctx, path)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := seed(ctx, st, now, article); err != nil {
		return err
	}
	// What is deleted of the desk is kept next to the store, where the TUI looks for it
	// (<data>/asagao/backups), so that 手元の動き can put it back.
	backups := filepath.Join(filepath.Dir(path), "backups")
	if err := seedDesk(ctx, st, backups, now); err != nil {
		return err
	}
	if article {
		if err := seedArticle(ctx, st, backups, now); err != nil {
			return err
		}
	}
	return os.WriteFile(marker(path), nil, 0o600)
}

const (
	ws = "9000000000000001"
	me = "9000000000000100"
)

// topGID is トップページのデザインを確定する, the task of the detail in the screenshots.
const topGID = "9000000000004001"

// outboxNote is the user's comment on topGID queued in the outbox, without -article.
const outboxNote = "実装の担当に共有しました。"

// articleNote is the user's note on topGID on the desk, with -article (instead of
// outboxNote): what the user checked before answering the colleague's question, so that
// the date the user gives the agent in the article (木曜) has a reason.
const articleNote = "鈴木さんに確認済み。画像の差し替えは木曜までなら実装に間に合う。"

// question is a colleague's question on topGID, with -article.
const question = "来週の公開に合わせて、画像の差し替えはいつまでに必要ですか？"

func seed(ctx context.Context, st *store.Store, now time.Time, article bool) error {
	day := func(d int) string { return now.AddDate(0, 0, d).Format("2006-01-02") }
	ref := func(gid, name string) *model.Ref { return &model.Ref{GID: gid, Name: name} }
	people := []model.User{
		{GID: me, Name: s("山田 花子"), Email: "hanako@example.com"},
		{GID: "9000000000000101", Name: s("佐藤 美咲"), Email: "misaki@example.com"},
		{GID: "9000000000000102", Name: s("鈴木 健太"), Email: "kenta@example.com"},
		{GID: "9000000000000103", Name: s("高橋 陽菜"), Email: "hina@example.com"},
		{GID: "9000000000000104", Name: s("田中 翔"), Email: "sho@example.com"},
	}
	who := func(i int) *model.Ref { return ref(people[i].GID, people[i].Name) }
	var members []model.Ref
	for i := range people {
		members = append(members, *who(i))
	}
	// The teams sort the same in both languages (コーポレート/Corporate first): the tapes
	// count on 採用 2027 being the first project after the favorite.
	teamWeb := ref("9000000000000201", s("プロダクト"))
	teamOps := ref("9000000000000202", s("コーポレート"))

	projects := []model.Project{
		{GID: "9000000000001001", Name: s("Web サイトリニューアル"), Color: "light-green", Team: teamWeb, Owner: who(0), StartOn: day(-20), DueOn: day(40)},
		{GID: "9000000000001002", Name: s("モバイルアプリ v2"), Color: "light-blue", Team: teamWeb, Owner: who(2)},
		{GID: "9000000000001003", Name: s("デザインシステム"), Color: "light-purple", Team: teamWeb, Owner: who(3)},
		{GID: "9000000000001004", Name: s("採用 2027"), Color: "light-orange", Team: teamOps, Owner: who(1)},
		{GID: "9000000000001005", Name: s("社内勉強会"), Color: "light-yellow", Team: teamOps, Owner: who(4)},
	}
	company := s("サンプル株式会社")
	for i := range projects {
		projects[i].Workspace = ref(ws, company)
		projects[i].Members = members
	}
	web := projects[0].GID

	steps := []error{
		st.SetMeGID(ctx, me),
		st.UpsertWorkspaces(ctx, []model.Workspace{{GID: ws, Name: company, IsOrganization: true}}),
		st.UpsertUsers(ctx, people),
		st.ReplaceTeams(ctx, ws, []model.Team{{GID: teamWeb.GID, Name: teamWeb.Name}, {GID: teamOps.GID, Name: teamOps.Name}}),
		st.UpsertProjects(ctx, ws, projects, me),
		st.ReplaceFavoriteProjects(ctx, ws, []model.Ref{{GID: web, Name: projects[0].Name}}),
		st.UpsertTags(ctx, []model.Tag{
			{GID: "9000000000003001", Name: s("デザイン"), Color: "light-purple", Workspace: ref(ws, "")},
			{GID: "9000000000003002", Name: s("急ぎ"), Color: "dark-red", Workspace: ref(ws, "")},
			{GID: "9000000000003003", Name: "SEO", Color: "light-teal", Workspace: ref(ws, "")},
		}),
		st.ReplaceSections(ctx, web, []model.Section{
			{GID: "9000000000002001", Name: s("企画")},
			{GID: "9000000000002002", Name: s("デザイン")},
			{GID: "9000000000002003", Name: s("実装")},
			{GID: "9000000000002004", Name: s("公開準備")},
		}),
	}
	for _, p := range projects {
		steps = append(steps, st.SetProjectTaskState(ctx, p.GID, readmodel.TasksAll))
	}
	for _, err := range steps {
		if err != nil {
			return err
		}
	}

	in := func(sec string) []model.Membership {
		return []model.Membership{{Project: ref(web, projects[0].Name), Section: ref(sec, "")}}
	}
	tag := func(names ...string) []model.Ref {
		gids := map[string]string{"デザイン": "9000000000003001", "急ぎ": "9000000000003002", "SEO": "9000000000003003"}
		var rs []model.Ref
		for _, n := range names {
			name := n
			if n != "SEO" {
				name = s(n)
			}
			rs = append(rs, model.Ref{GID: gids[n], Name: name})
		}
		return rs
	}
	created := now.AddDate(0, 0, -14)
	task := func(gid, name string, sec string, assignee int, due string) model.Task {
		t := model.Task{
			GID: gid, Name: s(name), Memberships: in(sec), DueOn: due,
			Workspace: ref(ws, ""), CreatedAt: created, ModifiedAt: now.Add(-time.Hour),
			CreatedBy: who(0), ResourceSubtype: "default_task",
		}
		if assignee >= 0 {
			t.Assignee = who(assignee)
		}
		return t
	}
	const (
		plan   = "9000000000002001"
		design = "9000000000002002"
		build  = "9000000000002003"
		launch = "9000000000002004"
	)
	// With -article, top is the only task of My Tasks due today, so that it comes first.
	topDue, todayDue := day(2), day(0)
	if article {
		topDue, todayDue = day(0), day(1)
	}
	top := task(topGID, "トップページのデザインを確定する", design, 0, topDue)
	top.StartOn = day(-3)
	top.Notes = s("来週の定例までに、トップページのデザインを 1 案に絞ります。\n\n- ヒーロー画像は 2 案から選ぶ\n- スマートフォンでの見え方を確かめる\n- 確定したら実装のタスクに渡す")
	top.HTMLNotes = s("<body>来週の定例までに、トップページのデザインを <strong>1 案</strong>に絞ります。\n<ul><li>ヒーロー画像は 2 案から選ぶ</li><li>スマートフォンでの見え方を確かめる</li><li>確定したら実装のタスクに渡す</li></ul></body>")
	top.Tags = tag("デザイン", "急ぎ")
	top.Followers = []model.Ref{*who(0), *who(3)}
	top.NumSubtasks = 2
	top.NumLikes = 2

	tasks := []model.Task{
		withDone(task("9000000000004010", "競合サイトを調べる", plan, 1, day(-10)), now),
		withDone(task("9000000000004011", "サイトマップを作る", plan, 0, day(-6)), now),
		task("9000000000004012", "アクセス解析の目標を決める", plan, 2, day(-1)),
		top,
		withTags(task("9000000000004020", "ロゴの配置を見直す", design, 3, day(5)), tag("デザイン")),
		task("9000000000004021", "お問い合わせフォームの画面", design, 3, day(9)),
		task("9000000000004030", "ヘッダーとフッターを組む", build, 2, day(7)),
		withTags(task("9000000000004031", "ページの読み込みを速くする", build, 4, day(14)), tag("SEO")),
		task("9000000000004032", "お知らせの一覧を CMS とつなぐ", build, -1, ""),
		withTags(task("9000000000004040", "メタ情報と OGP を設定する", launch, 0, day(21)), tag("SEO")),
		task("9000000000004041", "公開の告知文を書く", launch, 1, day(28)),
	}
	sub := func(gid, name string, assignee int, due string, done bool) model.Task {
		t := task(gid, name, design, assignee, due)
		t.Memberships = nil
		t.Parent = ref(top.GID, top.Name)
		if done {
			t = withDone(t, now)
		}
		return t
	}
	tasks = append(tasks,
		sub("9000000000004101", "ヒーロー画像の 2 案を並べる", 3, day(-1), true),
		sub("9000000000004102", "スマートフォンで確かめる", 0, day(1), false),
	)
	// My Tasks outside the project.
	other := func(gid, name string, project int, due string) model.Task {
		t := task(gid, name, "", 0, due)
		t.Memberships = []model.Membership{{Project: ref(projects[project].GID, projects[project].Name)}}
		return t
	}
	tasks = append(tasks,
		other("9000000000004201", "アプリのレビュー依頼に返事をする", 1, todayDue),
		other("9000000000004202", "面接の日程を調整する", 3, day(1)),
		other("9000000000004203", "勉強会の資料をまとめる", 4, day(4)),
	)
	if err := st.UpsertTasks(ctx, tasks); err != nil {
		return err
	}
	comment := func(gid, text string, by int, at time.Time) model.Story {
		text = s(text)
		return model.Story{GID: gid, Type: "comment", ResourceSubtype: "comment_added", Text: text, HTMLText: "<body>" + text + "</body>", CreatedBy: who(by), CreatedAt: at}
	}
	stories := []model.Story{
		{GID: "9000000000005001", Type: "system", ResourceSubtype: "assigned", Text: s("山田 花子 に割り当てました"), CreatedBy: who(0), CreatedAt: created},
		comment("9000000000005002", "ヒーロー画像の 2 案を並べました。B 案が良さそうです。", 3, now.AddDate(0, 0, -1)),
		comment("9000000000005003", "ありがとうございます。B 案で進めましょう。", 0, now.Add(-3*time.Hour)),
	}
	if article { // a colleague's question, for the article
		stories = append(stories, comment("9000000000005004", question, 1, now.Add(-time.Hour)))
	}
	if err := st.ReplaceStories(ctx, top.GID, stories, now); err != nil {
		return err
	}
	return seedOutbox(ctx, st, now, day, article)
}

// seedOutbox queues a few changes, as if made offline, for the screenshot of the outbox
// (!): some waiting to be sent, one in conflict with a change made in Asana, and one that
// Asana refused. They stay local: the screenshots run with --offline. The comment
// (outboxNote) is not queued with -article, where the user's note on the desk
// (articleNote, seedArticle) is in its place.
func seedOutbox(ctx context.Context, st *store.Store, now time.Time, day func(int) string, article bool) error {
	changes := []struct {
		gid     string
		changes map[string]any
	}{
		{"9000000000004020", map[string]any{"due_on": day(6)}},
		{"9000000000004012", map[string]any{"due_on": day(3)}},
		{"9000000000004041", map[string]any{"name": s("公開のお知らせを書く")}},
	}
	for _, c := range changes {
		if err := st.UpdateTaskLocal(ctx, c.gid, c.changes, now); err != nil {
			return err
		}
	}
	if !article {
		if _, err := st.AddCommentLocal(ctx, topGID, s(outboxNote), store.UserRef{GID: me, Name: s("山田 花子")}, now); err != nil {
			return err
		}
	}
	ops, err := st.ListOps(ctx)
	if err != nil {
		return err
	}
	for _, op := range ops {
		switch op.TaskGID {
		case "9000000000004012":
			err = st.MarkOpConflict(ctx, op.ID, map[string]any{"due_on": day(2)})
		case "9000000000004041":
			err = st.MarkOpFailed(ctx, op.ID, errors.New(s("403 Forbidden: このタスクを変更する権限がありません")))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func withDone(t model.Task, now time.Time) model.Task {
	t.Completed = true
	done := now.AddDate(0, 0, -2)
	t.CompletedAt = &done
	return t
}

func withTags(t model.Task, tags []model.Ref) model.Task {
	t.Tags = tags
	return t
}

// agent is who the agent of the screenshots writes the desk as: Claude Code through MCP.
const agent = "mcp:claude-code"

// seedDesk makes the local-only data (the desk) of the screenshots: 作業メモ, where the
// agent keeps the steps of its work, and ブログ下書き, the user's own drafts; a task being
// sent to Asana, one Asana refused (back on the desk), and one the agent deleted (kept in
// backups, so that 手元の動き can put it back). Each write is made at its own time before
// now, in that order, so that 手元の動き reads as a story.
func seedDesk(ctx context.Context, st *store.Store, backups string, now time.Time) error {
	uc := wire.UseCases(st)
	at := func(by string, t time.Time) *app.Desk {
		return uc.WithDesk(by, backups).Desk(func() time.Time { return t })
	}
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	ai := func(d time.Duration) *app.Desk { return at(agent, ago(d)) }
	user := func(t time.Time) *app.Desk { return at(desk.ByTUI, t) }
	yesterday := func(h, m int) time.Time {
		y := now.AddDate(0, 0, -1)
		return time.Date(y.Year(), y.Month(), y.Day(), h, m, 0, 0, now.Location())
	}
	day := func(d int) string { return now.AddDate(0, 0, d).Format("2006-01-02") }
	friday := int((time.Friday - now.Weekday() + 7) % 7)
	if friday == 0 {
		friday = 7
	}
	const mobile = "9000000000001002" // モバイルアプリ v2

	var err error
	keep := func(g string, e error) string { // the first error is returned at the end
		if err == nil {
			err = e
		}
		return g
	}
	task := func(d *app.Desk, nt desk.NewTask) string {
		nt.Name, nt.NotesMD = s(nt.Name), s(nt.NotesMD)
		return keep(d.CreateTask(ctx, nt))
	}

	// The agent made 作業メモ in an earlier session.
	memo := keep(ai(50 * time.Hour).DefaultProject(ctx))
	// The user's drafts, yesterday. One was sent to Asana, which refused it: it is back.
	blog := keep(user(yesterday(17, 30)).CreateProject(ctx, desk.NewProject{Name: s("ブログ下書き")}))
	task(user(yesterday(17, 35)), desk.NewTask{ProjectGID: blog, Name: "asagao の紹介記事",
		NotesMD: "オフラインでも書けることと、AI の作業メモを手元に置けることを紹介する。"})
	task(user(yesterday(17, 40)), desk.NewTask{ProjectGID: blog, Name: "スクリーンショットを撮り直す", DueOn: day(3)})
	quote := task(user(yesterday(17, 50)), desk.NewTask{ProjectGID: blog, Name: "見積もりのたたき台"})
	if err != nil {
		return err
	}
	sent, err := user(yesterday(17, 55)).Send(ctx, app.DeskSendInput{GID: quote, Project: mobile, IncludeSubtasks: true}, nil)
	if err != nil {
		return err
	}
	if err := refuse(ctx, st, sent.TaskGID, yesterday(18, 2)); err != nil {
		return err
	}

	// Today: the agent's steps for an issue, and notes it deletes later.
	fix := task(ai(45*time.Minute), desk.NewTask{ProjectGID: memo, Name: "#123 を直す手順", DueOn: day(0),
		NotesMD: "ログインの直後に一覧が空になる不具合。再現テストを書いてから直し、PR を出す。"})
	repro := task(ai(44*time.Minute), desk.NewTask{ParentGID: fix, Name: "再現テストを書く"})
	patch := task(ai(44*time.Minute), desk.NewTask{ParentGID: fix, Name: "直す"})
	task(ai(43*time.Minute), desk.NewTask{ParentGID: fix, Name: "PR を出す"})
	notes := task(ai(42*time.Minute), desk.NewTask{ProjectGID: memo, Name: "調査メモ"})
	task(ai(42*time.Minute), desk.NewTask{ParentGID: notes, Name: "ログを読む"})
	task(ai(41*time.Minute), desk.NewTask{ParentGID: notes, Name: "キャッシュの中身を見る"})
	// The user's own: a draft, and a plan sent to Asana (waiting for the sync: offline).
	task(user(ago(30*time.Minute)), desk.NewTask{ProjectGID: memo, Name: "来週の発表の下書き", DueOn: day(friday)})
	plan := task(user(ago(26*time.Minute)), desk.NewTask{ProjectGID: memo, Name: "API の移行案",
		NotesMD: "古い API を使っている画面を、新しい API に移す順番の案。"})
	if err != nil {
		return err
	}
	if _, err := user(ago(25*time.Minute)).Send(ctx, app.DeskSendInput{GID: plan, Project: mobile, IncludeSubtasks: true}, nil); err != nil {
		return err
	}
	// The agent goes on: deletes its old notes, adds a step, comments, completes, rewrites.
	if _, err := ai(20*time.Minute).DeleteTask(ctx, notes); err != nil {
		return err
	}
	task(ai(15*time.Minute), desk.NewTask{ProjectGID: memo, Name: "CHANGELOG に書く"})
	keep(ai(12*time.Minute).AddComment(ctx, fix, s("原因は、ログインの前に読んだキャッシュを使い回していたこと。")))
	done := true
	_, e := ai(5*time.Minute).UpdateTask(ctx, repro, desk.TaskChanges{Completed: &done})
	keep("", e)
	how := s("キャッシュを読み直す処理を足す")
	_, e = ai(2*time.Minute).UpdateTask(ctx, patch, desk.TaskChanges{NotesMD: &how})
	keep("", e)
	return err
}

// seedArticle adds, for -article, the user's note on topGID: a comment of its thread on the
// desk (written in the TUI), which stays local and is not sent to Asana.
func seedArticle(ctx context.Context, st *store.Store, backups string, now time.Time) error {
	d := wire.UseCases(st).WithDesk(desk.ByTUI, backups).Desk(func() time.Time { return now.Add(-10 * time.Minute) })
	_, err := d.AddComment(ctx, topGID, s(articleNote))
	return err
}

// refuse answers the send of a local-only task (the create queued as local, its Asana
// task) as Asana refusing it does: the create is dropped, and the task goes back to the
// desk.
func refuse(ctx context.Context, st *store.Store, local string, at time.Time) error {
	ops, err := st.ListOps(ctx)
	if err != nil {
		return err
	}
	for _, op := range ops {
		if op.TaskGID == local && op.Kind == store.OpCreateTask {
			_, _, err := st.DiscardRejectedSend(ctx, op.ID, "", at)
			return err
		}
	}
	return fmt.Errorf("no create of %s is queued", local)
}

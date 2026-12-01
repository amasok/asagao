// Command demodata fills a new local store with made-up projects, tasks and people, for the
// screenshots of the documentation (docs/images). It never talks to Asana: it writes the
// store directly, the way the TUI's tests do.
//
//	tmp=$(mktemp -d)
//	go run ./scripts/demodata -db "$tmp/data/asagao/store.db"
//	XDG_DATA_HOME=$tmp/data XDG_CONFIG_HOME=$tmp/config go run ./cmd/asagao --offline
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

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

func main() {
	db := flag.String("db", "", "path of the new store.db (must not exist)")
	flag.Parse()
	if *db == "" {
		fmt.Fprintln(os.Stderr, "demodata: -db is required")
		os.Exit(2)
	}
	if err := run(context.Background(), *db, time.Now()); err != nil {
		fmt.Fprintln(os.Stderr, "demodata:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, path string, now time.Time) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists (give the path of a new store)", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	st, err := store.Open(ctx, path)
	if err != nil {
		return err
	}
	defer st.Close()
	return seed(ctx, st, now)
}

const (
	ws = "9000000000000001"
	me = "9000000000000100"
)

func seed(ctx context.Context, st *store.Store, now time.Time) error {
	day := func(d int) string { return now.AddDate(0, 0, d).Format("2006-01-02") }
	ref := func(gid, name string) *model.Ref { return &model.Ref{GID: gid, Name: name} }
	people := []model.User{
		{GID: me, Name: "山田 花子", Email: "hanako@example.com"},
		{GID: "9000000000000101", Name: "佐藤 美咲", Email: "misaki@example.com"},
		{GID: "9000000000000102", Name: "鈴木 健太", Email: "kenta@example.com"},
		{GID: "9000000000000103", Name: "高橋 陽菜", Email: "hina@example.com"},
		{GID: "9000000000000104", Name: "田中 翔", Email: "sho@example.com"},
	}
	who := func(i int) *model.Ref { return ref(people[i].GID, people[i].Name) }
	var members []model.Ref
	for i := range people {
		members = append(members, *who(i))
	}
	teamWeb := ref("9000000000000201", "プロダクト")
	teamOps := ref("9000000000000202", "コーポレート")

	projects := []model.Project{
		{GID: "9000000000001001", Name: "Web サイトリニューアル", Color: "light-green", Team: teamWeb, Owner: who(0), StartOn: day(-20), DueOn: day(40)},
		{GID: "9000000000001002", Name: "モバイルアプリ v2", Color: "light-blue", Team: teamWeb, Owner: who(2)},
		{GID: "9000000000001003", Name: "デザインシステム", Color: "light-purple", Team: teamWeb, Owner: who(3)},
		{GID: "9000000000001004", Name: "採用 2027", Color: "light-orange", Team: teamOps, Owner: who(1)},
		{GID: "9000000000001005", Name: "社内勉強会", Color: "light-yellow", Team: teamOps, Owner: who(4)},
	}
	for i := range projects {
		projects[i].Workspace = ref(ws, "サンプル株式会社")
		projects[i].Members = members
	}
	web := projects[0].GID

	steps := []error{
		st.SetMeGID(ctx, me),
		st.UpsertWorkspaces(ctx, []model.Workspace{{GID: ws, Name: "サンプル株式会社", IsOrganization: true}}),
		st.UpsertUsers(ctx, people),
		st.ReplaceTeams(ctx, ws, []model.Team{{GID: teamWeb.GID, Name: teamWeb.Name}, {GID: teamOps.GID, Name: teamOps.Name}}),
		st.UpsertProjects(ctx, ws, projects, me),
		st.ReplaceFavoriteProjects(ctx, ws, []model.Ref{{GID: web, Name: projects[0].Name}}),
		st.UpsertTags(ctx, []model.Tag{
			{GID: "9000000000003001", Name: "デザイン", Color: "light-purple", Workspace: ref(ws, "")},
			{GID: "9000000000003002", Name: "急ぎ", Color: "dark-red", Workspace: ref(ws, "")},
			{GID: "9000000000003003", Name: "SEO", Color: "light-teal", Workspace: ref(ws, "")},
		}),
		st.ReplaceSections(ctx, web, []model.Section{
			{GID: "9000000000002001", Name: "企画"},
			{GID: "9000000000002002", Name: "デザイン"},
			{GID: "9000000000002003", Name: "実装"},
			{GID: "9000000000002004", Name: "公開準備"},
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
			rs = append(rs, model.Ref{GID: gids[n], Name: n})
		}
		return rs
	}
	created := now.AddDate(0, 0, -14)
	task := func(gid, name string, sec string, assignee int, due string) model.Task {
		t := model.Task{
			GID: gid, Name: name, Memberships: in(sec), DueOn: due,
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
	top := task("9000000000004001", "トップページのデザインを確定する", design, 0, day(2))
	top.StartOn = day(-3)
	top.Notes = "来週の定例までに、トップページのデザインを 1 案に絞ります。\n\n- ヒーロー画像は 2 案から選ぶ\n- スマートフォンでの見え方を確かめる\n- 確定したら実装のタスクに渡す"
	top.HTMLNotes = "<body>来週の定例までに、トップページのデザインを <strong>1 案</strong>に絞ります。\n<ul><li>ヒーロー画像は 2 案から選ぶ</li><li>スマートフォンでの見え方を確かめる</li><li>確定したら実装のタスクに渡す</li></ul></body>"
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
		other("9000000000004201", "アプリのレビュー依頼に返事をする", 1, day(0)),
		other("9000000000004202", "面接の日程を調整する", 3, day(1)),
		other("9000000000004203", "勉強会の資料をまとめる", 4, day(4)),
	)
	if err := st.UpsertTasks(ctx, tasks); err != nil {
		return err
	}
	if err := st.ReplaceStories(ctx, top.GID, []model.Story{
		{GID: "9000000000005001", Type: "system", ResourceSubtype: "assigned", Text: "山田 花子 に割り当てました", CreatedBy: who(0), CreatedAt: created},
		{GID: "9000000000005002", Type: "comment", ResourceSubtype: "comment_added", Text: "ヒーロー画像の 2 案を並べました。B 案が良さそうです。", HTMLText: "<body>ヒーロー画像の 2 案を並べました。B 案が良さそうです。</body>", CreatedBy: who(3), CreatedAt: now.AddDate(0, 0, -1)},
		{GID: "9000000000005003", Type: "comment", ResourceSubtype: "comment_added", Text: "ありがとうございます。B 案で進めましょう。", HTMLText: "<body>ありがとうございます。B 案で進めましょう。</body>", CreatedBy: who(0), CreatedAt: now.Add(-3 * time.Hour)},
	}, now); err != nil {
		return err
	}
	return seedOutbox(ctx, st, now, day)
}

// seedOutbox queues a few changes, as if made offline, for the screenshot of the outbox
// (!): some waiting to be sent, one in conflict with a change made in Asana, and one that
// Asana refused. They stay local: the screenshots run with --offline.
func seedOutbox(ctx context.Context, st *store.Store, now time.Time, day func(int) string) error {
	changes := []struct {
		gid     string
		changes map[string]any
	}{
		{"9000000000004020", map[string]any{"due_on": day(6)}},
		{"9000000000004012", map[string]any{"due_on": day(3)}},
		{"9000000000004041", map[string]any{"name": "公開のお知らせを書く"}},
	}
	for _, c := range changes {
		if err := st.UpdateTaskLocal(ctx, c.gid, c.changes, now); err != nil {
			return err
		}
	}
	if _, err := st.AddCommentLocal(ctx, "9000000000004001", "実装の担当に共有しました。", store.UserRef{GID: me, Name: "山田 花子"}, now); err != nil {
		return err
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
			err = st.MarkOpFailed(ctx, op.ID, errors.New("403 Forbidden: このタスクを変更する権限がありません"))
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

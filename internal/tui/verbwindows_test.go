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

// The second stage of the verbs keymap (Issue #326, openspec tui-verbs design-2.md): the
// windows of s, m and o, the confirmations, d, and the headings.

// verbStore is boardStore with what the second stage's designs show: the fields 優先度,
// 見積もり and 担当チーム on Web サイト改修, a start date, the local projects 作業メモ (API の移行案
// with three subtasks and five comments) and ブログ下書き (which lists phone, a reference),
// and the GitHub Project acme/1.
func verbStore(t *testing.T) *store.Store {
	t.Helper()
	return verbStoreOf(t, "web")
}

// verbLogin is the task login of verbStoreOf(web), with its fields.
func verbLogin(web string) asana.Task {
	level := asana.CustomField{GID: "cf-level", Name: "優先度", ResourceSubtype: store.CFEnum, EnumOptions: []asana.EnumOption{
		{GID: "high", Name: "高", Color: "red"}, {GID: "mid", Name: "中", Color: "yellow"}, {GID: "low", Name: "低", Color: "blue"}}}
	size := asana.CustomField{GID: "cf-size", Name: "見積もり", ResourceSubtype: store.CFNumber}
	team := asana.CustomField{GID: "cf-team", Name: "担当チーム", ResourceSubtype: store.CFText}
	if web == seeWeb { // (what cards show and views.toml take digits only)
		level.GID, size.GID, team.GID = "3001", "3002", "3003"
	}
	three, shown := 3.0, "3"
	level.EnumValue, size.NumberValue, size.DisplayValue = &asana.EnumOption{GID: "high", Name: "高", Color: "red"}, &three, &shown
	return asana.Task{GID: "login", Name: "ログイン画面の文言を直す", DueOn: "2026-12-22", StartOn: "2026-12-21", Assignee: &asana.Ref{GID: "sato", Name: "佐藤 花子"},
		PermalinkURL: "https://app.asana.com/0/web/login", Tags: []asana.Ref{{GID: "tag1", Name: "文言"}}, NumSubtasks: 2,
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: web}, Section: &asana.Ref{GID: "doing"}}},
		Notes:       "ボタンの文言を「送信」から「ログイン」に直す。英語の画面は「Sign in」にそろえる。",
		Followers:   []asana.Ref{{GID: "sato", Name: "佐藤 花子"}, {GID: "suzuki", Name: "鈴木 一郎"}},
		CreatedAt:   boardNow.AddDate(0, 0, -9), ModifiedAt: boardNow.Add(-time.Hour), CustomFields: []asana.CustomField{level, size, team}}
}

func verbStoreOf(t *testing.T, web string) *store.Store {
	t.Helper()
	ctx := context.Background()
	st := boardStoreOf(t, web)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	login := verbLogin(web)
	in := login.Memberships
	var fields []asana.CustomFieldSetting
	for _, f := range login.CustomFields {
		f.EnumValue, f.NumberValue, f.DisplayValue = nil, nil, nil
		fields = append(fields, asana.CustomFieldSetting{CustomField: f})
	}
	must(st.ReplaceProjectCustomFields(ctx, web, fields))
	top := asana.Task{GID: "top", Name: "トップページの案を決める", DueOn: "2026-12-25", Assignee: &asana.Ref{GID: "yamada", Name: "山田 太郎"},
		PermalinkURL: "https://app.asana.com/0/web/top", Tags: []asana.Ref{{GID: "tag2", Name: "デザイン"}}, Memberships: in,
		CreatedAt: boardNow.AddDate(0, 0, -9), ModifiedAt: boardNow.Add(-time.Hour)}
	must(st.UpsertTasks(ctx, []asana.Task{login, top}))

	me := newDeskWriter(t, st, desk.ByTUI, boardNow.Add(-2*time.Hour))
	memo := me.project("作業メモ")
	blog := me.project("ブログ下書き")
	draft, err := me.d.CreateSection(ctx, memo, "下書き", asana.Position{})
	must(err)
	todo, err := me.d.CreateSection(ctx, memo, "やること", asana.Position{})
	must(err)
	for _, name := range []string{"仕様を確かめる", "テストを足す", "文書を直す"} {
		me.task(desk.NewTask{ProjectGID: memo, SectionGID: todo, Name: name})
	}
	me.task(desk.NewTask{ProjectGID: blog, Name: "年末の振り返り"})
	ai := newDeskWriter(t, st, "mcp:claude", boardNow.Add(-time.Hour))
	api := ai.task(desk.NewTask{ProjectGID: memo, SectionGID: draft, Name: "API の移行案", NotesMD: "古い API を止めるまでの手順。2 段に分けるかどうかを決める。"})
	for _, name := range []string{"使っている場所を数える", "新しい API に向ける", "古い API を止める"} {
		ai.task(desk.NewTask{ParentGID: api, Name: name})
	}
	ai.now = boardNow.Add(-2 * time.Minute) // (it waits for an answer)
	for range 5 {
		_, err := ai.d.AddComment(ctx, api, "2 段に分けますか?")
		must(err)
	}
	_, err = me.d.LinkTasks(ctx, []string{"phone"}, blog, "")
	must(err)

	gen, err := st.LoginGitHub(ctx)
	must(err)
	status := ghmodel.ProjectField{ID: "F_S", Name: "Status", Type: ghmodel.FieldSingleSelect, Options: []ghmodel.FieldOption{
		{ID: "O_T", Name: "Todo", Color: "GREEN"}, {ID: "O_P", Name: "In Progress", Color: "YELLOW"}}}
	p := &ghmodel.Project{Spec: "acme/1", ID: "PVT_1", Owner: "acme", OwnerKind: ghmodel.OwnerUser, Number: 1, Title: "開発",
		UpdatedAt: boardNow, CanUpdate: true, Fields: []ghmodel.ProjectField{status, {ID: "F_D", Name: "締め切り", Type: ghmodel.FieldDate}}}
	w := readmodel.GitHubProjectWrite{Spec: "acme/1", Project: p, Round: true, Pass: "p", PassMark: "m", NewPass: true, Complete: true}
	for i, name := range []string{"同期を速くする", "一覧を直す"} {
		w.Items = append(w.Items, readmodel.GitHubItemWrite{Position: i, Item: ghmodel.ProjectItem{ID: "PVTI_" + string(rune('1'+i)), Type: ghmodel.ItemIssue,
			ContentID: "I_" + string(rune('1'+i)), Repo: "acme/web", Number: 10 + i, Title: name, State: "open", Author: "me",
			Values: map[string]ghmodel.FieldValue{"F_S": {Option: "O_T"}}, UpdatedAt: boardNow}})
	}
	w.Items[0].Item.Assignees, w.Items[0].Item.Labels = []string{"sato-hanako"}, []ghmodel.Label{{Name: "enhancement"}}
	_, err = st.SaveGitHub(ctx, gen, readmodel.GitHubSave{
		State:    map[string]string{"viewer_login": "me", "viewer_id": "U_me", "fetched_at": boardNow.UTC().Format(time.RFC3339)},
		Projects: &readmodel.GitHubProjectsSave{Specs: []string{"acme/1"}, Projects: []readmodel.GitHubProjectWrite{w}}}, boardNow)
	must(err)
	return st
}

// clock is a time that goes on by itself, so that what is asked can be answered (0.4 s).
type clock struct{ at time.Time }

func (c *clock) now() time.Time {
	c.at = c.at.Add(time.Second)
	return c.at
}

// verbsOver is verbsOn of verbStore in Japanese, 160 wide, with a clock that goes on.
func verbsOver(t *testing.T, st *store.Store, d Deps) *harness {
	t.Helper()
	if d.Now == nil {
		d.Now = (&clock{at: boardNow}).now
	}
	return verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 40, d)
}

// markThree marks the three tasks of the designs' screens of several.
func (h *harness) markThree() { h.markRows("login", "top", "form") }

// openMyTasks opens マイタスク in the list.
func (h *harness) openMyTasks() {
	h.t.Helper()
	for i, s := range h.m.scopes {
		if s.kind == scopeMyTasks {
			h.run(h.m.moveScope(i - h.m.scopeCursor))
			h.m.focus = paneList
			return
		}
	}
	h.t.Fatal("no マイタスク")
}

// openTask opens the local project 作業メモ on the task named name.
func (h *harness) openTask(name string) {
	h.t.Helper()
	h.openDeskProject("作業メモ")
	h.selectTaskNamed(name)
}

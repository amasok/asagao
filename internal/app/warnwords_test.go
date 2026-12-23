package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
)

// [local] send_warn_words (Issue #328): the words found in what a send sends.

// writeWarnWords sets them in the test's own settings (call it before the store is made).
func writeWarnWords(t *testing.T, words ...string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	b, err := json.Marshal(append([]string{}, words...)) // (a TOML array of strings too)
	if err != nil {
		t.Fatal(err)
	}
	writeFooter(t, "[local]\nsend_warn_words = "+string(b)+"\n", true)
}

func warnSaid(ws []app.WarnWord) []string {
	out := []string{}
	for _, w := range ws {
		out = append(out, w.Word+"/"+w.Where+"/"+w.Name)
	}
	return out
}

func wantWarn(t *testing.T, what string, got []app.WarnWord, want ...string) {
	t.Helper()
	if s := warnSaid(got); !slices.Equal(s, want) {
		t.Errorf("%s: %q, want %q", what, s, want)
	}
}

func TestWarnWordsTask(t *testing.T) {
	writeWarnWords(t, "社内", "confidential", "ｼｬｶﾞｲﾋ", "まだ無い", "極秘", "ＣＯＮＦＩＤＥＮＴＩＡＬ", "合言葉")
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "手順", NotesMD: "前書き\n\nこの社内勉強会の Ｃｏｎｆｉｄｅｎｔｉａｌ な話"})
	b := e.task(desk.NewTask{ParentGID: a, Name: "シャガイヒの資料", NotesMD: "社内"})
	_, err := e.desk().AddComment(e.ctx, b, "極秘")
	e.must(err)
	in := app.DeskSendInput{GID: a, Project: "新居", IncludeSubtasks: true, DryRun: true}

	p := e.send(in).DryRun
	// each once, where it is first; the same word written twice in the settings is one
	wantWarn(t, "sent", p.WarnWords, "社内/notes/", "confidential/notes/", "ｼｬｶﾞｲﾋ/name/シャガイヒの資料")
	wantWarn(t, "only in the comments", p.CommentWarnWords, "極秘/comment/シャガイヒの資料")
	if s := app.WarnWordsNote(i18n.Ja, p.WarnWords); s != "! 「社内」が説明にあります。ほか 2 語" {
		t.Errorf("said %q", s)
	}
	if s := app.WarnWordsNote(i18n.En, p.WarnWords[2:]); s != `! "ｼｬｶﾞｲﾋ" is in "シャガイヒの資料": the name` {
		t.Errorf("said %q", s)
	}
	b2, err := json.Marshal(p)
	e.must(err)
	if s := string(b2); strings.Contains(s, "極秘\",\"where") || !strings.Contains(s, `"warn_words":[{"word":"社内","where":"notes"},`) {
		t.Errorf("JSON %s", s)
	}

	in.IncludeComments = true
	p = e.send(in).DryRun
	wantWarn(t, "with the comments", p.WarnWords, "社内/notes/", "confidential/notes/", "ｼｬｶﾞｲﾋ/name/シャガイヒの資料", "極秘/comment/シャガイヒの資料")
	wantWarn(t, "only in the comments", p.CommentWarnWords)

	in.IncludeComments, in.IncludeSubtasks = false, false // the subtask stays: not looked at
	p = e.send(in).DryRun
	wantWarn(t, "without the subtask", p.WarnWords, "社内/notes/", "confidential/notes/")
	wantWarn(t, "without the subtask", p.CommentWarnWords)

	in.DryRun = false // told, not stopped
	if out := e.send(in); out.TaskGID == "" {
		t.Errorf("not sent: %+v", out)
	}
}

// Without words the preview is as before.
func TestWarnWordsNoneByDefault(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "社内", NotesMD: "社内"})
	p := e.send(app.DeskSendInput{GID: a, Project: "新居", DryRun: true}).DryRun
	b, err := json.Marshal(p)
	e.must(err)
	if p.WarnWords != nil || p.CommentWarnWords != nil || strings.Contains(string(b), "warn") {
		t.Errorf("%s", b)
	}
	if s := app.WarnWordsNote(i18n.Ja, nil); s != "" {
		t.Errorf("said %q", s)
	}
}

// The text of a custom field is looked at when it goes: the subtasks' only when asked for.
func TestWarnWordsFields(t *testing.T) {
	writeWarnWords(t, "社内", "極秘")
	e := newSendEnv(t)
	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p1", fieldSettings(true)))
	a := e.placedTask("手順")
	b := e.task(desk.NewTask{ParentGID: a, Name: "サブ"})
	for g, v := range map[string]string{a: "社内だけ", b: "極秘"} {
		_, err := e.relations().SetFieldHere(e.ctx, g, "cf3", v)
		e.must(err)
	}
	in := app.DeskSendInput{GID: a, IncludeSubtasks: true, DryRun: true}
	p := e.send(in).DryRun
	if len(p.WarnWords) != 1 || p.WarnWords[0].Word != "社内" || p.WarnWords[0].Where != app.WarnInField || p.WarnWords[0].Name == "" {
		t.Errorf("%+v", p.WarnWords)
	}
	in.WithSubtaskFields = true
	if p = e.send(in).DryRun; len(p.WarnWords) != 2 {
		t.Errorf("with the subtasks' values: %+v", p.WarnWords)
	}
}

func TestWarnWordsProject(t *testing.T) {
	writeWarnWords(t, "社内", "極秘", "部外秘", "合言葉", "概要だけ")
	e := newSendEnv(t)
	d := e.desk()
	prj, err := d.CreateProject(e.ctx, desk.NewProject{Name: "社内勉強会", NotesMD: "概要だけ"}) // (the notes are not sent)
	e.must(err)
	sec, err := d.CreateSection(e.ctx, prj, "部外秘の話", model.Position{})
	e.must(err)
	a := e.task(desk.NewTask{ProjectGID: prj, SectionGID: sec, Name: "準備"})
	e.task(desk.NewTask{ParentGID: a, Name: "会場", NotesMD: "極秘"})
	_, err = d.AddComment(e.ctx, a, "合言葉は山")
	e.must(err)

	sent, comments, err := d.ProjectSendWarnWords(e.ctx, prj, false)
	e.must(err)
	wantWarn(t, "sent", sent, "社内/name/", "部外秘/section/部外秘の話", "極秘/notes/会場")
	wantWarn(t, "comments", comments, "合言葉/comment/準備")
	sent, comments, err = d.ProjectSendWarnWords(e.ctx, prj, true)
	e.must(err)
	if len(sent) != 4 || comments != nil {
		t.Errorf("with the comments: %+v, %+v", sent, comments)
	}
	if s := app.WarnWordsNote(i18n.Ja, sent[1:2]); s != "! 「部外秘」がセクション「部外秘の話」の名前にあります" {
		t.Errorf("said %q", s)
	}
}

// What a send to GitHub adds (the signature, the marker) and its comments are not looked at.
func TestWarnWordsGitHub(t *testing.T) {
	writeWarnWords(t, "asagao", "claude", "残す", "下調べ", "メモ", "aaaa")
	ctx := context.Background()
	_, d, g := deskToGitHub(t, false, "mcp:claude-code")
	in := app.SendInput{From: g, To: gid.PlaceGitHub, Subtasks: true, DryRun: true, Target: app.DeskGitHubTarget{Project: "amasok/1"}}
	out, err := d.SendTo(ctx, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantWarn(t, "GitHub", out.GitHub.WarnWords, "メモ/notes/", "下調べ/name/下調べ")
	digest := out.GitHub.Digest
	writeWarnWords(t) // the words are not part of what was confirmed
	if out, err = d.SendTo(ctx, in, nil); err != nil || out.GitHub.Digest != digest || out.GitHub.WarnWords != nil {
		t.Errorf("%+v %v", out.GitHub, err)
	}
}

func TestWarnWordsComment(t *testing.T) {
	writeWarnWords(t, "送信", "社内", "ソファ")
	e := newSendEnv(t)
	g := e.thread("t1", "これは社\u200b内の話")
	pv, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, DryRun: true})
	e.must(err)
	if !strings.Contains(pv.Preview.Signature, "送信") {
		t.Fatalf("signature %q", pv.Preview.Signature)
	}
	wantWarn(t, "comment", pv.Preview.WarnWords, "社内/comment/")
}

// Asana gets the text converted, so a word is looked for as it is read there too: the
// Markdown inside or around it does not hide it. As written it is looked for as well (the
// address of a link).
func TestWarnWordsMarkdown(t *testing.T) {
	writeWarnWords(t, "社内", "project_x", "R&D", "secret.example", "Project Y")
	e := newSendEnv(t)
	for md, want := range map[string]string{
		"社**内**向け":                          "社内",
		`project\_x\_y`:                     "project_x",
		"R&amp;D の話":                        "R&D",
		"&#31038;&#20869;":                  "社内",
		"社&#8203;内":                         "社内",
		"社[内](https://example.com)":         "社内",
		"[ここ](https://secret.example/a)":    "secret.example",
		"the Project\nY and the project  z": "Project Y",
	} {
		p := e.send(app.DeskSendInput{GID: e.task(desk.NewTask{Name: "手順", NotesMD: md}), Project: "新居", DryRun: true}).DryRun
		wantWarn(t, md, p.WarnWords, want+"/notes/")
		pv, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: e.thread("t1", md), Auto: true, DryRun: true})
		e.must(err)
		wantWarn(t, "comment "+md, pv.Preview.WarnWords, want+"/comment/")
	}
}

// GitHub gets the body without asagao's markers, and names cut in the checklist.
func TestWarnWordsGitHubAsSent(t *testing.T) {
	writeWarnWords(t, "社内", "極秘", "部外")
	ctx := context.Background()
	st, d, g := deskToGitHub(t, false, desk.ByTUI)
	notes := "社<!-- asagao:send:内 部**外**"
	if _, err := st.DeskUpdateTask(ctx, g, desk.TaskChanges{NotesMD: &notes}, desk.ByTUI, ghNow, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeskCreateTask(ctx, desk.NewTask{ParentGID: g, Name: strings.Repeat("長", 250) + "極秘"}, desk.ByTUI, ghNow); err != nil {
		t.Fatal(err)
	}
	out, err := d.SendTo(ctx, app.SendInput{From: g, To: gid.PlaceGitHub, DryRun: true, Target: app.DeskGitHubTarget{Project: "amasok/1"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantWarn(t, "GitHub", out.GitHub.WarnWords, "社内/notes/", "部外/notes/")
}

// A name is one line that shows, cut: it cannot disturb the line it is said in.
func TestWarnWordsNameIsSafe(t *testing.T) {
	writeWarnWords(t, "社内")
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "手順"})
	e.task(desk.NewTask{ParentGID: a, Name: "社内\u202e" + strings.Repeat("長", 300)})
	p := e.send(app.DeskSendInput{GID: a, Project: "新居", IncludeSubtasks: true, DryRun: true}).DryRun
	if len(p.WarnWords) != 1 {
		t.Fatalf("%+v", p.WarnWords)
	}
	s := app.WarnWordsNote(i18n.Ja, p.WarnWords)
	if strings.ContainsAny(s, "\u202e\n\x1b") || len([]rune(s)) > 150 {
		t.Errorf("said %q", s)
	}
}

// 50 words over descriptions of 65,000 characters take no time to speak of.
func TestWarnWordsBig(t *testing.T) {
	words := make([]string, 50)
	for i := range words {
		words[i] = fmt.Sprintf("%s%02d", strings.Repeat("あ", 38), i)
	}
	writeWarnWords(t, words...)
	e := newSendEnv(t)
	notes := strings.Repeat("あ", 64_900)
	a := e.task(desk.NewTask{Name: "大きい", NotesMD: notes + words[49]})
	start := time.Now()
	p := e.send(app.DeskSendInput{GID: a, Project: "新居", DryRun: true}).DryRun
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
	wantWarn(t, "big", p.WarnWords, words[49]+"/notes/")
}

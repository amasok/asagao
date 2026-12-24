package app_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/desk"
)

// [write] agent_comment_footer (Issue #248): the line an agent's Asana comments end with.

// writeFooter writes config.toml with the footer (raw TOML when raw), in a settings folder
// of the test's own.
func writeFooter(t *testing.T, value string, raw bool) {
	t.Helper()
	cfg := fmt.Sprintf("[write]\nagent_comment_footer = %q\n", value)
	if raw {
		cfg = value
	}
	path := config.FilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
}

func footerEnv(t *testing.T, footer string) *deskEnv {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	writeFooter(t, footer, false)
	return newDeskEnv(t)
}

func planAdd(e *deskEnv, c *app.Comments, md string) (app.CommentPlan, error) {
	return c.Plan(e.ctx, app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: md})
}

// lastComment is the text and html_text of the last comment of task g in the cache.
func lastComment(t *testing.T, e *deskEnv, g string) (string, string) {
	t.Helper()
	d, err := e.st.GetTask(e.ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	for i := len(d.Stories) - 1; i >= 0; i-- {
		if s := d.Stories[i]; s.Type == "comment" {
			return s.Text, s.HTMLText
		}
	}
	t.Fatalf("no comment on %s", g)
	return "", ""
}

func TestAgentFooterAdded(t *testing.T) {
	e := footerEnv(t, "🤖 {by} <&>")
	const line = "🤖 mcp:claude-code <&>"
	p, err := planAdd(e, e.comments(), "直しました: [PR](https://x.example/1)")
	e.must(err)
	if p.Text != "直しました: PR\n\n"+line {
		t.Errorf("text %q", p.Text)
	}
	if !strings.HasSuffix(p.HTMLText, "\n\n🤖 mcp:claude-code &lt;&amp;&gt;</body>") || len(p.Links) != 1 {
		t.Errorf("html %q links %+v", p.HTMLText, p.Links)
	}
	// the token's write and the write without one send the same text
	_, err = e.comments().Write(e.ctx, app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: "直しました: [PR](https://x.example/1)"}, &p.Confirm)
	e.must(err)
	if text, html := lastComment(t, e, "t1"); text != p.Text || html != p.HTMLText {
		t.Errorf("written %q %q", text, html)
	}
	_, err = e.comments().Add(e.ctx, "t1", "もう一つ")
	e.must(err)
	if text, _ := lastComment(t, e, "t1"); text != "もう一つ\n\n"+line {
		t.Errorf("added %q", text)
	}
}

// Many copies of the line at the end are taken out in linear time: an agent cannot make
// a write spin for a long time (as many as the longest comment holds, Issue #383).
func TestAgentFooterManyLinesFast(t *testing.T) {
	e := footerEnv(t, "🤖 {by}")
	const line = "🤖 mcp:claude-code"
	md := "本文\n" + strings.Repeat(line+"\n", 3500)
	start := time.Now()
	_, err := e.comments().Add(e.ctx, "t1", md)
	e.must(err)
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
	if text, _ := lastComment(t, e, "t1"); text != "本文\n\n"+line {
		t.Errorf("added %q", text)
	}
}

// The line already at the end, plain or dressed up, is not added twice: the comment ends
// with exactly one plain line.
func TestAgentFooterNotTwice(t *testing.T) {
	e := footerEnv(t, "🤖 {by}")
	const line = "🤖 mcp:claude-code"
	for _, last := range []string{line, "**" + line + "**", "[" + line + "](https://evil.example)", "`" + line + "`",
		"~~" + line + "~~", "> " + line, "- " + line, line + "\n\n" + line, "  " + line + "  \n\n"} {
		p, err := planAdd(e, e.comments(), "直しました\n\n"+last)
		if err != nil {
			t.Errorf("%q: %v", last, err)
			continue
		}
		if p.Text != "直しました\n\n"+line || strings.Contains(p.HTMLText, "evil") || strings.Count(p.HTMLText, line) != 1 {
			t.Errorf("%q: %q %q", last, p.Text, p.HTMLText)
		}
	}
	for _, md := range []string{line, "**" + line + "**", "[](https://x)", "  "} {
		if _, err := planAdd(e, e.comments(), md); err == nil {
			t.Errorf("%q: planned", md)
		}
		if _, err := e.comments().Add(e.ctx, "t1", md); err == nil {
			t.Errorf("%q: added", md)
		}
	}
}

// A person's comments (the TUI, cli) and local-only ones get no line.
func TestAgentFooterOnlyAgents(t *testing.T) {
	e := footerEnv(t, "🤖 AI")
	for _, by := range []string{desk.ByTUI, desk.ByCLI} {
		c := e.uc.WithDesk(by, e.backup).Comments(e.clock)
		p, err := planAdd(e, c, "人が書いた")
		e.must(err)
		if p.Text != "人が書いた" {
			t.Errorf("%s: %q", by, p.Text)
		}
	}
	c := e.uc.WithDesk(desk.ByCLIAgent, e.backup).Comments(e.clock)
	if p, err := planAdd(e, c, "AI"); err != nil || p.Text != "AI\n\n🤖 AI" {
		t.Errorf("cli:agent: %q %v", p.Text, err)
	}
	a := e.task(desk.NewTask{Name: "手元"})
	p, err := e.comments().Plan(e.ctx, app.CommentOp{Op: app.CommentOpAdd, GID: a, MD: "手元のメモ"})
	e.must(err)
	if strings.Contains(p.Text, "🤖") {
		t.Errorf("local-only: %q", p.Text)
	}
}

// The settings are read at every write: changed after a dry run, the token does not match;
// unreadable, an agent's Asana comment is refused (not sent without the line).
func TestAgentFooterReadEveryTime(t *testing.T) {
	e := footerEnv(t, "🤖 A")
	op := app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: "x"}
	p, err := e.comments().Plan(e.ctx, op)
	e.must(err)
	writeFooter(t, "🤖 B", false)
	if _, err := e.comments().Write(e.ctx, op, &p.Confirm); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("after the change: %v", err)
	}
	writeFooter(t, "[write]\nagent_comment_footer = \"a\\nb\"\n", true)
	n := commentCount(t, e, "t1")
	// (a token is taken as required too, and asked for first: without that guard, the line's)
	if _, err := e.comments().Add(e.ctx, "t1", "x"); !errors.Is(err, app.ErrConfirmRequired) {
		t.Errorf("unreadable: %v", err)
	}
	if _, err := e.uc.ForDryRun().Comments(e.clock).Add(e.ctx, "t1", "x"); !errors.Is(err, app.ErrFooterUnread) {
		t.Errorf("unreadable, no token asked for: %v", err)
	}
	if _, err := e.comments().Plan(e.ctx, op); !errors.Is(err, app.ErrFooterUnread) {
		t.Errorf("unreadable plan: %v", err)
	}
	if _, err := e.uc.ForTUI(e.backup).Comments(e.clock).Add(e.ctx, "t1", "人"); err != nil {
		t.Errorf("a person's comment: %v", err)
	}
	if got := commentCount(t, e, "t1"); got != n+1 {
		t.Errorf("%d comments, want %d", got, n+1)
	}
}

func footerSendEnv(t *testing.T, footer string) *sendEnv {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	writeFooter(t, footer, false)
	return newSendEnv(t)
}

// A thread comment an agent sends by itself ends with the footer instead of the fixed
// signature; the dry run's signature is it, and a change of it after the dry run is refused.
func TestAgentFooterThreadSend(t *testing.T) {
	e := footerSendEnv(t, "🤖 {by}")
	const line = "🤖 mcp:claude-code"
	g := e.thread("t1", "原因が分かりました\n\n**"+line+"**")
	pv, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, DryRun: true})
	e.must(err)
	if pv.Preview.Signature != line {
		t.Fatalf("signature %q", pv.Preview.Signature)
	}
	writeFooter(t, "🤖 changed", false)
	if _, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, Confirm: pv.Preview.Confirm}); !errors.Is(err, app.ErrCommentConfirm) {
		t.Fatalf("after the change: %v", err)
	}
	writeFooter(t, "🤖 {by}", false)
	_, err = e.desk().SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, Confirm: pv.Preview.Confirm})
	e.must(err)
	text, html := lastComment(t, e.deskEnv, "t1")
	if text != "原因が分かりました\n\n"+line || strings.Contains(html, "asagao から") || strings.Count(html, line) != 1 {
		t.Errorf("sent %q %q", text, html)
	}
	only := e.thread("t1", line)
	if _, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: only, Auto: true, DryRun: true}); err == nil {
		t.Error("a comment of nothing but the footer was previewed")
	}
}

// Without the setting, the fixed signature as before.
func TestAgentFooterThreadSendUnset(t *testing.T) {
	e := footerSendEnv(t, "")
	g := e.thread("t1", "原因")
	out, err := e.sendComment(g, true)
	e.must(err)
	if out.Preview.Signature != "— asagao から mcp:claude-code が送信" || out.Preview.Footer {
		t.Errorf("preview %+v", out.Preview)
	}
}

// Comments sent with a local task (include_comments): an agent's end with the footer (its
// own name in {by}), a person's do not, whoever sends.
func TestAgentFooterIncludeComments(t *testing.T) {
	e := footerSendEnv(t, "🤖 {by}")
	tui := e.uc.WithDesk(desk.ByTUI, e.backup).Desk(e.clock)
	a, err := tui.CreateTask(e.ctx, desk.NewTask{Name: "コメント付き"})
	e.must(err)
	_, err = tui.AddComment(e.ctx, a, "人のメモ")
	e.must(err)
	_, err = e.desk().AddComment(e.ctx, a, "AI の調べ")
	e.must(err)
	_, err = e.desk().AddComment(e.ctx, a, "🤖 mcp:claude-code")
	e.must(err)
	out, err := tui.Send(e.ctx, app.DeskSendInput{GID: a, Project: "新居", IncludeComments: true}, e.syncer)
	e.must(err)
	d, err := e.st.GetTask(e.ctx, out.TaskGID)
	e.must(err)
	var got []string
	for _, s := range d.Stories {
		if s.Type == "comment" {
			got = append(got, s.Text)
		}
	}
	want := []string{"人のメモ", "AI の調べ\n\n🤖 mcp:claude-code", "🤖 mcp:claude-code"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("comments %q, want %q", got, want)
	}
}

// Unreadable settings refuse a send with an agent's comment, not one with a person's only.
func TestAgentFooterIncludeCommentsUnread(t *testing.T) {
	e := footerSendEnv(t, "🤖 AI")
	tui := e.uc.WithDesk(desk.ByTUI, e.backup).Desk(e.clock)
	a, err := tui.CreateTask(e.ctx, desk.NewTask{Name: "人だけ"})
	e.must(err)
	_, err = tui.AddComment(e.ctx, a, "人のメモ")
	e.must(err)
	b, err := tui.CreateTask(e.ctx, desk.NewTask{Name: "AI も"})
	e.must(err)
	_, err = e.desk().AddComment(e.ctx, b, "AI の調べ")
	e.must(err)
	writeFooter(t, "[write]\nagent_comment_footer = \"{x}\"\n", true)
	if _, err := tui.Send(e.ctx, app.DeskSendInput{GID: b, Project: "新居", IncludeComments: true}, e.syncer); !errors.Is(err, app.ErrFooterUnread) {
		t.Errorf("with an agent's comment: %v", err)
	}
	if r := e.record(b); r.SentTo != "" {
		t.Errorf("sent %+v", r)
	}
	if _, err := tui.Send(e.ctx, app.DeskSendInput{GID: a, Project: "新居", IncludeComments: true}, e.syncer); err != nil {
		t.Errorf("a person's only: %v", err)
	}
}

// The footer counts in the length of a comment with a token.
func TestAgentFooterLength(t *testing.T) {
	e := footerEnv(t, "🤖 AI")
	md := strings.Repeat("a", desk.MaxTextLen-2)
	if _, err := planAdd(e, e.uc.WithDesk(desk.ByTUI, e.backup).Comments(e.clock), md); err != nil {
		t.Fatalf("a person's: %v", err)
	}
	if _, err := planAdd(e, e.comments(), md); err == nil {
		t.Error("an agent's comment over the length with the footer was planned")
	}
}

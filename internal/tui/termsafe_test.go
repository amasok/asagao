package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/asana"
)

// A task name, notes or comment with escape sequences in it must not reach the terminal as
// control sequences: Bubble Tea passes APC (kitty graphics) and OSC 8 through as they are.
func TestTUIRenderIsTerminalSafe(t *testing.T) {
	const evil = "\x1b]52;c;ZXZpbA==\x07\x1b]8;;https://evil.example\x1b\\\x1b_Ga=T;AAAA\x1b\\\x1bP1$qm\x1b\\\u009b2J"
	st := fixtureStore(t)
	ctx := context.Background()
	ref := func(gid, name string) *asana.Ref { return &asana.Ref{GID: gid, Name: name} }
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "e1", Name: "悪い" + evil, Notes: "本文" + evil, DueOn: "2026-11-01",
		Assignee:    ref("me", "Me"),
		Memberships: []asana.Membership{{Project: ref("p1", ""), Section: ref("s1", "")}}}}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceStories(ctx, "e1", []asana.Story{{GID: "c1", Type: "comment", Text: "コメント" + evil,
		CreatedBy: ref("u2", "Partner"+evil)}}, testNow); err != nil {
		t.Fatal(err)
	}
	m := New(ctx, onStore(st, Deps{Now: func() time.Time { return testNow }}))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 160, Height: 50})
	h.run(m.Init())
	if h.selected() != "e1" {
		t.Fatalf("selected %q, want e1\n%s", h.selected(), h.screen())
	}
	h.key("enter") // open the detail with notes and comments
	frame := h.m.render()
	if !strings.Contains(h.screen(), "本文") || !strings.Contains(h.screen(), "コメント") {
		t.Fatalf("the detail should show notes and comments:\n%s", h.screen())
	}
	for _, bad := range []string{"\x1b]", "\x1b_", "\x1bP", "\x07", "\u009b", "\x1b\\"} {
		if strings.Contains(frame, bad) {
			t.Errorf("frame contains %q", bad)
		}
	}
}

// Links in a description become clickable (OSC 8) only for http, https and mailto: a link
// to file:, vscode:, x-man-page: and the like would start an application with one
// cmd+click (#113). Their text and URL still show, as plain text.
func TestTUIMarkdownLinksOnlyWebSchemesClickable(t *testing.T) {
	st := fixtureStore(t)
	ctx := context.Background()
	ref := func(gid, name string) *asana.Ref { return &asana.Ref{GID: gid, Name: name} }
	html := `<body>` +
		`<a href="file:///Applications/Calculator.app">計算機</a> ` +
		`<a href="x-man-page://ls">マニュアル</a> ` +
		`<a href="vscode://file/etc/passwd">エディタ</a> ` +
		`<a href="FILE:///etc">大文字</a> ` +
		`<a href="javascript:alert(1)">スクリプト</a> ` +
		`<a href="https://example.com/a">ウェブ</a> ` +
		`<a href="HTTP://example.com/b">大文字のウェブ</a> ` +
		`<a href="mailto:me@example.com">メール</a></body>`
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "l1", Name: "リンク", HTMLNotes: html, Notes: "リンク", DueOn: "2026-11-01",
		Assignee:    ref("me", "Me"),
		Memberships: []asana.Membership{{Project: ref("p1", ""), Section: ref("s1", "")}}}}); err != nil {
		t.Fatal(err)
	}
	m := New(ctx, onStore(st, Deps{Now: func() time.Time { return testNow }}))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 200, Height: 50})
	h.run(m.Init())
	if h.selected() != "l1" {
		t.Fatalf("selected %q, want l1\n%s", h.selected(), h.screen())
	}
	h.key("enter")
	frame := h.m.render()
	for _, text := range []string{"計算機", "file:///Applications/Calculator.app", "x-man-page://ls", "ウェブ"} {
		if !strings.Contains(h.screen(), text) {
			t.Errorf("the detail should still show %q:\n%s", text, h.screen())
		}
	}
	for _, bad := range []string{"file:", "FILE:", "x-man-page:", "vscode:", "javascript:"} {
		if strings.Contains(frame, ";"+bad) {
			t.Errorf("frame has a clickable %s link", bad)
		}
	}
	for _, good := range []string{";https://example.com/a\x07", ";HTTP://example.com/b\x07", ";mailto:me@example.com\x07"} {
		if !strings.Contains(frame, good) {
			t.Errorf("frame lacks the clickable link %q", good)
		}
	}
}

func TestClickableLinksOnly(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"\x1b]8;id=1;file:///x\x07本文\x1b]8;;\x07", "本文\x1b]8;;\x07"},
		{"\x1b]8;id=1;ssh://host\x1b\\本文\x1b]8;;\x1b\\", "本文\x1b]8;;\x1b\\"},
		{"\x1b]8;;https://a.example/\x07本文\x1b]8;;\x07", "\x1b]8;;https://a.example/\x07本文\x1b]8;;\x07"},
		{"\x1b]8;;https:relative\x07x", "x"}, // no host
		{"\x1b]8;;docs/a.md\x07x", "x"},      // relative
		{"plain", "plain"},
	} {
		if got := clickableLinksOnly(c.in); got != c.want {
			t.Errorf("clickableLinksOnly(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

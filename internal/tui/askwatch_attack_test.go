package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// The one to ask in another's place goes before enter: the request waited for stays.
func TestAskWatchAttackNewOneGoneKeepsOld(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.watches(2, "codex", "app", 5*time.Minute)
	e.key("@", "m")
	e.ask("enter")
	first := e.requests()[0].ID
	e.key("@", "esc", "t", "enter", "j", "enter", "@")
	e.must(e.st.EndWatcher(context.Background(), watcherNo(2), e.now))
	e.ask("enter")
	rs := e.requests()
	if len(rs) != 1 || rs[0].ID != first || rs[0].State != agentwatch.Waiting {
		t.Fatalf("%+v", rs)
	}
	if e.m.askWin == nil || e.m.askWin.replaces != first || e.m.prompt.input.Value() != "抜けている作業を挙げる" {
		t.Fatalf("the question or what it replaces is lost:\n%s", e.screen())
	}
	e.key("esc", "esc")
	if !e.m.askView.waitsForRequest() || e.m.askView.req.ID != first {
		t.Errorf("not back on the first one's screen:\n%s", e.screen())
	}
}

// Two screens on one store: only the one that asked tells, both count, seen in one is seen
// in both; a follow-up of a conversation that another screen waits on is refused and keeps
// what was typed.
func TestAskWatchAttackTwoScreens(t *testing.T) {
	t.Parallel()
	a := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	b := &watchHarness{st: a.st, now: a.now}
	b.harness = verbsOn(t, a.st, i18n.Ja, settings.KeymapVerbs, 120, 34, Deps{Now: func() time.Time { return b.now }})
	b.m.status = ""
	a.watches(1, "claude-code", "app", 3*time.Minute)
	a.key("@", "c", "enter")
	a.typeText("ほかには")
	a.ask("enter")
	a.key("esc")
	b.tick()
	b.key("@", "c", "enter")
	b.typeText("こちらからも")
	b.ask("enter")
	if len(a.requests()) != 1 || b.m.askWin == nil || b.m.prompt.input.Value() != "こちらからも" {
		t.Fatalf("%d requests, typed %q", len(a.requests()), b.m.prompt.input.Value())
	}
	b.key("esc", "esc")
	a.take(1)
	a.answer(1, "答えです。")
	a.after(time.Second, 1)
	b.now = a.now
	b.m.status = ""
	b.tick()
	if !strings.Contains(a.m.status, "に答えました") || b.m.status != "" {
		t.Errorf("told: a %q, b %q", a.m.status, b.m.status)
	}
	a.wantOnScreen("答え 1")
	b.wantOnScreen("答え 1")
	b.openChat(t)
	b.key("esc")
	a.after(time.Second, 1)
	for name, e := range map[string]*watchHarness{"a": a, "b": b} {
		if strings.Contains(e.screen(), "答え 1 ") {
			t.Errorf("%s still counts it:\n%s", name, e.screen())
		}
	}
}

// Whatever the agent says, no line is wider than the terminal at 40, 80 and 120 columns,
// the header stays one line, and nothing that drives a terminal comes out.
func TestAskWatchAttackNarrowAndHostile(t *testing.T) {
	t.Parallel()
	names := []string{
		strings.Repeat("ＡＢＣ全角", 20),
		"a\u200b\u200b\ufeffz" + strings.Repeat("\u0301", 70),
		"x\n\n 答え 9  ! 待っているもの 3  ● 同期済み",
		"\u202e\u2067abc\u061c\x1b]0;t\x07\u009b2J\U000e0041",
		strings.Repeat("👩\u200d💻", 30),
	}
	bad := "\x1b\x07\r\t\u202e\u2067\u061c\u009b\U000e0041"
	for _, w := range []int{40, 80, 120} {
		for i, name := range names {
			e := newWatch(t, i18n.Ja, settings.KeymapVerbs, w, true)
			e.watches(1, name, "app", 3*time.Minute, func(x *agentwatch.Watcher) { x.Folder = name })
			e.tick()
			check := func(where string) {
				t.Helper()
				e.widths(where)
				s := e.screen()
				if strings.ContainsAny(s, bad) {
					t.Errorf("%d #%d %s:\n%q", w, i, where, s)
				}
				if n := len(strings.Split(s, "\n")); n > 34 {
					t.Errorf("%d #%d %s: %d lines", w, i, where, n)
				}
			}
			check("header")
			e.key("@")
			check("window")
			e.key("t", "enter")
			check("chooser")
			e.key("esc", "m")
			e.ask("enter")
			check("waiting")
			e.key("?")
			check("help")
			e.key("esc", "esc")
			check("closed")
			e.take(1)
			e.must(e.agent().Return(context.Background(), e.requests()[0].ID, watcherNo(1), name+"\n"+strings.Repeat("　", 100)+name))
			e.after(time.Second, 1)
			check("told")
			head := strings.SplitN(e.screen(), "\n", 2)[0]
			if strings.Contains(head, "答え 9") {
				t.Errorf("%d: a name got into the header: %q", w, head)
			}
			foot := strings.Split(strings.TrimRight(e.screen(), "\n"), "\n")
			if last := foot[len(foot)-1]; ansi.StringWidth(last) > w {
				t.Errorf("%d #%d: the footer: %q", w, i, last)
			}
		}
	}
}

// The edges of the ten minutes and of a clock that goes back.
func TestAskWatchAttackClock(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.key("@", "m")
	e.ask("enter")
	e.after(agentwatch.WaitingFor-time.Second, 1)
	e.wantOnScreen("受け取るのを待っています… 9 分 59 秒")
	e.after(-time.Hour, 1) // (the clock went back)
	e.wantOnScreen("受け取るのを待っています… 0 秒")
	e.after(time.Hour, 1)
	e.take(1)
	e.after(10*time.Minute-time.Second, 1)
	e.wantOnScreen("受け取りました。答えを待っています… 9 分 59 秒")
	e.after(time.Second, 1)
	e.wantOnScreen("受け取ってから 10 分たちました")
	e.after(agentwatch.TakenFor-10*time.Minute-time.Second, 1)
	e.wantOnScreen("受け取ってから")
	e.after(time.Second, 1)
	e.wantOnScreen("受け取ってから 24 時間たっても答えがなかったので")
	if _, cmd := e.m.Update(askTickMsg{seq: e.m.askView.seq}); cmd != nil {
		t.Error("the clock goes on once expired")
	}
	e.widths("expired")
}

// d on a screen that has not read yet that it was given back: the reason is shown, not lost.
func TestAskWatchAttackCancelJustReturned(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.key("@", "m")
	e.ask("enter")
	e.take(1)
	e.must(e.agent().Return(context.Background(), e.requests()[0].ID, watcherNo(1), "理由はこれ"))
	e.key("d")
	if e.requests()[0].State != agentwatch.Returned {
		t.Fatalf("%+v", e.requests())
	}
	e.wantOnScreen("戻されました", "理由はこれ")
}

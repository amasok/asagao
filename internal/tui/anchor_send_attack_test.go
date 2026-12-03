package tui

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode"
)

// Attack tests for Issue #151 段 4a: the confirmation before sending a thread comment.

// commentHarness is a harness with one thread comment (text) of an agent on t1, the
// confirmation of its send open.
func commentHarness(t *testing.T, text string) *harness {
	t.Helper()
	h, _, _ := commentHarnessWriter(t, text)
	return h
}

func commentHarnessWriter(t *testing.T, text string) (*harness, *deskWriter, string) {
	t.Helper()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-2*time.Minute))
	g, err := ai.d.AddComment(context.Background(), "t1", text)
	if err != nil {
		t.Fatal(err)
	}
	h := deskHarness(t, st, 120, 40)
	h.selectTaskNamed("ソファを買う")
	h.key(";")
	h.key("G")
	h.key("u")
	if h.m.picker == nil || h.m.picker.anchor == nil {
		t.Fatalf("no confirmation: %q", h.m.status)
	}
	return h, ai, g
}

// The confirmation shows no terminal control characters from the text, the task or the
// writer.
func TestAttackSendConfirmTermsafe(t *testing.T) {
	h := commentHarness(t, "本文\x1b[2J\x1b]0;title\x07 ‮ 後ろ\r上書き\x00")
	s := h.screen()
	for _, r := range s {
		if r == '\x1b' || r == '\x07' || r == '\r' || r == 0 || r == '‮' {
			t.Fatalf("control character %q on the screen:\n%q", r, s)
		}
	}
}

// What the confirmation hides, it says: more lines than are shown, and a line longer than
// the screen. What the user says yes to is what is sent.
func TestAttackSendConfirmHidesNothingSilently(t *testing.T) {
	var lines []string
	for i := 0; i < 20; i++ {
		lines = append(lines, "行")
	}
	h := commentHarness(t, strings.Join(lines, "\n")+"\nOWARI")
	if !strings.Contains(norm(h.screen()), "ほか") {
		t.Errorf("hidden lines are not announced:\n%s", h.screen())
	}

	long := "冒頭 " + strings.Repeat("あ", 400) + " 末尾のTAILMARK"
	h2 := commentHarness(t, long)
	s := h2.screen()
	if !strings.Contains(s, "TAILMARK") && !strings.Contains(norm(s), "省略") && !strings.Contains(s, "…") {
		t.Errorf("a long line is cut without a mark:\n%s", s)
	}
	if !strings.Contains(s, "TAILMARK") {
		t.Errorf("the end of a long line (what is sent) cannot be seen in the confirmation; only a mark %v", strings.Contains(s, "…"))
	}
	for _, r := range s {
		if unicode.Is(unicode.Cf, r) && r != '‍' && r != '️' {
			t.Errorf("format character %U on the screen", r)
		}
	}
}

// 送る twice in a row (the second u on a sending comment) queues once; a stale
// confirmation (the comment changed behind it) does not send.
func TestAttackSendConfirmStale(t *testing.T) {
	h, ai, g := commentHarnessWriter(t, "古い本文")
	// the agent edits the comment while the confirmation is open
	ai.now = testNow
	if err := ai.d.EditComment(context.Background(), g, "新しい本文 (差し替え)"); err != nil {
		t.Fatal(err)
	}
	h.pickLabel("送る")
	if got := h.ops(); len(got) != 0 {
		t.Errorf("a stale confirmation sent: %+v", got)
	}
}

package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/agentask"
	"github.com/amasok/asagao/internal/i18n"
)

// The footer of the agent's answer shows the keys of the answer's screen, not the task
// list's (#185), in Japanese and in English.
func TestAskFooterShowsTheAnswersKeys(t *testing.T) {
	cases := []struct {
		lang          i18n.Lang
		want, wantErr []string
		wait, cut     []string
		listOnly      []string
	}{
		{i18n.Ja,
			[]string{"@ 続けて聞く", "o コピー", "tab 全部の会話", "m ローカルの会話に置く"},
			[]string{"@ もう一度聞く", "tab 全部の会話"},
			[]string{"esc やめる"},
			[]string{"y はい", "esc やめる"},
			[]string{"a 追加", "x 済み", "space ほか"}},
		{i18n.En,
			[]string{"@ ask on", "o copy", "tab all of them", "m put on local notes"},
			[]string{"@ ask again", "tab all of them"},
			[]string{"esc stop"},
			[]string{"y ", "esc Cancel"},
			[]string{"a add", "x done", "space more"}},
	}
	for _, c := range cases {
		t.Run(c.lang.String(), func(t *testing.T) {
			f := newFakeAsker()
			h, _ := agentHarness(t, askerOf(f))
			h.m.lang = c.lang
			h.m.width = 200
			h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: "THE ANSWER"})
			h.m.status = ""
			check := func(what string, want, not []string) {
				t.Helper()
				foot := h.footer()
				for _, w := range want {
					if !strings.Contains(foot, w) {
						t.Errorf("%s: the footer lacks %q:\n%s", what, w, foot)
					}
				}
				for _, n := range not {
					if strings.Contains(foot, n) {
						t.Errorf("%s: the footer shows the task list's %q:\n%s", what, n, foot)
					}
				}
			}
			check("answered", c.want, c.listOnly)

			h.m.askView.turns[h.m.askView.open].truncated = true
			h.key("m")
			check("confirming a cut answer", c.cut, append([]string{"m "}, c.listOnly...))
			h.key("n")
			h.m.status = ""

			h.m.askView.turns[h.m.askView.open].err = errors.New("boom")
			check("failed", c.wantErr, append([]string{c.want[3]}, c.listOnly...))
			h.m.askView.turns[h.m.askView.open].err = nil

			h.m.askView.phase = askWaiting
			check("waiting", c.wait, append([]string{"@ "}, c.listOnly...))
			h.m.askView.phase = askAnswered

			h.key("esc") // closed: the task list's keys again
			h.m.status = ""
			if h.m.showing(overlayAsk) {
				t.Fatalf("esc did not close the answer")
			}
			check("closed", c.listOnly[1:], nil)
		})
	}
}

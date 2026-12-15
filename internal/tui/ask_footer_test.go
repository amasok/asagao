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
			[]string{"j/k 移動", "ctrl+d/u スクロール", "d ローカルの会話に置く", "a 続けて聞く", "n 新しい会話", "l 会話の一覧", "esc 閉じる"},
			[]string{"j/k 移動", "a もう一度聞く", "esc 閉じる"},
			[]string{"esc やめる"},
			[]string{"y 置く", "n 置かない"},
			[]string{"a 追加", "x 完了", "space メニュー", "? ヘルプ"}},
		{i18n.En,
			[]string{"j/k move", "ctrl+d/u scroll", "d put on local notes", "a ask on", "n new chat", "l chats", "esc close"},
			[]string{"j/k move", "a ask again", "esc close"},
			[]string{"esc stop"},
			[]string{"y put", "n don't put"},
			[]string{"a add", "x done", "space menu", "? help"}},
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

			h.m.askView.confirmCut = true
			check("confirming a cut answer", c.cut, append([]string{"d "}, c.listOnly...))
			h.m.askView.confirmCut = false

			h.m.askView.turns[h.m.askView.open].err = errors.New("boom")
			check("failed", c.wantErr, append([]string{"d "}, c.listOnly...))
			h.m.askView.turns[h.m.askView.open].err = nil

			h.m.askView.phase = askWaiting
			check("waiting", c.wait, append([]string{"a "}, c.listOnly...))
			h.m.askView.phase = askAnswered

			h.key("esc") // closed: the task list's keys again
			h.m.status = ""
			if h.m.showing(overlayAsk) {
				t.Fatalf("esc did not close the answer")
			}
			check("closed", c.listOnly[:2], nil)
		})
	}
}

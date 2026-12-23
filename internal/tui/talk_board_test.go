package tui

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/agentask"
	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// The made-up conversations the agent's screens of verbs (Issue #326, boards 7-1, 7-2, 7-3
// and 7-5) were designed on.

const talkAnswer = "抜けていそうな作業は 3 つです。\n\n" +
	"1. **英語の画面の文言。** 説明にはありますが、期日と担当がありません。\n" +
	"2. **自動テストの文言。** ボタンの名前で探しているテストが、文言を変えると落ちます。\n" +
	"3. **ヘルプの画像。** 古い「送信」のボタンが写っています。\n\n```asagao-proposals\n" +
	`{"kind":"subtask","name":"英語の画面の文言を直す","notes":"「Submit」を「Sign in」に変える。対象はログインと、パスワードの再設定の 2 画面。"}` + "\n" +
	`{"kind":"subtask","name":"文言で探しているテストを直す"}` + "\n" +
	`{"kind":"memo","text":"ヘルプの画像が古い\n古い「送信」のボタンが写っている。"}` + "\n```\n"

// talkStore is detailStore with the conversations kept: two about login's task alone, one of
// one turn about it and what is below, and those of others.
func talkStore(t *testing.T) *store.Store {
	t.Helper()
	st := detailStore(t)
	talk := func(scope app.AskScope, target, name string, turns ...[2]string) func(at ...time.Time) {
		return func(at ...time.Time) {
			t.Helper()
			id := ""
			for i, tn := range turns {
				now := at[min(i, len(at)-1)]
				added, err := onStore(st, Deps{}).App.AgentChats(func() time.Time { return now }).Add(context.Background(), app.AgentChatTurn{ChatID: id,
					Scope: scope, Target: target, TargetName: name, Agent: "claude", Question: tn[0], Answer: tn[1], Took: 34 * time.Second})
				if err != nil {
					t.Fatal(err)
				}
				id = added.ChatID
			}
		}
	}
	risk, sum, next := "どこが遅れそうか", "今までの経緯をまとめる", "次に何をすればいいか"
	talk(app.AskScopeTask, "speed", "ページの読み込みを速くする", [2]string{sum, "はい。"})(boardAt(18, 17, 12))
	talk(app.AskScopeProject, seeWeb, "Web サイト改修", [2]string{next, "はい。"}, [2]string{risk, "はい。"}, [2]string{"抜けている作業を挙げる", "はい。"})(boardAt(19, 9, 40))
	talk(app.AskScopeTree, "top", "トップページの案を決める", [2]string{next, "はい。"}, [2]string{risk, "はい。"})(boardAt(21, 10, 24))
	talk(app.AskScopeTree, "login", "ログイン画面の文言を直す", [2]string{next, "英語の画面からです。"})(boardAt(21, 18, 2))
	talk(app.AskScopeTask, "login", "ログイン画面の文言を直す", [2]string{next, "英語の画面からです。"},
		[2]string{"抜けている作業を挙げる", talkAnswer})(boardAt(21, 18, 2), boardAt(22, 15, 3))
	return st
}

// talkAgent is an agent that answers answer at once.
func talkAgent(answer string) (AgentDeps, *fakeAsker) {
	f := newFakeAsker()
	f.ans = agentask.Answer{Text: answer, Took: 34 * time.Second}
	close(f.release)
	return AgentDeps{Asker: askerOf(f), Name: "claude", Timeout: 5 * time.Minute}, f
}

// talkJa opens the project of talkStore in verbs.
func talkJa(t *testing.T, w, height int) (*harness, *fakeAsker) {
	t.Helper()
	a, f := talkAgent(talkAnswer)
	h := verbsOn(t, talkStore(t), i18n.Ja, settings.KeymapVerbs, w, height, Deps{Agent: a})
	h.m.status = ""
	return h, f
}

// openTalk opens the last conversation about login.
func (h *harness) openTalk() {
	h.t.Helper()
	h.m.openChatList("", false)
	h.key("enter")
	if !h.m.showing(overlayAsk) {
		h.t.Fatalf("no conversation (%s):\n%s", h.m.status, h.screen())
	}
}

// talkBoards are the screens of the agent, as the designs open them.
var talkBoards = map[string]func(h *harness){
	"7-1-ask":        func(h *harness) { h.markThree(); h.key("@", "tab") },
	"7-1-ask-marks":  func(h *harness) { h.markThree(); h.key("@") },
	"7-1-ask-own":    func(h *harness) { h.key("@", "@"); h.typeText("英語の画面は別にしますか") },
	"7-1-ask-again":  func(h *harness) { h.openTalk(); h.key("@") },
	"7-1-ask-detail": func(h *harness) { h.key("tab", "@") },
	"7-2-talk":       (*harness).openTalk,
	"7-2-talk-first": func(h *harness) { h.openTalk(); h.key("[") },
	"7-2-help":       func(h *harness) { h.openTalk(); h.key("?") },
	"7-3-proposals":  func(h *harness) { h.openTalk(); h.key("enter") },
	"7-3-marks":      func(h *harness) { h.openTalk(); h.key("enter", "*", "j") },
	"7-3-accept":     func(h *harness) { h.openTalk(); h.key("enter", "*", "a") },
	"7-3-full":       func(h *harness) { h.openTalk(); h.key("enter", "enter") },
	"7-5-chats":      func(h *harness) { h.openTalk(); h.key("tab") },
	"7-5-find":       func(h *harness) { h.openTalk(); h.key("tab", "/"); h.typeText("遅れ") },
	"7-5-delete":     func(h *harness) { h.openTalk(); h.key("tab", "d") },
}

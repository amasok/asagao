package format

import (
	"strings"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// deskActions say in a few words what a row of the local-only data's activity
// (desk_activity) did, before the name of what it did it to.
var deskActions = map[desk.Action]string{
	desk.ActionCreateTask:      "手元のタスクを作る",
	desk.ActionUpdateTask:      "手元のタスクを変える",
	desk.ActionCompleteTask:    "手元のタスクを完了にする",
	desk.ActionReopenTask:      "手元のタスクを未完了に戻す",
	desk.ActionMoveTask:        "手元のタスクを動かす",
	desk.ActionSetParent:       "手元のタスクの親を変える",
	desk.ActionDeleteTask:      "手元のタスクを消す",
	desk.ActionAddComment:      "手元のタスクにコメントする",
	desk.ActionEditComment:     "手元のコメントを書き直す",
	desk.ActionDeleteComment:   "手元のコメントを消す",
	desk.ActionDeleteAnchored:  "Asana のタスクに付けた手元のものをまとめて消す",
	desk.ActionCreateProject:   "手元のプロジェクトを作る",
	desk.ActionUpdateProject:   "手元のプロジェクトを変える",
	desk.ActionDeleteProject:   "手元のプロジェクトを消す",
	desk.ActionCreateSection:   "手元のセクションを作る",
	desk.ActionRenameSection:   "手元のセクションの名前を変える",
	desk.ActionMoveSection:     "手元のセクションを並べ替える",
	desk.ActionDeleteSection:   "手元のセクションを消す",
	desk.ActionRestore:         "消したものを戻す",
	desk.ActionSend:            "Asana に上げる",
	desk.ActionSent:            "Asana に上げ終える",
	desk.ActionSentEarliest:    "Asana に上げ終える (同じ名前が複数あったので、いちばん早いものを上げた先にしました)",
	desk.ActionSendProject:     "手元のプロジェクトを Asana に作る",
	desk.ActionCopy:            "Asana から手元に写す",
	desk.ActionMoveIn:          "Asana から手元に移す",
	desk.ActionReturn:          "手元に戻す",
	desk.ActionReturnReset:     "手元に戻す (初期化)",
	desk.ActionReturnRejected:  "手元に戻す (Asana が断った)",
	desk.ActionReturnLost:      "手元に戻す",
	desk.ActionMaybeCleared:    "Asana に無いと確かめる",
	desk.ActionSendComment:     "会話の発言を Asana のコメントとして送る",
	desk.ActionSendCommentAuto: "会話の発言を Asana のコメントとして送る (AI だけで)",
}

// DescribeDeskActivity says what activity row a did: "手元のタスクを作る: 手順".
func DescribeDeskActivity(a readmodel.DeskActivity) string {
	what, ok := deskActions[desk.Action(a.Action)]
	if !ok {
		what = "手元: " + a.Action
	}
	if a.Name == "" {
		return what
	}
	return what + ": " + a.Name
}

// deskVerbs are the short words of the TUI's 手元の動き for each activity row (the list
// shows who, then this, then the name): a note after the name says more when it helps.
var deskVerbs = map[desk.Action]struct{ verb, note string }{
	desk.ActionCreateTask:      {"追加", ""},
	desk.ActionUpdateTask:      {"変更", ""},
	desk.ActionCompleteTask:    {"完了", ""},
	desk.ActionReopenTask:      {"未完了", ""},
	desk.ActionMoveTask:        {"移動", ""},
	desk.ActionSetParent:       {"親を変更", ""},
	desk.ActionDeleteTask:      {"削除", ""},
	desk.ActionAddComment:      {"コメント", ""},
	desk.ActionEditComment:     {"コメント修正", ""},
	desk.ActionDeleteComment:   {"コメント削除", ""},
	desk.ActionDeleteAnchored:  {"まとめて削除", "(手元のサブタスクと会話)"},
	desk.ActionCreateProject:   {"作成", "(プロジェクト)"},
	desk.ActionUpdateProject:   {"変更", "(プロジェクト)"},
	desk.ActionDeleteProject:   {"削除", "(プロジェクト)"},
	desk.ActionCreateSection:   {"追加", "(セクション)"},
	desk.ActionRenameSection:   {"名前を変更", "(セクション)"},
	desk.ActionMoveSection:     {"並べ替え", "(セクション)"},
	desk.ActionDeleteSection:   {"削除", "(セクション)"},
	desk.ActionRestore:         {"戻す", ""},
	desk.ActionSend:            {"上げる", ""},
	desk.ActionSent:            {"上げ終えた", ""},
	desk.ActionSentEarliest:    {"上げ終えた", "(同じ名前が複数あったので、いちばん早いものを上げた先にしました)"},
	desk.ActionSendProject:     {"上げる", "(プロジェクト)"},
	desk.ActionCopy:            {"写す", "(Asana から)"},
	desk.ActionMoveIn:          {"移す", "(Asana から)"},
	desk.ActionReturn:          {"戻す", "(送るのを取り消した)"},
	desk.ActionReturnReset:     {"戻す", "(初期化)"},
	desk.ActionReturnRejected:  {"戻す", "(Asana が断った)"},
	desk.ActionReturnLost:      {"戻す", "(送れなかった)"},
	desk.ActionMaybeCleared:    {"確かめた", "(Asana には無かった)"},
	desk.ActionSendComment:     {"送る", "(発言を Asana のコメントに)"},
	desk.ActionSendCommentAuto: {"送る (AI だけ)", "(発言を Asana のコメントに)"},
}

// DeskActivityVerb says in a word or two what an activity row did (its action), for the
// TUI's 手元の動き, and a note to show after the name ("" for none).
func DeskActivityVerb(action string) (verb, note string) {
	if v, ok := deskVerbs[desk.Action(action)]; ok {
		return v.verb, v.note
	}
	return action, ""
}

// deskClientRunes is how much of an MCP client's name DeskActor keeps.
const deskClientRunes = 10

// DeskActor names who wrote something local-only (created_by, changed_by, the activity's
// by) on the screen: あなた (the TUI), CLI, AI with the agent's client shortened
// ("AI claude" for mcp:claude-code, "AI CLI" for the CLI run by an agent), システム.
func DeskActor(by string) string {
	switch {
	case by == desk.ByTUI:
		return "あなた"
	case by == desk.ByCLI:
		return "CLI"
	case by == desk.ByCLIAgent:
		return "AI CLI"
	case by == desk.BySystem:
		return "システム"
	case by == desk.ByMCP:
		return "AI"
	case desk.IsAI(by):
		return "AI " + shortClient(strings.TrimPrefix(by, "mcp:"))
	case by == "":
		return "?"
	}
	return termsafe.String(by)
}

// shortClient shortens an MCP client's name: its first word ("claude" of "claude-code" or
// "Claude Desktop"), at most deskClientRunes characters.
func shortClient(name string) string {
	name = termsafe.String(strings.TrimSpace(name))
	if i := strings.IndexAny(name, "-_ /."); i > 0 {
		name = name[:i]
	}
	if r := []rune(name); len(r) > deskClientRunes {
		name = string(r[:deskClientRunes])
	}
	return name
}

package format

import (
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// deskActions say in a few words what a row of the local-only data's activity
// (desk_activity) did, before the name of what it did it to.
var deskActions = map[desk.Action]string{
	desk.ActionCreateTask:     "手元のタスクを作る",
	desk.ActionUpdateTask:     "手元のタスクを変える",
	desk.ActionCompleteTask:   "手元のタスクを完了にする",
	desk.ActionReopenTask:     "手元のタスクを未完了に戻す",
	desk.ActionMoveTask:       "手元のタスクを動かす",
	desk.ActionSetParent:      "手元のタスクの親を変える",
	desk.ActionDeleteTask:     "手元のタスクを消す",
	desk.ActionAddComment:     "手元のタスクにコメントする",
	desk.ActionEditComment:    "手元のコメントを書き直す",
	desk.ActionDeleteComment:  "手元のコメントを消す",
	desk.ActionCreateProject:  "手元のプロジェクトを作る",
	desk.ActionUpdateProject:  "手元のプロジェクトを変える",
	desk.ActionDeleteProject:  "手元のプロジェクトを消す",
	desk.ActionCreateSection:  "手元のセクションを作る",
	desk.ActionRenameSection:  "手元のセクションの名前を変える",
	desk.ActionMoveSection:    "手元のセクションを並べ替える",
	desk.ActionDeleteSection:  "手元のセクションを消す",
	desk.ActionRestore:        "消したものを戻す",
	desk.ActionSend:           "Asana に上げる",
	desk.ActionSent:           "Asana に上げ終える",
	desk.ActionSendProject:    "手元のプロジェクトを Asana に作る",
	desk.ActionCopy:           "Asana から手元に写す",
	desk.ActionMoveIn:         "Asana から手元に移す",
	desk.ActionReturn:         "手元に戻す",
	desk.ActionReturnReset:    "手元に戻す (初期化)",
	desk.ActionReturnRejected: "手元に戻す (Asana が断った)",
	desk.ActionReturnLost:     "手元に戻す",
	desk.ActionMaybeCleared:   "Asana に無いと確かめる",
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

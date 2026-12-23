package desk

import "github.com/amasok/asagao/internal/i18n"

// The names the desk gives what it makes, the words of a memo task and of a signature, and
// the errors of the desk rules, in both languages (Issue #184). What is made is data once
// it is written: its words are in the language it was made in, and are not changed after.
var (
	tDefaultProjectName = i18n.New("作業メモ", "Work notes")
	tFirstSectionName   = i18n.New("無題のセクション", "Untitled section")

	tMemoName      = i18n.New("「%s」のメモ", "Notes on \"%s\"")
	tMemoNotesGH   = i18n.New("GitHub に送ったタスク: %s", "Task sent to GitHub: %s")
	tMemoNotesAsan = i18n.New("Asana に上げたタスク: %s", "Task sent to Asana: %s")

	tSignatureGitHub = i18n.New("— asagao から `%s` が作成", "— created by `%s` from asagao")
	tSignatureAsana  = i18n.New("— asagao から %s が送信", "— sent by %s from asagao")

	tKeptNone         = i18n.New("なし", "none")
	tKeptDone         = i18n.New("完了", "done")
	tKeptNotDone      = i18n.New("未完了", "not done")
	tKeptName         = i18n.New("- 名前: %s（Asana: %s）", "- Name: %s (Asana: %s)")
	tKeptNotesRemoved = i18n.New("- 説明: ローカルでは消しました（Asana には上げたときの説明があります）", "- Description: removed on the desk (the Asana task has the description it was sent with)")
	tKeptDue          = i18n.New("- 期日: %s（Asana: %s）", "- Due date: %s (Asana: %s)")
	tKeptStart        = i18n.New("- 開始日: %s（Asana: %s）", "- Start date: %s (Asana: %s)")
	tKeptCompleted    = i18n.New("- 完了: %s（Asana: %s）", "- Completed: %s (Asana: %s)")
	tKeptSubtype      = i18n.New("- 種類: %s（Asana: %s）", "- Type: %s (Asana: %s)")
	tKeptHeading      = i18n.New("ローカルで変えた値（Asana のタスクには入っていません）:\n%s", "Values changed on the desk (not in the Asana task):\n%s")
	tKeptFields       = i18n.New("ローカルの値 (Asana には送っていません):\n- %s", "Local values (not sent to Asana):\n- %s")

	tDroppedNotThere     = i18n.New("行き先に無いフィールド", "field not in the destination")
	tDroppedOptionGone   = i18n.New("使えない選択肢", "option not usable")
	tDroppedReadOnly     = i18n.New("変えられないフィールド", "read-only field")
	tDroppedDetached     = i18n.New("外れたフィールド", "detached field")
	tDroppedSubtask      = i18n.New("サブタスクの値", "a subtask's value")
	tDroppedOtherProject = i18n.New("サブタスクを入れないプロジェクトのフィールド", "field of a project the subtask is not in")
	tDroppedOther        = i18n.New("送れない値", "value that cannot be sent")

	tOnlyTUI     = i18n.New("「返事は不要」にできるのは、TUI の利用者だけです", "only the user, in the TUI, can say that no reply is needed")
	tUndoOnlyTUI = i18n.New("変更を前の値に戻せるのは、TUI の利用者だけです", "only the user, in the TUI, can put a change back")
	tNotAwaiting = i18n.New("返事待ちの発言だけです", "only a comment that waits for your reply")

	tNotAuthor       = i18n.New("ほかの書き手の発言です", "it was written by someone else")
	tEmptyName       = i18n.New("名前が空です", "the name is empty")
	tNameBreak       = i18n.New("名前に改行は入れられません。1 行で書いてください（続きは説明に書けます）", "a name cannot hold a line break: write it on one line (the rest can go in the description)")
	tTooLong         = i18n.New("長すぎます", "too long")
	tCommentLong     = i18n.New("コメントが%w（%d 文字まで、%d 文字あります）", "the comment is %w (up to %d characters, it has %d)")
	tNameLong        = i18n.New("名前が%w（%d 文字まで、%d 文字あります）", "the name is %w (up to %d characters, it has %d)")
	tNotesLong       = i18n.New("説明が%w（%d 文字まで、%d 文字あります）", "the description is %w (up to %d characters, it has %d)")
	tSubtypeNotLocal = i18n.New("ローカルのタスクの種類はタスクとマイルストーンだけです", "a local-only task is a task or a milestone only")
	tSubtypeLocal    = i18n.New("%w（%q は使えません。承認やカスタムタイプは、Asana に上げてから付けてください）", "%w (%q cannot be used; send it to Asana first to make it an approval or a custom type)")
	tDateFormat      = i18n.New("%s は YYYY-MM-DD で書いてください: %q", "write %s as YYYY-MM-DD: %q")

	tAssigneeNotLocal = i18n.New("ローカルのタスクの担当は me・agent・none だけです", "a local-only task's assignee is me, agent or none only")
	tAssigneeLocal    = i18n.New("%w（%q は使えません。人に割り当てるのは Asana に上げてからです）", "%w (%q cannot be used; send it to Asana first to assign it to a person)")
	tProtectedShort   = i18n.New("このタスクは利用者 (me) の確認待ちです", "this task waits for the user (me) to check it")
	tProtected        = i18n.New("%w。完了・削除・担当の変更・前提の解除・上げるのは利用者だけができます。利用者に頼んでください (利用者は `asagao task list --where local --assignee me --blocking-agent` で見られます)",
		"%w. Only the user can complete it, delete it, change its assignee, remove it as a dependency or send it to Asana. Ask the user (they see it with `asagao task list --where local --assignee me --blocking-agent`)")
	tWaitsOnProtected = i18n.New("%w。このタスクは利用者のタスク「%s」を前提に待っています。それが済むまで、このタスクの完了・削除・上げるのは利用者だけができます。利用者に頼んでください",
		"%w. This task waits on the user's task \"%s\": until that is done, only the user can complete, delete or send this one to Asana. Ask the user")
	tDepShort    = i18n.New("ローカルのタスクの前提にできません", "it cannot be a local-only task's dependency")
	tDepTooMany  = i18n.New("%w（1 回に指定できるのは %d 件までです。%d 件あります）", "%w (up to %d at a time; there are %d)")
	tDepNotLocal = i18n.New("%w（前提と待つ側は、まだ上げていないローカルのタスク (desk:) だけです。Asana のタスクとは、上げてから依存を付けてください）",
		"%w (dependencies and dependents are local-only tasks (desk:) not sent yet; link Asana tasks after sending it)")
	tDepSelf  = i18n.New("%w（タスクは自分自身を前提にできません）", "%w (a task cannot depend on itself)")
	tDepCycle = i18n.New("%w（輪になります。「%s」はすでに「%s」を待っています）", "%w (it makes a cycle: \"%s\" already waits on \"%s\")")
	tDepWalk  = i18n.New("%w（前提のつながりが %d 件を超えるので確かめられません）", "%w (the chain of dependencies is over %d tasks and cannot be checked)")
	tDepLimit = i18n.New("%w（「%s」の前提と待つ側は合わせて %d 件までです）", "%w (\"%s\" can have up to %d dependencies and dependents combined)")
	tDepSent  = i18n.New("%w（「%s」は Asana に上げたタスクです。Asana で依存を付けてください）", "%w (\"%s\" was sent to Asana; link it there)")

	tAgentAssignedMeShort = i18n.New("エージェントが利用者に割り当てた未完了のタスクが多すぎます", "agents have assigned too many incomplete tasks to the user")
	tAgentAssignedMe      = i18n.New("%w（%d 件まで）。利用者に片付けてもらうか、担当を agent にしてください", "%w (up to %d). Ask the user to clear some, or make the assignee agent")
)

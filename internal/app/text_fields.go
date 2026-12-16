package app

import "github.com/amasok/asagao/internal/i18n"

// The words of the use cases of tasks, fields, projects and the rest, in both languages
// (Issue #184).
var (
	// custom fields (fields.go, fieldchange.go)
	tFieldsLockedProject = i18n.New("このプロジェクトのカスタムフィールドは変更できません（Asana が 403 を返しました）", "the custom fields of this project cannot be changed (Asana answered 403)")
	tFieldsLockedOptions = i18n.New("このカスタムフィールドには選択肢を足せません（選択肢の編集が制限されているか、権限がありません。Asana が 403 を返しました）", "options cannot be added to this custom field (editing its options is restricted, or you lack the right; Asana answered 403)")
	tFieldNotEnum        = i18n.New("カスタムフィールド「%s」は選択式ではありません（%s）", "custom field \"%s\" is not a choice (%s)")
	tFieldNotEditable    = i18n.New("カスタムフィールド「%s」は変更できません", "custom field \"%s\" cannot be changed")
	tFieldBadValue       = i18n.New("カスタムフィールド「%s」に設定できない値です: %v", "custom field \"%s\" cannot take the value %v")
	tFieldOneValue       = i18n.New("カスタムフィールド「%s」には値を 1 つだけ指定してください", "give only one value for custom field \"%s\"")
	tOptionNameEmpty     = i18n.New("選択肢の名前が空です", "the option's name is empty")
	tFieldNamed          = i18n.New("「%s」: %w", "\"%s\": %w")
	tFieldBothSetAppend  = i18n.New("「%s」は custom_fields と append_custom_fields の両方にあります", "\"%s\" is in both custom_fields and append_custom_fields")
	tAppendSeparator     = i18n.New("追記の区切り %q は使えません（%s か %s）", "the separator %q cannot be used (%s or %s)")
	tConfirmEmpty        = i18n.New("確認札が空です: %w", "the confirmation is empty: %w")

	// types and custom types (kind.go)
	tCustomTypeNeedsTask = i18n.New("カスタムタイプは、タスクを指定して設定してください", "a custom type is set on a given task")
	tSubtypeOrCustom     = i18n.New("%w（カスタムタイプ: %s）", "%w (custom types: %s)")
	tSubtypeAndCustom    = i18n.New("種類「%s」とカスタムタイプは同時に指定できません", "type \"%s\" and a custom type cannot be given together")
	tTwoKinds            = i18n.New("種類に「%s」、カスタムタイプに「%s」と、違う種類が指定されています", "the type \"%s\" and the custom type \"%s\" differ")
	tStatusNeedsCustom   = i18n.New("カスタムタイプのタスクではないため、ステータスは設定できません（先に種類をカスタムタイプにしてください）", "not a task of a custom type, so it has no status (make its type a custom type first)")
	tNoCustomTypes       = i18n.New("カスタムタイプ %q が見つかりません（このタスクのプロジェクトにはカスタムタイプがありません。同期すると取得します）", "custom type %q is not found (the task's projects have no custom type; a sync fetches them)")
	tNoCustomType        = i18n.New("カスタムタイプ %q が見つかりません。%s のどれかを指定してください", "custom type %q is not found; give one of %s")
	tNoCustomStatuses    = i18n.New("ステータス %q が見つかりません（この種類のステータスがまだ取得されていません。同期すると取得します）", "status %q is not found (the statuses of this type are not fetched yet; a sync fetches them)")
	tNoCustomStatus      = i18n.New("ステータス %q はこの種類にありません。%s のどれかを指定してください", "this type has no status %q; give one of %s")

	// templates, goals, projects, sections, briefs, the desk's lists
	tTemplateNone       = i18n.New("テンプレートが指定されていません", "no template is given")
	tTemplateNotFound   = i18n.New("テンプレート「%s」が見つかりません", "template \"%s\" is not found")
	tTemplateAmbiguous  = i18n.New("テンプレート「%s」に当てはまるものが複数あります: %s", "several templates match \"%s\": %s")
	tNoPeriods          = i18n.New("期間 %q はありません（期間がまだ取得されていません）", "no time period %q (the time periods are not fetched yet)")
	tNoPeriod           = i18n.New("期間 %q はありません（%s、または %s）", "no time period %q (%s, or %s)")
	tPeriodSep          = i18n.New("・", ", ")
	tProjectNameHere    = i18n.New("Asana のプロジェクトの名前はここでは変えられません", "an Asana project's name cannot be changed here")
	tProjectArchiveHere = i18n.New("Asana のプロジェクトのアーカイブはここでは変えられません", "an Asana project's archiving cannot be changed here")
	tNoMoveTarget       = i18n.New("移動先のセクションか、位置の目印 (前・後) を指定してください", "give the section to move to, or where (before or after)")
	tBriefEmpty         = i18n.New("ブリーフのタイトルも本文も空です", "the brief's title and body are both empty")
	tBriefNone          = i18n.New("このプロジェクトにはブリーフがありません", "this project has no brief")
	tWhereOneOf         = i18n.New("asana, local, github, all のどれかです: %q", "one of asana, local, github, all: %q")
	// awaiting reply (desk_awaiting.go, Issue #282)
	tAwaitingGitHub   = i18n.New("返事待ちはローカルの会話だけで分かります", "awaiting reply is known only from local conversations")
	tAwaitingModified = i18n.New("返事待ちは会話の時刻で並ぶので、--modified-within とは一緒に使えません", "--awaiting-reply cannot be used with --modified-within")

	// the outbox (outbox.go)
	tNotConflict = i18n.New("#%d は競合している変更ではありません（状態: %s）。%s は競合している変更にだけ使えます", "#%d is not a conflicting change (state: %s); %s works only on conflicting changes")
	tNotFailed   = i18n.New("#%d は送信に失敗した変更ではありません（状態: %s）。%s は送信に失敗した変更にだけ使えます", "#%d is not a change that failed to send (state: %s); %s works only on changes that failed to send")

	// the groups of a list (grouping.go)
	tGroupAssignee   = i18n.New("担当者", "Assignee")
	tGroupSection    = i18n.New("セクション", "Section")
	tGroupOther      = i18n.New("その他", "Other")
	tGroupNone       = i18n.New("未設定", "Not set")
	tGroupUnassigned = i18n.New("未割り当て", "Unassigned")
	// Issue #231: a free plan cannot read the project's custom field settings (402)
	tGroupByPlanFields = i18n.New("%q でグループ分けできません。無料プランでは、プロジェクトのフィールド設定を読めないためです。%q か %q から選んでください", "cannot group by %q: a free plan cannot read the project's custom field settings; choose %q or %q")
	// two axes (Issue #241, design 5.1)
	tGroupByTwice     = i18n.New("%q: 同じ基準は 1 回だけ選べます", "%q: the same grouping can be chosen only once")
	tGroupByAmbiguous = i18n.New("%q: 2 段に分ける位置が 1 つに決まりません（%s）。名前に「,」を含むフィールドは gid で指定してください", "%q: it can be split into two groupings in more than one way (%s); name the field whose name has a \",\" by its gid")
	tGroupByTooMany   = i18n.New("%q: グループ分けは 2 段までです", "%q: tasks can be grouped by two levels at most")
	tGroupByEmptyPart = i18n.New("%q: 空の部分があります。基準を「,」で 2 つまで並べてください", "%q: a part is empty; join up to two groupings with \",\"")
	tGroupByTooLong   = i18n.New("グループ分けの指定が長すぎます（%d バイトまで）", "the grouping is too long (%d bytes at most)")
	tGroupByGitHubOne = i18n.New("%q: GitHub の Project は 1 段だけでグループ分けできます", "%q: a GitHub Project's items can be grouped by one level only")
	tGroupUnusable    = i18n.New("（使えない選択肢）", "(options no longer offered)")
	tGroupMissing     = i18n.New("⌂ セクションが見つかりません", "⌂ Section not found")
	tGroupMissingWas  = i18n.New("⌂ セクションが見つかりません（元: %s）", "⌂ Section not found (was: %s)")

	// a commit's comment (gitlink.go), written into Asana
	tGitCompleted = i18n.New("コミット %s で完了にしました:\n\n", "Completed by commit %s:\n\n")
	tGitMentioned = i18n.New("コミット %s で言及されました:\n\n", "Mentioned in commit %s:\n\n")

	// .asana.json (workcontext.go)
	tContextNoSection = i18n.New("プロジェクト「%s」にセクション「%s」が見つかりません", "project \"%s\" has no section \"%s\"")
	tContextNoProject = i18n.New("プロジェクトがキャッシュにありません", "the project is not in the cache")
)

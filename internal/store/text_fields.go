package store

import "github.com/amasok/asagao/internal/i18n"

// The errors of custom fields (customfields.go, field_ops.go, desk_fields.go), in both
// languages (Issue #184).
var (
	tFieldNoneOnTask     = i18n.New("カスタムフィールド %q: このタスクにはカスタムフィールドがありません: %w", "custom field %q: this task has no custom fields: %w")
	tFieldNotOnTask      = i18n.New("カスタムフィールド %q（このタスクのフィールド: %s）: %w", "custom field %q (this task's fields: %s): %w")
	tFieldAmbiguous      = i18n.New("カスタムフィールド %q matches %s: %w", "custom field %q matches %s: %w")
	tFieldNotEditable    = i18n.New("カスタムフィールド「%s」は変更できません（%s）", "custom field \"%s\" cannot be changed (%s)")
	tFieldBadInput       = i18n.New("カスタムフィールド「%s」に設定できない値です: %v", "custom field \"%s\" cannot be set to: %v")
	tFieldOneValue       = i18n.New("カスタムフィールド「%s」には値を 1 つだけ指定してください", "give only one value for custom field \"%s\"")
	tFieldNumber         = i18n.New("カスタムフィールド「%s」は数値です: %q", "custom field \"%s\" is a number: %q")
	tFieldError          = i18n.New("カスタムフィールド「%s」: %w", "custom field \"%s\": %w")
	tFieldOptionsUnknown = i18n.New("カスタムフィールド「%s」の選択肢がまだ取得されていません（オンラインで同期してください）", "the options of custom field \"%s\" have not been fetched yet (sync online)")
	tOptionAmbiguous     = i18n.New("「%s」の選択肢 %q matches %s: %w", "option %[2]q of \"%[1]s\" matches %[3]s: %[4]w")
	tOptionNotFound      = i18n.New("「%s」の選択肢 %q（選択肢: %s）: %w", "option %[2]q of \"%[1]s\" (options: %[3]s): %[4]w")
	tFieldTwice          = i18n.New("カスタムフィールド %s が 2 回指定されています", "custom field %s is given twice")
	tFieldNotInProject   = i18n.New("このタスクには「%s」がありません（そのフィールドのあるプロジェクトに入っていません）", "this task does not have \"%s\" (it is in no project with that field)")
	tFieldBadValue       = i18n.New("カスタムフィールド「%s」（%s）に設定できない値です: %v", "custom field \"%s\" (%s) cannot be set to: %v")
	tOptionDisabled      = i18n.New("「%s」の選択肢「%s」は無効になっているので選べません", "option \"%[2]s\" of \"%[1]s\" is disabled and cannot be chosen")

	tOptionsUnknown       = i18n.New("選択肢がまだ取得されていません（オンラインで同期してください）", "the options have not been fetched yet (sync online)")
	tOptionNameEmpty      = i18n.New("選択肢の名前が空です", "the option name is empty")
	tFieldNotEnum         = i18n.New("カスタムフィールド「%s」は選択式ではありません（%s）", "custom field \"%s\" is not a choice field (%s)")
	tFieldReadOnly        = i18n.New("カスタムフィールド「%s」は変更できません", "custom field \"%s\" cannot be changed")
	tFieldInProject       = i18n.New("カスタムフィールド「%s」はすでにこのプロジェクトにあります", "custom field \"%s\" is already in this project")
	tFieldNotInThisProj   = i18n.New("カスタムフィールド「%s」はこのプロジェクトにありません", "custom field \"%s\" is not in this project")
	tWorkspaceFieldsUnset = i18n.New("カスタムフィールド %q: このワークスペースのカスタムフィールドがまだ取得されていません（オンラインで同期してください）: %w", "custom field %q: the custom fields of this workspace have not been fetched yet (sync online): %w")
	// The fields of a project a task is created in (Issue #280).
	tProjectFieldsUnread  = i18n.New("カスタムフィールド %q: プロジェクト「%s」のフィールドをまだ Asana から読んでいません。sync してからもう一度試してください: %w", "custom field %q: the fields of project \"%s\" have not been read from Asana yet; sync, then try again: %w")
	tProjectFieldsRefused = i18n.New("カスタムフィールド %q: プロジェクト「%s」のフィールドは、このワークスペースのプランでは使えません: %w", "custom field %q: the fields of project \"%s\" are not available on this workspace's plan: %w")
	tProjectFieldsNone    = i18n.New("カスタムフィールド %q: プロジェクト「%s」にはカスタムフィールドがありません: %w", "custom field %q: project \"%s\" has no custom fields: %w")
	tProjectFieldNotIn    = i18n.New("プロジェクト「%[2]s」にカスタムフィールド %[1]q はありません（あるもの: %[3]s）: %[4]w", "project \"%[2]s\" has no custom field %[1]q (it has: %[3]s): %[4]w")
	tFieldArg             = i18n.New("カスタムフィールド %q: %w", "custom field %q: %w")

	// Local-only tasks' values (desk_fields.go, desk_send_fields.go).
	tDeskFieldGone      = i18n.New("カスタムフィールド %q は使えなくなったフィールドの %s のどれか。gid で指定してください: %w", "custom field %q is one of the fields no longer usable %s; give its gid: %w")
	tDeskFieldNone      = i18n.New("カスタムフィールド %q: このローカルのタスクにはカスタムフィールドがありません（Asana のプロジェクトかタスクに置いたものだけが持てます）: %w", "custom field %q: this local task has no custom fields (only one placed in an Asana project or task has them): %w")
	tDeskFieldNotOnTask = i18n.New("カスタムフィールド %q（このローカルのタスクのフィールド: %s）: %w", "custom field %q (this local task's fields: %s): %w")
	tFieldUserUnknown   = i18n.New("カスタムフィールド「%s」: ユーザー %s はキャッシュにありません: %w", "custom field \"%s\": user %s is not in the cache: %w")
	tFieldTextTooLong   = i18n.New("カスタムフィールド「%s」のテキストが長すぎます（%d 文字まで）", "the text of custom field \"%s\" is too long (up to %d characters)")
	tFieldTooManyValues = i18n.New("カスタムフィールド「%s」の値が多すぎます（%d 個まで）", "custom field \"%s\" has too many values (up to %d)")
	tFieldValueTooLarge = i18n.New("カスタムフィールド「%s」の値が大きすぎます（%d バイトまで）", "the value of custom field \"%s\" is too large (up to %d bytes)")

	// Shown (and kept in what a send did) for a local value of a field Asana no longer has,
	// and after the display of an option Asana disabled.
	tFieldNotInAsana   = i18n.New("（Asana に無いフィールド）", "(a field not in Asana)")
	tOptionNotUsable   = i18n.New("(Asana で使えない選択肢)", "(an option not usable in Asana)")
	tValuesRefused     = i18n.New("ローカルの値のどれかを Asana が受け付けませんでした。", "Asana refused one of the local values.")
	tValuesRefusedSome = i18n.New("Asana がローカルの値 (%s) を受け付けませんでした。値を直すか消してから上げ直してください。", "Asana refused the local values (%s). Fix or remove them, then send again.")
	tValuesSeparator   = i18n.New("、", ", ")
	tChangedAfterSent  = i18n.New("%s送ったあとにローカルで変えた値)", "%sa value changed locally after it was sent)")
)

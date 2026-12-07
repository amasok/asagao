package cli

import "github.com/amasok/asagao/internal/i18n"

// The texts of the template and duplicate commands (template.go) (#184, design 3 章).
var (
	tTmplNoTask        = i18n.New("このプロジェクトにはタスクテンプレートがありません", "This project has no task templates")
	tTmplNoProject     = i18n.New("プロジェクトテンプレートがありません", "No project templates")
	tTmplTeam          = i18n.New("  チーム: %s", "  team: %s")
	tTmplDate          = i18n.New("  日付: %s  (%s)", "  date: %s  (%s)")
	tTmplRole          = i18n.New("  役割: %s  (%s)", "  role: %s  (%s)")
	tTmplPlanTask      = i18n.New("タスクテンプレート「%s」からタスクを作る", "create a task from task template \"%s\"")
	tTmplPlanProject   = i18n.New("プロジェクトテンプレート「%s」からプロジェクト「%s」を作る", "create project \"%[2]s\" from project template \"%[1]s\"")
	tTmplCopyName      = i18n.New("%s のコピー", "Copy of %s")
	tTmplPlanDuplicate = i18n.New("プロジェクトを「%s」として複製", "duplicate the project as \"%s\"")
	tTmplMadeTask      = i18n.New("タスクを作りました: %s (%s)", "Created the task: %s (%s)")
	tTmplMadeProject   = i18n.New("プロジェクトを作りました: %s (%s)", "Created the project: %s (%s)")
	tTmplSubtasksLater = i18n.New("  サブタスクは Asana が作っている途中です。task show で開くと取り込みます", "  Asana is still making the subtasks; task show brings them in")
	tTmplContentsLater = i18n.New("  中身は Asana が作っている途中です。次の同期で取り込みます", "  Asana is still making its contents; the next sync brings them in")
	tTmplKeyValue      = i18n.New("%s は 名前=値 の形で書いてください: %q", "write %s as name=value: %q")
	tTmplKeyTwice      = i18n.New("%s %s が 2 回あります", "%s %s is given twice")
	tTmplNoUser        = i18n.New("ユーザーを指定してください", "give a user")
)

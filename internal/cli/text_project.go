package cli

import "github.com/amasok/asagao/internal/i18n"

// The texts of the project commands (project.go) (#184, design 3 章).

// project list and teams.
var (
	tProjectLocalMark  = i18n.New("ローカルだけ・未完了 %d 件", "local only, %d open")
	tProjectUnfetched  = i18n.New("タスク未取得", "tasks not fetched")
	tProjectGroupDesk  = i18n.New("ローカル（Asana には送りません）", "Local (never sent to Asana)")
	tProjectGroupGH    = i18n.New("GitHub（読み取りだけ）", "GitHub (read-only)")
	tProjectNoTeams    = i18n.New("チームはありません（チームのないワークスペースか、まだ同期していません）", "No teams (a workspace without teams, or not synced yet)")
	tProjectDeskHead   = i18n.New("%s ローカルだけのプロジェクト（Asana には送りません）", "%s Local-only project (never sent to Asana)")
	tProjectStaleCache = i18n.New("（Asana から取れなかったため、一部はキャッシュの内容です: %v）", "(could not reach Asana, so some of this is the cache: %v)")
)

// project show (printProjectOverview).
var (
	tProjectTeam       = i18n.New("チーム", "Team")
	tProjectOwner      = i18n.New("オーナー", "Owner")
	tProjectPeriod     = i18n.New("期間", "Dates")
	tProjectColor      = i18n.New("色", "Color")
	tDateRange         = i18n.New("%s 〜 %s", "%s - %s")
	tIterationRange    = i18n.New("%s〜%s", "%s-%s")
	tProjectDoneOf     = i18n.New("%d / %d 件完了", "%d / %d done")
	tProjectPercent    = i18n.New("（%d%%）", " (%d%%)")
	tProjectMilestones = i18n.New("、マイルストーン %d / %d", ", milestones %d / %d")
	tProjectProgress   = i18n.New("進み具合", "Progress")
	tProjectLatest     = i18n.New("最新のステータス", "Latest status")
	tProjectUnsent     = i18n.New("未送信", "Unsent")
	tProjectUnsentText = i18n.New("説明などの変更がまだ Asana に送られていません", "changes (the description and so on) are not sent to Asana yet")
	tProjectNotes      = i18n.New("説明:", "Description:")
	tProjectBrief      = i18n.New("ブリーフ", "Brief")
	tProjectBriefTitle = i18n.New("ブリーフ「%s」", "Brief \"%s\"")
)

// archivedText says a project was archived, or unarchived when undo.
func archivedText(l i18n.Lang, undo bool) string {
	if undo {
		return tProjectUnarchived.In(l)
	}
	return tProjectArchived.In(l)
}

// The writes of the project commands.
var (
	tProjectEditWhat     = i18n.New("変える項目を --notes / --owner / --start / --due / --color（ローカルのプロジェクトは --name も）で指定してください", "say what to change with --notes / --owner / --start / --due / --color (and --name for a local project)")
	tProjectEdited       = i18n.New("プロジェクトを変更しました", "Changed the project")
	tProjectNoStatus     = i18n.New("ステータス更新はまだありません", "No status updates yet")
	tProjectStatusPosted = i18n.New("ステータスを投稿しました", "Posted the status")
	tProjectDeskNoTeam   = i18n.New("--team: ローカルのプロジェクトはチームに入りません（Asana に作るなら --local-only を外してください）", "--team: a local project is in no team (leave out --local-only to create it in Asana)")
	tProjectPlanCreate   = i18n.New("プロジェクト「%s」の作成", "create project \"%s\"")
	tProjectCreated      = i18n.New("プロジェクトを作りました: %s (%s)", "Created the project: %s (%s)")
	tProjectCreatedTeam  = i18n.New("  チーム: %s", "  team: %s")
	tProjectDeskCreated  = i18n.New("ローカルのプロジェクトを作りました: %s (%s)%s", "Created the local project: %s (%s)%s")
	tProjectArchived     = i18n.New("アーカイブしました", "Archived")
	tProjectUnarchived   = i18n.New("アーカイブを解除しました", "Unarchived")
	tProjectPlanArchive  = i18n.New("プロジェクト「%s」のアーカイブ", "archive project \"%s\"")
	tProjectPlanUnarch   = i18n.New("プロジェクト「%s」のアーカイブの解除", "unarchive project \"%s\"")
	tProjectPlanAddMem   = i18n.New("プロジェクト「%s」にメンバー「%s」を追加", "add member \"%[2]s\" to project \"%[1]s\"")
	tProjectPlanRmMem    = i18n.New("プロジェクト「%s」からメンバー「%s」を外す", "remove member \"%[2]s\" from project \"%[1]s\"")
)

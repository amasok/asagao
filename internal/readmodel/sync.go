package readmodel

import (
	"errors"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/plan"
)

// What one sync, one project opened or a fetch of a task's details did, and the errors and
// messages of Asana that the entry points show (Issue #121): they are here, not in
// internal/sync, so that the entry points read them without knowing the sync.

// SyncOptions is what one sync is asked to do (app.Remote.Sync).
type SyncOptions struct {
	// ForceFull fetches everything in the retention window (a full sync).
	ForceFull bool
	// DeferCompleted leaves the completed tasks of what is fetched for the first time to
	// FetchCompleted (SyncResult.CompletedPending), so the incomplete ones are shown first.
	DeferCompleted bool
	// PullOnly only fetches: queued changes stay in the outbox.
	PullOnly bool
	// Interactive is a sync the user asked for (TUI r, asagao sync): GitHub is synced even
	// less than a minute after the last (the automatic syncs and MCP's sync skip it then).
	Interactive bool
	// Progress receives human-readable progress messages (nil: none).
	Progress func(format string, args ...any)
}

// PlaceError is an error of a place's service (app.Remote): its text is the error's, and
// errors.Is and errors.As look at the error.
type PlaceError struct {
	Place gid.Place
	Err   error
}

func (e *PlaceError) Error() string { return e.Err.Error() }
func (e *PlaceError) Unwrap() error { return e.Err }

// ErrorIn reports whether err is target (errors.Is) and of which place: the place of the
// PlaceError it is wrapped in, or PlaceUnknown when it is not wrapped in one.
func ErrorIn(err, target error) (gid.Place, bool) {
	if !errors.Is(err, target) {
		return gid.PlaceUnknown, false
	}
	var pe *PlaceError
	if errors.As(err, &pe) {
		return pe.Place, true
	}
	return gid.PlaceUnknown, true
}

// SyncResult is what one sync did.
type SyncResult struct {
	Full bool `json:"full"`
	// Poll: every project was fetched with modified_since (see PollInterval). Otherwise
	// projects were brought up to date from their events.
	Poll       bool       `json:"poll"`
	Events     int        `json:"events"`              // events read
	Fallbacks  int        `json:"fallbacks,omitempty"` // projects fetched again because their events could not be used
	Push       PushResult `json:"push"`
	Workspaces int        `json:"workspaces"`
	Projects   int        `json:"projects"` // projects whose tasks were synced
	// Listed is the projects only listed: their tasks are fetched once opened (#54).
	Listed int `json:"listed"`
	// CompletedPending: completed tasks of what was fetched for the first time are still to
	// fetch (Syncer.DeferCompleted): call FetchCompleted.
	CompletedPending bool `json:"completed_pending,omitempty"`
	// Requests is how many HTTP requests were sent to Asana (if the client counts them).
	Requests int64 `json:"requests"`
	Tasks    int   `json:"tasks"`
	Pruned   int64 `json:"pruned"`
	// OrderPending: sections and parents whose order (#51) Asana could not give: the
	// next sync lists them again.
	OrderPending int           `json:"order_pending,omitempty"`
	Duration     time.Duration `json:"duration_ns"`
	// Providers is what the places other than Asana did (GitHub, #104); none when no
	// other place is in use.
	Providers []PlaceSyncResult `json:"providers,omitempty"`
}

// OpenResult is what OpenProject did.
type OpenResult struct {
	// State is the project's tasks state afterwards (Tasks*).
	State string `json:"state"`
	// Fetched: tasks were fetched now (otherwise they were cached already).
	Fetched bool `json:"fetched"`
	// Tasks is how many tasks (and subtasks) were fetched, each counted once.
	Tasks    int   `json:"tasks"`
	Requests int64 `json:"requests"`
}

// AttachmentsError means a task's details were refreshed except for its attachments.
type AttachmentsError struct{ Err error }

func (e *AttachmentsError) Error() string {
	return "添付ファイルを取得できませんでした: " + e.Err.Error()
}
func (e *AttachmentsError) Unwrap() error { return e.Err }

// TemplatePlanError is a 402 for templates: the workspace's plan lacks them.
type TemplatePlanError struct {
	Feature string
	Err     error
}

func (e *TemplatePlanError) Error() string {
	what := map[string]string{
		plan.TaskTemplates:    "タスクテンプレート",
		plan.ProjectTemplates: "プロジェクトテンプレート",
	}[e.Feature]
	return "このワークスペースのプランでは、" + what + "を API で使えません (Asana が 402 を返しました)"
}
func (e *TemplatePlanError) Unwrap() error { return e.Err }

// InboxUnavailableMessage explains (in Japanese) why the inbox shows recent updates
// instead, and what to do about it. scopes is config auth.scopes (empty: full permissions).
// sync's output has an English copy (internal/cli/sync.go inboxUnavailableLine): change both.
func InboxUnavailableMessage(st InboxState, scopes []string) string {
	switch st.Status {
	case InboxOK:
		return ""
	case "":
		return "受信トレイ（Asana の通知）は次の同期で取得します。それまでは最近の更新を表示します"
	case InboxForbidden:
		if len(scopes) > 0 && !slices.Contains(scopes, "notifications:read") {
			return "受信トレイ（Asana の通知）を見るには、config.toml の auth.scopes と Asana のアプリ設定に " +
				"notifications:read と notifications:write を追加し、asagao auth login でログインし直してください。" +
				"それまでは最近の更新を表示します"
		}
		return "受信トレイ（Asana の通知）を見る権限がありません。asagao auth login でログインし直してください" +
			"（Asana のアプリ設定で通知の権限 notifications:read / notifications:write も許可してください）。それまでは最近の更新を表示します"
	case InboxPayment:
		return "このワークスペースのプランでは Asana の通知を API で取得できません。最近の更新を表示します"
	}
	return "Asana の通知を取得できませんでした（" + st.Error + "）。最近の更新を表示します"
}

// InboxReadOnlyMessage explains (in Japanese) that notifications cannot be marked read /
// unread, and what to do about it. scopes is config auth.scopes.
func InboxReadOnlyMessage(scopes []string) string {
	if len(scopes) > 0 && !slices.Contains(scopes, "notifications:write") {
		return "通知を既読・未読にするには、config.toml の auth.scopes と Asana のアプリ設定に notifications:write を追加し、" +
			"asagao auth login でログインし直してください（通知を見ることはできます）"
	}
	return "通知を既読・未読にする権限がありません。Asana のアプリ設定で notifications:write を許可し、" +
		"asagao auth login でログインし直してください（通知を見ることはできます）"
}

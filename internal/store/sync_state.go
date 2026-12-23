package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Unexported sync_state key prefixes and names. Existing values in store.db depend on these
// exact strings, so they must never change.
const (
	keyMeGID                 = "me_gid"
	keyLastSync              = "last_sync"
	keyLastFullSync          = "last_full_sync"
	keyLastPoll              = "last_poll"
	keyEvents                = "events:"
	keyPlanUnavailable       = "plan_unavailable:"
	keyCustomFields          = "custom_fields:"
	keyCustomTypes           = "custom_types:"
	keyCustomFieldsRefused   = "custom_fields_402:"
	keyUserTaskList          = "user_task_list:"
	keyWorkspaceCustomFields = "workspace_custom_fields:"
	keyFieldOptionsLocked    = "field_options_locked:"
	keyProjectFieldsLocked   = "project_fields_locked:"
	keyTeams                 = "teams:"
	keyTimeEntries           = "time_entries:"
	keyCustomID              = "custom_id:"
	keyProjectTasks          = "project_tasks:"
	keyMyTasks               = "my_tasks:"
	keyTaskOrder             = "task_order:"
	keySubtaskOrder          = "subtask_order"
	keyGoals                 = "goals:"
	keyPortfolios            = "portfolios:"
	keyCollapsed             = "ui:collapsed:"
	keyLayout                = "ui:layout"
	keyGroupBy               = "ui:group_by:"
	keyCardFields            = "ui:card_fields:"
	keyProjectTasksSynced    = "tasks_synced:"
	keyLastSkipped           = "last_skipped"
	keyFirstSync             = "first_sync"
	keyDeleteCheck           = "delete_check:" // + the delete's entry + ":" + a subtask (parent_moves.go)
)

// Unexported sync_state key prefixes mapping local GIDs to what Asana created.
const (
	resultPrefixTask       = "gid:"
	resultPrefixStory      = "story:"
	resultPrefixAttachment = "att:"
	resultPrefixStatus     = "status:"
	resultPrefixTag        = "tag:"
	resultPrefixSection    = "section:"
	resultPrefixTimeEntry  = "time:"
	resultPrefixEnumOption = "enum_option:"
)

func planKey(feature, workspaceGID string) string {
	return keyPlanUnavailable + feature + ":" + workspaceGID
}

func resultPrefix(kind readmodel.ResultKind) (string, error) {
	switch kind {
	case readmodel.ResultTask:
		return resultPrefixTask, nil
	case readmodel.ResultStory:
		return resultPrefixStory, nil
	case readmodel.ResultAttachment:
		return resultPrefixAttachment, nil
	case readmodel.ResultStatus:
		return resultPrefixStatus, nil
	case readmodel.ResultTag:
		return resultPrefixTag, nil
	case readmodel.ResultSection:
		return resultPrefixSection, nil
	case readmodel.ResultTimeEntry:
		return resultPrefixTimeEntry, nil
	case readmodel.ResultEnumOption:
		return resultPrefixEnumOption, nil
	}
	return "", fmt.Errorf("unknown result kind %q", kind)
}

func formatSyncTime(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.RFC3339)
}

func (s *Store) syncTime(ctx context.Context, key string) (time.Time, error) {
	v, err := s.SyncState(ctx, key)
	if err != nil || v == "" {
		return time.Time{}, err
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}, nil // corrupt value: treat as never set
	}
	return t, nil
}

func (s *Store) setSyncTime(ctx context.Context, key string, at time.Time) error {
	return s.SetSyncState(ctx, key, formatSyncTime(at))
}

// --- 402 plan refusals ---

// PlanRefusedAt reports when Asana refused feature in workspaceGID with 402.
// Empty or corrupt timestamp values return zero, false, nil so corrupt records never
// permanently lock a feature.
func (s *Store) PlanRefusedAt(ctx context.Context, feature, workspaceGID string) (time.Time, bool, error) {
	v, err := s.SyncState(ctx, planKey(feature, workspaceGID))
	if err != nil || v == "" {
		return time.Time{}, false, err
	}
	at, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}, false, nil
	}
	return at, true, nil
}

// RecordPlanRefusal records that Asana refused feature in workspaceGID at at.
func (s *Store) RecordPlanRefusal(ctx context.Context, feature, workspaceGID string, at time.Time) error {
	return s.setSyncTime(ctx, planKey(feature, workspaceGID), at)
}

// ClearPlanRefusal clears any recorded 402 refusal for feature in workspaceGID.
func (s *Store) ClearPlanRefusal(ctx context.Context, feature, workspaceGID string) error {
	key := planKey(feature, workspaceGID)
	v, err := s.SyncState(ctx, key)
	if err != nil || v == "" {
		return err
	}
	return s.SetSyncState(ctx, key, "")
}

// --- Account and sync timestamps ---

// SyncedMeGID returns the Asana user GID that the local data was synced with ("" if never synced).
func (s *Store) SyncedMeGID(ctx context.Context) (string, error) {
	return s.SyncState(ctx, keyMeGID)
}

// SetMeGID records the Asana user GID that the local data belongs to. The record of the
// changes to the Asana tasks (asana_changes) is emptied when it was of another account
// (Issue #279; a reset keeps it, but not sync_state).
func (s *Store) SetMeGID(ctx context.Context, gid string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := setChangesAccountTx(ctx, tx, gid); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx,
			"INSERT INTO sync_state(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
			keyMeGID, gid)
		return err
	})
}

func (s *Store) LastSyncAt(ctx context.Context) (time.Time, error) {
	return s.syncTime(ctx, keyLastSync)
}

// lastSkipped is the value of keyLastSkipped: the projects skipped by the sync recorded at At
// (the value of keyLastSync then). When the two differ, an older version synced since and the
// list is not of the last sync (Issue #339).
type lastSkipped struct {
	At      string                     `json:"at"`
	Skipped []readmodel.SkippedProject `json:"skipped"`
}

// of returns the projects skipped by the sync of last (the value of keyLastSync), not nil,
// or nil when the list is of another sync, broken or none.
func (l lastSkipped) of(last string) []readmodel.SkippedProject {
	if last == "" || l.At != last {
		return nil
	}
	return append([]readmodel.SkippedProject{}, l.Skipped...)
}

func parseLastSkipped(v string) lastSkipped {
	var l lastSkipped
	if v == "" || termsafe.Unmarshal([]byte(v), &l) != nil { // the names are Asana's
		return lastSkipped{}
	}
	return l
}

func setStateTx(ctx context.Context, tx *sql.Tx, key, value string) error {
	_, err := tx.ExecContext(ctx,
		"INSERT INTO sync_state(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", key, value)
	return err
}

func setLastSkippedTx(ctx context.Context, tx *sql.Tx, l lastSkipped) error {
	if l.Skipped == nil {
		l.Skipped = []readmodel.SkippedProject{}
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	return setStateTx(ctx, tx, keyLastSkipped, string(b))
}

// SetLastSyncAt records the sync that finished: when it started, and the projects it skipped
// (which replace the previous sync's), both or neither.
func (s *Store) SetLastSyncAt(ctx context.Context, at time.Time, skipped []readmodel.SkippedProject) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		// (none when an older version synced first: readmodel.Stats.FirstSync)
		if _, err := tx.ExecContext(ctx, `INSERT INTO sync_state(key, value) SELECT ?, ?
			WHERE NOT EXISTS (SELECT 1 FROM sync_state WHERE key IN (?, ?))`,
			keyFirstSync, formatSyncTime(at), keyFirstSync, keyLastSync); err != nil {
			return err
		}
		if err := setStateTx(ctx, tx, keyLastSync, formatSyncTime(at)); err != nil {
			return err
		}
		return setLastSkippedTx(ctx, tx, lastSkipped{At: formatSyncTime(at), Skipped: skipped})
	})
}

// lastSyncSkipped reads the last sync's time as stored and the projects it skipped, both of
// the same moment; skipped is nil when it is not known (see lastSkipped).
func lastSyncSkipped(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (last string, skipped []readmodel.SkippedProject, err error) {
	var v string
	err = db.QueryRowContext(ctx, `SELECT
		COALESCE((SELECT value FROM sync_state WHERE key = ?), ''),
		COALESCE((SELECT value FROM sync_state WHERE key = ?), '')`, keyLastSync, keyLastSkipped).Scan(&last, &v)
	if err != nil {
		return "", nil, err
	}
	return last, parseLastSkipped(v).of(last), nil
}

// AddLastSkipped adds the projects FetchCompleted skipped to those of the last sync (each
// once). When the last sync's are not known, nothing is recorded: a part of them would look
// like all.
func (s *Store) AddLastSkipped(ctx context.Context, skipped []readmodel.SkippedProject) error {
	if len(skipped) == 0 {
		return nil
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		last, list, err := lastSyncSkipped(ctx, tx)
		if err != nil || list == nil {
			return err
		}
		for _, sk := range skipped {
			if !slices.ContainsFunc(list, func(o readmodel.SkippedProject) bool { return o.GID == sk.GID }) {
				list = append(list, sk)
			}
		}
		return setLastSkippedTx(ctx, tx, lastSkipped{At: last, Skipped: list})
	})
}

// tasksSynced is the value of keyProjectTasksSynced: the project's tasks matched Asana's at
// At, and every change up to the events token Token is in the cache (Issue #339).
type tasksSynced struct {
	At    string `json:"at"`
	Token string `json:"token"`
}

func parseTasksSynced(v string) (at time.Time, token string) {
	var t tasksSynced
	if v == "" || json.Unmarshal([]byte(v), &t) != nil {
		return time.Time{}, ""
	}
	at, err := time.Parse(time.RFC3339, t.At)
	if err != nil {
		return time.Time{}, "" // corrupt value: treat as never set
	}
	return at.UTC(), t.Token
}

// ProjectTasksSynced returns when the project's tasks last matched Asana's (zero: not known)
// and the events token up to which every change was taken in then.
func (s *Store) ProjectTasksSynced(ctx context.Context, projectGID string) (at time.Time, token string, err error) {
	v, err := s.SyncState(ctx, keyProjectTasksSynced+projectGID)
	if err != nil {
		return time.Time{}, "", err
	}
	at, token = parseTasksSynced(v)
	return at, token, nil
}

func (s *Store) SetProjectTasksSynced(ctx context.Context, projectGID string, at time.Time, token string) error {
	b, err := json.Marshal(tasksSynced{At: formatSyncTime(at), Token: token})
	if err != nil {
		return err
	}
	return s.SetSyncState(ctx, keyProjectTasksSynced+projectGID, string(b))
}

func (s *Store) LastFullSyncAt(ctx context.Context) (time.Time, error) {
	return s.syncTime(ctx, keyLastFullSync)
}

func (s *Store) SetLastFullSyncAt(ctx context.Context, at time.Time) error {
	return s.setSyncTime(ctx, keyLastFullSync, at)
}

func (s *Store) LastPollAt(ctx context.Context) (time.Time, error) {
	return s.syncTime(ctx, keyLastPoll)
}

func (s *Store) SetLastPollAt(ctx context.Context, at time.Time) error {
	return s.setSyncTime(ctx, keyLastPoll, at)
}

// --- Cursors and fetched timestamps ---

func (s *Store) EventsToken(ctx context.Context, projectGID string) (string, error) {
	return s.SyncState(ctx, keyEvents+projectGID)
}

func (s *Store) SetEventsToken(ctx context.Context, projectGID, token string) error {
	return s.SetSyncState(ctx, keyEvents+projectGID, token)
}

func (s *Store) SetUserTaskListGID(ctx context.Context, workspaceGID, listGID string) error {
	return s.SetSyncState(ctx, keyUserTaskList+workspaceGID, listGID)
}

func (s *Store) ProjectCustomFieldsFetchedAt(ctx context.Context, projectGID string) (string, error) {
	return s.SyncState(ctx, keyCustomFields+projectGID)
}

func (s *Store) SetProjectCustomFieldsFetchedAt(ctx context.Context, projectGID string, at time.Time) error {
	return s.setSyncTime(ctx, keyCustomFields+projectGID, at)
}

// ProjectCustomFieldsRefused reports whether Asana answered the last fetch of the
// project's custom field settings with 402 (a free plan cannot read them, Issue #231),
// so the entry points can say why the project shows no fields.
func (s *Store) ProjectCustomFieldsRefused(ctx context.Context, projectGID string) (bool, error) {
	v, err := s.SyncState(ctx, keyCustomFieldsRefused+projectGID)
	return v == "1", err
}

// SetProjectCustomFieldsRefused records whether Asana answered the fetch of the project's
// custom field settings with 402 ("1") or not ("0"). Either way the answer is then known,
// which ProjectCustomFieldsRefusalUnknown tells apart from a store that never recorded it.
func (s *Store) SetProjectCustomFieldsRefused(ctx context.Context, projectGID string, refused bool) error {
	v := "0"
	if refused {
		v = "1"
	}
	return s.SetSyncState(ctx, keyCustomFieldsRefused+projectGID, v)
}

// ProjectCustomFieldsRefusalUnknown reports whether the project's custom field settings
// were fetched, none is cached, and whether Asana refused them (402) was never recorded:
// a store synced before Issue #231 recorded a 402 as "no fields". A sync fetches them
// once more to learn it (Issue #238); afterwards the answer is recorded and this is false.
func (s *Store) ProjectCustomFieldsRefusalUnknown(ctx context.Context, projectGID string) (bool, error) {
	var unknown bool
	err := s.db.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM sync_state WHERE key = ? AND value != '')
		AND NOT EXISTS(SELECT 1 FROM sync_state WHERE key = ? AND value != '')
		AND NOT EXISTS(SELECT 1 FROM project_custom_fields WHERE project_gid = ?)`,
		keyCustomFields+projectGID, keyCustomFieldsRefused+projectGID, projectGID).Scan(&unknown)
	return unknown, err
}

func (s *Store) ProjectCustomTypesFetchedAt(ctx context.Context, projectGID string) (string, error) {
	return s.SyncState(ctx, keyCustomTypes+projectGID)
}

func (s *Store) SetProjectCustomTypesFetchedAt(ctx context.Context, projectGID string, at time.Time) error {
	return s.setSyncTime(ctx, keyCustomTypes+projectGID, at)
}

func (s *Store) WorkspaceTeamsFetchedAt(ctx context.Context, workspaceGID string) (string, error) {
	return s.SyncState(ctx, keyTeams+workspaceGID)
}

func (s *Store) SetWorkspaceTeamsFetchedAt(ctx context.Context, workspaceGID string, at time.Time) error {
	return s.setSyncTime(ctx, keyTeams+workspaceGID, at)
}

func (s *Store) WorkspaceCustomFieldsFetchedAt(ctx context.Context, workspaceGID string) (string, error) {
	return s.SyncState(ctx, keyWorkspaceCustomFields+workspaceGID)
}

func (s *Store) SetWorkspaceCustomFieldsFetchedAt(ctx context.Context, workspaceGID string, at time.Time) error {
	return s.setSyncTime(ctx, keyWorkspaceCustomFields+workspaceGID, at)
}

func (s *Store) GoalsFetchedAt(ctx context.Context, workspaceGID string) (string, error) {
	return s.SyncState(ctx, keyGoals+workspaceGID)
}

func (s *Store) SetGoalsFetchedAt(ctx context.Context, workspaceGID string, at time.Time) error {
	return s.setSyncTime(ctx, keyGoals+workspaceGID, at)
}

func (s *Store) PortfoliosFetchedAt(ctx context.Context, workspaceGID string) (string, error) {
	return s.SyncState(ctx, keyPortfolios+workspaceGID)
}

func (s *Store) SetPortfoliosFetchedAt(ctx context.Context, workspaceGID string, at time.Time) error {
	return s.setSyncTime(ctx, keyPortfolios+workspaceGID, at)
}

// --- 403 locks ---

func (s *Store) FieldOptionsLocked(ctx context.Context, fieldGID string) (bool, error) {
	v, err := s.SyncState(ctx, keyFieldOptionsLocked+fieldGID)
	return v != "", err
}

func (s *Store) SetFieldOptionsLocked(ctx context.Context, fieldGID string, at time.Time) error {
	return s.setSyncTime(ctx, keyFieldOptionsLocked+fieldGID, at)
}

func (s *Store) ProjectFieldsLocked(ctx context.Context, projectGID string) (bool, error) {
	v, err := s.SyncState(ctx, keyProjectFieldsLocked+projectGID)
	return v != "", err
}

func (s *Store) SetProjectFieldsLocked(ctx context.Context, projectGID string, at time.Time) error {
	return s.setSyncTime(ctx, keyProjectFieldsLocked+projectGID, at)
}

// --- Custom ID cache ---

func (s *Store) CustomIDTaskGID(ctx context.Context, customID string) (string, error) {
	return s.SyncState(ctx, keyCustomID+customID)
}

func (s *Store) SetCustomIDTaskGID(ctx context.Context, customID, taskGID string) error {
	return s.SetSyncState(ctx, keyCustomID+customID, taskGID)
}

// --- Lazy sync and order retry state ---

func (s *Store) SetProjectTaskState(ctx context.Context, projectGID, state string) error {
	return s.SetSyncState(ctx, keyProjectTasks+projectGID, state)
}

func (s *Store) StoredProjectTaskStates(ctx context.Context) (map[string]string, error) {
	return s.SyncStatesWithPrefix(ctx, keyProjectTasks)
}

func (s *Store) MyTaskState(ctx context.Context, workspaceGID string) (string, error) {
	return s.SyncState(ctx, keyMyTasks+workspaceGID)
}

func (s *Store) MyTaskStates(ctx context.Context) (map[string]string, error) {
	return s.SyncStatesWithPrefix(ctx, keyMyTasks)
}

func (s *Store) SetMyTaskState(ctx context.Context, workspaceGID, state string) error {
	return s.SetSyncState(ctx, keyMyTasks+workspaceGID, state)
}

func (s *Store) PendingSectionOrders(ctx context.Context, projectGID string) (string, error) {
	return s.SyncState(ctx, keyTaskOrder+projectGID)
}

func (s *Store) SetPendingSectionOrders(ctx context.Context, projectGID, value string) error {
	return s.SetSyncState(ctx, keyTaskOrder+projectGID, value)
}

func (s *Store) PendingSubtaskOrders(ctx context.Context) (string, error) {
	return s.SyncState(ctx, keySubtaskOrder)
}

func (s *Store) SetPendingSubtaskOrders(ctx context.Context, value string) error {
	return s.SetSyncState(ctx, keySubtaskOrder, value)
}

// --- TUI UI state ---

func (s *Store) CollapsedGroups(ctx context.Context, scope string) (string, error) {
	return s.SyncState(ctx, keyCollapsed+scope)
}

func (s *Store) SetCollapsedGroups(ctx context.Context, scope, raw string) error {
	return s.SetSyncState(ctx, keyCollapsed+scope, raw)
}

// GroupBy is what the TUI groups a project's tasks by ("" = sections; #94).
func (s *Store) GroupBy(ctx context.Context, projectGID string) (string, error) {
	return s.SyncState(ctx, keyGroupBy+projectGID)
}

func (s *Store) SetGroupBy(ctx context.Context, projectGID, raw string) error {
	return s.SetSyncState(ctx, keyGroupBy+projectGID, raw)
}

// CardFields is the fields the TUI's board cards of a project show (#259), as JSON
// {"fields":[…]}; "" = not chosen (the important ones). Not checked here (tui does).
func (s *Store) CardFields(ctx context.Context, projectGID string) (string, error) {
	return s.SyncState(ctx, keyCardFields+projectGID)
}

func (s *Store) SetCardFields(ctx context.Context, projectGID, raw string) error {
	return s.SetSyncState(ctx, keyCardFields+projectGID, raw)
}

// ClearCardFields forgets the choice: the cards show the important fields again.
func (s *Store) ClearCardFields(ctx context.Context, projectGID string) error {
	if err := webWrite(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM sync_state WHERE key = ?", keyCardFields+projectGID)
	return err
}

func (s *Store) LayoutState(ctx context.Context) (string, error) {
	return s.SyncState(ctx, keyLayout)
}

func (s *Store) SetLayoutState(ctx context.Context, raw string) error {
	return s.SetSyncState(ctx, keyLayout, raw)
}

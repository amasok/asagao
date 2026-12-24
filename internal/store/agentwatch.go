package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/domain/agentchat"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The agents that wait for the user, and what the user asked them (Issue #361,
// openspec/changes/archive/2026-12-23-agent-watch design.md 3 章, design-wait.md 5 章, design-ask.md 1〜4 章).
// Only this file reads and writes agent_watchers and agent_requests (a reset empties the
// latter). None of it moves DeskRev: a beat every ten seconds would make every screen read
// the desk again.

// openRequest is what SQL calls a request that has not ended at a time (its argument).
const openRequest = "state IN ('waiting','taken') AND expires_at > ?"

// PutWatcher records that a call of w begins to wait at now: a new watcher, or one that
// waits again (w.Waiting is how many of its calls wait, at least 1). Its Since stays when
// its last wait ended at most agentwatch.Linger ago. SeenAt, EndedAt and TakenAt of w are
// not read.
//
// A watcher of the CLI waits in one call: agentwatch.ErrWatcherBusy while another says it
// waits, one not heard of for longer than agentwatch.Fresh is taken over.
// agentwatch.ErrWatchersFull when there are too many, and none is gone.
func (s *Store) PutWatcher(ctx context.Context, w agentwatch.Watcher, now time.Time) error {
	w, err := w.Clean()
	if err != nil {
		return err
	}
	projects, err := json.Marshal(append([]string{}, w.Projects...))
	if err != nil {
		return err
	}
	w.Waiting = max(w.Waiting, 1)
	return s.tx(ctx, func(tx *sql.Tx) error {
		all, err := watchers(ctx, tx)
		if err != nil {
			return err
		}
		since := now
		if i := slices.IndexFunc(all, func(o agentwatch.Watcher) bool { return o.ID == w.ID }); i >= 0 {
			old := all[i]
			waits := agentwatch.StateOf(old, now) == agentwatch.Watching
			switch {
			case old.Via != w.Via:
				return agentwatch.ErrBadWatcher
			case waits && w.Via == agentwatch.ViaCLI:
				return agentwatch.ErrWatcherBusy
			case waits || agentwatch.Lingers(old, now):
				since = old.Since
			}
		} else if err := roomForWatcher(ctx, tx, all, now); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO agent_watchers(id, by, lane, folder, projects, takes, read_only, via, since, waiting, seen_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET by = excluded.by, lane = excluded.lane, folder = excluded.folder, projects = excluded.projects,
				takes = excluded.takes, read_only = excluded.read_only, since = excluded.since, waiting = excluded.waiting, seen_at = excluded.seen_at`,
			w.ID, w.By, w.Lane, w.Folder, string(projects), w.Takes, w.ReadOnly, w.Via, formatTime(since), w.Waiting, formatTime(now))
		return err
	})
}

// roomForWatcher deletes the watchers of all longest gone until one more fits in
// agentwatch.MaxWatchers. One with a request that has not ended is kept.
func roomForWatcher(ctx context.Context, tx *sql.Tx, all []agentwatch.Watcher, now time.Time) error {
	over := len(all) - agentwatch.MaxWatchers + 1
	if over <= 0 {
		return nil
	}
	asked, err := watchersAsked(ctx, tx, now)
	if err != nil {
		return err
	}
	var gone []agentwatch.Watcher
	for _, w := range all {
		if agentwatch.StateOf(w, now) == agentwatch.Gone && !asked[w.ID] {
			gone = append(gone, w)
		}
	}
	if len(gone) < over {
		return agentwatch.ErrWatchersFull
	}
	slices.SortStableFunc(gone, func(a, b agentwatch.Watcher) int { return a.SeenAt.Compare(b.SeenAt) })
	for _, w := range gone[:over] {
		if _, err := tx.ExecContext(ctx, "DELETE FROM agent_watchers WHERE id = ?", w.ID); err != nil {
			return err
		}
	}
	return nil
}

// watchersAsked are the ids of the watchers with a request that has not ended.
func watchersAsked(ctx context.Context, tx *sql.Tx, now time.Time) (map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, "SELECT DISTINCT watcher FROM agent_requests WHERE "+openRequest, formatTime(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// BeatWatcher records that watcher id is there at now with waiting of its calls waiting:
// what it says every agentwatch.BeatEvery, and when a wait ends (0 for the last one, which
// is then when its last wait ended). takes is that of the calls that wait; it is not read
// when none does. readmodel.ErrNotFound when it is not recorded: put it again if it waits.
func (s *Store) BeatWatcher(ctx context.Context, id string, waiting int, takes bool, now time.Time) error {
	waiting = max(waiting, 0)
	at := formatTime(now)
	return s.tx(ctx, func(tx *sql.Tx) error {
		return changeOne(tx.ExecContext(ctx, `UPDATE agent_watchers SET seen_at = ?,
			ended_at = CASE WHEN waiting > 0 AND ? = 0 THEN ? ELSE ended_at END,
			takes = CASE WHEN ? = 0 THEN takes ELSE ? END,
			waiting = ? WHERE id = ?`, at, waiting, at, waiting, takes, waiting, id))
	})
}

// changeOne is readmodel.ErrNotFound when a statement changed no row.
func changeOne(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return readmodel.ErrNotFound
	}
	return nil
}

// EndWatcher forgets watcher id: its MCP server ends, or the agent that ran agent wait did.
// With a request that has not ended it stays, as one not heard of any more and without the
// end of a wait (agentwatch.StateOf), so that the user sees that it is gone.
func (s *Store) EndWatcher(ctx context.Context, id string, now time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		asked, err := watchersAsked(ctx, tx, now)
		if err != nil {
			return err
		}
		if !asked[id] {
			_, err := tx.ExecContext(ctx, "DELETE FROM agent_watchers WHERE id = ?", id)
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE agent_watchers SET waiting = 0, ended_at = '', seen_at = ? WHERE id = ?",
			formatTime(now.Add(-agentwatch.Fresh-time.Second)), id)
		return err
	})
}

// Watchers are the watchers recorded, those gone too (agentwatch.StateOf tells), the newest
// first.
func (s *Store) Watchers(ctx context.Context) ([]agentwatch.Watcher, error) {
	return watchers(ctx, s.db)
}

func watchers(ctx context.Context, q dbQuerier) ([]agentwatch.Watcher, error) {
	rows, err := q.QueryContext(ctx, `SELECT w.id, w.by, w.lane, w.folder, w.projects, w.takes, w.read_only, w.via, w.since, w.waiting, w.ended_at, w.seen_at,
		COALESCE((SELECT MAX(r.taken_at) FROM agent_requests r WHERE r.watcher = w.id), '')
		FROM agent_watchers w ORDER BY w.since DESC, w.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []agentwatch.Watcher
	for rows.Next() {
		var w agentwatch.Watcher
		var projects, since, ended, seen, taken string
		if err := rows.Scan(&w.ID, &w.By, &w.Lane, &w.Folder, &projects, &w.Takes, &w.ReadOnly, &w.Via, &since, &w.Waiting, &ended, &seen, &taken); err != nil {
			return nil, err
		}
		if err := termsafe.Unmarshal([]byte(projects), &w.Projects); err != nil {
			return nil, fmt.Errorf("store: a watcher's projects: %w", err)
		}
		w.Since, w.EndedAt, w.SeenAt, w.TakenAt = watchTime(since), watchTime(ended), watchTime(seen), watchTime(taken)
		out = append(out, w)
	}
	return out, rows.Err()
}

// watchTime is a time formatTime wrote (zero for "").
func watchTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

// AddAgentRequest makes request r to watcher r.Watcher at now, and returns it as recorded.
// Read of r are Watcher, Scope, TargetGID (not for the marked tasks: MarkedGIDs), TargetName,
// Question, Stale, ChatID and AskedBy, which must be desk.ByTUI.
//
// In one transaction: request replaces ("": none) is cancelled if it has not ended, and the
// new one is made only if its watcher is there and takes requests, and the limits
// (agentwatch.MaxOpen, one of a conversation) hold. When any of it fails nothing changes:
// agentwatch.ErrAnsweredBefore (replaces was answered), ErrWatcherGone, ErrNoTakes,
// ErrTooMany, ErrChatWaits.
//
// Then the requests ended and the watchers gone for long are deleted, best effort: it is
// tried again at the next one.
func (s *Store) AddAgentRequest(ctx context.Context, r agentwatch.Request, replaces string, now time.Time) (agentwatch.Request, error) {
	none := agentwatch.Request{}
	marked := "[]"
	if r.Scope == readmodel.AgentChatMarked {
		if len(r.MarkedGIDs) == 0 || len(r.MarkedGIDs) > agentchat.MaxMarked {
			return none, fmt.Errorf("store: a request about marked tasks needs 1 to %d of them", agentchat.MaxMarked)
		}
		r.MarkedGIDs = agentchat.MarkedGIDs(r.MarkedGIDs)
		b, err := json.Marshal(r.MarkedGIDs)
		if err != nil {
			return none, err
		}
		marked, r.TargetGID = string(b), agentchat.MarkedTarget(r.MarkedGIDs)
	} else {
		r.MarkedGIDs = nil
		if !agentChatScopes[r.Scope] {
			return none, fmt.Errorf("store: a request needs a scope")
		}
	}
	if r.AskedBy != desk.ByTUI {
		return none, agentwatch.ErrOnlyTUI
	}
	if r.TargetGID == "" || r.Question == "" || len(r.Question) > readmodel.MaxAgentChatQuestion {
		return none, fmt.Errorf("store: a request needs a target and a question that is not too large")
	}
	var made agentwatch.Request
	err := s.tx(ctx, func(tx *sql.Tx) error {
		at := formatTime(now)
		if _, err := tx.ExecContext(ctx, `UPDATE agent_requests SET state = 'expired', closed_at = expires_at
			WHERE state IN ('waiting','taken') AND expires_at <= ?`, at); err != nil {
			return err
		}
		if replaces != "" {
			old, err := agentRequest(ctx, tx, replaces)
			switch {
			case errors.Is(err, readmodel.ErrNotFound): // (a reset, or long ended)
			case err != nil:
				return err
			case old.State == agentwatch.Answered:
				return agentwatch.ErrAnsweredBefore
			case old.State.Open():
				if err := endRequest(ctx, tx, old, agentwatch.Cancelled, "", now); err != nil {
					return err
				}
			}
		}
		all, err := watchers(ctx, tx)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(all, func(w agentwatch.Watcher) bool { return w.ID == r.Watcher })
		if i < 0 || agentwatch.StateOf(all[i], now) == agentwatch.Gone {
			return agentwatch.ErrWatcherGone
		}
		if !all[i].Takes {
			return agentwatch.ErrNoTakes
		}
		var open, ofChat int
		if err := tx.QueryRowContext(ctx, `SELECT count(*), COALESCE(SUM(chat_id <> '' AND chat_id = ?), 0) FROM agent_requests
			WHERE `+openRequest, r.ChatID, at).Scan(&open, &ofChat); err != nil {
			return err
		}
		if ofChat > 0 {
			return agentwatch.ErrChatWaits
		}
		if open >= agentwatch.MaxOpen {
			return agentwatch.ErrTooMany
		}
		id := "req:" + randomID()
		if _, err := tx.ExecContext(ctx, `INSERT INTO agent_requests(id, watcher, watcher_by, watcher_lane, state, scope, target_gid, target_name,
				marked_gids, question, stale, chat_id, asked_by, asked_at, expires_at)
			VALUES (?, ?, ?, ?, 'waiting', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, r.Watcher, all[i].By, all[i].Lane, r.Scope, r.TargetGID, r.TargetName,
			marked, r.Question, r.Stale, r.ChatID, r.AskedBy, at, formatTime(now.Add(agentwatch.WaitingFor))); err != nil {
			return err
		}
		made, err = agentRequest(ctx, tx, id)
		return err
	})
	if err != nil {
		return none, err
	}
	_ = s.sweepAgentWatch(ctx, now)
	return made, nil
}

// sweepAgentWatch deletes the requests that ended agentwatch.KeepRequests ago, and the
// watchers not heard of for agentwatch.KeepWatchers but those with a request that has not
// ended.
func (s *Store) sweepAgentWatch(ctx context.Context, now time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM agent_requests WHERE state NOT IN ('waiting','taken') AND closed_at < ?",
			formatTime(now.Add(-agentwatch.KeepRequests))); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM agent_watchers WHERE seen_at < ? AND id NOT IN (SELECT watcher FROM agent_requests WHERE "+openRequest+")",
			formatTime(now.Add(-agentwatch.KeepWatchers)), formatTime(now))
		return err
	})
}

const agentRequestCols = `id, watcher, watcher_by, watcher_lane, state, scope, target_gid, target_name, marked_gids, question, stale,
	chat_id, turn_seq, asked_by, asked_at, expires_at, taken_at, closed_at, reason, seen_at`

func agentRequests(ctx context.Context, q dbQuerier, where string, args ...any) ([]agentwatch.Request, error) {
	rows, err := q.QueryContext(ctx, "SELECT "+agentRequestCols+" FROM agent_requests "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []agentwatch.Request
	for rows.Next() {
		var r agentwatch.Request
		var marked, asked, expires, taken, closed, seen string
		if err := rows.Scan(&r.ID, &r.Watcher, &r.WatcherBy, &r.WatcherLane, &r.State, &r.Scope, &r.TargetGID, &r.TargetName, &marked,
			&r.Question, &r.Stale, &r.ChatID, &r.TurnSeq, &r.AskedBy, &asked, &expires, &taken, &closed, &r.Reason, &seen); err != nil {
			return nil, err
		}
		if r.Scope == readmodel.AgentChatMarked {
			if err := termsafe.Unmarshal([]byte(marked), &r.MarkedGIDs); err != nil {
				return nil, fmt.Errorf("store: a request's marked tasks: %w", err)
			}
		}
		r.AskedAt, r.ExpiresAt, r.TakenAt, r.ClosedAt, r.SeenAt = watchTime(asked), watchTime(expires), watchTime(taken), watchTime(closed), watchTime(seen)
		out = append(out, r)
	}
	return out, rows.Err()
}

func agentRequest(ctx context.Context, q dbQuerier, id string) (agentwatch.Request, error) {
	rs, err := agentRequests(ctx, q, "WHERE id = ?", id)
	if err == nil && len(rs) == 0 {
		err = readmodel.ErrNotFound
	}
	if err != nil {
		return agentwatch.Request{}, err
	}
	return rs[0], nil
}

// AgentRequest is request id as recorded (agentwatch.RequestStateOf tells whether it
// expired); readmodel.ErrNotFound when there is none.
func (s *Store) AgentRequest(ctx context.Context, id string) (agentwatch.Request, error) {
	return agentRequest(ctx, s.db, id)
}

// AgentRequests are all the requests kept, as recorded, the newest first.
func (s *Store) AgentRequests(ctx context.Context) ([]agentwatch.Request, error) {
	return agentRequests(ctx, s.db, "ORDER BY asked_at DESC, rowid DESC")
}

// WaitingRequestsFor are the requests to watcher that wait to be taken at now, the oldest
// first.
func (s *Store) WaitingRequestsFor(ctx context.Context, watcher string, now time.Time) ([]agentwatch.Request, error) {
	return agentRequests(ctx, s.db, "WHERE watcher = ? AND state = 'waiting' AND expires_at > ? ORDER BY asked_at, rowid", watcher, formatTime(now))
}

// checkedRequest is request id when step may be done to it by watcher at now; its error is
// agentwatch.Check's (an *agentwatch.Refused, for one that is not there too).
func checkedRequest(ctx context.Context, q dbQuerier, id string, step agentwatch.Step, watcher string, now time.Time) (agentwatch.Request, error) {
	r, err := agentRequest(ctx, q, id)
	if errors.Is(err, readmodel.ErrNotFound) {
		return r, &agentwatch.Refused{Why: agentwatch.NotFound}
	} else if err != nil {
		return r, err
	}
	if err := agentwatch.Check(r, step, watcher, now); err != nil {
		return agentwatch.Request{}, err
	}
	return r, nil
}

// TakeAgentRequest gives request id to its watcher: of any calls at once, only one gets it.
// again gives it once more to the watcher that took it (it lost what it got), and changes
// nothing. An *agentwatch.Refused otherwise.
func (s *Store) TakeAgentRequest(ctx context.Context, id, watcher string, again bool, now time.Time) (agentwatch.Request, error) {
	if again {
		return checkedRequest(ctx, s.db, id, agentwatch.StepTakeAgain, watcher, now)
	}
	var out agentwatch.Request
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := checkedRequest(ctx, tx, id, agentwatch.StepTake, watcher, now); err != nil {
			return err
		}
		at := formatTime(now)
		err := changeOne(tx.ExecContext(ctx, `UPDATE agent_requests SET state = 'taken', taken_at = ?, expires_at = ?
			WHERE id = ? AND watcher = ? AND state = 'waiting' AND expires_at > ?`, at, formatTime(now.Add(agentwatch.TakenFor)), id, watcher, at))
		if err != nil {
			return err
		}
		out, err = agentRequest(ctx, tx, id)
		return err
	})
	if err != nil {
		return agentwatch.Request{}, err
	}
	return out, nil
}

// endRequest moves r, read in tx and not ended at now, to state.
func endRequest(ctx context.Context, tx *sql.Tx, r agentwatch.Request, state agentwatch.RequestState, reason string, now time.Time) error {
	at := formatTime(now)
	return changeOne(tx.ExecContext(ctx, `UPDATE agent_requests SET state = ?, reason = ?, closed_at = ?
		WHERE id = ? AND watcher = ? AND state = ? AND expires_at > ?`, state, reason, at, r.ID, r.Watcher, r.State, at))
}

// AnswerAgentRequest ends request id, taken by watcher, with answer: in one transaction it
// becomes a turn of the conversation it was asked in (as AddAgentChatTurn: a new one when
// that is gone or full) and the request answered; neither happens without the other. An
// *agentwatch.Refused when it may not be answered.
func (s *Store) AnswerAgentRequest(ctx context.Context, id, watcher, answer string, now time.Time) (readmodel.AgentChatAdded, error) {
	var added readmodel.AgentChatAdded
	err := s.tx(ctx, func(tx *sql.Tx) error {
		r, err := checkedRequest(ctx, tx, id, agentwatch.StepEnd, watcher, now)
		if err != nil {
			return err
		}
		added, err = addAgentChatTurnTx(ctx, tx, readmodel.AgentChatTurnIn{ChatID: r.ChatID, Scope: r.Scope, TargetGID: r.TargetGID,
			MarkedGIDs: r.MarkedGIDs, TargetName: r.TargetName, AnsweredBy: r.WatcherBy, By: r.AskedBy, Question: r.Question, Answer: answer,
			TookMS: now.Sub(r.AskedAt).Milliseconds()}, now)
		if err != nil {
			return err
		}
		if err := endRequest(ctx, tx, r, agentwatch.Answered, "", now); err != nil {
			return err
		}
		return changeOne(tx.ExecContext(ctx, "UPDATE agent_requests SET chat_id = ?, turn_seq = ? WHERE id = ?", added.ChatID, added.Seq, id))
	})
	if err != nil {
		return readmodel.AgentChatAdded{}, err
	}
	_ = s.sweepAgentChats(ctx, added.ChatID, now)
	return added, nil
}

// ReturnAgentRequest ends request id, taken by watcher, without an answer, for reason. An
// *agentwatch.Refused when it may not be given back.
func (s *Store) ReturnAgentRequest(ctx context.Context, id, watcher, reason string, now time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		r, err := checkedRequest(ctx, tx, id, agentwatch.StepEnd, watcher, now)
		if err != nil {
			return err
		}
		return endRequest(ctx, tx, r, agentwatch.Returned, reason, now)
	})
}

// RefuseAgentRequest ends request id, which its watcher could not take, as one given back
// for reason: its text cannot be made. An *agentwatch.Refused when it may not be taken now
// anyway.
func (s *Store) RefuseAgentRequest(ctx context.Context, id, watcher, reason string, now time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		r, err := checkedRequest(ctx, tx, id, agentwatch.StepTake, watcher, now)
		if err != nil {
			return err
		}
		return endRequest(ctx, tx, r, agentwatch.Returned, reason, now)
	})
}

// CancelAgentRequest ends request id for the user. An *agentwatch.Refused when it has ended
// already (agentwatch.Closed: answered or given back).
func (s *Store) CancelAgentRequest(ctx context.Context, id string, now time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		r, err := checkedRequest(ctx, tx, id, agentwatch.StepCancel, "", now)
		if err != nil {
			return err
		}
		return endRequest(ctx, tx, r, agentwatch.Cancelled, "", now)
	})
}

// SeeAgentRequest records that the user saw how request id ended; one that has not ended,
// was seen before or is not there is left as it is.
func (s *Store) SeeAgentRequest(ctx context.Context, id string, now time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		at := formatTime(now)
		_, err := tx.ExecContext(ctx, "UPDATE agent_requests SET seen_at = ? WHERE id = ? AND seen_at = '' AND NOT ("+openRequest+")", at, id, at)
		return err
	})
}

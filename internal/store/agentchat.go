package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/agentchat"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The conversations with the agent of [agent] (Issue #262, openspec/changes/archive/2026-12-15-agent-chat
// design.md 4 章). Only this file reads and writes agent_chats and agent_chat_turns.

// ErrAgentChatOther is a turn added to a conversation of another scope or target.
var ErrAgentChatOther = errors.New("store: the conversation has another scope or target")

// agentChatScopes are the scopes a conversation may have (the table's CHECK).
var agentChatScopes = map[string]bool{"task": true, "tree": true, "project": true}

// agentChatScope is the scope of conversation c as it is read: the CHECK of its column
// takes only agentChatScopes, so one about marked tasks is kept as 'task' with its
// marked_gids, and is never taken for a conversation about one task.
const agentChatScope = "(CASE WHEN c.marked_gids IN ('', '[]') THEN c.scope ELSE '" + readmodel.AgentChatMarked + "' END)"

// agentChatNextTouched is the touched of a conversation a turn was just added to: one
// more than any, so that the order of the last turns holds within a second (updated_at has
// whole seconds), in the write transaction that adds the turn.
const agentChatNextTouched = "(SELECT COALESCE(MAX(touched), 0) + 1 FROM agent_chats)"

// NewAgentChatID is a new conversation's id: "chat:" and 16 hex digits.
func NewAgentChatID() string { return "chat:" + randomID() }

// AddAgentChatTurn adds a turn whose answer came back (design.md 4 章), in one transaction
// begun with the write lock (BEGIN IMMEDIATE): it checks that conversation in.ChatID is
// still there, numbers the turn MAX(seq)+1 and checks the most turns. Two processes adding
// to one conversation at once get different numbers. When the conversation was deleted
// meanwhile, or got its last turn, the turn starts a new conversation (in.NewID, or a new
// id) instead, so that the answer waited for is kept; Moved says which. in.ChatID "" starts
// one.
//
// Then, in a transaction of its own, the conversations whose last turn is more than
// AgentChatDays old and those past the newest MaxAgentChats go, never the one the turn
// went to. That clean-up is best effort: it is tried again at the next turn.
func (s *Store) AddAgentChatTurn(ctx context.Context, in readmodel.AgentChatTurnIn, now time.Time) (readmodel.AgentChatAdded, error) {
	var added readmodel.AgentChatAdded
	err := s.tx(ctx, func(tx *sql.Tx) (err error) {
		added, err = addAgentChatTurnTx(ctx, tx, in, now)
		return err
	})
	if err != nil {
		return readmodel.AgentChatAdded{}, err
	}
	_ = s.sweepAgentChats(ctx, added.ChatID, now)
	return added, nil
}

// addAgentChatTurnTx is what AddAgentChatTurn does in its first transaction (a watching
// agent's answer is added in the one that ends its request, agentwatch.go).
//
// A conversation keeps the name of the command of [agent] that answered in it first: one a
// watching agent's answer (in.AnsweredBy) started has none until such a command answers.
func addAgentChatTurnTx(ctx context.Context, tx *sql.Tx, in readmodel.AgentChatTurnIn, now time.Time) (readmodel.AgentChatAdded, error) {
	if in.AnsweredBy != "" {
		in.Agent = ""
	}
	scopeKept, marked := in.Scope, "[]"
	if in.Scope == readmodel.AgentChatMarked {
		if len(in.MarkedGIDs) == 0 || len(in.MarkedGIDs) > agentchat.MaxMarked {
			return readmodel.AgentChatAdded{}, fmt.Errorf("store: a conversation about marked tasks needs 1 to %d of them", agentchat.MaxMarked)
		}
		b, err := json.Marshal(agentchat.MarkedGIDs(in.MarkedGIDs))
		if err != nil {
			return readmodel.AgentChatAdded{}, err
		}
		scopeKept, marked = "task", string(b)
		in.TargetGID = agentchat.MarkedTarget(in.MarkedGIDs)
	}
	if !agentChatScopes[scopeKept] || in.TargetGID == "" || in.By == "" {
		return readmodel.AgentChatAdded{}, fmt.Errorf("store: a turn needs a scope, a target and who asked")
	}
	if len(in.Question) > readmodel.MaxAgentChatQuestion || len(in.Answer) > readmodel.MaxAgentChatAnswer {
		return readmodel.AgentChatAdded{}, fmt.Errorf("store: the question or the answer is too large")
	}
	maxTurns := in.MaxTurns
	if maxTurns <= 0 {
		maxTurns = readmodel.MaxAgentChatTurns
	}
	at := formatTime(now)
	var added readmodel.AgentChatAdded
	id := in.ChatID
	if id != "" {
		var scope, target string
		err := tx.QueryRowContext(ctx, "SELECT "+agentChatScope+", c.target_gid FROM agent_chats c WHERE c.id = ?", id).Scan(&scope, &target)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			added.Moved, id = readmodel.AgentChatGone, ""
		case err != nil:
			return added, err
		case scope != in.Scope || target != in.TargetGID:
			return added, ErrAgentChatOther
		default:
			var last int
			if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq), 0) FROM agent_chat_turns WHERE chat_id = ?", id).Scan(&last); err != nil {
				return added, err
			}
			if last >= maxTurns {
				added.Moved, id = readmodel.AgentChatFull, ""
				break
			}
			added.Seq = last + 1
			name := in.TargetName
			if _, err := tx.ExecContext(ctx, `UPDATE agent_chats SET updated_at = ?, touched = `+agentChatNextTouched+`,
				target_name = CASE WHEN ? <> '' THEN ? ELSE target_name END,
				agent = CASE WHEN agent = '' THEN ? ELSE agent END WHERE id = ?`, at, name, name, in.Agent, id); err != nil {
				return added, err
			}
		}
	}
	if id == "" {
		id = in.NewID
		if id == "" {
			id = NewAgentChatID()
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO agent_chats(id, scope, target_gid, marked_gids, target_name, agent, created_by, created_at, updated_at, touched)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, `+agentChatNextTouched+`)`, id, scopeKept, in.TargetGID, marked, in.TargetName, in.Agent, in.By, at, at); err != nil {
			return added, err
		}
		added.Seq = 1
	}
	added.ChatID = id
	truncated := 0
	if in.Truncated {
		truncated = 1
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO agent_chat_turns(chat_id, seq, question, answer, truncated, asked_by, answered_by, asked_at, took_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, added.Seq, in.Question, in.Answer, truncated, in.By, in.AnsweredBy, at, max(in.TookMS, 0))
	return added, err
}

// sweepAgentChats deletes the conversations older than AgentChatDays and those past the
// newest MaxAgentChats, keeping conversation keep (the one just added to) whatever its age.
func (s *Store) sweepAgentChats(ctx context.Context, keep string, now time.Time) error {
	cutoff := formatTime(now.AddDate(0, 0, -readmodel.AgentChatDays))
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM agent_chats WHERE id <> ? AND updated_at < ?", keep, cutoff); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM agent_chats WHERE id <> ? AND id NOT IN (
			SELECT id FROM agent_chats WHERE id <> ? ORDER BY touched DESC LIMIT ?)`,
			keep, keep, readmodel.MaxAgentChats-1); err != nil {
			return err
		}
		// ON DELETE CASCADE does it with foreign keys on; this also when they are off
		_, err := tx.ExecContext(ctx, "DELETE FROM agent_chat_turns WHERE chat_id NOT IN (SELECT id FROM agent_chats)")
		return err
	})
}

const agentChatSummaryCols = `c.id, ` + agentChatScope + `, c.target_gid, c.marked_gids, c.target_name, c.agent, c.created_by, c.created_at, c.updated_at,
	(SELECT count(*) FROM agent_chat_turns t WHERE t.chat_id = c.id),
	COALESCE((SELECT t.question FROM agent_chat_turns t WHERE t.chat_id = c.id ORDER BY t.seq LIMIT 1), ''),
	COALESCE((SELECT t.question FROM agent_chat_turns t WHERE t.chat_id = c.id ORDER BY t.seq DESC LIMIT 1), '')`

func scanAgentChatSummary(sc interface{ Scan(...any) error }) (readmodel.AgentChatSummary, error) {
	var c readmodel.AgentChatSummary
	var marked string
	if err := sc.Scan(&c.ID, &c.Scope, &c.TargetGID, &marked, &c.TargetName, &c.Agent, &c.CreatedBy, &c.CreatedAt, &c.UpdatedAt,
		&c.Turns, &c.FirstQuestion, &c.LastQuestion); err != nil {
		return c, err
	}
	if c.Scope == readmodel.AgentChatMarked {
		if err := termsafe.Unmarshal([]byte(marked), &c.MarkedGIDs); err != nil {
			return c, fmt.Errorf("store: a conversation's marked tasks: %w", err)
		}
	}
	return c, nil
}

// AgentChat is conversation id with its turns, oldest first (readmodel.ErrNotFound when
// there is none).
func (s *Store) AgentChat(ctx context.Context, id string) (readmodel.AgentChat, error) {
	var out readmodel.AgentChat
	// one read-only transaction: the turns are those of the conversation read
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	err = func() error {
		c, err := scanAgentChatSummary(tx.QueryRowContext(ctx, "SELECT "+agentChatSummaryCols+" FROM agent_chats c WHERE c.id = ?", id))
		if errors.Is(err, sql.ErrNoRows) {
			return readmodel.ErrNotFound
		} else if err != nil {
			return err
		}
		out = readmodel.AgentChat{AgentChatSummary: c}
		rows, err := tx.QueryContext(ctx, `SELECT seq, question, answer, truncated, asked_by, answered_by, asked_at, took_ms, applied
			FROM agent_chat_turns WHERE chat_id = ? ORDER BY seq`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var t readmodel.AgentChatTurn
			if err := rows.Scan(&t.Seq, &t.Question, &t.Answer, &t.Truncated, &t.AskedBy, &t.AnsweredBy, &t.AskedAt, &t.TookMS, &t.Applied); err != nil {
				return err
			}
			out.TurnList = append(out.TurnList, t)
		}
		return rows.Err()
	}()
	if err != nil {
		return readmodel.AgentChat{}, err
	}
	return out, nil
}

// AgentChats is the conversations of f, the newest (by the last turn) first.
func (s *Store) AgentChats(ctx context.Context, f readmodel.AgentChatFilter) ([]readmodel.AgentChatSummary, error) {
	var where []string
	var args []any
	if len(f.Scopes) > 0 {
		where = append(where, agentChatScope+" IN ("+strings.TrimSuffix(strings.Repeat("?,", len(f.Scopes)), ",")+")")
		for _, sc := range f.Scopes {
			args = append(args, sc)
		}
	}
	if f.TargetGID != "" {
		where = append(where, "c.target_gid = ?")
		args = append(args, f.TargetGID)
	}
	q := "SELECT " + agentChatSummaryCols + " FROM agent_chats c"
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY c.touched DESC"
	if f.Limit > 0 {
		q += " LIMIT ?"
		args = append(args, f.Limit)
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []readmodel.AgentChatSummary
	for rows.Next() {
		c, err := scanAgentChatSummary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// LatestAgentChat is the id of the newest conversation of scope about target ("" for none).
func (s *Store) LatestAgentChat(ctx context.Context, scope, target string) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT c.id FROM agent_chats c WHERE `+agentChatScope+` = ? AND c.target_gid = ?
		ORDER BY c.touched DESC LIMIT 1`, scope, target).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// UpdateAgentChatApplied reads the applied of turn seq of conversation id, hands it to fn
// and writes what fn returns, in one transaction begun with the write lock (BEGIN
// IMMEDIATE, design.md 4 章): two processes reserving the same proposal at once see each
// other's reservation. Nothing is written when fn fails (its error is returned).
// readmodel.ErrNotFound when the turn is not there (the conversation was deleted).
func (s *Store) UpdateAgentChatApplied(ctx context.Context, id string, seq int,
	fn func([]readmodel.AgentChatApplied) ([]readmodel.AgentChatApplied, error)) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var raw string
		err := tx.QueryRowContext(ctx, "SELECT applied FROM agent_chat_turns WHERE chat_id = ? AND seq = ?", id, seq).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return readmodel.ErrNotFound
		} else if err != nil {
			return err
		}
		list, err := ParseAgentChatApplied(raw)
		if err != nil {
			return err
		}
		list, err = fn(list)
		if err != nil {
			return err
		}
		if list == nil {
			list = []readmodel.AgentChatApplied{}
		}
		b, err := json.Marshal(list)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE agent_chat_turns SET applied = ? WHERE chat_id = ? AND seq = ?", string(b), id, seq)
		return err
	})
}

// ParseAgentChatApplied reads a turn's applied ("" and "[]" are none).
func ParseAgentChatApplied(raw string) ([]readmodel.AgentChatApplied, error) {
	var list []readmodel.AgentChatApplied
	if strings.TrimSpace(raw) == "" {
		return list, nil
	}
	if err := termsafe.Unmarshal([]byte(raw), &list); err != nil {
		return nil, fmt.Errorf("store: a turn's applied: %w", err)
	}
	return list, nil
}

// DeleteAgentTalks deletes every conversation with its turns and every request to a watching
// agent, as a reset does (a logout). The watchers go on watching.
func (s *Store) DeleteAgentTalks(ctx context.Context) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		return emptyTablesOfTx(ctx, tx, func(e tableEntry) bool { return e.owner == ownerWatch })
	})
}

// DeleteAgentChat deletes conversation id and its turns (readmodel.ErrNotFound when there
// is none).
func (s *Store) DeleteAgentChat(ctx context.Context, id string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM agent_chat_turns WHERE chat_id = ?", id); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM agent_chats WHERE id = ?", id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return readmodel.ErrNotFound
		}
		return nil
	})
}

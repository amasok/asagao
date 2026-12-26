package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
)

// write_batch (Issue #294, openspec/changes/archive/2026-12-18-approval-edit-batch design-batch.md 2.1): up to
// 50 writes to Asana tasks in one call. Every write is checked first (with what
// --allow-write allows of its op's tool); when the writes wait for approval they are one
// approval, with the reason the agent gives; else they are written in order up to the
// first refused one.

// WriteBatchWrite is one write of write_batch (app.BatchWrite).
type WriteBatchWrite struct {
	Op    string         `json:"op" jsonschema:"create_task, update_task, move_task, set_parent or add_comment"`
	Ref   string         `json:"ref,omitempty" jsonschema:"create_task only: a name (a lower-case letter, then up to 15 lower-case letters, digits or _) later writes use as $<ref> for the task it creates"`
	Group string         `json:"group,omitempty" jsonschema:"optional: a name (1 to 64 letters, digits, - _ .) for writes that only make sense together (a milestone and its subtasks): taking one out of the approval takes the group out (within this batch)"`
	Args  map[string]any `json:"args" jsonschema:"a part of the op's tool's arguments (gids only, never names): create_task name, project, section, parent, notes, due_on, start_on, assignee, resource_subtype, custom_fields; update_task gid, completed, append_custom_fields, append_separator and create_task's but project, section, parent; move_task gid, project, section, insert_before, insert_after; set_parent gid, parent (\"\" takes it out), insert_before, insert_after; add_comment gid, text"`
}

// WriteBatchInput is write_batch's arguments.
type WriteBatchInput struct {
	Reason  string            `json:"reason,omitempty" jsonschema:"why you ask the user to approve these writes, shown with the approval (not an approval of a plan). Kept with an approval only: up to 500 characters and 20 lines, no control characters but newlines and tabs"`
	Writes  []WriteBatchWrite `json:"writes" jsonschema:"1 to 50 writes, written in this order"`
	DryRun  bool              `json:"dry_run,omitempty" jsonschema:"write nothing: check every write and return what each would change (and a confirm token when one is required)"`
	Confirm *string           `json:"confirm,omitempty" jsonschema:"the confirm token a dry_run of the same batch returned, when the server requires one (a batch with comments or custom fields)"`
}

// WriteBatchOutput is write_batch's answer.
type WriteBatchOutput struct {
	answerSent
	answerApproval
	DryRun     bool                   `json:"dry_run,omitempty"`
	Confirm    string                 `json:"confirm,omitempty"`
	Writes     []app.BatchWriteResult `json:"writes"`
	ReasonKept bool                   `json:"reason_kept"`
	// Error is why the batch stopped at a write, when the writes before it were written
	// (they do not wait for approval).
	Error string `json:"error,omitempty"`
	answerNote
}

const writeBatchDesc = "Make up to 50 writes to Asana tasks in one call (create_task, update_task, move_task, set_parent, add_comment). " +
	"All are checked first: one wrong, and nothing is written (the error says which, write n). " +
	"When writes wait for the user's approval, all of them are one approval (approval_id), shown to the user with reason; " +
	"the user may edit or take out writes, or add fields or entries, before approving: read the result with get_approval. " +
	"Each write's answer has n, the entries it queued (seqs) or folded_into (an earlier entry it joined). " +
	"Otherwise they are written in order up to the first refused: the answer says which were done, " +
	"and the gids created by ref; reason is not kept then. dry_run checks all and writes nothing. " +
	"reason says only why you ask the user to approve these writes: it is not an approval of a plan, nor of anything but these writes. " +
	"Allowing write_batch (--allow-write) lets it make each write only as far as that tool is allowed."

func (s *Server) addBatchTool(srv *mcp.Server) {
	addTool(s, srv, specOf("write_batch"), &mcp.Tool{Description: writeBatchDesc}, s.writeBatch)
}

func (s *Server) writeBatch(ctx context.Context, _ *mcp.CallToolRequest, in WriteBatchInput) (*mcp.CallToolResult, WriteBatchOutput, error) {
	bi := app.BatchInput{Reason: in.Reason, DryRun: in.DryRun, Confirm: in.Confirm, Allow: s.batchAllow}
	bi.Writes = make([]app.BatchWrite, len(in.Writes))
	for i, w := range in.Writes {
		bi.Writes[i] = app.BatchWrite{Op: w.Op, Ref: w.Ref, Args: w.Args, Group: w.Group}
	}
	res, err := s.usecases(ctx).Batch(s.Now, nil).Run(ctx, bi)
	err = s.opAsGiven(err)
	out := WriteBatchOutput{Writes: res.Writes, ReasonKept: res.ReasonKept, DryRun: res.DryRun, Confirm: res.Confirm}
	if out.Writes == nil {
		out.Writes = []app.BatchWriteResult{}
	}
	if err != nil {
		var be *app.BatchError
		if !errors.As(err, &be) || len(res.Writes) == 0 {
			return nil, WriteBatchOutput{}, err
		}
		// not waiting for approval: the writes before it were written (design-batch.md 3 章の 4)
		out.Error = safeText(be.Localize(s.Lang))
		for i := range out.Writes {
			if w := &out.Writes[i]; w.N == be.N && w.Error != "" {
				w.Error = safeText(i18n.Message(s.Lang, be.Err))
			}
		}
		out.Sent = s.pushBatch(ctx, res, &out)
		return &mcp.CallToolResult{IsError: true}, out, nil
	}
	if res.DryRun {
		return nil, out, nil
	}
	out.Sent = s.pushBatch(ctx, res, &out)
	return nil, out, nil
}

// pushBatch sends what a batch wrote that does not wait for approval (once, at the end),
// and says in out's note what the push said; whether it was sent.
func (s *Server) pushBatch(ctx context.Context, res app.BatchResult, out *WriteBatchOutput) bool {
	if s.awaitingPush(ctx) || len(res.Results) == 0 {
		return false
	}
	var gids []string
	for _, w := range res.Writes {
		if w.GID != "" && (w.Done == nil || *w.Done) {
			gids = append(gids, w.GID)
		}
	}
	w := s.pushTarget(ctx, app.PushTarget{TaskGIDs: gids})
	out.Note = addNote(out.Note, w.Note)
	return w.Sent
}

// opAsGiven is err with an op no batch takes in quotes where it names the write, with
// --tool-prefix: it may be a tool's name, which would be said as another than the one given.
func (s *Server) opAsGiven(err error) error {
	be, ok := err.(*app.BatchError)
	if !ok || s.ToolPrefix.String() == "" || slices.Contains(app.BatchOps, be.Op) {
		return err
	}
	c := *be
	c.Op = strconv.Quote(be.Op)
	return &c
}

// batchAllow is AllowWrite's, its refusal naming the tools allowed as the client calls them:
// the ops among them too, which are values elsewhere in what write_batch says (toolValues).
func (s *Server) batchAllow(c app.BatchCheck) error {
	err := s.AllowWrite.batchAllow(c)
	if e, ok := err.(*WriteNotAllowedError); ok {
		e.public = s.ToolPrefix.Public
	}
	return err
}

// batchAllow checks one write of a batch as a call of its op's tool would be checked
// (design-batch.md 2.1): the tool allowed at all, update_task's arguments and fields, and
// what a create_task sets. A nil a allows every write.
func (a *WriteAllow) batchAllow(c app.BatchCheck) error {
	if a == nil {
		return nil
	}
	if !a.AllowsTool(c.Op) {
		return &WriteNotAllowedError{Tool: c.Op, Allow: a}
	}
	switch c.Op {
	case app.BatchUpdateTask:
		var in UpdateTaskInput
		raw, err := json.Marshal(c.Args)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		if err := a.checkUpdateArgs(in); err != nil {
			return err
		}
		return a.fieldValuesAllowed(c.Fields, c.Appends)
	case app.BatchCreateTask:
		kind := app.CreateKind{}
		if c.Kind != nil {
			kind = *c.Kind
		}
		return a.createAllowed(kind, c.Fields)
	case app.BatchMoveTask, app.BatchSetParent, app.BatchAddComment: // allowed or not as a whole
		return nil
	}
	return &WriteNotAllowedError{Tool: c.Op, Allow: a} // a kind nobody said how to check
}

package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// A batch of an agent's writes (Issue #294, openspec/changes/archive/2026-12-18-approval-edit-batch
// design-batch.md 2・3 章): MCP's write_batch and `asagao batch run` give up to
// approval.MaxBatch writes to Asana tasks in one call. Every write is checked before any
// is written; then they are written in order by the use cases one write uses
// (Tasks.Create, Tasks.UpdateHere, Sections.MoveAt, TaskOps.SetParent, Comments.Add),
// with the same context. When the call's writes wait for approval, they are one approval,
// made being built and finished only once every write was queued (all of it, or none of
// it: one refused takes back what was queued); else they are written in order up to the
// first refused one.

// BatchStore is what a batch reads of the cache and of its approval. *store.Store
// satisfies it.
type BatchStore interface {
	BatchTask(ctx context.Context, gid string) (readmodel.BatchTask, error)
	BatchSection(ctx context.Context, gid string) (string, error)
	ApprovalSeqs(ctx context.Context, id string) (map[int]string, error)
	FinishBatch(ctx context.Context, id string, inputs [][]int, groups ...string) error
	AbandonApproval(ctx context.Context, id string) ([]readmodel.ApprovalOutside, error)
}

// The writes a batch takes (design-batch.md 2.3): all of them writes to Asana tasks.
const (
	BatchCreateTask = "create_task"
	BatchUpdateTask = "update_task"
	BatchMoveTask   = "move_task"
	BatchSetParent  = "set_parent"
	BatchAddComment = "add_comment"
)

// BatchOps are the writes a batch takes, in the order the documents list them.
var BatchOps = []string{BatchCreateTask, BatchUpdateTask, BatchMoveTask, BatchSetParent, BatchAddComment}

// MaxBatchBytes bounds a batch's writes and reason, as JSON.
const MaxBatchBytes = 1 << 20

// BatchWrite is one write of a batch: the tool it is (Op), the name a task it creates is
// referred to by in the writes after it ($<Ref>, create_task only) and its arguments
// (those of the tool of the same name, design-batch.md 2.3).
type BatchWrite struct {
	Op   string         `json:"op"`
	Ref  string         `json:"ref,omitempty"`
	Args map[string]any `json:"args"`
	// Group names the writes that only make sense together (approval.ValidGroup, within
	// the batch only): a person who takes one of their entries out of the approval takes
	// all of them out ("" for none).
	Group string `json:"group,omitempty"`
}

// BatchCheck is one write of a batch once it is read, for the entry point to check it is
// allowed (MCP's --allow-write) before anything is written: its number (from 1), tool,
// arguments as given, and for a create its type, and the custom fields it sets (Fields)
// and appends to (Appends, Issue #337: allowed apart from those it sets), resolved.
type BatchCheck struct {
	N       int
	Op      string
	Args    map[string]any
	Kind    *CreateKind
	Fields  []FieldValue
	Appends []FieldValue
}

// BatchInput is a batch: its writes, the reason the agent gives for them (kept with their
// approval when they wait for one), whether it is a dry run (nothing written), the
// confirm token of its dry run (when [write] require_confirm asks for one: a batch with
// comments or custom fields) and the entry point's check of each write (nil: all allowed).
type BatchInput struct {
	Writes  []BatchWrite
	Reason  string
	DryRun  bool
	Confirm *string
	Allow   func(BatchCheck) error
}

// BatchWriteResult is what became of one write of a batch: its number, tool and ref, the
// task it wrote (the gid a create made; "$ref" in a dry run), the entries of the approval
// it queued (Seqs, [] when none, or the entry it folded into: FoldedInto), whether it was
// written (Done, only when the writes do not wait for approval) or why not (Error), and in
// a dry run the fields it changes.
type BatchWriteResult struct {
	N          int      `json:"n"`
	Op         string   `json:"op"`
	Ref        string   `json:"ref,omitempty"`
	Group      string   `json:"group,omitempty"`
	GID        string   `json:"gid,omitempty"`
	Seqs       []int    `json:"seqs"`
	FoldedInto int      `json:"folded_into,omitempty"`
	Done       *bool    `json:"done,omitempty"`
	Error      string   `json:"error,omitempty"`
	Fields     []string `json:"fields,omitempty"`
}

// BatchResult is what a batch did: each write's result, the approval its writes wait for
// (ApprovalID, "" when they do not), whether its reason was kept (with the approval),
// whether it was a dry run and its confirm token (when one is required), and what was left
// that cannot be approved (Outside: what is not the batch's but would go with it, when a
// batch refused could not be taken back by itself).
type BatchResult struct {
	Writes     []BatchWriteResult
	ApprovalID string
	ReasonKept bool
	DryRun     bool
	Confirm    string
	Outside    []readmodel.ApprovalOutside
	// Results are the writes' own results (to push what was written, when not awaiting).
	Results []WriteResult
}

// Batch writes the batches of the agents' writes.
type Batch struct {
	Store     BatchStore
	Tasks     *Tasks
	Relations *Relations
	Comments  *Comments
	Sections  *Sections
	TaskOps   *TaskOps
	// Key revokes the ID of an approval taken back (nil: none).
	Key   ApprovalSigner
	Clock Clock
	// Required reads [write] require_confirm (nil: never).
	Required func() (bool, error)
}

// Batch is the batch use case (names: see Tasks.Names). The writes are not guarded by
// require_confirm one by one: the batch asks for its own token instead (design-batch.md
// 2.1).
//
// A dry run's copy (ForDryRun) asks the settings too: the batch's dry run says its token.
func (u *UseCases) Batch(clock Clock, names NameFinder) *Batch {
	required := u.ports.RequireConfirm
	if u.confirm == confirmAlways {
		required = u.confirmRequired()
	}
	w := u.withConfirm(confirmNever)
	return &Batch{Store: u.ports.Batches, Tasks: w.Tasks(clock, names), Relations: w.Relations(clock),
		Comments: w.Comments(clock), Sections: w.Sections(clock), TaskOps: w.TaskOps(clock),
		Key: u.ports.ApprovalKey, Clock: clock, Required: required}
}

var (
	tBatchEmpty      = i18n.New("writes に書き込みを 1 件以上渡してください", "writes needs at least one write")
	tBatchTooMany    = i18n.New("まとめられるのは %d 件までです (%d 件)", "a batch takes up to %d writes (%d given)")
	tBatchTooLarge   = i18n.New("まとめが大きすぎます (%d バイトまで)", "the batch is too large (up to %d bytes)")
	tBatchNoStore    = i18n.New("まとめを書けません (キャッシュがありません)", "cannot write a batch (no cache)")
	tBatchOp         = i18n.New("op %q は使えません (%s)", "op %q is not one a batch takes (%s)")
	tBatchArgOwn     = i18n.New("args に %s は書けません (まとめ全体の dry_run・confirm を使ってください)", "args cannot have %s (use the batch's own dry_run and confirm)")
	tBatchArgs       = i18n.New("args を読めません: %v", "cannot read args: %v")
	tBatchRefOnly    = i18n.New("ref は create_task だけに付けられます", "only create_task takes a ref")
	tBatchRefBad     = i18n.New("ref %q は使えません (英小文字で始まる、英小文字・数字・_ の 16 文字まで)", "ref %q is not valid (a lower-case letter, then up to 15 lower-case letters, digits or _)")
	tBatchGroupBad   = i18n.New("group は 1〜64 文字の英数字と - _ . で書いてください", "group is 1 to 64 letters, digits, - _ or .")
	tBatchRefTwice   = i18n.New("ref %q はもう使われています", "ref %q is used already")
	tBatchRefUnknown = i18n.New("%s: $%s は前の件で定めた ref ではありません", "%s: $%s is not a ref an earlier write made")
	tBatchRefHere    = i18n.New("%s には $ref を書けません", "%s cannot be a $ref")
	tBatchNeed       = i18n.New("%s を渡してください", "%s is required")
	tBatchGIDBad     = i18n.New("%s: %q は Asana の gid ではありません (名前では探しません)", "%s: %q is not an Asana gid (names are not looked up)")
	tBatchNotAsana   = i18n.New("%s: まとめは Asana のタスクだけに書けます (%s)", "%s: a batch writes to Asana tasks only (%s)")
	tBatchNotCached  = i18n.New("%s: %s はキャッシュにありません", "%s: %s is not in the cache")
	tBatchWorkspace  = i18n.New("%s: まとめは 1 つのワークスペースに書きます (%s と %s)", "%s: a batch writes to one workspace (%s and %s)")
	tBatchBoth       = i18n.New("parent と project・section は一緒に使えません", "parent cannot be used with project or section")
	tBatchSectionAt  = i18n.New("section %s は project %s のセクションではありません", "section %s is not a section of project %s")
	tBatchSectionNo  = i18n.New("section は project と一緒に渡してください", "section needs project")
	tBatchAssignee   = i18n.New("assignee は me か人の gid で渡してください", "assignee is me or a person's gid")
	tBatchNothing    = i18n.New("変えるものがありません", "nothing to change")
	tBatchSelf       = i18n.New("タスクを自分の親にはできません", "a task cannot be its own parent")
	tBatchRefFields  = i18n.New("custom_fields・append_custom_fields は使えません。このまとめで作るタスクには create_task の custom_fields で渡してください", "custom_fields and append_custom_fields cannot be used on a task this batch creates: give the values in its create_task's custom_fields")
	tBatchFieldMixed = i18n.New("「%s」への追記と置き換えは、同じまとめで一緒に使えません (前の件と合いません)", "\"%s\" cannot be both appended to and set in one batch (an earlier write did the other)")
	tBatchFieldMoved = i18n.New("カスタムフィールド「%s」が、確かめたあとに変わりました。もう一度渡してください", "custom field \"%s\" changed after it was checked; give the batch again")
	tBatchConfirm    = i18n.New("確認札が違います。まとめを dry_run で出し直してください", "the confirm token does not match; dry_run the batch again")

	tBatchAt        = i18n.New("%d 件目 (%s): %v", "write %d (%s): %v")
	tBatchAbandoned = i18n.New("%d 件目 (%s) で断られました。何も積んでいません: %v", "write %d (%s) was refused; nothing was queued: %v")
	tBatchLeft      = i18n.New("%d 件目 (%s) で断られました。積んだものは承認できない状態で残しました。TUI で捨ててください: %v",
		"write %d (%s) was refused; what was queued is left, never to be approved: discard it in the TUI: %v")
	tBatchStuck = i18n.New("%d 件目 (%s) で断られ、積んだものを取り下げられませんでした。承認はできず、しばらくすると自動で取り下げます: %v",
		"write %d (%s) was refused and what was queued could not be taken back; it can never be approved and is taken back by itself after a while: %v")
	tBatchPartly = i18n.New("%d 件目 (%s) で断られました。それより前の件は書きました: %v", "write %d (%s) was refused; the writes before it were written: %v")
)

// ErrBatchConfirm: a batch's confirm token that is not the one its dry run gives now.
var ErrBatchConfirm = i18n.Errorf(tBatchConfirm)

// How a batch refused at a write ended.
const (
	batchChecked   = iota // refused before anything was written
	batchAbandoned        // what was queued was taken back
	batchLeft             // what was queued is left, never to be approved (building = 2)
	batchPartly           // the writes before it were written (not waiting for approval)
	batchStuck            // taking it back failed: left being built, taken back once stale
)

// BatchError is a batch refused at its write N (Op): why (Err), and what became of what
// it had written.
type BatchError struct {
	N   int
	Op  string
	Err error
	end int
}

func (e *BatchError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *BatchError) Localize(l i18n.Lang) string {
	t := tBatchAt
	switch e.end {
	case batchAbandoned:
		t = tBatchAbandoned
	case batchLeft:
		t = tBatchLeft
	case batchPartly:
		t = tBatchPartly
	case batchStuck:
		t = tBatchStuck
	}
	return t.F(l, e.N, e.Op, i18n.Message(l, e.Err))
}

func (e *BatchError) Unwrap() error { return e.Err }

// The arguments of each write (design-batch.md 2.3); a key not here is refused.
type batchCreateArgs struct {
	Name            string         `json:"name"`
	Project         string         `json:"project"`
	Section         string         `json:"section"`
	Parent          string         `json:"parent"`
	Notes           string         `json:"notes"`
	DueOn           string         `json:"due_on"`
	StartOn         string         `json:"start_on"`
	Assignee        string         `json:"assignee"`
	ResourceSubtype string         `json:"resource_subtype"`
	CustomFields    map[string]any `json:"custom_fields"`
}

type batchUpdateArgs struct {
	GID             string         `json:"gid"`
	Name            *string        `json:"name"`
	Notes           *string        `json:"notes"`
	DueOn           *string        `json:"due_on"`
	StartOn         *string        `json:"start_on"`
	Completed       *bool          `json:"completed"`
	Assignee        *string        `json:"assignee"`
	ResourceSubtype *string        `json:"resource_subtype"`
	CustomFields    map[string]any `json:"custom_fields"`

	AppendCustomFields map[string]string `json:"append_custom_fields"`
	AppendSeparator    *string           `json:"append_separator"`
}

type batchMoveArgs struct {
	GID          string `json:"gid"`
	Project      string `json:"project"`
	Section      string `json:"section"`
	InsertBefore string `json:"insert_before"`
	InsertAfter  string `json:"insert_after"`
}

type batchParentArgs struct {
	GID          string  `json:"gid"`
	Parent       *string `json:"parent"`
	InsertBefore string  `json:"insert_before"`
	InsertAfter  string  `json:"insert_after"`
}

type batchCommentArgs struct {
	GID  string `json:"gid"`
	Text string `json:"text"`
}

// batchStep is one write as checked: what is written (dates made absolute), with its
// $refs still to replace by the gids the writes before it made.
type batchStep struct {
	n      int
	w      BatchWrite
	target string // the task it writes ("$ref" for one the batch creates)
	fields []string

	create  *CreateTaskInput
	update  *UpdateTaskInput
	cf      []batchField
	move    *batchMoveArgs
	parent  *batchParentArgs
	comment *batchCommentArgs
}

// batchField is a custom field an update sets (value, as given) or appends to (add, after
// sep), by the gid the check resolved: the write looks it up by that gid, never by the
// name again, as names may move to another field in between (Issue #337, agent-info
// design.md 2.3).
type batchField struct {
	gid, name string
	value     any
	add, sep  string
}

// vfield is what the checks know of a custom field of a task the writes before write: it
// is set, or appended to and is then value.
type vfield struct {
	appended bool
	value    string
}

// vtask is what the checks know of a task, as the writes before would leave it.
type vtask struct {
	ws, subtype, parent, due, start string
	// renamed, renoted: a write of the batch gives it a name, a description
	renamed, renoted bool
}

// batchCheck reads and checks a batch's writes before any is written.
type batchCheck struct {
	b      *Batch
	ctx    context.Context
	ws     string
	refs   map[string]int // ref → the write that made it
	tasks  map[string]*vtask
	fields map[[2]string]vfield // task and field gids → what the writes before do to it
	steps  []batchStep
	needOK bool // it has comments or custom fields (a confirm token, when required)
}

// Run runs batch in (design-batch.md 3 章).
func (b *Batch) Run(ctx context.Context, in BatchInput) (BatchResult, error) {
	var res BatchResult
	if b.Store == nil {
		return res, i18n.Errorf(tBatchNoStore)
	}
	reason, steps, needOK, err := b.check(ctx, in)
	if err != nil {
		return res, err
	}
	token := ""
	if needOK {
		if err := requireConfirm(b.Required); err != nil {
			if token, err = b.token(ctx, in, reason, steps); err != nil {
				return res, err
			}
		}
	}
	if in.DryRun {
		res.DryRun, res.Confirm = true, token
		for _, s := range steps {
			res.Writes = append(res.Writes, BatchWriteResult{N: s.n, Op: s.w.Op, Ref: s.w.Ref, Group: s.w.Group, GID: s.target, Seqs: []int{}, Fields: s.fields})
		}
		return res, nil
	}
	if token != "" && (in.Confirm == nil || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(*in.Confirm)), []byte(token)) != 1) {
		return res, ErrBatchConfirm
	}
	d, queue := approval.QueueFrom(ctx)
	if queue {
		d.Building, d.Rationale = true, reason
		ctx = approval.WithDecision(ctx, d)
		res.ApprovalID, res.ReasonKept = d.ID, reason != ""
	}
	made := map[string]string{} // ref → gid
	inputs := make([][]int, 0, len(steps))
	left := 0 // the entries of the approval after the last write
	for i, s := range steps {
		var before map[int]string
		if queue {
			if before, err = b.Store.ApprovalSeqs(ctx, d.ID); err != nil {
				return res, b.refused(ctx, &res, steps, i, d, queue, err)
			}
		}
		r, g, err := b.write(ctx, s, made, token != "")
		if err != nil {
			return res, b.refused(ctx, &res, steps, i, d, queue, err)
		}
		res.Results = append(res.Results, r)
		if s.w.Ref != "" {
			made[s.w.Ref] = g
		}
		wr := BatchWriteResult{N: s.n, Op: s.w.Op, Ref: s.w.Ref, Group: s.w.Group, GID: g, Seqs: []int{}}
		if queue {
			after, err := b.Store.ApprovalSeqs(ctx, d.ID)
			if err != nil {
				return res, b.refused(ctx, &res, steps, i, d, queue, err)
			}
			left = len(after)
			wr.Seqs, wr.FoldedInto = newSeqs(before, after)
			seqs := wr.Seqs
			if wr.FoldedInto != 0 {
				seqs = []int{wr.FoldedInto}
			}
			inputs = append(inputs, seqs)
		} else {
			done := true
			wr.Done = &done
		}
		res.Writes = append(res.Writes, wr)
	}
	if queue {
		// (in its own time: a cancelled call would leave it being built)
		groups := make([]string, len(steps))
		for i, s := range steps {
			groups[i] = s.w.Group
		}
		if err := b.Store.FinishBatch(context.WithoutCancel(ctx), d.ID, inputs, groups...); err != nil {
			if errors.Is(err, approval.ErrBatchLeft) { // left for the user to discard
				res.Writes = nil
				return res, err
			}
			if b.Key != nil {
				_ = b.Key.Revoke(d.ID)
			}
			res.ApprovalID, res.ReasonKept = "", false
			return res, err
		}
		if left == 0 { // nothing to approve: every value was there already, or was set back
			res.ApprovalID, res.ReasonKept = "", false
		}
	}
	return res, nil
}

// refused ends a batch refused at write s (err): what its approval queued is taken back
// (in its own time: the call's may be cancelled), or, not waiting for approval, the result
// says what was written and what was not.
func (b *Batch) refused(ctx context.Context, res *BatchResult, steps []batchStep, i int, d approval.Decision, queue bool, err error) error {
	s := steps[i]
	be := &BatchError{N: s.n, Op: s.w.Op, Err: err}
	if !queue {
		be.end = batchPartly
		res.Writes = append(res.Writes, BatchWriteResult{N: s.n, Op: s.w.Op, Ref: s.w.Ref, Seqs: []int{}, Done: new(bool),
			Error: i18n.Message(i18n.Default(), err)})
		for _, later := range steps[i+1:] {
			res.Writes = append(res.Writes, BatchWriteResult{N: later.n, Op: later.w.Op, Ref: later.w.Ref, Seqs: []int{}, Done: new(bool)})
		}
		return be
	}
	be.end = batchAbandoned
	outside, aerr := b.Store.AbandonApproval(context.WithoutCancel(ctx), d.ID)
	switch {
	case aerr != nil: // left being built: never approved, taken back once stale
		be.end = batchStuck
		be.Err = errors.Join(err, aerr)
	case len(outside) > 0:
		be.end = batchLeft
		res.Outside = outside
	default:
		if b.Key != nil {
			_ = b.Key.Revoke(d.ID)
		}
		res.ApprovalID, res.ReasonKept = "", false
	}
	res.Writes = nil
	return be
}

// newSeqs are the entries after has that before had not (in order), or, when there is
// none, the entry the write folded into (the first whose payload changed).
func newSeqs(before, after map[int]string) ([]int, int) {
	var added []int
	for seq := range after {
		if _, ok := before[seq]; !ok {
			added = append(added, seq)
		}
	}
	if len(added) > 0 {
		slices.Sort(added)
		return added, 0
	}
	for _, seq := range slices.Sorted(maps.Keys(after)) {
		if before[seq] != after[seq] {
			return []int{}, seq
		}
	}
	return []int{}, 0
}

// write writes step s, its $refs replaced by the gids made (confirmed: comments go with a
// token of their own, as a token was required and given for the batch).
func (b *Batch) write(ctx context.Context, s batchStep, made map[string]string, confirmed bool) (WriteResult, string, error) {
	real := func(v string) string {
		if ref, ok := strings.CutPrefix(v, "$"); ok {
			return made[ref]
		}
		return v
	}
	switch {
	case s.create != nil:
		in := *s.create
		in.Parent = real(in.Parent)
		r, err := b.Tasks.Create(ctx, in)
		return r, r.GID(), err
	case s.update != nil:
		g := real(s.target)
		var r WriteResult
		changes, err := b.Tasks.ResolveUpdateFor(ctx, g, *s.update)
		if err != nil {
			return r, g, err
		}
		fields, err := b.checkedFields(ctx, g, s.cf)
		if err != nil {
			return r, g, err
		}
		if changes.Count() > 0 {
			if r, err = b.Tasks.UpdateHere(ctx, g, changes); err != nil {
				return r, g, err
			}
		}
		if len(fields) > 0 {
			if err := b.Relations.Apply(ctx, g, RelationEdit{}, fields); err != nil {
				return r, g, err
			}
			if changes.Count() == 0 {
				r = wroteTo(g, g)
			}
		}
		return r, g, nil
	case s.move != nil:
		g := real(s.move.GID)
		r, err := b.Sections.MoveAt(ctx, g, s.move.Project, s.move.Section,
			model.Position{Before: real(s.move.InsertBefore), After: real(s.move.InsertAfter)})
		return r, g, err
	case s.parent != nil:
		g := real(s.parent.GID)
		r, err := b.TaskOps.SetParent(ctx, g, real(*s.parent.Parent),
			model.Position{Before: real(s.parent.InsertBefore), After: real(s.parent.InsertAfter)})
		return r, g, err
	case s.comment != nil:
		g := real(s.comment.GID)
		op := CommentOp{Op: CommentOpAdd, GID: g, MD: s.comment.Text}
		if confirmed {
			p, err := b.Comments.Plan(ctx, op)
			if err != nil {
				return WriteResult{}, g, err
			}
			if p.Confirm != "" {
				r, err := b.Comments.Write(ctx, op, &p.Confirm)
				return r, g, err
			}
		}
		r, err := b.Comments.Add(ctx, g, s.comment.Text)
		return r, g, err
	}
	return WriteResult{}, "", i18n.Errorf(tBatchOp, s.w.Op, strings.Join(BatchOps, ", "))
}

// checkedFields resolves the fields a write of task taskGID sets and appends to, by the
// gids its check found. The lookup also takes a name (and a field may be named as
// another's gid), so one that finds another field is refused: only the field checked, and
// allowed, is written.
func (b *Batch) checkedFields(ctx context.Context, taskGID string, in []batchField) ([]FieldValue, error) {
	out := make([]FieldValue, 0, len(in))
	for _, f := range in {
		var got []FieldValue
		var err error
		if f.add != "" {
			got, err = b.Relations.ResolveAppends(ctx, taskGID, f.sep, map[string]string{f.gid: f.add})
		} else {
			got, err = b.Relations.ResolveFields(ctx, taskGID, map[string]any{f.gid: f.value})
		}
		if err != nil {
			return nil, err
		}
		if len(got) != 1 || got[0].Field.GID != f.gid {
			return nil, i18n.Errorf(tBatchFieldMoved, f.name)
		}
		out = append(out, got[0])
	}
	return out, nil
}

// token is the confirm token of batch in (its writes as given, its reason) as the cache
// is now: what each comment on a cached task would be confirmed with (it changes once a
// comment is written with it, so a token adds a batch's comments once).
func (b *Batch) token(ctx context.Context, in BatchInput, reason string, steps []batchStep) (string, error) {
	var plans []string
	for _, s := range steps {
		if s.comment == nil || strings.HasPrefix(s.comment.GID, "$") {
			continue
		}
		p, err := b.Comments.Plan(ctx, CommentOp{Op: CommentOpAdd, GID: s.comment.GID, MD: s.comment.Text})
		if err != nil {
			return "", &BatchError{N: s.n, Op: s.w.Op, Err: err}
		}
		plans = append(plans, p.Confirm)
	}
	raw, err := json.Marshal([]any{"asagao-batch-v1", in.Writes, reason, plans})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])[:confirmLen], nil
}

// check reads and checks every write of in, writing nothing (design-batch.md 3 章の 1).
func (b *Batch) check(ctx context.Context, in BatchInput) (string, []batchStep, bool, error) {
	if len(in.Writes) == 0 {
		return "", nil, false, i18n.Errorf(tBatchEmpty)
	}
	if len(in.Writes) > approval.MaxBatch {
		return "", nil, false, i18n.Errorf(tBatchTooMany, approval.MaxBatch, len(in.Writes))
	}
	raw, err := json.Marshal(in.Writes)
	if err != nil {
		return "", nil, false, i18n.Errorf(tBatchArgs, err)
	}
	if len(raw)+len(in.Reason) > MaxBatchBytes {
		return "", nil, false, i18n.Errorf(tBatchTooLarge, MaxBatchBytes)
	}
	reason, err := approval.CheckRationale(in.Reason)
	if err != nil {
		return "", nil, false, err
	}
	c := &batchCheck{b: b, ctx: ctx, refs: map[string]int{}, tasks: map[string]*vtask{}, fields: map[[2]string]vfield{}}
	for i, w := range in.Writes {
		s, err := c.step(i+1, w)
		if err == nil && in.Allow != nil {
			err = in.Allow(s.allow)
		}
		if err != nil {
			return "", nil, false, &BatchError{N: i + 1, Op: w.Op, Err: err}
		}
		c.steps = append(c.steps, s.batchStep)
	}
	return reason, c.steps, c.needOK, nil
}

// checkedStep is a step and what the entry point's check is given of it.
type checkedStep struct {
	batchStep
	allow BatchCheck
}

// step reads and checks write n.
func (c *batchCheck) step(n int, w BatchWrite) (checkedStep, error) {
	s := checkedStep{batchStep: batchStep{n: n, w: w}, allow: BatchCheck{N: n, Op: w.Op, Args: w.Args}}
	if !slices.Contains(BatchOps, w.Op) {
		return s, i18n.Errorf(tBatchOp, w.Op, strings.Join(BatchOps, ", "))
	}
	for _, k := range []string{"dry_run", "confirm", "local_only"} {
		if _, ok := w.Args[k]; ok {
			return s, i18n.Errorf(tBatchArgOwn, k)
		}
	}
	if w.Group != "" && !approval.ValidGroup(w.Group) {
		return s, i18n.Errorf(tBatchGroupBad)
	}
	if w.Ref != "" {
		if w.Op != BatchCreateTask {
			return s, i18n.Errorf(tBatchRefOnly)
		}
		if !approval.ValidRef(w.Ref) {
			return s, i18n.Errorf(tBatchRefBad, w.Ref)
		}
		if _, ok := c.refs[w.Ref]; ok {
			return s, i18n.Errorf(tBatchRefTwice, w.Ref)
		}
	}
	for k := range w.Args {
		if k != "gid" {
			s.fields = append(s.fields, k)
		}
	}
	slices.Sort(s.fields)
	var err error
	switch w.Op {
	case BatchCreateTask:
		err = c.create(&s)
	case BatchUpdateTask:
		err = c.update(&s)
	case BatchMoveTask:
		err = c.move(&s)
	case BatchSetParent:
		err = c.setParent(&s)
	case BatchAddComment:
		err = c.comment(&s)
	}
	if err == nil && w.Ref != "" {
		c.refs[w.Ref] = n
	}
	return s, err
}

// decode reads args into v, refusing any key v does not have.
func decode(args map[string]any, v any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return i18n.Errorf(tBatchArgs, err)
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return i18n.Errorf(tBatchArgs, err)
	}
	return nil
}

// asanaGID reports whether g may be an Asana gid (or a local: gid of a task not sent
// yet): one word, without spaces, marks nor control characters. What it names is then
// looked up in the cache by that gid only, never by name.
func asanaGID(g string) bool {
	if g == "" || len(g) > 64 || g == "local:" {
		return false
	}
	for _, r := range g {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == ':' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// task checks that v (the argument arg) names a task: one the batch made before ($ref,
// when refOK) or one in the cache, of the batch's one workspace; it returns what is known
// of it.
func (c *batchCheck) task(arg, v string, refOK bool) (*vtask, error) {
	if ref, ok := strings.CutPrefix(v, "$"); ok {
		if !refOK {
			return nil, i18n.Errorf(tBatchRefHere, arg)
		}
		if _, ok := c.refs[ref]; !ok {
			return nil, i18n.Errorf(tBatchRefUnknown, arg, ref)
		}
		return c.tasks[v], nil
	}
	if err := c.asana(arg, v); err != nil {
		return nil, err
	}
	if t, ok := c.tasks[v]; ok {
		return t, nil
	}
	bt, err := c.b.Store.BatchTask(c.ctx, v)
	if errors.Is(err, readmodel.ErrNotFound) {
		return nil, i18n.Errorf(tBatchNotCached, arg, v)
	}
	if err != nil {
		return nil, err
	}
	t := &vtask{ws: bt.WorkspaceGID, subtype: bt.Subtype, parent: bt.ParentGID, due: bt.DueOn, start: bt.StartOn}
	if err := c.workspace(arg, t.ws); err != nil {
		return nil, err
	}
	c.tasks[v] = t
	return t, nil
}

// asana refuses v (the argument arg) when it is not an Asana gid: a local-only (desk:)
// task, GitHub's, or a name.
func (c *batchCheck) asana(arg, v string) error {
	if LocalOnly(v) || OnGitHub(v) {
		return i18n.Errorf(tBatchNotAsana, arg, v)
	}
	if !asanaGID(v) {
		return i18n.Errorf(tBatchGIDBad, arg, v)
	}
	return nil
}

// workspace checks that ws is the batch's one workspace (the first known is it).
func (c *batchCheck) workspace(arg, ws string) error {
	switch {
	case ws == "":
		return nil
	case c.ws == "":
		c.ws = ws
	case c.ws != ws:
		return i18n.Errorf(tBatchWorkspace, arg, c.ws, ws)
	}
	return nil
}

// project checks that v (the argument arg) is a cached project of the batch's workspace.
func (c *batchCheck) project(arg, v string) error {
	if err := c.asana(arg, v); err != nil {
		return err
	}
	ws, err := c.b.Tasks.Store.ProjectWorkspace(c.ctx, v)
	if err != nil {
		return err
	}
	if ws == "" {
		return i18n.Errorf(tBatchNotCached, arg, v)
	}
	return c.workspace(arg, ws)
}

// section checks that v is a cached section of project.
func (c *batchCheck) section(v, project string) error {
	if err := c.asana("section", v); err != nil {
		return err
	}
	p, err := c.b.Store.BatchSection(c.ctx, v)
	if errors.Is(err, readmodel.ErrNotFound) {
		return i18n.Errorf(tBatchNotCached, "section", v)
	}
	if err != nil {
		return err
	}
	if p != project {
		return i18n.Errorf(tBatchSectionAt, v, project)
	}
	return nil
}

// date reads a date argument (internal/dates: absolute or relative) as an absolute one.
func (c *batchCheck) date(arg, v string) (string, error) {
	if v == "" {
		return "", nil
	}
	d, err := ParseDue(v, c.b.Tasks.Clock())
	if err != nil {
		return "", &FieldError{Field: arg, Err: err}
	}
	return d, nil
}

// assignee checks an assignee: me, or a person's gid in the cache ("" for none).
func (c *batchCheck) assignee(v string) error {
	if v == "" {
		return nil
	}
	if v != "me" && !asanaGID(v) || strings.HasPrefix(v, "local:") {
		return i18n.Errorf(tBatchAssignee)
	}
	g, err := c.b.Tasks.resolveUser(c.ctx, v)
	if err != nil {
		return &FieldError{Field: "assignee", Err: err}
	}
	if v != "me" && g != v { // (found by name, not by its gid)
		return i18n.Errorf(tBatchAssignee)
	}
	return nil
}

func (c *batchCheck) create(s *checkedStep) error {
	var a batchCreateArgs
	if err := decode(s.w.Args, &a); err != nil {
		return err
	}
	a.Name = strings.TrimSpace(a.Name)
	if a.Name == "" {
		return i18n.Errorf(tBatchNeed, "name")
	}
	if err := checkCreateLens(a.Name, a.Notes); err != nil {
		return err
	}
	t := &vtask{}
	nt := task.NewTask{Name: a.Name}
	switch {
	case a.Parent != "":
		if a.Project != "" || a.Section != "" {
			return i18n.Errorf(tBatchBoth)
		}
		p, err := c.task("parent", a.Parent, true)
		if err != nil {
			return err
		}
		t.ws, t.parent = p.ws, a.Parent
		nt.ParentGID = a.Parent
	case a.Project != "":
		if err := c.project("project", a.Project); err != nil {
			return err
		}
		if a.Section != "" {
			if err := c.section(a.Section, a.Project); err != nil {
				return err
			}
		}
		t.ws, nt.ProjectGID = c.ws, a.Project
	case a.Section != "":
		return i18n.Errorf(tBatchSectionNo)
	default:
		ws, err := c.b.Tasks.Store.DefaultWorkspace(c.ctx)
		if err != nil {
			return err
		}
		if err := c.workspace("workspace", ws); err != nil {
			return err
		}
		t.ws = ws
	}
	var err error
	if t.due, err = c.date("due_on", a.DueOn); err != nil {
		return err
	}
	if t.start, err = c.date("start_on", a.StartOn); err != nil {
		return err
	}
	if err := task.CheckDates(t.start, t.due, false); err != nil {
		return &FieldError{Field: "start_on", Err: err}
	}
	if err := c.assignee(a.Assignee); err != nil {
		return err
	}
	in := CreateTaskInput{Name: a.Name, Parent: a.Parent, Project: a.Project, Section: a.Section, Notes: a.Notes,
		Due: t.due, Start: t.start, Assignee: a.Assignee, Subtype: a.ResourceSubtype, Fields: a.CustomFields}
	nt.StartOn = t.start
	if strings.HasPrefix(nt.ParentGID, "$") { // (its fields are not of a project)
		nt.ParentGID = "local:"
	}
	kind := CreateKind{}
	check := in
	check.Parent = nt.ParentGID
	check.Allow = func(k CreateKind, f []FieldValue) error {
		kind, s.allow.Fields = k, f
		return nil
	}
	if err := c.b.Tasks.createKindAndFields(c.ctx, check, &nt, c.b.Tasks.Clock()); err != nil {
		return err
	}
	s.allow.Kind = &kind
	t.subtype = nt.Subtype
	if t.subtype == "" {
		t.subtype = "default_task"
	}
	if len(a.CustomFields) > 0 {
		c.needOK = true
	}
	s.create = &in
	s.target = "$" + s.w.Ref
	if s.w.Ref == "" {
		s.target = ""
	} else {
		c.tasks["$"+s.w.Ref] = t
	}
	return nil
}

func (c *batchCheck) update(s *checkedStep) error {
	var a batchUpdateArgs
	if err := decode(s.w.Args, &a); err != nil {
		return err
	}
	if a.GID == "" {
		return i18n.Errorf(tBatchNeed, "gid")
	}
	t, err := c.task("gid", a.GID, true)
	if err != nil {
		return err
	}
	if a.Name != nil && strings.TrimSpace(*a.Name) == "" { // (the lengths: ResolveUpdate, below)
		return i18n.Errorf(tBatchNeed, "name")
	}
	// What a write before changes is no longer what the cache has: a long value that comes
	// back to it would be refused once the writes before are made.
	if a.Name != nil {
		if t.renamed {
			if err := task.CheckNameLen(*a.Name); err != nil {
				return err
			}
		}
		t.renamed = true
	}
	if a.Notes != nil {
		if t.renoted {
			if err := task.CheckNotesLen(*a.Notes); err != nil {
				return err
			}
		}
		t.renoted = true
	}
	for _, d := range []struct {
		arg string
		v   *string
	}{{"due_on", a.DueOn}, {"start_on", a.StartOn}} {
		if d.v != nil {
			abs, err := c.date(d.arg, *d.v)
			if err != nil {
				return err
			}
			*d.v = abs
		}
	}
	if a.Assignee != nil {
		if err := c.assignee(*a.Assignee); err != nil {
			return err
		}
	}
	in := UpdateTaskInput{Name: a.Name, Notes: a.Notes, Due: a.DueOn, Start: a.StartOn, Assignee: a.Assignee,
		Subtype: a.ResourceSubtype, Completed: a.Completed}
	ref := strings.HasPrefix(a.GID, "$")
	var changes TaskUpdate
	if ref {
		changes, err = c.b.Tasks.ResolveUpdate(c.ctx, in)
	} else {
		changes, err = c.b.Tasks.ResolveUpdateFor(c.ctx, a.GID, in)
	}
	if err != nil {
		return err
	}
	cf, err := c.updateFields(s, a, ref)
	if err != nil {
		return err
	}
	if changes.Count() == 0 && len(cf) == 0 {
		return i18n.Errorf(tBatchNothing)
	}
	// the dates and the type, as the writes before leave the task
	after := map[string]any{}
	subtype, start, due := t.subtype, t.start, t.due
	if changes.Subtype != nil {
		after["resource_subtype"], subtype = *changes.Subtype, *changes.Subtype
	}
	if changes.Start != nil {
		after["start_on"], start = *changes.Start, *changes.Start
	}
	if changes.Due != nil {
		due = *changes.Due
	}
	if err := task.CheckMilestoneStart(t.subtype, t.start, after); err != nil {
		return &FieldError{Field: "start_on", Err: err}
	}
	if changes.Due != nil || changes.Start != nil {
		if err := task.CheckDates(start, due, changes.Due != nil && due == ""); err != nil {
			return &FieldError{Field: "start_on", Err: err}
		}
	}
	t.subtype, t.start, t.due = subtype, start, due
	s.update, s.cf, s.target = &in, cf, a.GID
	return nil
}

// updateFields reads and checks the custom fields an update sets and appends to (Issue
// #337, agent-info design.md 2): as update_task alone does, and against the writes before
// it. A field one of them appended to cannot be set (the text would be lost) nor the other
// way round; one appended to twice is checked with the first text added. Fields are told
// apart by their gid. ref: the task is one the batch creates, whose values go in its
// create_task.
func (c *batchCheck) updateFields(s *checkedStep, a batchUpdateArgs, ref bool) ([]batchField, error) {
	sep, err := AppendSeparatorArg(a.AppendSeparator, len(a.AppendCustomFields))
	if err != nil {
		return nil, err
	}
	if len(a.CustomFields)+len(a.AppendCustomFields) == 0 {
		return nil, nil
	}
	if ref {
		return nil, i18n.Errorf(tBatchRefFields)
	}
	sets, err := c.b.Relations.ResolveFields(c.ctx, a.GID, a.CustomFields)
	if err != nil {
		return nil, err
	}
	adds, err := c.b.Relations.ResolveAppends(c.ctx, a.GID, sep, a.AppendCustomFields)
	if err != nil {
		return nil, err
	}
	s.allow.Fields, s.allow.Appends = sets, adds
	c.needOK = true
	all := slices.Concat(sets, adds)
	if err := CheckFieldsOnce(all); err != nil {
		return nil, err
	}
	for i, f := range all {
		was, ok := c.fields[[2]string{a.GID, f.Field.GID}]
		if ok && was.appended != (f.Append != "") {
			return nil, i18n.Errorf(tBatchFieldMixed, f.Field.Name)
		}
		if ok && was.appended {
			all[i].Field.Value, all[i].Field.Display = was.value, was.value
		}
	}
	if len(adds) > 0 { // what the texts make is not too long, before anything is written
		if _, err := c.b.Relations.PlanFields(c.ctx, a.GID, all); err != nil {
			return nil, err
		}
	}
	names := slices.Sorted(maps.Keys(a.CustomFields)) // (the order sets are in)
	out := make([]batchField, 0, len(all))
	for i, f := range all {
		bf := batchField{gid: f.Field.GID, name: f.Field.Name, add: f.Append, sep: f.Separator}
		v := vfield{appended: f.Append != ""}
		if v.appended {
			cur, _ := f.Field.Value.(string)
			v.value, _ = outbox.AppendTextSep(cur, f.Append, f.Separator)
		} else {
			bf.value = a.CustomFields[names[i]]
		}
		c.fields[[2]string{a.GID, bf.gid}] = v
		out = append(out, bf)
	}
	return out, nil
}

func (c *batchCheck) move(s *checkedStep) error {
	var a batchMoveArgs
	if err := decode(s.w.Args, &a); err != nil {
		return err
	}
	if a.GID == "" {
		return i18n.Errorf(tBatchNeed, "gid")
	}
	if a.Project == "" {
		return i18n.Errorf(tBatchNeed, "project")
	}
	if _, err := c.task("gid", a.GID, true); err != nil {
		return err
	}
	if err := c.project("project", a.Project); err != nil {
		return err
	}
	if a.Section != "" {
		if err := c.section(a.Section, a.Project); err != nil {
			return err
		}
	}
	for _, p := range []struct{ arg, v string }{{"insert_before", a.InsertBefore}, {"insert_after", a.InsertAfter}} {
		if p.v != "" {
			if _, err := c.task(p.arg, p.v, true); err != nil {
				return err
			}
		}
	}
	s.move, s.target = &a, a.GID
	return nil
}

func (c *batchCheck) setParent(s *checkedStep) error {
	var a batchParentArgs
	if err := decode(s.w.Args, &a); err != nil {
		return err
	}
	if a.GID == "" {
		return i18n.Errorf(tBatchNeed, "gid")
	}
	if a.Parent == nil {
		return i18n.Errorf(tBatchNeed, "parent")
	}
	t, err := c.task("gid", a.GID, true)
	if err != nil {
		return err
	}
	if *a.Parent != "" {
		if *a.Parent == a.GID {
			return i18n.Errorf(tBatchSelf)
		}
		if _, err := c.task("parent", *a.Parent, true); err != nil {
			return err
		}
	}
	for _, p := range []struct{ arg, v string }{{"insert_before", a.InsertBefore}, {"insert_after", a.InsertAfter}} {
		if p.v != "" {
			if _, err := c.task(p.arg, p.v, true); err != nil {
				return err
			}
		}
	}
	if t != nil {
		t.parent = *a.Parent
	}
	s.parent, s.target = &a, a.GID
	return nil
}

func (c *batchCheck) comment(s *checkedStep) error {
	var a batchCommentArgs
	if err := decode(s.w.Args, &a); err != nil {
		return err
	}
	if a.GID == "" {
		return i18n.Errorf(tBatchNeed, "gid")
	}
	if strings.TrimSpace(a.Text) == "" {
		return i18n.Errorf(tBatchNeed, "text")
	}
	// (with the footer it ends with, as Comments.Add counts it: nothing is written before)
	line, err := c.b.Comments.agentFooter()
	if err != nil {
		return err
	}
	if err := checkFootedLen(a.Text, line); err != nil {
		return err
	}
	if _, err := c.task("gid", a.GID, true); err != nil {
		return err
	}
	c.needOK = true
	s.comment, s.target = &a, a.GID
	return nil
}

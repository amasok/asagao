package app

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The kinds of a batch's writes (Issue #387, openspec outbox-core design-task.md 3 章):
// each has its arguments, its check, which makes its batchOp, and what the batch does with
// it. A kind is added by its constant and place in BatchOps (batch.go) and its check in
// batchOps.

// batchOp is one write of a batch as checked: what is written (dates made absolute), with
// its $refs still to replace by the gids the writes before it made. Only its check makes
// one.
type batchOp interface {
	// target is the task it writes, as a dry run shows it: a gid, "$ref" for one the batch
	// creates, "" for one it creates without a ref.
	target() string
	// needsConfirm reports whether a batch with it needs a confirm token, when [write]
	// require_confirm is on.
	needsConfirm() bool
	// confirmPart is what the batch's token takes of the cache as it is now for it ("" for
	// nothing: the token has its arguments as given in any case).
	confirmPart(ctx context.Context, b *Batch) (string, error)
	// write writes it by the use case one write uses, and returns the gid of the task it
	// wrote (confirmed: a token was required and given for the batch).
	write(ctx context.Context, b *Batch, r refs, confirmed bool) (WriteResult, string, error)
}

// batchOps are the checks of the kinds of BatchOps: each reads and checks s's arguments,
// writing nothing, and gives s.allow what the entry point's check needs to know of it.
var batchOps = map[string]func(c *batchCheck, s *checkedStep) (batchOp, error){
	BatchCreateTask: checkCreate,
	BatchUpdateTask: checkUpdate,
	BatchMoveTask:   checkMove,
	BatchSetParent:  checkSetParent,
	BatchAddComment: checkComment,
}

// refs are the tasks a batch made: ref → gid.
type refs map[string]string

// gid is v (the argument arg) with a $ref replaced by the gid of the task made. One not
// made is an error (the check refuses it before): it is never written as no task.
func (r refs) gid(arg, v string) (string, error) {
	ref, ok := strings.CutPrefix(v, "$")
	if !ok {
		return v, nil
	}
	g := r[ref]
	if g == "" {
		return "", i18n.Errorf(tBatchRefUnknown, arg, ref)
	}
	return g, nil
}

// at is the position before and after give.
func (r refs) at(before, after string) (model.Position, error) {
	var p model.Position
	var err error
	if p.Before, err = r.gid("insert_before", before); err != nil {
		return p, err
	}
	p.After, err = r.gid("insert_after", after)
	return p, err
}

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

// batchCreate creates a task, referred to as $ref by the writes after it ("" for none).
type batchCreate struct {
	in  CreateTaskInput
	ref string
}

func (o batchCreate) target() string {
	if o.ref == "" {
		return ""
	}
	return "$" + o.ref
}

func (o batchCreate) needsConfirm() bool { return len(o.in.Fields) > 0 }

func (o batchCreate) confirmPart(context.Context, *Batch) (string, error) { return "", nil }

func (o batchCreate) write(ctx context.Context, b *Batch, r refs, _ bool) (WriteResult, string, error) {
	in := o.in
	var err error
	if in.Parent, err = r.gid("parent", in.Parent); err != nil {
		return WriteResult{}, "", err
	}
	res, err := b.Tasks.Create(ctx, in)
	return res, res.GID(), err
}

func checkCreate(c *batchCheck, s *checkedStep) (batchOp, error) {
	var a batchCreateArgs
	if err := decode(s.w.Args, &a); err != nil {
		return nil, err
	}
	a.Name = strings.TrimSpace(a.Name)
	if a.Name == "" {
		return nil, i18n.Errorf(tBatchNeed, "name")
	}
	if err := checkCreateLens(a.Name, a.Notes); err != nil {
		return nil, err
	}
	t := &vtask{}
	nt := task.NewTask{Name: a.Name}
	switch {
	case a.Parent != "":
		if a.Project != "" || a.Section != "" {
			return nil, i18n.Errorf(tBatchBoth)
		}
		p, err := c.task("parent", a.Parent, true)
		if err != nil {
			return nil, err
		}
		t.ws, t.parent = p.ws, a.Parent
		nt.ParentGID = a.Parent
	case a.Project != "":
		if err := c.project("project", a.Project); err != nil {
			return nil, err
		}
		if a.Section != "" {
			if err := c.section(a.Section, a.Project); err != nil {
				return nil, err
			}
		}
		t.ws, nt.ProjectGID = c.ws, a.Project
	case a.Section != "":
		return nil, i18n.Errorf(tBatchSectionNo)
	default:
		ws, err := c.b.Tasks.Store.DefaultWorkspace(c.ctx)
		if err != nil {
			return nil, err
		}
		if err := c.workspace("workspace", ws); err != nil {
			return nil, err
		}
		t.ws = ws
	}
	var err error
	if t.due, err = c.date("due_on", a.DueOn); err != nil {
		return nil, err
	}
	if t.start, err = c.date("start_on", a.StartOn); err != nil {
		return nil, err
	}
	if err := task.CheckDates(t.start, t.due, false); err != nil {
		return nil, &FieldError{Field: "start_on", Err: err}
	}
	if err := c.assignee(a.Assignee); err != nil {
		return nil, err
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
		return nil, err
	}
	s.allow.Kind = &kind
	t.subtype = nt.Subtype
	if t.subtype == "" {
		t.subtype = "default_task"
	}
	op := batchCreate{in: in, ref: s.w.Ref}
	if op.ref != "" {
		c.tasks[op.target()] = t
	}
	return op, nil
}

// batchUpdate changes task gid's fields (in) and custom fields (cf; changes: from what and
// to what, as the check found them).
type batchUpdate struct {
	gid     string
	in      UpdateTaskInput
	cf      []batchField
	changes []FieldChange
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

func (o batchUpdate) target() string { return o.gid }

func (o batchUpdate) needsConfirm() bool { return len(o.cf) > 0 }

// confirmPart is its custom fields' changes from the values they have now: the batch's token
// is no longer good once one of them has another value, as update_task's alone. Unlike that
// one's, it takes those unchanged and those with an unsent change too.
func (o batchUpdate) confirmPart(context.Context, *Batch) (string, error) {
	if len(o.changes) == 0 {
		return "", nil
	}
	return confirmToken(o.gid, "", o.changes), nil
}

// shownChanges are its custom fields' changes as a dry run gives them: the values as an
// approval of them would show them, and cut as a list of approvals cuts them.
func (o batchUpdate) shownChanges() []readmodel.ApprovalChangeField {
	var out []readmodel.ApprovalChangeField
	for _, c := range o.changes {
		before := any(approvalFieldText(c.Type, c.before, c.Before, nil))
		var add []string
		for _, f := range o.cf {
			if f.gid == c.FieldGID && f.add != "" {
				add = []string{f.add}
			}
		}
		out = append(out, listField(orGID(c.FieldName, c.FieldGID), &before, approvalFieldText(c.Type, c.after, c.After, nil), add))
	}
	return out
}

func (o batchUpdate) write(ctx context.Context, b *Batch, r refs, _ bool) (WriteResult, string, error) {
	var res WriteResult
	g, err := r.gid("gid", o.gid)
	if err != nil {
		return res, "", err
	}
	changes, err := b.Tasks.ResolveUpdateFor(ctx, g, o.in)
	if err != nil {
		return res, g, err
	}
	fields, err := b.checkedFields(ctx, g, o.cf)
	if err != nil {
		return res, g, err
	}
	if changes.Count() > 0 || len(fields) > 0 { // all of the write, or none of it
		res, err = b.Tasks.Edit(ctx, b.Relations, g, TaskEdit{Update: changes, Fields: fields})
	}
	return res, g, err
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

func checkUpdate(c *batchCheck, s *checkedStep) (batchOp, error) {
	var a batchUpdateArgs
	if err := decode(s.w.Args, &a); err != nil {
		return nil, err
	}
	if a.GID == "" {
		return nil, i18n.Errorf(tBatchNeed, "gid")
	}
	t, err := c.task("gid", a.GID, true)
	if err != nil {
		return nil, err
	}
	if a.Name != nil && strings.TrimSpace(*a.Name) == "" { // (the lengths: ResolveUpdate, below)
		return nil, i18n.Errorf(tBatchNeed, "name")
	}
	// What a write before changes is no longer what the cache has: a long value that comes
	// back to it would be refused once the writes before are made.
	if a.Name != nil {
		if t.renamed {
			if err := task.CheckNameLen(*a.Name); err != nil {
				return nil, err
			}
		}
		t.renamed = true
	}
	if a.Notes != nil {
		if t.renoted {
			if err := task.CheckNotesLen(*a.Notes); err != nil {
				return nil, err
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
				return nil, err
			}
			*d.v = abs
		}
	}
	if a.Assignee != nil {
		if err := c.assignee(*a.Assignee); err != nil {
			return nil, err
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
		return nil, err
	}
	cf, fieldChanges, err := c.updateFields(s, a, ref)
	if err != nil {
		return nil, err
	}
	if changes.Count() == 0 && len(cf) == 0 {
		return nil, i18n.Errorf(tBatchNothing)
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
		return nil, &FieldError{Field: "start_on", Err: err}
	}
	if changes.Due != nil || changes.Start != nil {
		if err := task.CheckDates(start, due, changes.Due != nil && due == ""); err != nil {
			return nil, &FieldError{Field: "start_on", Err: err}
		}
	}
	t.subtype, t.start, t.due = subtype, start, due
	return batchUpdate{gid: a.GID, in: in, cf: cf, changes: fieldChanges}, nil
}

// updateFields reads and checks the custom fields an update sets and appends to (Issue
// #337, agent-info design.md 2): as update_task alone does, and against the writes before
// it. A field one of them appended to cannot be set (the text would be lost) nor the other
// way round; one written twice is checked and shown from what the first leaves. Fields are
// told apart by their gid. ref: the task is one the batch creates, whose values go in its
// create_task.
func (c *batchCheck) updateFields(s *checkedStep, a batchUpdateArgs, ref bool) ([]batchField, []FieldChange, error) {
	sep, err := AppendSeparatorArg(a.AppendSeparator, len(a.AppendCustomFields))
	if err != nil {
		return nil, nil, err
	}
	if len(a.CustomFields)+len(a.AppendCustomFields) == 0 {
		return nil, nil, nil
	}
	if ref {
		return nil, nil, i18n.Errorf(tBatchRefFields)
	}
	sets, err := c.b.Relations.ResolveFields(c.ctx, a.GID, a.CustomFields)
	if err != nil {
		return nil, nil, err
	}
	adds, err := c.b.Relations.ResolveAppends(c.ctx, a.GID, sep, a.AppendCustomFields)
	if err != nil {
		return nil, nil, err
	}
	s.allow.Fields, s.allow.Appends = sets, adds
	all := slices.Concat(sets, adds)
	if err := CheckFieldsOnce(all); err != nil {
		return nil, nil, err
	}
	for i, f := range all {
		was, ok := c.fields[[2]string{a.GID, f.Field.GID}]
		if ok && was.appended != (f.Append != "") {
			return nil, nil, i18n.Errorf(tBatchFieldMixed, f.Field.Name)
		}
		if ok {
			all[i].Field.Value, all[i].Field.Display = was.value, was.display
		}
	}
	// (what the texts make is not too long, before anything is written)
	plan, err := c.b.Relations.PlanFields(c.ctx, a.GID, all)
	if err != nil {
		return nil, nil, err
	}
	for _, ch := range plan.Changes {
		c.fields[[2]string{a.GID, ch.FieldGID}] = vfield{appended: ch.Op == FieldOpAppend, value: ch.after, display: ch.After}
	}
	names := slices.Sorted(maps.Keys(a.CustomFields)) // (the order sets are in)
	out := make([]batchField, 0, len(all))
	for i, f := range all {
		bf := batchField{gid: f.Field.GID, name: f.Field.Name, add: f.Append, sep: f.Separator}
		if f.Append == "" {
			bf.value = a.CustomFields[names[i]]
		}
		out = append(out, bf)
	}
	return out, plan.Changes, nil
}

// batchMove moves a task to a place of a project.
type batchMove struct{ a batchMoveArgs }

func (o batchMove) target() string { return o.a.GID }

func (o batchMove) needsConfirm() bool { return false }

func (o batchMove) confirmPart(context.Context, *Batch) (string, error) { return "", nil }

func (o batchMove) write(ctx context.Context, b *Batch, r refs, _ bool) (WriteResult, string, error) {
	g, err := r.gid("gid", o.a.GID)
	if err != nil {
		return WriteResult{}, "", err
	}
	at, err := r.at(o.a.InsertBefore, o.a.InsertAfter)
	if err != nil {
		return WriteResult{}, g, err
	}
	res, err := b.Sections.MoveAt(ctx, g, o.a.Project, o.a.Section, at)
	return res, g, err
}

func checkMove(c *batchCheck, s *checkedStep) (batchOp, error) {
	var a batchMoveArgs
	if err := decode(s.w.Args, &a); err != nil {
		return nil, err
	}
	if a.GID == "" {
		return nil, i18n.Errorf(tBatchNeed, "gid")
	}
	if a.Project == "" {
		return nil, i18n.Errorf(tBatchNeed, "project")
	}
	if _, err := c.task("gid", a.GID, true); err != nil {
		return nil, err
	}
	if err := c.project("project", a.Project); err != nil {
		return nil, err
	}
	if a.Section != "" {
		if err := c.section(a.Section, a.Project); err != nil {
			return nil, err
		}
	}
	if err := c.position(a.InsertBefore, a.InsertAfter); err != nil {
		return nil, err
	}
	return batchMove{a}, nil
}

// position checks the tasks a write puts its task before or after ("" for none).
func (c *batchCheck) position(before, after string) error {
	for _, p := range []struct{ arg, v string }{{"insert_before", before}, {"insert_after", after}} {
		if p.v != "" {
			if _, err := c.task(p.arg, p.v, true); err != nil {
				return err
			}
		}
	}
	return nil
}

// batchSetParent makes task gid a subtask of parent ("" for none), at a place of its
// subtasks.
type batchSetParent struct{ gid, parent, before, after string }

func (o batchSetParent) target() string { return o.gid }

func (o batchSetParent) needsConfirm() bool { return false }

func (o batchSetParent) confirmPart(context.Context, *Batch) (string, error) { return "", nil }

func (o batchSetParent) write(ctx context.Context, b *Batch, r refs, _ bool) (WriteResult, string, error) {
	g, err := r.gid("gid", o.gid)
	if err != nil {
		return WriteResult{}, "", err
	}
	parent, err := r.gid("parent", o.parent) // (one not made is not "no parent")
	if err != nil {
		return WriteResult{}, g, err
	}
	at, err := r.at(o.before, o.after)
	if err != nil {
		return WriteResult{}, g, err
	}
	res, err := b.TaskOps.SetParent(ctx, g, parent, at)
	return res, g, err
}

func checkSetParent(c *batchCheck, s *checkedStep) (batchOp, error) {
	var a batchParentArgs
	if err := decode(s.w.Args, &a); err != nil {
		return nil, err
	}
	if a.GID == "" {
		return nil, i18n.Errorf(tBatchNeed, "gid")
	}
	if a.Parent == nil {
		return nil, i18n.Errorf(tBatchNeed, "parent")
	}
	t, err := c.task("gid", a.GID, true)
	if err != nil {
		return nil, err
	}
	if *a.Parent != "" {
		if *a.Parent == a.GID {
			return nil, i18n.Errorf(tBatchSelf)
		}
		if _, err := c.task("parent", *a.Parent, true); err != nil {
			return nil, err
		}
	}
	if err := c.position(a.InsertBefore, a.InsertAfter); err != nil {
		return nil, err
	}
	if t != nil {
		t.parent = *a.Parent
	}
	return batchSetParent{gid: a.GID, parent: *a.Parent, before: a.InsertBefore, after: a.InsertAfter}, nil
}

// batchComment adds a comment to a task.
type batchComment struct{ a batchCommentArgs }

func (o batchComment) target() string { return o.a.GID }

func (o batchComment) needsConfirm() bool { return true }

// add is the comment on task g.
func (o batchComment) add(g string) CommentOp {
	return CommentOp{Op: CommentOpAdd, GID: g, MD: o.a.Text}
}

// confirmPart is the token the comment alone would be confirmed with, on a cached task (it
// changes once a comment is written with it, so a batch's token adds its comments once).
func (o batchComment) confirmPart(ctx context.Context, b *Batch) (string, error) {
	if strings.HasPrefix(o.a.GID, "$") {
		return "", nil
	}
	p, err := b.Comments.Plan(ctx, o.add(o.a.GID))
	return p.Confirm, err
}

// write adds the comment with a token of its own when the batch was confirmed.
func (o batchComment) write(ctx context.Context, b *Batch, r refs, confirmed bool) (WriteResult, string, error) {
	g, err := r.gid("gid", o.a.GID)
	if err != nil {
		return WriteResult{}, "", err
	}
	if confirmed {
		p, err := b.Comments.Plan(ctx, o.add(g))
		if err != nil {
			return WriteResult{}, g, err
		}
		if p.Confirm != "" {
			res, err := b.Comments.Write(ctx, o.add(g), &p.Confirm)
			return res, g, err
		}
	}
	res, err := b.Comments.Add(ctx, g, o.a.Text)
	return res, g, err
}

func checkComment(c *batchCheck, s *checkedStep) (batchOp, error) {
	var a batchCommentArgs
	if err := decode(s.w.Args, &a); err != nil {
		return nil, err
	}
	if a.GID == "" {
		return nil, i18n.Errorf(tBatchNeed, "gid")
	}
	if strings.TrimSpace(a.Text) == "" {
		return nil, i18n.Errorf(tBatchNeed, "text")
	}
	// (with the footer it ends with, as Comments.Add counts it: nothing is written before)
	line, err := c.b.Comments.agentFooter()
	if err != nil {
		return nil, err
	}
	if err := checkFootedLen(a.Text, line); err != nil {
		return nil, err
	}
	if _, err := c.task("gid", a.GID, true); err != nil {
		return nil, err
	}
	return batchComment{a}, nil
}

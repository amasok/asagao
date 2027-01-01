package app

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The read path of the approvals (Issue #246 段 3, design-read.md 2・3 章): `asagao
// approval list|show` and MCP's list_approvals and get_approval. Any entry point may read
// them (also MCP's --read-only): it reads the store only, never Asana nor the key, writes
// nothing (an approval whose call never ended is seen as sealed, not sealed), and approves
// or discards nothing.

// ApprovalReads is the reading of the approvals: Approvals without the key nor Asana
// (List and Show only; Approve and Discard refuse).
func (u *UseCases) ApprovalReads(clock Clock) *Approvals {
	return &Approvals{Store: u.ports.ApprovalDecisions, Clock: clock}
}

// ListView is List as the read path gives it (schema_version, read_at), with what the
// entries of each change (listItems). With lane (Issue #303), only the approvals of that
// lane (exactly); approval.ErrBadLane, reading nothing, when lane is not one.
func (a *Approvals) ListView(ctx context.Context, all bool, lane string) (readmodel.ApprovalList, error) {
	if err := approval.CheckLane(lane); err != nil {
		return readmodel.ApprovalList{}, err
	}
	items, err := a.List(ctx, all)
	if lane != "" {
		items = slices.DeleteFunc(items, func(it readmodel.ApprovalItem) bool { return it.Lane != lane })
	}
	out := readmodel.ApprovalList{SchemaVersion: readmodel.ApprovalSchemaVersion, ReadAt: a.readAt(), Approvals: []readmodel.ApprovalListItem{}}
	if err != nil {
		return out, err
	}
	out.Approvals, err = a.listItems(ctx, items)
	return out, err
}

// ShowView is Show as the read path gives it (schema_version, read_at).
func (a *Approvals) ShowView(ctx context.Context, id string) (readmodel.ApprovalShow, error) {
	d, err := a.Show(ctx, id)
	return readmodel.ApprovalShow{SchemaVersion: readmodel.ApprovalSchemaVersion, ReadAt: a.readAt(), Approval: d}, err
}

func (a *Approvals) readAt() string { return a.now().UTC().Format(time.RFC3339) }

// Show returns approval id with its entries: the fields each changes with their before
// (the cache's base until it is approved, the before approved after) and after, and what
// was read back once it was sent; what was recorded when it was approved (its signature
// is not checked: signature_checked is false) and how sending it ended.
// approval.ErrNotFound when there is none, or id is not an approval's ID.
func (a *Approvals) Show(ctx context.Context, id string) (readmodel.ApprovalDetail, error) {
	var d readmodel.ApprovalDetail
	if a.Store == nil || !approval.ValidID(id) || strings.Contains(id, "#") {
		return d, approval.ErrNotFound
	}
	src, err := a.Store.GetApproval(ctx, id)
	if errors.Is(err, readmodel.ErrNotFound) {
		return d, approval.ErrNotFound
	}
	if err != nil {
		return d, err
	}
	rec := src.Record
	d.ApprovalItem = readmodel.ApprovalItem{Tool: readmodel.ApprovalTool, Scope: rec.Scope, ID: rec.ID, Kind: rec.Kind,
		Summary: rec.Summary, Fingerprint: rec.Fingerprint, CreatedBy: rec.CreatedBy, Lane: rec.Lane, CreatedAt: rec.CreatedAt,
		State: rec.State, WebPath: approval.WebPath(rec.ID, rec.State), Mismatch: src.Mismatch, Sealed: approval.Sealed(rec.SealedAt, rec.CreatedAt, a.now())}
	if rec.State == approval.StateHeld || rec.State == approval.StateFailed {
		d.Reason = rec.Reason
	}
	if rec.State == approval.StateSending { // why its delete waits (as the list has it)
		for _, op := range rec.Ops {
			if op.Kind == outbox.KindDeleteTask && op.State == outbox.StatePending && op.LastError != "" {
				d.Reason = op.LastError
				break
			}
		}
	}
	results := map[int]readmodel.ApprovalResult{}
	for _, r := range src.Results {
		results[r.Seq] = r
	}
	gids := []string{rec.Scope}
	var places []string
	d.Rationale = rec.Rationale
	d.EditedBy = approvalEditedView(rec, src.TaskNames)
	d.Edited = d.EditedBy != nil
	d.HasRationale = rec.Rationale != ""
	d.Ops = []readmodel.ApprovalOpView{}
	for _, op := range rec.Ops {
		v, named := approvalOpView(op, src.TaskNames, results)
		v.InputN = rec.Edits.InputOf(op.ApprovalSeq)
		v.Groups = rec.Edits.GroupsOf(op.ApprovalSeq)
		agentAfter(&v, op, rec.Edits)
		d.Ops = append(d.Ops, v)
		gids = append(append(gids, named...), agentOptionGIDs(op, rec.Edits)...)
		places = append(places, approvalPlaces(op)...)
	}
	d.ApprovalItem.Ops = max(rec.OpCount, len(rec.Ops))
	if local := a.LocalSources(ctx, rec.Ops); local != nil { // (Issue #296)
		for i := range rec.Ops {
			d.Ops[i].Local = ApprovalLocalOf(rec.Ops, i, local)
		}
	}
	names, err := a.Store.ApprovalNames(ctx, gids)
	if err != nil {
		return d, err
	}
	d.ScopeName = names[rec.Scope]
	refs, err := a.Store.ApprovalRefNames(ctx, nil, places)
	if err != nil {
		return d, err
	}
	for i, op := range rec.Ops {
		pick := func(gids []string, names map[string]string) map[string]string {
			var out map[string]string
			for _, g := range gids {
				if n, ok := names[g]; ok {
					if out == nil {
						out = map[string]string{}
					}
					out[g] = n
				}
			}
			return out
		}
		_, named := approvalOpView(op, src.TaskNames, results)
		fieldTexts(&d.Ops[i], op, names)
		d.Ops[i].Names = pick(named, names)
		d.Ops[i].PlaceNames = pick(approvalPlaces(op), refs.Places)
	}
	if rec.ApprovedBy != "" {
		d.Recorded = &readmodel.ApprovalRecorded{ApprovedBy: rec.ApprovedBy, ApprovedAt: rec.ApprovedAt.UTC().Format(time.RFC3339),
			Fingerprint: rec.Fingerprint}
	}
	if rec.State == approval.StateDone {
		d.Result = &readmodel.ApprovalOutcome{Mismatch: src.Mismatch, FinishedAt: src.FinishedAt}
	}
	return d, nil
}

// Names are the cached names of the people and the workspace approval screen sc names by
// gid (an assignee, a follower, a mention, its scope), for the approval's screen to show
// them by name (a gid not cached is left out; nil when they cannot be read). The names
// went through termsafe; the screen shows them as it shows the rest.
func (a *Approvals) Names(ctx context.Context, sc readmodel.ApprovalScreen) map[string]string {
	return a.SentNames(ctx, sc, nil)
}

// SentNames are Names of an approval sent, with the people and the workspaces its results
// name too: the value approved and the one read back from Asana after it was sent, which
// may be another than any the entries name (#443).
func (a *Approvals) SentNames(ctx context.Context, sc readmodel.ApprovalScreen, results []readmodel.ApprovalResult) map[string]string {
	if a.Store == nil {
		return nil
	}
	gids := []string{sc.Approval.Scope}
	for _, r := range results {
		for _, vals := range []map[string]any{r.After, r.Readback} {
			for _, k := range []string{"assignee", "user", "workspace"} {
				if s, ok := vals[k].(string); ok {
					gids = append(gids, s)
				}
			}
		}
	}
	for _, e := range sc.Entries {
		_, named := approvalOpView(e.Op, nil, nil)
		gids = append(gids, named...)
		gids = append(gids, OptionGIDs(e.Op, e.Before["value"])...)
		gids = append(gids, OptionGIDs(e.Op, e.Op.Payload["value"])...)
		gids = append(gids, OptionGIDs(e.Op, e.Op.Base["value"])...)
		gids = append(gids, agentOptionGIDs(e.Op, sc.Approval.Edits)...)
		for _, k := range []string{"assignee", "owner"} {
			if s, ok := e.Before[k].(string); ok {
				gids = append(gids, s)
			}
			if s, ok := e.Op.Base[k].(string); ok { // (the warning that it changed since queued, #443)
				gids = append(gids, s)
			}
			if s, ok := e.Op.Payload[k].(string); ok { // (the edit list names them too)
				gids = append(gids, s)
			}
		}
	}
	names, err := a.Store.ApprovalNames(ctx, gids)
	if err != nil {
		return nil
	}
	return names
}

// OptionGIDs are the gids of the options or the people in value v of op, a set_custom_field
// of a field of options or of people (nil for any other).
func OptionGIDs(op outbox.Op, v any) []string {
	if t, _ := op.Payload["type"].(string); op.Kind != outbox.KindSetCustomField || t != readmodel.CFEnum && t != readmodel.CFMultiEnum && t != readmodel.CFPeople {
		return nil
	}
	var out []string
	switch v := v.(type) {
	case string:
		out = append(out, v)
	case []string:
		out = append(out, v...)
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// approvalBefore is the before of entry op: the before it was approved with once it was,
// else its base (the cache's value when it was queued).
func approvalBefore(op outbox.Op) map[string]any {
	if op.Approved != "" {
		if c, err := approval.ParseApproved(op.Approved, termsafe.Unmarshal); err == nil {
			return c.Base
		}
	}
	return op.Base
}

// approvalOpView is entry op as the read path shows it, and the gids of people and
// workspaces it names (to be named from the cache).
func approvalOpView(op outbox.Op, taskNames map[string]string, results map[int]readmodel.ApprovalResult) (readmodel.ApprovalOpView, []string) {
	place := op.Place
	if place == "" {
		place = "asana"
	}
	name, ok := taskNames[op.TaskGID]
	if !ok {
		name = op.TaskName
	}
	v := readmodel.ApprovalOpView{Seq: op.ApprovalSeq, Op: string(op.Kind), Place: place,
		Target: readmodel.ApprovalTarget{GID: op.TaskGID, Name: name}}
	before := approvalBefore(op)
	res, sent := results[op.ApprovalSeq]
	rest := copyItems(op.Payload) // (read only: what is left to list)
	var named []string
	str := func(m map[string]any, k string) string { s, _ := m[k].(string); return s }
	switch op.Kind {
	case outbox.KindUpdateTask, outbox.KindUpdateProject:
		for _, k := range slices.Sorted(maps.Keys(rest)) {
			f := readmodel.ApprovalFieldView{Name: k, Before: before[k], After: op.Payload[k]}
			if sent && res.Readback != nil {
				f.Readback = res.Readback[k]
			}
			v.Fields = append(v.Fields, f)
			delete(rest, k)
		}
		named = append(named, str(before, "assignee"), str(op.Payload, "assignee"))
	case outbox.KindSetCustomField:
		p, _ := outbox.BestEffortPayload[outbox.SetCustomField](op)
		label := p.FieldName
		if label == "" {
			label = p.Field
		}
		f := readmodel.ApprovalFieldView{Name: label} // (before and after: fieldTexts, once their names are read)
		named = append(append(named, OptionGIDs(op, before["value"])...), OptionGIDs(op, p.Value)...)
		if sent && res.Readback != nil {
			f.Readback = res.Readback["value"]
		}
		v.Fields = []readmodel.ApprovalFieldView{f}
		for _, k := range []string{"field_name", "value", "display", "type"} {
			delete(rest, k)
		}
	case outbox.KindAddComment, outbox.KindUpdateStory, outbox.KindCreateStatus, outbox.KindUpdateProjectBrief:
		v.Body = &readmodel.ApprovalBody{Title: str(op.Payload, "title"), Text: str(op.Payload, "text"), HTMLText: str(op.Payload, "html_text")}
		for _, k := range []string{"title", "text", "html_text"} {
			delete(rest, k)
		}
		if op.Kind == outbox.KindUpdateStory || op.Kind == outbox.KindUpdateProjectBrief {
			v.BodyBefore = &readmodel.ApprovalBody{Title: str(before, "title"), Text: str(before, "text"), HTMLText: str(before, "html_text")}
		}
		if sent {
			v.Readback = res.Readback
		}
		_, mentions := commentLinks(v.Body.HTMLText)
		for _, m := range mentions {
			named = append(named, m.GID)
		}
	case outbox.KindGitHubAddComment: // where it goes among the items; its marker is not shown
		rest = outbox.GitHubCommentShown(op.Kind, op.Payload)
		v.Body = &readmodel.ApprovalBody{Text: str(rest, "body")}
		delete(rest, "body")
	default:
		if op.Kind == outbox.KindGitHubSetField { // (fieldTexts; the payload keeps its items too)
			v.Fields = []readmodel.ApprovalFieldView{{Name: orGID(str(op.Payload, "field_name"), str(op.Payload, "field"))}}
		}
		if sent {
			v.Readback = res.Readback
		}
		named = append(named, str(op.Payload, "user"), str(op.Payload, "assignee"), str(op.Payload, "workspace"))
		if op.Kind == outbox.KindCreateTask { // its custom fields, their options and people (#280)
			named = append(named, createFieldGIDs(op)...)
		}
		for _, k := range []string{"html_notes", "html_text"} {
			_, mentions := commentLinks(str(op.Payload, k))
			for _, m := range mentions {
				named = append(named, m.GID)
			}
		}
	}
	if op.Kind == outbox.KindUpdateTask {
		_, mentions := commentLinks(str(op.Payload, "html_notes"))
		for _, m := range mentions {
			named = append(named, m.GID)
		}
	}
	if len(rest) > 0 {
		v.Items = rest
	}
	return v, slices.DeleteFunc(named, func(s string) bool { return s == "" })
}

// fieldTexts puts in v, entry op's view, what a change of a custom field or of a GitHub
// field changes from and what it sends (ApprovalFieldPair); nil for none.
func fieldTexts(v *readmodel.ApprovalOpView, op outbox.Op, names map[string]string) {
	was, now, ok := ApprovalFieldPair(op, approvalBefore(op), names)
	if !ok || len(v.Fields) == 0 {
		return
	}
	f := &v.Fields[0]
	f.Before, f.After = textOrNil(was), textOrNil(now)
	typ, _ := op.Payload["type"].(string)
	if f.AgentAfter != nil && !f.RemovedByHuman {
		display, _ := v.AgentAfter["display"].(string)
		f.AgentAfter = approvalFieldText(typ, f.AgentAfter, display, names)
	}
	if f.Readback != nil {
		f.Readback = approvalFieldText(typ, f.Readback, "", names)
	}
}

// agentOptionGIDs are OptionGIDs of the value the agent wrote of entry op, when a person
// changed it.
func agentOptionGIDs(op outbox.Op, edits approval.Edits) []string {
	return OptionGIDs(op, edits.Entries[strconv.Itoa(op.ApprovalSeq)].AgentAfter["value"])
}

// agentAfter puts in v, entry op's view, the agent's value of each field a person changed
// (edits' entries; Issue #294 design-edit.md 5 章). A set_custom_field's field is its value.
func agentAfter(v *readmodel.ApprovalOpView, op outbox.Op, edits approval.Edits) {
	v.AddedBy = edits.AddedBy(op.ApprovalSeq) // (Issue #294 design-fields.md 6.3)
	e, ok := edits.Entries[strconv.Itoa(op.ApprovalSeq)]
	if !ok {
		return
	}
	shown := map[string]bool{}
	for i := range v.Fields {
		key := v.Fields[i].Name
		if op.Kind == outbox.KindSetCustomField || op.Kind == outbox.KindGitHubSetField {
			key = "value"
		}
		if a, ok := e.AgentAfter[key]; ok {
			v.Fields[i].AgentAfter, shown[key] = a, true
		}
		if slices.Contains(e.Added, key) {
			v.Fields[i].AddedByHuman, shown[key] = true, true
		}
	}
	// the fields removed: not sent, the agent's value kept
	for _, k := range e.Removed { // (any kind's: a create's fields too)
		if i := slices.IndexFunc(v.Fields, func(f readmodel.ApprovalFieldView) bool { return f.Name == k }); i >= 0 {
			v.Fields[i].RemovedByHuman, v.Fields[i].AgentAfter = true, e.AgentAfter[k]
		} else {
			v.Fields = append(v.Fields, readmodel.ApprovalFieldView{Name: k, Before: approvalBefore(op)[k],
				AgentAfter: e.AgentAfter[k], RemovedByHuman: true})
		}
		shown[k] = true
	}
	for _, k := range e.Added {
		if !shown[k] {
			v.AddedFields = append(v.AddedFields, k)
		}
	}
	// the others (a create's items, a comment's text): by the payload's key
	for k, a := range e.AgentAfter {
		if !shown[k] {
			if v.AgentAfter == nil {
				v.AgentAfter = map[string]any{}
			}
			if s, ok := a.(string); ok && op.Kind == outbox.KindGitHubAddComment && k == "body" {
				a = outbox.GitHubEditableBody(s, outbox.FieldStr(op, "marker"))
			}
			v.AgentAfter[k] = a
		}
	}
}

// approvalEditedView is what a person changed of approval rec (nil while no one did):
// who last and when, each change, and the entries taken out (named as taskNames, else by
// gid).
func approvalEditedView(rec readmodel.ApprovalRecord, taskNames map[string]string) *readmodel.ApprovalEdited {
	if rec.EditedBy == "" && !rec.Edits.Edited() {
		return nil
	}
	v := &readmodel.ApprovalEdited{By: rec.EditedBy, At: rec.EditedAt, History: []readmodel.ApprovalEditStep{},
		Excluded: []readmodel.ApprovalExcludedView{}}
	for _, h := range rec.Edits.History {
		seqs := h.Seqs
		if seqs == nil {
			seqs = []int{}
		}
		v.History = append(v.History, readmodel.ApprovalEditStep{By: h.By, At: h.At, Seqs: seqs, Added: h.Added, AddedFields: h.AddedFields})
	}
	for _, x := range rec.Edits.Excluded {
		v.Excluded = append(v.Excluded, readmodel.ApprovalExcludedView{Seq: x.Seq, Op: x.Kind,
			Target: readmodel.ApprovalTarget{GID: x.Target, Name: taskNames[x.Target]}})
	}
	return v
}

// copyItems is a copy of the items of a payload, to show (the entry is not changed).
func copyItems(items map[string]any) map[string]any {
	out := make(map[string]any, len(items))
	for k, v := range items {
		out[k] = v
	}
	return out
}

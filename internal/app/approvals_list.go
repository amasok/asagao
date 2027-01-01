package app

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// What the list of the approvals says each changes (Issue #338, openspec agent-info
// design.md 3 章): `approval list --json` and list_approvals. The values are written by
// agents and Asana's users: put on one line without control or invisible characters
// (oneline.String), cut, and only of the fields chosen here for each kind, so that what an
// entry holds for its own sake (the path of a local file) never shows, also in a kind added
// later. It is only shown: nothing of it goes in the fingerprint, the signature, or what a
// person approves.

const (
	// maxListChanges is how many entries of an approval a list gives.
	maxListChanges = 20
	// listValueRunes is how many characters of a name or a value it gives,
	// listAppendRunes of each text an append adds.
	listValueRunes  = 80
	listAppendRunes = 200
)

// listItems are items with what their entries change. The entries, and the names they need,
// are read for all the items at once.
func (a *Approvals) listItems(ctx context.Context, items []readmodel.ApprovalItem) ([]readmodel.ApprovalListItem, error) {
	out := make([]readmodel.ApprovalListItem, 0, len(items))
	if len(items) == 0 {
		return out, nil
	}
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	ops, err := a.Store.ApprovalListOps(ctx, ids)
	if err != nil {
		return out, err
	}
	var g readmodel.ApprovalListGIDs
	for _, id := range ids {
		for _, op := range firstOps(ops[id]) {
			listGIDs(op, &g)
		}
	}
	for _, l := range []*[]string{&g.Fields, &g.Sections, &g.Tasks, &g.People} {
		slices.Sort(*l)
		*l = slices.Compact(*l)
	}
	names, err := a.Store.ApprovalListNames(ctx, g)
	if err != nil {
		return out, err
	}
	for _, it := range items {
		v := readmodel.ApprovalListItem{ApprovalItem: it, TargetGIDs: []string{}, Changes: []readmodel.ApprovalChange{}}
		seen := map[string]bool{"": true}
		for _, op := range ops[it.ID] {
			if !seen[op.TaskGID] {
				seen[op.TaskGID] = true
				v.TargetGIDs = append(v.TargetGIDs, op.TaskGID)
			}
		}
		for _, op := range firstOps(ops[it.ID]) {
			v.Changes = append(v.Changes, readmodel.ApprovalChange{Seq: op.ApprovalSeq, Op: string(op.Kind),
				TargetGID: op.TaskGID, Fields: listFields(op, names)})
		}
		v.ChangesOmitted = max(0, it.Ops-len(v.Changes))
		out = append(out, v)
	}
	return out, nil
}

// firstOps are those of ops a list gives.
func firstOps(ops []outbox.Op) []outbox.Op { return ops[:min(len(ops), maxListChanges)] }

// listGIDs adds to g the gids listFields names from the cache for op.
func listGIDs(op outbox.Op, g *readmodel.ApprovalListGIDs) {
	add := func(l *[]string, gid string) {
		if gid != "" {
			*l = append(*l, gid)
		}
	}
	switch op.Kind {
	case outbox.KindCreateTask:
		p, _ := outbox.BestEffortPayload[outbox.CreateTask](op)
		for f, v := range p.CustomFields {
			add(&g.Fields, f)
			if l, ok := v.([]any); ok { // (people, or options: the payload has no type)
				for _, x := range l {
					s, _ := x.(string)
					add(&g.People, s)
				}
			}
		}
	case outbox.KindSetCustomField:
		p, _ := outbox.BestEffortPayload[outbox.SetCustomField](op)
		gids := append(OptionGIDs(op, p.Value), OptionGIDs(op, approvalBefore(op)["value"])...)
		if p.Type == readmodel.CFPeople {
			g.People = append(g.People, gids...)
		} else if len(gids) > 0 {
			add(&g.Fields, p.Field) // (its options)
		}
	case outbox.KindMoveTask:
		s, _ := approvalBefore(op)["section"].(string)
		add(&g.Sections, s)
	case outbox.KindSetParent:
		s, _ := approvalBefore(op)["parent"].(string)
		add(&g.Tasks, s)
	}
}

// listFields are the fields entry op changes as a list gives them: from its payload and the
// before approvalBefore gives, as approval show. Nil for a kind that is not given
// (deliberately: the list says only what it is and what it is about), and for a payload
// this version cannot read (what it holds is not guessed).
func listFields(op outbox.Op, names readmodel.ApprovalListNames) []readmodel.ApprovalChangeField {
	if outbox.Readable(op) != nil {
		return nil
	}
	before := approvalBefore(op)
	// was is the before of key k: nil (not known) when there is none.
	was := func(k string) *any {
		v, ok := before[k]
		if !ok {
			return nil
		}
		return &v
	}
	none := func() *any { return new(any) } // (nothing was there)
	field := func(name string, before *any, after any) readmodel.ApprovalChangeField {
		return listField(name, before, after, nil)
	}
	one := func(name string, before *any, after any) []readmodel.ApprovalChangeField {
		return []readmodel.ApprovalChangeField{field(name, before, after)}
	}
	// link is what is linked (add) or unlinked, by its name (else its gid).
	link := func(name, label, gid string, add bool) []readmodel.ApprovalChangeField {
		v := any(orGID(label, gid))
		if add {
			return one(name, none(), v)
		}
		return one(name, &v, nil)
	}
	switch op.Kind {
	case outbox.KindUpdateTask, outbox.KindUpdateProject:
		var out []readmodel.ApprovalChangeField
		fields := outbox.PayloadFields(op)
		for _, k := range slices.Sorted(maps.Keys(fields)) {
			if k != "html_notes" { // (notes is its text)
				out = append(out, field(k, was(k), fields[k]))
			}
		}
		return out
	case outbox.KindSetCustomField:
		p, _ := outbox.BestEffortPayload[outbox.SetCustomField](op)
		known := names.Options
		if p.Type == readmodel.CFPeople {
			known = names.People
		}
		shownBefore, shownAfter, _ := ApprovalFieldPair(op, before, known)
		b := was("value")
		if s, _ := before["display"].(string); b != nil || s != "" {
			s := textOrNil(shownBefore)
			b = &s
		}
		return []readmodel.ApprovalChangeField{listField(orGID(p.FieldName, p.Field), b, textOrNil(shownAfter), p.Append)}
	case outbox.KindGitHubSetField:
		p, _ := outbox.BestEffortPayload[outbox.GitHubSetField](op)
		b := was("value") // an option's id: not given, but for none
		if b != nil && *b != nil {
			b = nil
		}
		_, shownAfter, _ := ApprovalFieldPair(op, nil, nil)
		return one(orGID(p.FieldName, p.Field), b, textOrNil(shownAfter))
	case outbox.KindAddComment:
		p, _ := outbox.BestEffortPayload[outbox.AddComment](op)
		return one("text", none(), p.Text)
	case outbox.KindGitHubAddComment:
		p, _ := outbox.BestEffortPayload[outbox.GitHubAddComment](op)
		return append(one("to", none(), p.To()), field("text", none(), outbox.GitHubEditableBody(p.Body, p.Marker)))
	case outbox.KindCreateStatus:
		p, _ := outbox.BestEffortPayload[outbox.CreateStatus](op)
		var out []readmodel.ApprovalChangeField
		if p.Title != "" {
			out = one("title", none(), p.Title)
		}
		return append(out, field("text", none(), p.Text))
	case outbox.KindUpdateStory:
		p, _ := outbox.BestEffortPayload[outbox.UpdateStory](op)
		return one("text", was("text"), p.Text)
	case outbox.KindUpdateProjectBrief: // (only what it changes: the rest is kept)
		p, _ := outbox.BestEffortPayload[outbox.UpdateProjectBrief](op)
		if p.Delete {
			no := any(false)
			return one("delete", &no, true)
		}
		var out []readmodel.ApprovalChangeField
		if p.Title != nil {
			out = one("title", was("title"), *p.Title)
		}
		if p.Text != nil {
			out = append(out, field("text", was("text"), *p.Text))
		}
		return out
	case outbox.KindCreateTask:
		return listCreateFields(op, names)
	case outbox.KindMoveTask:
		p, _ := outbox.BestEffortPayload[outbox.MoveTask](op)
		return one("section", named(was("section"), names.Sections), orGID(p.SectionName, p.Section))
	case outbox.KindSetParent:
		p, _ := outbox.BestEffortPayload[outbox.SetParent](op)
		return one("parent", named(was("parent"), names.Tasks), orGID(p.ParentName, p.Parent))
	case outbox.KindAddTag:
		p, _ := outbox.BestEffortPayload[outbox.AddTag](op)
		return link("tag", p.TagName, p.Tag, true)
	case outbox.KindRemoveTag:
		p, _ := outbox.BestEffortPayload[outbox.RemoveTag](op)
		return link("tag", p.TagName, p.Tag, false)
	case outbox.KindAddFollower, outbox.KindRemoveFollower:
		p, _ := outbox.BestEffortPayload[outbox.Follower](op)
		return link("follower", p.UserName, p.User, op.Kind == outbox.KindAddFollower)
	case outbox.KindAddProject, outbox.KindRemoveProject:
		p, _ := outbox.BestEffortPayload[outbox.ProjectMembership](op)
		return link("project", p.ProjectName, p.Project, op.Kind == outbox.KindAddProject)
	case outbox.KindAddDependency, outbox.KindRemoveDependency:
		p, _ := outbox.BestEffortPayload[outbox.Dependency](op)
		return link("dependency", p.DependencyName, p.Dependency, op.Kind == outbox.KindAddDependency)
	case outbox.KindRenameSection:
		p, _ := outbox.BestEffortPayload[outbox.RenameSection](op)
		return one("name", was("name"), p.Name)
	case outbox.KindUploadAttachment: // (never its path nor its source)
		p, _ := outbox.BestEffortPayload[outbox.UploadAttachment](op)
		return one("name", none(), p.Name)
	case outbox.KindCreateSection:
		p, _ := outbox.BestEffortPayload[outbox.CreateSection](op)
		return one("name", none(), p.Name)
	case outbox.KindInsertSection:
		p, _ := outbox.BestEffortPayload[outbox.InsertSection](op)
		return one("name", none(), p.Name)
	case outbox.KindDuplicateTask:
		p, _ := outbox.BestEffortPayload[outbox.DuplicateTask](op)
		return one("name", none(), p.Name)
	}
	return nil
}

// listCreateKeys are the fields of a create a list gives, in this order.
var listCreateKeys = []string{"name", "parent", "project", "section", "notes", "start_on", "due_on", "assignee",
	"completed", "liked", "resource_subtype", "approval_status", "custom_type", "custom_type_status_option"}

// listCreateFields are what create entry op sets: its fields that hold something, then its
// custom fields by their names (their options by theirs).
func listCreateFields(op outbox.Op, names readmodel.ApprovalListNames) []readmodel.ApprovalChangeField {
	fields := outbox.PayloadFields(op)
	var out []readmodel.ApprovalChangeField
	for _, k := range listCreateKeys {
		if v := fields[k]; v != nil && v != "" {
			out = append(out, listField(k, new(any), v, nil))
		}
	}
	custom, _ := fields["custom_fields"].(map[string]any)
	for _, g := range slices.Sorted(maps.Keys(custom)) {
		out = append(out, listField(orGID(names.Fields[g], g), new(any), createValue(custom[g], names), nil))
	}
	return out
}

// createValue is custom field value v of a create (in Asana's form) as a list gives it: an
// option or a person by its name and its gid, as every screen of an approval
// (fieldValueText), several joined, a date as it is written, a number as it is.
func createValue(v any, names readmodel.ApprovalListNames) any {
	if _, ok := v.(float64); ok {
		return v
	}
	return fieldValueText(v, func(g string) string {
		if n := cmp.Or(names.Options[g], names.People[g]); n != "" {
			return n + " (" + g + ")"
		}
		return g
	})
}

// textOrNil is a field's value as it is shown; nil for none.
func textOrNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// named is before v, a gid, by its name when there is one.
func named(v *any, names map[string]string) *any {
	if v == nil {
		return nil
	}
	g, ok := (*v).(string)
	if !ok {
		return v
	}
	n := any(orGID(names[g], g))
	return &n
}

// orGID is name, or gid when there is none.
func orGID(name, gid string) string {
	if oneline.String(name) == "" {
		return gid
	}
	return name
}

// listField is a field as a list gives it: before (nil: not known) and after on one line
// and cut, and the texts an append adds.
func listField(name string, before *any, after any, add []string) readmodel.ApprovalChangeField {
	var f readmodel.ApprovalChangeField
	cut := func(what string, was bool) {
		if was && !slices.Contains(f.Cut, what) {
			f.Cut = append(f.Cut, what)
		}
	}
	var c bool
	f.Name, c = cutLine(name, listValueRunes)
	cut("name", c)
	if before != nil {
		var v any
		v, c = listValue(*before)
		f.Before = &v
		cut("before", c)
	}
	f.After, c = listValue(after)
	cut("after", c)
	for _, s := range add {
		s, c = cutLine(s, listAppendRunes)
		f.Append = append(f.Append, s)
		cut("append", c)
	}
	return f
}

// listValue is value v as a list gives it, and whether it was cut: nil for an empty one ("",
// which clears a field, too), a boolean or a number as it is, a text on one line, anything
// else as the text of its JSON.
func listValue(v any) (any, bool) {
	switch x := v.(type) {
	case nil, bool, int, int64, float64, json.Number:
		return v, false
	case string:
		if x == "" {
			return nil, false
		}
		return cutLine(x, listValueRunes)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", true // (values decoded from JSON always encode)
	}
	return cutLine(string(b), listValueRunes)
}

// cutLine is s on one line, its first n characters, and whether there were more.
func cutLine(s string, n int) (string, bool) {
	s = oneline.String(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n]), true
	}
	return s, false
}

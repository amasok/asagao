package sync

import (
	"context"
	"encoding/json"
	"html"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/termsafe"

	"github.com/amasok/asagao/internal/asana/model"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// The readers of the approvals (Issue #246, design-send.md 2 章): for the kinds of entry
// that change a task's fields, its memberships or a comment, what Asana has now, in the
// form of the entry's base: read for the before the approval's screen shows, again right
// before the entry is sent (it must still be the before approved), and after it is sent
// (it should be what it sends). The other kinds have no reader: their before is the
// cache's base, checked before sending by the conflict check as before.

// approvalReader reads, for an entry op of its kind, the values of keys(op) Asana has
// now (read; a key that is not one of keys(op) is only shown), and gives what they are
// once op is sent (after: nil when nothing is read back, a delete).
type approvalReader struct {
	keys  func(op outbox.Op) []string
	read  func(s *Pusher, ctx context.Context, op outbox.Op) (map[string]any, error)
	after func(op outbox.Op) map[string]any
}

// hasKey is the key a reader of a membership (a tag, a follower, a project, a
// dependency) reads: whether the task has it in Asana. It is kept with the base.
const hasKey = "asana_has"

var approvalReaders = map[outbox.Kind]approvalReader{
	outbox.KindUpdateTask: {
		keys: func(op outbox.Op) []string {
			p, _ := outbox.BestEffortPayload[outbox.UpdateTask](op)
			return slices.Sorted(maps.Keys(p.Fields()))
		},
		read: func(s *Pusher, ctx context.Context, op outbox.Op) (map[string]any, error) {
			t, err := s.API.Task(ctx, op.TaskGID)
			if err != nil {
				return nil, err
			}
			cur := model.TaskFieldValues(t)
			out := map[string]any{}
			p, _ := outbox.BestEffortPayload[outbox.UpdateTask](op)
			for k := range p.Fields() {
				if v, ok := cur[k]; ok {
					out[k] = v
				}
			}
			return out, nil
		},
		after: func(op outbox.Op) map[string]any {
			p, _ := outbox.BestEffortPayload[outbox.UpdateTask](op)
			f := p.Fields()
			delete(f, "html_notes") // Asana writes HTML its way: notes is compared
			return f
		},
	},
	outbox.KindSetCustomField: {
		keys: func(outbox.Op) []string { return []string{"value"} },
		read: func(s *Pusher, ctx context.Context, op outbox.Op) (map[string]any, error) {
			p, _ := outbox.BestEffortPayload[outbox.SetCustomField](op)
			t, err := s.API.TaskCustomFields(ctx, op.TaskGID)
			if err != nil {
				return nil, err
			}
			v, display, found := model.ServerCustomField(t, p.Field)
			if !found {
				return nil, &model.Error{Status: 404} // removed from the task's projects
			}
			// display is the value's text, for the screens (Issue #342): not one of keys, so
			// never compared
			return map[string]any{"value": v, "display": display}, nil
		},
		after: func(op outbox.Op) map[string]any {
			p, _ := outbox.BestEffortPayload[outbox.SetCustomField](op)
			if len(p.Append) > 0 {
				return nil // appended to what Asana had: not known here
			}
			return map[string]any{"value": p.Value}
		},
	},
	outbox.KindMoveTask: {
		keys: func(outbox.Op) []string { return []string{"section"} },
		read: func(s *Pusher, ctx context.Context, op outbox.Op) (map[string]any, error) {
			p, _ := outbox.BestEffortPayload[outbox.MoveTask](op)
			t, err := s.API.Task(ctx, op.TaskGID)
			if err != nil {
				return nil, err
			}
			return map[string]any{"section": sectionIn(t, p.Project)}, nil
		},
		after: func(op outbox.Op) map[string]any {
			p, _ := outbox.BestEffortPayload[outbox.MoveTask](op)
			return map[string]any{"section": p.Section}
		},
	},
	outbox.KindSetParent: {
		keys: func(outbox.Op) []string { return []string{"parent"} },
		read: func(s *Pusher, ctx context.Context, op outbox.Op) (map[string]any, error) {
			t, err := s.API.Task(ctx, op.TaskGID)
			if err != nil {
				return nil, err
			}
			parent := ""
			if t.Parent != nil {
				parent = t.Parent.GID
			}
			return map[string]any{"parent": parent}, nil
		},
		after: func(op outbox.Op) map[string]any {
			p, _ := outbox.BestEffortPayload[outbox.SetParent](op)
			return map[string]any{"parent": p.Parent}
		},
	},
	outbox.KindAddTag:           membership(func(t *model.Task) []model.Ref { return t.Tags }, "tag", true),
	outbox.KindRemoveTag:        membership(func(t *model.Task) []model.Ref { return t.Tags }, "tag", false),
	outbox.KindAddFollower:      membership(func(t *model.Task) []model.Ref { return t.Followers }, "user", true),
	outbox.KindRemoveFollower:   membership(func(t *model.Task) []model.Ref { return t.Followers }, "user", false),
	outbox.KindAddProject:       membership(projectsOf, "project", true),
	outbox.KindRemoveProject:    membership(projectsOf, "project", false),
	outbox.KindAddDependency:    membership(func(t *model.Task) []model.Ref { return t.Dependencies }, "dependency", true),
	outbox.KindRemoveDependency: membership(func(t *model.Task) []model.Ref { return t.Dependencies }, "dependency", false),
	outbox.KindDeleteTask: {
		keys: func(outbox.Op) []string { return nil },
		read: func(s *Pusher, ctx context.Context, op outbox.Op) (map[string]any, error) {
			_, err := s.API.Task(ctx, op.TaskGID) // only that it is there (404: gone)
			return map[string]any{}, err
		},
		after: func(outbox.Op) map[string]any { return nil },
	},
	outbox.KindUpdateStory: {
		keys: func(outbox.Op) []string { return []string{"text"} },
		read: func(s *Pusher, ctx context.Context, op outbox.Op) (map[string]any, error) {
			p, _ := outbox.BestEffortPayload[outbox.UpdateStory](op)
			st, err := s.API.Story(ctx, p.Story)
			if err != nil {
				return nil, err
			}
			return map[string]any{"text": st.Text}, nil
		},
		after: func(op outbox.Op) map[string]any {
			p, _ := outbox.BestEffortPayload[outbox.UpdateStory](op)
			return map[string]any{"text": p.Text}
		},
	},
	outbox.KindDeleteStory: {
		keys: func(outbox.Op) []string { return nil },
		read: func(s *Pusher, ctx context.Context, op outbox.Op) (map[string]any, error) {
			p, _ := outbox.BestEffortPayload[outbox.DeleteStory](op)
			_, err := s.API.Story(ctx, p.Story)
			return map[string]any{}, err
		},
		after: func(outbox.Op) map[string]any { return nil },
	},
}

func projectsOf(t *model.Task) []model.Ref {
	var out []model.Ref
	for _, m := range t.Memberships {
		if m.Project != nil {
			out = append(out, *m.Project)
		}
	}
	return out
}

// membership is the reader of an entry that adds (add) or removes the gid at key of its
// payload to a set of the task (of): whether Asana has it (hasKey).
func membership(of func(*model.Task) []model.Ref, key string, add bool) approvalReader {
	return approvalReader{
		keys: func(outbox.Op) []string { return []string{hasKey} },
		read: func(s *Pusher, ctx context.Context, op outbox.Op) (map[string]any, error) {
			t, err := s.API.Task(ctx, op.TaskGID)
			if err != nil {
				return nil, err
			}
			want, _ := op.Payload[key].(string)
			has := slices.ContainsFunc(of(t), func(r model.Ref) bool { return r.GID == want })
			return map[string]any{hasKey: has}, nil
		},
		after: func(outbox.Op) map[string]any { return map[string]any{hasKey: add} },
	}
}

// readBefore is the before of entry op as Asana has it now: its base with the values its
// reader reads (read false: its kind has none, the base as it is).
func (s *Pusher) readBefore(ctx context.Context, op outbox.Op) (before map[string]any, read bool, err error) {
	r, ok := approvalReaders[op.Kind]
	if !ok || s.API == nil || localgid.IsLocal(op.TaskGID) { // (made by an earlier entry: not in Asana yet)
		return maps.Clone(op.Base), false, nil
	}
	vals, err := r.read(s, ctx, op)
	if err != nil {
		return nil, false, err
	}
	vals = cleanValues(vals)
	before = maps.Clone(op.Base)
	if before == nil {
		before = map[string]any{}
	}
	maps.Copy(before, vals)
	return before, true, nil
}

// beforeChanged is the first key whose value Asana has now (now) is not the one the
// before approved has ("" when none is: a key the before does not have, approved without
// Asana's value, is left to the conflict check).
func beforeChanged(op outbox.Op, approved, now map[string]any) string {
	r, ok := approvalReaders[op.Kind]
	if !ok {
		return ""
	}
	for _, k := range r.keys(op) {
		a, inApproved := approved[k]
		n, inNow := now[k]
		if !inApproved || !inNow {
			continue
		}
		if !sameApproved(k, a, n) {
			return k
		}
	}
	return ""
}

// alreadyAfter reports whether Asana has now (now) every value entry op sets (its after):
// a send Asana applied whose answer was lost. Sending it again changes nothing.
func alreadyAfter(op outbox.Op, now map[string]any) bool {
	r, ok := approvalReaders[op.Kind]
	if !ok {
		return false
	}
	after := r.after(op)
	if len(after) == 0 {
		return false
	}
	if _, html := op.Payload["html_notes"]; html {
		return false // rich notes are not compared: not known to be there
	}
	for k, want := range after {
		got, ok := now[k]
		if !ok || !sameApproved(k, got, want) {
			return false
		}
	}
	return true
}

// ApprovalBefore is the before of entry op the approval's screen shows (app.Approvals.
// Prepare): Asana's values now when its kind has a reader (read), else its base.
func (s *Syncer) ApprovalBefore(ctx context.Context, op outbox.Op) (map[string]any, bool, error) {
	return s.Pusher().readBefore(ctx, op)
}

// sameApproved reports whether a and b are the same value of key k of an approval's
// entry: a text (notes, a comment's text) compared flattened (its runs of white space as
// one), rich notes (html_notes) as their text without the markup (Asana writes HTML its
// own way: a base the cache kept and what Asana reads differ in their tags, not their
// text), anything else as it is.
func sameApproved(k string, a, b any) bool {
	sa, okA := a.(string)
	sb, okB := b.(string)
	if okA && okB {
		switch k {
		case "html_notes", "html_text":
			return flatText(htmlText(sa)) == flatText(htmlText(sb))
		case "notes", "text":
			return flatText(sa) == flatText(sb)
		}
	}
	return same(normalize(a), normalize(b))
}

// markup is a tag of rich text (its name in group 1); target an attribute of a tag that
// says what it points at (a link's href, a mention's data-asana-gid).
var (
	markup = regexp.MustCompile(`<\s*/?\s*([a-zA-Z0-9]*)[^>]*>`)
	target = regexp.MustCompile(`(?i)\b(href|data-asana-gid)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
)

// blockTags are the tags that part the words around them (the others, like strong or a,
// are inside a word's run: <strong>hello</strong>world is helloworld).
var blockTags = map[string]bool{
	"body": true, "p": true, "br": true, "li": true, "ul": true, "ol": true, "hr": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"blockquote": true, "pre": true, "div": true,
}

// htmlText is the text of rich text s, to compare: its block tags as white space, its other
// tags dropped but what they point at kept (a link's target, a mentioned gid: the same text
// linking elsewhere is another value), its entities decoded. A "<" of the text is doubled,
// so the text cannot look like what a tag points at.
func htmlText(s string) string {
	var b strings.Builder
	text := func(t string) {
		b.WriteString(strings.ReplaceAll(html.UnescapeString(t), "<", "<<"))
	}
	last := 0
	for _, m := range markup.FindAllStringSubmatchIndex(s, -1) {
		text(s[last:m[0]])
		last = m[1]
		tag := s[m[0]:m[1]]
		if blockTags[strings.ToLower(s[m[2]:m[3]])] {
			b.WriteString(" ")
		}
		for _, a := range target.FindAllStringSubmatch(tag, -1) {
			b.WriteString("<" + strings.ToLower(a[1]) + "=" + html.UnescapeString(a[2]+a[3]+a[4]) + ">")
		}
	}
	text(s[last:])
	return b.String()
}

// flatText is s through termsafe with its runs of white space as one space, trimmed.
func flatText(s string) string { return strings.Join(strings.Fields(termsafe.String(s)), " ") }

// cleanValues is vals, Asana's values, as the store keeps them: their strings through
// termsafe (the base and the copy an approval keeps are compared with them, and shown).
func cleanValues(vals map[string]any) map[string]any {
	b, err := json.Marshal(vals)
	if err != nil {
		return vals
	}
	var out map[string]any
	if err := termsafe.Unmarshal(b, &out); err != nil {
		return vals
	}
	return out
}

// readBack reads entry op back once it was sent: what its reader reads now, compared with
// what it sent (nil when its kind reads nothing back).
func (s *Pusher) readBack(ctx context.Context, op outbox.Op) *readmodel.ApprovalResult {
	r, ok := approvalReaders[op.Kind]
	if !ok {
		return nil
	}
	after := r.after(op)
	if after == nil {
		return nil
	}
	res := &readmodel.ApprovalResult{Seq: op.ApprovalSeq, After: after}
	vals, err := r.read(s, ctx, op)
	if err != nil {
		return res // not read: readback null, never sent again
	}
	vals = cleanValues(vals)
	res.Readback = map[string]any{}
	for k, want := range after {
		got, ok := vals[k]
		if !ok {
			continue
		}
		res.Readback[k] = got
		if !sameApproved(k, got, want) {
			res.Mismatch = true
		}
	}
	return res
}

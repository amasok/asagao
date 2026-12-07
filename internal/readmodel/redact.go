package readmodel

import (
	"strconv"
	"strings"

	"github.com/amasok/asagao/internal/domain/gid"
	ghmodel "github.com/amasok/asagao/internal/github/model"
)

// Redaction (Issue #169): the people in a task's JSON are named by their role, for putting
// the output where others read it. Only the fields that name a person change: a person's
// gid is emptied too (it leads back to them), and "me" (the logged-in user's gid) becomes
// RoleMe. Descriptions, comments' text and task names are left as they are. The values are
// changed in place: redact a copy the caller owns (what the store returned for this call).

// The role words a redacted person is named by.
const (
	RoleMe       = "自分"
	RoleAssignee = "担当者"
	RoleFollower = "フォロワー"
	RoleWriter   = "書いた人"
	RoleAuthor   = "作成者"
	RoleReviewer = "レビュアー"
)

// Redactor names people by their role; Me is the logged-in user's gid ("" before the first
// sync: nobody is RoleMe).
type Redactor struct {
	Me string
}

// person is u's redacted form: no gid, RoleMe for me, role for anyone else.
func (r Redactor) person(u *UserRef, role string) *UserRef {
	if u == nil {
		return nil
	}
	name := role
	if r.Me != "" && u.GID == r.Me {
		name = RoleMe
	}
	return &UserRef{Name: name}
}

// Tasks redacts the rows ts. A nil Redactor (not redacting) changes nothing, as with the
// other methods.
func (r *Redactor) Tasks(ts []TaskSummary) {
	for i := range ts {
		r.Task(&ts[i])
	}
}

// Task redacts row t: its assignee, its people fields and its GitHub item's people.
func (r *Redactor) Task(t *TaskSummary) {
	if r == nil || t == nil {
		return
	}
	t.Assignee = r.person(t.Assignee, RoleAssignee)
	r.fields(t.CustomFields)
	if g := t.GitHub; g != nil {
		if g.Author != "" {
			g.Author = RoleAuthor
		}
		for i := range g.Assignees {
			g.Assignees[i] = RoleAssignee
		}
		if g.Project.OwnerKind == ghmodel.OwnerUser { // a personal project's owner is a login (an organization's is kept)
			g.Project.Owner = ""
			if g.Type == ghmodel.ItemDraft { // a draft's link is its project's, with the login in it
				t.PermalinkURL = ""
			}
		}
		if g.GitHubItemDetails != nil {
			r.ghComments(g.Comments)
		}
	}
}

// Detail redacts task d: the row, its subtasks, followers and stories. A story that is not
// a comment (an activity Asana wrote, e.g. "X assigned to Y") loses its text, which names
// people; a comment keeps its text.
func (r *Redactor) Detail(d *TaskDetail) {
	if r == nil || d == nil {
		return
	}
	r.Task(&d.TaskSummary)
	r.Tasks(d.Subtasks)
	r.fields(d.DetachedFields)
	for i := range d.Followers {
		d.Followers[i] = *r.person(&d.Followers[i], RoleFollower)
	}
	if d.Place != gid.PlaceAsana { // a local-only task's stories are written by front ends (tui, mcp:<name>), not people
		for i := range d.Stories {
			d.Stories[i].Text = CopiedHead(d.Stories[i].Text, d.Stories[i].SourceBy)
		}
		return
	}
	for i := range d.Stories {
		s := &d.Stories[i]
		s.CreatedBy = r.person(s.CreatedBy, RoleWriter)
		if s.Type != "comment" {
			s.Text, s.HTMLText = "", ""
		}
	}
}

// Pulls redacts pull requests ps: their author, reviewers and the reviewers asked (a team
// asked keeps its name), and their branch (often named after its author's login).
func (r *Redactor) Pulls(ps []PullSummary) {
	if r == nil {
		return
	}
	for i := range ps {
		p := &ps[i]
		p.Branch = ""
		if p.Author != "" {
			p.Author = RoleAuthor
		}
		for j := range p.Reviews {
			p.Reviews[j].Author = RoleReviewer
		}
		for j := range p.Requested {
			if p.Requested[j].Login != "" {
				p.Requested[j].Login = RoleReviewer
			}
		}
	}
}

// CopiedHead is text (a comment copied from Asana to a local-only task, Issue #183) with
// the name of its writer sourceBy at its start replaced by RoleWriter. The name is the one
// the copy kept apart (source_by), not guessed from the text; a text that no longer starts
// with it (edited) is left as it is, as are the names in any comment's body.
func CopiedHead(text, sourceBy string) string {
	rest, ok := strings.CutPrefix(text, sourceBy)
	if sourceBy == "" || !ok || !strings.HasPrefix(rest, " (") && !strings.HasPrefix(rest, ":") {
		return text
	}
	return RoleWriter + rest
}

// fields redacts the people custom fields of fs: no gids, and how many people.
func (r Redactor) fields(fs []CustomFieldView) {
	for i := range fs {
		f := &fs[i]
		if f.Type != "people" {
			continue
		}
		n := 0
		switch v := f.Value.(type) {
		case []string:
			n = len(v)
		case []any:
			n = len(v)
		}
		f.Value = nil
		f.Display = ""
		if n > 0 {
			f.Display = strconv.Itoa(n) + " 人"
		}
	}
}

func (r Redactor) ghComments(cs []ghmodel.Comment) {
	for i := range cs {
		cs[i].Author = RoleWriter
	}
}

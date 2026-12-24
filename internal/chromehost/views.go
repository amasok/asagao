package chromehost

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/pullreq"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// What the commands answer with, and how much of it (design.md 3.4). Every text of the
// store is cut here: what is in the store was written by agents and by others in Asana and
// GitHub. The limits are chosen so that an answer of nothing but characters that take six
// bytes in JSON still fits in maxResponse (TestWorstAnswersFit).
const (
	maxName     = 300 // a name, and the title of a pull request
	maxExcerpt  = 300 // a text in a list: the question, what an approval changes
	maxActor    = 64  // who wrote something
	maxGID      = 64
	maxNotes    = 4000
	maxComment  = 4000
	maxComments = 10

	maxAnswerText   = 60_000
	maxQuestionText = 2000
	maxReasonText   = 500

	maxSubtasks      = 100
	maxPulls         = 20
	maxPlacedTasks   = 200 // the local tasks placed in an Asana project
	maxAnchored      = 100 // the Asana tasks of a project something local hangs on
	maxLocalProjects = 100
	maxProjectTasks  = 100 // the tasks of a local project
	maxActivity      = 10
	maxQueue         = 50  // the replies awaited, and the approvals
	maxAsked         = 100 // the answers asked for at once
)

// taskRow is a local task in a list.
type taskRow struct {
	GID       string `json:"gid"`
	Name      string `json:"name"`
	Completed bool   `json:"completed"`
	// Assignee is "me" or "agent", absent when not decided.
	Assignee string `json:"assignee,omitempty"`
	// Subtasks is how many it has.
	Subtasks int `json:"subtasks,omitempty"`
	// Awaiting: its conversation awaits the user's reply (not told of a subtask).
	Awaiting bool `json:"awaiting,omitempty"`
}

func taskRowOf(t readmodel.TaskSummary) taskRow {
	return taskRow{GID: gidOut(t.GID), Name: line(t.Name, maxName), Completed: t.Completed, Assignee: assigneeOf(t),
		Subtasks: t.NumSubtasks, Awaiting: t.AwaitingReply}
}

func assigneeOf(t readmodel.TaskSummary) string {
	if slices.Contains([]string{desk.AssigneeMe, desk.AssigneeAgent}, t.LocalAssignee) {
		return t.LocalAssignee
	}
	return ""
}

// attached is what is on a task on this computer.
type attached struct {
	Subtasks      []taskRow `json:"subtasks"`
	SubtasksTotal int       `json:"subtasks_total"`
	SubtasksDone  int       `json:"subtasks_done"`
	// Comments are the newest, the oldest of them first.
	Comments      []comment `json:"comments"`
	CommentsTotal int       `json:"comments_total"`
	// Awaiting: the last comment awaits the user's reply.
	Awaiting bool `json:"awaiting"`
	// Pulls is absent when GitHub is not in use.
	Pulls      *[]pull `json:"pulls,omitempty"`
	PullsTotal int     `json:"pulls_total,omitempty"`
}

// comment is a comment of a local conversation.
type comment struct {
	By string `json:"by"`
	// AI: an agent wrote it.
	AI   bool   `json:"ai"`
	At   string `json:"at"`
	Text string `json:"text"`
	Cut  bool   `json:"cut,omitempty"`
}

func commentOf(l i18n.Lang, by, at, text string) comment {
	c := comment{By: actor(l, by), AI: desk.IsAI(by), At: when(at)}
	c.Text, c.Cut = cut(text, maxComment)
	return c
}

func attachedOf(subs []readmodel.TaskSummary, comments []comment, total int, awaiting bool, pulls app.TaskPullsView) attached {
	a := attached{SubtasksTotal: len(subs), Comments: comments, CommentsTotal: total, Awaiting: awaiting}
	for _, t := range subs {
		if t.Completed {
			a.SubtasksDone++
		}
	}
	a.Subtasks = rows(subs, maxSubtasks, taskRowOf)
	if pulls.GitHub.InUse {
		ps := rows(pulls.Pulls, maxPulls, pullOf)
		a.Pulls, a.PullsTotal = &ps, len(pulls.Pulls)
	}
	return a
}

// pull is a pull request linked to a task.
type pull struct {
	// Repo, Number and URL are absent while it was not fetched yet.
	Repo   string `json:"repo,omitempty"`
	Number int    `json:"number,omitempty"`
	URL    string `json:"url,omitempty"`
	Title  string `json:"title"`
	// Status is one of pullStatuses, or "pending" (not fetched yet) or "missing" (GitHub no
	// longer shows it); absent for one this asagao does not know.
	Status   string `json:"status,omitempty"`
	CIFailed bool   `json:"ci_failed,omitempty"`
}

var pullStatuses = map[pullreq.Status]string{
	pullreq.Draft: "draft", pullreq.ChangesRequestedStatus: "changes_requested", pullreq.ApprovedStatus: "approved",
	pullreq.InReview: "in_review", pullreq.Open: "open", pullreq.Merged: "merged", pullreq.Closed: "closed",
}

func pullOf(d readmodel.PullDetail) pull {
	of := app.PullOf(d.PullSummary)
	p := pull{Title: line(d.Title, maxName), Status: pullStatuses[pullreq.StatusOf(of)], CIFailed: pullreq.CIFailed(of)}
	switch {
	case d.Pending:
		p.Status = "pending"
	case d.Missing:
		p.Status = "missing"
	}
	if d.Number > 0 && pullreq.ValidRepo(d.Repo) {
		p.Repo, p.Number, p.URL = d.Repo, d.Number, pullreq.Key{Repo: d.Repo, Number: d.Number}.URL()
	}
	return p
}

// section is the tasks of a section, "" for those in none.
type section struct {
	Name  string    `json:"name"`
	Tasks []taskRow `json:"tasks"`
}

// sectionsOf puts tasks, most of them at the most, in the sections they are in: those in none
// first, then in the order of order, then the sections order does not have.
func sectionsOf(tasks []readmodel.TaskSummary, order []readmodel.SectionView, most int) []section {
	place := map[string]int{"": -1}
	for i, s := range order {
		place[s.GID] = i
	}
	in := func(t readmodel.TaskSummary) (g, name string) {
		if len(t.Memberships) == 0 {
			return "", ""
		}
		return t.Memberships[0].SectionGID, t.Memberships[0].SectionName
	}
	for _, t := range tasks {
		if g, _ := in(t); !has(place, g) {
			place[g] = len(place) + len(order)
		}
	}
	tasks = slices.Clone(tasks)
	slices.SortStableFunc(tasks, func(a, b readmodel.TaskSummary) int {
		ga, _ := in(a)
		gb, _ := in(b)
		return cmp.Compare(place[ga], place[gb])
	})
	out := []section{}
	last := ""
	for i, t := range tasks[:min(len(tasks), most)] {
		g, name := in(t)
		if i == 0 || g != last {
			out = append(out, section{Name: line(name, maxName)})
		}
		s := &out[len(out)-1]
		s.Tasks, last = append(s.Tasks, taskRowOf(t)), g
	}
	return out
}

func has[K comparable, V any](m map[K]V, k K) bool { _, ok := m[k]; return ok }

// rows are the first most of vs, each as row makes it: never nil ([] in the JSON, not null).
func rows[T, R any](vs []T, most int, row func(T) R) []R {
	out := make([]R, 0, min(len(vs), most))
	for _, v := range vs[:min(len(vs), most)] {
		out = append(out, row(v))
	}
	return out
}

// cut is s, the first n characters of it when it has more, and whether it had.
func cut(s string, n int) (string, bool) {
	for i := range s {
		if n == 0 {
			return s[:i], true
		}
		n--
	}
	return s, false
}

// line is s in at most n characters, the last of them "…" when it was cut.
func line(s string, n int) string {
	if _, over := cut(s, n); !over {
		return s
	}
	s, _ = cut(s, n-1)
	return s + "…"
}

// actor names who wrote something.
func actor(l i18n.Lang, by string) string { return line(format.DeskActor(l, by), maxActor) }

// when is the time at (as the store writes it) as every time is sent, "" when it is none.
func when(at string) string {
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return ""
	}
	return stamp(t)
}

// gidOut is g to be sent: "" for one no gid is as long as.
func gidOut(g string) string {
	if len(g) > maxGID {
		return ""
	}
	return g
}

// isDeskGID reports whether g has the form of a local-only thing's gid: "desk:" and 16 hex
// digits.
func isDeskGID(g string) bool {
	id, ok := strings.CutPrefix(g, "desk:")
	return ok && len(id) == 16 && strings.Trim(id, "0123456789abcdef") == ""
}

// isAsanaGID reports whether g has the form of a gid Asana gives: 1 to 32 digits.
func isAsanaGID(g string) bool { return len(g) <= 32 && digits([]byte(g)) }

// changesOf says in l what the approval it changes: its first fields, each with what it was
// and will be, in at most maxExcerpt characters; the summary it was kept with when its
// entries give no field.
func changesOf(l i18n.Lang, it readmodel.ApprovalListItem) string {
	var parts []string
	for _, c := range it.Changes {
		for _, f := range c.Fields {
			parts = append(parts, changeOf(l, f))
		}
	}
	if len(parts) == 0 {
		return line(it.Summary, maxExcerpt)
	}
	return line(strings.Join(parts, ", "), maxExcerpt)
}

func changeOf(l i18n.Lang, f readmodel.ApprovalChangeField) string {
	say := func(v any) string {
		switch v := v.(type) {
		case nil:
			return format.FieldValueShown(l, "", 0)
		case float64: // (not 1e+06)
			return strconv.FormatFloat(v, 'f', -1, 64)
		}
		return fmt.Sprint(v)
	}
	s := cmp.Or(format.FieldLabel(l, f.Name), f.Name) + " "
	if f.Before != nil && *f.Before != nil {
		s += say(*f.Before) + " "
	}
	if len(f.Append) > 0 {
		return s + "+ " + strings.Join(f.Append, " ")
	}
	return s + "→ " + say(f.After)
}

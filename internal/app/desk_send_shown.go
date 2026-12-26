package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// What a confirmation of a send to Asana showed is what is sent: the preview it was made
// from gives a fingerprint of what the store read (DeskSendPreview.Shown), and the send
// given it is let through only while the store reads the same, in the transaction that
// queues it. As GitHubSendPreview.Digest does for GitHub.
//
// The fingerprint is of the rows whole, with what is not sent blanked (sentTask ff.): a
// field added to a row counts until it is said here that it is not sent. What changes
// without the user or an agent changing what is sent (when it was changed, by whom, a
// name of Asana's a sync brought) must be blanked, or a send would be refused for nothing.

// ErrDeskSendChanged refuses a send of what a confirmation showed when it is not so any
// more: nothing was sent, and it is to be shown again.
var ErrDeskSendChanged = i18n.Errorf(tDeskSendChanged)

// ErrDeskSendLeft tells that something of a local project changed after it was shown,
// while its send was on its way: that was not sent, and stays for the next send.
var ErrDeskSendLeft = i18n.Errorf(tDeskSendLeft)

// DeskSendShown is the fingerprint of what a confirmation of a task's send showed.
type DeskSendShown struct {
	// the tasks and where they go, without the subtasks' local values and with them
	// (WithSubtaskFields), and the comments: only what is sent is compared
	tasks    map[bool]string
	comments string
}

// showSend is the fingerprint of plan, and of with: the same send with the subtasks' values.
func showSend(plan, with readmodel.DeskSendPlan) *DeskSendShown {
	return &DeskSendShown{tasks: map[bool]string{false: printTasks(plan, false), true: printTasks(with, false)},
		comments: printComments(plan.Comments)}
}

// check is readmodel.DeskSend.Check of a send of what s showed.
func (s *DeskSendShown) check(fields, comments bool) func(readmodel.DeskSendPlan) error {
	return func(p readmodel.DeskSendPlan) error {
		if printTasks(p, false) != s.tasks[fields] || comments && printComments(p.Comments) != s.comments {
			return ErrDeskSendChanged
		}
		return nil
	}
}

// fingerprint is a hash of v.
func fingerprint(v ...any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // (rows of strings and numbers, and JSON values as they were read)
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// printTasks is the fingerprint of what p sends but the comments. In a project, the
// section of its top-level task is part of it, and where it goes is not (the project is
// made by the send).
func printTasks(p readmodel.DeskSendPlan, inProject bool) string {
	tasks := make([]readmodel.DeskTaskRow, len(p.Tasks))
	for i, t := range p.Tasks {
		tasks[i] = sentTask(t, i == 0, inProject)
	}
	fields := make([]readmodel.DeskSentField, len(p.Fields))
	for i, f := range p.Fields {
		f.Field, f.Display, f.Text = "", "", false // (how it is shown: the gids and API say it)
		fields[i] = f
	}
	projects := make([]readmodel.DeskSubtaskProject, len(p.SubtaskProjects))
	for i, sp := range p.SubtaskProjects {
		sp.TaskName, sp.ProjectName = "", ""
		projects[i] = sp
	}
	if inProject {
		p.Target = readmodel.DeskSendTarget{}
	}
	return fingerprint(p.Target, tasks, fields, projects, sentDeps(p.Tasks, p.Deps))
}

// sentTask is t with only what a send of it sends: root is the task sent itself.
func sentTask(t readmodel.DeskTaskRow, root, inProject bool) readmodel.DeskTaskRow {
	t.ProjectGID, t.Position = "", 0
	if !root || !inProject {
		t.SectionGID = ""
	}
	if root {
		t.ParentGID = "" // (the target says where it goes)
	}
	t.ResourceSubtype = desk.SubtypeOf(t.ResourceSubtype)
	t.CompletedAt, t.CreatedAt, t.CreatedBy, t.ChangedAt, t.ChangedBy = "", "", "", "", ""
	t.SentTo, t.SentAt, t.SendTarget, t.SentValues = "", "", "", ""
	t.MaybeInAsanaSince, t.MaybePlace, t.ReturnedAt, t.MemoFor = "", "", "", ""
	t.Assignee, t.AssigneeBy, t.AssigneeAt = "", "", ""
	return t
}

// printComments is the fingerprint of cs: their words, and who wrote each (an agent's has
// the footer).
func printComments(cs []readmodel.DeskCommentRow) string {
	out := make([]readmodel.DeskCommentRow, len(cs))
	for i, c := range cs {
		c.CreatedAt, c.ChangedAt, c.SourceBy, c.ReplyWaivedAt = "", "", "", ""
		c.SentTo, c.MaybeInAsanaSince, c.SentAt, c.SentBy, c.ReturnedAt = "", "", "", "", ""
		out[i] = c
	}
	return fingerprint(out)
}

// sentDeps are the links of deps a send of tasks sends: both sides are among them.
func sentDeps(tasks []readmodel.DeskTaskRow, deps []readmodel.DeskDepRow) []readmodel.DeskDepRow {
	in := map[string]bool{}
	for _, t := range tasks {
		in[t.GID] = true
	}
	out := []readmodel.DeskDepRow{}
	for _, d := range deps {
		if in[d.TaskGID] && in[d.DependencyGID] {
			out = append(out, depPair(d))
		}
	}
	slices.SortFunc(out, func(a, b readmodel.DeskDepRow) int {
		return strings.Compare(a.TaskGID+" "+a.DependencyGID, b.TaskGID+" "+b.DependencyGID)
	})
	return out
}

// depPair is d without when it was made and by whom.
func depPair(d readmodel.DeskDepRow) readmodel.DeskDepRow {
	d.CreatedAt, d.CreatedBy = "", ""
	return d
}

// --- a project ---

// DeskProjectSendPreview is what the send of a local project sends, as the desk was at one
// moment: Tasks how many top-level tasks go, Comments how many comments they have, Links
// how many Asana tasks are listed in it by reference (LinksFound: those in the cache), and
// the words of [local] send_warn_words in it (CommentWarnWords: only in the comments).
// SentTo is the Asana project an earlier send made ("" none), where what is left goes.
type DeskProjectSendPreview struct {
	Name, SentTo      string
	Tasks, Comments   int
	Links, LinksFound int
	Deps              DeskSendDeps
	WarnWords         []WarnWord
	CommentWarnWords  []WarnWord
	Shown             *DeskProjectSendShown // for DeskSendProjectInput.Shown
}

// PreviewProjectSend is what SendProject of local project g would send, for the
// confirmation. It is a read only: whether the project or something in it is being sent is
// SendProject's to tell (ErrDeskProjectSending, ErrDeskProjectPending), not a reason to
// refuse here.
func (d *Desk) PreviewProjectSend(ctx context.Context, g string) (DeskProjectSendPreview, error) {
	var out DeskProjectSendPreview
	st, err := d.sendStore()
	if err != nil {
		return out, err
	}
	plan, err := st.DeskPlanProjectSend(ctx, g)
	if err != nil {
		return out, err
	}
	out = DeskProjectSendPreview{Name: plan.Name, SentTo: plan.SentTo, Tasks: len(plan.Tasks), Links: len(plan.Links), Shown: showProjectSend(plan)}
	for _, t := range plan.Tasks {
		out.Comments += len(t.Comments)
	}
	for _, l := range plan.Links {
		if !l.Missing {
			out.LinksFound++
		}
	}
	if out.Deps, err = d.sendDeps(ctx, projectTasks(plan), plan.Deps); err != nil {
		return out, err
	}
	out.WarnWords, out.CommentWarnWords, err = d.projectWarnWords(plan, false)
	return out, err
}

// projectTasks is every task plan sends.
func projectTasks(plan readmodel.DeskProjectSendPlan) []readmodel.DeskTaskRow {
	var out []readmodel.DeskTaskRow
	for _, t := range plan.Tasks {
		out = append(out, t.Tasks...)
	}
	return out
}

// DeskProjectSendShown is the fingerprint of what a confirmation of a local project's send
// showed. Its tasks are sent one by one after the project is made, so that each is
// compared on its own too.
type DeskProjectSendShown struct {
	head     string // of its name
	sections string
	tasks    []shownTask
	links    []string
	deps     []readmodel.DeskDepRow
	sentTo   string  // the Asana project it was made as already ("" none): where the rest goes
	team     *string // the gid of the team told (InTeam); nil: the send's
}

// InTeam is s with the team told to the user, by gid ("" none): the project is made in that
// one only (Issue #453). For a caller that finds the team again as it sends; one that sends
// to the very team it showed has no need of it. Not for a project told to be made already.
func (s DeskProjectSendShown) InTeam(gid string) *DeskProjectSendShown {
	s.team = &gid
	return &s
}

// shownTask is a top-level task of a project shown, with its subtasks.
type shownTask struct{ gid, tasks, comments string }

func showProjectSend(p readmodel.DeskProjectSendPlan) *DeskProjectSendShown {
	s := &DeskProjectSendShown{head: fingerprint(p.Name), sentTo: p.SentTo, sections: printSections(p.Sections), deps: sentDeps(projectTasks(p), p.Deps)}
	for _, t := range p.Tasks {
		s.tasks = append(s.tasks, shownTask{gid: t.Tasks[0].GID, tasks: printTasks(t, true), comments: printComments(t.Comments)})
	}
	for _, l := range p.Links {
		s.links = append(s.links, printLink(l))
	}
	return s
}

// printSections is the fingerprint of the sections a project is made with.
func printSections(ss []readmodel.DeskSectionRow) string {
	out := make([]readmodel.DeskSectionRow, len(ss))
	for i, s := range ss {
		s.ProjectGID, s.Position = "", 0 // (their order is the slice's)
		out[i] = s
	}
	return fingerprint(out)
}

// printLink is the fingerprint of an Asana task listed by reference as it is added to the
// project: which, and to the section of which name.
func printLink(l readmodel.DeskLinkRow) string {
	l.ProjectGID, l.SectionGID, l.Position, l.Name = "", "", 0, ""
	l.CreatedBy, l.CreatedAt, l.AsanaProjects = "", "", nil
	return fingerprint(l)
}

// check is the check of DeskClaimProjectSendShown: the whole project is as it was shown
// (nil for a send without a confirmation), and is made in the team it was shown with (team
// is the send's). A project made already by an earlier send (the same call again, or one
// for the tasks it could not send) has only a part of what was shown left: that is let
// through while all that is left is as it was shown (Issue #442), so that sending it again
// is the first send, not a refusal. It is to be where it was told: the very project shown
// as made already, or one in the team told (another entry point may have made it in another
// one since, Issue #458).
func (s *DeskProjectSendShown) check(team string, comments, links bool) func(readmodel.DeskProjectSendPlan) error {
	if s == nil {
		return nil
	}
	sameTask := func(a, b shownTask) bool {
		return a.gid == b.gid && a.tasks == b.tasks && (!comments || a.comments == b.comments)
	}
	told := team
	if s.team != nil {
		told = *s.team
	}
	return func(p readmodel.DeskProjectSendPlan) error {
		now := showProjectSend(p)
		same := now.head == s.head && now.sections == s.sections
		if p.SentTo == "" {
			same = same && s.sentTo == "" && inTeamTold(team, told) && slices.Equal(now.deps, s.deps) && (!links || slices.Equal(now.links, s.links)) &&
				slices.EqualFunc(now.tasks, s.tasks, sameTask)
		} else {
			if s.team != nil || s.sentTo != p.SentTo {
				same = same && inTeamTold(p.SentToTeam, told)
			}
			for _, d := range now.deps {
				same = same && slices.Contains(s.deps, d)
			}
			for _, l := range now.links {
				same = same && (!links || slices.Contains(s.links, l))
			}
			for _, t := range now.tasks {
				same = same && slices.ContainsFunc(s.tasks, func(shown shownTask) bool { return sameTask(t, shown) })
			}
		}
		if !same {
			return ErrDeskSendChanged
		}
		return nil
	}
}

// checkTask is readmodel.DeskSend.Check of the send of task g of the project: as it was
// shown, or left for the next send (one that was not shown at all too).
func (s *DeskProjectSendShown) checkTask(g string, comments bool) func(readmodel.DeskSendPlan) error {
	if s == nil {
		return nil
	}
	return func(p readmodel.DeskSendPlan) error {
		i := slices.IndexFunc(s.tasks, func(t shownTask) bool { return t.gid == g })
		if i < 0 || printTasks(p, true) != s.tasks[i].tasks || comments && printComments(p.Comments) != s.tasks[i].comments {
			return ErrDeskSendLeft
		}
		return nil
	}
}

// hasDep reports whether link d between two of its tasks was shown.
func (s *DeskProjectSendShown) hasDep(d readmodel.DeskDepRow) bool {
	return s == nil || slices.Contains(s.deps, depPair(d))
}

package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Sending local-only tasks and projects to Asana, and copying Asana tasks to the desk
// (Issue #99, design.md 3 章 send_to_asana・copy_to_local, 5 章 "上げる流れ" ff.). The store
// does each in one transaction (DeskSendTask, DeskCopyTask); here the destination is
// resolved, the Markdown converted (Text), and Asana is asked what only it can tell:
// whether something a send may have made is there (DeskChecker), and, for a project,
// creating it (DeskProjectAPI). The entry points push right after, as after any write
// (PushNow), which settles the desk too.

// DeskSendStore is the part of the store sending and copying need. *store.Store
// satisfies it.
type DeskSendStore interface {
	DeskSendTask(ctx context.Context, in readmodel.DeskSend, by string, now time.Time) (readmodel.DeskSendResult, error)
	DeskSendRows(ctx context.Context, g string, includeSubtasks bool) (readmodel.DeskRows, error)
	// Whether an agent may send the tasks (Issue #296): not one the user must check.
	DeskCheckAgentSend(ctx context.Context, by string, gids []string, subtasks bool, project string) error
	// The links between local-only tasks (Issue #296): queuing those a project's send made
	// both sides of (shown, nil for all: the ones the confirmation showed).
	DeskQueueShownDeps(ctx context.Context, gids []string, queued []readmodel.DeskDepRow, shown func(readmodel.DeskDepRow) bool,
		by string, now time.Time) ([]readmodel.DeskDepRow, error)
	// What sends would send, read at one moment: for a dry run and a confirmation.
	DeskPlanSends(ctx context.Context, ins ...readmodel.DeskSend) ([]readmodel.DeskSendPlan, error)
	DeskPlanProjectSend(ctx context.Context, g string) (readmodel.DeskProjectSendPlan, error)
	SettleDeskSends(ctx context.Context, now time.Time) (int, error)
	DeskMaybeSends(ctx context.Context) ([]readmodel.DeskMaybe, error)
	DeskSettleMaybe(ctx context.Context, g string, found readmodel.SentTask, by string, now time.Time) error

	// check (nil: none) is given what is sent as the right to send is taken: an error refuses.
	DeskClaimProjectSendShown(ctx context.Context, g string, check func(readmodel.DeskProjectSendPlan) error, by string, now time.Time) (readmodel.DeskProjectClaim, error)
	DeskRetryProjectSend(ctx context.Context, g string, since time.Time, by string, now time.Time) (bool, error)
	DeskProjectSendFailed(ctx context.Context, g string, since time.Time, unknown bool, by string, now time.Time) error
	DeskProjectSentWith(ctx context.Context, g, real string, keepLinks bool, by string, now time.Time) error
	// The Asana tasks listed in a local project by reference (Issue #313): read, and taken
	// off a project sent; one put in the Asana project too is added to it as any task is.
	DeskLinksOf(ctx context.Context, project string) ([]readmodel.DeskLinkRow, error)
	DeskDropProjectLinks(ctx context.Context, g string, tasks []string, by string, now time.Time) ([]readmodel.DeskLinkRow, error)
	SetProjectLocal(ctx context.Context, taskGID, projectGID, sectionGID string, add bool, now time.Time) error
	DeskClaimProjectSections(ctx context.Context, g string, by string, now time.Time) (token string, ok bool, err error)
	DeskProjectSectionsDone(ctx context.Context, g, token string, by string, now time.Time) error
	DeskProjectSendRows(ctx context.Context, g string) (sections []readmodel.DeskSectionRow, toSend, all []readmodel.DeskTaskRow, err error)

	DeskCopyTask(ctx context.Context, in readmodel.DeskCopy, by string, now time.Time) (readmodel.DeskCopied, error)

	// The Asana side, from the cache: where a send goes, and who sends it.
	ResolveProject(ctx context.Context, arg string) (string, error)
	ResolveSection(ctx context.Context, projectGID, arg string) (string, error)
	FirstSection(ctx context.Context, projectGID string) (string, error)
	DefaultWorkspace(ctx context.Context) (string, error)
	ResolveUser(ctx context.Context, arg string) (string, error)
	Me(ctx context.Context) (readmodel.UserRef, error)
	GetTask(ctx context.Context, gid string) (*readmodel.TaskDetail, error)
	TeamForNewProject(ctx context.Context, team string) (readmodel.TeamView, error)
}

// DeskChecker looks in Asana for a task a send may have made (*sync.Syncer satisfies it):
// its GID is "" when it is not there (the earliest of several, with Several, when more
// than one may be it); an error when that cannot be told yet.
type DeskChecker interface {
	FindSentTask(ctx context.Context, q readmodel.SentTaskQuery) (readmodel.SentTask, error)
}

// DeskProjectAPI is what sending a local project needs from Asana right away (*sync.Syncer
// satisfies it).
type DeskProjectAPI interface {
	// CreateProjectUnchecked creates the project; unknown reports a failure that may have
	// made it.
	CreateProjectUnchecked(ctx context.Context, name, teamGID string) (p *model.Project, unknown bool, err error)
	// FindProjectMadeSince finds the one project named name made since since (nil: none).
	FindProjectMadeSince(ctx context.Context, name string, since time.Time) (*model.Project, error)
	// EnsureSections returns the project's sections by name, made when missing (the
	// section Asana made with the project named as the first of them).
	EnsureSections(ctx context.Context, projectGID string, names []string) (map[string]string, error)
}

// DetailsFetcher fetches a task's details (subtasks, comments, attachments) from Asana
// into the cache (*sync.Syncer satisfies it).
type DetailsFetcher interface {
	FetchDetails(ctx context.Context, taskGID string) error
}

// sendStore is the store as sending needs it, or why the desk cannot be written.
func (d *Desk) sendStore() (DeskSendStore, error) {
	if err := d.ready(); err != nil {
		return nil, err
	}
	if d.Text == nil {
		return nil, errors.New("local-only (desk:) sends need the rich text conversion")
	}
	return d.Store, nil
}

// --- sending a task ---

// DeskSendInput is a local-only task to send to Asana (send_to_asana): GID, and where to,
// one of Project (an Asana project's gid or name; with Section, a name or gid of one of
// its sections, else its first one), Parent (an Asana task's gid) or MyTasks (in the
// default workspace, assigned to me). Nothing is guessed (design.md 3 章). IncludeSubtasks
// is true by default for the entry points; IncludeComments false. DryRun sends nothing and
// returns what would be sent.
type DeskSendInput struct {
	GID             string
	Project         string
	Section         string
	Parent          string
	MyTasks         bool
	IncludeSubtasks bool
	IncludeComments bool
	DryRun          bool
	// WithSubtaskFields sends the local values of the tasks that go as Asana subtasks too,
	// putting them in the project of those fields (Issue #151 段 4; by default they are kept
	// in the memo task).
	WithSubtaskFields bool
	// Shown (nil: not compared) is DeskSendPreview.Shown of the confirmation the user
	// answered: what is sent must still be that (else ErrDeskSendChanged, nothing sent).
	Shown *DeskSendShown
}

// DeskSendOutput is what Send did (readmodel.DeskSendResult), or with DryRun what it
// would do (DryRun set, nothing else).
type DeskSendOutput struct {
	readmodel.DeskSendResult
	DryRun *DeskSendPreview `json:"dry_run,omitempty"`
	// GitHub is a dry run of a send to GitHub (Issue #106 段 3).
	GitHub *GitHubSendPreview `json:"github_dry_run,omitempty"`
}

// DeskSendPreview is what a send would send: the tasks (it and its subtasks), and the
// comments, which are sent only with IncludeComments (CommentsSent) and stay on the desk
// otherwise, and the subtasks left out (without IncludeSubtasks).
type DeskSendPreview struct {
	Tasks        []DeskPreviewTask    `json:"tasks"`
	Comments     []DeskPreviewComment `json:"comments"`
	CommentsSent bool                 `json:"comments_sent"`
	KeptSubtasks []DeskPreviewTask    `json:"kept_subtasks,omitempty"`
	// The local values not sent, and the projects subtasks are put in to have theirs.
	DroppedFields   []readmodel.DeskDroppedField   `json:"dropped_fields,omitempty"`
	SubtaskProjects []readmodel.DeskSubtaskProject `json:"subtask_projects,omitempty"`
	// SubtaskFieldsKept is how many subtasks keep their values in the memo (without
	// WithSubtaskFields): they could be sent with it.
	SubtaskFieldsKept int `json:"subtask_fields_kept,omitempty"`
	// Links is how many Asana tasks a local project's send finds listed in it by
	// reference (Issue #313); LinksIncluded whether they go in the Asana project too
	// (else they are only taken off, nothing of them sent).
	Links         int  `json:"links,omitempty"`
	LinksIncluded bool `json:"links_included,omitempty"`
	// Team is the team a local project's Asana project would be made in (Issue #453): nil
	// for a task, in a workspace without teams, and for a project made already.
	Team *readmodel.TeamView `json:"team,omitempty"`
	DeskSendDeps
	// WarnWords are the words of [local] send_warn_words in what is sent (Issue #328);
	// CommentWarnWords those only in the comments that stay (without CommentsSent): for a
	// confirmation that offers to send them too.
	WarnWords        []WarnWord `json:"warn_words,omitempty"`
	CommentWarnWords []WarnWord `json:"-"`
	// For a confirmation: Target is where it goes; FieldProjects the projects the subtasks
	// would be put in if their local values were sent too, and FieldWarnWords the words only
	// in those values; Shown what the send is to be given (DeskSendInput.Shown). All of the
	// preview but KeptSubtasks is read at one moment.
	Target         readmodel.DeskSendTarget       `json:"-"`
	FieldProjects  []readmodel.DeskSubtaskProject `json:"-"`
	FieldWarnWords []WarnWord                     `json:"-"`
	Shown          *DeskSendShown                 `json:"-"`
}

// ProjectSendTeam is the team the send of local project g makes the Asana project in:
// team (a gid or name), else the only one there is (TeamForNewProject; its error for a
// team not found or not told apart). It is empty in a workspace without teams, and for a
// project an earlier send made already (sentTo, the Asana project): what is left goes
// there, so that no team is asked for (Issue #453). Before the first sync nothing is known
// of the teams: readmodel.ErrNoWorkspace, which a dry run tells rather than fails with.
func (d *Desk) ProjectSendTeam(ctx context.Context, g, team string) (t readmodel.TeamView, sentTo string, err error) {
	st, err := d.sendStore()
	if err != nil {
		return t, "", err
	}
	plan, err := st.DeskPlanProjectSend(ctx, g)
	if err != nil || plan.SentTo != "" {
		return t, plan.SentTo, err
	}
	if _, err := st.DefaultWorkspace(ctx); err != nil {
		return t, "", err
	}
	t, err = st.TeamForNewProject(ctx, team)
	return t, "", err
}

// ProjectSendLinks counts the Asana tasks listed in local project g by reference (Issue
// #313), for the confirmation and the dry run of its send: all of them, and those the
// cache has (the ones IncludeLinks adds to the new project; the others are taken off).
func (d *Desk) ProjectSendLinks(ctx context.Context, g string) (all, found int, err error) {
	if d == nil || d.Store == nil {
		return 0, 0, errNoDesk
	}
	links, err := d.Store.DeskLinksOf(ctx, g)
	for _, l := range links {
		if !l.Missing {
			found++
		}
	}
	return len(links), found, err
}

// DeskSendDeps is what a send to Asana does with the local assignees and links of the
// tasks it sends (Issue #296, design-send.md 6.3): Assignee is "not_sent" when one of
// them has one (it is not sent); the links whose two tasks are sent become Asana's
// dependencies, the others stay on the desk (Name: the other task's, not sent).
type DeskSendDeps struct {
	Assignee         string           `json:"assignee,omitempty"`
	DependenciesSent []DeskPreviewDep `json:"dependencies_sent,omitempty"`
	DependenciesKept []DeskPreviewDep `json:"dependencies_kept,omitempty"`
}

// AssigneeNotSent is DeskSendDeps.Assignee when a task sent has a local assignee.
const AssigneeNotSent = "not_sent"

// DeskPreviewDep is a link of a send's dry run: Task waits on Dependency.
type DeskPreviewDep struct {
	Task       string `json:"task"`
	Dependency string `json:"dependency"`
	Name       string `json:"name,omitempty"`
}

// sendDeps is DeskSendDeps of a send of the local-only tasks tasks, together (one send:
// a task with its subtasks, or a project's tasks), links those any of them is a side of.
func (d *Desk) sendDeps(ctx context.Context, tasks []readmodel.DeskTaskRow, links []readmodel.DeskDepRow) (DeskSendDeps, error) {
	var out DeskSendDeps
	in := map[string]bool{}
	for _, t := range tasks {
		in[t.GID] = true
		if t.Assignee != "" {
			out.Assignee = AssigneeNotSent
		}
	}
	for _, l := range links {
		p := DeskPreviewDep{Task: l.TaskGID, Dependency: l.DependencyGID}
		if in[l.TaskGID] && in[l.DependencyGID] {
			out.DependenciesSent = append(out.DependenciesSent, p)
			continue
		}
		other := l.DependencyGID // the task left on the desk: its name is said
		if in[other] {
			other = l.TaskGID
		}
		t, err := d.Store.DeskTaskRecord(ctx, other)
		if errors.Is(err, readmodel.ErrNotFound) {
			continue // (gone: not counted)
		}
		if err != nil {
			return out, err
		}
		p.Name = desk.DepName(t.Name)
		out.DependenciesKept = append(out.DependenciesKept, p)
	}
	return out, nil
}

// ProjectSendDeps is sendDeps of local project g's send: every task of it still on the
// desk.
func (d *Desk) ProjectSendDeps(ctx context.Context, g string) (DeskSendDeps, error) {
	st, err := d.sendStore()
	if err != nil {
		return DeskSendDeps{}, err
	}
	plan, err := st.DeskPlanProjectSend(ctx, g)
	if err != nil {
		return DeskSendDeps{}, err
	}
	return d.sendDeps(ctx, projectTasks(plan), plan.Deps)
}

// DeskPreviewTask is a task of a send's dry run.
type DeskPreviewTask struct {
	GID  string `json:"gid"`
	Name string `json:"name"`
	// ResourceSubtype is the kind it is created as in Asana (Issue #293): default_task or
	// milestone, always set by DeskPreviewOf; "" (left out) on a GitHub checklist.
	ResourceSubtype string `json:"resource_subtype,omitempty"`
}

// DeskPreviewOf is a local-only task (gid g, name, kind subtype) as a dry run of a send
// to Asana shows it: every path that sends to Asana makes its rows with it.
func DeskPreviewOf(g, name, subtype string) DeskPreviewTask {
	return DeskPreviewTask{GID: g, Name: name, ResourceSubtype: desk.SubtypeOf(subtype)}
}

// DeskPreviewComment is a comment of a send's dry run: its first characters
// (desk.CommentHead).
type DeskPreviewComment struct {
	GID     string `json:"gid"`
	TaskGID string `json:"task_gid"`
	Head    string `json:"head"`
}

// ErrSendTarget refuses a send without exactly one destination.
var ErrSendTarget = worded(nil, i18n.Errorf(tSendTarget),
	"send_to_asana needs project, parent or my_tasks (get_context shows the repository's project)")

// ErrSendPlaceGone refuses a send without a destination of a task placed on Asana when
// where it is placed is not in the cache (design 3 章: not sent to another account's task).
var ErrSendPlaceGone = worded(nil, i18n.Errorf(tSendPlaceGone),
	"send_to_asana: where the task is placed is not in the cache; give project, parent or my_tasks")

// Send sends local-only task in.GID to Asana (design.md 5 章 "上げる流れ"): it and its
// subtasks are queued as Asana tasks in one write, and the desk records where they went;
// the caller then pushes (PushNow), which sends them at once when online. Sending it
// again returns the first send (Already). A task that may be in Asana already (an earlier
// send came back without knowing) is checked first with check (nil: offline); while that
// cannot be told, it is refused with readmodel.ErrDeskMaybeInAsana.
func (d *Desk) Send(ctx context.Context, in DeskSendInput, check DeskChecker) (DeskSendOutput, error) {
	if !isDesk(in.GID) {
		return DeskSendOutput{}, fmt.Errorf("send_to_asana needs a local-only (desk:) task, not %q", in.GID)
	}
	return d.SendTo(ctx, SendInput{From: in.GID, To: gid.PlaceAsana,
		Target: DeskAsanaTarget{Project: in.Project, Section: in.Section, Parent: in.Parent, MyTasks: in.MyTasks,
			WithSubtaskFields: in.WithSubtaskFields, Shown: in.Shown},
		Comments: in.IncludeComments, Subtasks: in.IncludeSubtasks, DryRun: in.DryRun}, check)
}

// sendToAsana is Send, by way of SendTo (the desk → Asana sender).
func (d *Desk) sendToAsana(ctx context.Context, in DeskSendInput, check DeskChecker) (DeskSendOutput, error) {
	st, err := d.sendStore()
	if err != nil {
		return DeskSendOutput{}, err
	}
	if !isDesk(in.GID) {
		return DeskSendOutput{}, fmt.Errorf("send_to_asana needs a local-only (desk:) task, not %q", in.GID)
	}
	rec, err := d.Store.DeskTaskRecord(ctx, in.GID)
	if err != nil {
		return DeskSendOutput{}, err
	}
	settled := false
	// One maybe on GitHub is the store's to refuse (or to let go when its project is gone).
	if rec.SentTo == "" && rec.MaybeInAsanaSince != "" && !in.DryRun && !readmodel.SendTargetOnGitHub(rec.SendTarget) {
		if check != nil { // look for it first
			if _, err := d.Settle(ctx, check); err != nil {
				return DeskSendOutput{}, err
			}
			settled = true
			if rec, err = d.Store.DeskTaskRecord(ctx, in.GID); err != nil {
				return DeskSendOutput{}, err
			}
		}
		if rec.SentTo == "" && rec.MaybeInAsanaSince != "" {
			return DeskSendOutput{}, fmt.Errorf("task %s: %w", in.GID, readmodel.ErrDeskMaybeInAsana)
		}
	}
	asked := in
	comment := d.sentComment()
	for try := 1; ; try++ {
		in = asked
		var target readmodel.DeskSendTarget
		var placedAt *readmodel.DeskSendPlace
		if rec.SentTo == "" { // sent before: the store returns that send, wherever this was to go
			if in, placedAt, err = d.placedTarget(ctx, st, in, rec); err != nil {
				return DeskSendOutput{}, err
			}
			if target, err = d.sendTarget(ctx, st, in); err != nil {
				return DeskSendOutput{}, err
			}
		}
		send := readmodel.DeskSend{TaskGID: in.GID, Target: target, IncludeSubtasks: in.IncludeSubtasks,
			IncludeComments: in.IncludeComments, WithSubtaskFields: in.WithSubtaskFields, PlacedAt: placedAt,
			TaskNotes: d.Text.TaskNotes, Comment: comment}
		if in.DryRun {
			return d.preview(ctx, st, in, send)
		}
		if in.Shown != nil {
			send.Check = in.Shown.check(in.WithSubtaskFields, in.IncludeComments)
		}
		if in.IncludeComments {
			if me, err := st.Me(ctx); err == nil {
				send.Author = me
			}
		}
		res, err := st.DeskSendTask(ctx, send, d.By, d.Clock())
		if errors.Is(err, readmodel.ErrDeskMaybeInAsana) && check != nil && !settled {
			// one of its subtasks may be in Asana: look for it, then try once more
			settled = true
			if _, serr := d.Settle(ctx, check); serr != nil {
				return DeskSendOutput{}, serr
			}
			res, err = st.DeskSendTask(ctx, send, d.By, d.Clock())
		}
		if errors.Is(err, readmodel.ErrDeskPlaceChanged) && try < maxPlaceTries {
			// moved while its destination was taken from where it was (Issue #157): take it
			// again from where it is now
			if rec, err = d.Store.DeskTaskRecord(ctx, in.GID); err != nil {
				return DeskSendOutput{}, err
			}
			continue
		}
		if err != nil {
			return DeskSendOutput{}, err
		}
		return DeskSendOutput{DeskSendResult: res}, nil
	}
}

// maxPlaceTries is how many times Send takes the destination of a task placed on Asana
// from where it is placed when it keeps being moved meanwhile (readmodel.ErrDeskPlaceChanged).
const maxPlaceTries = 3

// isPlacedRow reports whether desk task t is placed on Asana (in an Asana project, or
// under an Asana task), as the store's isPlacedRoot.
func isPlacedRow(t readmodel.DeskTaskRow) bool {
	return t.ProjectGID == "" || desk.IsAnchor(t.ProjectGID)
}

// placedTarget gives in, without a destination, of task rec placed on Asana (Issue #151
// 段 4) where it is placed: the Asana project and section of a top-level task, the Asana
// task a subtask hangs on. Refused when that is not in the cache any more. placedAt is
// where rec was placed then (nil when in gives the destination): the store sends it only
// while it is still there (Issue #157).
func (d *Desk) placedTarget(ctx context.Context, st DeskSendStore, in DeskSendInput, rec readmodel.DeskTaskRow) (_ DeskSendInput, placedAt *readmodel.DeskSendPlace, _ error) {
	if in.Project != "" || in.Parent != "" || in.MyTasks || in.Section != "" { // (a section alone is refused as before)
		return in, nil, nil
	}
	switch {
	case rec.ParentGID == "" && desk.IsAnchor(rec.ProjectGID):
		if _, err := st.ResolveSection(ctx, rec.ProjectGID, rec.SectionGID); err != nil || rec.SectionGID == "" {
			return in, nil, ErrSendPlaceGone
		}
		in.Project, in.Section = rec.ProjectGID, rec.SectionGID
	case desk.IsAnchor(rec.ParentGID):
		if t, err := st.GetTask(ctx, rec.ParentGID); err != nil || t == nil {
			return in, nil, ErrSendPlaceGone
		}
		in.Parent = rec.ParentGID
	default:
		return in, nil, nil
	}
	return in, &readmodel.DeskSendPlace{Project: rec.ProjectGID, Section: rec.SectionGID, Parent: rec.ParentGID}, nil
}

// sendTarget resolves where in sends to, in the cache.
func (d *Desk) sendTarget(ctx context.Context, st DeskSendStore, in DeskSendInput) (readmodel.DeskSendTarget, error) {
	var t readmodel.DeskSendTarget
	n := 0
	for _, set := range []bool{in.Project != "", in.Parent != "", in.MyTasks} {
		if set {
			n++
		}
	}
	if n != 1 {
		return t, ErrSendTarget
	}
	if in.Section != "" && in.Project == "" {
		return t, worded(nil, i18n.Errorf(tSendSectionNeeds), "send_to_asana: section needs project")
	}
	var err error
	switch {
	case in.Project != "":
		if isDesk(in.Project) {
			return t, deskCross(i18n.Errorf(tSendLocalProject, in.Project),
				"send_to_asana: project %s is local-only; send it to an Asana project (or send the local project itself)", in.Project)
		}
		if t.Project, err = st.ResolveProject(ctx, in.Project); err != nil {
			return t, err
		}
		if in.Section != "" {
			t.Section, err = st.ResolveSection(ctx, t.Project, in.Section)
		} else {
			t.Section, err = st.FirstSection(ctx, t.Project)
		}
		if err != nil {
			return t, err
		}
	case in.Parent != "":
		if isDesk(in.Parent) {
			return t, deskCross(i18n.Errorf(tSendLocalParent, in.Parent),
				"send_to_asana: parent %s is local-only; use set_parent to put it under a local-only task", in.Parent)
		}
		t.Parent = in.Parent
	default:
		t.MyTasks = true
		if t.Workspace, err = st.DefaultWorkspace(ctx); err != nil {
			return t, worded(err, i18n.Errorf(tSendNoWorkspace, err),
				fmt.Sprintf("send_to_asana: my_tasks needs the default workspace (log in and sync first): %v", err))
		}
		if t.Assignee, err = st.ResolveUser(ctx, "me"); err != nil {
			return t, worded(err, i18n.Errorf(tSendNoMe, err),
				fmt.Sprintf("send_to_asana: my_tasks needs who you are in Asana (log in and sync first): %v", err))
		}
	}
	return t, nil
}

// preview is Send's dry run: what it would send, from the desk as it is.
func (d *Desk) preview(ctx context.Context, st DeskSendStore, in DeskSendInput, send readmodel.DeskSend) (DeskSendOutput, error) {
	// as asked, without the subtasks' local values, and with them
	without, with := send, send
	without.WithSubtaskFields, with.WithSubtaskFields = false, true
	plans, err := st.DeskPlanSends(ctx, send, without, with)
	if err != nil {
		return DeskSendOutput{}, err
	}
	rows := plans[0]
	// a dry run says what the send would refuse (Issue #296, design.md 4.2)
	if err := st.DeskCheckAgentSend(ctx, d.By, taskGIDsOf(rows.Tasks), false, ""); err != nil {
		return DeskSendOutput{}, err
	}
	p := &DeskSendPreview{Tasks: []DeskPreviewTask{}, Comments: []DeskPreviewComment{}, CommentsSent: in.IncludeComments,
		DroppedFields: rows.DroppedFields, SubtaskProjects: rows.SubtaskProjects,
		Target: rows.Target, FieldProjects: plans[2].SubtaskProjects, Shown: showSend(plans[1], plans[2])}
	kept := map[string]bool{}
	for _, f := range p.DroppedFields {
		if f.Reason == desk.DroppedSubtask {
			kept[f.TaskGID] = true
		}
	}
	p.SubtaskFieldsKept = len(kept)
	if len(rows.Tasks) > 0 && isPlacedRow(rows.Tasks[0]) {
		in.IncludeSubtasks = true // (the store sends a placed task with its subtasks)
	}
	for _, t := range rows.Tasks {
		p.Tasks = append(p.Tasks, DeskPreviewOf(t.GID, t.Name, t.ResourceSubtype))
	}
	if p.DeskSendDeps, err = d.sendDeps(ctx, rows.Tasks, rows.Deps); err != nil { // (Issue #296)
		return DeskSendOutput{}, err
	}
	for _, c := range rows.Comments {
		p.Comments = append(p.Comments, DeskPreviewComment{GID: c.GID, TaskGID: c.TaskGID, Head: desk.CommentHead(c.TextMD)})
	}
	words, err := d.sendWarnWords()
	if err != nil {
		return DeskSendOutput{}, err
	}
	if len(words) > 0 {
		texts := func(plan readmodel.DeskSendPlan) []warnText {
			out := d.taskWarnTexts(plan.Tasks, false)
			for _, f := range plan.Fields {
				if f.Text {
					out = append(out, warnText{WarnInField, f.Field, f.Display})
				}
			}
			return out
		}
		p.WarnWords, p.CommentWarnWords = d.warnWords(words, texts(rows), d.commentWarnTexts(rows.Comments, rows.Tasks, false), in.IncludeComments)
		all, _ := d.warnWords(words, texts(plans[2]), nil, false)
		for _, w := range all {
			if !slices.ContainsFunc(p.WarnWords, func(o WarnWord) bool { return o.Word == w.Word }) {
				p.FieldWarnWords = append(p.FieldWarnWords, w)
			}
		}
	}
	if !in.IncludeSubtasks {
		subs, err := st.DeskSendRows(ctx, in.GID, true)
		if err != nil {
			return DeskSendOutput{}, err
		}
		for _, t := range subs.Tasks[1:] {
			if t.ParentGID == in.GID {
				p.KeptSubtasks = append(p.KeptSubtasks, DeskPreviewOf(t.GID, t.Name, t.ResourceSubtype))
			}
		}
	}
	return DeskSendOutput{DryRun: p}, nil
}

// --- settling ---

// Settle puts the desk right after a push (design.md 5 章 "片付けの見回り", "Asana にある
// かもしれないとき"): what an older process sent is re-pointed (SettleDeskSends), and with
// check (online) each task that may be in Asana is looked for there, a subtask after its
// parent: found, it becomes a mark of it (what changed on the desk since it came back moves
// to its memo task); not found, it is simply local again; not known, it stays for the next
// sync. It returns how many it settled. Its rows have no lane (Issue #315, design 4.3):
// it settles what any entry point sent before, not a write of the one that calls it.
func (d *Desk) Settle(ctx context.Context, check DeskChecker) (int, error) {
	if d == nil || d.Store == nil {
		return 0, nil
	}
	ctx = desk.WithLane(ctx, "")
	st := d.Store
	by := d.By
	if by == "" {
		by = desk.BySystem
	}
	n, err := st.SettleDeskSends(ctx, d.Clock())
	if err != nil || check == nil {
		return n, err
	}
	tried := map[string]bool{}
	// Asana tasks found as one desk task in this round are no other's (Issue #118):
	// DeskMaybeSends listed what was taken before the round began.
	var got []string
	for round := 0; round < 8; round++ { // parents first, then their subtasks
		ms, err := st.DeskMaybeSends(ctx)
		if err != nil {
			return n, err
		}
		changed := false
		for _, m := range ms {
			if tried[m.GID] {
				continue
			}
			tried[m.GID] = true
			var found readmodel.SentTask
			if !m.Clear {
				q := m.Query
				q.Taken = append(append([]string(nil), q.Taken...), got...)
				f, err := check.FindSentTask(ctx, q)
				if err != nil {
					continue // not known: the mark stays for the next sync
				}
				found = f
			}
			err := st.DeskSettleMaybe(ctx, m.GID, found, by, d.Clock())
			if errors.Is(err, readmodel.ErrDeskSentTaken) {
				continue // another desk task was settled as it meanwhile: look again next sync
			}
			if err != nil {
				return n, err
			}
			if found.GID != "" {
				got = append(got, found.GID)
			}
			n++
			changed = true
		}
		if !changed {
			break
		}
	}
	if cc, ok := check.(DeskCommentChecker); ok { // the thread comments that may be in Asana (段 4)
		m, err := d.settleComments(ctx, cc, by)
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// --- sending a project ---

// DeskSendProjectInput is a local project to send to Asana: GID, Team (the gid of the
// team to create it in, "" for none) and whether its tasks' comments go too.
type DeskSendProjectInput struct {
	GID             string
	Team            string
	IncludeComments bool
	// IncludeLinks puts the Asana tasks listed in it by reference in the Asana project
	// too, in the section of the same name (Issue #313, 決めたこと 1 (b)); otherwise they
	// are only taken off.
	IncludeLinks bool
	// Shown (nil: not compared) is DeskProjectSendPreview.Shown of the confirmation the
	// user answered: the project must still be that (else ErrDeskSendChanged, nothing made
	// or sent). What changes once the project is made is left for the next send
	// (ErrDeskSendLeft).
	Shown *DeskProjectSendShown
}

// DeskSendProjectOutput is what SendProject did: the Asana project, where each task went,
// what stayed on the desk, and how many of the project's tasks are sent ("3/12").
type DeskSendProjectOutput struct {
	ProjectGID string               `json:"project_gid"`
	Moved      []readmodel.DeskMove `json:"moved"`
	KeptLocal  []string             `json:"kept_local"`
	Progress   string               `json:"progress"`
	// DependenciesSent are the links between its tasks sent as Asana's dependencies.
	DependenciesSent []readmodel.DeskDepRow `json:"dependencies_sent,omitempty"`
	// LinksAdded are the Asana tasks listed in it by reference that were put in the Asana
	// project (IncludeLinks; queued, to push with the moved tasks); LinksDropped how many
	// were taken off without that, not being in the cache (Issue #313).
	LinksAdded   []string `json:"links_added,omitempty"`
	LinksDropped int      `json:"links_dropped,omitempty"`
}

// ErrDeskProjectPending reports a local project whose creation in Asana has an unknown
// result: it is looked for again on the next try, and created again only once it was
// looked for enough and long enough (desk.ProjectChecksBeforeRetry, desk.ProjectRetryAfter).
var ErrDeskProjectPending = i18n.Errorf(tDeskPrjPending)

// ErrDeskProjectSending reports a local project another call is sending right now.
var ErrDeskProjectSending = i18n.Errorf(tDeskPrjSending)

// CheckAgentSendProject reports whether d's writer may send local project g's tasks to
// Asana (Issue #296): an agent may not send one the user must check. A dry run of the
// project's send says it too.
func (d *Desk) CheckAgentSendProject(ctx context.Context, g string) error {
	st, err := d.sendStore()
	if err != nil {
		return err
	}
	return st.DeskCheckAgentSend(ctx, d.By, nil, false, g)
}

// taskGIDsOf is the gids of ts.
func taskGIDsOf(ts []readmodel.DeskTaskRow) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.GID
	}
	return out
}

// SendProject sends local project in.GID to Asana (design.md 5 章 "手元のプロジェクトを上げる
// 流れ"; online only, api): the right to create it is taken first (one call creates it, the
// others are told it is in progress), it is created (looked for, when the answer was
// lost), its sections are made by name, and its tasks are sent one by one as Send does.
// Sending it again goes on where it stopped. The caller pushes afterwards.
func (d *Desk) SendProject(ctx context.Context, in DeskSendProjectInput, api DeskProjectAPI) (DeskSendProjectOutput, error) {
	out := DeskSendProjectOutput{Moved: []readmodel.DeskMove{}, KeptLocal: []string{}}
	st, err := d.sendStore()
	if err != nil {
		return out, err
	}
	if !isDesk(in.GID) {
		return out, fmt.Errorf("send_to_asana needs a local-only (desk:) project, not %q", in.GID)
	}
	if api == nil {
		return out, errors.New("sending a local-only project needs Asana: offline")
	}
	// before the project is made in Asana: an agent may not send a task the user must
	// check (Issue #296, design.md 4.2); each task's send checks it again
	if err := d.CheckAgentSendProject(ctx, in.GID); err != nil {
		return out, err
	}
	now := d.Clock()
	claim, err := st.DeskClaimProjectSendShown(ctx, in.GID, in.Shown.check(in.Team, in.IncludeComments, in.IncludeLinks), d.By, now)
	if err != nil {
		return out, err
	}
	real := claim.SentTo
	switch {
	case real != "":
	case claim.InProgress:
		return out, ErrDeskProjectSending
	case claim.Claimed:
		if real, err = d.createProject(ctx, st, api, in, claim.Name, claim.Since); err != nil {
			return out, err
		}
	default: // unknown: look for it first
		p, err := api.FindProjectMadeSince(ctx, claim.Name, claim.Since)
		if err != nil {
			return out, fmt.Errorf("%w (%v)", ErrDeskProjectPending, err)
		}
		if p != nil {
			if err := d.takeFoundProject(ctx, st, in, p); err != nil {
				return out, err
			}
			real = p.GID
			break
		}
		if err := st.DeskProjectSendFailed(ctx, in.GID, claim.Since, true, d.By, d.Clock()); err != nil {
			return out, err
		}
		if claim.Checks+1 < desk.ProjectChecksBeforeRetry || now.Sub(claim.Since) < desk.ProjectRetryAfter {
			return out, ErrDeskProjectPending
		}
		// Looked for enough, long enough after: it was not made. Create it again (one call).
		won, err := st.DeskRetryProjectSend(ctx, in.GID, claim.Since, d.By, now)
		if err != nil {
			return out, err
		}
		if !won {
			return out, ErrDeskProjectSending
		}
		if real, err = d.createProject(withProjectNotMade(ctx), st, api, in, claim.Name, now); err != nil {
			return out, err
		}
	}
	out.ProjectGID = real
	// (its sections and references are as they were shown: the desk refuses to change those
	// of a project being sent; its tasks may change until each is sent)
	sections, toSend, _, err := st.DeskProjectSendRows(ctx, in.GID)
	if err != nil {
		return out, err
	}
	names := make([]string, len(sections))
	nameOf := map[string]string{}
	for i, s := range sections {
		names[i], nameOf[s.GID] = s.Name, s.Name
	}
	// One call makes the sections at a time (two processes sending it at once would both
	// make the missing ones).
	token, ok, err := st.DeskClaimProjectSections(ctx, in.GID, d.By, d.Clock())
	if err != nil {
		return out, err
	}
	if !ok {
		return out, ErrDeskProjectSending
	}
	secs, err := api.EnsureSections(ctx, real, names)
	if derr := st.DeskProjectSectionsDone(ctx, in.GID, token, d.By, d.Clock()); err == nil {
		err = derr
	}
	if err != nil {
		return out, err
	}
	var firstErr error
	comment := d.sentComment()
	var sent []string
	var queued []readmodel.DeskDepRow
	for _, t := range toSend {
		res, err := st.DeskSendTask(ctx, readmodel.DeskSend{TaskGID: t.GID,
			Target:          readmodel.DeskSendTarget{Project: real, Section: secs[nameOf[t.SectionGID]]},
			IncludeSubtasks: true, IncludeComments: in.IncludeComments, Check: in.Shown.checkTask(t.GID, in.IncludeComments),
			TaskNotes: d.Text.TaskNotes, Comment: comment, Author: d.author(ctx, st, in.IncludeComments)}, d.By, d.Clock())
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("task %s (%s): %w", t.GID, t.Name, err)
			}
			continue
		}
		out.Moved = append(out.Moved, res.Moved...)
		out.KeptLocal = append(out.KeptLocal, res.KeptLocal...)
		if !res.Already {
			for _, m := range res.Moved {
				sent = append(sent, m.From)
			}
			queued = append(queued, res.DependenciesSent...)
		}
	}
	// the links between tasks of this send that their own sends could not queue (the
	// other side was not sent yet): Asana's dependencies too (Issue #296, design-send.md 6.2)
	more, err := st.DeskQueueShownDeps(ctx, sent, queued, in.Shown.hasDep, d.By, d.Clock())
	if err != nil {
		return out, err
	}
	out.DependenciesSent = append(queued, more...)
	if err := d.sendLinks(ctx, st, in, real, secs, &out); err != nil && firstErr == nil {
		firstErr = err
	}
	_, _, all, err := st.DeskProjectSendRows(ctx, in.GID)
	if err != nil {
		return out, err
	}
	done := 0
	for _, t := range all {
		if t.SentTo != "" {
			done++
		}
	}
	out.Progress = fmt.Sprintf("%d/%d", done, len(all))
	return out, firstErr
}

// sendLinks settles the Asana tasks listed in local project in.GID by reference, now sent
// as Asana project real (Issue #313, design.md 8 章): with in.IncludeLinks each one in the
// cache is added to real, in the section of the same name (secs; the first one when it has
// none), as any change to the task is (the outbox, or an approval); then they are taken off
// the project. One that could not be added stays, for the send to be run again; one not in
// the cache is taken off without being added (LinksDropped). Without in.IncludeLinks the
// project's send took them off already (DeskProjectSentWith); any left from an earlier send
// that kept them are taken off now.
func (d *Desk) sendLinks(ctx context.Context, st DeskSendStore, in DeskSendProjectInput, real string, secs map[string]string,
	out *DeskSendProjectOutput) error {
	links, err := st.DeskLinksOf(ctx, in.GID)
	if err != nil || len(links) == 0 {
		return err
	}
	var off []string
	var firstErr error
	for _, l := range links {
		if !in.IncludeLinks || l.Missing {
			off = append(off, l.TaskGID)
			if in.IncludeLinks {
				out.LinksDropped++
			}
			continue
		}
		if err := st.SetProjectLocal(ctx, l.TaskGID, real, secs[l.SectionName], true, d.Clock()); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("task %s (%s): %w", l.TaskGID, l.Name, err)
			}
			continue
		}
		off = append(off, l.TaskGID)
		out.LinksAdded = append(out.LinksAdded, l.TaskGID)
	}
	if len(off) > 0 {
		if _, err := st.DeskDropProjectLinks(ctx, in.GID, off, d.By, d.Clock()); err != nil {
			return err
		}
	}
	return firstErr
}

// sentComment is readmodel.DeskSend.Comment for the comments sent with a task
// (include_comments, Issue #248 design.md 3.3): one an agent wrote ends with the settings'
// footer, with its writer's name in "{by}" (whoever sends it); a person's is converted as
// it is. The settings are read once, at the first agent's comment: unread, the send is
// refused. A comment with nothing but the footer goes as it is (not stopping the send).
func (d *Desk) sentComment() func(md, by string) (string, string, error) {
	var raw string
	var rerr error
	read := false
	return func(md, by string) (string, string, error) {
		if d.AgentFooter == nil || !desk.IsAI(by) {
			h, p := d.Text.Comment(md)
			return h, p, nil
		}
		if !read {
			raw, rerr = d.AgentFooter()
			read = true
		}
		if rerr != nil {
			return "", "", footerUnread(rerr)
		}
		h, p, err := footedComment(d.Text, md, footerLine(raw, by))
		if errors.Is(err, errCommentEmpty) {
			h, p = d.Text.Comment(md)
			return h, p, nil
		}
		return h, p, err
	}
}

// author is who the comments sent are shown as until Asana answers (with comments only).
func (d *Desk) author(ctx context.Context, st DeskSendStore, comments bool) readmodel.UserRef {
	if !comments {
		return readmodel.UserRef{}
	}
	me, _ := st.Me(ctx)
	return me
}

// projectNotMadeKey marks the context of a project creation tried again because the one
// before it, whose result was not known, was looked for enough without being found.
type projectNotMadeKey struct{}

func withProjectNotMade(ctx context.Context) context.Context {
	return context.WithValue(ctx, projectNotMadeKey{}, true)
}

// ProjectNotMadeBefore reports whether ctx is that of a project creation tried again
// after the earlier one, whose result was not known, was looked for in Asana enough
// without being found: it was not made (the record says so, Issue #202).
func ProjectNotMadeBefore(ctx context.Context) bool {
	v, _ := ctx.Value(projectNotMadeKey{}).(bool)
	return v
}

// inTeamTold reports whether an Asana project of team got is in the team a send told
// (gids). got is "" when Asana did not say, or for a project without a team: that is the
// team told only when none was told (a workspace without teams).
func inTeamTold(got, told string) bool { return got == told }

// takeFoundProject records p, found in Asana after a creation of local project in.GID whose
// answer was lost, as what it was made as. It may be in another team than in tells (Issue
// #453, #458): it is kept as the project's, but nothing goes there until that is told
// (ErrDeskSendChanged). The references stay then: whether they go too is the next send's
// to say.
func (d *Desk) takeFoundProject(ctx context.Context, st DeskSendStore, in DeskSendProjectInput, p *model.Project) error {
	var team model.Ref
	if p.Team != nil {
		team = *p.Team
	}
	same := inTeamTold(team.GID, in.Team)
	if err := st.DeskProjectSentWith(ctx, in.GID, p.GID, in.IncludeLinks || !same, d.By, d.Clock()); err != nil {
		return err
	}
	switch {
	case same:
		return nil
	case team.GID == "":
		return i18n.Errorf(tDeskPrjNoTeamSaid, p.GID, ErrDeskSendChanged)
	}
	return i18n.Errorf(tDeskPrjOtherTeam, p.GID, termsafe.String(team.Name), ErrDeskSendChanged)
}

// createProject creates local project g in Asana, claimed at since: when the answer is
// lost it is looked for (since since; takeFoundProject); not found, the claim stays, to
// look again later.
func (d *Desk) createProject(ctx context.Context, st DeskSendStore, api DeskProjectAPI, in DeskSendProjectInput, name string, since time.Time) (string, error) {
	p, unknown, err := api.CreateProjectUnchecked(ctx, name, in.Team)
	if err != nil && unknown {
		if found, ferr := api.FindProjectMadeSince(ctx, name, since); ferr == nil && found != nil {
			if err := d.takeFoundProject(ctx, st, in, found); err != nil {
				return "", err
			}
			return found.GID, nil
		}
	}
	if err != nil {
		if ferr := st.DeskProjectSendFailed(ctx, in.GID, since, unknown, d.By, d.Clock()); ferr != nil {
			return "", ferr
		}
		if unknown {
			return "", fmt.Errorf("%w (%v)", ErrDeskProjectPending, err)
		}
		return "", fmt.Errorf("sending a local-only project needs Asana: %w", err)
	}
	if err := st.DeskProjectSentWith(ctx, in.GID, p.GID, in.IncludeLinks, d.By, d.Clock()); err != nil {
		return "", err
	}
	return p.GID, nil
}

// --- copying and moving to the desk ---

// DeskCopyInput is an Asana task to copy to the desk (copy_to_local): GID, and where to,
// Project (a local project's gid or name, among the local ones only) and Section (one of
// its sections), or with neither the default project (作業メモ). IncludeSubtasks and
// IncludeComments are true by default for the entry points.
type DeskCopyInput struct {
	GID             string
	Project         string
	Section         string
	IncludeSubtasks bool
	IncludeComments bool
}

// Copy copies an Asana task (as the cache has it) to the desk, in one write; Asana is not
// changed. Dropped lists what the desk cannot hold of it.
func (d *Desk) Copy(ctx context.Context, in DeskCopyInput) (readmodel.DeskCopied, error) {
	return d.copyTask(ctx, in, false)
}

// MoveFromAsana is Copy that also deletes the Asana task (its delete queued in the same
// write, as delete_task does; the caller pushes). It is for the TUI and the CLI only. The
// task's details are fetched from Asana first (fetch; nil when offline), with its
// subtasks', so that nothing the cache did not have goes with the delete; when they cannot
// be fetched, nothing is moved. The delete takes the subtasks and the comments from Asana,
// so they are moved too: in without IncludeSubtasks or IncludeComments is refused
// (readmodel.ErrDeskMoveWhole).
func (d *Desk) MoveFromAsana(ctx context.Context, in DeskCopyInput, fetch DetailsFetcher) (readmodel.DeskCopied, error) {
	st, err := d.sendStore()
	if err != nil {
		return readmodel.DeskCopied{}, err
	}
	if !in.IncludeSubtasks || !in.IncludeComments {
		return readmodel.DeskCopied{}, readmodel.ErrDeskMoveWhole
	}
	if fetch == nil {
		return readmodel.DeskCopied{}, i18n.Errorf(tMoveNeedsOnline)
	}
	if err := d.fetchTree(ctx, st, fetch, in.GID, 0); err != nil {
		return readmodel.DeskCopied{}, i18n.Errorf(tMoveFetchFailed, err)
	}
	return d.copyTask(ctx, in, true)
}

// fetchTree fetches the details of task g and of its subtasks (and theirs).
func (d *Desk) fetchTree(ctx context.Context, st DeskSendStore, fetch DetailsFetcher, g string, depth int) error {
	if depth > 20 {
		return errors.New("subtasks too deep")
	}
	if err := fetch.FetchDetails(ctx, g); err != nil { // attachments unreadable too: they would go unseen
		return err
	}
	t, err := st.GetTask(ctx, g)
	if err != nil {
		return err
	}
	for _, sub := range t.Subtasks {
		if err := d.fetchTree(ctx, st, fetch, sub.GID, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func (d *Desk) copyTask(ctx context.Context, in DeskCopyInput, remove bool) (readmodel.DeskCopied, error) {
	st, err := d.sendStore()
	if err != nil {
		return readmodel.DeskCopied{}, err
	}
	if in.GID == "" || isDesk(in.GID) {
		return readmodel.DeskCopied{}, fmt.Errorf("copy_to_local needs an Asana task, not %q (it is local-only already)", in.GID)
	}
	c := readmodel.DeskCopy{TaskGID: in.GID, IncludeSubtasks: in.IncludeSubtasks, IncludeComments: in.IncludeComments,
		RemoveFromAsana: remove}
	if in.Project != "" {
		if c.ProjectGID, err = d.ResolveProject(ctx, in.Project); err != nil {
			return readmodel.DeskCopied{}, err
		}
	}
	if in.Section != "" {
		if c.ProjectGID == "" {
			if !isDesk(in.Section) {
				return readmodel.DeskCopied{}, worded(nil, i18n.Errorf(tCopySectionNeeds),
					"copy_to_local: section needs project (or a local-only section's gid)")
			}
			c.SectionGID = in.Section
		} else if c.SectionGID, err = d.ResolveSection(ctx, c.ProjectGID, in.Section); err != nil {
			return readmodel.DeskCopied{}, err
		}
	}
	return st.DeskCopyTask(ctx, c, d.By, d.Clock())
}

// Kept is KeptLocal, what a send left on the desk: the entry points read it by this name
// (they name no field that ends in Local, as archtest checks for the cache's writes).
func (o DeskSendOutput) Kept() []string { return o.KeptLocal }

// Kept is KeptLocal, as DeskSendOutput.Kept.
func (o DeskSendProjectOutput) Kept() []string { return o.KeptLocal }

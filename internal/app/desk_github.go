package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
)

// Sending a desk task to GitHub (Issue #106 段 3, design 8 章): the desk → GitHub sender of
// SendTo. The task is made as a draft of a project the viewer may change, or as an issue of
// a repository of [github] repos added to it: its notes are the body, its subtasks a
// checklist at the end of it, an agent's signature and the marker last; its comments stay
// on the desk (its memo task). The Status chosen and its due date (in the project's due date
// field) are set once it is made. Every id is the cache's: the project synced, its fields.

// DeskGitHubTarget is where on GitHub a desk task goes: Project ("owner/number", its
// "gh:PVT_…" or its title, among the projects synced), as an issue of Repo ("owner/name" of
// [github] repos; "" makes a draft), with Status (an option of the project's Status field;
// "" sets none).
type DeskGitHubTarget struct {
	Project string
	Repo    string
	Status  string
}

// The refusals of a send to GitHub (the entry points show them as they are).
var (
	ErrGitHubNoComments     = i18n.Errorf(tGitHubNoComments)
	ErrGitHubRepoNotWatched = i18n.Errorf(tGitHubRepoNotSeen)
	ErrGitHubNoProject      = i18n.Errorf(tGitHubNoProject)
	ErrGitHubNoStatusField  = i18n.Errorf(tGitHubNoStatus)
	ErrGitHubTitleTooLong   = i18n.Errorf(tGitHubTitleLong, outbox.MaxGitHubTitle)
	ErrGitHubNotesTooLong   = i18n.Errorf(tGitHubNotesLong, outbox.MaxGitHubNotes)
	ErrGitHubBodyTooLong    = i18n.Errorf(tGitHubBodyLong, outbox.MaxGitHubBody)
)

// GitHubSendPreview is what a send to GitHub would send (DryRun): where it goes, the title,
// the subtasks made a checklist, the comments that stay on the desk, the fields set.
type GitHubSendPreview struct {
	Project      string               `json:"project"` // owner/number
	ProjectTitle string               `json:"project_title"`
	Kind         string               `json:"kind"` // draft or issue
	Repo         string               `json:"repo,omitempty"`
	Title        string               `json:"title"`
	Status       string               `json:"status,omitempty"`
	Due          string               `json:"due,omitempty"`
	Checklist    []DeskPreviewTask    `json:"checklist"`
	KeptComments []DeskPreviewComment `json:"kept_comments"`
	Signed       bool                 `json:"signed,omitempty"`
	// PullsNotCarried is how many pull requests linked to the task and its subtasks are not
	// carried to GitHub (an item has none; Issue #263): PullsNote says so.
	PullsNotCarried int `json:"pull_requests_not_carried,omitempty"`
	// WarnWords are the words of [local] send_warn_words in the title, the body and the
	// checklist (without the signature and the marker; a dry run's only; Issue #328).
	WarnWords []WarnWord `json:"warn_words,omitempty"`
	// Digest is a hash of what would be sent (the task, where, the title, the body, the
	// fields): a send an agent confirmed is let through only while it is the same.
	Digest string `json:"-"`
}

// PullsNote says, in l, that the pull requests linked are not carried to GitHub ("" when
// there are none).
func (p *GitHubSendPreview) PullsNote(l i18n.Lang) string {
	if p == nil || p.PullsNotCarried == 0 {
		return ""
	}
	return tPullsNotCarried.N(l, p.PullsNotCarried, p.PullsNotCarried)
}

// GitHubDryRunTTL is how long a dry run lets the send that follows it through (the CLI's
// agent, the MCP server's confirm).
const GitHubDryRunTTL = 10 * time.Minute

// ErrGitHubDryRunFirst refuses an agent's send to GitHub that no dry run of the same send
// came before (design 9 章「CLI の agent」).
var ErrGitHubDryRunFirst = i18n.Errorf(tGitHubDryRunFirst)

// GitHubDryRunStore keeps the dry runs of the CLI's agent (*store.Store).
type GitHubDryRunStore interface {
	PutGitHubDryRun(ctx context.Context, g, value string, stale func(string) bool) error
	TakeGitHubDryRun(ctx context.Context, g string) (string, error)
}

func (d *Desk) dryRunStore() (GitHubDryRunStore, error) {
	if d.GitHub == nil || d.GitHub.Store == nil {
		return nil, ErrGitHubNotSynced
	}
	st, ok := d.GitHub.Store.(GitHubDryRunStore)
	if !ok {
		return nil, ErrGitHubNotSynced
	}
	return st, nil
}

// RememberGitHubDryRun keeps dry run pv of sending desk task g, for the send that follows it
// (TakeGitHubDryRun), for GitHubDryRunTTL.
func (d *Desk) RememberGitHubDryRun(ctx context.Context, g string, pv *GitHubSendPreview) error {
	if pv == nil || pv.Digest == "" {
		return errors.New("a dry run of nothing")
	}
	st, err := d.dryRunStore()
	if err != nil {
		return err
	}
	now := d.Clock()
	return st.PutGitHubDryRun(ctx, g, strconv.FormatInt(now.UnixNano(), 10)+" "+pv.Digest, func(v string) bool {
		_, ok := dryRunDigest(v, now)
		return !ok
	})
}

// TakeGitHubDryRun uses up the dry run of sending desk task g kept less than
// GitHubDryRunTTL ago (else ErrGitHubDryRunFirst), and gives the SendInput.Confirm of the
// send that follows it: it lets through only a send of what the dry run showed (the same
// digest, compared in the transaction that queues it), else ErrGitHubDryRunFirst.
func (d *Desk) TakeGitHubDryRun(ctx context.Context, g string) (func(digest string) error, error) {
	st, err := d.dryRunStore()
	if err != nil {
		return nil, err
	}
	v, err := st.TakeGitHubDryRun(ctx, g)
	if err != nil {
		return nil, err
	}
	want, ok := dryRunDigest(v, d.Clock())
	if !ok || want == "" {
		return nil, ErrGitHubDryRunFirst
	}
	return func(digest string) error {
		if subtle.ConstantTimeCompare([]byte(want), []byte(digest)) != 1 {
			return ErrGitHubDryRunFirst
		}
		return nil
	}, nil
}

// GitHubSendChoices are what a send to a project may choose (the TUI's confirmation): the
// options of its Status field (none without one), and the repositories of [github] repos
// an issue may be made in.
type GitHubSendChoices struct {
	Statuses []string
	Repos    []string
}

// GitHubSendChoices are the choices of a send to project ("owner/number", its id or its
// title), which must be synced and changeable.
func (d *Desk) GitHubSendChoices(ctx context.Context, project string) (GitHubSendChoices, error) {
	g := d.GitHub
	if g == nil || g.Items == nil {
		return GitHubSendChoices{}, ErrGitHubNotSynced
	}
	var specs []string
	var out GitHubSendChoices
	if g.Scope != nil {
		specs, out.Repos = g.Scope.Projects(), g.Scope.Repos()
	}
	projects, err := g.Items.GitHubProjectRows(ctx, specs)
	if err != nil {
		return out, err
	}
	p, err := pickGitHubProject(projects, project)
	if err != nil {
		return out, err
	}
	if f, err := statusField(p.Fields); err == nil {
		for _, o := range f.Options {
			out.Statuses = append(out.Statuses, o.Name)
		}
	}
	return out, nil
}

// gitHubIDStore says what a placeholder item ("gh:new:…") became (*store.Store).
type gitHubIDStore interface {
	RealGitHubID(ctx context.Context, placeholder string) (string, error)
}

// GitHubSentAs is the item a send to GitHub made of placeholder ("gh:new:…"), or the
// placeholder while it is not made yet.
func (d *Desk) GitHubSentAs(ctx context.Context, placeholder string) string {
	if d.GitHub == nil || d.GitHub.Store == nil {
		return placeholder
	}
	st, ok := d.GitHub.Store.(gitHubIDStore)
	if !ok {
		return placeholder
	}
	if real, err := st.RealGitHubID(ctx, placeholder); err == nil {
		return real
	}
	return placeholder
}

// dryRunDigest is the digest of kept dry run v while it is fresh at now.
func dryRunDigest(v string, now time.Time) (string, bool) {
	at, digest, ok := strings.Cut(v, " ")
	if !ok {
		return "", false
	}
	n, err := strconv.ParseInt(at, 10, 64)
	if err != nil {
		return "", false
	}
	age := now.Sub(time.Unix(0, n))
	return digest, age >= 0 && age < GitHubDryRunTTL
}

// GitHubSendStore is the store a send to GitHub queues with (*store.Store).
type GitHubSendStore interface {
	QueueGitHubSend(ctx context.Context, in readmodel.GitHubSend, now time.Time) (readmodel.DeskSendResult, error)
	// PlanGitHubSend is what QueueGitHubSend would send, read and refused as it does (the
	// dry run).
	PlanGitHubSend(ctx context.Context, in readmodel.GitHubSend) (readmodel.GitHubSendPlan, error)
}

// sendDeskToGitHub is the desk → GitHub sender: in.Target is a DeskGitHubTarget. The send is
// queued (the cache shows a placeholder item at once); the caller then pushes GitHub's
// outbox (PushNow), which makes it when online. Sending it again returns the first send.
func sendDeskToGitHub(d *Desk, ctx context.Context, in SendInput, _ DeskChecker) (DeskSendOutput, error) {
	t, ok := in.Target.(DeskGitHubTarget)
	if !ok {
		return DeskSendOutput{}, fmt.Errorf("send to GitHub: the target is %T, not DeskGitHubTarget", in.Target)
	}
	if in.Comments {
		return DeskSendOutput{}, ErrGitHubNoComments
	}
	if err := d.ready(); err != nil {
		return DeskSendOutput{}, err
	}
	g := d.GitHub
	if g == nil || g.Store == nil || g.Items == nil {
		return DeskSendOutput{}, ErrGitHubNotSynced
	}
	st, ok := g.Store.(GitHubSendStore)
	if !ok {
		return DeskSendOutput{}, ErrGitHubNotSynced
	}
	viewer, err := g.Store.GitHubViewerID(ctx)
	if err != nil {
		return DeskSendOutput{}, err
	}
	if viewer == "" {
		return DeskSendOutput{}, ErrGitHubNotSynced
	}
	var specs, repos []string
	if g.Scope != nil {
		specs, repos = g.Scope.Projects(), g.Scope.Repos()
	}
	projects, err := g.Items.GitHubProjectRows(ctx, specs)
	if err != nil {
		return DeskSendOutput{}, err
	}
	p, err := pickGitHubProject(projects, t.Project)
	if err != nil {
		return DeskSendOutput{}, err
	}
	repo := strings.ToLower(strings.TrimSpace(t.Repo))
	if repo != "" && (!settings.ValidGitHubRepo(repo) || !slices.Contains(repos, repo)) {
		return DeskSendOutput{}, fmt.Errorf("%w: %s", ErrGitHubRepoNotWatched, repo)
	}
	send := readmodel.GitHubSend{TaskGID: in.From, Project: p.ID, Repo: repo, Viewer: viewer, By: d.By}
	if t.Status != "" {
		f, err := statusField(p.Fields)
		if err != nil {
			return DeskSendOutput{}, err
		}
		o, err := pick(f.Options, strings.TrimSpace(t.Status), func(o ghmodel.FieldOption) (string, string) { return o.ID, o.Name }, ErrGitHubUnknownOption)
		if err != nil {
			return DeskSendOutput{}, err
		}
		send.Fields = append(send.Fields, readmodel.GitHubFieldWrite{Field: f.ID, FieldName: f.Name, Type: f.Type, Value: o.ID, Display: o.Name})
	}
	if due := DueField(p.Fields); due != "" {
		for _, f := range p.Fields {
			if f.ID == due {
				send.Due = &readmodel.GitHubFieldWrite{Field: f.ID, FieldName: f.Name, Type: f.Type}
			}
		}
	}
	signature := desk.GitHubSignature(i18n.Default(), d.By) // written in the language of the moment
	send.Build = func(root readmodel.DeskTaskRow, subs []readmodel.DeskSubtask, marker string) (string, string, error) {
		title, body, err := githubTitleBody(root, subs, signature, marker)
		if err != nil {
			return "", "", err
		}
		return title, body, checkGitHubSign(d.Text, body, signature, marker)
	}
	if in.DryRun {
		plan, err := st.PlanGitHubSend(ctx, send)
		if err != nil {
			return DeskSendOutput{}, err
		}
		pv, err := previewGitHub(in.From, p, send, plan)
		if err != nil {
			return DeskSendOutput{}, err
		}
		words, err := d.sendWarnWords()
		if err != nil || len(words) == 0 {
			return DeskSendOutput{GitHub: pv}, err
		}
		texts := append([]warnText{{WarnInName, "", pv.Title}}, d.notesWarnTexts("", outbox.GitHubNotes(plan.Root.NotesMD))...)
		for _, s := range plan.Subtasks { // (the checklist: their names only)
			texts = append(texts, warnText{WarnInName, s.Name, outbox.GitHubChecklistName(s.Name)})
		}
		pv.WarnWords, _ = d.warnWords(words, texts, nil, false)
		return DeskSendOutput{GitHub: pv}, nil
	}
	if confirm := in.Confirm; confirm != nil {
		send.Check = func(plan readmodel.GitHubSendPlan) error {
			pv, err := previewGitHub(in.From, p, send, plan)
			if err != nil {
				return err
			}
			return confirm(pv.Digest)
		}
	}
	res, err := st.QueueGitHubSend(ctx, send, d.Clock())
	if err != nil {
		return DeskSendOutput{}, err
	}
	return DeskSendOutput{DeskSendResult: res}, nil
}

// githubTitleBody makes the title and the body of root (and its subtasks) sent to GitHub.
func githubTitleBody(root readmodel.DeskTaskRow, subs []readmodel.DeskSubtask, signature, marker string) (string, string, error) {
	title := outbox.GitHubTitle(root.Name)
	if outbox.CheckGitHubTitle(title) != nil {
		return "", "", ErrGitHubTitleTooLong
	}
	list := make([]outbox.GitHubChecklistItem, len(subs))
	for i, s := range subs {
		list[i] = outbox.GitHubChecklistItem{Name: s.Name, Done: s.Completed, Depth: s.Depth}
	}
	body, err := outbox.GitHubBody(root.NotesMD, list, signature, marker)
	switch {
	case errors.Is(err, outbox.ErrGitHubNotes):
		return "", "", ErrGitHubNotesTooLong
	case errors.Is(err, outbox.ErrGitHubBody):
		return "", "", ErrGitHubBodyTooLong
	}
	return title, body, err
}

// previewGitHub is what sending desk task g to project p sends (plan, as the store read it):
// the dry run shows it, and its digest is what a confirmed send must still send.
func previewGitHub(g string, p readmodel.GitHubProjectRow, send readmodel.GitHubSend, plan readmodel.GitHubSendPlan) (*GitHubSendPreview, error) {
	root, subs := plan.Root, plan.Subtasks
	title, body, err := send.Build(root, subs, strings.Repeat("a", 22))
	if err != nil {
		return nil, err
	}
	pv := &GitHubSendPreview{Project: p.Spec, ProjectTitle: p.Title, Kind: ghmodel.ItemDraft, Repo: send.Repo, Title: title,
		Checklist: []DeskPreviewTask{}, KeptComments: []DeskPreviewComment{}, Signed: desk.GitHubSignature(i18n.Default(), send.By) != ""}
	h := sha256.New()
	part := func(s string) { fmt.Fprintf(h, "%d:%s;", len(s), s) }
	part(g)
	part(p.ID)
	part(send.Repo)
	part(send.By)
	for _, f := range send.Fields {
		part(f.Field)
		part(fmt.Sprint(f.Value))
	}
	if send.Due != nil {
		part(send.Due.Field)
		part(root.DueOn)
	}
	part(title)
	part(body)
	for _, c := range plan.Comments {
		part(c.GID)
	}
	pv.Digest = hex.EncodeToString(h.Sum(nil))
	pv.PullsNotCarried = plan.Pulls // (not in the digest: nothing of them is sent)
	if send.Repo != "" {
		pv.Kind = ghmodel.ItemIssue
	}
	for _, f := range send.Fields {
		pv.Status = f.Display
	}
	if send.Due != nil {
		pv.Due = root.DueOn
	}
	for _, s := range subs {
		pv.Checklist = append(pv.Checklist, DeskPreviewTask{GID: s.GID, Name: s.Name})
	}
	for _, c := range plan.Comments {
		pv.KeptComments = append(pv.KeptComments, DeskPreviewComment{GID: c.GID, TaskGID: c.TaskGID, Head: desk.CommentHead(c.TextMD)})
	}
	return pv, nil
}

// pickGitHubProject is the project of projects that v names ("owner/number", its id, or its
// title), synced and changeable.
func pickGitHubProject(projects []readmodel.GitHubProjectRow, v string) (readmodel.GitHubProjectRow, error) {
	v = strings.TrimSpace(v)
	if n := settings.NormalizeGitHubProject(v); n != "" {
		v = n
	}
	var synced []readmodel.GitHubProjectRow
	for _, p := range projects {
		if p.ID != "" {
			synced = append(synced, p)
		}
	}
	p, err := pick(synced, v, func(p readmodel.GitHubProjectRow) (string, string) {
		if p.Spec == v {
			return v, p.Title
		}
		return p.ID, p.Title
	}, ErrGitHubNoProject)
	if err != nil {
		return p, err
	}
	if p.Missing != "" || !p.CanUpdate {
		return p, ErrGitHubReadOnly
	}
	return p, nil
}

// statusField is the project's Status field: the single select named Status.
func statusField(fields []ghmodel.ProjectField) (ghmodel.ProjectField, error) {
	for _, f := range fields {
		if f.Type == ghmodel.FieldSingleSelect && strings.EqualFold(strings.TrimSpace(f.Name), "status") {
			return f, nil
		}
	}
	return ghmodel.ProjectField{}, ErrGitHubNoStatusField
}

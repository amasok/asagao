package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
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
	ErrGitHubNoComments     = errors.New("GitHub にはコメントを送りません (手元のメモに残します)")
	ErrGitHubRepoNotWatched = errors.New("Issue を作れるのは、設定の [github] repos にあるリポジトリだけです")
	ErrGitHubNoProject      = errors.New("その Project は同期していません (config.toml の [github] projects)")
	ErrGitHubNoStatusField  = errors.New("この Project には Status (単一選択) のフィールドがありません")
	ErrGitHubTitleTooLong   = fmt.Errorf("名前が空か長すぎます (GitHub のタイトルは %d 字まで)", outbox.MaxGitHubTitle)
	ErrGitHubNotesTooLong   = fmt.Errorf("メモが長すぎます (GitHub に送れるのは %d 字まで)", outbox.MaxGitHubNotes)
	ErrGitHubBodyTooLong    = fmt.Errorf("本文が長すぎます (サブタスクのチェックリストと合わせて %d 字まで)", outbox.MaxGitHubBody)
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
}

// GitHubSendStore is the store a send to GitHub queues with (*store.Store).
type GitHubSendStore interface {
	QueueGitHubSend(ctx context.Context, in readmodel.GitHubSend, now time.Time) (readmodel.DeskSendResult, error)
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
	signature := desk.GitHubSignature(d.By)
	send.Build = func(root readmodel.DeskTaskRow, subs []readmodel.DeskSubtask, marker string) (string, string, error) {
		return githubTitleBody(root, subs, signature, marker)
	}
	if in.DryRun {
		return d.previewGitHub(ctx, in.From, p, send)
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

// previewGitHub is the dry run of a send to project p.
func (d *Desk) previewGitHub(ctx context.Context, g string, p readmodel.GitHubProjectRow, send readmodel.GitHubSend) (DeskSendOutput, error) {
	st, err := d.sendStore()
	if err != nil {
		return DeskSendOutput{}, err
	}
	rows, err := st.DeskSendRows(ctx, g, true)
	if err != nil {
		return DeskSendOutput{}, err
	}
	root := rows.Tasks[0]
	depth := map[string]int{root.GID: -1}
	var subs []readmodel.DeskSubtask
	for _, t := range rows.Tasks[1:] {
		depth[t.GID] = depth[t.ParentGID] + 1
		subs = append(subs, readmodel.DeskSubtask{DeskTaskRow: t, Depth: depth[t.GID]})
	}
	title, _, err := send.Build(root, subs, strings.Repeat("a", 22))
	if err != nil {
		return DeskSendOutput{}, err
	}
	pv := &GitHubSendPreview{Project: p.Spec, ProjectTitle: p.Title, Kind: ghmodel.ItemDraft, Repo: send.Repo, Title: title,
		Checklist: []DeskPreviewTask{}, KeptComments: []DeskPreviewComment{}, Signed: desk.GitHubSignature(send.By) != ""}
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
	for _, c := range rows.Comments {
		pv.KeptComments = append(pv.KeptComments, DeskPreviewComment{GID: c.GID, TaskGID: c.TaskGID, Head: desk.CommentHead(c.TextMD)})
	}
	return DeskSendOutput{GitHub: pv}, nil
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

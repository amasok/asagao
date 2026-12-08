package wire

import (
	"context"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/sync"
)

// The tools of the result lines of the writes sent to Asana at once (Issue #190,
// design-record.md 2.2): the method's name, not audit.ToolPush.
const (
	ToolCreateProject      = "create_project"
	ToolSetProjectArchived = "set_project_archived"
	ToolSetProjectMembers  = "set_project_members"
	ToolInstantiateTask    = "instantiate_task"
	ToolInstantiateProject = "instantiate_project"
	ToolDuplicateProject   = "duplicate_project"
	ToolEnsureSections     = "ensure_sections"
)

// NoteMaybeMade is the note of a failed project creation that may have made the project
// (DeskProjectAPI.CreateProjectUnchecked's unknown): the next send looks for it.
const NoteMaybeMade = "maybe_made"

// NoteMade and NoteNotMade are the notes of the line that says what became of a
// creation recorded with NoteMaybeMade, once a later look in Asana tells (Issue #202):
// found (sent, verified), or looked for enough without being found (failed), before
// it is created again.
const (
	NoteMade    = "made"
	NoteNotMade = "not_made"
)

// msgNotMade is the reason's message of a NoteNotMade line (in English, design.md 8.6).
const msgNotMade = "looked for in Asana without being found: it was not made, and is created again"

// NoteMadeWithError is the note of a sent line whose write made what it names and then
// failed after (fetching it, a part of a template's job): Asana has it.
const NoteMadeWithError = "made_with_error"

// auditSource is a store that gives the record of the writes (*store.Store).
type auditSource interface {
	AuditLog() *audit.Log
}

// AuditedPort is Port whose writes sent to Asana at once, not through the outbox
// (app.OnlineWriter and app.DeskProjectAPI), write a result line each, sent or failed
// (Issue #190, design-record.md 2.2), to the record of st (none for a store without one,
// or with none set: a dry run's copy). It is what the entry points get (cmd/asagao).
func AuditedPort[S sync.LocalStore](api app.AsanaClient, st S, cfg config.Config, cacheDir string) (app.AsanaPort, error) {
	p, err := Port(api, st, cfg, cacheDir)
	if err != nil {
		return nil, err
	}
	return audited(p, st), nil
}

// audited is p with its direct writes recorded to st's record (p as it is when st has
// none to give).
func audited(p app.AsanaPort, st any) app.AsanaPort {
	src, ok := st.(auditSource)
	if !ok {
		return p
	}
	return &auditedPort{AsanaPort: p, src: src}
}

// auditedPort is an AsanaPort whose direct writes write their result lines.
type auditedPort struct {
	app.AsanaPort
	src auditSource
}

// The writes a Remote's port gives out are all wrapped.
var (
	_ app.OnlineWriter   = (*auditedPort)(nil)
	_ app.DeskProjectAPI = (*auditedPort)(nil)
)

// write writes the result line of a direct write that ended with err: sent, or failed
// with why (offline when the request never left). made says target.GID is what the
// write made: a write that made it and then failed (fetching what it made, a part of a
// template's job) is sent, with NoteMadeWithError, as Asana has it. who is the
// context's (the entry point and its caller), tool the method's.
func (w *auditedPort) write(ctx context.Context, tool string, target *audit.Target, made bool, err error, changes ...audit.Field) {
	_ = w.src.AuditLog().Write(ctx, resultLine(tool, target, made, err, changes)) // told through the context
}

func resultLine(tool string, target *audit.Target, made bool, err error, changes []audit.Field) audit.Record {
	r := audit.Record{Event: audit.EventResult, Result: audit.ResultSent, Tool: tool, Place: "asana",
		Target: target, Changes: changes}
	switch {
	case err == nil:
	case made && target != nil && target.GID != "":
		r.Note = NoteMadeWithError
	default:
		r.Result, r.Reason = audit.ResultFailed, audit.ReasonOf(app.SendFailCode(err), err)
	}
	return r
}

// projectTarget is the project gid named name, as a target.
func projectTarget(gid, name string) *audit.Target {
	return &audit.Target{Kind: "project", GID: gid, Name: name}
}

func madeGID(m *readmodel.Made) string {
	if m == nil {
		return ""
	}
	return m.GID
}

// some is the fields that have a value: an empty one is not written.
func some(fs ...audit.Field) []audit.Field {
	var out []audit.Field
	for _, f := range fs {
		switch v := f.After.(type) {
		case string:
			if v == "" {
				continue
			}
		case []string:
			if len(v) == 0 {
				continue
			}
		}
		out = append(out, f)
	}
	return out
}

func (w *auditedPort) CreateProject(ctx context.Context, name, teamGID string) (*model.Project, error) {
	p, err := w.AsanaPort.CreateProject(ctx, name, teamGID)
	g := ""
	if p != nil {
		g = p.GID
	}
	w.write(ctx, ToolCreateProject, projectTarget(g, name), true, err,
		some(audit.Created("name", name), audit.Created("team", teamGID))...)
	return p, err
}

func (w *auditedPort) SetProjectArchived(ctx context.Context, gid string, archived bool) error {
	err := w.AsanaPort.SetProjectArchived(ctx, gid, archived)
	w.write(ctx, ToolSetProjectArchived, projectTarget(gid, ""), false, err, audit.Created("archived", archived))
	return err
}

func (w *auditedPort) SetProjectMembers(ctx context.Context, gid string, add, remove []string) error {
	err := w.AsanaPort.SetProjectMembers(ctx, gid, add, remove)
	w.write(ctx, ToolSetProjectMembers, projectTarget(gid, ""), false, err,
		some(audit.Created("members_added", add), audit.Created("members_removed", remove))...)
	return err
}

func (w *auditedPort) InstantiateTask(ctx context.Context, tmpl model.TaskTemplate, name string) (*readmodel.Made, error) {
	m, err := w.AsanaPort.InstantiateTask(ctx, tmpl, name)
	w.write(ctx, ToolInstantiateTask, &audit.Target{Kind: "task", GID: madeGID(m), Name: name}, true, err,
		some(audit.Created("name", name), audit.Created("template", tmpl.GID))...)
	return m, err
}

func (w *auditedPort) InstantiateProject(ctx context.Context, tmpl model.ProjectTemplate, in readmodel.ProjectInput) (*readmodel.Made, error) {
	m, err := w.AsanaPort.InstantiateProject(ctx, tmpl, in)
	w.write(ctx, ToolInstantiateProject, projectTarget(madeGID(m), in.Name), true, err,
		some(audit.Created("name", in.Name), audit.Created("template", tmpl.GID),
			audit.Created("team", in.TeamGID), audit.Created("public", in.Public))...)
	return m, err
}

func (w *auditedPort) DuplicateProject(ctx context.Context, projectGID, name, teamGID string) (*readmodel.Made, error) {
	m, err := w.AsanaPort.DuplicateProject(ctx, projectGID, name, teamGID)
	w.write(ctx, ToolDuplicateProject, projectTarget(madeGID(m), name), true, err,
		some(audit.Created("name", name), audit.Created("from", projectGID), audit.Created("team", teamGID))...)
	return m, err
}

// CreateProjectUnchecked is the project a local-only project is sent as (Desk.SendProject).
func (w *auditedPort) CreateProjectUnchecked(ctx context.Context, name, teamGID string) (*model.Project, bool, error) {
	if app.ProjectNotMadeBefore(ctx) {
		// the creation before this one (maybe_made) was looked for and not found
		_ = w.src.AuditLog().Write(ctx, audit.Record{Event: audit.EventResult, Result: audit.ResultFailed,
			Tool: ToolCreateProject, Place: "asana", Target: projectTarget("", name), Note: NoteNotMade,
			Reason: &audit.Reason{Code: audit.ReasonOther, Message: msgNotMade}})
	}
	p, unknown, err := w.AsanaPort.CreateProjectUnchecked(ctx, name, teamGID)
	g := ""
	if p != nil {
		g = p.GID
	}
	r := resultLine(ToolCreateProject, projectTarget(g, name), true, err,
		some(audit.Created("name", name), audit.Created("team", teamGID)))
	if r.Result == audit.ResultFailed && unknown {
		// it may have reached Asana: never offline, whatever the error looks like
		r.Reason.Code, r.Note = audit.ReasonOther, NoteMaybeMade
	}
	_ = w.src.AuditLog().Write(ctx, r)
	return p, unknown, err
}

// FindProjectMadeSince looks for the project a creation recorded with NoteMaybeMade may
// have made (it is asked for nothing else): found, the line says it was made.
func (w *auditedPort) FindProjectMadeSince(ctx context.Context, name string, since time.Time) (*model.Project, error) {
	p, err := w.AsanaPort.FindProjectMadeSince(ctx, name, since)
	if err == nil && p != nil && p.GID != "" {
		_ = w.src.AuditLog().Write(ctx, audit.Record{Event: audit.EventResult, Result: audit.ResultSent,
			Tool: ToolCreateProject, Place: "asana", Target: projectTarget(p.GID, name), Note: NoteMade, Verified: true})
	}
	return p, err
}

// EnsureSections makes the sections a local-only project is sent with that its project
// lacks (and names the one Asana made with it).
func (w *auditedPort) EnsureSections(ctx context.Context, projectGID string, names []string) (map[string]string, error) {
	m, err := w.AsanaPort.EnsureSections(ctx, projectGID, names)
	w.write(ctx, ToolEnsureSections, projectTarget(projectGID, ""), false, err, some(audit.Created("sections", names))...)
	return m, err
}

package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Listing Asana tasks in local projects by reference (Issue #313, openspec/changes/archive/2026-12-21-local-link
// design.md 2・3 章): on this computer only, never sent to Asana (no outbox, no approval).

// The most tasks one task link (or unlink) takes, and the most places one update_task's
// add_local_projects (or remove_local_projects) holds.
const (
	MaxLinkTasks  = 50
	MaxLinkPlaces = 20
)

// maxLinkEcho is how much of a place or a gid an agent gave an error repeats (bytes).
const maxLinkEcho = 64

// maxAmbiguousNames is how many of the local projects a name matches an error names.
const maxAmbiguousNames = 5

var (
	tLinkLocalTask     = i18n.New("ローカルのタスクは並べられません (ローカルのタスクは task move で動かします)", "a local-only task cannot be listed (move it with task move)")
	tLinkNotSent       = i18n.New("まだ Asana に送っていないタスクです。送ってから並べてください", "this task is not in Asana yet; list it once it is sent")
	tLinkGitHub        = i18n.New("GitHub の Item は並べられません", "a GitHub item cannot be listed")
	tLinkNotTask       = i18n.New("Asana のタスクの gid ではありません", "not the gid of an Asana task")
	tLinkNoTasks       = i18n.New("並べる (外す) タスクの gid を指定してください", "give the gids of the tasks")
	tLinkTooMany       = i18n.New("タスクは 1 回に %d 個までです", "up to %d tasks at a time")
	tLinkPlacesTooMany = i18n.New("ローカルのプロジェクトは 1 回に %d 個までです", "up to %d local projects at a time")
	tLinkNoProject     = i18n.New("ローカルのプロジェクトが見つかりません: %s", "local project not found: %s")
	tLinkAmbiguous     = i18n.New("ローカルのプロジェクト %s に当たるものが複数あります: %s", "%s matches more than one local project: %s")
	tLinkNoSection     = i18n.New("ローカルのプロジェクト「%s」にセクション %s はありません", "local project %q has no section %s")
	tLinkSectionTwice  = i18n.New("同じローカルのプロジェクト (%s) が 2 回あります", "the same local project (%s) is given twice")
	tLinkSectionPlace  = i18n.New("外すところにはプロジェクトを指定してください (セクションは取りません): %s", "give local projects to take it off (not sections): %s")
	tWhereLocalProject = i18n.New("ローカルのプロジェクトの一覧の where は local・asana・all のどれかです: %s", "where of a local project's list is local, asana or all: %s")
	tLinkBoth          = i18n.New("同じローカルのプロジェクト (%s) を並べて外すことはできません", "the same local project (%s) cannot be both added and removed")
)

// echoLink is s as an error repeats it: at most maxLinkEcho bytes, without control
// characters.
func echoLink(s string) string { return termsafe.String(cutBytes(s, maxLinkEcho)) }

// CheckLinkTask refuses g as a task to list (design.md 2.1): a local-only task, one not sent
// to Asana yet, a GitHub item, or anything that is not an Asana gid. Whether it is in the
// cache is the store's to say.
func CheckLinkTask(g string) error {
	switch {
	case isDesk(g):
		return i18n.Errorf(tLinkLocalTask)
	case gid.IsLocal(g):
		return i18n.Errorf(tLinkNotSent)
	case gid.IsGitHub(g) || gid.IsGitHubNew(g):
		return i18n.Errorf(tLinkGitHub)
	case !gid.IsServer(g) || len(g) > maxLinkEcho:
		return i18n.Errorf(tLinkNotTask)
	}
	return nil
}

// checkLinkTasks checks the tasks of a task link or unlink: 1 to MaxLinkTasks of them,
// each an Asana task's gid (CheckLinkTask), every refusal told ("<gid>: <why>").
func checkLinkTasks(tasks []string) error {
	if len(tasks) == 0 {
		return i18n.Errorf(tLinkNoTasks)
	}
	if len(tasks) > MaxLinkTasks {
		return i18n.Errorf(tLinkTooMany, MaxLinkTasks)
	}
	var errs []error
	for _, g := range tasks {
		if err := CheckLinkTask(g); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", echoLink(g), err))
		}
	}
	return errors.Join(errs...)
}

// LinkPlace finds where arg names (design.md 3.2): a local project's desk: gid, or a section
// of one (then section is it), or a local project's name (or a unique part of it). Only the
// local projects are looked at, even when an Asana project has the name.
func (d *Desk) LinkPlace(ctx context.Context, arg string) (project, section string, err error) {
	if d == nil || d.Store == nil {
		return "", "", errNoDesk
	}
	arg = strings.TrimSpace(arg)
	ps, err := d.Store.DeskProjects(ctx)
	if err != nil {
		return "", "", err
	}
	if isDesk(arg) {
		for _, p := range ps {
			if p.GID == arg {
				return p.GID, "", nil
			}
			for _, s := range p.Sections {
				if s.GID == arg {
					return p.GID, s.GID, nil
				}
			}
		}
		return "", "", i18n.Errorf(tLinkNoProject, echoLink(arg))
	}
	g, err := resolveDeskProject(ps, arg)
	switch {
	case errors.Is(err, readmodel.ErrAmbiguous):
		var names []string
		low := strings.ToLower(arg)
		n := 0
		for _, p := range ps {
			if strings.Contains(strings.ToLower(p.Name), low) {
				if n++; n <= maxAmbiguousNames {
					names = append(names, p.Name)
				}
			}
		}
		if n > maxAmbiguousNames {
			names = append(names, "…")
		}
		return "", "", i18n.Errorf(tLinkAmbiguous, echoLink(arg), strings.Join(names, ", "))
	case err != nil:
		return "", "", i18n.Errorf(tLinkNoProject, echoLink(arg))
	}
	return g, "", nil
}

// linkSection finds section arg (a name or a desk: gid) of local project project.
func (d *Desk) linkSection(ctx context.Context, project, arg string) (string, error) {
	p, err := d.Store.DeskProject(ctx, project)
	if err != nil {
		return "", err
	}
	arg = strings.TrimSpace(arg)
	for _, s := range p.Sections {
		if s.GID == arg || s.Name == arg {
			return s.GID, nil
		}
	}
	return "", i18n.Errorf(tLinkNoSection, p.Name, echoLink(arg))
}

// LinkTasks lists the Asana tasks tasks (1 to MaxLinkTasks, each in the cache) in a local
// project, named by projectArg (LinkPlace), in its section sectionArg (a name or a desk:
// gid; "": the section projectArg names, else the first one for a task not listed yet).
// Nothing is written when one of the tasks cannot be listed (design.md 3.1).
func (d *Desk) LinkTasks(ctx context.Context, tasks []string, projectArg, sectionArg string) (readmodel.DeskLinkResult, error) {
	if err := d.ready(); err != nil {
		return readmodel.DeskLinkResult{}, err
	}
	if err := checkLinkTasks(tasks); err != nil {
		return readmodel.DeskLinkResult{}, err
	}
	project, section, err := d.LinkPlace(ctx, projectArg)
	if err != nil {
		return readmodel.DeskLinkResult{}, err
	}
	if strings.TrimSpace(sectionArg) != "" {
		s, err := d.linkSection(ctx, project, sectionArg)
		if err != nil {
			return readmodel.DeskLinkResult{}, err
		}
		if section != "" && s != section {
			return readmodel.DeskLinkResult{}, i18n.Errorf(tLinkSectionTwice, echoLink(projectArg))
		}
		section = s
	}
	return d.Store.DeskLink(ctx, tasks, project, section, d.By, d.Clock())
}

// MoveLink moves Asana task g's reference in local project project to its section section
// (both desk: gids), and reports whether it was elsewhere. A task the project does not list
// when it is written is readmodel.ErrNotLinked: it is never listed anew (LinkTasks does).
func (d *Desk) MoveLink(ctx context.Context, g, project, section string) (bool, error) {
	if err := d.ready(); err != nil {
		return false, err
	}
	if err := CheckLinkTask(g); err != nil {
		return false, err
	}
	return d.Store.DeskMoveLink(ctx, g, project, section, d.By, d.Clock())
}

// UnlinkTasks takes the Asana tasks tasks off the local project projectArg names (a name or
// a desk: gid), or off every local project they are listed in when it is "" (design.md
// 3.1). A task not listed is in notLinked, not an error.
func (d *Desk) UnlinkTasks(ctx context.Context, tasks []string, projectArg string) (removed []readmodel.DeskLinkRow, notLinked []string, err error) {
	if err := d.ready(); err != nil {
		return nil, nil, err
	}
	if err := checkLinkTasks(tasks); err != nil {
		return nil, nil, err
	}
	project := ""
	if strings.TrimSpace(projectArg) != "" {
		var section string
		if project, section, err = d.LinkPlace(ctx, projectArg); err != nil {
			return nil, nil, err
		}
		if section != "" {
			return nil, nil, i18n.Errorf(tLinkSectionPlace, echoLink(projectArg))
		}
	}
	return d.Store.DeskUnlink(ctx, tasks, project, d.By, d.Clock())
}

// LinkEdit is what one update_task changes of the local projects an Asana task is listed
// in (design.md 3.2), resolved and checked (PlanLinkEdit) before anything is written.
type LinkEdit struct {
	Task    string
	Adds    []readmodel.LinkPlace
	Removes []string
}

// Empty reports whether e changes nothing.
func (e LinkEdit) Empty() bool { return len(e.Adds) == 0 && len(e.Removes) == 0 }

// PlanLinkEdit checks and resolves an update_task's add_local_projects and
// remove_local_projects for task g (design.md 3.2): an Asana task's gid, at most
// MaxLinkPlaces of each, every place a local project (or, to add, a section of one), no
// local project twice, none both added and removed. Nothing is written.
func (d *Desk) PlanLinkEdit(ctx context.Context, g string, adds, removes []string) (LinkEdit, error) {
	e := LinkEdit{Task: g}
	if len(adds) == 0 && len(removes) == 0 {
		return e, nil
	}
	if err := d.ready(); err != nil {
		return e, err
	}
	if err := CheckLinkTask(g); err != nil {
		return e, err
	}
	if len(adds) > MaxLinkPlaces || len(removes) > MaxLinkPlaces {
		return e, i18n.Errorf(tLinkPlacesTooMany, MaxLinkPlaces)
	}
	for _, a := range adds {
		p, s, err := d.LinkPlace(ctx, a)
		if err != nil {
			return e, err
		}
		if slices.ContainsFunc(e.Adds, func(x readmodel.LinkPlace) bool { return x.ProjectGID == p }) {
			return e, i18n.Errorf(tLinkSectionTwice, echoLink(a))
		}
		e.Adds = append(e.Adds, readmodel.LinkPlace{ProjectGID: p, SectionGID: s})
	}
	for _, r := range removes {
		p, s, err := d.LinkPlace(ctx, r)
		if err != nil {
			return e, err
		}
		if s != "" {
			return e, i18n.Errorf(tLinkSectionPlace, echoLink(r))
		}
		if slices.Contains(e.Removes, p) {
			return e, i18n.Errorf(tLinkSectionTwice, echoLink(r))
		}
		if slices.ContainsFunc(e.Adds, func(x readmodel.LinkPlace) bool { return x.ProjectGID == p }) {
			return e, i18n.Errorf(tLinkBoth, echoLink(r))
		}
		e.Removes = append(e.Removes, p)
	}
	return e, nil
}

// EditLinks writes e (PlanLinkEdit) in one transaction: the removes, then the adds.
func (d *Desk) EditLinks(ctx context.Context, e LinkEdit) ([]readmodel.DeskLinkResult, []readmodel.DeskLinkRow, error) {
	if e.Empty() {
		return nil, nil, nil
	}
	if err := d.ready(); err != nil {
		return nil, nil, err
	}
	return d.Store.DeskEditLinks(ctx, e.Task, e.Adds, e.Removes, d.By, d.Clock())
}

// CheckLinkEdit reports what the store would refuse of e (a limit, a project sent since),
// writing nothing: for a caller that writes something else before EditLinks.
func (d *Desk) CheckLinkEdit(ctx context.Context, e LinkEdit) error {
	if e.Empty() {
		return nil
	}
	if err := d.ready(); err != nil {
		return err
	}
	return d.Store.DeskCheckEditLinks(ctx, e.Task, e.Adds, e.Removes, d.By, d.Clock())
}

// LinkedProjects are the local projects Asana task g is listed in (design.md 3.3).
func (d *Desk) LinkedProjects(ctx context.Context, g string) ([]readmodel.LocalProjectRef, error) {
	if d == nil || d.Store == nil {
		return nil, errNoDesk
	}
	return d.Store.DeskLinkedProjectsOf(ctx, g)
}

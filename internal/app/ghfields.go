package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/dates"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Changing the fields of GitHub's project items (Issue #106, design 3・9 章). Every id
// sent is taken from the cache: the item kept, its project synced and writable, the
// field and its option or iteration as the definition holds them.

// MaxGitHubFieldChanges is the most changes asked at once (one project).
const MaxGitHubFieldChanges = 50

// GitHubWriteStore is what GitHubFields queues with (*store.Store).
type GitHubWriteStore interface {
	QueueGitHubFields(ctx context.Context, ws []readmodel.GitHubFieldWrite, now time.Time) ([]readmodel.GitHubFieldQueued, error)
	GitHubViewerID(ctx context.Context) (string, error)
}

// GitHubFieldChange is a change asked of an item's field.
type GitHubFieldChange struct {
	Item  string // "gh:PVTI_…"
	Field string // the field's name (case not minded) or node id
	// Value is as typed: an option's or iteration's name (or node id), a date (YYYY-MM-DD
	// or relative: today, +3d, …), a number, a text. Clear clears the field instead.
	Value string
	Clear bool
}

// The refusals of a change of GitHub's fields (the entry points show them as they are).
var (
	ErrGitHubNotAnItem     = i18n.Errorf(tGitHubNotAnItem)
	ErrGitHubReadOnly      = i18n.Errorf(tGitHubReadOnly)
	ErrGitHubNotSynced     = i18n.Errorf(tGitHubNotSynced)
	ErrGitHubTooMany       = i18n.Errorf(tGitHubTooMany, MaxGitHubFieldChanges)
	ErrGitHubUnknownField  = i18n.Errorf(tGitHubUnknownField)
	ErrGitHubUnknownOption = i18n.Errorf(tGitHubUnknownOption)
	ErrGitHubBadValue      = i18n.Errorf(tGitHubBadValue)
	ErrGitHubFieldNotKind  = i18n.Errorf(tGitHubFieldNotKind)
)

// GitHubFields changes GitHub's items' fields: the changes are queued (the cache shows
// them at once) for GitHub's provider to send.
type GitHubFields struct {
	Store GitHubWriteStore
	Items GitHubProjectStore
	Scope *GitHubScope
	Clock Clock
	By    string // who asks (tui, cli, cli:agent, mcp:<name>), set by the entry point
	// Allow, if set, checks each field as resolved (its node id and name) before anything
	// is queued; an error refuses the whole Set (MCP's --allow-write, Issue #188).
	Allow func(fieldID, fieldName string) error
}

// GitHubFields is the use case of GitHub's fields, by who asks.
func (u *UseCases) GitHubFields(clock Clock, by string) *GitHubFields {
	return &GitHubFields{Store: u.ports.GitHubWrites, Items: u.ports.GitHubProjects, Scope: u.githubScope, Clock: clock, By: by}
}

// Set queues changes (all or none). The result says, for each, the entry queued (0: the
// value was GitHub's already, or the change went back to it).
func (g *GitHubFields) Set(ctx context.Context, changes []GitHubFieldChange) ([]readmodel.GitHubFieldQueued, error) {
	if len(changes) == 0 {
		return nil, nil
	}
	if len(changes) > MaxGitHubFieldChanges || g.Store == nil || g.Items == nil {
		if g.Store == nil || g.Items == nil {
			return nil, ErrGitHubNotSynced
		}
		return nil, ErrGitHubTooMany
	}
	viewer, err := g.Store.GitHubViewerID(ctx)
	if err != nil {
		return nil, err
	}
	if viewer == "" {
		return nil, ErrGitHubNotSynced
	}
	var specs []string
	if g.Scope != nil {
		specs = g.Scope.Projects()
	}
	projects, err := g.Items.GitHubProjectRows(ctx, specs)
	if err != nil {
		return nil, err
	}
	writes := make([]readmodel.GitHubFieldWrite, 0, len(changes))
	items := make([]ghmodel.ProjectItem, 0, len(changes))
	project := ""
	for _, c := range changes {
		w, item, err := g.write(ctx, specs, projects, c)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.Item, err)
		}
		if project != "" && w.Project != project {
			return nil, ErrGitHubTooMany
		}
		project = w.Project
		w.By, w.Viewer = g.By, viewer
		writes = append(writes, w)
		items = append(items, item)
	}
	if g.Allow != nil { // every field resolved, then checked: none is queued if one is refused
		for _, w := range writes {
			if err := g.Allow(w.Field, w.FieldName); err != nil {
				return nil, err
			}
		}
	}
	q, err := g.Store.QueueGitHubFields(ctx, writes, g.Clock())
	if err != nil {
		return nil, err
	}
	for i := range q {
		if i < len(writes) {
			q[i].Repo, q[i].Number, q[i].Field, q[i].Value = items[i].Repo, items[i].Number, writes[i].FieldName, writes[i].Display
			if items[i].Type == ghmodel.ItemDraft || items[i].Repo == "" {
				q[i].Draft = items[i].Title
			}
		}
	}
	return q, nil
}

// write is change c as queued, and its item.
func (g *GitHubFields) write(ctx context.Context, specs []string, projects []readmodel.GitHubProjectRow, c GitHubFieldChange) (readmodel.GitHubFieldWrite, ghmodel.ProjectItem, error) {
	if !IsGitHubItemID(c.Item) {
		return readmodel.GitHubFieldWrite{}, ghmodel.ProjectItem{}, ErrGitHubNotAnItem
	}
	row, err := g.Items.GitHubItemRow(ctx, specs, c.Item)
	if errors.Is(err, readmodel.ErrNotFound) {
		return readmodel.GitHubFieldWrite{}, row.Item, readmodel.ErrGitHubItemGone
	}
	if err != nil {
		return readmodel.GitHubFieldWrite{}, row.Item, err
	}
	w, err := g.fieldWrite(row, projects, c)
	return w, row.Item, err
}

// fieldWrite is change c of item row, checked against its project's definition.
func (g *GitHubFields) fieldWrite(row readmodel.GitHubItemRow, projects []readmodel.GitHubProjectRow, c GitHubFieldChange) (readmodel.GitHubFieldWrite, error) {
	var p *readmodel.GitHubProjectRow
	for i := range projects {
		if projects[i].ID == row.ProjectID && projects[i].ID != "" {
			p = &projects[i]
		}
	}
	if p == nil {
		return readmodel.GitHubFieldWrite{}, readmodel.ErrGitHubItemGone
	}
	if p.Missing != "" || !p.CanUpdate {
		return readmodel.GitHubFieldWrite{}, ErrGitHubReadOnly
	}
	f, err := pick(p.Fields, strings.TrimSpace(c.Field), func(f ghmodel.ProjectField) (string, string) { return f.ID, f.Name }, ErrGitHubUnknownField)
	if err != nil {
		return readmodel.GitHubFieldWrite{}, err
	}
	w := readmodel.GitHubFieldWrite{Item: row.ID, Project: p.ID, Field: f.ID, FieldName: f.Name, Type: f.Type, ItemName: row.Item.Title}
	v := oneline.Seen(c.Value)
	if c.Clear || f.Type == ghmodel.FieldText && strings.TrimSpace(v) == "" { // an empty text is none
		return w, nil
	}
	w.Value, w.Display, err = fieldValue(f, v, g.Clock)
	return w, err
}

// GitHubPushNote says what the send right after a change of GitHub's fields did (rep),
// for the CLI and the MCP tools, in l; fromGH: the token is gh's.
func GitHubPushNote(l i18n.Lang, rep PushReport, fromGH bool) string {
	res := rep.Result
	switch {
	case rep.Outcome == PushBusy:
		return tGitHubPushBusy.In(l)
	case res == nil || rep.Err != nil && res.Sent == 0:
		if rep.LoginHelp != "" {
			return tGitHubQueuedOfflineHelp.F(l, rep.LoginHelp)
		}
		return tGitHubQueuedOffline.In(l)
	case res.Held != "":
		return tGitHubHeldKept.F(l, readmodel.GitHubHeldMessage(l, res.Held, res.HeldUntil, fromGH))
	case len(res.Discarded) > 0:
		return tGitHubDiscarded.In(l)
	case res.Conflicts > 0:
		return tGitHubConflict.In(l)
	case res.Failed > 0:
		return tGitHubFailed.In(l)
	case res.Remaining > 0:
		return tGitHubQueued.In(l)
	}
	return tGitHubSent.In(l)
}

// pick is the one of xs whose id is v, else whose name (spaces around it not minded) is v,
// else the only one whose name is v but for case (design 3 章); none or several: unknown,
// with the names to choose from.
func pick[T any](xs []T, v string, idName func(T) (string, string), unknown error) (T, error) {
	var zero T
	var folded []T
	names := make([]string, 0, len(xs))
	for _, x := range xs {
		id, name := idName(x)
		name = strings.TrimSpace(name)
		if id == v || name == v {
			return x, nil
		}
		if strings.EqualFold(name, v) {
			folded = append(folded, x)
		}
		names = append(names, name)
	}
	if len(folded) == 1 {
		return folded[0], nil
	}
	return zero, i18n.Errorf(tGitHubPickFrom, unknown, v, joined{names, tListSep})
}

// fieldValue reads v, typed for field f, as the outbox keeps it, and as shown.
func fieldValue(f ghmodel.ProjectField, v string, clock Clock) (any, string, error) {
	v = strings.TrimSpace(v)
	switch f.Type {
	case ghmodel.FieldSingleSelect:
		o, err := pick(f.Options, v, func(o ghmodel.FieldOption) (string, string) { return o.ID, o.Name }, ErrGitHubUnknownOption)
		return o.ID, o.Name, err
	case ghmodel.FieldIteration:
		it, err := pick(f.Iterations, v, func(it ghmodel.Iteration) (string, string) { return it.ID, it.Title }, ErrGitHubUnknownOption)
		return it.ID, it.Title, err
	case ghmodel.FieldDate:
		d, err := dates.Parse(v, clock())
		if err != nil || d == "" {
			return nil, "", fmt.Errorf("%w: %s", ErrGitHubBadValue, v)
		}
		return d, d, nil
	case ghmodel.FieldNumber:
		n, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, "", fmt.Errorf("%w: %s", ErrGitHubBadValue, v)
		}
		return n, strconv.FormatFloat(n, 'f', -1, 64), nil
	case ghmodel.FieldText:
		if err := outbox.CheckGitHubText(v); err != nil {
			return nil, "", err
		}
		return v, v, nil
	}
	return nil, "", ErrGitHubFieldNotKind
}

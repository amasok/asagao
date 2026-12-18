package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
)

// quickAddJSON is what `task create --quick --json` says it read from the name.
type quickAddJSON struct {
	Name         string   `json:"name"`
	Due          string   `json:"due_on,omitempty"`
	Assignee     string   `json:"assignee_gid,omitempty"`
	Tags         []string `json:"tag_gids,omitempty"`
	Subtype      string   `json:"resource_subtype,omitempty"`
	CustomType   string   `json:"custom_type_gid,omitempty"`
	Unread       string   `json:"unread,omitempty"`
	UnreadReason string   `json:"unread_reason,omitempty"`
}

func newQuickAddJSON(l i18n.Lang, q usecase.QuickAddResult) *quickAddJSON {
	j := &quickAddJSON{Name: q.Name, Due: q.Due, Subtype: q.Subtype, CustomType: q.CustomType,
		Unread: q.Unread, UnreadReason: q.UnreadReason(l)}
	if q.Assignee != nil {
		j.Assignee = q.Assignee.GID
	}
	for _, t := range q.Tags {
		j.Tags = append(j.Tags, t.GID)
	}
	return j
}

// readQuickAdd reads the quick-add tokens at the end of o.name (app.ParseQuickAdd) into o:
// the name loses them, and the assignee, due date, tags and type are set. A token that
// names what a flag also gives (--due, --assignee, --type) is an error, before anything is
// written. type: reads the custom types of --project (resolved first; a task in no project,
// or one that does not resolve, reads the three task types only; Create says why the
// project does not resolve).
func readQuickAdd(ctx context.Context, st *Local, o *createOpts, now time.Time) (*usecase.QuickAddResult, error) {
	if o.localOnly || usecase.LocalOnly(o.parent) || usecase.LocalOnly(o.project) || usecase.LocalOnly(o.section) {
		// a local-only task is a task or a milestone: any other type: stays in the name, as in the TUI (Issue #293)
		return readQuickAddLocal(o, now)
	}
	var project string
	if o.project != "" && o.parent == "" && !o.localOnly {
		project, _ = st.App.Query().ResolveProject(ctx, o.project)
	}
	q, err := st.App.QuickAdd().In(project).ReadFinding(ctx, o.names, o.name, now)
	if err != nil {
		return nil, err
	}
	if q.Due != "" && o.due != "" {
		return nil, i18n.Errorf(tQuickDue)
	}
	if q.Assignee != nil && o.assignee != "" {
		return nil, i18n.Errorf(tQuickAssignee)
	}
	if q.Subtype != "" && o.subtype != "" {
		return nil, i18n.Errorf(tQuickType)
	}
	o.name = q.Name
	if q.Due != "" {
		o.due = q.Due
	}
	switch {
	case q.CustomType != "": // by its gid: Create finds it among the project's again
		o.subtype = q.CustomType
	case q.Subtype != "":
		o.subtype = q.Subtype
	}
	switch {
	case q.AssigneeIsMe:
		o.assignee = "me" // the store's MeGID, even when I am not in the users table
	case q.Assignee != nil:
		o.assignee = q.Assignee.GID
	}
	for _, t := range q.Tags {
		o.tags = append(o.tags, t.GID)
	}
	return &q, nil
}

// readQuickAddLocal is readQuickAdd for a local-only task (--local-only, or a desk: parent,
// project or section): as the TUI's, the due date and a type: of a task or a milestone are
// read (app.ParseQuickAddDates, Issue #293); @name, #tag and any other type:… stay in the
// name (a local-only task has none of them), and MarksKept and TypeKept say so.
func readQuickAddLocal(o *createOpts, now time.Time) (*usecase.QuickAddResult, error) {
	q, _ := usecase.ParseQuickAddDates(o.name, now)
	if q.Due != "" && o.due != "" {
		return nil, i18n.Errorf(tQuickDue)
	}
	if q.Subtype != "" && o.subtype != "" {
		return nil, i18n.Errorf(tQuickType)
	}
	o.name = q.Name
	if q.Due != "" {
		o.due = q.Due
	}
	if q.Subtype != "" {
		o.subtype = q.Subtype
	}
	return &q, nil
}

// printQuickAdd says what --quick read, and which token it did not read and why.
func printQuickAdd(w io.Writer, l i18n.Lang, q usecase.QuickAddResult) {
	if s := q.Read(l); s != "" {
		fmt.Fprintln(w, tQuickRead.F(l, s))
	}
	if s := q.Problem(l); s != "" {
		fmt.Fprintln(w, s)
	}
	if q.MarksKept {
		fmt.Fprintln(w, tQuickMarksKept.In(l))
	}
	if q.TypeKept {
		fmt.Fprintln(w, tQuickTypeKept.In(l))
	}
}

// nameFinder looks names the cache lacks up in Asana (app.NameFinder), through a syncer
// made only when a name needs it. Without a login (or with --dry-run) nothing is looked up.
func (a *app) nameFinder(st *Local) usecase.NameFinder { return &lazyFinder{a: a, st: st} }

type lazyFinder struct {
	a    *app
	st   *Local
	done bool
	s    usecase.AsanaOnline
	err  error
}

// syncer makes the syncer the first time, and gives the same one (or error) after that.
func (l *lazyFinder) syncer(ctx context.Context) (usecase.AsanaOnline, error) {
	if !l.done {
		l.done = true
		l.s, l.err = l.a.onlineAsana(ctx, l.st)
	}
	return l.s, l.err
}

// findTimeout bounds one lookup: a name is a convenience, so a slow Asana (retrying a 429
// or a 5xx) does not hold the write up for long.
const findTimeout = 10 * time.Second

func (l *lazyFinder) FindUsers(ctx context.Context, q string) (int, error) {
	s, err := l.syncer(ctx)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, findTimeout)
	defer cancel()
	return s.FindUsers(ctx, q)
}

func (l *lazyFinder) FindTags(ctx context.Context, q string) (int, error) {
	s, err := l.syncer(ctx)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, findTimeout)
	defer cancel()
	return s.FindTags(ctx, q)
}

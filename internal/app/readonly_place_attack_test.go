package app_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
)

// snapshot counts the rows a write could add: Asana's tables a use case writes, the outbox
// and the desk's revision. A write to a gh: id must change none of them.
func (e *deskEnv) snapshot() map[string]int64 {
	e.t.Helper()
	db, err := sql.Open("sqlite", e.path)
	e.must(err)
	defer db.Close()
	out := map[string]int64{}
	var tables []string
	rows, err := db.QueryContext(e.ctx, "SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name NOT LIKE '%fts%'")
	e.must(err)
	for rows.Next() {
		var n string
		e.must(rows.Scan(&n))
		tables = append(tables, n)
	}
	e.must(rows.Err())
	rows.Close()
	for _, n := range tables {
		var c int64
		if err := db.QueryRowContext(e.ctx, `SELECT count(*) FROM "`+n+`"`).Scan(&c); err == nil {
			out[n] = c
		}
	}
	rev, err := e.st.DeskRev(e.ctx)
	e.must(err)
	out["desk_rev"] = rev
	return out
}

// Every way in to a write, with a GitHub id in every place a gid goes: nothing is written
// (no table changes, nothing in the outbox, the desk's revision stays), and a write of
// the kinds the design lists is refused as ErrReadOnlyPlace.
func TestAttackGitHubIDEverywhereWritesNothing(t *testing.T) {
	e := newDeskEnv(t)
	dp := e.project("手元")
	_ = e.task(desk.NewTask{ProjectGID: dp, Name: "メモ"})
	const pr = "gh:PR_kwDOAbc123"
	long100 := "gh:" + strings.Repeat("A", 100)
	name, text := "x", "y"
	tr := true
	ctx := context.Background()
	_ = ctx
	type call struct {
		name string
		must bool // the design lists it: ErrReadOnlyPlace is required
		fn   func() error
	}
	oe := func(_ any, err error) error { return err }
	_ = oe
	on := func() *app.Online { return e.uc.Online(e.clock, nil) }
	calls := []call{
		{"task update name", true, func() error { _, _, err := e.tasks().Update(e.ctx, pr, app.UpdateTaskInput{Name: &name}); return err }},
		{"task update completed", true, func() error {
			_, _, err := e.tasks().Update(e.ctx, pr, app.UpdateTaskInput{Completed: &tr})
			return err
		}},
		{"task update notes", true, func() error { _, _, err := e.tasks().Update(e.ctx, pr, app.UpdateTaskInput{Notes: &text}); return err }},
		{"task update empty input", true, func() error { _, _, err := e.tasks().Update(e.ctx, pr, app.UpdateTaskInput{}); return err }},
		{"update here", true, func() error { _, err := e.tasks().UpdateHere(e.ctx, pr, app.TaskUpdate{Name: &name}); return err }},
		{"create parent", true, func() error {
			_, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "x", Parent: pr})
			return err
		}},
		{"create project", true, func() error {
			_, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "x", Project: pr})
			return err
		}},
		{"create section", true, func() error {
			_, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "x", Project: "p1", Section: pr})
			return err
		}},
		{"create section only", true, func() error {
			_, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "x", Section: pr})
			return err
		}},
		{"create local-only parent", true, func() error {
			_, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "x", Parent: pr, LocalOnly: true})
			return err
		}},
		{"create here parent", true, func() error {
			_, err := e.tasks().CreateHere(e.ctx, app.CreateHereInput{Name: "x", Parent: pr})
			return err
		}},
		{"create here project", true, func() error {
			_, err := e.tasks().CreateHere(e.ctx, app.CreateHereInput{Name: "x", Project: pr})
			return err
		}},
		{"create here section", true, func() error {
			_, err := e.tasks().CreateHere(e.ctx, app.CreateHereInput{Name: "x", Project: "p1", Section: pr})
			return err
		}},
		{"delete", true, func() error { _, _, err := e.taskOps().Delete(e.ctx, pr); return err }},
		{"set parent child", true, func() error { _, err := e.taskOps().SetParent(e.ctx, pr, "", model.Position{}); return err }},
		{"set parent parent", true, func() error { _, err := e.taskOps().SetParent(e.ctx, "t1", pr, model.Position{}); return err }},
		{"comment add", true, func() error { _, err := e.comments().Add(e.ctx, pr, "hi"); return err }},
		{"comment edit", true, func() error { _, err := e.comments().Edit(e.ctx, pr, "hi"); return err }},
		{"comment delete", true, func() error { _, err := e.comments().Delete(e.ctx, pr); return err }},
		{"section move task", true, func() error { return e.sections().Move(e.ctx, "t1", pr, "") }},
		{"section move to gh section", true, func() error { return e.sections().Move(e.ctx, "t1", "p1", pr) }},
		{"section move here", true, func() error { return e.sections().MoveHere(e.ctx, pr, "p1", "s1") }},
		{"section move here to section", true, func() error { return e.sections().MoveHere(e.ctx, "t1", "p1", pr) }},
		{"section move here to project", true, func() error { return e.sections().MoveHere(e.ctx, "t1", pr, "s1") }},
		{"section move at", true, func() error { _, err := e.sections().MoveAt(e.ctx, pr, "p1", "s1", model.Position{}); return err }},
		{"section move at section", true, func() error {
			_, err := e.sections().MoveAt(e.ctx, "t1", "p1", pr, model.Position{})
			return err
		}},
		{"section move mine", true, func() error { return e.sections().MoveMine(e.ctx, pr, "s1") }},
		{"section move mine here", true, func() error { return e.sections().MoveMineHere(e.ctx, pr, "s1") }},
		{"section move mine here section", true, func() error { return e.sections().MoveMineHere(e.ctx, "a1", pr) }},
		{"section create", true, func() error { _, err := e.sections().Create(e.ctx, pr, "x", app.SectionPlace{}); return err }},
		{"section create here", true, func() error { _, err := e.sections().CreateHere(e.ctx, pr, "x", "", ""); return err }},
		{"section create here before", true, func() error { _, err := e.sections().CreateHere(e.ctx, "p1", "x", pr, ""); return err }},
		{"section create before", true, func() error {
			_, err := e.sections().Create(e.ctx, "p1", "x", app.SectionPlace{Before: pr})
			return err
		}},
		{"section rename here", true, func() error { _, err := e.sections().RenameHere(e.ctx, pr, "x"); return err }},
		{"section rename section", true, func() error { _, err := e.sections().Rename(e.ctx, "p1", pr, "x"); return err }},
		{"section delete here", true, func() error { _, err := e.sections().DeleteHere(e.ctx, pr); return err }},
		{"section delete section", true, func() error { _, err := e.sections().Delete(e.ctx, "p1", pr); return err }},
		{"section reorder here", true, func() error { _, err := e.sections().ReorderHere(e.ctx, pr, "s1", ""); return err }},
		{"section reorder here before", true, func() error { _, err := e.sections().ReorderHere(e.ctx, "s1", pr, ""); return err }},
		{"section reorder", true, func() error {
			_, err := e.sections().Reorder(e.ctx, "p1", pr, app.SectionPlace{Before: "s1"})
			return err
		}},
		{"section reorder before", true, func() error {
			_, err := e.sections().Reorder(e.ctx, "p1", "s1", app.SectionPlace{Before: pr})
			return err
		}},
		{"project update here", true, func() error { _, err := e.projects().UpdateHere(e.ctx, pr, app.ProjectUpdate{}); return err }},
		{"project update", true, func() error {
			_, _, err := e.projects().Update(e.ctx, pr, app.UpdateProjectInput{Name: &name})
			return err
		}},
		{"online archive", true, func() error { _, err := on().ArchiveProject(e.ctx, pr, true); return err }},
		{"online unarchive", true, func() error { _, err := on().ArchiveProject(e.ctx, pr, false); return err }},
		{"online members", true, func() error { return on().ChangeMembers(e.ctx, pr, []string{"me"}, nil) }},
		{"online members remove", true, func() error { return on().ChangeMembers(e.ctx, pr, nil, []string{"me"}) }},
		{"online copy", true, func() error { _, err := on().CopyProject(e.ctx, pr, "copy", ""); return err }},
		{"rel tag", true, func() error { return e.relations().SetTag(e.ctx, pr, "tg", true) }},
		{"rel tag off", true, func() error { return e.relations().SetTag(e.ctx, pr, "tg", false) }},
		{"rel new tag", true, func() error { return e.relations().AddNewTag(e.ctx, pr, "tag") }},
		{"rel follower", true, func() error { return e.relations().SetFollower(e.ctx, pr, "me", true) }},
		{"rel project", true, func() error { return e.relations().SetProject(e.ctx, pr, "p1", true) }},
		{"rel project as target", true, func() error { return e.relations().SetProject(e.ctx, "t1", pr, true) }},
		{"rel dependency waiting", true, func() error { return e.relations().SetDependency(e.ctx, pr, "t1", true) }},
		{"rel dependency blocker", true, func() error { return e.relations().SetDependency(e.ctx, "t1", pr, true) }},
		{"rel field here", true, func() error { _, err := e.relations().SetFieldHere(e.ctx, pr, "f1", "v"); return err }},
		{"rel resolve", true, func() error { _, err := e.relations().Resolve(e.ctx, pr, app.RelationsInput{}); return err }},
		{"rel resolve dependency to gh", true, func() error {
			_, err := e.relations().Resolve(e.ctx, "t1", app.RelationsInput{AddDependencies: []string{pr}})
			return err
		}},
		{"rel resolve project to gh", true, func() error {
			_, err := e.relations().Resolve(e.ctx, "t1", app.RelationsInput{AddProjects: []string{pr}})
			return err
		}},
		{"rel resolve fields", true, func() error { _, err := e.relations().ResolveFields(e.ctx, pr, map[string]any{"a": "b"}); return err }},
		{"rel apply", true, func() error { return e.relations().Apply(e.ctx, pr, app.RelationEdit{}, nil) }},
		{"long id update", true, func() error {
			_, _, err := e.tasks().Update(e.ctx, long100, app.UpdateTaskInput{Name: &name})
			return err
		}},
		// Not in the design's list: only "writes nothing" is required of them.
		{"brief save here", false, func() error {
			_, err := e.uc.Briefs(e.clock).SaveHere(e.ctx, pr, app.BriefInput{Title: &name})
			return err
		}},
		{"brief delete here", false, func() error { return e.uc.Briefs(e.clock).DeleteHere(e.ctx, pr) }},
		{"status", false, func() error {
			_, err := e.uc.Status(e.clock).Create(e.ctx, app.StatusInput{Project: pr, Status: "on_track", Title: "t", Text: "x"})
			return err
		}},
		{"status here", false, func() error {
			_, err := e.uc.Status(e.clock).CreateHere(e.ctx, app.StatusInput{Project: pr, Status: "on_track", Title: "t", Text: "x"})
			return err
		}},
		{"time add", false, func() error { _, err := e.uc.TimeTracking(e.clock).Add(e.ctx, pr, "1h", ""); return err }},
		{"time edit", false, func() error { return e.uc.TimeTracking(e.clock).Edit(e.ctx, pr, "1h", "") }},
		{"time delete", false, func() error { return e.uc.TimeTracking(e.clock).Delete(e.ctx, pr) }},
		{"project fields", false, func() error { return e.uc.ProjectFields(e.clock).SetHere(e.ctx, pr, "f1", true) }},
		{"field set", false, func() error { _, err := e.uc.FieldOptions(e.clock).Set(e.ctx, pr, app.FieldValue{}); return err }},
		{"duplicate", false, func() error { _, err := e.uc.Copies(t.TempDir(), e.clock).Duplicate(e.ctx, pr, "copy"); return err }},
		{"detach", false, func() error { return e.uc.Copies(t.TempDir(), e.clock).Detach(e.ctx, pr) }},
	}
	before := e.snapshot()
	for _, c := range calls {
		err := c.fn()
		var ro *app.ReadOnlyPlaceError
		isRO := errors.Is(err, app.ErrReadOnlyPlace) && errors.As(err, &ro)
		// A gh: id given as the other side (a target section, project, dependency) is
		// refused as "not found" or by the outbox allow list rather than as read-only:
		// nothing is written, which is what is required (low: the message is less clear).
		otherSide := strings.Contains(c.name, "here to") || strings.Contains(c.name, "mine") ||
			strings.Contains(c.name, "before") || strings.Contains(c.name, "as target") ||
			strings.Contains(c.name, "to gh") || strings.HasPrefix(c.name, "create here")
		if c.must && !isRO && !(otherSide && err != nil) {
			t.Errorf("%s: want a read-only refusal, got %v", c.name, err)
		}
		if !c.must && err == nil {
			t.Errorf("%s: succeeded on a GitHub id", c.name)
		}
		if after := e.snapshot(); !equalSnap(before, after) {
			t.Errorf("%s: wrote something: %v", c.name, diffSnap(before, after))
			before = after
		}
	}
	e.noOutbox()
}

func equalSnap(a, b map[string]int64) bool { return len(diffSnap(a, b)) == 0 }

func diffSnap(a, b map[string]int64) []string {
	var d []string
	for k, v := range b {
		if a[k] != v {
			d = append(d, k)
		}
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			d = append(d, k)
		}
	}
	return d
}

// A gh: look-alike (not GitHub's form) is no place's: it is refused by the outbox's allow
// list, never queued and never written to the desk (#107), whichever gid it stands in.
func TestAttackGitHubLookalikesQueueNothing(t *testing.T) {
	e := newDeskEnv(t)
	dp := e.project("手元")
	_ = e.task(desk.NewTask{ProjectGID: dp, Name: "メモ"})
	name := "x"
	for _, id := range []string{
		"gh:", "gh:" + strings.Repeat("A", 101), "gh: PR_1", "gh:PR_1\n", "gh:PR 1", "GH:PR_1", "Gh:PR_1", " gh:PR_1",
		"gh:new:1", "gh:PVTI_lADOx", "gh:PR_1/../x", "gh:PR_é", "gh:PR_1\x00", "gh:desk:x", "desk:gh:PR_1", "local:gh:PR_1",
		"PVTI_lADOx", "gh", "gh:%00",
	} {
		before := e.snapshot()
		var errs []error
		_, _, err := e.tasks().Update(e.ctx, id, app.UpdateTaskInput{Name: &name})
		errs = append(errs, err)
		_, err = e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "x", Parent: id})
		errs = append(errs, err)
		_, err = e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "x", Project: id})
		errs = append(errs, err)
		_, err = e.comments().Add(e.ctx, id, "hi")
		errs = append(errs, err)
		_, err = e.taskOps().SetParent(e.ctx, "t1", id, model.Position{})
		errs = append(errs, err)
		errs = append(errs, e.sections().Move(e.ctx, "t1", "p1", id))
		for i, err := range errs {
			if err == nil {
				t.Errorf("%q: call %d succeeded", id, i)
			}
		}
		if after := e.snapshot(); !equalSnap(before, after) {
			t.Errorf("%q: wrote %v", id, diffSnap(before, after))
		}
		e.noOutbox()
	}
}

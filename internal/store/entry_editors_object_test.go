package store

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The entries of things that are not tasks, and GitHub's (Issue #387 段 4c, openspec/
// changes/outbox-core design-edit.md 2 章): what each changes as entries are compared, what
// is refused with which words, and what is under a later change.

// What every kind of entry changes, as those stacked on it are compared: of a kind that is
// not changed in an approval too (a delete queued later is a change of the thing).
func TestKeysOfEveryKind(t *testing.T) {
	want := map[Kind]string{
		OpUpdateTask: "due_on name", OpCreateTask: "name project workspace", OpAddComment: "text", OpUpdateStory: "text",
		OpMoveTask: "project:p1", OpSetParent: "parent", OpSetCustomField: readmodel.AwaitingKey("f1"),
		OpAddTag: "tag:g1", OpRemoveTag: "tag:g1", OpAddFollower: "follower:u1", OpRemoveFollower: "follower:u1",
		OpAddProject: "project:p1", OpRemoveProject: "project:p1", OpAddDependency: "dependency:t2", OpRemoveDependency: "dependency:t2",
		OpUpdateProject: "project.due_on project.notes", OpUpdateTag: "tag.color tag.name", OpUpdateBrief: "brief.text brief.title",
		OpCreateSection: "section.name section.position", OpRenameSection: "section.name", OpInsertSection: "section.position",
		OpDeleteSection: "section.name section.position",
		OpAddTimeEntry:  "time:te1", OpUpdateTimeEntry: "time:te1", OpDeleteTimeEntry: "time:te1",
		OpMoveMySection: "my_section", outbox.KindGitHubSetField: "github:f1",
	}
	payloads := map[Kind]map[string]any{
		OpUpdateTask: {"name": "x", "due_on": "2026-12-24"}, OpCreateTask: {"name": "x", "project": "p1"},
		OpAddComment: {"text": "x"}, OpUpdateStory: {"story": "c1", "text": "x"},
		OpMoveTask: {"project": "p1", "section": "s1"}, OpSetParent: {"parent": "t2"}, OpSetCustomField: {"field": "f1", "value": "x"},
		OpAddTag: {"tag": "g1"}, OpRemoveTag: {"tag": "g1"}, OpAddFollower: {"user": "u1"}, OpRemoveFollower: {"user": "u1"},
		OpAddProject: {"project": "p1"}, OpRemoveProject: {"project": "p1"}, OpAddDependency: {"dependency": "t2"},
		OpRemoveDependency: {"dependency": "t2"},
		OpUpdateProject:    {"notes": "x", "html_notes": "x", "due_on": "2026-12-24"}, OpUpdateTag: {"name": "x", "color": "none", "workspace": "w1"},
		OpUpdateBrief:   {"title": "x", "text": "x", "html_text": "x"},
		OpCreateSection: {"project": "p1", "name": "x", "after": "s1"}, OpRenameSection: {"name": "x"},
		OpInsertSection: {"project": "p1", "name": "x", "before": "s1"}, OpDeleteSection: {"project": "p1", "name": "x"},
		OpAddTimeEntry: {"entry": "te1", "duration_minutes": 5.0}, OpUpdateTimeEntry: {"entry": "te1", "duration_minutes": 5.0},
		OpDeleteTimeEntry: {"entry": "te1"}, OpMoveMySection: {"section": "m1", "workspace": "w1"},
		outbox.KindGitHubSetField: {"project": "gh:P", "field": "f1", "type": "text", "value": "x"},
	}
	for _, k := range append(outbox.AllKinds(), "made_up") {
		keys := slices.Clone(editKeys(Op{Kind: k, TaskGID: "x", Payload: payloads[k]}))
		slices.Sort(keys)
		if got := strings.Join(keys, " "); got != want[k] {
			t.Errorf("%s changes %q, want %q", k, got, want[k])
		}
	}
	for _, c := range []struct {
		op   Op
		want string
	}{
		{Op{Kind: OpUpdateBrief, Payload: map[string]any{"delete": true}}, "brief.text brief.title"},
		{Op{Kind: OpUpdateBrief, Payload: map[string]any{"title": "x"}}, "brief.title"},
		{Op{Kind: OpCreateSection, Payload: map[string]any{"project": "p1", "name": "x"}}, "section.name"},
	} {
		if got := strings.Join(editKeys(c.op), " "); got != c.want {
			t.Errorf("%s %v changes %q, want %q", c.op.Kind, c.op.Payload, got, c.want)
		}
	}
}

// An entry is not changed under a later change of the same field of the same thing. Only
// the fields a person changes are compared: a later change of another one the entry holds
// is not under it.
func TestEditObjectStackedByLater(t *testing.T) {
	user := asTUI(context.Background())
	project := func(ch map[string]any) func(*Store, context.Context) error {
		return func(s *Store, ctx context.Context) error { return s.UpdateProjectLocal(ctx, "p1", ch, testNow) }
	}
	tag := func(ch map[string]any) func(*Store, context.Context) error {
		return func(s *Store, ctx context.Context) error { return s.UpdateTagLocal(ctx, "g1", ch, testNow) }
	}
	rename := func(g, name string) func(*Store, context.Context) error {
		return func(s *Store, ctx context.Context) error { return s.RenameSectionLocal(ctx, g, name, testNow) }
	}
	move := func(g, before, after string) func(*Store, context.Context) error {
		return func(s *Store, ctx context.Context) error { return s.MoveSectionLocal(ctx, g, before, after, testNow) }
	}
	minutes := func(g string, n int) func(*Store, context.Context) error {
		return func(s *Store, ctx context.Context) error {
			return s.UpdateTimeEntryLocal(ctx, g, n, "2026-12-18", testNow)
		}
	}
	mine := func(sec string) func(*Store, context.Context) error {
		return func(s *Store, ctx context.Context) error { return s.MoveMySectionLocal(ctx, "t1", sec, testNow) }
	}
	brief := func(title string) func(*Store, context.Context) error {
		return func(s *Store, ctx context.Context) error {
			return s.UpdateProjectBriefLocal(ctx, "p1", BriefEdit{Title: title, Text: title, HTMLText: "<body>" + title + "</body>"}, testNow)
		}
	}
	both := map[string]any{"due_on": "2026-12-31", "owner": "u1"}
	for _, c := range []struct {
		name         string
		queue, later func(*Store, context.Context) error
		set          map[string]any
		field        string // "": taken
	}{
		{"project, the same field", project(both), project(map[string]any{"due_on": "2027-01-31"}), map[string]any{"due_on": "2027-01-15"}, "project.due_on"},
		{"project, another field it holds", project(both), project(map[string]any{"due_on": "2027-01-31"}), map[string]any{"owner": "u3"}, ""},
		{"project, a field added", project(both), project(map[string]any{"color": "dark-red"}), map[string]any{"color": "dark-blue"}, "project.color"},
		{"tag, the same field", tag(map[string]any{"name": "一", "color": "dark-red"}), tag(map[string]any{"name": "二"}), map[string]any{"name": "三"}, "tag.name"},
		{"tag, another field it holds", tag(map[string]any{"name": "一", "color": "dark-red"}), tag(map[string]any{"name": "二"}), map[string]any{"color": "dark-blue"}, ""},
		{"brief", brief("一"), brief("二"), map[string]any{"title": "三"}, "brief.title"},
		{"section, renamed again", rename("s1", "一"), rename("s1", "二"), map[string]any{"name": "三"}, "section.name"},
		{"section, moved since", rename("s1", "一"), move("s1", "", "s2"), map[string]any{"name": "三"}, ""},
		{"section, moved again", move("s1", "", "s2"), move("s1", "", "s5"), map[string]any{"before": "s5"}, "section.position"},
		{"section, renamed since", move("s1", "", "s2"), rename("s1", "二"), map[string]any{"before": "s5"}, ""},
		{"section, deleted since", rename("s5", "一"), func(s *Store, ctx context.Context) error {
			return s.DeleteSectionLocal(ctx, "s5", testNow)
		}, map[string]any{"name": "三"}, "section.name"},
		{"time, changed again", minutes("te1", 40), minutes("te1", 50), map[string]any{"duration_minutes": 45}, "time:te1"},
		{"time, deleted since", minutes("te1", 40), func(s *Store, ctx context.Context) error {
			return s.DeleteTimeEntryLocal(ctx, "te1", testNow)
		}, map[string]any{"entered_on": "2026-12-16"}, "time:te1"},
		{"time, another one changed", minutes("te1", 40), minutes("te2", 50), map[string]any{"duration_minutes": 45}, ""},
		{"my section", mine("m2"), mine("m1"), map[string]any{"section": "m3"}, "my_section"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := revertStore(t)
			execAll(t, s, []string{"UPDATE tasks SET assignee_gid = 'me' WHERE gid = 't1'",
				"INSERT INTO time_entries(gid, task_gid, duration_minutes, entered_on) VALUES('te2', 't1', 10, '2026-12-17')"})
			ctx := asBatch(testApprovalID, "理由")
			must(t, c.queue(s, ctx))
			oneEntry(t, s, ctx)
			must(t, c.later(s, user))
			edit := func() error { _, err := editSet(s, 1, c.set); return err }
			if c.field != "" {
				stackedOn(t, s, c.field, edit)
				return
			}
			if err := edit(); err != nil {
				t.Fatal(err)
			}
			p := entryOf(t, s, 1).Payload
			for k, v := range c.set {
				if !sameJSON(p[k], v) {
					t.Errorf("%s = %v, want %v", k, p[k], v)
				}
			}
		})
	}
}

func TestEditGitHubFieldStackedByLater(t *testing.T) {
	st := ghEditStore(t)
	queueGitHubAs(t, st, testApprovalID, statusWrite("O_b"))
	points := statusWrite(3.0)
	points.Field, points.FieldName, points.Type = "F_num", "Points", outbox.FieldNumber
	later := func(w readmodel.GitHubFieldWrite) {
		_, err := st.QueueGitHubFields(asTUI(context.Background()), []readmodel.GitHubFieldWrite{w}, testNow)
		must(t, err)
	}
	later(points) // (another field of the item)
	if _, err := editSet(st, 1, map[string]any{"value": "O_a"}); err != nil {
		t.Fatal(err)
	}
	if got := cacheStr(t, st, "SELECT field_values FROM gh_project_items WHERE id = 'gh:PVTI_1'"); !strings.Contains(got, "3") {
		t.Errorf("values = %s", got)
	}
	later(statusWrite("O_c"))
	var se *approval.StackedError
	if _, err := editSet(st, 1, map[string]any{"value": "O_b"}); !errors.As(err, &se) || se.Field != "github:F_status" {
		t.Errorf("err = %v", err)
	}
}

// What is refused, with which words, and nothing is written.
func TestEditObjectEntryWords(t *testing.T) {
	type refusal struct {
		set  map[string]any
		says string
	}
	bad := func(k, v string) string { return tEditBadChoice.F(i18n.Ja, k, v) }
	name := func(v string) string { return i18n.Message(i18n.Ja, desk.CheckSectionName(v)) }
	const others = "local:others"
	for _, c := range []struct {
		name  string
		queue func(*Store, context.Context) error
		tries []refusal
	}{
		{"project", func(s *Store, ctx context.Context) error {
			return s.UpdateProjectLocal(ctx, "p1", map[string]any{"due_on": "2026-12-31"}, testNow)
		}, []refusal{
			{map[string]any{"owner": "uw"}, tEditNoPerson.F(i18n.Ja, "uw")},
			{map[string]any{"color": "rainbow"}, bad("color", "rainbow")},
		}},
		{"tag", func(s *Store, ctx context.Context) error {
			return s.UpdateTagLocal(ctx, "g1", map[string]any{"name": "一"}, testNow)
		}, []refusal{
			{map[string]any{"name": " "}, name("")},
			{map[string]any{"color": "rainbow"}, bad("color", "rainbow")},
		}},
		{"status", func(s *Store, ctx context.Context) error {
			_, err := s.CreateStatusLocal(ctx, "p1", "on_track", "題", "本文", "<body>本文</body>", UserRef{}, testNow)
			return err
		}, []refusal{{map[string]any{"status_type": "fine"}, bad("status_type", "fine")}}},
		{"section made", func(s *Store, ctx context.Context) error {
			_, err := s.CreateSectionLocal(ctx, "p1", "作る", "", "", testNow)
			return err
		}, []refusal{
			{map[string]any{"name": " "}, name("")},
			{map[string]any{"before": "s1", "after": "s2"}, tEditBothPos.F(i18n.Ja)},
			{map[string]any{"after": "s3"}, tEditNoSection.F(i18n.Ja, "s3")},
			{map[string]any{"before": others}, tEditOutside.F(i18n.Ja, others)},
		}},
		{"section renamed", func(s *Store, ctx context.Context) error {
			return s.RenameSectionLocal(ctx, "s1", "一", testNow)
		}, []refusal{{map[string]any{"name": strings.Repeat("あ", desk.MaxNameLen+1)}, name(strings.Repeat("あ", desk.MaxNameLen+1))}}},
		{"section moved", func(s *Store, ctx context.Context) error { return s.MoveSectionLocal(ctx, "s1", "", "s2", testNow) }, []refusal{
			{map[string]any{"before": "s1"}, tEditSelf.F(i18n.Ja)},
			{map[string]any{"after": "nope"}, tEditNoSection.F(i18n.Ja, "nope")},
			{map[string]any{"after": ""}, tEditNeedPos.F(i18n.Ja)},
		}},
		{"option", func(s *Store, ctx context.Context) error {
			_, _, err := s.AddEnumOptionLocal(ctx, "cf1", "中", testNow)
			return err
		}, []refusal{{map[string]any{"name": " "}, name("")}}},
		{"my section", func(s *Store, ctx context.Context) error { return s.MoveMySectionLocal(ctx, "t1", "m2", testNow) }, []refusal{
			{map[string]any{"section": "mx"}, tEditNoMySection.F(i18n.Ja, "mx")},
			{map[string]any{"section": "s1"}, tEditNoMySection.F(i18n.Ja, "s1")},
		}},
		{"time added", func(s *Store, ctx context.Context) error {
			_, err := s.AddTimeEntryLocal(ctx, "t1", 30, "2026-12-18", UserRef{GID: "me", Name: "me"}, testNow)
			return err
		}, []refusal{
			{map[string]any{"duration_minutes": 0}, bad("duration_minutes", "0")},
			{map[string]any{"entered_on": "12/17"}, bad("entered_on", "12/17")},
		}},
		{"time changed", func(s *Store, ctx context.Context) error {
			return s.UpdateTimeEntryLocal(ctx, "te1", 40, "2026-12-18", testNow)
		}, []refusal{
			{map[string]any{"duration_minutes": 1441}, bad("duration_minutes", "1441")},
			{map[string]any{"entered_on": "2026-02-30"}, bad("entered_on", "2026-02-30")},
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := revertStore(t)
			execAll(t, s, []string{"UPDATE tasks SET assignee_gid = 'me' WHERE gid = 't1'",
				"INSERT INTO my_task_sections(gid, workspace_gid, name, position) VALUES('mx', 'w2', '外', 0)",
				"INSERT INTO sections(gid, project_gid, name, position) VALUES('" + others + "', 'p1', 'ほかの', 9)",
				`INSERT INTO outbox(kind, task_gid, payload, base, base_modified_at, state, conflict, created_at, place, approval_id, approval_seq)
					VALUES('create_section', '` + others + `', '{"name":"ほかの","project":"p1"}', '{}', '', 'awaiting_approval', '{}', '', 'asana', '` + apvB + `', 1)`})
			ctx := asBatch(testApprovalID, "理由")
			must(t, c.queue(s, ctx))
			oneEntry(t, s, ctx)
			cache, entries := dumpAll(t, s)
			for _, r := range c.tries {
				_, err := editSet(s, 1, r.set)
				refusedAs(t, s, c.name, err, r.says, cache, entries)
			}
		})
	}
}

// The words of GitHub's refusals; and what the entries say of their new values: a name, a
// display, a title.
func TestEditGitHubEntryWordsAndNames(t *testing.T) {
	for _, c := range []struct {
		name  string
		queue func(*testing.T, *Store)
		wrong map[string]any
		says  string
		set   map[string]any
		names map[string]any
	}{
		{"field", func(t *testing.T, s *Store) { queueGitHubAs(t, s, testApprovalID, statusWrite("O_b")) },
			map[string]any{"value": "O_x"}, tEditBadChoice.F(i18n.Ja, "Status", "O_x"),
			map[string]any{"value": "O_c"}, map[string]any{"value": "O_c", "display": "Done"}},
		{"draft", func(t *testing.T, s *Store) { sendDraft("")(t, s, context.Background()) },
			map[string]any{"title": "a\nb"}, tEditBadChoice.F(i18n.Ja, "title", "a\nb"),
			map[string]any{"title": "別の題"}, map[string]any{"title": "別の題", "item_name": "別の題"}},
		{"issue", func(t *testing.T, s *Store) { sendDraft("amasok/asagao")(t, s, context.Background()) },
			map[string]any{"repo": "nobody/none"}, tEditNoRepo.F(i18n.Ja, "nobody/none"),
			map[string]any{"title": "別の題"}, map[string]any{"title": "別の題", "item_name": "別の題"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := ghEditStore(t)
			c.queue(t, s)
			cache, entries := dumpAll(t, s)
			_, err := editSet(s, 1, c.wrong)
			refusedAs(t, s, c.name, err, c.says, cache, entries)
			if _, err := editSet(s, 1, c.set); err != nil {
				t.Fatal(err)
			}
			p := entryOf(t, s, 1).Payload
			for _, k := range slices.Sorted(maps.Keys(c.names)) {
				if p[k] != c.names[k] {
					t.Errorf("%s = %v, want %v", k, p[k], c.names[k])
				}
			}
			cache, entries = dumpAll(t, s)
			execAll(t, s, []string{"UPDATE gh_state SET value = 'U_2' WHERE key = 'viewer_id'"})
			cache = strings.Replace(cache, "key=viewer_id value=U_1", "key=viewer_id value=U_2", 1)
			_, err = editSet(s, 1, c.wrong) // (whoever is logged in is asked first)
			refusedAs(t, s, c.name, err, tEditGitHubLogin.F(i18n.Ja), cache, entries)
		})
	}
	s := revertStore(t)
	execAll(t, s, []string{"UPDATE tasks SET assignee_gid = 'me' WHERE gid = 't1'"})
	queueErr(func(s *Store, ctx context.Context) error { return s.MoveMySectionLocal(ctx, "t1", "m2", testNow) })(
		t, s, asBatch(testApprovalID, "理由"))
	if _, err := editSet(s, 1, map[string]any{"section": "m3"}); err != nil {
		t.Fatal(err)
	}
	if p := entryOf(t, s, 1).Payload; p["section_name"] != "いつか" {
		t.Errorf("my section = %v", p)
	}
}

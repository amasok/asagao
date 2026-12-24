package store

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

const (
	otherApprovalID = "apv_zzzzzzzzzzzzzzzzzzzz"
	laterApprovalID = "apv_llllllllllllllllllll"
)

// commentBatch is the approval a person adds rows to: it comments on t1 ([1]).
func commentBatch(t *testing.T, s *Store) {
	t.Helper()
	ctx := asBatch(testApprovalID, "理由")
	_, err := s.AddRichCommentLocal(ctx, "t1", "入れました", "<body>入れました</body>", UserRef{GID: "me", Name: "me"}, testNow)
	must(t, err)
	oneEntry(t, s, ctx)
}

func addRow(t *testing.T, s *Store, kind string, fields map[string]any) error {
	t.Helper()
	_, err := s.AddApprovalRows(tuiCtx(), readmodel.AddRowsRequest{ID: testApprovalID, Fingerprint: shownNow(t, s),
		Rows: []readmodel.AddRow{{Kind: kind, Target: "t1", Fields: fields}}, At: testNow})
	return err
}

// The values a relation's row cannot have: refused in the same words as before the editors
// (Issue #387, 段 4a), and nothing is written.
func TestAttackRelationRowBoundaries(t *testing.T) {
	s := revertStore(t)
	execAll(t, s, []string{
		"INSERT INTO tasks(gid, workspace_gid, name) VALUES('tw', 'w2', '外')",
		"INSERT INTO task_dependencies(task_gid, dependency_gid) VALUES('t3', 't1')", // (t3 waits t1)
	})
	// a tag, a section and a task only another approval makes
	tag, err := s.AddTagLocal(asTUI(context.Background()), "t2", "", "他の札", testNow)
	must(t, err)
	other := asBatch(otherApprovalID, "別")
	_, err = s.AddTagLocal(other, "t7", tag, "", testNow)
	must(t, err)
	section, err := s.CreateSectionLocal(other, "p3", "他の節", "", "", testNow)
	must(t, err)
	made, err := s.CreateTaskLocal(other, NewTask{Name: "他の", WorkspaceGID: "w1"}, testNow)
	must(t, err)
	commentBatch(t, s)

	const (
		noTag     = "はこのワークスペースにありません"
		noProject = "はこのワークスペースにありません (アーカイブ済みも選べません)"
		outside   = " は、この承認待ちで作るタスクではありません (ほかの未送信の作成は選べません)"
	)
	cache, entries := dumpAll(t, s)
	for _, c := range []struct {
		kind   string
		fields map[string]any
		says   string
	}{
		{"add_tag", map[string]any{"tag": "gx"}, "タグ gx " + noTag},
		{"add_tag", map[string]any{"tag": "nope"}, "タグ nope " + noTag},
		{"add_tag", map[string]any{"tag": tag}, tag + outside},
		{"add_follower", map[string]any{"user": "uw"}, "uw はこのワークスペースのメンバーではありません"},
		{"add_follower", map[string]any{"user": "nope"}, "nope はこのワークスペースのメンバーではありません"},
		{"add_project", map[string]any{"project": "pa"}, "プロジェクト pa " + noProject},
		{"add_project", map[string]any{"project": "px"}, "プロジェクト px " + noProject},
		{"add_project", map[string]any{"project": "p3", "section": "s1"}, "セクション s1 はそのプロジェクトにありません"},
		{"add_project", map[string]any{"project": "p3", "section": "nope"}, "セクション nope はそのプロジェクトにありません"},
		{"add_project", map[string]any{"project": "p3", "section": section}, section + outside},
		{"add_dependency", map[string]any{"dependency": "t1"}, tEditSelf.F(i18n.Ja)},
		{"add_dependency", map[string]any{"dependency": "t3"}, tEditDepCycle.F(i18n.Ja)},
		{"add_dependency", map[string]any{"dependency": "tw"}, tEditNoTask.F(i18n.Ja, "tw")},
		{"add_dependency", map[string]any{"dependency": made}, made + outside},
	} {
		err := addRow(t, s, c.kind, c.fields)
		if err == nil || i18n.Message(i18n.Ja, err) != c.says {
			t.Errorf("%s %v: err = %v, want %q", c.kind, c.fields, err, c.says)
		}
	}
	if c2, e2 := dumpAll(t, s); c2 != cache || e2 != entries {
		t.Errorf("wrote:\n%s", diffDump(cache+entries, c2+e2))
	}
}

// The later changes of what a discarded approval changed stay shown: they are applied again
// after its entries are undone. A link is the case where that shows: the approval adds it,
// the user takes it off, another approval adds it back.
func TestAttackDiscardKeepsLaterValues(t *testing.T) {
	tag := func(s *Store, ctx context.Context, on bool) error {
		if on {
			_, err := s.AddTagLocal(ctx, "t1", "g2", "", testNow)
			return err
		}
		return s.RemoveTagLocal(ctx, "t1", "g2", testNow)
	}
	follower := func(s *Store, ctx context.Context, on bool) error {
		return s.SetFollowerLocal(ctx, "t1", "u3", on, testNow)
	}
	member := func(s *Store, ctx context.Context, on bool) error {
		return s.SetProjectLocal(ctx, "t1", "p4", "", on, testNow)
	}
	dep := func(s *Store, ctx context.Context, on bool) error {
		return s.SetDependencyLocal(ctx, "t1", "t7", on, testNow)
	}
	set := func(f func(*Store, context.Context, bool) error, on bool) func(*Store, context.Context) error {
		return func(s *Store, ctx context.Context) error { return f(s, ctx, on) }
	}
	field := func(v string) func(*Store, context.Context) error {
		return func(s *Store, ctx context.Context) error {
			_, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf1", Value: v}}, testNow)
			return err
		}
	}
	name := func(v string) func(*Store, context.Context) error {
		return func(s *Store, ctx context.Context) error {
			return s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": v}, testNow)
		}
	}
	comment := func(v string) func(*Store, context.Context) error {
		return func(s *Store, ctx context.Context) error {
			return s.EditCommentLocal(ctx, "c9", v, "<body>"+v+"</body>", testNow)
		}
	}
	for _, c := range []struct {
		name               string
		agent, user, other func(*Store, context.Context) error // (other: a later approval's, or nil)
		shows              string                              // a query counting 1 when the later value is shown
	}{
		{"name", name("エージェント"), name("利用者"), nil, "SELECT count(*) FROM tasks WHERE gid = 't1' AND name = '利用者'"},
		{"comment", comment("エージェント"), comment("利用者"), nil, "SELECT count(*) FROM stories WHERE gid = 'c9' AND text = '利用者'"},
		{"custom field", field("o1"), field("o2"), nil, "SELECT count(*) FROM task_custom_fields WHERE task_gid = 't1' AND instr(value, 'o2') > 0"},
		{"tag", set(tag, true), set(tag, false), set(tag, true), "SELECT count(*) FROM task_tags WHERE task_gid = 't1' AND tag_gid = 'g2'"},
		{"follower", set(follower, true), set(follower, false), set(follower, true), "SELECT count(*) FROM task_followers WHERE task_gid = 't1' AND user_gid = 'u3'"},
		{"project", set(member, true), set(member, false), set(member, true), "SELECT count(*) FROM task_memberships WHERE task_gid = 't1' AND project_gid = 'p4'"},
		{"dependency", set(dep, true), set(dep, false), set(dep, true), "SELECT count(*) FROM task_dependencies WHERE task_gid = 't1' AND dependency_gid = 't7'"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := revertStore(t)
			ctx := asBatch(testApprovalID, "理由")
			must(t, c.agent(s, ctx))
			oneEntry(t, s, ctx)
			must(t, c.user(s, asTUI(context.Background())))
			if c.other != nil {
				must(t, c.other(s, asBatch(laterApprovalID, "後")))
			}
			must(t, s.DiscardApproval(tuiCtx(), testApprovalID, testNow, false))
			var n int
			must(t, s.db.QueryRow(c.shows).Scan(&n))
			if n != 1 {
				t.Errorf("the later value is not shown")
			}
		})
	}
	t.Run("GitHub field", func(t *testing.T) {
		s := ghEditStore(t)
		queueGitHubAs(t, s, testApprovalID, statusWrite("O_b"))
		_, err := s.QueueGitHubFields(asTUI(tuiCtx()), []readmodel.GitHubFieldWrite{statusWrite("O_c")}, testNow)
		must(t, err)
		must(t, s.DiscardApproval(tuiCtx(), testApprovalID, testNow, false))
		if got := itemOption(t, s, "gh:PVTI_1"); got != "O_c" {
			t.Errorf("item = %q", got)
		}
	})
}

// The row a person adds holds the name of its thing, as the screens show it: the removals
// too.
func TestAttackRelationRowsHoldTheName(t *testing.T) {
	links := []string{
		"INSERT OR IGNORE INTO task_tags(task_gid, tag_gid) VALUES('t1', 'g2')",
		"INSERT OR IGNORE INTO task_followers(task_gid, user_gid) VALUES('t1', 'u3')",
		"INSERT OR IGNORE INTO task_memberships(task_gid, project_gid, section_gid) VALUES('t1', 'p4', '')",
		"INSERT OR IGNORE INTO task_dependencies(task_gid, dependency_gid) VALUES('t1', 't7')",
	}
	for _, c := range []struct{ kind, key, value, nameKey, name string }{
		{"add_tag", "tag", "g2", "tag_name", "あとで"},
		{"remove_tag", "tag", "g2", "tag_name", "あとで"},
		{"add_follower", "user", "u3", "user_name", "山田 太郎"},
		{"remove_follower", "user", "u3", "user_name", "山田 太郎"},
		{"add_project", "project", "p4", "project_name", "P4"},
		{"remove_project", "project", "p4", "project_name", "P4"},
		{"add_dependency", "dependency", "t7", "dependency_name", "別"},
		{"remove_dependency", "dependency", "t7", "dependency_name", "別"},
	} {
		t.Run(c.kind, func(t *testing.T) {
			s := revertStore(t)
			if c.kind[:4] != "add_" {
				execAll(t, s, links)
			}
			commentBatch(t, s)
			must(t, addRow(t, s, c.kind, map[string]any{c.key: c.value}))
			if got := entryOf(t, s, 2).Payload[c.nameKey]; got != c.name {
				t.Errorf("%s = %v, want %q", c.nameKey, got, c.name)
			}
		})
	}
}

// A link a later entry of the user's or of another approval changes: its row is not edited,
// nor taken out, and put back only when nothing later changes it. The error names who does
// and the thing, and nothing is written.
func TestAttackRelationRowsStackedByLater(t *testing.T) {
	links := []string{
		"INSERT OR IGNORE INTO task_tags(task_gid, tag_gid) VALUES('t1', 'g2'), ('t1', 'g3')",
		"INSERT OR IGNORE INTO task_followers(task_gid, user_gid) VALUES('t1', 'u3'), ('t1', 'u4')",
		"INSERT OR IGNORE INTO task_memberships(task_gid, project_gid, section_gid) VALUES('t1', 'p4', ''), ('t1', 'p5', '')",
		"INSERT OR IGNORE INTO task_dependencies(task_gid, dependency_gid) VALUES('t1', 't7'), ('t1', 't5')",
	}
	later := func(s *Store, ctx context.Context, key, v string, on bool) error {
		switch key {
		case "tag":
			if on {
				_, err := s.AddTagLocal(ctx, "t1", v, "", testNow)
				return err
			}
			return s.RemoveTagLocal(ctx, "t1", v, testNow)
		case "user":
			return s.SetFollowerLocal(ctx, "t1", v, on, testNow)
		case "project":
			return s.SetProjectLocal(ctx, "t1", v, "", on, testNow)
		}
		return s.SetDependencyLocal(ctx, "t1", v, on, testNow)
	}
	for _, c := range []struct {
		kind, key, value, other, field string
	}{
		{"add_tag", "tag", "g2", "g3", "tag:g2"},
		{"remove_tag", "tag", "g2", "g3", "tag:g2"},
		{"add_follower", "user", "u3", "u4", "follower:u3"},
		{"remove_follower", "user", "u3", "u4", "follower:u3"},
		{"add_project", "project", "p4", "p5", "project:p4"},
		{"remove_project", "project", "p4", "p5", "project:p4"},
		{"add_dependency", "dependency", "t7", "t5", "dependency:t7"},
		{"remove_dependency", "dependency", "t7", "t5", "dependency:t7"},
	} {
		adds := c.kind[:4] == "add_"
		for _, who := range []struct {
			name, id string
			ctx      context.Context
		}{
			{"user", "", asTUI(context.Background())},
			{"approval", laterApprovalID, asBatch(laterApprovalID, "後")},
		} {
			t.Run(c.kind+"/"+who.name, func(t *testing.T) {
				s := revertStore(t)
				if !adds {
					execAll(t, s, links)
				}
				commentBatch(t, s)
				must(t, addRow(t, s, c.kind, map[string]any{c.key: c.value}))
				exclude := func() error {
					rng, err := s.ApprovalExcludeRange(tuiCtx(), testApprovalID, []int{2})
					must(t, err)
					_, err = s.ExcludeApprovalEntries(tuiCtx(), readmodel.ExcludeRequest{ID: testApprovalID,
						Fingerprint: shownNow(t, s), Seqs: []int{2}, Range: rng.All, At: testNow})
					return err
				}
				// the later entry takes the change back
				must(t, later(s, who.ctx, c.key, c.value, !adds))
				refused := func(name string, f func() error) {
					t.Helper()
					cache, entries := dumpAll(t, s)
					var st *approval.StackedError
					if err := f(); !errors.As(err, &st) || st.ID != who.id || st.Field != c.field {
						t.Errorf("%s: err = %#v, want stacked by %q on %q", name, err, who.id, c.field)
					}
					if c2, e2 := dumpAll(t, s); c2 != cache || e2 != entries {
						t.Errorf("%s wrote:\n%s", name, diffDump(cache+entries, c2+e2))
					}
				}
				refused("edit", func() error { _, err := editSet(s, 2, map[string]any{c.key: c.other}); return err })
				refused("exclude", exclude)
			})
		}
	}
}

package store

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #422: taking out the entry that makes something (a section, an option, a copy, …)
// takes the entries that name it too, and says so first. What is left is as it was, and can
// be approved.

// madeStore is revertStore with a multi-choice field of p1 (cfm).
func madeStore(t *testing.T) *Store {
	t.Helper()
	s := revertStore(t)
	execAll(t, s, []string{
		`INSERT INTO custom_fields(gid, name, type, enum_options) VALUES('cfm', '種類', 'multi_enum', '[{"gid":"m1","name":"甲","enabled":true}]')`,
		"INSERT INTO project_custom_fields(project_gid, field_gid) VALUES('p1', 'cfm')",
	})
	return s
}

func newSection(t *testing.T, s *Store, ctx context.Context, name, after string) string {
	t.Helper()
	g, err := s.CreateSectionLocal(ctx, "p1", name, "", after, testNow)
	must(t, err)
	return g
}

func newOption(t *testing.T, s *Store, ctx context.Context, field string) string {
	t.Helper()
	g, _, err := s.AddEnumOptionLocal(ctx, field, "新しい", testNow)
	must(t, err)
	return g
}

func setFields(t *testing.T, s *Store, ctx context.Context, task string, w readmodel.FieldWrite) {
	t.Helper()
	_, err := s.SetCustomFieldsLocal(ctx, task, []readmodel.FieldWrite{w}, testNow)
	must(t, err)
}

func TestExcludeMakerTakesWhatNamesIt(t *testing.T) {
	for _, c := range []struct {
		name  string
		queue func(t *testing.T, s *Store, ctx context.Context)
		seq   int   // taken out
		all   []int // what goes
		stays bool  // of a kind that is not put back
	}{
		{name: "a section, a move to it", queue: func(t *testing.T, s *Store, ctx context.Context) {
			must(t, s.MoveTaskLocal(ctx, "t1", "p1", newSection(t, s, ctx, "新", "s1"), testNow))
		}, seq: 2, all: []int{2, 3}},
		{name: "a section made after the move folded into it", queue: func(t *testing.T, s *Store, ctx context.Context) {
			must(t, s.MoveTaskLocal(ctx, "t1", "p1", "s2", testNow))
			must(t, s.MoveTaskLocal(ctx, "t1", "p1", newSection(t, s, ctx, "新", ""), testNow))
		}, seq: 3, all: []int{2, 3}},
		{name: "a section, a task made in it with a comment", queue: func(t *testing.T, s *Store, ctx context.Context) {
			g, err := s.CreateTaskLocal(ctx, NewTask{Name: "作る", WorkspaceGID: "w1", ProjectGID: "p1", SectionGID: newSection(t, s, ctx, "新", "")}, testNow)
			must(t, err)
			_, err = s.AddRichCommentLocal(ctx, g, "中", "<body>中</body>", UserRef{GID: "me", Name: "me"}, testNow)
			must(t, err)
		}, seq: 2, all: []int{2, 3, 4}},
		{name: "a section, others placed next to it", queue: func(t *testing.T, s *Store, ctx context.Context) {
			g := newSection(t, s, ctx, "新", "s1")
			newSection(t, s, ctx, "隣", g)
			must(t, s.MoveSectionLocal(ctx, "s5", "", g, testNow))
		}, seq: 2, all: []int{2, 3, 4}},
		{name: "a section, a task added to its project in it", queue: func(t *testing.T, s *Store, ctx context.Context) {
			must(t, s.SetProjectLocal(ctx, "t5", "p1", newSection(t, s, ctx, "新", ""), true, testNow))
		}, seq: 2, all: []int{2, 3}},
		{name: "an option, a value of it", queue: func(t *testing.T, s *Store, ctx context.Context) {
			setFields(t, s, ctx, "t1", readmodel.FieldWrite{FieldGID: "cf1", Value: newOption(t, s, ctx, "cf1")})
		}, seq: 2, all: []int{2, 3}},
		{name: "an option, a value of it among others", queue: func(t *testing.T, s *Store, ctx context.Context) {
			setFields(t, s, ctx, "t1", readmodel.FieldWrite{FieldGID: "cfm", Value: []string{"m1", newOption(t, s, ctx, "cfm")}})
		}, seq: 2, all: []int{2, 3}},
		{name: "an option, a task made with it", queue: func(t *testing.T, s *Store, ctx context.Context) {
			_, err := s.CreateTaskLocal(ctx, NewTask{Name: "作る", WorkspaceGID: "w1", ProjectGID: "p1", SectionGID: "s1",
				Fields: []task.FieldSet{{FieldGID: "cf1", Value: newOption(t, s, ctx, "cf1")}}}, testNow)
			must(t, err)
		}, seq: 2, all: []int{2, 3}},
		{name: "a copy, a change of it", queue: func(t *testing.T, s *Store, ctx context.Context) {
			g, err := s.DuplicateTaskLocal(ctx, "t7", "写し", testNow)
			must(t, err)
			must(t, s.UpdateTaskLocal(ctx, g, map[string]any{"due_on": "2026-12-28"}, testNow))
		}, seq: 2, all: []int{2, 3}, stays: true},
		{name: "a tag made with the first task tagged", queue: func(t *testing.T, s *Store, ctx context.Context) {
			g, err := s.AddTagLocal(ctx, "t1", "", "新しい札", testNow)
			must(t, err)
			_, err = s.AddTagLocal(ctx, "t2", g, "", testNow)
			must(t, err)
		}, seq: 2, all: []int{2}}, // (the next one makes it: nothing is lost)
	} {
		t.Run(c.name, func(t *testing.T) {
			s := madeStore(t)
			ctx := asBatch(testApprovalID, "理由")
			commentFirst(t, s, ctx)
			c.queue(t, s, ctx)
			must(t, s.UpdateTaskLocal(ctx, "t2", map[string]any{"name": "残る"}, testNow))
			must(t, s.FinishBatch(ctx, testApprovalID, nil))
			sealed(t, s, testApprovalID)
			fp := shownNow(t, s)
			cache, entries := dumpAll(t, s)
			var rest []Op
			for _, op := range approvalOpsOf(t, s, testApprovalID) {
				if !slices.Contains(c.all, op.ApprovalSeq) {
					rest = append(rest, op)
				}
			}

			rng := excludeRange(t, s, c.seq)
			if !slices.Equal(rng.All, c.all) || len(rng.Dependent) != len(c.all)-1 || rng.Rest != len(rest) || len(rng.Outside) != 0 {
				t.Fatalf("range = %+v, want %v", rng, c.all)
			}
			if changed, err := exclude(s, fp, rng); err != nil || changed {
				t.Fatalf("take out: %v %v", changed, err)
			}
			if left := approvalOpsOf(t, s, testApprovalID); !reflect.DeepEqual(left, rest) {
				t.Errorf("left %+v\nwant %+v", left, rest)
			}
			without := shownNow(t, s)

			if !c.stays {
				if changed, err := s.RestoreApprovalEntries(tuiCtx(), readmodel.RestoreRequest{ID: testApprovalID,
					Fingerprint: without, Step: 1, At: testNow}); err != nil || changed {
					t.Fatalf("put back: %v %v", changed, err)
				}
				if shownNow(t, s) != fp {
					t.Error("the fingerprint is not as before")
				}
				if c2, e2 := dumpAll(t, s); c2 != cache || e2 != entries {
					t.Errorf("not as before:\n%s", diffDump(cache+entries, c2+e2))
				}
				if _, err := exclude(s, fp, excludeRange(t, s, c.seq)); err != nil {
					t.Fatal(err)
				}
			}
			r := approveReq(testApprovalID)
			r.Fingerprint = without
			if changed, err := s.ApproveApproval(tuiCtx(), r); err != nil || changed {
				t.Fatalf("approve what is left: %v %v", changed, err)
			}
			if st, _, _ := approvalRow(t, s, testApprovalID); st != approval.StateSending {
				t.Errorf("state = %s", st)
			}
		})
	}
}

// The fields set on an item of GitHub go with the entry that makes the item.
func TestExcludeGitHubCreateTakesItsFields(t *testing.T) {
	s := ghEditStore(t)
	g := deskTaskToSend(t, s)
	_, err := s.QueueGitHubSend(asQueue(testApprovalID, "send_to_github"), readmodel.GitHubSend{TaskGID: g, Project: "gh:PVT_1",
		Viewer: "U_1", By: desk.ByTUI, Fields: []readmodel.GitHubFieldWrite{statusWrite("O_b")},
		Build: func(root readmodel.DeskTaskRow, _ []readmodel.DeskSubtask, marker string) (string, string, error) {
			body, err := outbox.GitHubBody(root.NotesMD, nil, "", marker)
			return root.Name, body, err
		}}, testNow)
	must(t, err)
	sealed(t, s, testApprovalID)
	rng := excludeRange(t, s, 1)
	if !slices.Equal(rng.All, []int{1, 2}) || !slices.Equal(rng.Dependent, []int{2}) || rng.Rest != 0 {
		t.Fatalf("range = %+v", rng)
	}
	if _, err := exclude(s, shownNow(t, s), rng); !errors.Is(err, approval.ErrExcludeAll) {
		t.Errorf("exclude = %v", err)
	}
}

// A move taken out before the section it goes to is not put back while the section is out:
// it would name nothing.
func TestRestoreRefusedWithoutItsMaker(t *testing.T) {
	s := madeStore(t)
	ctx := asBatch(testApprovalID, "理由")
	commentFirst(t, s, ctx)
	section := newSection(t, s, ctx, "新", "")
	must(t, s.MoveTaskLocal(ctx, "t1", "p1", section, testNow))
	must(t, s.FinishBatch(ctx, testApprovalID, nil))
	sealed(t, s, testApprovalID)
	fp := shownNow(t, s)
	for _, seq := range []int{3, 2} {
		if _, err := exclude(s, shownNow(t, s), excludeRange(t, s, seq)); err != nil {
			t.Fatal(err)
		}
	}
	restore := func(step int) error {
		_, err := s.RestoreApprovalEntries(tuiCtx(), readmodel.RestoreRequest{ID: testApprovalID,
			Fingerprint: shownNow(t, s), Step: step, At: testNow})
		return err
	}
	cache, entries := dumpAll(t, s)
	refusedAs(t, s, "the move alone", restore(1), tRestoreMaker.F(i18n.Ja, 3, 2, 2), cache, entries)
	must(t, restore(2))
	must(t, restore(1))
	if shownNow(t, s) != fp {
		t.Error("the fingerprint is not as before")
	}
}

// What the user queued on a section the approval makes is not the approval's: taking the
// section out is refused, and nothing goes. A discard names it: the move goes, the task
// made there stays (in no section).
func TestExcludeSectionRefusesOutside(t *testing.T) {
	for _, c := range []struct {
		name  string
		queue func(t *testing.T, s *Store, section string)
		left  int // after a discard
	}{
		{"a move", func(t *testing.T, s *Store, section string) {
			must(t, s.MoveTaskLocal(tuiCtx(), "t7", "p1", section, testNow))
		}, 0},
		{"a task", func(t *testing.T, s *Store, section string) {
			_, err := s.CreateTaskLocal(tuiCtx(), NewTask{Name: "自分の", WorkspaceGID: "w1", ProjectGID: "p1", SectionGID: section}, testNow)
			must(t, err)
		}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := madeStore(t)
			ctx := asBatch(testApprovalID, "理由")
			commentFirst(t, s, ctx)
			section := newSection(t, s, ctx, "新", "")
			must(t, s.FinishBatch(ctx, testApprovalID, nil))
			sealed(t, s, testApprovalID)
			c.queue(t, s, section)
			cache, entries := dumpAll(t, s)
			rng := excludeRange(t, s, 2)
			_, err := exclude(s, shownNow(t, s), rng)
			var oe *approval.OutsideError
			if len(rng.Outside) != 1 || !errors.As(err, &oe) || len(oe.Names) != 1 {
				t.Fatalf("outside %+v, exclude = %v", rng.Outside, err)
			}
			if c2, e2 := dumpAll(t, s); c2 != cache || e2 != entries {
				t.Errorf("wrote:\n%s", diffDump(cache+entries, c2+e2))
			}
			out, err := s.ApprovalOutside(context.Background(), testApprovalID)
			must(t, err)
			if len(out) != 1 {
				t.Errorf("a discard names %+v", out)
			}
			must(t, s.DiscardApproval(tuiCtx(), testApprovalID, testNow, false))
			if n := len(allOps(t, s)); n != c.left {
				t.Errorf("%d of the user's left", n)
			}
		})
	}
}

// A value of two options the approval makes has nothing left without both: a discard names
// it, and a batch taken back leaves it.
func TestOptionsOutsideAreNamed(t *testing.T) {
	queue := func(t *testing.T, s *Store) {
		ctx := asBatch(testApprovalID, "理由")
		a := newOption(t, s, ctx, "cfm")
		b, _, err := s.AddEnumOptionLocal(ctx, "cfm", "もう一つ", testNow)
		must(t, err)
		setFields(t, s, tuiCtx(), "t7", readmodel.FieldWrite{FieldGID: "cfm", Value: []string{a, b}})
	}
	s := madeStore(t)
	queue(t, s)
	if out, err := s.ApprovalOutside(context.Background(), testApprovalID); err != nil || len(out) != 1 || out[0].GID != "t7" {
		t.Errorf("outside = %+v %v", out, err)
	}
	_, before := dumpAll(t, s)
	if out, err := s.AbandonApproval(asBatch(testApprovalID, "理由"), testApprovalID); err != nil || len(out) != 1 {
		t.Errorf("taken back: %+v %v", out, err)
	}
	if _, after := dumpAll(t, s); after != before {
		t.Errorf("entries changed:\n%s", diffDump(before, after))
	}
}

// Three approvals: one makes the option, one sets it, one sets another value over that.
// Without the first, the last one's value is still what is shown.
func TestDiscardMakerShowsTheLastValue(t *testing.T) {
	const apvC = "apv_cccccccccccccccccccc"
	s := madeStore(t)
	execAll(t, s, []string{
		`UPDATE custom_fields SET enum_options = '[{"gid":"m1","name":"甲","enabled":true},{"gid":"m2","name":"乙","enabled":true}]' WHERE gid = 'cfm'`,
		`INSERT OR REPLACE INTO task_custom_fields(task_gid, field_gid, value, display) VALUES('t1', 'cfm', '["m1"]', '甲')`,
	})
	option := newOption(t, s, asQueue(apvA, "x"), "cfm")
	sealed(t, s, apvA)
	setFields(t, s, asQueue(apvC, "x"), "t1", readmodel.FieldWrite{FieldGID: "cfm", Value: []string{"m1", option}})
	sealed(t, s, apvC)
	setFields(t, s, asQueue(apvB, "x"), "t1", readmodel.FieldWrite{FieldGID: "cfm", Value: []string{"m2"}})
	sealed(t, s, apvB)
	must(t, s.DiscardApproval(tuiCtx(), apvA, testNow, false))
	var value string
	must(t, s.db.QueryRow("SELECT value FROM task_custom_fields WHERE task_gid = 't1' AND field_gid = 'cfm'").Scan(&value))
	if value != `["m2"]` {
		t.Errorf("shown: %s", value)
	}
}

// Another approval's entries that follow what a discarded one made stay whole, and their
// fingerprint is of what they hold now.
func TestDiscardMakerKeepsOtherApprovals(t *testing.T) {
	for _, c := range []struct {
		name  string
		queue func(t *testing.T, s *Store)
	}{
		{"a value over one of the option", func(t *testing.T, s *Store) {
			execAll(t, s, []string{`INSERT OR REPLACE INTO task_custom_fields(task_gid, field_gid, value, display) VALUES('t1', 'cfm', '["m1"]', '甲')`})
			a, b := asBatch(apvA, "理由"), asBatch(apvB, "理由")
			setFields(t, s, a, "t1", readmodel.FieldWrite{FieldGID: "cfm", Value: []string{"m1", newOption(t, s, a, "cfm")}})
			must(t, s.FinishBatch(a, apvA, nil))
			sealed(t, s, apvA)
			setFields(t, s, b, "t1", readmodel.FieldWrite{FieldGID: "cfm", Value: []string{"m1"}})
			must(t, s.UpdateTaskLocal(b, "t1", map[string]any{"name": "B"}, testNow))
			must(t, s.FinishBatch(b, apvB, nil))
		}},
		{"a task in the section", func(t *testing.T, s *Store) {
			section := newSection(t, s, asQueue(apvA, "create_section"), "新", "")
			sealed(t, s, apvA)
			_, err := s.CreateTaskLocal(asQueue(apvB, "create_task"), NewTask{Name: "B の", WorkspaceGID: "w1", ProjectGID: "p1", SectionGID: section}, testNow)
			must(t, err)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := madeStore(t)
			c.queue(t, s)
			sealed(t, s, apvB)
			n := len(approvalOpsOf(t, s, apvB))
			must(t, s.DiscardApproval(tuiCtx(), apvA, testNow, false))
			rec, err := s.GetApprovalRecord(context.Background(), apvB)
			must(t, err)
			if len(rec.Ops) != n || rec.OpCount != n {
				t.Fatalf("%d entries of %d (count %d)", len(rec.Ops), n, rec.OpCount)
			}
			fp, err := s.ApprovalFingerprint(context.Background(), apvB, nil)
			must(t, err)
			if rec.Fingerprint != fp {
				t.Error("the fingerprint is not of what it holds")
			}
			r := approveReq(apvB)
			r.Fingerprint = fp
			if changed, err := s.ApproveApproval(tuiCtx(), r); err != nil || changed {
				t.Errorf("approve: %v %v", changed, err)
			}
		})
	}
}

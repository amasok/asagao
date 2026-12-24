package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
)

// EditTaskLocal against what it replaced (one write per part) and against refusals after
// it folded into, or cancelled, unsent entries (Issue #387).

var (
	editLocalRe = regexp.MustCompile(`local:[0-9A-Za-z-]+`)
	editTimeRe  = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)`)
	editFPRe    = regexp.MustCompile(`\b[0-9a-f]{64}\b`)
)

// editDump is every row of every table. With same, what differs between two stores given
// the same writes (local gids, the clock) is taken out; fingerprints hash the local gids,
// so only that there is one is kept.
func editDump(t *testing.T, s *Store, same bool) string {
	t.Helper()
	ctx := context.Background()
	tables, err := queryStrings(ctx, s.db, `SELECT name FROM sqlite_master WHERE type = 'table'
		AND name NOT LIKE 'sqlite_%' AND sql NOT LIKE 'CREATE VIRTUAL%' AND name NOT LIKE '%fts%' ORDER BY name`)
	must(t, err)
	var b strings.Builder
	for _, table := range tables {
		rows, err := s.db.QueryContext(ctx, "SELECT * FROM "+table)
		must(t, err)
		cols, err := rows.Columns()
		must(t, err)
		var lines []string
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			must(t, rows.Scan(ptrs...))
			parts := make([]string, len(cols))
			for i, v := range vals {
				if x, ok := v.([]byte); ok {
					v = string(x)
				}
				parts[i] = fmt.Sprintf("%s=%v", cols[i], v)
			}
			lines = append(lines, table+": "+strings.Join(parts, " | "))
		}
		must(t, rows.Err())
		rows.Close()
		if same {
			for i := range lines {
				lines[i] = editFPRe.ReplaceAllString(editTimeRe.ReplaceAllString(editLocalRe.ReplaceAllString(lines[i], "local:X"), "TIME"), "HASH")
			}
		}
		slices.Sort(lines)
		b.WriteString(strings.Join(lines, "\n") + "\n")
	}
	return b.String()
}

func editAudit(t *testing.T, s *Store) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.log")
	s.SetAudit(audit.New("mcp", func() (settings.AuditConfig, error) {
		return settings.AuditConfig{File: path, Text: settings.AuditTextFull}, nil
	}))
	return path
}

func editAuditText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	must(t, err)
	return editTimeRe.ReplaceAllString(editLocalRe.ReplaceAllString(string(b), "local:X"), "TIME")
}

// unsentEdit leaves entries the user has not sent, for takeBackEdit to fold into or cancel.
func unsentEdit(ctx context.Context, t *testing.T, s *Store) {
	t.Helper()
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "一度目の名前"}, testNow))
	_, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "一度目"}}, testNow)
	must(t, err)
	_, err = s.AddTagLocal(ctx, "t1", "g2", "", testNow)
	must(t, err)
	must(t, s.SetDependencyLocal(ctx, "t1", "t2", true, testNow))
	must(t, s.SetFollowerLocal(ctx, "t1", "u2", true, testNow))
	must(t, s.SetProjectLocal(ctx, "t1", "p2", "", true, testNow))
}

// takeBackEdit folds into or cancels each of unsentEdit's entries.
func takeBackEdit() readmodel.TaskEdit {
	return readmodel.TaskEdit{
		Changes:      map[string]any{"name": "二度目の名前"},
		Tags:         task.TagEdit{Remove: []string{"g2"}},
		Fields:       []readmodel.FieldWrite{{FieldGID: "cf4", Append: "二度目"}},
		Dependencies: []readmodel.TaskDependency{{Task: "t1", Dependency: "t2"}},
		Followers:    []readmodel.TaskRelation{{GID: "u2"}},
		Projects:     []readmodel.TaskRelation{{GID: "p2"}},
	}
}

// oneByOne writes e to gid as the callers did before EditTaskLocal: a transaction a part.
func oneByOne(ctx context.Context, s *Store, gid string, e readmodel.TaskEdit) error {
	if len(e.Changes) > 0 {
		if err := s.UpdateTaskLocal(ctx, gid, e.Changes, testNow); err != nil {
			return err
		}
	}
	if err := s.ApplyTagEdit(ctx, gid, e.Tags, testNow); err != nil {
		return err
	}
	for _, f := range e.Fields {
		if _, err := s.SetCustomFieldsLocal(ctx, gid, []readmodel.FieldWrite{f}, testNow); err != nil {
			return err
		}
	}
	for _, d := range e.Dependencies {
		if err := s.SetDependencyLocal(ctx, d.Task, d.Dependency, d.Add, testNow); err != nil {
			return err
		}
	}
	for _, l := range e.Followers {
		if err := s.SetFollowerLocal(ctx, gid, l.GID, l.On, testNow); err != nil {
			return err
		}
	}
	for _, l := range e.Projects {
		if err := s.SetProjectLocal(ctx, gid, l.GID, "", l.On, testNow); err != nil {
			return err
		}
	}
	return nil
}

// Refused after it folded into and cancelled unsent entries, an edit puts them all back:
// with no approval, in a new one, and added to one that already awaits.
func TestEditTaskLocalRefusedAfterFolding(t *testing.T) {
	const other = "apv_bcdefghijklmnopqrstu"
	plain := asTUI(context.Background())
	queued := asQueue(testApprovalID, "update_task")
	for name, c := range map[string]struct{ before, edit context.Context }{
		"no approval":             {plain, plain},
		"new approval":            {plain, queued},
		"same approval":           {queued, queued},
		"on another's approval":   {queued, asQueue(other, "update_task")},
		"the user's, on an agent": {queued, plain},
	} {
		t.Run(name, func(t *testing.T) {
			s := setupEdit(t)
			path := editAudit(t, s)
			unsentEdit(c.before, t, s)
			before, lines := editDump(t, s, false), editAuditText(t, path)
			e := takeBackEdit()
			e.Projects = append(e.Projects, readmodel.TaskRelation{GID: "nowhere", On: true})
			if err := s.EditTaskLocal(c.edit, "t1", e, testNow.Add(time.Hour)); err == nil {
				t.Fatal("taken")
			}
			if after := editDump(t, s, false); after != before {
				t.Errorf("the store changed\n%s", diffDump(before, after))
			}
			if got := editAuditText(t, path); got != lines {
				t.Errorf("recorded: %s", strings.TrimPrefix(got, lines))
			}
		})
	}
}

// What is queued, recorded and summed up for approval is the same as part by part, and an
// edit needs no second connection for any of it (approval and record included).
func TestEditTaskLocalSameAsPartByPart(t *testing.T) {
	// A task made offline and not sent: its fields fold into the create.
	// (made in the edit's own approval: what waits is not mixed with what does not)
	local := func(ctx context.Context, t *testing.T, s *Store) (string, readmodel.TaskEdit) {
		gid, err := s.CreateTaskLocal(ctx, task.NewTask{Name: "手元で作った", ProjectGID: "p1"}, testNow)
		must(t, err)
		return gid, readmodel.TaskEdit{
			Changes:   map[string]any{"name": "直した", "due_on": "2026-11-25"},
			Tags:      task.TagEdit{Add: []task.TagRef{{Name: "新タグ"}, {GID: "g2"}}},
			Fields:    []readmodel.FieldWrite{{FieldGID: "cf1", NewOptions: []string{"至急"}}, {FieldGID: "cf4", Append: "B"}},
			Followers: []readmodel.TaskRelation{{GID: "u2", On: true}},
		}
	}
	for name, edit := range map[string]func(context.Context, *testing.T, *Store) (string, readmodel.TaskEdit){
		"every part": func(context.Context, *testing.T, *Store) (string, readmodel.TaskEdit) { return "t1", everyPart() },
		"takes back": func(_ context.Context, t *testing.T, s *Store) (string, readmodel.TaskEdit) {
			unsentEdit(asTUI(context.Background()), t, s)
			return "t1", takeBackEdit()
		},
		"unsent create": local,
	} {
		for _, queue := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s approval=%v", name, queue), func(t *testing.T) {
				run := func(write func(context.Context, *Store, string, readmodel.TaskEdit) error) (string, string) {
					s := setupEdit(t)
					path := editAudit(t, s)
					base := asTUI(context.Background())
					if queue {
						base = asQueue(testApprovalID, "update_task")
					}
					gid, e := edit(base, t, s)
					s.db.SetMaxOpenConns(1)
					ctx, cancel := context.WithTimeout(base, 20*time.Second)
					defer cancel()
					must(t, write(ctx, s, gid, e))
					return editDump(t, s, true), editAuditText(t, path)
				}
				wantRows, wantLines := run(oneByOne)
				gotRows, gotLines := run(func(ctx context.Context, s *Store, gid string, e readmodel.TaskEdit) error {
					return s.EditTaskLocal(ctx, gid, e, testNow)
				})
				if gotRows != wantRows {
					t.Errorf("rows differ (- part by part, + at once)\n%s", diffDump(wantRows, gotRows))
				}
				if gotLines != wantLines {
					t.Errorf("record\n%s\nwant\n%s", gotLines, wantLines)
				}
			})
		}
	}
}

// A task made offline takes no project: the store's refusal at the last part leaves the
// create it folded the rest into as it was.
func TestEditTaskLocalRefusedLeavesUnsentCreate(t *testing.T) {
	for _, queue := range []bool{false, true} {
		t.Run(fmt.Sprint("approval=", queue), func(t *testing.T) {
			s := setupEdit(t)
			path := editAudit(t, s)
			ctx := asTUI(context.Background())
			if queue {
				ctx = asQueue(testApprovalID, "update_task")
			}
			gid, err := s.CreateTaskLocal(ctx, task.NewTask{Name: "手元で作った", ProjectGID: "p1"}, testNow)
			must(t, err)
			before, lines := editDump(t, s, false), editAuditText(t, path)
			err = s.EditTaskLocal(ctx, gid, readmodel.TaskEdit{
				Changes:  map[string]any{"name": "残らない"},
				Tags:     task.TagEdit{Add: []task.TagRef{{Name: "残らないタグ"}}},
				Fields:   []readmodel.FieldWrite{{FieldGID: "cf1", NewOptions: []string{"至急"}}, {FieldGID: "cf4", Append: "B"}},
				Projects: []readmodel.TaskRelation{{GID: "p2", On: true}},
			}, testNow)
			if err == nil {
				t.Fatal("taken")
			}
			if after := editDump(t, s, false); after != before {
				t.Errorf("the store changed\n%s", diffDump(before, after))
			}
			if got := editAuditText(t, path); got != lines {
				t.Errorf("recorded: %s", strings.TrimPrefix(got, lines))
			}
		})
	}
}

// Edits of one task at once: each is in whole or not at all.
func TestEditTaskLocalAtOnce(t *testing.T) {
	s := setupEdit(t)
	const n = 16
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e := readmodel.TaskEdit{Tags: task.TagEdit{Add: []task.TagRef{{Name: fmt.Sprintf("tag-%02d", i)}}}}
			if i%2 == 1 {
				e.Projects = []readmodel.TaskRelation{{GID: "nowhere", On: true}}
			}
			errs[i] = s.EditTaskLocal(context.Background(), "t1", e, testNow)
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if i%2 == 1 && !errors.Is(err, ErrNotFound) || i%2 == 0 && err != nil {
			t.Errorf("edit %d: %v", i, err)
		}
		var made sql.NullInt64
		must(t, s.db.QueryRow("SELECT count(*) FROM tags WHERE name = ?", fmt.Sprintf("tag-%02d", i)).Scan(&made))
		if want := int64(1 - i%2); made.Int64 != want {
			t.Errorf("tag of edit %d: %d, want %d", i, made.Int64, want)
		}
	}
	if ops, err := s.ListOps(t.Context()); err != nil || len(ops) != n/2 {
		t.Errorf("%d entries, %v", len(ops), err)
	}
}

package app_test

import (
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/store"
)

// Attack: every exported method of every use case that is not the desk's own is called
// with a desk gid in each string place (one at a time, the others being an Asana gid),
// so that no path from an entry point is left unchecked. Whatever the answer, nothing
// may panic, the cache may not hold a desk gid, and the outbox may not name one.

// leafFiller builds the argument values; every string leaf asks next() for its value.
type leafFiller struct{ next func() string }

func (f leafFiller) fill(t reflect.Type) reflect.Value {
	switch t.Kind() {
	case reflect.String:
		return reflect.ValueOf(f.next()).Convert(t)
	case reflect.Bool:
		return reflect.Zero(t)
	case reflect.Ptr:
		switch t.Elem().Kind() {
		case reflect.String, reflect.Bool, reflect.Struct:
			p := reflect.New(t.Elem())
			if t.Elem().Kind() == reflect.Bool {
				p.Elem().SetBool(true)
			} else {
				p.Elem().Set(f.fill(t.Elem()))
			}
			return p
		}
	case reflect.Slice:
		if k := t.Elem().Kind(); k == reflect.String || k == reflect.Struct {
			s := reflect.MakeSlice(t, 1, 1)
			s.Index(0).Set(f.fill(t.Elem()))
			return s
		}
	case reflect.Map:
		if t.Key().Kind() == reflect.String && (t.Elem().Kind() == reflect.String || t.Elem().Kind() == reflect.Interface) {
			m := reflect.MakeMap(t)
			v := f.next()
			m.SetMapIndex(reflect.ValueOf(f.next()).Convert(t.Key()), reflect.ValueOf(v).Convert(t.Elem()))
			return m
		}
	case reflect.Struct:
		v := reflect.New(t).Elem()
		if t.PkgPath() == "time" {
			return v
		}
		for i := 0; i < t.NumField(); i++ {
			if t.Field(i).IsExported() {
				v.Field(i).Set(f.fill(t.Field(i).Type))
			}
		}
		return v
	}
	return reflect.Zero(t)
}

func (e *deskEnv) cacheDeskGIDs() []string {
	e.t.Helper()
	// The sweep checks the cache after each of its hundreds of calls. A connection and a
	// query for each column made it most of the app tests' time under -race (Issue #146):
	// the env keeps a connection of its own, and one query (made again when the schema
	// changes) names every column that holds a desk gid.
	c := e.deskCheck
	if c == nil {
		db, err := sql.Open("sqlite", e.path)
		e.must(err)
		db.SetMaxOpenConns(1)
		e.t.Cleanup(func() { db.Close() })
		c = &deskCheck{db: db, schema: -1}
		e.deskCheck = c
	}
	var schema int
	e.must(c.db.QueryRowContext(e.ctx, "PRAGMA schema_version").Scan(&schema))
	if schema != c.schema {
		if c.stmt != nil {
			c.stmt.Close()
		}
		q, err := deskCheckQuery(c.db)
		e.must(err)
		c.stmt, err = c.db.PrepareContext(e.ctx, q)
		e.must(err)
		c.schema = schema
	}
	rows, err := c.stmt.QueryContext(e.ctx)
	e.must(err)
	defer rows.Close()
	var bad []string
	for rows.Next() {
		var col string
		e.must(rows.Scan(&col))
		bad = append(bad, col)
	}
	e.must(rows.Err())
	return bad
}

// deskCheck is cacheDeskGIDs' connection and query, made for the schema it was at.
type deskCheck struct {
	db     *sql.DB
	stmt   *sql.Stmt
	schema int
}

// deskCheckQuery is a query giving "table.column" for every column of the cache (not the
// desk's tables, nor the columns of free text) that holds a desk gid in some row.
func deskCheckQuery(db *sql.DB) (string, error) {
	text := map[string]bool{"name": true, "notes": true, "html_notes": true, "text": true, "html_text": true,
		"description": true, "payload": true, "value": true, "key": true, "error": true, "last_error": true,
		"title": true, "due_on": true, "start_on": true, "due_at": true, "start_at": true, "color": true, "body": true, "html_body": true, "text_md": true, "notes_md": true, "html": true}
	rows, err := db.Query(`SELECT m.name, c.name FROM sqlite_master m, pragma_table_info(m.name) c
		WHERE m.type='table' AND m.name NOT LIKE 'desk\_%' ESCAPE '\' AND m.name NOT LIKE 'sqlite_%'
		ORDER BY m.name, c.cid`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var parts []string
	tables := 0
	last := ""
	for rows.Next() {
		var tb, col string
		if err := rows.Scan(&tb, &col); err != nil {
			return "", err
		}
		if tb != last {
			tables++
			last = tb
		}
		if text[col] {
			continue
		}
		parts = append(parts, fmt.Sprintf(`SELECT '%s.%s' WHERE EXISTS (SELECT 1 FROM "%s" WHERE CAST("%s" AS TEXT) LIKE 'desk:%%')`, tb, col, tb, col))
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if tables == 0 || len(parts) == 0 {
		return "", errors.New("cacheDeskGIDs: no column to check")
	}
	return strings.Join(parts, " UNION ALL "), nil
}

// The sweep's check names a desk gid planted in any column it looks at, before and after
// a write, and in a table made after its query was (it makes the query again).
func TestCacheDeskGIDsFindsWhatIsPlanted(t *testing.T) {
	e := newDeskEnv(t)
	if bad := e.cacheDeskGIDs(); len(bad) > 0 {
		t.Fatalf("a new env: %v, want nothing", bad)
	}
	db, err := sql.Open("sqlite", e.path)
	e.must(err)
	defer db.Close()
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	// A free text column is not checked.
	exec(`UPDATE tasks SET name = 'desk:t9' WHERE gid = 't1'`)
	if bad := e.cacheDeskGIDs(); len(bad) > 0 {
		t.Errorf("a desk gid in tasks.name: %v, want nothing (free text)", bad)
	}
	exec(`UPDATE tasks SET assignee_gid = 'desk:t9', parent_gid = 'desk:t8' WHERE gid = 't1'`)
	if bad := e.cacheDeskGIDs(); !reflect.DeepEqual(bad, []string{"tasks.assignee_gid", "tasks.parent_gid"}) {
		t.Errorf("planted in tasks: %v, want tasks.assignee_gid and tasks.parent_gid", bad)
	}
	exec(`UPDATE tasks SET assignee_gid = 'me', parent_gid = '' WHERE gid = 't1'`)
	exec(`CREATE TABLE zz_later (gid TEXT)`)
	exec(`INSERT INTO zz_later VALUES ('desk:t7')`)
	if bad := e.cacheDeskGIDs(); !reflect.DeepEqual(bad, []string{"zz_later.gid"}) {
		t.Errorf("planted in a table made after the first check: %v, want zz_later.gid", bad)
	}
	// The desk's own tables are not checked.
	exec(`DELETE FROM zz_later`)
	exec(`CREATE TABLE desk_zz (gid TEXT)`)
	exec(`INSERT INTO desk_zz VALUES ('desk:t6')`)
	if bad := e.cacheDeskGIDs(); len(bad) > 0 {
		t.Errorf("a desk gid in a desk table: %v, want nothing", bad)
	}
}

func TestAttackNoDeskGIDReachesTheCacheOrTheOutbox(t *testing.T) {
	probe := newDeskEnv(t)
	receivers := func(e *deskEnv) map[string]any {
		return map[string]any{
			"Tasks": e.tasks(), "Comments": e.comments(), "Status": e.uc.Status(e.clock), "Briefs": e.uc.Briefs(e.clock),
			"Projects": e.projects(), "Relations": e.relations(), "Sections": e.sections(), "TaskOps": e.taskOps(),
			"Tags": e.uc.Tags(e.clock), "Copies": e.uc.Copies(t.TempDir(), e.clock), "FieldOptions": e.uc.FieldOptions(e.clock),
			"ProjectFields": e.uc.ProjectFields(e.clock), "Notifications": e.uc.Notifications(e.clock),
			"Goals": e.uc.Goals(e.clock), "TimeTracking": e.uc.TimeTracking(e.clock),
		}
	}
	// skipped: they only read, or are not writes to Asana
	skip := map[string]bool{}
	var gapLog []string
	calls := 0
	for rname, r := range receivers(probe) {
		rt := reflect.TypeOf(r)
		for mi := 0; mi < rt.NumMethod(); mi++ {
			m := rt.Method(mi)
			if skip[rname+"."+m.Name] {
				continue
			}
			// the number of string leaves
			n := 0
			countF := leafFiller{next: func() string { n++; return "t1" }}
			argTypes := func() []reflect.Type {
				var ts []reflect.Type
				for i := 1; i < m.Type.NumIn(); i++ {
					ts = append(ts, m.Type.In(i))
				}
				return ts
			}()
			if m.Type.IsVariadic() {
				continue
			}
			for _, at := range argTypes {
				if at.String() == "context.Context" {
					continue
				}
				countF.fill(at)
			}
			if n > 12 {
				n = 12
			}
			e := newDeskEnv(t)
			recv := reflect.ValueOf(receivers(e)[rname])
			var err error
			dp := e.project("手元")
			dt := e.task(desk.NewTask{ProjectGID: dp, Name: "メモ"})
			_, err = e.desk().CreateSection(e.ctx, dp, "節", model.Position{})
			e.must(err)
			for _, dv := range []string{dt, dp} {
				for leaf := 0; leaf < n; leaf++ {
					i := -1
					f := leafFiller{next: func() string {
						i++
						if i == leaf {
							return dv
						}
						return "t1"
					}}
					in := []reflect.Value{recv}
					for _, at := range argTypes {
						if at.String() == "context.Context" {
							in = append(in, reflect.ValueOf(e.ctx))
							continue
						}
						in = append(in, f.fill(at))
					}
					name := fmt.Sprintf("%s.%s leaf %d = %s", rname, m.Name, leaf, dv)
					func() {
						defer func() {
							if p := recover(); p != nil {
								t.Errorf("%s panicked: %v", name, p)
							}
						}()
						calls++
						out := m.Func.Call(in)
						if len(out) > 0 {
							if err, _ := out[len(out)-1].Interface().(error); err != nil && errors.Is(err, store.ErrNotAsanaInOutbox) {
								gapLog = append(gapLog, name)
							}
						}
					}()
					if bad := e.cacheDeskGIDs(); len(bad) > 0 {
						t.Errorf("%s: a desk gid in the cache: %v", name, bad)
					}
					ops, _ := e.st.ListOps(e.ctx)
					for _, op := range ops {
						if strings.HasPrefix(op.TaskGID, "desk:") {
							t.Errorf("%s: the outbox names %s", name, op.TaskGID)
						}
					}
				}
			}
		}
	}
	t.Logf("%d calls; reached the store's outbox check (second layer) in %d", calls, len(gapLog))
	for _, g := range gapLog {
		t.Logf("  layer 2 caught: %s", g)
	}
}

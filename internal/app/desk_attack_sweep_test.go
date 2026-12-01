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
	db, err := sql.Open("sqlite", e.path)
	e.must(err)
	defer db.Close()
	text := map[string]bool{"name": true, "notes": true, "html_notes": true, "text": true, "html_text": true,
		"description": true, "payload": true, "value": true, "key": true, "error": true, "last_error": true,
		"title": true, "due_on": true, "start_on": true, "due_at": true, "start_at": true, "color": true, "body": true, "html_body": true, "text_md": true, "notes_md": true, "html": true}
	tables, err := db.Query(`SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'desk\_%' ESCAPE '\' AND name NOT LIKE 'sqlite_%'`)
	e.must(err)
	var names []string
	for tables.Next() {
		var n string
		e.must(tables.Scan(&n))
		names = append(names, n)
	}
	tables.Close()
	var bad []string
	for _, tb := range names {
		cols, err := db.Query(fmt.Sprintf(`SELECT name FROM pragma_table_info('%s')`, tb))
		e.must(err)
		var cs []string
		for cols.Next() {
			var c string
			e.must(cols.Scan(&c))
			if !text[c] {
				cs = append(cs, c)
			}
		}
		cols.Close()
		for _, c := range cs {
			var n int
			e.must(db.QueryRow(fmt.Sprintf(`SELECT count(*) FROM "%s" WHERE CAST("%s" AS TEXT) LIKE 'desk:%%'`, tb, c)).Scan(&n))
			if n > 0 {
				bad = append(bad, tb+"."+c)
			}
		}
	}
	return bad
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

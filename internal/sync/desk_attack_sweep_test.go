package sync

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/store"
)

// Attack: every exported method of the sync parts and of the Asana client is called with
// a desk gid (and spellings of one that a path would hide) in each string place, one at
// a time. The path of no request may name a desk gid; nothing may panic.

type sweepFiller struct{ next func() string }

func (f sweepFiller) fill(t reflect.Type) reflect.Value {
	switch t.Kind() {
	case reflect.String:
		return reflect.ValueOf(f.next()).Convert(t)
	case reflect.Ptr:
		if k := t.Elem().Kind(); k == reflect.String || k == reflect.Struct || k == reflect.Bool {
			p := reflect.New(t.Elem())
			if k == reflect.Bool {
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

func TestAttackNoRequestPathNamesADeskGID(t *testing.T) {
	var mu gosync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.Method+" "+r.URL.EscapedPath()+" ["+r.URL.Path+"]")
		for k, vs := range r.URL.Query() { // the gids in a query (what is listed under a project, ...); text is not one
			for _, v := range vs {
				if l := strings.ToLower(strings.TrimSpace(v)); strings.HasPrefix(l, "desk:") && k != "text" && k != "query" && k != "name" && k != "q" {
					paths = append(paths, r.Method+" query "+k+"="+v+" desk:")
				}
			}
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			fmt.Fprint(w, `{"data":[]}`)
			return
		}
		fmt.Fprint(w, `{"data":{"gid":"9"}}`)
	}))
	defer srv.Close()
	ctx0 := context.Background()
	st, err := store.Open(ctx0, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	api := asana.NewClient(srv.Client())
	api.BaseURL = srv.URL
	api.MaxRetries = 0
	s := &Syncer{API: api, Store: st, CacheDir: t.TempDir(), now: func() time.Time { return now },
		sleep:    func(context.Context, time.Duration) error { return nil },
		Download: func(context.Context, string) ([]byte, error) { return nil, fmt.Errorf("no") }}
	receivers := map[string]any{
		"Client": api, "Syncer": s, "Pusher": s.Pusher(), "Puller": s.Puller(), "Details": s.Details(),
		"Goals": s.Goals(), "Templates": s.Templates(), "Search": s.Search(), "Projects": s.Projects(),
	}
	spellings := []string{"desk:0123456789abcdef", "DESK:0123456789abcdef", " desk:0123456789abcdef", "1209/../desk:0123456789abcdef"}
	calls := 0
	for rname, r := range receivers {
		rt := reflect.TypeOf(r)
		for mi := 0; mi < rt.NumMethod(); mi++ {
			m := rt.Method(mi)
			if m.Type.IsVariadic() {
				continue
			}
			var argTypes []reflect.Type
			for i := 1; i < m.Type.NumIn(); i++ {
				argTypes = append(argTypes, m.Type.In(i))
			}
			n := 0
			cf := sweepFiller{next: func() string { n++; return "1" }}
			for _, at := range argTypes {
				if at.String() != "context.Context" {
					cf.fill(at)
				}
			}
			if n > 10 {
				n = 10
			}
			for _, sp := range spellings {
				for leaf := 0; leaf < n; leaf++ {
					i := -1
					f := sweepFiller{next: func() string {
						i++
						if i == leaf {
							return sp
						}
						return "1209"
					}}
					in := []reflect.Value{reflect.ValueOf(r)}
					ctx, cancel := context.WithTimeout(ctx0, 3*time.Second)
					for _, at := range argTypes {
						if at.String() == "context.Context" {
							in = append(in, reflect.ValueOf(ctx))
						} else {
							in = append(in, f.fill(at))
						}
					}
					name := fmt.Sprintf("%s.%s leaf %d = %q", rname, m.Name, leaf, sp)
					mu.Lock()
					before := len(paths)
					mu.Unlock()
					func() {
						defer cancel()
						defer func() {
							if p := recover(); p != nil {
								t.Errorf("%s panicked: %v", name, p)
							}
						}()
						calls++
						m.Func.Call(in)
					}()
					mu.Lock()
					for _, p := range paths[before:] {
						if rname == "Client" && strings.Contains(p, " query ") {
							continue // the client's last guard looks at the path only (design.md 2 章); the layers above must stop the rest
						}
						if l := strings.ToLower(p); strings.Contains(l, "desk:") || strings.Contains(strings.ReplaceAll(l, "%253a", ""), "desk%3a") {
							t.Errorf("%s: request %s", name, p)
						}
					}
					mu.Unlock()
				}
			}
		}
	}
	t.Logf("%d calls, %d requests", calls, len(paths))
}

package mcpserver

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
)

// Every argument of update_task other than gid and custom_fields is refused on an item,
// before anything is queued.
func TestAttackUpdateTaskGitHubOtherArguments(t *testing.T) {
	gh := &ghProvider{}
	s, st := projectsServer(t, gh)
	ctx := context.Background()
	typ := reflect.TypeOf(UpdateTaskInput{})
	for i := range typ.NumField() {
		f := typ.Field(i)
		if f.Name == "GID" || f.Name == "CustomFields" {
			continue
		}
		in := UpdateTaskInput{GID: "gh:PVTI_1", CustomFields: map[string]any{"Status": "Done"}}
		v := reflect.ValueOf(&in).Elem().Field(i)
		switch f.Type.Kind() {
		case reflect.Pointer:
			p := reflect.New(f.Type.Elem())
			switch f.Type.Elem().Kind() {
			case reflect.String:
				p.Elem().SetString("x")
			case reflect.Bool:
				p.Elem().SetBool(true)
			}
			v.Set(p)
		case reflect.Slice:
			v.Set(reflect.ValueOf([]string{"x"}))
		case reflect.Map: // append_custom_fields (Issue #165)
			v.Set(reflect.ValueOf(map[string]string{"Status": "x"}))
		case reflect.Bool:
			v.SetBool(true)
		default:
			t.Fatalf("field %s of kind %s", f.Name, f.Type.Kind())
		}
		if _, _, err := s.updateTask(ctx, nil, in); err == nil {
			t.Errorf("%s: accepted with custom_fields on an item", f.Name)
		}
	}
	if ops, _ := st.PendingGitHubOps(ctx); len(ops) != 0 {
		t.Errorf("%d queued", len(ops))
	}
	if gh.pushes != 0 {
		t.Errorf("%d pushes", gh.pushes)
	}
}

// Items GitHub's cache holds but may not be changed (a project not in the settings, a
// project the viewer may not change), and bad ids, are refused before a push.
func TestAttackUpdateTaskGitHubRefusedTargets(t *testing.T) {
	gh := &ghProvider{}
	s, st := projectsServer(t, gh)
	ctx := context.Background()
	for _, gid := range []string{"gh:PVTI_9", "gh:PVT_1", "gh:PR_1", "gh:", "gh:PVTI_1\n", "gh:PVTI_1 ", "PVTI_1", "gh:PVTI_" + strings.Repeat("x", 200)} {
		if _, _, err := s.updateTask(ctx, nil, UpdateTaskInput{GID: gid, CustomFields: map[string]any{"Status": "Done"}}); err == nil {
			t.Errorf("%q: accepted", gid)
		}
	}
	if ops, _ := st.PendingGitHubOps(ctx); len(ops) != 0 || gh.pushes != 0 {
		t.Errorf("%d queued, %d pushes", len(ops), gh.pushes)
	}
}

// Values of the wrong shape.
func TestAttackUpdateTaskGitHubValueShapes(t *testing.T) {
	gh := &ghProvider{}
	s, st := projectsServer(t, gh)
	ctx := context.Background()
	for _, fields := range []map[string]any{
		nil,
		{},
		{"Status": true},
		{"Status": map[string]any{"a": 1}},
		{"Status": []any{}},
		{"Status": 1.0},
		{"Status": 1e300},
		{"Due date": 20261201.0},
		{"Due date": "2026-12-01T10:00:00"},
		{"Due date": "2026-02-30"},
		{"Status": "Done\x00"},
		{"Status": "Do\x1bne"},
		{"Status": strings.Repeat("D", 1<<20)},
		{strings.Repeat("S", 1<<16): "Done"},
		{"": "Done"},
		{" ": "Done"},
		{"Status": "Done", "Nope": "x"}, // one bad: none queued
	} {
		if _, _, err := s.updateTask(ctx, nil, UpdateTaskInput{GID: "gh:PVTI_1", CustomFields: fields}); err == nil {
			t.Errorf("%.80v: accepted", fields)
		}
	}
	if ops, _ := st.PendingGitHubOps(ctx); len(ops) != 0 || gh.pushes != 0 {
		t.Errorf("%d queued, %d pushes", len(ops), gh.pushes)
	}
}

// The writer is the MCP client that called, as its session named itself (cleaned), never
// an argument: a client called "tui" is mcp:tui.
func TestAttackUpdateTaskGitHubWriter(t *testing.T) {
	for _, name := range []string{"tui", "cli:agent", "evil\x1b[31m name", strings.Repeat("n", 500), ""} {
		gh := &ghProvider{}
		s, st := projectsServer(t, gh)
		cs := connectAs(t, s, name)
		mustCall(t, cs, "update_task", map[string]any{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"Status": "Done"}}, nil)
		if res := call(t, cs, "update_task", map[string]any{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"Status": "Todo"}, "by": "tui"}, nil); !res.IsError {
			t.Errorf("%q: an argument naming the writer was accepted", name)
		}
		ops, err := st.PendingGitHubOps(context.Background())
		if err != nil || len(ops) != 1 {
			t.Fatalf("%q: ops %v %v", name, ops, err)
		}
		p, _ := outbox.PayloadOf[outbox.GitHubSetField](ops[0])
		if !strings.HasPrefix(p.By, "mcp") || strings.ContainsAny(p.By, "\x1b\n") || len([]rune(p.By)) > 80 || p.By == "tui" || p.By == "cli:agent" {
			t.Errorf("%q: written by %q", name, p.By)
		}
	}
}

// Concurrent callers cannot get past 60 changes in an hour; later, the hour passes.
func TestAttackUpdateTaskGitHubRateConcurrent(t *testing.T) {
	gh := &ghProvider{}
	s, _ := projectsServer(t, gh)
	ctx := context.Background()
	var mu sync.Mutex
	ok, limited, other := 0, 0, 0
	var wg sync.WaitGroup
	for i := range 90 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v := []string{"Done", "Todo"}[i%2]
			_, _, err := s.updateTask(ctx, nil, UpdateTaskInput{GID: "gh:PVTI_1", CustomFields: map[string]any{"Status": v}})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case strings.Contains(err.Error(), "1 時間に GitHub に書ける回数"):
				limited++
			default:
				other++
				t.Logf("other error: %v", err)
			}
		}()
	}
	wg.Wait()
	if ok != githubFieldWritesPerHour || limited != 90-githubFieldWritesPerHour || other != 0 {
		t.Fatalf("ok %d, limited %d, other %d", ok, limited, other)
	}
	later := testNow.Add(61 * time.Minute)
	s.Now = func() time.Time { return later }
	if _, _, err := s.updateTask(ctx, nil, UpdateTaskInput{GID: "gh:PVTI_1", CustomFields: map[string]any{"Status": "Done"}}); err != nil {
		t.Errorf("after the hour: %v", err)
	}
}

// Several changes in one call count one each: 31 calls of two fields cannot all pass.
func TestAttackUpdateTaskGitHubRateCountsChanges(t *testing.T) {
	s, _ := projectsServer(t, &ghProvider{})
	ctx := context.Background()
	for i := range 30 {
		status, due := []string{"Done", "Todo"}[i%2], []string{"+1d", "+2d"}[i%2]
		if _, _, err := s.updateTask(ctx, nil, UpdateTaskInput{GID: "gh:PVTI_1", CustomFields: map[string]any{"Status": status, "Due date": due}}); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if _, _, err := s.updateTask(ctx, nil, UpdateTaskInput{GID: "gh:PVTI_1", CustomFields: map[string]any{"Status": "Done"}}); err == nil {
		t.Error("the 61st change passed")
	}
}

// Against a fake GitHub: a 502 on the mutation leaves the change queued and the next
// update_task sends both changes, once each.
func TestAttackGitHubFieldsEndToEnd502(t *testing.T) {
	f := fakegithub.New(t)
	items := f.ServeItems()
	items.Put("PVT_1", "PVTI_1")
	items.Set("PVTI_1", "F_S", map[string]any{"optionId": "O_T"})
	items.Set("PVTI_1", "F_D", map[string]any{"date": "2026-11-15"})
	s := githubServer(t, f)
	cs := connect(t, s)

	f.Fail("SetFields", 502, "bad gateway")
	var out WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"Status": "Done"}}, &out)
	if out.Sent || !strings.Contains(out.Note, "積みました") {
		t.Errorf("502: %+v", out)
	}
	if v := items.Value("PVTI_1", "F_S"); v["optionId"] != "O_T" {
		t.Errorf("GitHub's Status %v", v)
	}
	f.Clear("SetFields")
	mustCall(t, cs, "update_task", map[string]any{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"Due date": "2026-12-24"}}, &out)
	if !out.Sent || items.Value("PVTI_1", "F_S")["optionId"] != "O_D" || items.Value("PVTI_1", "F_D")["date"] != "2026-12-24" {
		t.Errorf("after: %+v, GitHub %v %v", out, items.Value("PVTI_1", "F_S"), items.Value("PVTI_1", "F_D"))
	}
	sets := 0
	for _, s := range items.Sets() {
		if s.Field == "F_S" {
			sets++
		}
	}
	if sets != 1 { // (the 502 one did not reach GitHub: not counted)
		t.Errorf("Status was asked %d times", sets)
	}
}

// GitHub changed the field meanwhile: the change is a conflict, GitHub's value stays, and
// the agent is told.
func TestAttackGitHubFieldsConflictEndToEnd(t *testing.T) {
	f := fakegithub.New(t)
	items := f.ServeItems()
	items.Put("PVT_1", "PVTI_1")
	items.Set("PVTI_1", "F_S", map[string]any{"optionId": "O_other"}) // GitHub: another; the cache says Todo
	s := githubServer(t, f)
	cs := connect(t, s)
	var out WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"Due date": "2026-12-24", "Status": "Done"}}, &out)
	if out.Sent || !strings.Contains(out.Note, "競合") {
		t.Errorf("out %+v", out)
	}
	if v := items.Value("PVTI_1", "F_S"); v["optionId"] != "O_other" {
		t.Errorf("GitHub's Status overwritten: %v", v)
	}
}

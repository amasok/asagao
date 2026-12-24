package mcpserver

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	stdsync "sync"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/ui/format"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #165 (design 2 章): update_task's dry_run and confirm of custom field changes, and
// append_custom_fields.

// confirmFields gives t1 the fields 優先度 (cf1, enum: o1 高, o2 中, o3 低) set to 中 and
// PR (cf4, text) set to "A".
func confirmFields(t *testing.T) *store.Store {
	t.Helper()
	st := seed(t)
	st.SetDescribeChange(format.DescribeChangeNow)
	ctx := context.Background()
	on := true
	opts := []asana.EnumOption{{GID: "o1", Name: "高", Enabled: &on}, {GID: "o2", Name: "中", Enabled: &on}, {GID: "o3", Name: "低", Enabled: &on}}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{
		{GID: "s1", CustomField: asana.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "enum", EnumOptions: opts}},
		{GID: "s4", CustomField: asana.CustomField{GID: "cf4", Name: "PR", ResourceSubtype: "text"}},
	}); err != nil {
		t.Fatal(err)
	}
	a, mid := "A", "中"
	ref := func(gid string) *asana.Ref { return &asana.Ref{GID: gid} }
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", Workspace: ref("w1"), Assignee: &asana.Ref{GID: "me", Name: "Me"},
		Memberships: []asana.Membership{{Project: ref("p1"), Section: ref("s1")}},
		CustomFields: []asana.CustomField{
			{GID: "cf1", Name: "優先度", ResourceSubtype: "enum", EnumValue: &opts[1], DisplayValue: &mid},
			{GID: "cf4", Name: "PR", ResourceSubtype: "text", TextValue: &a, DisplayValue: &a}}}}); err != nil {
		t.Fatal(err)
	}
	return st
}

// fieldAsana is a fake Asana with t1 and its fields 優先度 and PR.
type fieldAsana struct {
	mu       stdsync.Mutex
	priority string // option gid
	pr       string
	puts     int
}

func (a *fieldAsana) taskJSON() string {
	names := map[string]string{"o1": "高", "o2": "中", "o3": "低"}
	ev, dv := "null", "null"
	if a.priority != "" {
		ev = fmt.Sprintf(`{"gid":%q,"name":%q,"enabled":true}`, a.priority, names[a.priority])
		dv = fakeasana.Quote(names[a.priority])
	}
	tv := "null"
	if a.pr != "" {
		tv = fakeasana.Quote(a.pr)
	}
	return `{"gid":"t1","name":"ソファを買う","modified_at":"2026-11-13T00:00:00Z","workspace":{"gid":"w1"},` +
		`"memberships":[{"project":{"gid":"p1"},"section":{"gid":"s1"}}],` +
		fmt.Sprintf(`"custom_fields":[{"gid":"cf1","name":"優先度","resource_subtype":"enum","enum_value":%s,"display_value":%s},`+
			`{"gid":"cf4","name":"PR","resource_subtype":"text","text_value":%s,"display_value":%s}]}`, ev, dv, tv, tv)
}

func (a *fieldAsana) set(priority, pr string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.priority, a.pr = priority, pr
}

func (a *fieldAsana) state() (string, string, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.priority, a.pr, a.puts
}

// onlineFields is a server on confirmFields' store that reaches a fieldAsana.
func onlineFields(t *testing.T) (*fieldAsana, *store.Store, *Server) {
	t.Helper()
	st := confirmFields(t)
	a := &fieldAsana{priority: "o2", pr: "A"}
	fake := fakeasana.New(t)
	fake.Me("me", "Me")
	fake.Handle("GET /tasks/t1", func(w http.ResponseWriter, _ *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		fakeasana.WriteData(w, a.taskJSON())
	})
	fake.Handle("PUT /tasks/t1", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.puts++
		if cf, ok := fakeasana.Body(r)["custom_fields"].(map[string]any); ok {
			if v, ok := cf["cf1"]; ok {
				a.priority, _ = v.(string)
			}
			if v, ok := cf["cf4"]; ok {
				a.pr, _ = v.(string)
			}
		}
		fakeasana.WriteData(w, a.taskJSON())
	})
	srv := &Server{app: wire.AgentUseCases(st), Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
		api := asana.NewClient(fake.Client())
		api.BaseURL, api.MaxRetries = fake.URL, 0
		return &sync.Syncer{API: api, Store: st, Cfg: sync.Config{CompletedDays: 14}}, nil
	}, nil)}
	return a, st, srv
}

func opCount(t *testing.T, st *store.Store) int {
	t.Helper()
	ops, err := st.ListOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return len(ops)
}

func TestUpdateTaskFieldDryRunWritesNothing(t *testing.T) {
	st := confirmFields(t)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	before := take(t, st, "t1")
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "dry_run": true,
		"custom_fields": map[string]any{"優先度": "高"}, "append_custom_fields": map[string]any{"PR": " B "}}, &w)
	if w.DryRun == nil || len(w.DryRun.Changes) != 2 || len(w.Confirm) != 20 || w.Sent || !strings.HasPrefix(w.Note, "dry run") {
		t.Fatalf("dry run = %+v", w)
	}
	got := map[string]FieldChangeOutput{}
	for _, c := range w.DryRun.Changes {
		got[c.Field] = c
	}
	if c := got["優先度"]; c.Op != "set" || c.Before != "中" || c.After != "高" || c.Unchanged || c.FieldGID != "cf1" || c.Type != "enum" {
		t.Fatalf("優先度 = %+v", c)
	}
	if c := got["PR"]; c.Op != "append" || c.Before != "A" || c.After != "A B" || c.Unchanged {
		t.Fatalf("PR = %+v", c)
	}
	if n := opCount(t, st); n != 0 {
		t.Fatalf("%d queued", n)
	}
	if after := take(t, st, "t1"); !reflect.DeepEqual(before, after) {
		t.Fatalf("the dry run changed the task:\n%+v\n%+v", before, after)
	}
	// The same call gives the same token.
	var again WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "dry_run": true,
		"custom_fields": map[string]any{"優先度": "高"}, "append_custom_fields": map[string]any{"PR": "B"}}, &again)
	if again.Confirm != w.Confirm {
		t.Fatalf("tokens %q, %q", w.Confirm, again.Confirm)
	}
}

func TestUpdateTaskFieldDryRunWithoutToken(t *testing.T) {
	st := confirmFields(t)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "dry_run": true,
		"custom_fields": map[string]any{"優先度": "中"}, "append_custom_fields": map[string]any{"PR": "A"}}, &w)
	if w.Confirm != "" || len(w.DryRun.Changes) != 2 || !w.DryRun.Changes[0].Unchanged || !w.DryRun.Changes[1].Unchanged ||
		!strings.Contains(w.Note, "No field would change") {
		t.Fatalf("all unchanged = %+v", w)
	}
	// A field with an unsent change (offline) has no token.
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "custom_fields": map[string]any{"優先度": "低"}}, &w)
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "dry_run": true, "custom_fields": map[string]any{"優先度": "高"}}, &w)
	if w.Confirm != "" || !w.DryRun.Changes[0].Unsent || !strings.Contains(w.Note, "call `sync`") {
		t.Fatalf("unsent = %+v", w)
	}
}

func TestUpdateTaskFieldConfirmRefusals(t *testing.T) {
	st := confirmFields(t)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "dry_run": true, "custom_fields": map[string]any{"優先度": "高"}}, &w)
	token := w.Confirm
	set := map[string]any{"優先度": "高"}
	for name, c := range map[string]struct {
		args map[string]any
		want string
	}{
		"empty confirm":        {map[string]any{"gid": "t1", "custom_fields": set, "confirm": ""}, "confirm is empty"},
		"blank confirm":        {map[string]any{"gid": "t1", "custom_fields": set, "confirm": "   "}, "confirm is empty"},
		"dry_run and confirm":  {map[string]any{"gid": "t1", "custom_fields": set, "dry_run": true, "confirm": token}, "cannot be used together"},
		"confirm with name":    {map[string]any{"gid": "t1", "custom_fields": set, "confirm": token, "name": "x"}, "custom_fields and append_custom_fields only"},
		"dry_run with done":    {map[string]any{"gid": "t1", "custom_fields": set, "dry_run": true, "completed": true}, "custom_fields and append_custom_fields only"},
		"no fields":            {map[string]any{"gid": "t1", "dry_run": true}, "nothing to update"},
		"other token":          {map[string]any{"gid": "t1", "custom_fields": set, "confirm": strings.Repeat("0", 20)}, "confirm does not match"},
		"shorter token":        {map[string]any{"gid": "t1", "custom_fields": set, "confirm": token[:19]}, "confirm does not match"},
		"longer token":         {map[string]any{"gid": "t1", "custom_fields": set, "confirm": token + "0"}, "confirm does not match"},
		"other after":          {map[string]any{"gid": "t1", "custom_fields": map[string]any{"優先度": "低"}, "confirm": token}, "confirm does not match"},
		"set and append":       {map[string]any{"gid": "t1", "custom_fields": map[string]any{"PR": "x"}, "append_custom_fields": map[string]any{"PR": "y"}}, "append_custom_fields"},
		"append to enum":       {map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"優先度": "y"}}, "only a text field"},
		"append a newline":     {map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": "a\nb"}}, "append_custom_fields"},
		"append too long":      {map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": strings.Repeat("a", 1025)}}, "append_custom_fields"},
		"append ESC":           {map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": "a\x1b[31m"}}, "append_custom_fields"},
		"gh: dry_run":          {map[string]any{"gid": "gh:PVTI_x", "custom_fields": set, "dry_run": true}, "not for a GitHub project item"},
		"gh: confirm":          {map[string]any{"gid": "gh:PVTI_x", "custom_fields": set, "confirm": token}, "not for a GitHub project item"},
		"gh: append":           {map[string]any{"gid": "gh:PVTI_x", "append_custom_fields": map[string]any{"PR": "a"}}, "not for a GitHub project item"},
		"desk: dry_run + name": {map[string]any{"gid": "desk:1", "custom_fields": set, "dry_run": true, "name": "x"}, ""},
	} {
		before := take(t, st, "t1")
		wantError(t, cs, "update_task", c.args, c.want)
		if n := opCount(t, st); n != 0 {
			t.Fatalf("%s: %d queued", name, n)
		}
		if after := take(t, st, "t1"); !reflect.DeepEqual(before, after) {
			t.Fatalf("%s: the task changed", name)
		}
	}
	// The right token still works after all that.
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "custom_fields": set, "confirm": token}, &w)
	if w.Sent || opCount(t, st) != 1 {
		t.Fatalf("offline confirm = %+v", w)
	}
	ops, _ := st.ListOps(context.Background())
	if ops[0].Payload["confirmed"] != true {
		t.Fatalf("not marked confirmed: %+v", ops[0].Payload)
	}
}

func TestUpdateTaskFieldConfirmSends(t *testing.T) {
	a, _, srv := onlineFields(t)
	cs := connectEn(t, srv)
	var w WriteOutput
	args := map[string]any{"gid": "t1", "custom_fields": map[string]any{"優先度": "高"}, "append_custom_fields": map[string]any{"PR": "B"}}
	args["dry_run"] = true
	mustCall(t, cs, "update_task", args, &w)
	delete(args, "dry_run")
	args["confirm"] = w.Confirm
	mustCall(t, cs, "update_task", args, &w)
	if !w.Sent || len(w.Discarded) != 0 {
		t.Fatalf("confirm = %+v", w)
	}
	if p, pr, _ := a.state(); p != "o1" || pr != "A B" {
		t.Fatalf("Asana has %q, %q", p, pr)
	}
}

func TestUpdateTaskFieldConfirmNotSentWhenAsanaChanged(t *testing.T) {
	a, st, srv := onlineFields(t)
	cs := connectEn(t, srv)
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "dry_run": true, "custom_fields": map[string]any{"優先度": "高"}}, &w)
	a.set("o3", "A") // someone set 低 in Asana after the dry run
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "custom_fields": map[string]any{"優先度": "高"}, "confirm": w.Confirm}, &w)
	if w.Sent || len(w.Discarded) != 1 || !strings.Contains(w.Discarded[0].Reason, "確かめたあとで") {
		t.Fatalf("output = %+v", w)
	}
	if !strings.Contains(w.Note, "changed after the dry run") || strings.Contains(w.Note, "deleted") {
		t.Fatalf("note = %q", w.Note)
	}
	if p, _, puts := a.state(); p != "o3" || puts != 0 {
		t.Fatalf("Asana has %q after %d PUT", p, puts)
	}
	if n := opCount(t, st); n != 0 {
		t.Fatalf("%d left queued", n)
	}
}

func TestUpdateTaskAppendAppendsToAsanasValue(t *testing.T) {
	a, _, srv := onlineFields(t)
	cs := connectEn(t, srv)
	a.set("o2", "A C") // the cache still has "A"
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": "B"}}, &w)
	if !w.Sent {
		t.Fatalf("append = %+v", w)
	}
	if _, pr, _ := a.state(); pr != "A C B" {
		t.Fatalf("Asana has %q", pr)
	}
}

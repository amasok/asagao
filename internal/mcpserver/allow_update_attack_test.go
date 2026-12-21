package mcpserver

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
)

// Attacks on write-allow stage 2 (Issue #188): every argument of update_task is either
// named by an allowance or refused, whatever its value.

// Each argument alone passes with its own allowance and is refused with any other one, so
// no field of UpdateTaskInput is left out of the check (or of what can be allowed).
func TestCheckUpdateArgsEveryField(t *testing.T) {
	rt := reflect.TypeOf(UpdateTaskInput{})
	var names []string
	for i := range rt.NumField() {
		n, _, _ := strings.Cut(rt.Field(i).Tag.Get("json"), ",")
		if n != "" && n != "-" {
			names = append(names, n)
		}
	}
	nonZero := func(f reflect.Value) {
		switch f.Kind() {
		case reflect.Pointer:
			f.Set(reflect.New(f.Type().Elem())) // pointer to the zero value: given
		case reflect.Slice:
			f.Set(reflect.MakeSlice(f.Type(), 0, 0)) // empty but not nil: given
		case reflect.Map:
			f.Set(reflect.MakeMap(f.Type()))
		case reflect.Bool:
			f.SetBool(true)
		case reflect.String:
			f.SetString("x")
		default:
			t.Fatalf("kind %v", f.Kind())
		}
	}
	for _, name := range names {
		if name == "gid" || name == "dry_run" || name == "confirm" {
			continue
		}
		if name == "add_local_projects" || name == "remove_local_projects" { // (Issue #313: never refused)
			var in UpdateTaskInput
			in.AddLocalProjects, in.RemoveLocalProjects = []string{"x"}, []string{"x"}
			if err := mustAllow(t, "update_task:name").checkUpdateArgs(in); err != nil {
				t.Errorf("%s under update_task:name: %v", name, err)
			}
			continue
		}
		var in UpdateTaskInput
		for i := range rt.NumField() {
			if n, _, _ := strings.Cut(rt.Field(i).Tag.Get("json"), ","); n == name {
				nonZero(reflect.ValueOf(&in).Elem().Field(i))
			}
		}
		own := name
		if name == "append_separator" {
			own = "append_custom_fields"
		}
		allowed := []string{"update_task:" + own}
		if own == "add_missing_options" {
			allowed = append(allowed, "update_task:custom_fields")
			in.CustomFields = nil
		}
		if err := mustAllow(t, allowed...).checkUpdateArgs(in); err != nil {
			t.Errorf("%s with its own allowance: %v", name, err)
		}
		other := "completed"
		if own == "completed" {
			other = "name"
		}
		err := mustAllow(t, "update_task:"+other).checkUpdateArgs(in)
		var na *WriteNotAllowedError
		if !errors.As(err, &na) || len(na.Args) != 1 || na.Args[0] != name {
			t.Errorf("%s with %s allowed: %v", name, other, err)
		}
	}
}

// An argument given with its zero value (false, "", an empty list or map) still counts as
// given: only nil (absent or null) does not.
func TestCheckUpdateArgsZeroValuesCount(t *testing.T) {
	no, empty := false, ""
	a := mustAllow(t, "update_task:due_on")
	for name, in := range map[string]UpdateTaskInput{
		"completed":            {GID: "1", Completed: &no},
		"name":                 {GID: "1", Name: &empty},
		"custom_fields":        {GID: "1", CustomFields: map[string]any{}},
		"append_custom_fields": {GID: "1", AppendCustomFields: map[string]string{}},
		"remove_tags":          {GID: "1", RemoveTags: []string{}},
	} {
		if err := a.checkUpdateArgs(in); !errors.Is(err, app.ErrWriteNotAllowed) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// One field named by another argument, by gid, by name, in both: the allowed one is
// written together with the others, or nothing is. A name with a refused field, a null
// (clear), add_missing_options: nothing at all is written, not even the allowed parts.
func TestAllowWriteFieldsAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	st := confirmFields(t)
	cs := fieldsServer(t, st, path,
		"update_task:name", "update_task:add_missing_options",
		"update_task:custom_fields=優先度", "update_task:append_custom_fields=cf4")
	before := outboxCount(t, st)
	snap := take(t, st, "t1")
	for name, args := range map[string]map[string]any{
		"name with a refused field":    {"name": "改名", "custom_fields": map[string]any{"PR": "x"}},
		"clear a refused field":        {"custom_fields": map[string]any{"cf4": nil}},
		"clear with an allowed one":    {"custom_fields": map[string]any{"優先度": "高", "PR": ""}},
		"new option of a refused one":  {"custom_fields": map[string]any{"PR": "x"}, "add_missing_options": true},
		"the append's field as set":    {"custom_fields": map[string]any{"cf4": "x"}},
		"the set's field as append":    {"append_custom_fields": map[string]any{"優先度": "x"}},
		"the set's gid as append":      {"append_custom_fields": map[string]any{"cf1": "x"}},
		"a part of a name":             {"custom_fields": map[string]any{"P": "x"}},
		"a name with spaces":           {"custom_fields": map[string]any{" PR ": "x"}},
		"allowed set, refused append":  {"custom_fields": map[string]any{"優先度": "高"}, "append_custom_fields": map[string]any{"優先度": "x"}},
		"refused set, allowed append":  {"custom_fields": map[string]any{"PR": "x"}, "append_custom_fields": map[string]any{"PR": "y"}},
		"a new option of a refused":    {"custom_fields": map[string]any{"優先度": "新しい", "PR": "x"}, "add_missing_options": true},
		"dry run of a refused":         {"custom_fields": map[string]any{"PR": "x"}, "dry_run": true, "name": "改名"},
		"confirm of a refused":         {"custom_fields": map[string]any{"PR": "x"}, "confirm": "0123456789abcdef"},
		"separator with a refused set": {"custom_fields": map[string]any{"PR": "x"}, "append_separator": "newline"},
	} {
		args["gid"] = "t1"
		res := call(t, cs, "update_task", args, nil)
		if msg := toolError(res); msg == "" {
			t.Errorf("%s: not refused", name)
		}
	}
	if n := outboxCount(t, st); n != before {
		t.Fatalf("outbox %d -> %d", before, n)
	}
	if after := take(t, st, "t1"); !reflect.DeepEqual(snap, after) {
		t.Errorf("t1 changed: %+v -> %+v", snap, after)
	}
}

// The allowed set and append together are written, by name and by gid, and the same
// field in both stays refused as one field twice.
func TestAllowWriteFieldsBothAllowed(t *testing.T) {
	st := confirmFields(t)
	cs := fieldsServer(t, st, filepath.Join(t.TempDir(), "audit.log"),
		"update_task:custom_fields=cf1", "update_task:append_custom_fields=PR", "update_task:append_separator")
	before := outboxCount(t, st)
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1",
		"custom_fields": map[string]any{"優先度": "高"}, "append_custom_fields": map[string]any{"cf4": "B"}}, nil)
	if n := outboxCount(t, st); n <= before {
		t.Errorf("not queued: %d -> %d", before, n)
	}
}

// A name that is another field's gid, in the allowance or in the call, is compared as the
// field it resolves to: it cannot reach a field its gid or name is not allowed by.
func TestAllowWriteGidAsName(t *testing.T) {
	a := mustAllow(t, "update_task:custom_fields=cf1")
	// the field named like an allowed gid, with another gid, is allowed by its name (the
	// allowance names a field by gid or name: design.md 3.3); a field of that gid is too
	if a.checkFields("custom_fields", false, []allowField{{"cf1", "x"}}) != nil {
		t.Error("gid not allowed")
	}
	// GitHub: a plain gid in the allowance does not allow a GitHub field of that node id
	if err := a.checkFields("custom_fields", true, []allowField{{"cf1", "x"}}); err == nil {
		t.Error("plain gid allowed a GitHub field")
	}
	// and gh:<id> does not allow Asana's
	c := mustAllow(t, "update_task:custom_fields=gh:F_S")
	if err := c.checkFields("custom_fields", false, []allowField{{"F_S", "x"}}); err == nil {
		t.Error("gh: id allowed an Asana field")
	}
	// an empty name or gid never matches an allowance
	for _, f := range []allowField{{"", ""}, {"", " "}, {" ", ""}} {
		for _, gh := range []bool{false, true} {
			if err := mustAllow(t, "update_task:custom_fields=PR,gh:F_S").checkFields("custom_fields", gh, []allowField{f}); err == nil {
				t.Errorf("%+v gh=%v allowed", f, gh)
			}
		}
	}
	// a field named like a different allowed field's gid is allowed only by that name
	if err := mustAllow(t, "update_task:custom_fields=cf4").checkFields("custom_fields", false, []allowField{{"cf1", "CF4"}}); err != nil {
		t.Errorf("by name, any case: %v", err)
	}
}

// An allowance with no field or an empty one is refused at the start, never read as "any".
func TestAllowWriteEmptyFieldList(t *testing.T) {
	for _, v := range []string{"update_task:custom_fields=", "update_task:custom_fields=,", "update_task:custom_fields=gh:", "update_task:custom_fields= ", "update_task:custom_fields=PR,gh: "} {
		a, err := ParseAllowWrite([]string{v})
		if err == nil && a.checkFields("custom_fields", true, []allowField{{"F", "x"}}) == nil {
			t.Errorf("%q allows a GitHub field", v)
		}
		if err == nil && a.checkFields("custom_fields", false, []allowField{{"c", "x"}}) == nil {
			t.Errorf("%q allows an Asana field", v)
		}
	}
}

// A GitHub item through MCP: arguments, the hour's count, nothing queued, and the record.
func TestAllowWriteGitHubItemAttacks(t *testing.T) {
	ctx := context.Background()
	s, st := projectsServer(t, &ghProvider{})
	s.AllowWrite = mustAllow(t, "update_task:custom_fields=gh:Status", "update_task:name")
	// another argument: refused whole, before the count
	_, _, err := s.updateTask(ctx, nil, UpdateTaskInput{GID: "gh:PVTI_1", CustomFields: map[string]any{"Status": "Done"}, Notes: ptr("x")})
	if !errors.Is(err, app.ErrWriteNotAllowed) {
		t.Errorf("notes: %v", err)
	}
	// a refusal then an allowed write: the count is exactly the allowed one
	for _, in := range []map[string]any{
		{"Due date": "+1d"},
		{"F_D": nil}, // clear, by id
		{"Status": "Done", "Due date": ""},
		{" due date ": "+1d"},
	} {
		_, _, err := s.updateTask(ctx, nil, UpdateTaskInput{GID: "gh:PVTI_1", CustomFields: in})
		if !errors.Is(err, app.ErrWriteNotAllowed) {
			t.Errorf("%v: %v", in, err)
		}
	}
	if len(s.githubFieldWrites.calls) != 0 {
		t.Errorf("%d writes counted", len(s.githubFieldWrites.calls))
	}
	if ops, _ := st.PendingGitHubOps(ctx); len(ops) != 0 {
		t.Errorf("queued %d", len(ops))
	}
	if _, _, err := s.updateTask(ctx, nil, UpdateTaskInput{GID: "gh:PVTI_1", CustomFields: map[string]any{"Status": "Done"}}); err != nil {
		t.Fatal(err)
	}
	if len(s.githubFieldWrites.calls) != 1 {
		t.Errorf("%d writes counted, want 1", len(s.githubFieldWrites.calls))
	}
	// dry_run, confirm and append on an item: the GitHub error, never a write
	for _, in := range []UpdateTaskInput{
		{GID: "gh:PVTI_1", CustomFields: map[string]any{"Status": "Done"}, DryRun: true},
		{GID: "gh:PVTI_1", CustomFields: map[string]any{"Due date": "+1d"}, DryRun: true},
	} {
		if _, _, err := s.updateTask(ctx, nil, in); err == nil {
			t.Errorf("%+v: no error", in)
		}
	}
}

// Through the wire: a refused GitHub item field is recorded as refused / not_allowed, and
// leaves the hour's count alone.
func TestAllowWriteGitHubItemRecorded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	s, st := projectsServer(t, &ghProvider{})
	log := audit.New("mcp", func() (settings.AuditConfig, error) { return settings.AuditConfig{File: path}, nil })
	st.SetAudit(log)
	s.Audit = log
	s.AllowWrite = mustAllow(t, "update_task:custom_fields=gh:Status")
	cs := connectAsEn(t, s, "claude-code")
	wantError(t, cs, "update_task", map[string]any{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"Due date": "+1d"}},
		"update_task: the custom field", "is not allowed on this server")
	if len(s.githubFieldWrites.calls) != 0 {
		t.Errorf("%d writes counted", len(s.githubFieldWrites.calls))
	}
	if ops, _ := st.PendingGitHubOps(context.Background()); len(ops) != 0 {
		t.Errorf("queued %d", len(ops))
	}
	var lines []map[string]any
	for _, l := range auditLines(t, path) {
		if l["event"] == "refused" {
			lines = append(lines, l)
		}
	}
	if len(lines) != 1 {
		t.Fatalf("refused lines: %v (want 1)", lines)
	}
	r, _ := lines[0]["reason"].(map[string]any)
	msg, _ := r["message"].(string)
	if r["code"] != "not_allowed" || lines[0]["tool"] != "update_task" || lines[0]["by"] != "mcp:claude-code" ||
		!strings.Contains(msg, "the custom field") {
		t.Errorf("line %v", lines[0])
	}
}

// A text field allowed for custom_fields only is not allowed for append_custom_fields:
// each argument's own list is compared (not only fields that fail to resolve otherwise).
func TestAllowWriteFieldsPerArgument(t *testing.T) {
	a := mustAllow(t, "update_task:custom_fields=PR", "update_task:append_custom_fields=優先度")
	set := []app.FieldValue{{Field: readmodel.CustomFieldView{GID: "cf4", Name: "PR"}}}
	if err := a.fieldValuesAllowed(set, nil); err != nil {
		t.Errorf("set: %v", err)
	}
	if err := a.fieldValuesAllowed(nil, set); !errors.Is(err, app.ErrWriteNotAllowed) {
		t.Errorf("append of a field allowed for set only: %v", err)
	}
	if err := a.fieldValuesAllowed(set, set); !errors.Is(err, app.ErrWriteNotAllowed) {
		t.Errorf("set and append: %v", err)
	}
	st := confirmFields(t)
	cs := fieldsServer(t, st, filepath.Join(t.TempDir(), "audit.log"),
		"update_task:custom_fields=PR", "update_task:append_custom_fields=優先度")
	before := outboxCount(t, st)
	wantError(t, cs, "update_task", map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": "x"}},
		"the custom field", "is not allowed on this server")
	if n := outboxCount(t, st); n != before {
		t.Errorf("outbox %d -> %d", before, n)
	}
}

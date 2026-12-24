package mcpserver

import (
	"reflect"
	"testing"

	"github.com/amasok/asagao/internal/wire"
)

// Issue #187 (design 3.1): update_task's append_separator.

func TestUpdateTaskAppendSeparatorDryRunAndConfirm(t *testing.T) {
	st := confirmFields(t) // PR is "A"
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	args := map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": "B"}, "append_separator": "newline", "dry_run": true}
	var w WriteOutput
	mustCall(t, cs, "update_task", args, &w)
	if w.DryRun == nil || len(w.DryRun.Changes) != 1 || w.Confirm == "" {
		t.Fatalf("dry run = %+v", w)
	}
	if c := w.DryRun.Changes[0]; c.After != "A\nB" || c.Separator != "newline" || c.Op != "append" {
		t.Fatalf("change = %+v", c)
	}
	// A space shows no separator.
	var sp WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": "B"},
		"append_separator": "space", "dry_run": true}, &sp)
	if c := sp.DryRun.Changes[0]; c.After != "A B" || c.Separator != "" || sp.Confirm == w.Confirm {
		t.Fatalf("space change = %+v, tokens %q %q", c, sp.Confirm, w.Confirm)
	}
	if n := opCount(t, st); n != 0 {
		t.Fatalf("%d queued by the dry runs", n)
	}
	delete(args, "dry_run")
	args["confirm"] = w.Confirm
	mustCall(t, cs, "update_task", args, &w)
	ops, _ := st.ListOps(t.Context())
	if len(ops) != 1 || ops[0].Payload["value"] != "A\nB" || !reflect.DeepEqual(ops[0].Payload["append_seps"], []any{"\n"}) {
		t.Fatalf("queued %+v", ops)
	}
}

func TestUpdateTaskAppendSeparatorRefusals(t *testing.T) {
	st := confirmFields(t)
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	for name, c := range map[string]struct {
		args map[string]any
		want string
	}{
		"alone":           {map[string]any{"gid": "t1", "append_separator": "newline"}, "append_separator"},
		"with a set only": {map[string]any{"gid": "t1", "custom_fields": map[string]any{"優先度": "高"}, "append_separator": "newline"}, "append_separator"},
		"with a name":     {map[string]any{"gid": "t1", "name": "x", "append_separator": "space"}, "append_separator"},
		"unknown":         {map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": "B"}, "append_separator": "tab"}, "append_separator"},
		"a newline char":  {map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": "B"}, "append_separator": "\n"}, "append_separator"},
		"empty":           {map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": "B"}, "append_separator": ""}, "append_separator"},
		"desk alone":      {map[string]any{"gid": "desk:1", "name": "x", "append_separator": "newline"}, "append_separator"},
		"gh alone":        {map[string]any{"gid": "gh:PVTI_x", "custom_fields": map[string]any{"S": "x"}, "append_separator": "newline"}, "append_separator"},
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
}

func TestUpdateTaskAppendNewlineToAsanasValue(t *testing.T) {
	a, _, srv := onlineFields(t)
	cs := connect(t, srv)
	a.set("o2", "A\nC") // the cache still has "A"
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": "B"}, "append_separator": "newline"}, &w)
	if !w.Sent {
		t.Fatalf("append = %+v", w)
	}
	if _, pr, _ := a.state(); pr != "A\nC\nB" {
		t.Fatalf("Asana has %q", pr)
	}
}

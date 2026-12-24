package mcpserver

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
	idgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #165: tester's extra cases for update_task dry_run / confirm / append_custom_fields.

// deskTextTask is a local-only task placed in p1 whose 優先度 (enum) and メモ (text) fields exist.
func deskTextTask(t *testing.T) (*store.Store, string) {
	t.Helper()
	ctx := context.Background()
	st := seedFields(t)
	on := true
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []model.CustomFieldSetting{
		{GID: "s1", CustomField: model.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "enum",
			EnumOptions: []model.EnumOption{{GID: "o1", Name: "高", Enabled: &on}}}},
		{GID: "s4", CustomField: model.CustomField{GID: "cf4", Name: "メモ", ResourceSubtype: "text"}},
	}); err != nil {
		t.Fatal(err)
	}
	srv := deskServer(t, st)
	cs := connectAsEn(t, srv, "agent")
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "棚を測る", "local_only": true, "project": "p1"}, &w)
	return st, w.TaskGID
}

func TestFieldExtraDeskDryRunConfirmAppend(t *testing.T) {
	st, g := deskTextTask(t)
	cs := connectAsEn(t, deskServer(t, st), "agent")
	mustCall(t, cs, "update_task", map[string]any{"gid": g, "custom_fields": map[string]any{"メモ": "初め"}}, nil)

	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": g, "dry_run": true,
		"append_custom_fields": map[string]any{"メモ": "PR#1"}, "custom_fields": map[string]any{"優先度": "高"}}, &w)
	if !w.LocalOnly || w.Sent || len(w.Confirm) != 20 || w.DryRun == nil || len(w.DryRun.Changes) != 2 {
		t.Fatalf("desk dry run = %+v", w)
	}
	for _, c := range w.DryRun.Changes {
		if c.Field == "メモ" && (c.Before != "初め" || c.After != "初め PR#1") {
			t.Fatalf("メモ = %+v", c)
		}
	}
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Fatalf("desk dry run queued %+v", ops)
	}
	// A local value changed after the dry run: the token no longer fits.
	mustCall(t, cs, "update_task", map[string]any{"gid": g, "custom_fields": map[string]any{"メモ": "変えた"}}, nil)
	wantError(t, cs, "update_task", map[string]any{"gid": g, "confirm": w.Confirm,
		"append_custom_fields": map[string]any{"メモ": "PR#1"}, "custom_fields": map[string]any{"優先度": "高"}}, "confirm does not match")
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": g, "offline": true}, &got)
	if f := fieldByName(t, got.Task, "メモ"); f.Display != "変えた" {
		t.Fatalf("a refused confirm wrote: %+v", f)
	}
	// Dry run again, confirm: written locally, never queued.
	mustCall(t, cs, "update_task", map[string]any{"gid": g, "dry_run": true, "append_custom_fields": map[string]any{"メモ": "PR#1"}}, &w)
	mustCall(t, cs, "update_task", map[string]any{"gid": g, "confirm": w.Confirm, "append_custom_fields": map[string]any{"メモ": "PR#1"}}, &w)
	if !w.LocalOnly || w.Sent {
		t.Fatalf("desk confirm = %+v", w)
	}
	mustCall(t, cs, "get_task", map[string]any{"gid": g, "offline": true}, &got)
	if f := fieldByName(t, got.Task, "メモ"); f.Display != "変えた PR#1" {
		t.Fatalf("メモ = %+v", f)
	}
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Fatalf("desk confirm queued %+v", ops)
	}
	// Appending the same text again is unchanged and has no token.
	mustCall(t, cs, "update_task", map[string]any{"gid": g, "dry_run": true, "append_custom_fields": map[string]any{"メモ": "PR#1"}}, &w)
	if w.Confirm != "" || !w.DryRun.Changes[0].Unchanged {
		t.Fatalf("again = %+v", w)
	}
	// Desk refusals mirror the Asana ones, nothing is written.
	for name, args := range map[string]map[string]any{
		"dry_run and confirm": {"gid": g, "dry_run": true, "confirm": "x", "append_custom_fields": map[string]any{"メモ": "a"}},
		"empty confirm":       {"gid": g, "confirm": "", "append_custom_fields": map[string]any{"メモ": "a"}},
		"with name":           {"gid": g, "dry_run": true, "name": "x", "append_custom_fields": map[string]any{"メモ": "a"}},
		"same field twice":    {"gid": g, "dry_run": true, "custom_fields": map[string]any{"メモ": "a"}, "append_custom_fields": map[string]any{"メモ": "b"}},
		"append to enum":      {"gid": g, "dry_run": true, "append_custom_fields": map[string]any{"優先度": "b"}},
	} {
		wantError(t, cs, "update_task", args)
		_ = name
	}
}

func TestFieldExtraDeskLocalProjectTask(t *testing.T) {
	st := seedFields(t)
	cs := connectAsEn(t, deskServer(t, st), "agent")
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "メモ", "local_only": true}, &w)
	for _, args := range []map[string]any{
		{"gid": w.TaskGID, "dry_run": true, "custom_fields": map[string]any{"優先度": "高"}},
		{"gid": w.TaskGID, "dry_run": true, "append_custom_fields": map[string]any{"メモ": "a"}},
		{"gid": w.TaskGID, "confirm": strings.Repeat("a", 20), "append_custom_fields": map[string]any{"メモ": "a"}},
	} {
		wantError(t, cs, "update_task", args, "local-only")
	}
}

// Hostile appends are refused through MCP, by every route, and nothing is written or queued.
func TestFieldExtraAppendHostileInput(t *testing.T) {
	st := confirmFields(t)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	before := take(t, st, "t1")
	bad := map[string]string{
		"1 KiB + 1":   strings.Repeat("a", 1025),
		"huge":        strings.Repeat("a", 1<<20),
		"spaces huge": strings.Repeat(" ", 1<<20) + "a",
		"NUL":         "a\x00b",
		"ESC":         "a\x1b[2Jb",
		"DEL":         "a\x7fb",
		"C1 CSI":      "a\u009bb",
		"C1 NEL":      "a\u0085b",
		"RLO":         "a\u202eb",
		"isolate":     "a\u2066b\u2069",
		"ZWSP":        "a\u200bb",
		"ZWJ":         "a\u200db",
		"BOM":         "\ufeffa",
		"word joiner": "a\u2060b",
		"soft hyphen": "a\u00adb",
		"tag char":    "a\U000e0041",
		"LS":          "a\u2028b",
		"PS":          "a\u2029b",
		"CR":          "a\rb",
		"tab":         "a\tb",
		"trailing LF": "a\n",
		"empty":       "",
		"spaces only": "  ",
		"nbsp only":   " ",
	}
	for name, s := range bad {
		for _, extra := range []map[string]any{{}, {"dry_run": true}, {"confirm": strings.Repeat("0", 20)}} {
			args := map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": s}}
			for k, v := range extra {
				args[k] = v
			}
			wantError(t, cs, "update_task", args)
		}
		_ = name
	}
	if n := opCount(t, st); n != 0 {
		t.Fatalf("%d queued", n)
	}
	if after := take(t, st, "t1"); !reflect.DeepEqual(before, after) {
		t.Fatal("the task changed")
	}
	// Exactly 1 KiB of multibyte is the limit in bytes.
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "dry_run": true, "append_custom_fields": map[string]any{"PR": strings.Repeat("a", 1022)}}, &w) // "A " + 1022 = 1024 characters
	if len(w.Confirm) != 20 {
		t.Fatalf("1024 characters = %+v", w)
	}
	wantError(t, cs, "update_task", map[string]any{"gid": "t1", "dry_run": true, "append_custom_fields": map[string]any{"PR": strings.Repeat("あ", 342)}}) // 1026 bytes
	// The result over 1024 characters is refused at the dry run.
	wantError(t, cs, "update_task", map[string]any{"gid": "t1", "dry_run": true, "append_custom_fields": map[string]any{"PR": strings.Repeat("a", 1024)},
		"custom_fields": map[string]any{"優先度": "高"}}, "")
}

func TestFieldExtraTokenLengthsAndShapes(t *testing.T) {
	st := confirmFields(t)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	set := map[string]any{"優先度": "高"}
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "dry_run": true, "custom_fields": set}, &w)
	tok := w.Confirm
	for name, c := range map[string]string{
		"1 char": tok[:1], "prefix": tok[:10], "upper": strings.ToUpper(tok),
		"doubled": tok + tok, "huge": strings.Repeat(tok, 100000), "non-hex": strings.Repeat("z", 20), "NUL": tok + "\x00",
	} {
		args := map[string]any{"gid": "t1", "custom_fields": set, "confirm": c}
		if name == "upper" && c == tok {
			continue // all digits
		}
		wantError(t, cs, "update_task", args)
	}
	if n := opCount(t, st); n != 0 {
		t.Fatalf("%d queued", n)
	}
	// Token of another task / another field set is refused.
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "dry_run": true, "custom_fields": map[string]any{"優先度": "低"}}, &w)
	wantError(t, cs, "update_task", map[string]any{"gid": "t1", "custom_fields": set, "confirm": w.Confirm}, "confirm does not match")
	// A token for a set is not good for the same text as an append.
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "dry_run": true, "custom_fields": map[string]any{"PR": "A x"}}, &w)
	wantError(t, cs, "update_task", map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": "x"}, "confirm": w.Confirm}, "confirm does not match")
}

// Offline confirm, then the next sync finds Asana's value changed: not sent, discarded,
// and Asana is untouched. With the value still at the base it goes, appended to Asana's own value.
func TestFieldExtraOfflineConfirmThenSyncBeforeChanged(t *testing.T) {
	a, st, online := onlineFields(t)
	off := connectEn(t, &Server{app: online.app})
	var w WriteOutput
	args := map[string]any{"gid": "t1", "custom_fields": map[string]any{"優先度": "高"}}
	mustCall(t, off, "update_task", map[string]any{"gid": "t1", "dry_run": true, "custom_fields": args["custom_fields"]}, &w)
	args["confirm"] = w.Confirm
	mustCall(t, off, "update_task", args, &w)
	if w.Sent || opCount(t, st) != 1 {
		t.Fatalf("offline confirm = %+v", w)
	}
	a.set("o3", "A") // changed in Asana meanwhile
	p, err := online.remote().Pusher(context.Background(), idgid.PlaceAsana)
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Push(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Discarded) != 1 || !res.Discarded[0].ConfirmedBeforeChanged() {
		t.Fatalf("result = %+v", res)
	}
	if p, _, puts := a.state(); p != "o3" || puts != 0 {
		t.Fatalf("Asana has %q after %d PUT", p, puts)
	}
	if n := opCount(t, st); n != 0 {
		t.Fatalf("%d left queued", n)
	}
}

// An unconfirmed append queued offline is made again from Asana's value at send time, even
// when Asana's value is still the base (the cache's copy is not byte-for-byte Asana's).
func TestFieldExtraOfflineAppendThenAsanaAddedText(t *testing.T) {
	a, st, online := onlineFields(t)
	off := connectEn(t, &Server{app: online.app})
	var w WriteOutput
	mustCall(t, off, "update_task", map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": "B"}}, &w)
	if w.Sent || opCount(t, st) != 1 {
		t.Fatalf("offline = %+v", w)
	}
	a.set("o2", "A\u200b C") // someone else added text, with a character the cache would have stripped
	p, err := online.remote().Pusher(context.Background(), idgid.PlaceAsana)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, pr, _ := a.state(); pr != "A\u200b C B" {
		t.Fatalf("Asana has %q", pr)
	}
}

// A confirmed append queued offline: still sent (appended to Asana's value) while Asana's
// value is the one dry run showed, dropped once someone changed it.
func TestFieldExtraOfflineConfirmedAppend(t *testing.T) {
	for _, changed := range []bool{false, true} {
		a, st, online := onlineFields(t)
		off := connectEn(t, &Server{app: online.app})
		args := map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": "B"}}
		var w WriteOutput
		mustCall(t, off, "update_task", map[string]any{"gid": "t1", "dry_run": true, "append_custom_fields": args["append_custom_fields"]}, &w)
		args["confirm"] = w.Confirm
		mustCall(t, off, "update_task", args, &w)
		if opCount(t, st) != 1 {
			t.Fatal("not queued")
		}
		if changed {
			a.set("o2", "A X")
		}
		p, err := online.remote().Pusher(context.Background(), idgid.PlaceAsana)
		if err != nil {
			t.Fatal(err)
		}
		res, err := p.Push(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		_, pr, puts := a.state()
		switch {
		case changed && (len(res.Discarded) != 1 || puts != 0 || pr != "A X"):
			t.Fatalf("changed: discarded %+v, %d PUT, Asana %q", res.Discarded, puts, pr)
		case !changed && (len(res.Discarded) != 0 || pr != "A B"):
			t.Fatalf("unchanged: discarded %+v, Asana %q", res.Discarded, pr)
		}
	}
}

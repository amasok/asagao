package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
)

// Issue #165: tester's extra cases for task field --append / --confirm / --dry-run.

func TestFieldExtraCLIDeskDryRunConfirmAppend(t *testing.T) {
	path := deskCLIEnv(t)
	ctx := context.Background()
	st, _ := openStore(t, ctx, path)
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []model.CustomFieldSetting{
		{CustomField: model.CustomField{GID: "cf4", Name: "メモ", ResourceSubtype: "text"}},
	}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	out, _ := mustRun(t, "--json", "task", "create", "棚を測る", "--local-only", "--project", "新居")
	g := decode[writeResult](t, out).TaskGID
	mustRun(t, "task", "field", g, "メモ", "初め")

	out, _ = mustRun(t, "task", "field", g, "メモ", "--append", "PR#1", "--dry-run")
	m := tokenRE.FindStringSubmatch(out)
	if m == nil || !strings.Contains(out, "前: 初め") || !strings.Contains(out, "後: 初め PR#1") {
		t.Fatalf("desk dry run:\n%s", out)
	}
	// Dry run wrote nothing.
	out, _ = mustRun(t, "task", "field", g, "メモ", "--append", "PR#1", "--dry-run")
	if !strings.Contains(out, "前: 初め") {
		t.Fatalf("dry run wrote:\n%s", out)
	}
	// A local value changed after the dry run: token refused.
	mustRun(t, "task", "field", g, "メモ", "変えた")
	if _, _, err := runCLISplit(t, "task", "field", g, "メモ", "--append", "PR#1", "--confirm", m[1]); err == nil ||
		!strings.Contains(err.Error(), "--dry-run からやり直してください") {
		t.Fatalf("stale token: %v", err)
	}
	out, _ = mustRun(t, "task", "field", g, "メモ", "--append", "PR#1", "--dry-run")
	m = tokenRE.FindStringSubmatch(out)
	out, _ = mustRun(t, "--json", "task", "field", g, "メモ", "--append", "PR#1", "--confirm", m[1])
	if r := decode[writeResult](t, out); !r.LocalOnly || r.Sent {
		t.Fatalf("desk confirm: %+v", r)
	}
	out, _ = mustRun(t, "task", "field", g, "メモ", "--append", "PR#1", "--dry-run")
	if !strings.Contains(out, "前: 変えた PR#1") || tokenRE.MatchString(out) || !strings.Contains(out, "後: 変えた PR#1（変わりません）") {
		t.Fatalf("after:\n%s", out)
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Fatalf("desk queued %+v", ops)
	}
	// A local-project (unplaced) local task.
	out, _ = mustRun(t, "--json", "task", "create", "メモだけ", "--local-only")
	lg := decode[writeResult](t, out).TaskGID
	for _, args := range [][]string{
		{"task", "field", lg, "メモ", "--append", "a", "--dry-run"},
		{"task", "field", lg, "メモ", "--append", "a"},
		{"task", "field", lg, "メモ", "x", "--confirm", strings.Repeat("a", 20)},
	} {
		if _, _, err := runCLISplit(t, args...); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
}

func TestFieldExtraCLIDryRunJSONShape(t *testing.T) {
	path := confirmCLIEnv(t)
	before := storeState(t, path)
	js, _, err := runCLISplit(t, "task", "field", "t1", "優先度", "高", "--dry-run", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(js), &raw); err != nil {
		t.Fatalf("%v: %s", err, js)
	}
	for _, k := range []string{"dry_run", "task_gid", "planned", "changes", "confirm"} {
		if _, ok := raw[k]; !ok {
			t.Errorf("--json lacks %q: %s", k, js)
		}
	}
	var ch []map[string]any
	_ = json.Unmarshal(raw["changes"], &ch)
	for _, k := range []string{"field", "field_gid", "type", "op", "before", "after"} {
		if _, ok := ch[0][k]; !ok {
			t.Errorf("change lacks %q: %s", k, raw["changes"])
		}
	}
	var tok string
	_ = json.Unmarshal(raw["confirm"], &tok)
	if len(tok) != 20 {
		t.Errorf("confirm %q", tok)
	}
	// Unchanged: changes is listed (unchanged: true) and there is no confirm.
	js, _, err = runCLISplit(t, "task", "field", "t1", "PR", "--append", "A", "--dry-run", "--json")
	if err != nil {
		t.Fatal(err)
	}
	raw = nil
	if err := json.Unmarshal([]byte(js), &raw); err != nil {
		t.Fatalf("%v: %s", err, js)
	}
	if _, ok := raw["confirm"]; ok {
		t.Errorf("unchanged has a confirm: %s", js)
	}
	if !strings.Contains(string(raw["changes"]), `"unchanged": true`) {
		t.Errorf("unchanged not marked: %s", js)
	}
	if after := storeState(t, path); after != before {
		t.Fatal("dry run changed the store")
	}
}

func TestFieldExtraCLIHostileAppend(t *testing.T) {
	path := confirmCLIEnv(t)
	before := storeState(t, path)
	for name, s := range map[string]string{
		"1 KiB + 1": strings.Repeat("a", 1025), "huge": strings.Repeat("a", 1<<20), "NUL": "a\x00b", "ESC": "a\x1b[2Jb", "DEL": "a\x7fb",
		"C1 CSI": "a\u009bb", "RLO": "a\u202eb", "isolate": "a\u2067b", "ZWSP": "a\u200bb", "BOM": "a\ufeffb", "LS": "a\u2028b",
		"PS": "a\u2029b", "tab": "a\tb", "CR": "a\rb", "invalid UTF-8": "a\xffb", "tag": "a\U000e0001", "empty": "", "nbsp": "\u00a0",
	} {
		for _, extra := range [][]string{nil, {"--dry-run"}, {"--confirm", strings.Repeat("0", 20)}} {
			args := append([]string{"task", "field", "t1", "PR", "--append", s}, extra...)
			if _, _, err := runCLISplit(t, args...); err == nil {
				t.Errorf("%s %v: accepted", name, extra)
			}
		}
	}
	if after := storeState(t, path); after != before {
		t.Fatal("the store changed")
	}
	// Token shapes.
	out, _, _ := runCLISplit(t, "task", "field", "t1", "優先度", "高", "--dry-run")
	tok := tokenRE.FindStringSubmatch(out)[1]
	for name, c := range map[string]string{"short": tok[:19], "long": tok + "0", "huge": strings.Repeat(tok, 50000), "NUL": tok + "\x00", "non-hex": strings.Repeat("z", 20)} {
		if _, _, err := runCLISplit(t, "task", "field", "t1", "優先度", "高", "--confirm", c); err == nil {
			t.Errorf("token %s accepted", name)
		}
	}
	if after := storeState(t, path); after != before {
		t.Fatal("the store changed")
	}
	// --append= with no argument at all is refused by cobra or as empty.
	if _, _, err := runCLISplit(t, "task", "field", "t1", "PR", "--append="); err == nil {
		t.Error("--append= accepted")
	}
	if _, _, err := runCLISplit(t, "task", "field", "t1", "PR", "--append", "x", "--add-option"); err == nil {
		t.Error("--append --add-option accepted")
	}
}

package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

// Issue #187 (design 3.1, 3.4): task field --append … --separator.

func TestTaskFieldAppendSeparatorNewline(t *testing.T) {
	path := confirmCLIEnv(t) // PR is "A"
	before := storeState(t, path)
	out, _, err := runCLISplit(t, "task", "field", "t1", "PR", "--append", "B", "--separator", "newline", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"PR (テキスト) に追記（改行で区切る）", "前: A", "後: A ⏎ B"} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run lacks %q:\n%s", want, out)
		}
	}
	js, _, err := runCLISplit(t, "task", "field", "t1", "PR", "--append", "B", "--separator", "newline", "--dry-run", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		Changes []fieldChangeJSON `json:"changes"`
	}
	if err := json.Unmarshal([]byte(js), &r); err != nil {
		t.Fatalf("%v: %s", err, js)
	}
	if len(r.Changes) != 1 || r.Changes[0].After != "A\nB" || r.Changes[0].Separator != "newline" {
		t.Fatalf("json = %s", js)
	}
	if after := storeState(t, path); after != before {
		t.Fatal("the dry run changed the store")
	}
	// A space: no separator in --json.
	js, _, err = runCLISplit(t, "task", "field", "t1", "PR", "--append", "B", "--separator", "space", "--dry-run", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(js, `"separator"`) || !strings.Contains(js, `"after": "A B"`) && !strings.Contains(js, `"after":"A B"`) {
		t.Fatalf("space json = %s", js)
	}
	out, _, err = runCLISplit(t, "task", "field", "t1", "PR", "--append", "B", "--separator", "newline")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "「PR」に追記しました: A ⏎ B") {
		t.Fatalf("out = %s", out)
	}
	ops := cliOps(t, path)
	if len(ops) != 1 || ops[0].Payload["value"] != "A\nB" {
		t.Fatalf("ops = %+v", ops)
	}
	// task show puts the value on one line.
	show, _, err := runCLISplit(t, "task", "show", "t1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(show, "A ⏎ B") {
		t.Fatalf("task show:\n%s", show)
	}
}

func TestTaskFieldSeparatorRefusals(t *testing.T) {
	path := confirmCLIEnv(t)
	before := storeState(t, path)
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"without append": {[]string{"PR", "x", "--separator", "newline"}, "--separator は --append と一緒に"},
		"with clear":     {[]string{"PR", "--clear", "--separator", "newline"}, "--separator は --append と一緒に"},
		"unknown":        {[]string{"PR", "--append", "B", "--separator", "tab"}, "--separator:"},
		"empty":          {[]string{"PR", "--append", "B", "--separator", ""}, "--separator が空です"},
		"a newline char": {[]string{"PR", "--append", "B", "--separator", "\n"}, "--separator:"},
	} {
		_, _, err := runCLISplit(t, append([]string{"task", "field", "t1"}, c.args...)...)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
		if after := storeState(t, path); after != before {
			t.Fatalf("%s: the store changed", name)
		}
	}
}

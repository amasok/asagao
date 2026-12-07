package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

// Issue #191: comment add/edit/delete's --dry-run and --confirm.

func TestCommentAddDryRunAndConfirm(t *testing.T) {
	path := fieldsCLIEnv(t)
	before := storeState(t, path)
	text := "直しました: [PR #2](https://github.com/o/r/pull/2) [x](javascript:alert(1))"
	out, _, err := runCLISplit(t, "comment", "add", "t1", text, "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"コメントを足すタスク: ", "送る本文:", "リンク:", "PR #2 → https://github.com/o/r/pull/2",
		"javascript:alert(1)（http・https・mailto 以外の行き先です）", "タスクのフォロワーとメンションした人に通知されます", "--confirm "} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run lacks %q:\n%s", want, out)
		}
	}
	m := tokenRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no token:\n%s", out)
	}
	if storeState(t, path) != before {
		t.Fatal("the dry run changed the store")
	}
	js, _, err := runCLISplit(t, "comment", "add", "t1", text, "--dry-run", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		CommentDryRun struct {
			Op    string `json:"op"`
			Links []struct {
				Href         string `json:"href"`
				UnsafeScheme bool   `json:"unsafe_scheme"`
			} `json:"links"`
		} `json:"comment_dry_run"`
		Confirm string `json:"confirm"`
	}
	if err := json.Unmarshal([]byte(js), &r); err != nil {
		t.Fatalf("%v: %s", err, js)
	}
	if r.Confirm != m[1] || r.CommentDryRun.Op != "add" || len(r.CommentDryRun.Links) != 2 || !r.CommentDryRun.Links[1].UnsafeScheme {
		t.Fatalf("json %+v", r)
	}
	if _, _, err := runCLISplit(t, "comment", "add", "t1", text, "--dry-run", "--confirm", m[1]); err == nil {
		t.Error("--confirm with --dry-run went through")
	}
	if _, _, err := runCLISplit(t, "comment", "add", "t1", text, "--confirm", ""); err == nil {
		t.Error("an empty --confirm went through")
	}
	if _, _, err := runCLISplit(t, "comment", "add", "t1", "違う", "--confirm", m[1]); err == nil {
		t.Error("another text went through")
	}
	if storeState(t, path) != before {
		t.Fatal("a refusal changed the store")
	}
	if _, _, err := runCLISplit(t, "comment", "add", "t1", text, "--confirm", m[1]); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCLISplit(t, "comment", "add", "t1", text, "--confirm", m[1]); err == nil {
		t.Error("the same token added a second comment")
	}
}

package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/settings"
)

// rename_view changes the name only (the number and what the view sets stay), at once also
// when writes wait for approval, and records one line (Issue #334).
func TestRenameView(t *testing.T) {
	s, _ := viewsServer(t)
	logPath := filepath.Join(t.TempDir(), "audit.jsonl")
	cs := connectAs(t, s, "claude-code")
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "担当者別", "mode": "board", "group_by": "assignee"}, nil)
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "b"}, nil)
	s.Audit = audit.New("mcp", func() (settings.AuditConfig, error) { return settings.AuditConfig{File: logPath}, nil })
	s.RequireApproval = true

	var out RenameViewOutput
	mustCall(t, cs, "rename_view", map[string]any{"project": "新居", "name": "担当者別", "new_name": "担当別"}, &out)
	if out.View.Name != "担当別" || out.View.Project != "1001" || out.View.Mode != "board" {
		t.Fatalf("renamed %+v", out)
	}
	var list ListViewsOutput
	mustCall(t, cs, "list_views", map[string]any{"project": "新居"}, &list)
	if len(list.Views) != 2 || list.Views[0].Name != "担当別" || list.Views[0].Number != 1 || list.Views[0].Mode != "board" || list.Views[0].GroupBy != "assignee" {
		t.Fatalf("list %+v", list)
	}
	ls := auditLines(t, logPath)
	if len(ls) != 1 {
		t.Fatalf("lines %v", ls)
	}
	target, _ := ls[0]["target"].(map[string]any)
	changes, _ := json.Marshal(ls[0]["changes"])
	if ls[0]["tool"] != "rename_view" || ls[0]["by"] != "mcp:claude-code" || ls[0]["place"] != "local" || ls[0]["event"] != "result" ||
		target["kind"] != "view" || target["gid"] != "1001" || target["name"] != "担当別" || !strings.Contains(string(changes), "担当者別") {
		t.Fatalf("line %v", ls[0])
	}
}

// A refused rename leaves the file as it is, and its error shows no control characters.
func TestRenameViewRefusals(t *testing.T) {
	s, path := viewsServer(t)
	cs := connectEn(t, s)
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "a"}, nil)
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "b"}, nil)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"project": "新居", "name": "a", "new_name": "b"}, "a view with this name exists"},
		{map[string]any{"project": "新居", "name": "x", "new_name": "y"}, "no such view"},
		{map[string]any{"project": "新居", "name": "a", "new_name": strings.Repeat("あ", 41)}, "at most 40"},
		{map[string]any{"project": "新居", "name": "a", "new_name": "x\ny"}, "control"},
		{map[string]any{"project": "新居", "name": "a", "new_name": "x\x1b[2Jy"}, "control"},
		{map[string]any{"project": "新居", "name": "a", "new_name": "x\u200by"}, "invisible"},
		{map[string]any{"project": "新居", "name": "a", "new_name": ""}, "empty"},
		{map[string]any{"project": "新居", "name": "", "new_name": "y"}, "name is required"},
		{map[string]any{"project": "", "name": "a", "new_name": "y"}, "project is required"},
		{map[string]any{"project": "desk:home", "name": "a", "new_name": "y"}, "desk:"},
	} {
		if msg := wantError(t, cs, "rename_view", tc.args, tc.want); strings.ContainsAny(msg, "\x1b") {
			t.Errorf("%v: control characters in the error %q", tc.args, msg)
		}
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatalf("the file changed:\n%s", after)
	}
}

// A local project's view is renamed too; a GitHub Project has none.
func TestRenameViewPlaces(t *testing.T) {
	s, path := viewsServer(t)
	cs := connectEn(t, s)
	const gone = "desk:8f3a1c0e5b7d2a94" // (deleted: its views stay)
	if err := os.WriteFile(path, []byte("[[view]]\nproject = \""+gone+"\"\nname = \"v\"\nmode = \"board\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out RenameViewOutput
	mustCall(t, cs, "rename_view", map[string]any{"project": gone, "name": "v", "new_name": "w"}, &out)
	if out.View.Project != gone || out.View.Name != "w" || out.View.Mode != "board" {
		t.Fatalf("renamed %+v", out)
	}

	gh, _ := projectsServer(t, &ghProvider{})
	ghPath := filepath.Join(t.TempDir(), "views.toml")
	gh.Views = config.ViewFile{Path: ghPath}
	// (the error inside "project: …" is in the process's language, not the server's)
	wantError(t, connectEn(t, gh), "rename_view", map[string]any{"project": "amasok/1", "name": "v", "new_name": "w"}, app.ErrViewOnGitHub.Error())
	if _, err := os.Stat(ghPath); !os.IsNotExist(err) {
		t.Fatalf("the file exists: %v", err)
	}
}

// rename_view is not in the default list; the local-only hook never allows it.
func TestRenameViewNotDefaultNorHooked(t *testing.T) {
	s, _ := viewsServer(t)
	s.Tools = toolSet(t, "core")
	res, err := connectEn(t, s).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		if tool.Name == "rename_view" {
			t.Error("listed by default")
		}
	}
	if AllowLocalOnlyCall("", ToolPrefix{}, "mcp__asana__rename_view", map[string]any{"project": "desk:8f3a1c0e5b7d2a94", "name": "v", "new_name": "w"}) {
		t.Error("the hook allows it")
	}
}

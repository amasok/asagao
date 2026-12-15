package mcpserver

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
)

// The hook allows a new view, but asks for an overwrite and a delete (Issue #255): they
// change what the user's tabs show.
func TestHookViewRules(t *testing.T) {
	for _, tc := range []struct {
		name string
		tool string
		in   map[string]any
		want bool
	}{
		{"a new view", "save_view", map[string]any{"project": "1", "name": "v"}, true},
		{"overwrite false", "save_view", map[string]any{"project": "1", "name": "v", "overwrite": false}, true},
		{"overwrite", "save_view", map[string]any{"project": "1", "name": "v", "overwrite": true}, false},
		{"overwrite as a string", "save_view", map[string]any{"project": "1", "name": "v", "overwrite": "true"}, false},
		{"overwrite null", "save_view", map[string]any{"project": "1", "name": "v", "overwrite": nil}, false},
		{"Overwrite in another case", "save_view", map[string]any{"project": "1", "name": "v", "Overwrite": true}, false},
		{"OVERWRITE false in another case", "save_view", map[string]any{"project": "1", "name": "v", "OVERWRITE": false}, false},
		{"delete_view", "delete_view", map[string]any{"project": "1", "name": "v"}, false},
		{"delete_view, desk-like", "delete_view", map[string]any{"project": "desk:1", "name": "v"}, false},
	} {
		if got := AllowLocalOnlyCall("", ToolPrefix{}, "mcp__asana__"+tc.tool, tc.in); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func readKept(t *testing.T, dir string) []app.ViewKeptRecord {
	t.Helper()
	f, err := os.Open(filepath.Join(dir, app.ViewsKeptFile))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []app.ViewKeptRecord
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r app.ViewKeptRecord
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// save_view with overwrite and delete_view keep the view they replace or delete in
// BackupDir first, as the client (Issue #255); a new view keeps nothing.
func TestViewToolsKeepBeforeOverwriteAndDelete(t *testing.T) {
	s, _ := viewsServer(t)
	cs := connectAs(t, s, "claude-code")
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "v", "mode": "board"}, nil)
	if k := readKept(t, s.BackupDir); len(k) != 0 {
		t.Fatalf("a new view kept %+v", k)
	}
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "v", "status": "all", "overwrite": true}, nil)
	mustCall(t, cs, "delete_view", map[string]any{"project": "1001", "name": "v"}, nil)
	k := readKept(t, s.BackupDir)
	if len(k) != 2 {
		t.Fatalf("kept %+v", k)
	}
	if k[0].Kind != app.ViewKeptOverwritten || k[0].View.Mode != "board" || k[0].View.Status != "" || k[0].By != "mcp:claude-code" || k[0].At == "" {
		t.Errorf("overwritten: %+v", k[0])
	}
	if k[1].Kind != app.ViewKeptDeleted || k[1].View.Status != "all" || k[1].View.Project != "1001" || k[1].View.Name != "v" {
		t.Errorf("deleted: %+v", k[1])
	}
}

// When the view cannot be kept, it is neither overwritten nor deleted.
func TestViewToolsNotKeptNotChanged(t *testing.T) {
	s, path := viewsServer(t)
	cs := connectEn(t, s)
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "v", "mode": "board"}, nil)
	// a file where the backups' folder should be: nothing can be kept there
	if err := os.WriteFile(s.BackupDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if res := call(t, cs, "save_view", map[string]any{"project": "新居", "name": "v", "status": "all", "overwrite": true}, nil); !res.IsError {
		t.Fatal("overwritten without a backup")
	}
	if res := call(t, cs, "delete_view", map[string]any{"project": "1001", "name": "v"}, nil); !res.IsError {
		t.Fatal("deleted without a backup")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) || !strings.Contains(string(after), "board") {
		t.Fatalf("views.toml changed: %v\n%s", err, after)
	}
}

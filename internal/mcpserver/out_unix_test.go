//go:build unix

package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/wire"
)

func outServer(t *testing.T) (*Server, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	d, err := privfile.OpenDir(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &Server{app: wire.AgentUseCases(seedTree(t)), OutDir: d}, d.Path()
}

func TestListTasksOut(t *testing.T) {
	s, dir := outServer(t)
	cs := connect(t, s)
	var out TasksOutput
	res := call(t, cs, "list_tasks", map[string]any{"project": "新居", "type": "milestone", "include_subtasks": true, "out": "ms.json"}, &out)
	if res.IsError {
		t.Fatal(toolError(res))
	}
	want := filepath.Join(dir, "ms.json")
	if out.Path != want || out.Count != 5 || out.Tasks != nil {
		t.Errorf("reply = %+v", out)
	}
	// the conversation gets no task
	b, _ := json.Marshal(res.StructuredContent)
	if strings.Contains(string(b), "M1") {
		t.Errorf("the reply has the tasks: %s", b)
	}
	var file TasksOutput
	raw, _ := os.ReadFile(want)
	if err := json.Unmarshal(raw, &file); err != nil || file.Count != 5 || len(file.Tasks) != 5 || file.Tasks[0].Name != "M1" {
		t.Errorf("file: %v %s", err, raw)
	}
	if fi, _ := os.Stat(want); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}

	// get_task: the task in the file, its path in the reply (offline: no Asana here)
	var got GetTaskOutput
	res = call(t, cs, "get_task", map[string]any{"gid": "m1", "offline": true, "out": "m1.json"}, &got)
	if res.IsError || got.Path != filepath.Join(dir, "m1.json") || got.Count != 1 || got.Task != nil {
		t.Fatalf("get_task out: %s %+v", toolError(res), got)
	}
	raw, _ = os.ReadFile(got.Path)
	if !strings.Contains(string(raw), `"M1"`) {
		t.Errorf("get_task file: %s", raw)
	}
}

func TestOutRefused(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seedTree(t))})
	if msg := toolError(call(t, cs, "list_tasks", map[string]any{"out": "a.json"}, nil)); !strings.Contains(msg, "--out-dir") {
		t.Errorf("without --out-dir: %q", msg)
	}
	if msg := toolError(call(t, cs, "get_task", map[string]any{"gid": "t1", "offline": true, "out": "a.json"}, nil)); !strings.Contains(msg, "--out-dir") {
		t.Errorf("get_task without --out-dir: %q", msg)
	}

	s, dir := outServer(t)
	cs = connect(t, s)
	_ = os.WriteFile(filepath.Join(dir, "settings.json"), []byte("mine"), 0o644)
	_ = os.Chmod(filepath.Join(dir, "settings.json"), 0o644)
	for _, n := range []string{"../a.json", "/tmp/a.json", "sub/a.json", ".mcp.json", "a.txt", "settings.json", "a\x1b]0;x\x07.json"} {
		msg := toolError(call(t, cs, "list_tasks", map[string]any{"out": n}, nil))
		if msg == "" {
			t.Errorf("%q: accepted", n)
		}
		if strings.Contains(msg, "\x1b") {
			t.Errorf("%q: the name is echoed: %q", n, msg)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "settings.json")); string(b) != "mine" {
		t.Errorf("settings.json became %q", b)
	}
	if _, err := os.Lstat(filepath.Join(filepath.Dir(dir), "a.json")); err == nil {
		t.Error("written outside the folder")
	}
}

// With --out-dir, list_tasks and get_task write files: not read-only to the client.
func TestOutToolsNotReadOnly(t *testing.T) {
	ctx := context.Background()
	s, _ := outServer(t)
	res, err := connect(t, s).ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		switch tool.Name {
		case "list_tasks", "get_task":
			if tool.Annotations != nil && tool.Annotations.ReadOnlyHint {
				t.Errorf("%s is read-only with --out-dir", tool.Name)
			}
			if !strings.Contains(tool.Description, "out writes") {
				t.Errorf("%s: no word on out", tool.Name)
			}
		case "search_tasks":
			if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
				t.Errorf("search_tasks lost read-only")
			}
		}
	}
}

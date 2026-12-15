package cli

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/config"
)

// keptViews reads backups/views-kept.jsonl (Issue #255).
func keptViews(t *testing.T) []usecase.ViewKeptRecord {
	t.Helper()
	f, err := os.Open(filepath.Join(backupDir(), usecase.ViewsKeptFile))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []usecase.ViewKeptRecord
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r usecase.ViewKeptRecord
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// views save and views rm are recorded as MCP's save_view and delete_view are (place
// local, target kind view), and what they overwrite or delete is kept in the backups
// first (Issue #255).
func TestViewsSaveRmAuditedAndKept(t *testing.T) {
	viewsCLIEnv(t)
	t.Setenv("ASAGAO_ACTOR", "cli")
	t.Setenv("CLAUDECODE", "")
	logPath := filepath.Join(t.TempDir(), "audit.log")
	if err := os.MkdirAll(filepath.Dir(config.FilePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.FilePath(), []byte("[audit]\nfile = "+jsonString(logPath)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		if _, stderr, err := runAuditCLI(t, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, stderr)
		}
	}
	run("views", "save", "v", "--project", "新居", "--mode", "board")
	if k := keptViews(t); len(k) != 0 {
		t.Fatalf("a new view kept something: %+v", k)
	}
	run("views", "save", "v", "--project", "新居", "--status", "all", "--force")
	run("views", "rm", "v", "--project", "新居")

	ls := cliAuditLines(t, logPath)
	if len(ls) != 3 {
		t.Fatalf("lines = %v", ls)
	}
	for i, tool := range []string{"views save", "views save", "views rm"} {
		l := ls[i]
		tg, _ := l["target"].(map[string]any)
		if l["event"] != "result" || l["place"] != "local" || l["by"] != "cli" || l["tool"] != tool ||
			tg["kind"] != "view" || tg["gid"] != "1001" || tg["name"] != "v" {
			t.Fatalf("line %d = %v", i, l)
		}
	}

	k := keptViews(t)
	if len(k) != 2 {
		t.Fatalf("kept = %+v", k)
	}
	if k[0].Kind != usecase.ViewKeptOverwritten || k[0].View.Mode != "board" || k[0].View.Status != "" || k[0].By != "cli" {
		t.Errorf("the overwritten view = %+v", k[0])
	}
	if k[1].Kind != usecase.ViewKeptDeleted || k[1].View.Status != "all" || k[1].View.Project != "1001" || k[1].View.Name != "v" {
		t.Errorf("the deleted view = %+v", k[1])
	}
	if fi, err := os.Stat(filepath.Join(backupDir(), usecase.ViewsKeptFile)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the backup's mode: %v %v", fi, err)
	}
}

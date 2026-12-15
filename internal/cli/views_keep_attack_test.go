package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/config"
)

// When the view cannot be kept, views save --force and views rm change nothing, and write
// no record (Issue #255).
func TestViewsKeepFailureLeavesFileAttack(t *testing.T) {
	viewsCLIEnv(t)
	t.Setenv("ASAGAO_ACTOR", "cli")
	logPath := filepath.Join(t.TempDir(), "audit.log")
	if err := os.MkdirAll(filepath.Dir(config.FilePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.FilePath(), []byte("[audit]\nfile = "+jsonString(logPath)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, stderr, err := runAuditCLI(t, "views", "save", "v", "--project", "新居", "--mode", "board"); err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	// a file where the backups' folder should be
	if err := os.WriteFile(backupDir(), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(config.ViewsFilePath())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := runAuditCLI(t, "views", "save", "v", "--project", "新居", "--status", "all", "--force"); err == nil {
		t.Error("overwritten without a backup")
	}
	if _, _, err := runAuditCLI(t, "views", "rm", "v", "--project", "新居"); err == nil {
		t.Error("deleted without a backup")
	}
	after, err := os.ReadFile(config.ViewsFilePath())
	if err != nil || string(after) != string(before) {
		t.Fatalf("views.toml changed: %v\n%s\n--\n%s", err, before, after)
	}
	if ls := cliAuditLines(t, logPath); len(ls) != 1 {
		t.Errorf("audit lines = %v", ls)
	}
	// without --force the refusal keeps nothing either
	if _, _, err := runAuditCLI(t, "views", "save", "v", "--project", "新居"); err == nil {
		t.Error("saved over without --force")
	}
}

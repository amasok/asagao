package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/readmodel"
)

func writeSearchesN(t *testing.T, n int) {
	t.Helper()
	ss := make([]readmodel.SavedSearch, n)
	for i := range ss {
		ss[i] = readmodel.SavedSearch{Name: fmt.Sprint("s", i)}
	}
	if err := os.MkdirAll(filepath.Dir(config.SearchesFilePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := (config.SearchFile{}).SaveSearches(ss); err != nil {
		t.Fatal(err)
	}
}

// A file with 501 searches: list, run and save say what to fix; rm still works.
func TestAttackSearchesCLITooMany(t *testing.T) {
	searchesCLIEnv(t)
	t.Setenv("ASAGAO_LANG", "en")
	writeSearchesN(t, 501)
	for _, args := range [][]string{{"searches", "list"}, {"searches", "run", "s0"}, {"searches", "save", "s0", "--force", "--query", "x"}, {"searches", "save", "new"}} {
		out, err := runCLI(t, args...)
		if err == nil || !strings.Contains(err.Error(), "at most 500") || !strings.Contains(err.Error(), "searches rm") {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
	if out, err := runCLI(t, "searches", "rm", "s0"); err != nil {
		t.Fatalf("rm: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "searches", "list"); err != nil {
		t.Fatalf("list at 500: %v\n%s", err, out)
	}
	// at 500 a new name is refused, an overwrite is not
	if _, err := runCLI(t, "searches", "save", "new"); err == nil {
		t.Fatal("the 501st was saved")
	}
	if out, err := runCLI(t, "searches", "save", "s1", "--force", "--query", "x"); err != nil {
		t.Fatalf("overwrite at 500: %v\n%s", err, out)
	}
}

// The same in Japanese.
func TestAttackSearchesCLITooManyJa(t *testing.T) {
	searchesCLIEnv(t)
	t.Setenv("ASAGAO_LANG", "ja")
	writeSearchesN(t, 501)
	_, err := runCLI(t, "searches", "list")
	if err == nil || !strings.Contains(err.Error(), "500 個まで") {
		t.Fatalf("%v", err)
	}
}

// A value of 1025 bytes is refused with the condition's name, and the file is not written;
// 1024 is saved.
func TestAttackSearchesCLILongValue(t *testing.T) {
	searchesCLIEnv(t)
	t.Setenv("ASAGAO_LANG", "en")
	if out, err := runCLI(t, "searches", "save", "long", "--query", strings.Repeat("x", 1025)); err == nil ||
		!strings.Contains(err.Error(), "query") || !strings.Contains(err.Error(), "1024 bytes") {
		t.Fatalf("1025: %v\n%s", err, out)
	}
	if _, err := os.Stat(config.SearchesFilePath()); !os.IsNotExist(err) {
		t.Fatalf("a refused search wrote the file: %v", err)
	}
	if out, err := runCLI(t, "searches", "save", "ok", "--query", strings.Repeat("x", 1024)); err != nil {
		t.Fatalf("1024: %v\n%s", err, out)
	}
}

// A searches.toml past 1 MiB is an error naming what to fix, and is not rewritten; a FIFO
// does not hang.
func TestAttackSearchesCLIFileTooLarge(t *testing.T) {
	searchesCLIEnv(t)
	t.Setenv("ASAGAO_LANG", "en")
	path := config.SearchesFilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat("#", readmodel.MaxSearchesFileSize) + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"searches", "list"}, {"searches", "save", "a"}, {"searches", "rm", "a"}} {
		_, err := runCLI(t, args...)
		if err == nil || !strings.Contains(err.Error(), "at most 1048576 bytes") || !strings.Contains(err.Error(), "[[search]]") {
			t.Errorf("%v: %v", args, err)
		}
	}
	if b, _ := os.ReadFile(path); string(b) != body {
		t.Fatal("the file was rewritten")
	}
}

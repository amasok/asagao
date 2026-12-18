package repoctx

import (
	"os"
	"path/filepath"
	"testing"
)

// RepoRoot (Issue #297): the nearest .git up, a worktree's .git file counts, none is not ok.
func TestAttackRepoRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := filepath.Join(home, "r")
	deep := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if root, ok := RepoRoot(deep); !ok || root != repo {
		t.Errorf("deep: %q %v", root, ok)
	}
	// a nested worktree: .git is a file, and it is the nearest
	wt := filepath.Join(repo, "a")
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if root, ok := RepoRoot(deep); !ok || root != wt {
		t.Errorf("worktree: %q %v", root, ok)
	}
	// no .git below home: none (and a .git in home itself is not taken)
	plain := filepath.Join(home, "plain", "x")
	if err := os.MkdirAll(plain, 0o700); err != nil {
		t.Fatal(err)
	}
	if root, ok := RepoRoot(plain); ok {
		t.Errorf("above home taken: %q", root)
	}
}

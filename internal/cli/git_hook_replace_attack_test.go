package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"
	"testing"
)

// Many replaces of one hook at once: every call succeeds, the hook ends as one of the
// contents, a regular 0755 file, and no temporary file is left (#149).
func TestGitAttackReplaceHookConcurrent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hooks", "post-commit")
	if err := writeHook(path, "#!/bin/sh\nold\n", false); err != nil {
		t.Fatal(err)
	}
	var wg gosync.WaitGroup
	errs := make(chan error, 16)
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- writeHook(path, fmt.Sprintf("#!/bin/sh\nnew%d\n", i), true)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("replace: %v", err)
		}
	}
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o755 {
		t.Fatalf("the hook: %v %v", fi, err)
	}
	b, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(b), "#!/bin/sh\nnew") || !strings.HasSuffix(string(b), "\n") || strings.Count(string(b), "\n") != 2 {
		t.Errorf("torn content: %q", b)
	}
	ents, _ := os.ReadDir(filepath.Dir(path))
	if len(ents) != 1 {
		t.Errorf("files left: %v", ents)
	}
}

// A hook that is itself a link is replaced by a regular file; the link's target is kept.
func TestGitAttackReplaceHookOverLink(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(dir, "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "post-commit")
	if err := os.Symlink(victim, path); err != nil {
		t.Fatal(err)
	}
	if err := writeHook(path, "#!/bin/sh\nnew\n", true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep" {
		t.Errorf("target written: %q", b)
	}
	if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o755 {
		t.Errorf("the hook: %v %v", fi, err)
	}
}

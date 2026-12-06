//go:build unix

package privfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

var (
	tExName   = i18n.New("交換のフォルダ", "the exchange folder")
	tExAdvice = i18n.New("専用のフォルダを作ってください", "make a folder only for it")
	exCalled  = Called{Name: tExName, Advice: tExAdvice}
)

func exchange(t *testing.T) (*Dir, string) {
	t.Helper()
	p := outDir(t)
	d, err := OpenDirAs(p, nil, exCalled)
	if err != nil {
		t.Fatal(err)
	}
	return d, p
}

func TestOpenDirAsUsesCalledInErrors(t *testing.T) {
	_, err := OpenDirAs(filepath.Join(t.TempDir(), "none"), nil, exCalled)
	if err == nil || !strings.Contains(err.Error(), "交換のフォルダ") {
		t.Errorf("%v", err)
	}
	gw := outDir(t)
	_ = os.Chmod(gw, 0o770)
	if _, err := OpenDirAs(gw, nil, exCalled); err == nil || !strings.Contains(err.Error(), "交換のフォルダ") {
		t.Errorf("%v", err)
	}
}

func TestCreateMode0600AndNoOverwrite(t *testing.T) {
	d, p := exchange(t)
	if err := d.Create("a.md", []byte("one")); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(filepath.Join(p, "a.md"))
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	if err := d.Create("a.md", []byte("two")); !errors.Is(err, fs.ErrExist) {
		t.Errorf("err %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(p, "a.md")); string(b) != "one" {
		t.Errorf("overwritten: %q", b)
	}
	// a symlink in the name is not written through
	outside := filepath.Join(t.TempDir(), "victim")
	_ = os.Symlink(outside, filepath.Join(p, "l.md"))
	if err := d.Create("l.md", []byte("x")); err == nil {
		t.Error("created over a symlink")
	}
	if _, err := os.Stat(outside); err == nil {
		t.Error("wrote through the symlink")
	}
	// no temporary file is left
	ents, _ := os.ReadDir(p)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), TempPrefix) {
			t.Errorf("temp left: %s", e.Name())
		}
	}
}

func TestCreateRefusesTraversalNames(t *testing.T) {
	d, p := exchange(t)
	for _, n := range []string{"../escape.md", "sub/../../escape.md", "/abs/escape.md"} {
		_ = d.Create(n, []byte("x"))
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(p), "escape.md")); err == nil {
		t.Error("escaped the folder")
	}
}

func TestErrMovedWhenFolderReplaced(t *testing.T) {
	d, p := exchange(t)
	moved := p + "-moved"
	if err := os.Rename(p, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(p, "ask-x.answer.md"), []byte("fake"), 0o600)
	if err := d.Create("q.md", []byte("x")); !errors.Is(err, ErrMoved) {
		t.Errorf("Create %v", err)
	}
	if _, err := os.Stat(filepath.Join(p, "q.md")); err == nil {
		t.Error("written into the new folder")
	}
	if _, _, err := d.ReadFile("ask-x.answer.md", 100); !errors.Is(err, ErrMoved) {
		t.Errorf("ReadFile %v", err)
	}
	if _, err := d.Lstat("ask-x.answer.md"); !errors.Is(err, ErrMoved) {
		t.Errorf("Lstat %v", err)
	}
	if err := d.Remove("ask-x.answer.md"); !errors.Is(err, ErrMoved) {
		t.Errorf("Remove %v", err)
	}
	if _, err := d.Sweep(func(string) bool { return true }, time.Now().Add(time.Hour)); !errors.Is(err, ErrMoved) {
		t.Errorf("Sweep %v", err)
	}
	if _, err := os.Stat(filepath.Join(p, "ask-x.answer.md")); err != nil {
		t.Error("removed from the new folder")
	}
}

func TestReadFileRefusesLinksFifoDir(t *testing.T) {
	d, p := exchange(t)
	outside := filepath.Join(t.TempDir(), "secret")
	_ = os.WriteFile(outside, []byte("SECRET"), 0o600)
	_ = os.Symlink(outside, filepath.Join(p, "out.md"))
	_ = os.WriteFile(filepath.Join(p, "real.md"), []byte("inside"), 0o600)
	_ = os.Symlink("real.md", filepath.Join(p, "in.md"))
	_ = os.Symlink("../"+filepath.Base(p)+"/real.md", filepath.Join(p, "in2.md"))
	_ = syscall.Mkfifo(filepath.Join(p, "fifo.md"), 0o600)
	_ = os.Mkdir(filepath.Join(p, "dir.md"), 0o700)
	for _, n := range []string{"out.md", "in.md", "in2.md", "fifo.md", "dir.md"} {
		done := make(chan error, 1)
		go func() {
			b, _, err := d.ReadFile(n, 100)
			if len(b) > 0 {
				err = errors.New("read: " + string(b))
			}
			done <- err
		}()
		select {
		case err := <-done:
			if !errors.Is(err, ErrNotRegular) {
				t.Errorf("%s: %v", n, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: blocked", n)
		}
	}
	if b, fi, err := d.ReadFile("real.md", 100); err != nil || string(b) != "inside" || fi.Size() != 6 {
		t.Errorf("real: %q %v", b, err)
	}
	if _, _, err := d.ReadFile("none.md", 10); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
}

func TestReadFileMaxPlusOne(t *testing.T) {
	d, p := exchange(t)
	_ = os.WriteFile(filepath.Join(p, "b.md"), []byte(strings.Repeat("a", 50)), 0o600)
	b, _, err := d.ReadFile("b.md", 10)
	if err != nil || len(b) != 11 {
		t.Errorf("%d %v", len(b), err)
	}
	b, _, _ = d.ReadFile("b.md", 50)
	if len(b) != 50 {
		t.Errorf("exact: %d", len(b))
	}
}

// The name is flipped between a regular file, a FIFO and a symlink while it is read: the
// read never stops and never returns what a link points at.
func TestReadFileSwapRace(t *testing.T) {
	d, p := exchange(t)
	outside := filepath.Join(t.TempDir(), "secret")
	_ = os.WriteFile(outside, []byte("SECRET-SECRET"), 0o600)
	name := filepath.Join(p, "a.md")
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			_ = os.Remove(name)
			switch i % 3 {
			case 0:
				_ = os.WriteFile(name, []byte("hello!"), 0o600)
			case 1:
				_ = syscall.Mkfifo(name, 0o600)
			case 2:
				_ = os.Symlink(outside, name)
			}
		}
	}()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 3000 {
			b, _, err := d.ReadFile("a.md", 100)
			if err == nil && string(b) != "hello!" && len(b) != 0 {
				t.Errorf("read %q", b)
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Error("ReadFile blocked")
	}
	close(stop)
	wg.Wait()
}

func TestRemoveSymlinkNotTarget(t *testing.T) {
	d, p := exchange(t)
	outside := filepath.Join(t.TempDir(), "keep")
	_ = os.WriteFile(outside, []byte("k"), 0o600)
	_ = os.Symlink(outside, filepath.Join(p, "l.md"))
	if err := d.Remove("l.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error("target removed")
	}
	if _, err := os.Lstat(filepath.Join(p, "l.md")); err == nil {
		t.Error("link kept")
	}
	if err := d.Remove("../x"); err == nil {
		t.Error("traversal accepted")
	}
}

func TestLstatDoesNotFollow(t *testing.T) {
	d, p := exchange(t)
	_ = os.Symlink("/etc/hosts", filepath.Join(p, "l.md"))
	fi, err := d.Lstat("l.md")
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("%v %v", fi, err)
	}
}

func TestSweepOnlyMatchingOldFiles(t *testing.T) {
	d, p := exchange(t)
	re := regexp.MustCompile(`^ask-[0-9a-f]{32}\.(question|answer)\.md$`)
	id := strings.Repeat("a", 32)
	id2 := strings.Repeat("e", 32) // different letters: the file system may fold case
	old := time.Now().Add(-2 * time.Hour)
	mk := func(name string, mt time.Time) {
		f := filepath.Join(p, name)
		_ = os.WriteFile(f, []byte("x"), 0o600)
		_ = os.Chtimes(f, mt, mt)
	}
	mk("ask-"+id+".question.md", old)                                                  // swept
	mk("ask-"+id+".answer.md", old)                                                    // swept
	mk("ask-"+strings.Repeat("b", 32)+".answer.md", time.Now())                        // young, counted
	mk("ask-"+strings.ToUpper(id2)+".answer.md", old)                                  // upper hex: kept
	mk("ask-"+id[:31]+".answer.md", old)                                               // short: kept
	mk("ask-"+id+"0.answer.md", old)                                                   // long: kept
	mk("ask-"+id+".answer.md.tmp", old)                                                // kept
	mk(".ask-"+id+".answer.md", old)                                                   // kept
	mk("notes.md", old)                                                                // kept
	_ = os.Mkdir(filepath.Join(p, "ask-"+strings.Repeat("c", 32)+".answer.md"), 0o700) // dir: kept, not counted
	outside := filepath.Join(t.TempDir(), "keep")
	_ = os.WriteFile(outside, []byte("k"), 0o600)
	_ = os.Symlink(outside, filepath.Join(p, "ask-"+strings.Repeat("d", 32)+".question.md")) // link, fresh-ish by lstat time
	left, err := d.Sweep(re.MatchString, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if left != 2 {
		t.Errorf("left %d, want 2 (young file and young link)", left)
	}
	kept := []string{"ask-" + strings.Repeat("b", 32) + ".answer.md", "ask-" + strings.ToUpper(id2) + ".answer.md",
		"ask-" + id[:31] + ".answer.md", "ask-" + id + "0.answer.md", "ask-" + id + ".answer.md.tmp", ".ask-" + id + ".answer.md", "notes.md",
		"ask-" + strings.Repeat("c", 32) + ".answer.md"}
	for _, n := range kept {
		if _, err := os.Lstat(filepath.Join(p, n)); err != nil {
			t.Errorf("%s removed", n)
		}
	}
	for _, n := range []string{"ask-" + id + ".question.md", "ask-" + id + ".answer.md"} {
		if _, err := os.Lstat(filepath.Join(p, n)); err == nil {
			t.Errorf("%s not swept", n)
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error("target removed")
	}
}

func TestSweepOldSymlinkRemovedNotTarget(t *testing.T) {
	d, p := exchange(t)
	outside := filepath.Join(t.TempDir(), "keep")
	_ = os.WriteFile(outside, []byte("k"), 0o600)
	l := filepath.Join(p, "x.md")
	_ = os.Symlink(outside, l)
	// the link's own time is what counts: a far-future cut-off sweeps it
	left, err := d.Sweep(func(s string) bool { return s == "x.md" }, time.Now().Add(time.Hour))
	if err != nil || left != 0 {
		t.Errorf("%d %v", left, err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error("target removed")
	}
}

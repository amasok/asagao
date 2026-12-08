//go:build unix

package privfile

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// fakeInfo is a FileInfo with the owner, mode and links a test chooses.
type fakeInfo struct {
	mode fs.FileMode
	st   syscall.Stat_t
}

func (f fakeInfo) Name() string       { return "audit.jsonl" }
func (f fakeInfo) Size() int64        { return 0 }
func (f fakeInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return false }
func (f fakeInfo) Sys() any           { return &f.st }

// TestCheckAppendFileOwner checks the owner without root (TestAppendLineOtherOwner needs it).
func TestCheckAppendFileOwner(t *testing.T) {
	me := uint32(os.Geteuid())
	ok := fakeInfo{mode: 0o600}
	ok.st.Uid, ok.st.Nlink = me, 1
	if err := checkAppendFile(ok); err != nil {
		t.Fatal(err)
	}
	other := ok
	other.st.Uid = me + 1
	links := ok
	links.st.Nlink = 2
	open := ok
	open.mode = 0o640
	dev := ok
	dev.mode = 0o600 | fs.ModeDevice | fs.ModeCharDevice
	exec := ok
	exec.mode = 0o700
	execOnly := ok
	execOnly.mode = 0o100
	for name, fi := range map[string]fakeInfo{"other owner": other, "two links": links, "0640": open, "terminal": dev,
		"0700": exec, "0100": execOnly} {
		if err := checkAppendFile(fi); err == nil {
			t.Errorf("%s passes", name)
		}
	}
}

// An executable file (a script the record was pointed at by mistake) is not appended to,
// and the refusal says why in both languages (Issue #204).
func TestAppendLineRefusesExecutable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hook.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o700); err != nil { // past the umask
		t.Fatal(err)
	}
	for _, check := range []func() error{
		func() error { return CheckAppend(path) },
		func() error { return AppendLine(path, []byte(`{"v":1}`)) },
	} {
		err := check()
		if err == nil {
			t.Fatal("an executable file passes")
		}
		if en := i18n.Message(i18n.En, err); !strings.Contains(en, "executable") || i18n.HasJapanese(en) {
			t.Errorf("en = %q", en)
		}
		if ja := i18n.Message(i18n.Ja, err); !strings.Contains(ja, "実行できる") {
			t.Errorf("ja = %q", ja)
		}
	}
	if b, _ := os.ReadFile(path); string(b) != "#!/bin/sh\n" {
		t.Errorf("the script became %q", b)
	}
}

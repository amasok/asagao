//go:build unix

package privfile

import (
	"io/fs"
	"os"
	"syscall"
	"testing"
	"time"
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
	for name, fi := range map[string]fakeInfo{"other owner": other, "two links": links, "0640": open, "terminal": dev} {
		if err := checkAppendFile(fi); err == nil {
			t.Errorf("%s passes", name)
		}
	}
}

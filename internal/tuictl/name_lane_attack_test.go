package tuictl

import (
	"os"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
)

// A TUI's name has the form of an approval's lane (Issue #303): a name that starts with a
// symbol is refused, creates no file and takes no lock.
func TestNameIsLaneForm(t *testing.T) {
	if MaxName != 64 {
		t.Fatalf("MaxName = %d: the lane's bound is 64", MaxName)
	}
	dir := shortDir(t)
	for _, n := range []string{".x", "..", ".", "-x", "_x", "-", "_", "a\n", "x\x00"} {
		if ValidLane(n) {
			t.Errorf("ValidLane(%q)", n)
		}
		if _, err := SendNamed(dir, n, testStore, openReq()); err == nil {
			t.Errorf("SendNamed(%q)", n)
		}
		if l, _, err := TryLockName(dir, n); err == nil {
			if l != nil {
				l.Release()
			}
			t.Errorf("TryLockName(%q)", n)
		}
	}
	for _, n := range []string{"0", "a", "Z9", "a.b_c-d", "9-"} {
		if !ValidLane(n) || ValidLane(n) != approval.ValidLane(n) {
			t.Errorf("ValidLane(%q)", n)
		}
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("files were made for bad names: %v", ents)
	}
}

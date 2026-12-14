package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/amasok/asagao/internal/settings"
)

// Issue #246 段 1: [write] approval is "off" or "required"; a wrong value is an error (never
// "off"), and a settings file others can write is marked, so that its "off" is not trusted.

func writeApprovalCfg(t *testing.T, body string, perm os.FileMode) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(FilePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(FilePath(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(FilePath(), perm); err != nil {
		t.Fatal(err)
	}
}

func TestApprovalAttackValues(t *testing.T) {
	for _, v := range []string{"off", "required", ""} {
		writeApprovalCfg(t, "[write]\napproval = \""+v+"\"\n", 0o600)
		c, err := Load()
		if err != nil || c.Write.Approval != v || c.Write.OthersCanWrite {
			t.Errorf("%q: %+v, %v", v, c.Write, err)
		}
	}
	for _, body := range []string{
		"[write]\napproval = \"Required\"\n", "[write]\napproval = \"on\"\n", "[write]\napproval = \" off\"\n",
		"[write]\napproval = \"off \"\n", "[write]\napproval = \"required\\n\"\n", "[write]\napproval = true\n",
		"[write]\napproval = 1\n", "[write]\napproval = [\"off\"]\n", "[write]\napproval = \"off\"\napproval = \"required\"\n",
	} {
		writeApprovalCfg(t, body, 0o600)
		if _, err := Load(); err == nil {
			t.Errorf("%q was accepted", body)
		}
	}
	// no file: off
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if c, err := Load(); err != nil || c.Write.Approval == settings.ApprovalRequired || c.Write.OthersCanWrite {
		t.Errorf("no file: %+v, %v", c.Write, err)
	}
}

func TestApprovalAttackOthersCanWrite(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix permissions")
	}
	for perm, want := range map[os.FileMode]bool{
		0o600: false, 0o400: false, 0o640: false, 0o644: false,
		0o660: true, 0o620: true, 0o606: true, 0o602: true, 0o666: true, 0o777: true,
	} {
		writeApprovalCfg(t, "[write]\napproval = \"off\"\n", perm)
		c, err := Load()
		if err != nil || c.Write.OthersCanWrite != want {
			t.Errorf("mode %o: OthersCanWrite = %v, want %v (%v)", perm, c.Write.OthersCanWrite, want, err)
		}
	}
	// the file is read as it is, and the marked setting still says off: the entry points decide
	writeApprovalCfg(t, "[write]\napproval = \"off\"\n", 0o660)
	if c, _ := Load(); c.Write.Approval != settings.ApprovalOff || !c.Write.OthersCanWrite {
		t.Errorf("c = %+v", c.Write)
	}
}

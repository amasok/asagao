//go:build darwin || linux

package procid

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const envCaller = "PROCID_TEST_CALLER"

// TestCallerHelper is what TestCallerProcess runs, in a process of its own.
func TestCallerHelper(t *testing.T) {
	if os.Getenv(envCaller) == "" {
		t.Skip("run by TestCallerProcess")
	}
	p, err := Caller()
	fmt.Printf("caller=%d %v gone=%v\n", p.PID(), err, p.Gone())
}

// Real processes: this one is found through shells in shells, and through a script.
func TestCallerProcess(t *testing.T) {
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(envCaller, bin)
	const run = `"$` + envCaller + `" -test.run='^TestCallerHelper$' -test.v; true`
	script := filepath.Join(t.TempDir(), "a (b) c.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+run+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, cmd := range map[string]*exec.Cmd{
		"none":   exec.Command(bin, "-test.run=^TestCallerHelper$", "-test.v"),
		"shell":  exec.Command("/bin/sh", "-c", run),
		"login":  {Path: "/bin/sh", Args: []string{"-sh", "-c", run}},
		"nested": exec.Command("/bin/sh", "-c", `/bin/sh -c "$1"; true`, "sh", run),
		"script": exec.Command("/bin/sh", "-c", `"$1"; true`, "sh", script),
	} {
		out, err := cmd.CombinedOutput()
		if want := "caller=" + strconv.Itoa(os.Getpid()) + " <nil> gone=false\n"; err != nil || !strings.Contains(string(out), want) {
			t.Errorf("%s: %v, no %q in\n%s", name, err, want, out)
		}
	}
}

package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/wire"
)

// auditCLIEnv is a private data and config folder whose config.toml records the writes
// to logPath, with task t1 in the store.
func auditCLIEnv(t *testing.T, logPath string) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("ASAGAO_ACTOR", "cli")
	t.Setenv("CLAUDECODE", "")
	if err := os.MkdirAll(filepath.Dir(config.FilePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.FilePath(), []byte("[audit]\nfile = "+jsonString(logPath)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(config.DataDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	st := createStoreAt(t, filepath.Join(config.DataDir(), "store.db"))
	if err := st.UpsertTasks(context.Background(), []asana.Task{{GID: "1001", Name: "牛乳を買う", DueOn: "2026-11-10",
		Workspace: &asana.Ref{GID: "w1"}, Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// runAuditCLI runs the CLI with the process's record (wire.Audit), as cmd/asagao does.
func runAuditCLI(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	w := testWiring()
	w.Audit = wire.Audit()
	cmd := newRoot(&app{wiring: w, baseURL: unreachableAsana(t)})
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	err = cmd.ExecuteContext(context.Background())
	return out.String(), errOut.String(), err
}

func cliAuditLines(t *testing.T, path string) []map[string]any {
	t.Helper()
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []map[string]any
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

// A write through the CLI is recorded as the CLI, with its command words and the call.
func TestAuditCLIWriteIsTheCLIs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	auditCLIEnv(t, path)
	if _, stderr, err := runAuditCLI(t, "task", "complete", "1001"); err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	ls := cliAuditLines(t, path)
	if len(ls) != 1 {
		t.Fatalf("lines = %v", ls)
	}
	l := ls[0]
	if l["event"] != "queued" || l["by"] != "cli" || l["tool"] != "task complete" || len(l["call"].(string)) != 16 {
		t.Fatalf("line = %v", l)
	}
	if cs, _ := l["changes"].(map[string]any); cs["completed"] == nil {
		t.Fatalf("changes = %v", l["changes"])
	}
}

// A write command that fails having written nothing is refused, its target as given; a
// command on the local-only data alone, and a read, are not recorded.
func TestAuditCLIRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	auditCLIEnv(t, path)
	if _, _, err := runAuditCLI(t, "task", "complete", "99999999"); err == nil {
		t.Fatal("no error")
	}
	ls := cliAuditLines(t, path)
	if len(ls) != 1 {
		t.Fatalf("lines = %v", ls)
	}
	tg, _ := ls[0]["target"].(map[string]any)
	r, _ := ls[0]["reason"].(map[string]any)
	if ls[0]["event"] != "refused" || ls[0]["tool"] != "task complete" || ls[0]["call"] == nil ||
		tg["kind"] != "task" || tg["gid"] != "99999999" || r["code"] == "" {
		t.Fatalf("line = %v", ls[0])
	}
	_, _, _ = runAuditCLI(t, "task", "complete", "desk:nothing")
	_, _, _ = runAuditCLI(t, "task", "show", "99999999")
	if ls := cliAuditLines(t, path); len(ls) != 1 {
		t.Fatalf("local-only or read commands recorded: %v", ls[1:])
	}
}

// A send to a GitHub project refused before it is sent is GitHub's.
func TestAuditCLIRefusedGitHubSend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	auditCLIEnv(t, path)
	if _, _, err := runAuditCLI(t, "task", "send", "desk:nothing", "--github-project", "owner/1"); err == nil {
		t.Fatal("no error")
	}
	ls := cliAuditLines(t, path)
	if len(ls) != 1 || ls[0]["event"] != "refused" || ls[0]["place"] != "github" {
		t.Fatalf("lines = %v", ls)
	}
}

// A write to Asana that stopped before connecting (nobody logged in) is one line, refused
// and offline, as a write that stopped in the port is offline (Issue #202).
func TestAuditCLIOfflineBeforeConnectingIsOneOfflineLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	auditCLIEnv(t, path)
	if _, _, err := runAuditCLI(t, "project", "create", "loc", "--local-only"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"project", "archive", "p1"}, {"project", "create", "x"}, {"project", "send", "loc"}} {
		before := len(cliAuditLines(t, path))
		if _, _, err := runAuditCLI(t, args...); err == nil {
			t.Fatalf("%v: no error", args)
		}
		ls := cliAuditLines(t, path)[before:]
		if len(ls) != 1 {
			t.Fatalf("%v: lines = %v", args, ls)
		}
		r, _ := ls[0]["reason"].(map[string]any)
		if ls[0]["event"] != "refused" || r["code"] != "offline" {
			t.Errorf("%v: line = %v", args, ls[0])
		}
	}
}

// The TUI (the program itself) and the MCP server are entry points of their own: the CLI
// puts no Who, call nor stderr notice in their context (one session is not one call).
func TestAuditCLILongRunningHaveNoCall(t *testing.T) {
	a := &app{}
	root := newRoot(a)
	for _, words := range []string{"", "mcp", "task complete"} {
		c := root
		if words != "" {
			var err error
			if c, _, err = root.Find(strings.Fields(words)); err != nil {
				t.Fatal(err)
			}
		}
		c.SetContext(context.Background())
		a.startAudit(c)
		_, who := audit.WhoFrom(c.Context())
		hasCall := audit.CallID(c.Context()) != ""
		if want := words == "task complete"; who != want || hasCall != want {
			t.Errorf("%q: who %v, call %v", words, who, hasCall)
		}
	}
	scan, _, err := root.Find([]string{"git", "scan"})
	if err != nil || scan.Annotations[annWrite] != "remote" {
		t.Fatalf("git scan is not a remote write: %v %v", scan.Annotations, err)
	}
}

// When the record cannot be written, the write goes ahead and stderr says so, once.
func TestAuditCLICannotWriteIsOnStderr(t *testing.T) {
	path := filepath.Join(t.TempDir(), "no-such-folder", "audit.log")
	auditCLIEnv(t, path)
	_, stderr, err := runAuditCLI(t, "task", "complete", "1001")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(stderr, path) != 1 {
		t.Fatalf("stderr = %q", stderr)
	}
}

// Every command remoteWrites names is one there is (a renamed command would lose its
// refused lines).
func TestRemoteWritesAreCommands(t *testing.T) {
	root := newRoot(&app{})
	found := map[string]bool{}
	for words := range remoteWrites {
		found[words] = false
	}
	cmds := root.Commands()
	for len(cmds) > 0 {
		c := cmds[0]
		cmds = append(cmds[1:], c.Commands()...)
		if _, ok := found[commandWords(c)]; ok {
			found[commandWords(c)] = true
			if c.Annotations[annWrite] != "remote" {
				t.Errorf("%s is not marked", commandWords(c))
			}
		}
	}
	for w, ok := range found {
		if !ok {
			t.Errorf("remoteWrites names %q, which is no command", w)
		}
	}
}

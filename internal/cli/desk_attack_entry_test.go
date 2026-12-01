package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/gid"
)

// Attack tests for the CLI on the local-only desk (Issue #99, 6 章).

const (
	atkProject = "秘密の計画"
	atkSection = "秘密の段"
	atkTask    = "手元だけの親"
)

// TestDeskCLINothingLeaks runs the commands that take a project, section or task with
// every mix of local-only and Asana values and checks that neither the outbox nor Asana
// is told a desk: gid or a local name.
func TestDeskCLINothingLeaks(t *testing.T) {
	path, fake, run := onlineDesk(t)
	must := func(args ...string) string {
		t.Helper()
		out, errOut, err := run(args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s%s", args, err, out, errOut)
		}
		return out
	}
	must("project", "create", atkProject, "--local-only")
	sec := decode[writeResult](t, must("--json", "section", "create", atkSection, "--project", atkProject)).SectionGID
	top := decode[writeResult](t, must("--json", "task", "create", atkTask, "--local-only", "--project", atkProject)).TaskGID

	bad := []string{gid.DeskPrefix, atkProject, atkSection, atkTask}
	check := func(args []string) {
		t.Helper()
		for _, op := range cliOps(t, path) {
			b, _ := json.Marshal(op)
			for _, x := range bad {
				if strings.Contains(string(b), x) {
					t.Fatalf("%v: the outbox holds %q: %s", args, x, b)
				}
			}
		}
		for _, r := range fake.requests() {
			for _, x := range bad {
				if strings.Contains(r, x) {
					t.Fatalf("%v: a request to Asana holds %q: %s", args, x, r)
				}
			}
		}
	}
	runCheck := func(args ...string) {
		t.Helper()
		_, _, _ = run(args...)
		check(args)
	}
	opt := func(base []string, flag, v string) []string {
		if v != "" {
			return append(base, flag, v)
		}
		return base
	}
	vals := []string{"", sec, atkSection, "秘密", atkProject, top, "p1", "s1", "t1", "家具"}
	n := 0
	for _, project := range vals {
		for _, section := range vals {
			for _, parent := range []string{"", top, "t1"} {
				for _, lo := range []bool{false, true} {
					args := []string{"task", "create", "新規"}
					args = opt(args, "--project", project)
					args = opt(args, "--section", section)
					args = opt(args, "--parent", parent)
					if lo {
						args = append(args, "--local-only")
					}
					runCheck(args...)
					n++
				}
			}
		}
	}
	for _, g := range []string{top, "t1"} {
		for _, section := range vals {
			for _, ref := range []string{"", top, "t2"} {
				for _, my := range []bool{false, true} {
					args := []string{"task", "move", g}
					args = opt(args, "--section", section)
					args = opt(args, "--before", ref)
					args = opt(args, "--after", ref)
					if my {
						args = append(args, "--my-tasks")
					}
					runCheck(args...)
					n++
				}
			}
		}
		for _, parent := range []string{top, "t2", "--none"} {
			if parent == "--none" {
				runCheck("task", "parent", g, "--none")
			} else {
				runCheck("task", "parent", g, parent)
				runCheck("task", "parent", parent, g)
			}
		}
	}
	for _, p := range vals {
		for _, s := range vals {
			runCheck("section", "create", "N", "--project", p, "--before", s)
			runCheck("section", "rename", s, "N", "--project", p)
			runCheck("section", "move", s, "--project", p, "--after", s)
			runCheck("section", "rm", s, "--project", p, "--yes")
			runCheck("project", "edit", p, "--notes", "N")
			runCheck("comment", "add", p, "T")
			n++
		}
	}
	if n < 600 {
		t.Fatal(n)
	}
}

// A task create without --local-only never lands in a local project by a part of its
// name, and writes nothing.
func TestDeskCLICreateByLocalName(t *testing.T) {
	path, fake, run := onlineDesk(t)
	if _, _, err := run("project", "create", atkProject, "--local-only"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{atkProject, "秘密", "計画", strings.ToUpper(atkProject), "作業メモ", "作業"} {
		before := len(fake.requests())
		out, _, err := run("--json", "task", "create", "漏れ", "--project", name)
		if err == nil {
			t.Errorf("--project %q without --local-only was accepted: %s", name, out)
		}
		if len(fake.requests()) != before {
			t.Errorf("--project %q asked Asana: %v", name, fake.requests()[before:])
		}
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("queued %v", opKinds(ops))
	}
	for _, tk := range deskTasks(t, path) {
		if tk.Name == "漏れ" {
			t.Errorf("a local task 漏れ was made")
		}
	}
}

// Without --yes the destructive desk commands stop and change nothing; --yes in dry-run
// still changes nothing.
func TestDeskCLIDestructiveNeedsYes(t *testing.T) {
	path, fake, run := onlineDesk(t)
	mk := func(args ...string) string {
		t.Helper()
		out, errOut, err := run(args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s%s", args, err, out, errOut)
		}
		return out
	}
	mk("project", "create", "消されない", "--local-only")
	g := decode[writeResult](t, mk("--json", "task", "create", "残る", "--project", "消されない", "--local-only")).TaskGID
	for _, args := range [][]string{
		{"project", "rm", "消されない"},
		{"project", "delete", "消されない"},
		{"task", "copy-local", "t1", "--project", "消されない", "--remove-from-asana"},
		{"section", "rm", "x", "--project", "消されない"},
	} {
		before := len(fake.requests())
		_, _, err := run(args...)
		if err == nil {
			t.Errorf("%v ran without --yes", args)
		}
		if len(fake.requests()) != before {
			t.Errorf("%v asked Asana without --yes: %v", args, fake.requests()[before:])
		}
	}
	if ts := deskTasks(t, path); len(ts) != 1 || ts[0].GID != g {
		t.Errorf("tasks = %+v, want 残る kept", ts)
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("queued %v", opKinds(ops))
	}
	// --dry-run with --yes deletes nothing either.
	run("project", "rm", "消されない", "--yes", "--dry-run")
	if ts := deskTasks(t, path); len(ts) != 1 {
		t.Errorf("--yes --dry-run deleted: %+v", ts)
	}
	fake.noDesk(t)
}

// task send of anything that is not a desk task, and of a sent / missing one, is refused
// without asking Asana.
func TestDeskCLITaskSendBadArgs(t *testing.T) {
	path, fake, run := onlineDesk(t)
	for _, args := range [][]string{
		{"task", "send", "t1", "--project", "新居"},
		{"task", "send", "", "--project", "新居"},
		{"task", "send", "DESK:0123456789abcdef", "--project", "新居"},
		{"task", "send", "desk:nope", "--project", "新居"},
		{"task", "send", "desk:nope"},
		{"task", "send", "desk:nope", "--project", "新居", "--my-tasks"},
		{"task", "send", "desk:nope", "--project", "新居", "--parent", "t1"},
		{"task", "send", "desk:nope", "--my-tasks", "--parent", "t1"},
		{"project", "send", "t1"},
		{"project", "send", "新居"},
		{"project", "send", "desk:nope"},
		{"project", "rm", "新居", "--yes"},
		{"project", "rm", "p1", "--yes"},
		{"task", "copy-local", "desk:nope"},
	} {
		before := len(fake.requests())
		if _, _, err := run(args...); err == nil {
			t.Errorf("%v was accepted", args)
		}
		for _, r := range fake.requests()[before:] {
			if strings.HasPrefix(r, "POST") || strings.HasPrefix(r, "PUT") || strings.HasPrefix(r, "DELETE") {
				t.Errorf("%v wrote to Asana: %s", args, r)
			}
		}
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("queued %v", opKinds(ops))
	}
}

// local export: the output file is private whatever was there, a symbolic link (also a
// dangling one, or to a folder) is refused, a folder or a missing folder is an error, and
// nothing is half written; stdout is JSON.
func TestDeskCLILocalExportAttack(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "task", "create", "メモ", "--local-only", "--notes", "ひみつ")
	dir := t.TempDir()

	// A dangling symlink: creating the file it names is not done either.
	ghost := filepath.Join(dir, "ghost.json")
	dangling := filepath.Join(dir, "dangling.json")
	if err := os.Symlink(ghost, dangling); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCLISplit(t, "local", "export", "--output", dangling); err == nil {
		t.Errorf("export to a dangling symlink was accepted")
	}
	if _, err := os.Lstat(ghost); err == nil {
		t.Errorf("export created the file a dangling symlink names")
	}
	// A link to a folder.
	sub := filepath.Join(dir, "sub")
	_ = os.Mkdir(sub, 0o755)
	lnk := filepath.Join(dir, "lnk")
	_ = os.Symlink(sub, lnk)
	if _, _, err := runCLISplit(t, "local", "export", "--output", lnk); err == nil {
		t.Errorf("export to a symlink of a folder was accepted")
	}
	// A folder, and a file in a folder that is not there.
	if _, _, err := runCLISplit(t, "local", "export", "--output", sub); err == nil {
		t.Errorf("export to a folder was accepted")
	}
	if _, _, err := runCLISplit(t, "local", "export", "--output", filepath.Join(dir, "none", "x.json")); err == nil {
		t.Errorf("export into a missing folder was accepted")
	}
	// An existing longer, world-readable file is cut and made 0600.
	file := filepath.Join(dir, "d.json")
	if err := os.WriteFile(file, []byte(strings.Repeat("x", 1<<20)), 0o666); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(file, 0o666)
	if _, _, err := runCLISplit(t, "local", "export", "--output", file); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(file)
	b, _ := os.ReadFile(file)
	var v usecase.DeskExport
	if fi.Mode().Perm() != 0o600 || json.Unmarshal(b, &v) != nil {
		t.Errorf("export file: mode %v, json error for %d bytes", fi.Mode().Perm(), len(b))
	}
	// A new file, and an export twice to the same path.
	nf := filepath.Join(dir, "n.json")
	for i := 0; i < 2; i++ {
		if _, _, err := runCLISplit(t, "local", "export", "-o", nf); err != nil {
			t.Fatal(err)
		}
	}
	if fi, _ := os.Stat(nf); fi.Mode().Perm() != 0o600 {
		t.Errorf("new export mode %v", fi.Mode().Perm())
	}
	// A hard link to another file: the file at the other name is rewritten (it is the
	// same file); at least the mode is private.
	// stdout.
	out, _, err := runCLISplit(t, "local", "export")
	if err != nil || json.Unmarshal([]byte(out), &v) != nil {
		t.Errorf("stdout export: %v %q", err, out)
	}
	_ = fmt.Sprint
}

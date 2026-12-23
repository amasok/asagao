package cli

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// Attacks on agent take and agent answer (Issue #361, openspec/changes/archive/2026-12-23-agent-watch
// design.md 4.3・4.5).

// everyText is every value of the store at path but those of the two tables that are keyed
// by a watcher's id.
func everyText(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	query := func(q string) (out [][]any) {
		rows, err := db.Query(q)
		if err != nil {
			t.Fatal(q, err)
		}
		defer rows.Close()
		cols, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			out = append(out, vals)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	var b strings.Builder
	for _, table := range query("SELECT name FROM sqlite_master WHERE type = 'table'") {
		name := fmt.Sprint(table[0])
		if name == "agent_watchers" || name == "agent_requests" {
			continue
		}
		for _, row := range query(`SELECT * FROM "` + name + `"`) {
			for _, v := range row {
				if s, ok := v.([]byte); ok {
					v = string(s)
				}
				fmt.Fprintln(&b, v)
			}
		}
	}
	return b.String()
}

// With writes waiting for approval and a record of writes, taking, answering and giving
// back work, queue and record nothing, and nothing but the caller's own agent wait says its
// id: not an output, an error, another watcher's wait, nor anything kept in the store.
func TestAttackAgentIDNowhere(t *testing.T) {
	t.Setenv("ASAGAO_REQUIRE_APPROVAL", "1")
	e := newAgentWaitEnv(t)
	record := filepath.Join(t.TempDir(), "audit.log")
	cfg := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "asagao", "config.toml")
	old, err := os.ReadFile(cfg)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, fmt.Appendf(old, "\n[audit]\nfile = %q\n", record), 0o600); err != nil {
		t.Fatal(err)
	}
	w := e.wait("--wait", "2s").Watcher
	secret := strings.TrimPrefix(w, "w:")
	silent := func(args ...string) {
		t.Helper()
		out, errOut, err := e.run(context.Background(), args...)
		said := out + errOut
		if err != nil {
			said += err.Error()
		}
		if strings.Contains(said, secret) {
			t.Errorf("%v says the id: %s", args[0], said)
		}
	}

	first, second := e.ask(w), ""
	silent("take", first, "--watcher", w)
	silent("take", first, "--watcher", w)                            // already taken
	silent("take", first, "--watcher", w, "--again", "--json")       //
	silent("answer", first, "--watcher", w, "--return", "")          // refused
	e.stdin = "a\n"                                                  //
	silent("answer", first, "--watcher", w, "--file", "-", "--json") //
	silent("answer", first, "--watcher", w, "--file", "-")           // closed
	second = e.ask(w)
	silent("take", second, "--watcher", w, "--json")
	silent("answer", second, "--watcher", w, "--return", "no", "--json")
	silent("list")
	silent("list", "--json")
	silent("wait", "--watcher", "w:00000000000000000000000000000009", "--wait", "0")
	silent("wait", "--wait", "0", "--json")

	// with the id in the environment, the line that says how to take leaves it out
	t.Setenv(envWatcherName, w)
	e.ask(w)
	out, errOut, err := e.run(context.Background(), "wait", "--wait", "2s")
	if err != nil || !strings.Contains(out, "asagao agent take req:") || strings.Contains(out+errOut, secret) {
		t.Errorf("%v: %s%s", err, out, errOut)
	}
	for _, args := range [][]string{{"chat", "list", "--json"}, {"chat", "list"}} {
		if shown, _ := mustRun(t, args...); !strings.Contains(shown, "chat:") || strings.Contains(shown, secret) {
			t.Errorf("%v says the id: %s", args, shown)
		}
	}

	if kept := everyText(t, e.path); strings.Contains(kept, secret) {
		t.Error("the id is kept outside the watchers and the requests")
	}
	if b, err := os.ReadFile(record); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	} else if len(b) != 0 {
		t.Errorf("recorded: %s", b)
	}
	e.store(func(ctx context.Context, st *store.Store) error {
		waiting, err := st.ListApprovals(ctx, true)
		if len(waiting) != 0 {
			t.Errorf("approvals: %+v", waiting)
		}
		ops, err2 := st.PendingOps(ctx)
		if len(ops) != 0 {
			t.Errorf("outbox: %+v", ops)
		}
		return errors.Join(err, err2)
	})
}

// --redact names the people by role, in the lines and in --json.
func TestAttackAgentTakeRedact(t *testing.T) {
	e := newAgentWaitEnv(t)
	e.store(func(ctx context.Context, st *store.Store) error {
		who := &asana.Ref{GID: "987654321987", Name: "SECRET-PERSON"}
		return errors.Join(
			st.UpsertUser(ctx, asana.User{GID: who.GID, Name: who.Name}),
			st.UpsertTasks(ctx, []asana.Task{{GID: "c9", Name: "子", Parent: &asana.Ref{GID: "t1"}, Assignee: who, Workspace: &asana.Ref{GID: "w1"}}}))
	})
	w := e.wait("--wait", "2s").Watcher
	id := e.ask(w)
	plain, _, err := e.run(context.Background(), "take", id, "--watcher", w)
	if err != nil || !strings.Contains(plain, "SECRET-PERSON") {
		t.Fatalf("%v: %s", err, plain)
	}
	for _, args := range [][]string{{"--redact"}, {"--redact", "--json"}} {
		out, errOut, err := e.run(context.Background(), append([]string{"take", id, "--watcher", w, "--again"}, args...)...)
		if err != nil || strings.Contains(out+errOut, "SECRET-PERSON") || strings.Contains(out, "987654321987") {
			t.Errorf("%v: %v %s%s", args, err, out, errOut)
		}
	}
}

// What --file may not be, and the edges of its size: a refusal leaves the request taken.
func TestAttackAgentAnswerFile(t *testing.T) {
	e := newAgentWaitEnv(t)
	w := e.wait("--wait", "2s").Watcher
	id := e.ask(w)
	if _, _, err := e.run(context.Background(), "take", id, "--watcher", w); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	const max = readmodel.MaxAgentChatAnswer
	link := filepath.Join(dir, "link")
	if err := os.Symlink(file("ok", "a"), link); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{
		"a link":      link,
		"a folder":    dir,
		"a device":    os.DevNull,
		"not there":   filepath.Join(dir, "none"),
		"empty":       "",
		"empty file":  file("empty", ""),
		"controls":    file("controls", "\x1b\x07\u202e\n"),
		"over":        file("over", strings.Repeat("a", max+1)),
		"grows over":  file("utf8", strings.Repeat("a\xff", max/2)),
		"stdin over":  "-",
		"stdin empty": "-",
	} {
		e.stdin = ""
		if name == "stdin over" {
			e.stdin = strings.Repeat("a", max+1)
		}
		if _, _, err := e.run(context.Background(), "answer", id, "--watcher", w, "--file", path); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	e.stdin = strings.Repeat("a", max)
	out, errOut, err := e.run(context.Background(), "answer", id, "--watcher", w, "--file", "-", "--json")
	if err != nil {
		t.Fatalf("exactly %d: %v %s", max, err, errOut)
	}
	got := decode[agentAnswered](t, out)
	shown, _ := mustRun(t, "--json", "chat", "show", got.Chat)
	if got.Turn != 1 || !strings.Contains(shown, e.stdin) {
		t.Errorf("%+v: not kept whole (%d bytes shown)", got, len(shown))
	}
}

package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// agent take and agent answer (Issue #361, openspec/changes/archive/2026-12-23-agent-watch design-ask.md 3・4 章).

// ask makes a request to watcher id about t1, as the user does in the TUI.
func (e *agentWaitEnv) ask(id string) string {
	e.t.Helper()
	var r agentwatch.Request
	e.store(func(ctx context.Context, st *store.Store) (err error) {
		r, _, err = wire.UseCases(st).WithDesk("tui", "").AgentRequests(func() time.Time { return e.now }).Create(ctx,
			usecase.NewAgentRequest{Watcher: id, Task: "t1", TargetName: "x", Scope: usecase.AskScopeTask, Question: "いつ終わる？"})
		return err
	})
	return r.ID
}

func TestAgentTakeAndAnswer(t *testing.T) {
	e := newAgentWaitEnv(t)
	w := e.wait("--wait", "2s").Watcher
	id := e.ask(w)
	run := func(args ...string) string {
		t.Helper()
		out, errOut, err := e.run(context.Background(), args...)
		if err != nil || errOut != "" {
			t.Fatalf("%v: %v %s", args[0], err, errOut)
		}
		return out
	}
	refused := func(want string, args ...string) {
		t.Helper()
		out, errOut, err := e.run(context.Background(), args...)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(out+errOut+err.Error(), w) {
			t.Errorf("%v: %v, want %q (%s%s)", args, err, want, out, errOut)
		}
	}

	// the wait says how to take it, runnable as it is
	_, line, ok := strings.Cut(run("wait", "--watcher", w), "asagao agent take ")
	line, _, _ = strings.Cut(line, "\n")
	if !ok || line != id+" --watcher "+w {
		t.Fatalf("%q", line)
	}
	answer := filepath.Join(t.TempDir(), "a.md")
	if err := os.WriteFile(answer, []byte("明日\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	refused("not_taken: ", "answer", id, "--file", answer, "--watcher", w)
	text := run(append([]string{"take"}, strings.Fields(line)...)...)
	if !strings.Contains(text, "いつ終わる？") || !strings.Contains(text, "asagao agent answer <request-id> --file -") || !strings.Contains(text, "asagao task show") || strings.Contains(text, w) {
		t.Errorf("%s", text)
	}
	refused("already_taken: ", "take", id, "--watcher", w)

	t.Setenv(envWatcherName, w)
	got := decode[usecase.TakenRequest](t, run("take", id, "--again", "--json"))
	if got.ID != id || len(got.Text) != len(text) || !strings.Contains(got.Text, "いつ終わる？") || got.TargetGID != "t1" || got.Turn != 1 {
		t.Errorf("%+v", got)
	}
	if !strings.Contains(text, "assignee: Me ") || !strings.Contains(text, "the same --watcher") {
		t.Errorf("%s", text)
	}
	if red := run("take", id, "--again", "--redact"); strings.Contains(red, "assignee: Me ") || !strings.Contains(red, "assignee: "+readmodel.RoleMe) {
		t.Errorf("--redact: %s", red)
	}
	refused("not_found: ", "take", id, "--again", "--watcher", usecase.NewWatcherID())
	e.stdin = "明日\n"
	out := decode[agentAnswered](t, run("answer", id, "--file", "-", "--json"))
	if out.ID != id || out.Status != "answered" || out.Turn != 1 {
		t.Fatalf("%+v", out)
	}
	refused("closed: ", "answer", id, "--file", answer)

	// who answered, in chat show
	shown, _ := mustRun(t, "chat", "show", out.Chat)
	if !strings.Contains(shown, "答え (AI CLI):\n明日\n") {
		t.Errorf("%s", shown)
	}
	raw, _ := mustRun(t, "--json", "chat", "show", out.Chat)
	if !strings.Contains(raw, `"answered_by": "cli:agent"`) || strings.Contains(raw, w) {
		t.Errorf("%s", raw)
	}

	// given back
	id = e.ask(w)
	run("take", id)
	refused("500", "answer", id, "--return", strings.Repeat("x", 501))
	if said := run("answer", id, "--return", "できない"); !strings.Contains(said, "戻しました") {
		t.Errorf("%q", said)
	}
	e.store(func(ctx context.Context, st *store.Store) error {
		r, err := wire.UseCases(st).AgentRequests(time.Now).Get(ctx, id)
		if r.State != agentwatch.Returned || r.Reason != "できない" {
			t.Errorf("%+v", r)
		}
		return err
	})
}

// --redact leaves the names in the question and the earlier turns, and the help says so.
func TestAgentTakeRedactKeepsTheConversation(t *testing.T) {
	e := newAgentWaitEnv(t)
	w := e.wait("--wait", "2s").Watcher
	t.Setenv(envWatcherName, w)
	run := func(args ...string) string {
		t.Helper()
		out, _, err := e.run(context.Background(), args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out
	}
	ask := func(chat, question string) (id string) {
		t.Helper()
		e.store(func(ctx context.Context, st *store.Store) error {
			r, _, err := wire.UseCases(st).WithDesk("tui", "").AgentRequests(func() time.Time { return e.now }).Create(ctx,
				usecase.NewAgentRequest{Watcher: w, Task: "t1", TargetName: "x", Scope: usecase.AskScopeTask, Question: question, ChatID: chat})
			id = r.ID
			return err
		})
		return id
	}
	first := ask("", "山田さんの分は？")
	run("take", first)
	e.stdin = "鈴木さんが見ています\n"
	chat := decode[agentAnswered](t, run("answer", first, "--file", "-", "--json")).Chat

	text := run("take", ask(chat, "佐藤さんは？"), "--redact")
	if !strings.Contains(text, "assignee: "+readmodel.RoleMe) {
		t.Errorf("the material is not redacted: %s", text)
	}
	for _, name := range []string{"山田", "鈴木", "佐藤"} {
		if !strings.Contains(text, name) {
			t.Errorf("%s is gone: the help and docs say it stays\n%s", name, text)
		}
	}
	if help := run("take", "--help"); !strings.Contains(help, "the question and the earlier turns stay") {
		t.Errorf("%s", help)
	}
}

func TestAgentTakeAndAnswerRefuse(t *testing.T) {
	e := newAgentWaitEnv(t)
	const id = "req:0123456789abcdef"
	big := filepath.Join(t.TempDir(), "big.md")
	if err := os.WriteFile(big, make([]byte, readmodel.MaxAgentChatAnswer+1), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link.md")
	if err := os.Symlink(big, link); err != nil {
		t.Fatal(err)
	}
	w := usecase.NewWatcherID()
	for _, c := range []struct {
		want string
		args []string
	}{
		{"ASAGAO_WATCHER", []string{"take", id}},
		{"ASAGAO_WATCHER", []string{"answer", id, "--return", "x"}},
		{"ASAGAO_WATCHER", []string{"take", id, "--watcher", "SECRET"}},
		{"ASAGAO_WATCHER", []string{"answer", id, "--return", "x", "--watcher", "SECRET"}},
		{"file return", []string{"answer", id, "--watcher", w}},
		{"file return", []string{"answer", id, "--watcher", w, "--file", big, "--return", "x"}},
		{"65536", []string{"answer", id, "--watcher", w, "--file", big}},
		{"link.md", []string{"answer", id, "--watcher", w, "--file", link}},
		{"not_found: ", []string{"take", id, "--watcher", w}},
		{"not_found: ", []string{"take", "nothing", "--watcher", w}},
		{"not_found: ", []string{"answer", id, "--return", "x", "--watcher", w}},
	} {
		out, errOut, err := e.run(context.Background(), c.args...)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.args, err, c.want)
		} else if s := out + errOut + err.Error(); strings.Contains(s, "SECRET") || strings.Contains(s, w) {
			t.Errorf("%v: says the id: %s", c.args, s)
		}
	}
}

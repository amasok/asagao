package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/chromehost"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/wire"
)

// asagao chrome host (Issue #367): the command over a real store, as Chrome runs it.

// chromeHost is a running asagao chrome host.
type chromeHost struct {
	t      *testing.T
	in     *io.PipeWriter
	out    *io.PipeReader
	stderr bytes.Buffer // read it after end
	done   chan error
	id     int
}

func startChromeHost(t *testing.T, w Wiring, args ...string) *chromeHost {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	h := &chromeHost{t: t, in: inW, out: outR, done: make(chan error, 1)}
	cmd := newRoot(&app{wiring: w})
	cmd.SetIn(inR)
	cmd.SetOut(outW)
	cmd.SetErr(&h.stderr)
	cmd.SetArgs(append([]string{"chrome", "host", chromehost.Origin}, args...))
	go func() {
		err := cmd.ExecuteContext(context.Background())
		outW.Close()
		inR.Close()
		h.done <- err
	}()
	t.Cleanup(func() { inW.Close(); outR.Close() })
	return h
}

type hostAnswer struct {
	ID    int
	OK    bool
	Data  hostData
	Error struct{ Code string }
}

type hostData struct {
	Rev       string
	Approval  string
	Extension string
	Turn      struct {
		Replies, Approvals int
		Answers            []struct{ ID, End, At string }
	}
}

// ask sends command cmd and reads its answer: nothing but messages may be on the output.
func (h *chromeHost) ask(cmd string) hostAnswer {
	h.t.Helper()
	h.id++
	body := fmt.Sprintf(`{"v":1,"id":%d,"lang":"ja","cmd":%q}`, h.id, cmd)
	if _, err := h.in.Write(append(binary.NativeEndian.AppendUint32(nil, uint32(len(body))), body...)); err != nil {
		h.t.Fatal(err)
	}
	var n uint32
	if err := binary.Read(h.out, binary.NativeEndian, &n); err != nil || n > 1<<20 {
		h.t.Fatalf("length %d: %v", n, err)
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(h.out, b); err != nil {
		h.t.Fatal(err)
	}
	var a hostAnswer
	if err := json.Unmarshal(b, &a); err != nil || a.ID != h.id {
		h.t.Fatalf("%s: %v", b, err)
	}
	return a
}

// end closes the input and waits for the host, which writes nothing more.
func (h *chromeHost) end() error {
	h.t.Helper()
	h.in.Close()
	rest, _ := io.ReadAll(h.out)
	if len(rest) > 0 {
		h.t.Errorf("more on the output: %q", rest)
	}
	return <-h.done
}

// Any caller but the extension is refused with exit code 2, before anything is read.
func TestChromeHostRefusesOthers(t *testing.T) {
	read := func(what string) { t.Errorf("read %s", what) }
	w := Wiring{
		MigrateLegacyDirs: func() error { read("the old folders"); return nil },
		LoadSettings:      func() (settings.Config, error) { read("the settings"); return settings.Default(), nil },
		OpenStore:         func(context.Context, string) (*Local, error) { read("the store"); return nil, errors.New("no") },
		OpenStoreReadOnly: func(context.Context, string) (*Local, error) { read("the store"); return nil, errors.New("no") },
	}
	for _, args := range [][]string{
		{}, {""}, {"--help"}, {"--json", chromehost.Origin}, {"x", chromehost.Origin},
		{"chrome-extension://bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb/"}, {strings.TrimSuffix(chromehost.Origin, "/")},
		{chromehost.Origin + "x"}, {strings.ToUpper(chromehost.Origin)}, {" " + chromehost.Origin},
	} {
		var out, errOut bytes.Buffer
		if code := run(w, append([]string{"chrome", "host"}, args...), &out, &errOut); code != 2 || out.Len() > 0 || errOut.String() != "error: bad_origin\n" {
			t.Errorf("%q: exit %d, stdout %q, stderr %q", args, code, out.String(), errOut.String())
		}
	}
}

// Chrome's own arguments after the origin do not stop it.
func TestChromeHostMoreArguments(t *testing.T) {
	newApprovalCLI(t, "", 0o600, "")
	h := startChromeHost(t, testWiring(), "--parent-window=0", "--json", "x")
	if a := h.ask("hello"); !a.OK || a.Data.Approval != "tui" {
		t.Errorf("%+v", a)
	}
	if err := h.end(); err != nil || h.stderr.Len() > 0 {
		t.Errorf("%v, stderr %q", err, h.stderr.String())
	}
}

// Without a store it says so and makes none; once there is one, the same host reads it.
func TestChromeHostNoStore(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	h := startChromeHost(t, testWiring())
	if a := h.ask("poll"); a.Error.Code != "no_store" {
		t.Errorf("%+v", a)
	}
	if _, err := os.Lstat(config.DataDir()); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the data folder: %v", err)
	}
	if err := os.MkdirAll(config.DataDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	createStoreAt(t, filepath.Join(config.DataDir(), "store.db")).Close()
	if a := h.ask("poll"); !a.OK {
		t.Errorf("%+v", a)
	}
	if err := h.end(); err != nil || h.stderr.String() != "asagao chrome host: poll: no_store\n" {
		t.Errorf("%v, stderr %q", err, h.stderr.String())
	}
}

// Settings that cannot be read are bad_config for every command, with nothing of the error;
// put right, they are followed.
func TestChromeHostBadConfig(t *testing.T) {
	newApprovalCLI(t, "secret = [", 0o600, "")
	h := startChromeHost(t, testWiring())
	for _, cmd := range []string{"hello", "poll"} {
		if a := h.ask(cmd); a.Error.Code != "bad_config" {
			t.Errorf("%s: %+v", cmd, a)
		}
	}
	if err := os.WriteFile(config.FilePath(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if a := h.ask("hello"); !a.OK {
		t.Errorf("%+v", a)
	}
	if err := h.end(); err != nil || h.stderr.String() != "asagao chrome host: hello: bad_config\nasagao chrome host: poll: bad_config\n" {
		t.Errorf("%v, stderr %q", err, h.stderr.String())
	}
}

// Where to approve follows the settings while the host runs.
func TestChromeHostApprovalFollowsSettings(t *testing.T) {
	newApprovalCLI(t, "", 0o600, "")
	w := testWiring()
	w.WebApprovalEnabled = config.WebApprovalEnabled
	h := startChromeHost(t, w)
	for _, tc := range []struct{ cfg, want string }{{"", "tui"}, {"[web_approval]\nenabled = true\n", "web"}, {"", "tui"}} {
		if err := os.MkdirAll(filepath.Dir(config.FilePath()), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(config.FilePath(), []byte(tc.cfg), 0o600); err != nil {
			t.Fatal(err)
		}
		if a := h.ask("hello"); a.Data.Approval != tc.want {
			t.Errorf("%q: %+v", tc.cfg, a)
		}
	}
	if err := h.end(); err != nil {
		t.Error(err)
	}
}

// Another asagao migrates the store while the host runs: new_store, and it ends.
func TestChromeHostStoreMigrated(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	h := startChromeHost(t, testWiring())
	if a := h.ask("poll"); !a.OK {
		t.Fatalf("%+v", a)
	}
	bumpSchema(t, c.dbPath)
	if a := h.ask("poll"); a.Error.Code != "new_store" {
		t.Errorf("%+v", a)
	}
	select { // (its input is still open)
	case err := <-h.done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(30 * time.Second):
		t.Error("the host goes on")
	}
}

// bumpSchema raises the version of the store at path by one, as a newer asagao would.
func bumpSchema(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", v+1)); err != nil {
		t.Fatal(err)
	}
}

// What awaits the user, as it changes beside the running host; and none of it is written.
func TestChromeHostPoll(t *testing.T) {
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: "test"})
	c := newApprovalCLI(t, "", 0o600, "")
	st, err := wire.OpenStore(ctx, c.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	uc := wire.UseCases(st)
	h := startChromeHost(t, testWiring())
	last := h.ask("poll")
	if last.Data.Turn.Approvals+last.Data.Turn.Replies+len(last.Data.Turn.Answers) != 0 {
		t.Fatalf("%+v", last)
	}
	next := func(what string, replies, approvals, answers int) hostAnswer {
		t.Helper()
		a := h.ask("poll")
		if a.Data.Rev == last.Data.Rev {
			t.Errorf("%s: the rev stayed", what)
		}
		if tn := a.Data.Turn; tn.Replies != replies || tn.Approvals != approvals || len(tn.Answers) != answers {
			t.Errorf("%s: %+v", what, tn)
		}
		if b := h.ask("poll"); b.Data.Rev != a.Data.Rev {
			t.Errorf("%s: the rev changed with nothing done", what)
		}
		last = a
		return a
	}

	// an agent's call queues a write: counted once the call ended
	call := usecase.DecideApproval(ctx, true, "mcp:x", "update_task", "")
	name := "豆乳を買う"
	if _, err := uc.Tasks(time.Now, nil).UpdateHere(call, "1001", usecase.TaskUpdate{Name: &name}); err != nil {
		t.Fatal(err)
	}
	next("the approval being written", 0, 0, 0)
	if err := uc.EndApproval(call, time.Now()); err != nil {
		t.Fatal(err)
	}
	next("the approval closed", 0, 1, 0)

	// an agent asks for a reply
	past := func() time.Time { return time.Now().Add(-time.Minute) }
	me := uc.WithDesk(desk.ByTUI, t.TempDir())
	p, err := me.Desk(past).CreateProject(ctx, desk.NewProject{Name: "手元"})
	if err != nil {
		t.Fatal(err)
	}
	task, err := me.Desk(past).CreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "調べる"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uc.WithDesk("mcp:x", t.TempDir()).Desk(time.Now).AddComment(ctx, task, "どちらにしますか"); err != nil {
		t.Fatal(err)
	}
	next("a reply awaited", 1, 1, 0)

	// the user asks an agent that watches, which gives it back; seen in the TUI, it goes
	watcher := agentwatch.Watcher{ID: "w:" + strings.Repeat("a", 32), By: "mcp:x", Takes: true, Via: agentwatch.ViaMCP, Waiting: 1}
	now := time.Now()
	if err := st.PutWatcher(ctx, watcher, now); err != nil {
		t.Fatal(err)
	}
	r, err := st.AddAgentRequest(ctx, agentwatch.Request{Watcher: watcher.ID, Scope: string(usecase.AskScopeTask), TargetGID: task,
		TargetName: "調べる", Question: "調べて", AskedBy: desk.ByTUI}, "", now)
	if err != nil {
		t.Fatal(err)
	}
	next("a request made", 1, 1, 0)
	if _, err := st.TakeAgentRequest(ctx, r.ID, watcher.ID, false, now); err != nil {
		t.Fatal(err)
	}
	if err := st.ReturnAgentRequest(ctx, r.ID, watcher.ID, "できません", now); err != nil {
		t.Fatal(err)
	}
	a := next("a request given back", 1, 1, 1)
	if e := a.Data.Turn.Answers[0]; e.ID != r.ID || e.End != "returned" || e.At != now.UTC().Format(time.RFC3339) {
		t.Errorf("%+v", e)
	}
	// the TUI counts the same (its header, and its list of the replies)
	rs, err := uc.AgentRequests(time.Now).List(ctx)
	if err != nil || len(rs) != 1 || !agentwatch.Unseen(rs[0]) {
		t.Errorf("%+v %v", rs, err)
	}
	if aw, err := uc.Query().AwaitingReplies(ctx); err != nil || len(aw) != 1 {
		t.Errorf("%+v %v", aw, err)
	}
	if err := me.AgentRequests(time.Now).See(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	next("seen in the TUI", 1, 1, 0)
	if err := h.end(); err != nil || h.stderr.Len() > 0 {
		t.Errorf("%v, stderr %q", err, h.stderr.String())
	}
	if len(c.calls()) != 0 {
		t.Errorf("Asana was asked: %q", c.calls())
	}
}

// The host's commands leave the store and its folder as they were, and ask Asana nothing.
func TestChromeHostWritesNothing(t *testing.T) {
	c := newApprovalCLI(t, reqCfg, 0o600, "agent")
	if out, err := c.run("task", "complete", "1001"); err != nil {
		t.Fatal(out, err)
	}
	sum := func() [32]byte {
		b, err := os.ReadFile(c.dbPath)
		if err != nil {
			t.Fatal(err)
		}
		return sha256.Sum256(b)
	}
	names := func() (out []string) {
		es, err := os.ReadDir(config.DataDir())
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range es {
			if n := e.Name(); n != "store.db-shm" && n != "store.db-wal" {
				out = append(out, n)
			}
		}
		return out
	}
	before, files := sum(), names()
	w := testWiring()
	w.OpenStore = func(context.Context, string) (*Local, error) {
		t.Error("opened to write")
		return nil, errors.New("no")
	}
	h := startChromeHost(t, w)
	if a := h.ask("poll"); !a.OK || a.Data.Turn.Approvals != 1 {
		t.Errorf("%+v", a)
	}
	h.ask("hello")
	h.ask("nothing")
	if err := h.end(); err != nil {
		t.Error(err)
	}
	if sum() != before {
		t.Error("the store changed")
	}
	if wal, err := os.Stat(c.dbPath + "-wal"); err == nil && wal.Size() > 0 {
		t.Errorf("%d bytes in the -wal", wal.Size())
	}
	if after := names(); fmt.Sprint(after) != fmt.Sprint(files) {
		t.Errorf("files: %v, then %v", files, after)
	}
	if len(c.calls()) != 0 {
		t.Errorf("Asana was asked: %q", c.calls())
	}
}

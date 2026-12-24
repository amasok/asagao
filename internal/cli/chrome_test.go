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
	"github.com/amasok/asagao/internal/asana"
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
	return startChromeHostAt(t, w, "", args...)
}

// startChromeHostAt is startChromeHost with base as Asana's API.
func startChromeHostAt(t *testing.T, w Wiring, base string, args ...string) *chromeHost {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	h := &chromeHost{t: t, in: inW, out: outR, done: make(chan error, 1)}
	cmd := newRoot(&app{wiring: w, baseURL: base})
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
	b := h.askWith(cmd, "{}")
	var a hostAnswer
	if err := json.Unmarshal(b, &a); err != nil || a.ID != h.id {
		h.t.Fatalf("%s: %v", b, err)
	}
	return a
}

// askWith is ask with arguments: the answer as it is.
func (h *chromeHost) askWith(cmd, args string) []byte {
	h.t.Helper()
	h.send(cmd, args)
	return h.answer()
}

// send sends command cmd.
func (h *chromeHost) send(cmd, args string) {
	h.t.Helper()
	h.id++
	body := fmt.Sprintf(`{"v":1,"id":%d,"lang":"ja","cmd":%q,"args":%s}`, h.id, cmd, args)
	if _, err := h.in.Write(append(binary.NativeEndian.AppendUint32(nil, uint32(len(body))), body...)); err != nil {
		h.t.Fatal(err)
	}
}

// answer reads one message.
func (h *chromeHost) answer() []byte {
	h.t.Helper()
	var n uint32
	if err := binary.Read(h.out, binary.NativeEndian, &n); err != nil || n > 1<<20 {
		h.t.Fatalf("length %d: %v", n, err)
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(h.out, b); err != nil {
		h.t.Fatal(err)
	}
	return b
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

// keptWatcher is the watcher of keepLocal's requests.
const keptWatcher = "0123456789abcdef0123456789abcdef"

// keptLocal is what keepLocal kept.
type keptLocal struct{ project, task, answered, returned string }

// keepLocal keeps in the store something for every command to read: Asana's project 2001
// with task 1001, a task 1002 that left the cache with a local subtask on it, a local
// project with a task that awaits a reply, and an answered and a returned request.
func keepLocal(t *testing.T, path string) keptLocal {
	t.Helper()
	ctx := audit.WithWho(context.Background(), audit.Who{By: "tui", Tool: "test"})
	st, err := wire.OpenStore(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	id := func(g string, err error) string {
		t.Helper()
		must(err)
		return g
	}
	must(st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "2001", Name: "引っ越し", Members: []asana.Ref{{GID: "me"}}}}, "me"))
	must(st.ReplaceSections(ctx, "2001", []asana.Section{{GID: "3001", Name: "前半"}}))
	in := func(g, name string) asana.Task {
		return asana.Task{GID: g, Name: name, Notes: "Asana の説明", Workspace: &asana.Ref{GID: "w1"},
			Memberships: []asana.Membership{{Project: &asana.Ref{GID: "2001"}, Section: &asana.Ref{GID: "3001"}}}}
	}
	must(st.UpsertTasks(ctx, []asana.Task{in("1003", "棚を測る"), in("1002", "消えるタスク")}))

	uc := wire.UseCases(st)
	past := func() time.Time { return time.Now().Add(-time.Minute) }
	me, ai := uc.WithDesk(desk.ByTUI, t.TempDir()).Desk(past), uc.WithDesk("mcp:x", t.TempDir()).Desk(time.Now)
	var k keptLocal
	k.project = id(me.CreateProject(ctx, desk.NewProject{Name: "手元"}))
	k.task = id(me.CreateTask(ctx, desk.NewTask{ProjectGID: k.project, Name: "調べる", NotesMD: "手元の説明"}))
	id(me.CreateTask(ctx, desk.NewTask{ParentGID: k.task, Name: "手元の子"}))
	id(ai.AddComment(ctx, k.task, "どちらにしますか"))
	id(me.CreateTask(ctx, desk.NewTask{ProjectGID: "2001", SectionGID: "3001", Name: "置いたタスク"}))
	id(me.CreateTask(ctx, desk.NewTask{ParentGID: "1003", Name: "棚の子"}))
	id(ai.AddComment(ctx, "1003", "幅は何cmですか"))
	id(me.CreateTask(ctx, desk.NewTask{ParentGID: "1002", Name: "残った子"}))
	if n, err := st.DeleteGoneTasks(ctx, []string{"1002"}); err != nil || n != 1 {
		t.Fatal(n, err)
	}

	now := time.Now()
	w := agentwatch.Watcher{ID: "w:" + keptWatcher, By: "mcp:x", Takes: true, Via: agentwatch.ViaMCP, Waiting: 1}
	must(st.PutWatcher(ctx, w, now))
	ask := func(question string) string {
		r, err := st.AddAgentRequest(ctx, agentwatch.Request{Watcher: w.ID, Scope: string(usecase.AskScopeTask), TargetGID: k.task,
			TargetName: "調べる", Question: question, AskedBy: desk.ByTUI}, "", now)
		must(err)
		_, err = st.TakeAgentRequest(ctx, r.ID, w.ID, false, now)
		must(err)
		return r.ID
	}
	k.returned = ask("調べて")
	must(st.ReturnAgentRequest(ctx, k.returned, w.ID, "できません", now))
	k.answered = ask("もう一度")
	_, err = st.AnswerAgentRequest(ctx, k.answered, w.ID, "こうしました", now)
	must(err)
	return k
}

type hostMessage struct {
	cmd, args string
	want      []string // each in the answer
}

func (k keptLocal) messages() []hostMessage {
	url := func(s string) string { return `{"url":"https://app.asana.com/` + s + `"}` }
	return []hostMessage{
		{"page", url("0/2001/1003"), []string{`"kept":true,"name":"棚を測る","project":"引っ越し"`, "棚の子", "幅は何cmですか", `"comments_total":1,"awaiting":true`}},
		{"page", url("0/2001/1002"), []string{`"kept":false,"name":"消えるタスク"`, "残った子"}},
		{"page", url("0/0/9999"), []string{`"kept":false,"name":""`, `"subtasks":[]`, `"comments":[]`}},
		{"page", url("0/2001/list"), []string{`"kept":true,"name":"引っ越し"`, `"name":"前半","tasks":[{`, "置いたタスク", `"tasks_total":1`, `"gid":"1003"`, `"anchored_total":1`}},
		{"page", url("0/2999"), []string{`"kept":false`, `"sections":[]`, `"anchored":[]`}},
		{"page", url("0/home"), []string{`{"kind":"none"}`}},
		{"local", "{}", []string{k.project, "手元", "調べる"}},
		{"project", `{"gid":"` + k.project + `"}`, []string{"調べる", `"tasks_total":1`, `"awaiting":true`}},
		{"task", `{"gid":"` + k.task + `"}`, []string{"手元の説明", "手元の子", "どちらにしますか", `"awaiting":true`}},
		{"queue", `{"answers":["` + k.returned + `","` + k.answered + `"]}`, []string{`"replies":2,"approvals":1`, "幅は何cmですか", "どちらにしますか", "牛乳を買う",
			`"id":"` + k.returned + `","end":"returned"`, `"id":"` + k.answered + `","end":"answered"`}},
		{"answer", `{"id":"` + k.answered + `"}`, []string{"もう一度", "こうしました"}},
		{"answer", `{"id":"` + k.returned + `"}`, []string{"調べて", `"reason":"できません"`}},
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
	kept := keepLocal(t, c.dbPath)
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
	for _, m := range kept.messages() {
		got := string(h.askWith(m.cmd, m.args))
		if !strings.Contains(got, `"ok":true`) {
			t.Errorf("%s %s: %s", m.cmd, m.args, got)
		}
		for _, want := range m.want {
			if !strings.Contains(got, want) {
				t.Errorf("%s %s: no %s in %s", m.cmd, m.args, want, got)
			}
		}
		// neither a watcher's id, a folder, the token, SQL nor what is Asana's to show;
		// and no pulls, with GitHub not in use
		for _, no := range []string{keptWatcher, config.DataDir(), filepath.Dir(config.FilePath()), "store.db", "test-pat", "SELECT", "Asana の説明", "pulls"} {
			if strings.Contains(got, no) {
				t.Errorf("%s %s: %q is in %s", m.cmd, m.args, no, got)
			}
		}
	}
	for _, m := range [][2]string{{"answer", `{"id":"req:00000000000000ff"}`}, {"task", `{"gid":"desk:00000000000000ff"}`}, {"project", `{"gid":"desk:00000000000000ff"}`}} {
		if got := string(h.askWith(m[0], m[1])); !strings.HasSuffix(got, `"ok":false,"error":{"code":"not_found"}}`) {
			t.Errorf("%s: %s", m[0], got)
		}
	}
	if err := h.end(); err != nil {
		t.Error(err)
	}
	if got := h.stderr.String(); got != "asagao chrome host: -: unknown_command\nasagao chrome host: answer: not_found\n"+
		"asagao chrome host: task: not_found\nasagao chrome host: project: not_found\n" { // (only the kinds)
		t.Errorf("stderr %q", got)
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

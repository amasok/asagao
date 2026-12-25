package chromehost

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

var testNow = time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)

// fakeStore is a Reader of what a test puts in it.
type fakeStore struct {
	changed  bool
	err      error // of every read but SchemaChanged
	onRead   func()
	lastSync *time.Time
	revs     readmodel.Revs
	replies  int
	counted  int // how many times the replies were read
	list     []readmodel.ApprovalListItem
	requests []agentwatch.Request
	closed   bool

	awaiting  []readmodel.AwaitingReply // in place of replies
	chats     map[string]readmodel.AgentChat
	reads     map[string]app.TaskRead
	anchored  map[string]readmodel.DeskAnchored
	pulls     app.TaskPullsView
	project   *readmodel.ProjectOverview
	sections  []readmodel.SectionView
	local     []readmodel.TaskSummary // what Tasks gives of the desk
	asana     []readmodel.TaskSummary // and of the cache
	summaries []readmodel.DeskAnchorSummary
	projects  []readmodel.ProjectView
	activity  []readmodel.DeskActivity
	asked     []app.TaskList
	deleting  string // the task whose delete is queued
	mine      map[string]readmodel.CommentsMine
}

func (f *fakeStore) CommentsMine(_ context.Context, g string) (readmodel.CommentsMine, error) {
	return f.mine[g], f.err
}

func (f *fakeStore) DeleteQueued(_ context.Context, g string) (bool, error) {
	return g == f.deleting, f.err
}

func (f *fakeStore) AgentChat(_ context.Context, id string) (readmodel.AgentChat, error) {
	if c, ok := f.chats[id]; ok {
		return c, f.err
	}
	return readmodel.AgentChat{}, cmp.Or(f.err, fmt.Errorf("chat: %w", readmodel.ErrNotFound))
}
func (f *fakeStore) Task(_ context.Context, g string) (app.TaskRead, error) {
	if r, ok := f.reads[g]; ok {
		return r, f.err
	}
	return app.TaskRead{}, cmp.Or(f.err, fmt.Errorf("task %s: %w", g, readmodel.ErrNotFound))
}

// Tasks gives those of the filter's gids, of the places asked for: the rest of the filter is
// app.Query's.
func (f *fakeStore) Tasks(_ context.Context, in app.TaskList) ([]readmodel.TaskSummary, error) {
	f.asked = append(f.asked, in)
	var out []readmodel.TaskSummary
	for _, of := range []struct {
		at gid.Place
		ts []readmodel.TaskSummary
	}{{gid.PlaceDesk, f.local}, {gid.PlaceAsana, f.asana}} {
		for _, t := range of.ts {
			if in.Where.Has(of.at) && (in.Filter.GIDs == nil || slices.Contains(in.Filter.GIDs, t.GID)) {
				out = append(out, t)
			}
		}
	}
	return out, f.err
}
func (f *fakeStore) Anchored(_ context.Context, g string, newest int) (readmodel.DeskAnchored, error) {
	a := f.anchored[g]
	a.Comments = a.Comments[max(0, len(a.Comments)-newest):]
	return a, f.err
}
func (f *fakeStore) AnchorSummaries(context.Context) ([]readmodel.DeskAnchorSummary, error) {
	return f.summaries, f.err
}
func (f *fakeStore) Pulls(_ context.Context, g string) (app.TaskPullsView, error) {
	v := f.pulls
	if _, ok := f.reads[g]; !ok {
		v.Pulls = nil
	}
	return v, f.err
}
func (f *fakeStore) Project(context.Context, string) (*readmodel.ProjectOverview, error) {
	if f.project == nil {
		return nil, cmp.Or(f.err, fmt.Errorf("project: %w", readmodel.ErrNotFound))
	}
	return f.project, f.err
}
func (f *fakeStore) ProjectSections(context.Context, string) ([]readmodel.SectionView, error) {
	return f.sections, f.err
}
func (f *fakeStore) DeskProjects(context.Context) ([]readmodel.ProjectView, error) {
	return f.projects, f.err
}
func (f *fakeStore) DeskActivity(_ context.Context, newest int) ([]readmodel.DeskActivity, error) {
	return f.activity[:min(newest, len(f.activity))], f.err
}

func (f *fakeStore) read() error {
	if f.onRead != nil {
		f.onRead()
	}
	return f.err
}
func (f *fakeStore) SchemaChanged(context.Context) (bool, error) { return f.changed, nil }
func (f *fakeStore) Stats(context.Context) (readmodel.Stats, error) {
	return readmodel.Stats{LastSync: f.lastSync}, f.read()
}
func (f *fakeStore) Revs(context.Context) (readmodel.Revs, error) { return f.revs, f.read() }
func (f *fakeStore) AwaitingReplies(context.Context) ([]readmodel.AwaitingReply, error) {
	f.counted++
	if f.awaiting != nil {
		return f.awaiting, f.err
	}
	return make([]readmodel.AwaitingReply, f.replies), f.err
}
func (f *fakeStore) ApprovalList(context.Context) (readmodel.ApprovalList, error) {
	return readmodel.ApprovalList{Approvals: f.list}, f.err
}
func (f *fakeStore) AgentRequests(context.Context) ([]agentwatch.Request, error) {
	return f.requests, f.err
}

func (f *fakeStore) options() Options {
	return Options{
		Open: func(context.Context) (*Store, error) {
			return &Store{Reader: f, ApproveIn: func() (string, error) { return ApproveInWeb, nil }, Close: func() error { f.closed = true; return nil }}, nil
		},
		Version: "1.2.3", Extension: "h", Now: func() time.Time { return testNow },
	}
}

func frame(body string) string {
	b := binary.NativeEndian.AppendUint32(nil, uint32(len(body)))
	return string(b) + body
}

// serve runs the host on in and gives the messages it answered with. Anything else on the
// output fails the test.
func serve(t *testing.T, opt Options, in string) []string {
	t.Helper()
	return serveFrom(t, opt, strings.NewReader(in))
}

// serveOpen is serve with an input that does not end after in: the host must end by itself.
func serveOpen(t *testing.T, opt Options, in string) []string {
	t.Helper()
	r, w := io.Pipe()
	defer w.Close()
	return serveFrom(t, opt, io.MultiReader(strings.NewReader(in), r))
}

func serveFrom(t *testing.T, opt Options, in io.Reader) []string {
	t.Helper()
	var out bytes.Buffer
	if err := Serve(context.Background(), in, &out, opt); err != nil {
		t.Fatal(err)
	}
	var got []string
	for out.Len() > 0 {
		head := out.Next(4)
		if len(head) < 4 {
			t.Fatalf("a length cut short: %q", head)
		}
		n := int(binary.NativeEndian.Uint32(head))
		body := out.Next(n)
		if len(body) != n || !json.Valid(body) {
			t.Fatalf("not a message: %q", body)
		}
		got = append(got, string(body))
	}
	return got
}

// fails is the failure that answers a message of version 1 (as the messages of these tests
// are, but where they say otherwise).
func fails(id int, code string) string {
	return fmt.Sprintf(`{"v":1,"id":%d,"ok":false,"error":{"code":"%s"}}`, id, code)
}

// unread is the failure that answers a message whose version could not be read, or is none
// the host takes: it is in the host's own.
func unread(id int, code string) string {
	return fmt.Sprintf(`{"v":3,"id":%d,"ok":false,"error":{"code":"%s"}}`, id, code)
}

// fails2 is the failure that answers a message of version 2.
func fails2(id int, code string) string {
	return fmt.Sprintf(`{"v":2,"id":%d,"ok":false,"error":{"code":"%s"}}`, id, code)
}

const pollMsg = `{"v":1,"id":7,"lang":"ja","cmd":"poll"}`

func TestServeRefuses(t *testing.T) {
	big := func(n int) string { // a message of n bytes, whole and right but for its size
		s := `{"v":1,"id":7,"lang":"ja","cmd":"poll"`
		return s + strings.Repeat(" ", n-len(s)-1) + "}"
	}
	protocol := func(id int) string {
		return fmt.Sprintf(`{"v":3,"id":%d,"ok":false,"error":{"code":"protocol","supported":3}}`, id)
	}
	for name, tc := range map[string]struct {
		in   string
		want []string
	}{
		"nothing":          {"", nil},
		"length cut":       {frame(pollMsg)[:3], nil},
		"body cut":         {frame(pollMsg)[:20], nil},
		"length only":      {frame(pollMsg)[:4], nil},
		"4 GB":             {"\xff\xff\xff\xff" + pollMsg, []string{unread(0, "too_large")}},
		"one too many":     {frame(big(maxRequest+1)) + frame(pollMsg), []string{unread(0, "too_large")}},
		"empty":            {frame(""), []string{unread(0, "bad_request")}},
		"not JSON":         {frame("{"), []string{unread(0, "bad_request")}},
		"null":             {frame("null"), []string{unread(0, "bad_request")}},
		"array":            {frame("[1]"), []string{unread(0, "bad_request")}},
		"not UTF-8":        {frame(`{"v":1,"id":7,"lang":"ja","cmd":"` + "\xff" + `"}`), []string{unread(0, "bad_request")}},
		"trailing":         {frame(pollMsg + "x"), []string{unread(0, "bad_request")}},
		"two in one":       {frame(pollMsg + pollMsg), []string{unread(0, "bad_request")}},
		"unknown item":     {frame(`{"v":1,"id":7,"lang":"ja","cmd":"poll","x":1}`), []string{fails(7, "bad_request")}},
		"other case":       {frame(`{"v":1,"id":7,"lang":"ja","CMD":"poll"}`), []string{fails(7, "bad_request")}},
		"no lang":          {frame(`{"v":1,"id":7,"cmd":"poll"}`), []string{fails(7, "bad_request")}},
		"other lang":       {frame(`{"v":1,"id":7,"lang":"fr","cmd":"poll"}`), []string{fails(7, "bad_request")}},
		"null lang":        {frame(`{"v":1,"id":7,"lang":null,"cmd":"poll"}`), []string{fails(7, "bad_request")}},
		"no cmd":           {frame(`{"v":1,"id":7,"lang":"ja"}`), []string{fails(7, "bad_request")}},
		"no id":            {frame(`{"v":1,"lang":"ja","cmd":"poll"}`), []string{fails(0, "bad_request")}},
		"negative id":      {frame(`{"v":1,"id":-1,"lang":"ja","cmd":"poll"}`), []string{fails(0, "bad_request")}},
		"id 2^53":          {frame(`{"v":1,"id":9007199254740992,"lang":"ja","cmd":"poll"}`), []string{fails(0, "bad_request")}},
		"id 1.5":           {frame(`{"v":1,"id":1.5,"lang":"ja","cmd":"poll"}`), []string{fails(0, "bad_request")}},
		"id text":          {frame(`{"v":1,"id":"7","lang":"ja","cmd":"poll"}`), []string{fails(0, "bad_request")}},
		"no v":             {frame(`{"id":7,"lang":"ja","cmd":"poll"}`), []string{unread(7, "bad_request")}},
		"v text":           {frame(`{"v":"1","id":7,"lang":"ja","cmd":"poll"}`), []string{unread(7, "bad_request")}},
		"v 4 first":        {frame(`{"v":4,"id":7,"new":[1]}`), []string{protocol(7)}},
		"v 0":              {frame(`{"v":0,"id":7,"lang":"ja","cmd":"poll"}`), []string{protocol(7)}},
		"v 1.0":            {frame(`{"v":1.0,"id":7,"lang":"ja","cmd":"poll"}`), []string{unread(7, "bad_request")}},
		"v 2 unknown item": {frame(`{"v":2,"id":7,"lang":"ja","cmd":"poll","x":1}`), []string{fails2(7, "bad_request")}},
		"v huge":           {frame(`{"v":99999999999999999999999,"id":7}`), []string{protocol(7)}},
		"unknown command":  {frame(`{"v":1,"id":7,"lang":"ja","cmd":"Poll"}`), []string{fails(7, "unknown_command")}},
		"empty command":    {frame(`{"v":1,"id":7,"lang":"ja","cmd":""}`), []string{fails(7, "unknown_command")}},
		"arguments":        {frame(`{"v":1,"id":7,"lang":"ja","cmd":"poll","args":{"x":1}}`), []string{fails(7, "bad_request")}},
		"arguments null":   {frame(`{"v":1,"id":7,"lang":"ja","cmd":"hello","args":null}`), []string{fails(7, "bad_request")}},
		"goes on after it": {frame("{") + frame(`{"v":1,"id":8,"lang":"ja","cmd":"x"}`), []string{unread(0, "bad_request"), fails(8, "unknown_command")}},
	} {
		t.Run(name, func(t *testing.T) {
			got := serve(t, (&fakeStore{}).options(), tc.in)
			if fmt.Sprint(got) != fmt.Sprint(tc.want) {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
	if got := serve(t, (&fakeStore{}).options(), frame(big(maxRequest))); len(got) != 1 || !strings.Contains(got[0], `"ok":true`) {
		t.Errorf("a message of the longest size: %s", got)
	}
}

// A length of 4 GB takes no room for it.
func TestReadMessageTooLargeReadsNothing(t *testing.T) {
	r := strings.NewReader("\xff\xff\xff\xffabc")
	if _, err := readMessage(r); !errors.Is(err, errTooLarge) || r.Len() != 3 {
		t.Fatalf("%v, %d left", err, r.Len())
	}
}

func TestWriteMessageLimit(t *testing.T) {
	var b bytes.Buffer
	if err := writeMessage(&b, strings.Repeat("<", maxResponse-2)); err != nil || b.Len() != maxResponse+4 {
		t.Fatalf("%v, %d", err, b.Len())
	}
	b.Reset()
	if err := writeMessage(&b, strings.Repeat("<", maxResponse-1)); !errors.Is(err, errTooLarge) || b.Len() != 0 {
		t.Fatalf("%v, wrote %d", err, b.Len())
	}
	h := &host{}
	if err := h.write(&b, "poll", response{V: 1, ID: 9, OK: true, Data: strings.Repeat("a", maxResponse)}); err != nil {
		t.Fatal(err)
	}
	if got := b.String()[4:]; got != fails(9, "too_large") {
		t.Fatal(got)
	}
}

// commands are all there are, and only the last may write.
func TestCommands(t *testing.T) {
	var got []string
	for _, c := range commands {
		got = append(got, fmt.Sprint(c.name, " ", c.writes))
	}
	want := []string{"hello false", "poll false", "page false", "local false", "project false", "task false", "queue false", "answer false", "pull_task true", "add_comment true"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("commands = %v, want %v", got, want)
	}
}

// An extension of the version before (design.md 7 of chrome-inline) goes on: it is answered
// in its own version, which is the only one it takes, also when a command fails and in one
// process with messages of the other. What version 2 added is not there for it.
func TestAnswersInTheVersionAsked(t *testing.T) {
	list := "https://app.asana.com/0/" + sampleProject + "/list"
	ask := func(v int, id int, cmd, args string) string {
		if args != "" {
			args = `,"args":` + args
		}
		return frame(fmt.Sprintf(`{"v":%d,"id":%d,"lang":"ja","cmd":"%s"%s}`, v, id, cmd, args))
	}
	of := `{"url":"` + list + `","of":"project"}`
	got := serve(t, sampleStore().options(), ask(1, 1, "hello", "")+ask(2, 2, "hello", "")+ask(1, 3, "nope", "")+ask(2, 4, "nope", "")+
		ask(1, 5, "page", urlArgs(list))+ask(2, 6, "page", urlArgs(list))+ask(1, 7, "page", of)+ask(2, 8, "page", of)+ask(4, 9, "hello", "")+ask(1, 10, "poll", ""))
	if len(got) != 10 {
		t.Fatalf("%d answers: %s", len(got), got)
	}
	for i, want := range []string{
		`{"v":1,"id":1,"ok":true,`, `{"v":2,"id":2,"ok":true,`,
		`{"v":1,"id":3,"ok":false,"error":{"code":"unknown_command"}}`, `{"v":2,"id":4,"ok":false,"error":{"code":"unknown_command"}}`,
		`{"v":1,"id":5,"ok":true,"data":{"kind":"project"`, `{"v":2,"id":6,"ok":true,"data":{"kind":"project"`,
		`{"v":1,"id":7,"ok":false,"error":{"code":"bad_request"}}`, `{"v":2,"id":8,"ok":true,"data":{"kind":"project"`,
		`{"v":3,"id":9,"ok":false,"error":{"code":"protocol","supported":3}}`, `{"v":1,"id":10,"ok":true,`,
	} {
		if !strings.HasPrefix(got[i], want) {
			t.Errorf("answer %d: %s\nwant %s…", i+1, got[i], want)
		}
	}
	// but for the version, the two are answered the same
	if a, b := got[4], strings.Replace(strings.Replace(got[5], `"v":2`, `"v":1`, 1), `"id":6`, `"id":5`, 1); a != b {
		t.Errorf("version 1: %s\nversion 2: %s", a, b)
	}
}

func TestHello(t *testing.T) {
	f := &fakeStore{}
	msg := frame(`{"v":1,"id":1,"lang":"en","cmd":"hello","args":{}}`)
	want := `{"v":1,"id":1,"ok":true,"data":{"version":"1.2.3","extension":"h","approval":"web"}}`
	if got := serve(t, f.options(), msg); len(got) != 1 || got[0] != want {
		t.Errorf("%s", got)
	}
	if !f.closed {
		t.Error("the store was left open")
	}
	at := testNow
	f.lastSync = &at
	if got := serve(t, f.options(), msg); !strings.Contains(got[0], `"last_sync":"2026-12-24T09:00:00Z"`) {
		t.Errorf("%s", got)
	}
}

// The kinds of failure: only the code is told, on the output and in the log.
func TestFailuresTellOnlyTheCode(t *testing.T) {
	secret := errors.New("SELECT /Users/someone/store.db")
	busy := errors.New("locked")
	for want, err := range map[Code]error{
		CodeInternal:  secret,
		CodeBadConfig: CodeBadConfig,
		CodeNoStore:   &fs.PathError{Op: "stat", Path: "/Users/someone", Err: fs.ErrNotExist},
		CodeOldStore:  fmt.Errorf("open /Users/someone: %w", readmodel.ErrOlderSchema),
		CodeBusy:      fmt.Errorf("/Users/someone: %w", busy),
	} {
		var log bytes.Buffer
		opened := 0
		opt := Options{Log: &log, Now: time.Now, Busy: func(e error) bool { return errors.Is(e, busy) },
			Open: func(context.Context) (*Store, error) { opened++; return nil, err }}
		got := serve(t, opt, frame(pollMsg)+frame(pollMsg))
		if len(got) != 2 || got[0] != fails(7, string(want)) || opened != 2 {
			t.Errorf("%s: %s, opened %d times", want, got, opened)
		}
		if line := fmt.Sprintf("asagao chrome host: poll: %s\n", want); log.String() != line+line {
			t.Errorf("log: %q", log.String())
		}
	}
	var log bytes.Buffer
	opt := (&fakeStore{}).options()
	opt.Log = &log
	serve(t, opt, frame(`{"v":1,"id":7,"lang":"ja","cmd":"the user's words"}`))
	if log.String() != "asagao chrome host: -: unknown_command\n" {
		t.Errorf("log: %q", log.String())
	}
}

// A store newer than this asagao ends the host, whether found when opened, before a command
// or by a read that failed.
func TestNewStoreEnds(t *testing.T) {
	two := frame(pollMsg) + frame(pollMsg)
	opt := Options{Now: time.Now, Open: func(context.Context) (*Store, error) { return nil, readmodel.ErrNewerSchema }}
	if got := serve(t, opt, two); len(got) != 1 || got[0] != fails(7, "new_store") {
		t.Errorf("opened: %s", got)
	}
	f := &fakeStore{}
	f.onRead = func() { f.changed = true } // migrated while the first is answered
	if got := serve(t, f.options(), two+two); len(got) != 2 || !strings.Contains(got[0], `"ok":true`) || got[1] != fails(7, "new_store") {
		t.Errorf("before a command: %s", got)
	}
	f = &fakeStore{err: errors.New("no such column")}
	f.onRead = func() { f.changed = true }
	if got := serve(t, f.options(), two); len(got) != 1 || got[0] != fails(7, "new_store") {
		t.Errorf("a read that failed: %s", got)
	}
}

// A panic is one failure of its kind, with nothing of it told, and the host goes on.
func TestPanicIsInternal(t *testing.T) {
	var log bytes.Buffer
	f := &fakeStore{}
	f.onRead = func() { f.onRead = nil; panic("/Users/someone") }
	opt := f.options()
	opt.Log = &log
	got := serve(t, opt, frame(pollMsg)+frame(pollMsg))
	if len(got) != 2 || got[0] != fails(7, "internal") || !strings.Contains(got[1], `"ok":true`) {
		t.Errorf("%s", got)
	}
	if log.String() != "asagao chrome host: poll: internal\n" {
		t.Errorf("log: %q", log.String())
	}
}

// The output ends: the host does, with an error of no details.
func TestServeOutputClosed(t *testing.T) {
	r, w := io.Pipe()
	r.Close()
	if err := Serve(context.Background(), strings.NewReader(frame(pollMsg)), w, (&fakeStore{}).options()); err == nil {
		t.Error("no error")
	}
}

type polled struct {
	Data struct {
		Rev  string
		Turn turn
	}
}

func pollOnce(t *testing.T, h *host) polled {
	t.Helper()
	_, res := h.answer(context.Background(), []byte(pollMsg))
	b, err := json.Marshal(res)
	if err != nil || !res.OK {
		t.Fatalf("%s %v", b, err)
	}
	if strings.Contains(string(b), "w:") {
		t.Fatalf("a watcher's id is in %s", b)
	}
	var p polled
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func apv(id string, state approval.State, sealed bool) readmodel.ApprovalListItem {
	return readmodel.ApprovalListItem{ApprovalItem: readmodel.ApprovalItem{ID: id, State: state, Sealed: sealed}}
}

func TestPollTurn(t *testing.T) {
	req := func(id string, st agentwatch.RequestState, closed time.Time) agentwatch.Request {
		return agentwatch.Request{ID: id, Watcher: "w:" + strings.Repeat("a", 32), State: st, ExpiresAt: testNow.Add(time.Minute), ClosedAt: closed}
	}
	seen := req("req:seen", agentwatch.Answered, testNow)
	seen.SeenAt = testNow
	f := &fakeStore{replies: 2,
		list: []readmodel.ApprovalListItem{apv("a", approval.StateAwaiting, true), apv("b", approval.StateHeld, true), apv("c", approval.StateFailed, true),
			apv("d", approval.StateAwaiting, false), apv("e", approval.StateSending, true), apv("f", approval.StateBuildFailed, true)},
		requests: []agentwatch.Request{req("req:open", agentwatch.Waiting, time.Time{}), req("req:taken", agentwatch.Taken, time.Time{}),
			req("req:cancelled", agentwatch.Cancelled, testNow), seen,
			req("req:returned", agentwatch.Returned, testNow.Add(-time.Hour)), req("req:answered", agentwatch.Answered, testNow),
			req("req:expired", agentwatch.Expired, time.Time{})}}
	p := pollOnce(t, &host{opt: f.options()})
	want := `{2 3 [{req:expired expired 2026-12-24T09:01:00Z} {req:answered answered 2026-12-24T09:00:00Z} {req:returned returned 2026-12-24T08:00:00Z}] false}`
	if got := fmt.Sprint(p.Data.Turn); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if p = pollOnce(t, &host{opt: (&fakeStore{}).options()}); p.Data.Turn.Answers == nil {
		t.Error("answers is null when there are none")
	}
}

// Over 500 ends, the newest 500 are given.
func TestPollAnswersCut(t *testing.T) {
	f := &fakeStore{}
	for i := range maxAnswers {
		f.requests = append(f.requests, agentwatch.Request{ID: fmt.Sprintf("req:%016x", i), State: agentwatch.Answered, ClosedAt: testNow.Add(time.Duration(i) * time.Second)})
	}
	if p := pollOnce(t, &host{opt: f.options()}); len(p.Data.Turn.Answers) != maxAnswers || p.Data.Turn.AnswersCut {
		t.Fatalf("%d, cut %v", len(p.Data.Turn.Answers), p.Data.Turn.AnswersCut)
	}
	f.requests = append(f.requests, agentwatch.Request{ID: "req:oldest", State: agentwatch.Answered, ClosedAt: testNow.Add(-time.Hour)})
	p := pollOnce(t, &host{opt: f.options()})
	if len(p.Data.Turn.Answers) != maxAnswers || !p.Data.Turn.AnswersCut {
		t.Fatalf("%d, cut %v", len(p.Data.Turn.Answers), p.Data.Turn.AnswersCut)
	}
	for _, a := range p.Data.Turn.Answers {
		if a.ID == "req:oldest" {
			t.Error("the oldest was kept")
		}
	}
}

// rev changes with each thing it is made of, and with nothing else.
func TestPollRev(t *testing.T) {
	f := &fakeStore{list: []readmodel.ApprovalListItem{apv("a", approval.StateAwaiting, false)},
		requests: []agentwatch.Request{{ID: "req:1", State: agentwatch.Waiting}}}
	h := &host{opt: f.options()}
	last := pollOnce(t, h).Data.Rev
	if again := pollOnce(t, &host{opt: f.options()}).Data.Rev; again != last {
		t.Error("another host gives another rev for the same store")
	}
	f.revs.AsanaMine, f.revs.AsanaStart = true, 5 // (this process's own, not the store's)
	if again := pollOnce(t, h).Data.Rev; again != last {
		t.Error("the rev follows whose the revisions are")
	}
	for name, change := range map[string]func(){
		"desk":           func() { f.revs.Desk++ },
		"asana":          func() { f.revs.Asana++ },
		"sealed":         func() { f.list[0].Sealed = true },
		"approval state": func() { f.list[0].State = approval.StateHeld },
		"approval":       func() { f.list = append(f.list, apv("b", approval.StateAwaiting, true)) },
		"request state":  func() { f.requests[0].State = agentwatch.Answered },
		"request":        func() { f.requests = append(f.requests, agentwatch.Request{ID: "req:2", State: agentwatch.Waiting}) },
	} {
		change()
		got := pollOnce(t, h).Data.Rev
		if got == last {
			t.Errorf("%s: the rev stayed", name)
		}
		last = got
	}
	f.requests[0].SeenAt = testNow
	if pollOnce(t, h).Data.Rev == last {
		t.Error("seen: the rev stayed")
	}
}

// The replies are counted again when the rev changed or 60 seconds passed.
func TestPollCountsRepliesAgain(t *testing.T) {
	f := &fakeStore{replies: 1}
	now := testNow
	opt := f.options()
	opt.Now = func() time.Time { return now }
	h := &host{opt: opt}
	step := func(name string, counted, replies int) {
		t.Helper()
		if p := pollOnce(t, h); f.counted != counted || p.Data.Turn.Replies != replies {
			t.Errorf("%s: counted %d times, %d replies", name, f.counted, p.Data.Turn.Replies)
		}
	}
	step("first", 1, 1)
	f.replies = 2
	now = now.Add(59 * time.Second)
	step("the same rev", 1, 1)
	now = now.Add(time.Second)
	step("60 seconds", 2, 2)
	f.replies, f.revs.Desk = 3, 1
	step("another rev", 3, 3)
	f.replies = 4
	now = now.Add(-time.Hour)
	step("the clock set back", 4, 4)
}

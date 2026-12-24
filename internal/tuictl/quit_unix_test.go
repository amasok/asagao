//go:build unix

package tuictl

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amasok/asagao/internal/testsupport/poll"
)

// Asking a TUI to end over its socket (quit_unix.go; openspec tui-quit design.md 6 章).

// dropHeld closes the connections answered closing when the test ends, as the end of the
// process would (these TUIs run in the test's own).
func dropHeld(t *testing.T) {
	t.Cleanup(func() {
		heldConns.mu.Lock()
		defer heldConns.mu.Unlock()
		for _, c := range heldConns.cs {
			c.Close()
		}
		heldConns.cs = nil
	})
}

// listenQuit is a TUI's socket in this process, which takes quit.
func listenQuit(t *testing.T, dir string, in Info, activity string, quit func(*QuitAsk)) *Listener {
	t.Helper()
	dropHeld(t)
	l, err := Listen(Options{Dir: dir, Info: in, Version: "0.22.0", Activity: func() string { return activity }, Quit: quit,
		Deliver: func(_ Request, _ time.Time, reply chan<- string) { reply <- StateOpened }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	return l
}

// quitOnly is a TUI that takes quits (askQuit) without a socket, for a bubble of synctest.
func quitOnly(activity string, quit func(*QuitAsk)) *Listener {
	return &Listener{o: Options{Activity: func() string { return activity }, Quit: quit},
		quitting: make(chan struct{}, 1), quit: make(chan struct{})}
}

func quitLine(until time.Duration) []byte {
	return encode(Request{V: 1, Op: OpQuit, Until: time.Now().Add(until).UnixMilli()})
}

func TestStatusAndQuitOverTheSocket(t *testing.T) {
	dir := shortDir(t)
	var asked atomic.Int32
	l := listenQuit(t, dir, testInfo(""), ActivityBusy, func(q *QuitAsk) { asked.Add(1); q.Answer(ReasonBusy) })
	if got := raw(t, l.Path(), []byte(`{"v":1,"op":"status"}`)); got != `{"version":"0.22.0","activity":"busy"}` {
		t.Errorf("status: %s", got)
	}
	if got := raw(t, l.Path(), quitLine(time.Second)); got != `{"state":"kept","reason":"busy"}` {
		t.Errorf("quit: %s", got)
	}
	for _, b := range []string{`{"v":1,"op":"quit"}`, string(quitLine(time.Minute)), `{"v":1,"op":"status","task":"1"}`} {
		if got := raw(t, l.Path(), []byte(b)); got != `{"error":"bad request"}` {
			t.Errorf("%s: %s", b, got)
		}
	}
	// not counted as opens, however many
	for range MaxOpensPerMinute + 5 {
		taken(t, l)
		raw(t, l.Path(), quitLine(time.Second))
	}
	taken(t, l)
	r := Running{Path: l.Path(), Info: testInfo("")}
	if k := Send(r, openReq()); k != KindOpened {
		t.Errorf("open after the quits: %s", k)
	}
	if out := Quit(r); out.State != StateKept || out.Reason != ReasonBusy || out.TUI.Info.PID != os.Getpid() {
		t.Errorf("Quit: %+v", out)
	}
	if n := asked.Load(); n != MaxOpensPerMinute+7 {
		t.Errorf("the TUI was asked %d times", n)
	}
}

func TestQuitOffIsNotHandedOver(t *testing.T) {
	in := testInfo("")
	in.Accepts = false
	l := listenQuit(t, shortDir(t), in, ActivityIdle, func(*QuitAsk) { t.Error("handed to the TUI") })
	if got := raw(t, l.Path(), quitLine(time.Second)); got != `{"state":"kept","reason":"off"}` {
		t.Errorf("quit: %s", got)
	}
	if got := raw(t, l.Path(), []byte(`{"v":1,"op":"status"}`)); !strings.Contains(got, `"idle"`) {
		t.Errorf("status: %s", got)
	}
}

// A TUI that does not take the request in time never ends for it, and the reason is what it
// said it was doing last.
func TestQuitLateIsNeverClaimed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for activity, reason := range map[string]string{ActivityWriting: ReasonWriting, ActivityIdle: ReasonNotAnswering, "": ReasonNotAnswering} {
			asks := make(chan *QuitAsk, 1)
			l := quitOnly(activity, func(q *QuitAsk) { asks <- q })
			start := time.Now()
			if state, why := l.askQuit(start.Add(QuitFuture)); state != StateKept || why != reason {
				t.Errorf("%q: %s %s", activity, state, why)
			}
			if d := time.Since(start); d != QueueWait {
				t.Errorf("%q: answered after %v", activity, d)
			}
			if (<-asks).Claim() {
				t.Errorf("%q: claimed after the answer", activity)
			}
		}
	})
}

// While the TUI's loop stops, requests do not pile up; an open does not take their place,
// nor they the open's.
func TestQuitWhileTheLoopStops(t *testing.T) {
	setVar(t, &QueueWait, 50*time.Millisecond)
	block, handed := make(chan struct{}), atomic.Int32{}
	var last atomic.Pointer[QuitAsk]
	l := listenQuit(t, shortDir(t), testInfo(""), ActivityWriting, func(q *QuitAsk) { handed.Add(1); last.Store(q); <-block })
	r := Running{Path: l.Path(), Info: testInfo("")}
	Quit(r)
	before := runtime.NumGoroutine()
	for i := range 20 {
		if out := Quit(r); out.Reason != ReasonWriting {
			t.Fatalf("%+v", out)
		}
		if i >= 5 { // (the limit of opens)
			continue
		}
		if k := Send(r, openReq()); k != KindOpened {
			t.Fatalf("open: %s", k)
		}
	}
	if handed.Load() != 1 {
		t.Errorf("handed %d", handed.Load())
	}
	poll.Until(t, fmt.Sprintf("as many goroutines as before (%d), or 3 more", before), func() bool {
		return runtime.NumGoroutine() <= before+3
	})
	close(block)
	if last.Load().Claim() {
		t.Error("claimed when the loop went on")
	}
	for i := 0; ; i++ { // taken again once the loop goes on
		Quit(r)
		if handed.Load() > 1 {
			break
		}
		if i > 100 {
			t.Fatal("no quit is handed over any more")
		}
	}
}

func TestQuitAndOpenAtOnce(t *testing.T) {
	setVar(t, &QuitEvery, 0)
	l := listenQuit(t, shortDir(t), testInfo(""), ActivityIdle, func(q *QuitAsk) { q.Answer(ReasonRecentInput) })
	r := Running{Path: l.Path(), Info: testInfo("")}
	for range 50 {
		var wg sync.WaitGroup
		wg.Go(func() {
			if out := Quit(r); out.Reason != ReasonRecentInput {
				t.Errorf("quit: %+v", out)
			}
		})
		if k := Send(r, openReq()); k != KindOpened {
			t.Errorf("open: %s", k)
		}
		wg.Wait()
		poll.Until(t, "the slots of the answers are free", func() bool { return len(l.conns) == 0 })
		taken(t, l)
		l.mu.Lock()
		l.opens = nil // (not the limit of opens)
		l.mu.Unlock()
	}
}

// Timing out and claiming at the same moment: closing when it was claimed, and only then.
func TestQuitClaimAgainstTheTimeout(t *testing.T) {
	setVar(t, &QuitEvery, 0)
	synctest.Test(t, func(t *testing.T) {
		l := quitOnly(ActivityIdle, func(q *QuitAsk) {
			time.Sleep(QueueWait) // (by the bubble's clock: the timeout is at the same time)
			q.Claim()
		})
		claimed := 0
		for i := range 1000 {
			state, _ := l.askQuit(time.Now().Add(QuitFuture))
			synctest.Wait()
			l.quitMu.Lock()
			how, _ := l.asking.result()
			l.asking = nil // (else the next is told that the TUI ends already)
			l.quitMu.Unlock()
			if (how == askTaken) != (state == StateClosing) {
				t.Fatalf("%d: ended as %d, answered %s", i, how, state)
			}
			if how == askTaken {
				claimed++
			}
		}
		t.Logf("claimed %d times", claimed)
	})
}

// Asking without end: the TUI is handed QuitBurst, then one every QuitEvery, and whoever
// asks meanwhile still gets the TUI's own answer in time.
func TestQuitWithoutEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var handed atomic.Int32
		var idle atomic.Bool
		l := quitOnly(ActivityIdle, func(q *QuitAsk) {
			handed.Add(1)
			if !idle.Load() {
				q.Answer(ReasonBusy)
				return
			}
			q.Claim()
		})
		stop := make(chan struct{})
		var wg sync.WaitGroup
		for _, until := range []time.Duration{time.Millisecond, time.Second} { // (one gives up at once each time)
			wg.Go(func() {
				for {
					select {
					case <-stop:
						return
					default:
						l.askQuit(time.Now().Add(until))
					}
				}
			})
		}
		start := time.Now()
		time.Sleep(6 * QuitEvery)
		for range 5 {
			if state, why := l.askQuit(time.Now().Add(time.Second)); state != StateKept || why != ReasonBusy {
				t.Errorf("among the others: %s %s", state, why)
			}
		}
		n, most := int(handed.Load()), QuitBurst+1+int(time.Since(start)/QuitEvery)
		if n < QuitBurst || n > most {
			t.Errorf("handed %d, want %d to %d", n, QuitBurst, most)
		}
		idle.Store(true)
		if state, why := l.askQuit(time.Now().Add(time.Second)); state != StateClosing {
			t.Errorf("kept out: %s %s", state, why)
		}
		close(stop)
		wg.Wait()
	})
}

// What asagao quit does with a busy TUI, a few times over, is not slowed down.
func TestQuitBurstIsNotSlowed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := quitOnly(ActivityBusy, func(q *QuitAsk) { q.Answer(ReasonBusy) })
		start := time.Now()
		for i := range QuitBurst {
			if _, why := l.askQuit(time.Now().Add(time.Second)); why != ReasonBusy {
				t.Fatalf("%d: %s", i, why)
			}
		}
		if d := time.Since(start); d != 0 {
			t.Errorf("the burst took %v", d)
		}
		if _, why := l.askQuit(time.Now().Add(QuitEvery - time.Millisecond)); why != ReasonNotAnswering {
			t.Errorf("past the burst: %s", why)
		}
	})
}

// Two callers at once: the TUI is asked once, and both are told that it ended.
func TestQuitTwoAtOnce(t *testing.T) {
	asks := make(chan *QuitAsk, 2)
	l := listenQuit(t, shortDir(t), testInfo(""), ActivityIdle, func(q *QuitAsk) { asks <- q })
	r := Running{Path: l.Path(), Info: testInfo("")}
	outs := make(chan QuitOutcome, 3)
	quit := func() { outs <- Quit(r) }
	go quit()
	q := <-asks
	go quit()
	poll.Until(t, "the second waits for the same request", func() bool {
		q.mu.Lock()
		defer q.mu.Unlock()
		return q.waiting == 2
	})
	if !q.Claim() {
		t.Fatal("not claimed")
	}
	go quit() // between the claim and the end: the TUI, which is ending, does not look at it
	<-asks
	l.Close()
	heldConns.mu.Lock() // the process ends
	if n := len(heldConns.cs); n != 3 {
		t.Errorf("%d told that it ends", n)
	}
	for _, c := range heldConns.cs {
		c.Close()
	}
	heldConns.mu.Unlock()
	for range 3 {
		if out := <-outs; out.State != StateClosed {
			t.Errorf("%+v", out)
		}
	}
}

// The TUI decided to end, and takes longer than QueueWait for it: whoever asks meanwhile is
// told that it ends, not that it does not answer.
func TestQuitWhileTheTUIEndsSlowly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var claimed atomic.Bool
		l := quitOnly(ActivityIdle, func(q *QuitAsk) {
			if claimed.CompareAndSwap(false, true) && !q.Claim() {
				t.Error("not claimed")
			}
		})
		for i := range 3 {
			if state, why := l.askQuit(time.Now().Add(QuitFuture)); state != StateClosing {
				t.Errorf("%d: %s %s", i, state, why)
			}
		}
	})
}

// One of two callers gives up: it is told that it was not answered, the other that the TUI ends.
func TestQuitOneOfTwoGivesUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		asks := make(chan *QuitAsk, 1)
		l := quitOnly(ActivityIdle, func(q *QuitAsk) { asks <- q })
		other := make(chan string, 1)
		go func() {
			state, _ := l.askQuit(time.Now().Add(QueueWait))
			other <- state
		}()
		q := <-asks
		if state, why := l.askQuit(time.Now().Add(20 * time.Millisecond)); state != StateKept || why != ReasonNotAnswering {
			t.Errorf("the one that gave up: %s %s", state, why)
		}
		if !q.Claim() {
			t.Error("not claimed for the other")
		}
		if state := <-other; state != StateClosing {
			t.Errorf("the other: %s", state)
		}
	})
}

func TestStatusLooksAtTheTUISoOften(t *testing.T) {
	setVar(t, &StatusEvery, time.Minute)
	var looked atomic.Int32
	l, err := Listen(Options{Dir: shortDir(t), Info: testInfo(""), Version: "0.22.0",
		Activity: func() string { looked.Add(1); return ActivityIdle },
		Deliver:  func(Request, time.Time, chan<- string) {}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	status := func() {
		if got := raw(t, l.Path(), []byte(`{"v":1,"op":"status"}`)); got != `{"version":"0.22.0","activity":"idle"}` {
			t.Errorf("status: %s", got)
		}
	}
	for range 20 {
		status()
	}
	if n := looked.Load(); n != 1 {
		t.Errorf("looked %d times", n)
	}
	l.quitMu.Lock()
	l.saidAt = time.Now().Add(-StatusEvery)
	l.quitMu.Unlock()
	if status(); looked.Load() != 2 {
		t.Error("not looked at again")
	}
}

// The user's q while a quit waits: the TUI ends all the same.
func TestQuitWhenTheTUIEndsByItself(t *testing.T) {
	dir := shortDir(t)
	asked := make(chan struct{})
	l := listenQuit(t, dir, testInfo(""), ActivityIdle, func(*QuitAsk) { close(asked) })
	go func() { <-asked; l.Close() }()
	if state, _ := l.askQuit(time.Now().Add(time.Second)); state != StateClosing {
		t.Errorf("state %s", state)
	}
	// an answer that came first is the answer
	for range 100 {
		done := make(chan struct{})
		l2 := &Listener{quitting: make(chan struct{}, 1), quit: done}
		l2.o.Quit = func(q *QuitAsk) { q.Answer(ReasonBusy); close(done) }
		if state, why := l2.askQuit(time.Now().Add(time.Second)); state != StateKept || why != ReasonBusy {
			t.Fatalf("%s %s", state, why)
		}
	}
}

// ---- versions mixed ----

// oldTUI is a socket at path that reads and answers as a TUI of v0.21.0: its fields and
// operations are copied here.
func oldTUI(t *testing.T, path string, in Info) (ops func() []string) {
	t.Helper()
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var mu sync.Mutex
	var got []string
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				var req struct {
					V             int    `json:"v"`
					Op            string `json:"op"`
					From          string `json:"from,omitempty"`
					Task          string `json:"task,omitempty"`
					Project       string `json:"project,omitempty"`
					View          string `json:"view,omitempty"`
					Approval      string `json:"approval,omitempty"`
					Approvals     bool   `json:"approvals,omitempty"`
					ApprovalsLane string `json:"approvals_lane,omitempty"`
				}
				dec := json.NewDecoder(io.LimitReader(c, 4<<10))
				dec.DisallowUnknownFields()
				err := dec.Decode(&req)
				mu.Lock()
				got = append(got, req.Op)
				mu.Unlock()
				switch {
				case err != nil || req.V != 1 || (req.Op != "info" && req.Op != "open"):
					_, _ = io.WriteString(c, `{"error":"bad request"}`+"\n")
				case req.Op == "info":
					_, _ = c.Write(encode(Answer{Info: &in}))
				default:
					_, _ = io.WriteString(c, `{"state":"opened"}`+"\n")
				}
			}()
		}
	}()
	return func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(got) }
}

func TestOldTUI(t *testing.T) {
	dir := shortDir(t)
	in := testInfo("")
	oldTUI(t, filepath.Join(dir, pidSockName(os.Getpid())), in)
	list, err := ListStatus(dir, testStore)
	if err != nil || len(list) != 1 || list[0].Status != (Status{}) {
		t.Fatalf("list %+v %v", list, err)
	}
	if k := Send(list[0].Running, openReq()); k != KindOpened {
		t.Errorf("open: %s", k)
	}
	if out := Quit(list[0].Running); out.State != StateKept || out.Reason != ReasonUnsupported {
		t.Errorf("quit: %+v", out)
	}
	lock, _, err := TryLockName(dir, "prj")
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	oldTUI(t, filepath.Join(dir, nameSockName("prj")), testInfo("prj"))
	if out, err := QuitNamed(dir, "prj", testStore); err != nil || out.Reason != ReasonUnsupported {
		t.Errorf("quit --lane: %+v %v", out, err)
	}
}

// A caller of v0.21.0 reads the answers of a new TUI: it refuses a field it does not know.
func TestOldCaller(t *testing.T) {
	l := listenQuit(t, shortDir(t), testInfo(""), ActivityIdle, func(*QuitAsk) {})
	for req, key := range map[string]string{
		`{"v":1,"op":"info"}`:                         "info",
		`{"v":1,"op":"open","from":"cli","task":"1"}`: "state",
	} {
		got := raw(t, l.Path(), []byte(req))
		var ans struct {
			Info *struct {
				PID         int       `json:"pid"`
				PPID        int       `json:"ppid"`
				Name        string    `json:"name"`
				Accepts     bool      `json:"accepts"`
				Store       string    `json:"store"`
				StartedAt   time.Time `json:"started_at"`
				Folder      string    `json:"folder"`
				LastInputAt time.Time `json:"last_input_at"`
			} `json:"info,omitempty"`
			State string `json:"state,omitempty"`
			Error string `json:"error,omitempty"`
		}
		dec := json.NewDecoder(strings.NewReader(got))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&ans); err != nil || (key == "info") != (ans.Info != nil) || (key == "state") != (ans.State == "opened") {
			t.Errorf("%s: %s (%v)", req, got, err)
		}
	}
}

// What a TUI of a later version adds is skipped; what is not of its form is not shown.
func TestStatusReading(t *testing.T) {
	for body, want := range map[string]Status{
		`{"version":"0.23.0","activity":"idle","screen":{"x":[1]}}`:                {Version: "0.23.0", Activity: "idle"},
		`{"version":"0.23.0","activity":"reading"}`:                                {},
		`{"version":"0.23.0\u001b[2J","activity":"idle"}`:                          {},
		`{"version":"` + strings.Repeat("1", 65) + `","activity":"idle"}`:          {},
		`{"x":"` + strings.Repeat("1", MaxRequest) + `","version":"1","activity":`: {},
		`[]`: {},
		``:   {},
	} {
		dir := shortDir(t)
		in := testInfo("")
		n := atomic.Int32{}
		fakeRaw(t, filepath.Join(dir, pidSockName(os.Getpid())), func() []byte {
			if n.Add(1) == 1 {
				return encode(Answer{Info: &in})
			}
			return []byte(body)
		}, nil, nil)
		if list, err := ListStatus(dir, testStore); err != nil || len(list) != 1 || list[0].Status != want {
			t.Errorf("%.60s: %+v %v", body, list, err)
		}
	}
}

func TestQuitAnotherUIDIsNotAnswered(t *testing.T) {
	old := peerOK
	peerOK = func(int) bool { return false }
	t.Cleanup(func() { peerOK = old }) // (after the listener's Close)
	l := listenQuit(t, shortDir(t), testInfo(""), ActivityIdle, func(*QuitAsk) { t.Error("handed to the TUI") })
	for _, b := range [][]byte{quitLine(time.Second), []byte(`{"v":1,"op":"status"}`)} {
		if got := raw(t, l.Path(), b); got != "" {
			t.Errorf("answered %q", got)
		}
	}
	if out := Quit(Running{Path: l.Path(), Info: testInfo("")}); out.State != StateKept {
		t.Errorf("the caller takes another uid's socket: %+v", out)
	}
}

// ---- the sockets that do not answer ----

func TestListQuitSilent(t *testing.T) {
	dir := shortDir(t)
	mkDeadSock(t, filepath.Join(dir, "999999999.sock"))          // no process: removed, not counted
	mkDeadSock(t, filepath.Join(dir, pidSockName(os.Getppid()))) // a process runs, nobody answers
	mkDeadSock(t, filepath.Join(dir, nameSockName("prj")))       // a lane's is not counted
	other, bad := testInfo(""), testInfo("")
	other.Store = "ffffffffffffffff" // another store's: not counted
	fake(t, filepath.Join(dir, pidSockName(1)), Answer{Info: &other})
	list, silent, err := ListQuit(dir, testStore)
	if err != nil || len(list) != 0 || !slices.Equal(silent, []int{os.Getppid()}) {
		t.Fatalf("list %v silent %v %v", list, silent, err)
	}
	// one of this store whose answer is not to be used
	bad.Folder = "a\nb"
	fake(t, filepath.Join(dir, pidSockName(os.Getpid())), Answer{Info: &bad})
	if _, silent, _ = ListQuit(dir, testStore); len(silent) != 2 {
		t.Errorf("silent %v", silent)
	}
	// a lane whose TUI runs (its lock is held)
	lock, _, err := TryLockName(dir, "prj")
	if err != nil || lock == nil {
		t.Fatal("lock", err)
	}
	defer lock.Release()
	if _, silent, _ = ListQuit(dir, testStore); len(silent) != 3 || !slices.Contains(silent, silentLane) {
		t.Errorf("with a lane: silent %v", silent)
	}
}

// A socket left behind whose pid is someone else's process since is not a TUI of the user's.
func TestListQuitAnothersPID(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may signal every process")
	}
	dir := shortDir(t)
	mkDeadSock(t, filepath.Join(dir, "1.sock"))
	if _, silent, err := ListQuit(dir, testStore); err != nil || len(silent) != 0 {
		t.Errorf("silent %v %v", silent, err)
	}
}

// taken waits until the request handed last has left its place for the next.
func taken(t *testing.T, l *Listener) {
	t.Helper()
	poll.Until(t, "the place of the quit is free", func() bool { return len(l.quitting) == 0 })
}

func TestListQuitMoreThanItReads(t *testing.T) {
	dir := shortDir(t)
	for i := range MaxRead + 1 {
		mkDeadSock(t, filepath.Join(dir, nameSockName(fmt.Sprint("n", i))))
	}
	if _, silent, err := ListQuit(dir, testStore); err != nil || !slices.Equal(silent, []int{0}) {
		t.Errorf("silent %v %v", silent, err)
	}
}

// ---- the end of the process ----

// quitChild is a TUI's process that the tests ask to end.
type quitChild struct {
	Dir, Name string
	Held      bool // after closing, it ends only once its standard input does (stillRuns)
	Never     bool // it does not end (but with the test's process: its standard input does then)
	Fall      bool // it is killed instead of ending by itself
}

const quitChildEnv = "ASAGAO_TEST_QUIT_CHILD"

func TestQuitHelperProcess(t *testing.T) {
	var c quitChild
	if v := os.Getenv(quitChildEnv); v == "" || json.Unmarshal([]byte(v), &c) != nil {
		t.Skip("the process of other tests")
	}
	var lock *NameLock
	if c.Name != "" {
		var err error
		if lock, _, err = TryLockName(c.Dir, c.Name); err != nil || lock == nil {
			t.Fatal("lock", err)
		}
	}
	claimed := make(chan struct{})
	l, err := Listen(Options{Dir: c.Dir, Info: testInfo(c.Name), Lock: lock, Version: "0.22.0",
		Deliver: func(Request, time.Time, chan<- string) {},
		Quit: func(q *QuitAsk) {
			if q.Claim() {
				close(claimed)
			}
		}})
	if err != nil {
		t.Fatal(err)
	}
	asked, over := make(chan struct{}, 64), make(chan struct{}) // (over: the standard input is)
	go func() {
		defer close(over)
		in := bufio.NewReader(os.Stdin)
		for {
			if _, err := in.ReadString('\n'); err != nil {
				return
			}
			asked <- struct{}{}
		}
	}()
	fmt.Println("ready")
	select {
	case <-claimed:
	case <-over: // the test's process is gone
		os.Exit(1)
	}
	if c.Never {
		<-over
	}
	l.Close()
	for held := c.Held; held; {
		select {
		case <-asked:
			runtime.GC() // (the connection answered closing must not be collected)
			fmt.Println("here")
		case <-over:
			held = false
		}
	}
	if c.Fall {
		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
		select {}
	}
	lock.Release()
	os.Exit(0)
}

// runningChild is a quitChild's process, with its standard input and output.
type runningChild struct {
	*exec.Cmd
	in   io.WriteCloser
	pipe *os.File
	out  *bufio.Reader
}

// says waits until the child says want.
func (c *runningChild) says(want string) error {
	if err := c.pipe.SetReadDeadline(time.Now().Add(30 * time.Second)); err != nil {
		return err
	}
	if line, err := c.out.ReadString('\n'); err != nil || line != want+"\n" {
		return fmt.Errorf("the child said %q, want %q: %v", line, want, err)
	}
	return nil
}

// stillRuns waits until a Held child, answered closing, says that it still runs.
func (c *runningChild) stillRuns() error {
	if _, err := io.WriteString(c.in, "?\n"); err != nil {
		return err
	}
	return c.says("here")
}

// startQuitChild starts c, ready to be asked. It is killed when the test ends.
func startQuitChild(t *testing.T, c quitChild) *runningChild {
	t.Helper()
	b, _ := json.Marshal(c)
	cmd := exec.Command(os.Args[0], "-test.run=^TestQuitHelperProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), quitChildEnv+"="+string(b))
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	child := &runningChild{Cmd: cmd, in: in, pipe: out.(*os.File), out: bufio.NewReader(out)}
	if err := child.says("ready"); err != nil {
		t.Fatal(err)
	}
	return child
}

func TestQuitReturnsOnceTheProcessEnded(t *testing.T) {
	for name, fall := range map[string]bool{"ends": false, "falls": true} {
		t.Run(name, func(t *testing.T) {
			dir := shortDir(t)
			setVar(t, &CloseWait, time.Minute) // (the process ends when the test says so)
			child := startQuitChild(t, quitChild{Dir: dir, Name: "prj", Held: true, Fall: fall})
			var out QuitOutcome
			var err error
			returned := make(chan struct{})
			go func() {
				defer close(returned)
				out, err = QuitNamed(dir, "prj", testStore)
			}()
			for range 20 { // (each a collection there, and a way there and back: longer than the end of a connection takes)
				silent := child.stillRuns()
				select {
				case <-returned:
					t.Fatalf("returned before the process ended: %+v %v", out, err)
				default:
				}
				if silent != nil {
					t.Fatal(silent)
				}
			}
			child.in.Close()
			select {
			case <-returned:
			case <-time.After(30 * time.Second):
				t.Fatal("the process ended, and it still waits")
			}
			if err != nil || out.State != StateClosed || out.TUI.Info.PID != child.Process.Pid {
				t.Fatalf("%+v %v", out, err)
			}
			lock, _, err := TryLockName(dir, "prj")
			if err != nil || lock == nil {
				t.Fatalf("the lane is not free: %v", err)
			}
			lock.Release()
		})
	}
}

func TestQuitUnnamedAndNotEnding(t *testing.T) {
	dir := shortDir(t)
	startQuitChild(t, quitChild{Dir: dir})
	list, silent, err := ListQuit(dir, testStore)
	if err != nil || len(list) != 1 || len(silent) != 0 {
		t.Fatalf("%v %v %v", list, silent, err)
	}
	if out := Quit(list[0]); out.State != StateClosed {
		t.Errorf("%+v", out)
	}
	if out := Quit(list[0]); out.State != StateNotRunning {
		t.Errorf("asked after it ended: %+v", out)
	}
	setVar(t, &CloseWait, 200*time.Millisecond)
	startQuitChild(t, quitChild{Dir: dir, Name: "prj", Never: true})
	if out, _ := QuitNamed(dir, "prj", testStore); out.State != StateClosing {
		t.Errorf("one that does not end: %+v", out)
	}
}

// waitStopped waits until the child pid, sent SIGSTOP, has stopped.
func waitStopped(t *testing.T, pid int) {
	t.Helper()
	for {
		var ws syscall.WaitStatus
		_, err := syscall.Wait4(pid, &ws, syscall.WUNTRACED, nil)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil || ws.Exited() || ws.Signaled() { // (Stopped is false for SIGSTOP on macOS)
			t.Fatalf("not stopped: %v %v", ws, err)
		}
		return
	}
}

// A stopped process: kept, and once it goes on, it does not end for what was asked.
func TestQuitStoppedProcess(t *testing.T) {
	dir := shortDir(t)
	stopped := startQuitChild(t, quitChild{Dir: dir})
	list, _, _ := ListQuit(dir, testStore)
	if len(list) != 1 {
		t.Fatal("not listed")
	}
	if err := stopped.Process.Signal(syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	waitStopped(t, stopped.Process.Pid)
	startQuitChild(t, quitChild{Dir: dir})
	all, silent, err := ListQuit(dir, testStore)
	if err != nil || len(all) != 1 || !slices.Equal(silent, []int{stopped.Process.Pid}) {
		t.Fatalf("list %v silent %v %v", all, silent, err)
	}
	if _, out := ChooseQuit(all, silent, 0); out.Reason != ReasonAmbiguous {
		t.Errorf("one stopped, one running: %+v", out)
	}
	if out := Quit(list[0]); out.State != StateKept || out.Reason != ReasonNotAnswering {
		t.Errorf("stopped: %+v", out)
	}
	// a request like it, accepted after it, from a caller that stays to read what comes of it
	c, err := net.Dial("unix", list[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Write(quitLine(-time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if err := stopped.Process.Signal(syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(20 * time.Second))
	if got, err := io.ReadAll(c); err != nil || !strings.Contains(string(got), `"state":"kept"`) {
		t.Errorf("once it goes on: %q %v", got, err)
	}
	if all, _, _ := ListQuit(dir, testStore); len(all) != 2 {
		t.Errorf("it ended after the caller had gone: %v", all)
	}
}

func TestQuitNamedNotRunning(t *testing.T) {
	dir := shortDir(t)
	setVar(t, &NotAnsweringEvery, time.Millisecond)
	if out, err := QuitNamed(dir, "prj", testStore); err != nil || out.State != StateNotRunning {
		t.Errorf("none: %+v %v", out, err)
	}
	if _, err := QuitNamed(dir, "a/b", testStore); err == nil {
		t.Error("a bad lane is taken")
	}
	lock, _, err := TryLockName(dir, "prj")
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	if out, _ := QuitNamed(dir, "prj", testStore); out.State != StateKept || out.Reason != ReasonNotAnswering {
		t.Errorf("the lane is held, no socket: %+v", out)
	}
	// another lane, another store: not asked
	opens := atomic.Int32{}
	other := testInfo("other")
	fakeRaw(t, filepath.Join(dir, nameSockName("prj")), infoBody(other), &opens, nil)
	if out, _ := QuitNamed(dir, "prj", testStore); out.State != StateNotRunning || opens.Load() != 1 {
		t.Errorf("another lane answers: %+v, %d connections", out, opens.Load())
	}
	// two that answer as the lane: neither
	var paths []string
	for range 2 {
		paths = append(paths, fakeRaw(t, filepath.Join(shortDir(t), nameSockName("prj")), infoBody(testInfo("prj")), nil, nil))
	}
	if out := quitNamedAt(dir, paths, "prj", testStore); out.State != StateKept || out.Reason != ReasonAmbiguous || out.TUI != nil {
		t.Errorf("two: %+v", out)
	}
}

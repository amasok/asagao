//go:build unix

package cli

import (
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/tui"
	"github.com/amasok/asagao/internal/tuictl"
)

// asagao quit (Issue #368, openspec tui-quit design.md 2・4 章), against TUIs faked in this
// process. The one that ends is the TUI itself: quit_tui_test.go.

// quitTUI is a TUI's socket in this process: quit is what it does with a request to end.
func quitTUI(t *testing.T, dir, store, name string, accepts bool, quit func(*tuictl.QuitAsk)) {
	t.Helper()
	var lock *tuictl.NameLock
	if name != "" {
		var err error
		if lock, _, err = tuictl.TryLockName(dir, name); err != nil || lock == nil {
			t.Fatalf("lock %s: %v", name, err)
		}
	}
	ln, err := tuictl.Listen(tuictl.Options{Dir: dir, Lock: lock, Version: "0.22.0", Activity: func() string { return "" }, Quit: quit,
		Info: tuictl.Info{PID: os.Getpid(), PPID: os.Getppid(), Name: name, Accepts: accepts, Store: store,
			StartedAt: time.Now().Add(-time.Hour).Truncate(time.Second), Folder: "/"},
		Deliver: func(_ tuictl.Request, _ time.Time, reply chan<- string) { reply <- tuictl.StateOpened }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close(); lock.Release() })
}

func setFor[T any](t *testing.T, p *T, v T) {
	t.Helper()
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

func answer(reason string) func(*tuictl.QuitAsk) {
	return func(q *tuictl.QuitAsk) { q.Answer(reason) }
}

func TestQuitResults(t *testing.T) {
	pid := strconv.Itoa(os.Getpid())
	setFor(t, &tuictl.CloseWait, 100*time.Millisecond)
	setFor(t, &tuictl.QueueWait, 100*time.Millisecond)
	setFor(t, &quitAgainFor, 0)
	claim := func(q *tuictl.QuitAsk) { q.Claim() }
	for name, c := range map[string]struct {
		lane string // the TUI's ("-": there is none)
		off  bool
		quit func(*tuictl.QuitAsk)
		args []string
		code int
		json string // but for v
		said string
	}{
		"writing": {lane: "prj-a", quit: answer("writing"), args: []string{"--lane", "prj-a"}, code: 2,
			json: `"state":"kept","reason":"writing","pid":` + pid + `,"lane":"prj-a"`, said: "asagao (prj-a, pid " + pid + ") を残しました: 書きかけがあります"},
		"busy": {quit: answer("busy"), code: 2,
			json: `"state":"kept","reason":"busy","pid":` + pid + `,"lane":""`, said: "asagao (pid " + pid + ", /) を残しました: 処理中のものがあります"},
		"recent input": {quit: answer("recent_input"), args: []string{"--to", pid}, code: 2,
			json: `"state":"kept","reason":"recent_input","pid":` + pid + `,"lane":""`, said: "たった今キーが押されました"},
		"off": {off: true, quit: claim, code: 2,
			json: `"state":"kept","reason":"off","pid":` + pid + `,"lane":""`, said: "remote_open = false"},
		"off, by its lane": {lane: "prj-a", off: true, quit: claim, args: []string{"--lane", "prj-a"}, code: 2,
			json: `"state":"kept","reason":"off","pid":` + pid + `,"lane":"prj-a"`, said: "remote_open = false"},
		"no answer": {quit: func(*tuictl.QuitAsk) {}, code: 2,
			json: `"state":"kept","reason":"not_answering","pid":` + pid + `,"lane":""`, said: "答えません"},
		"of an earlier version": {lane: "prj-a", args: []string{"--lane", "prj-a"}, code: 2,
			json: `"state":"kept","reason":"unsupported","pid":` + pid + `,"lane":"prj-a"`, said: "前の版の TUI"},
		"closing": {lane: "prj-a", quit: claim, args: []string{"--lane", "prj-a"}, code: 2,
			json: `"state":"closing","pid":` + pid + `,"lane":"prj-a"`, said: "asagao (prj-a, pid " + pid + ") は終わると答えましたが、まだ動いています"},
		"none": {lane: "-", code: 3, json: `"state":"not_running","lane":""`, said: "レーンの無い asagao の TUI は動いていません"},
		"none of the lane": {quit: claim, args: []string{"--lane", "prj-a"}, code: 3,
			json: `"state":"not_running","lane":"prj-a"`, said: "レーン prj-a の asagao の TUI は動いていません"},
		"only one with a lane": {lane: "prj-b", quit: claim, code: 3, json: `"state":"not_running","lane":""`, said: "--lane か --to"},
		"none of the pid":      {quit: claim, args: []string{"--to", "1"}, code: 3, json: `"state":"not_running","lane":""`, said: "pid 1 の asagao"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, store := openEnv(t)
			if c.lane != "-" {
				quitTUI(t, dir, store, c.lane, !c.off, c.quit)
			}
			out, errOut, code := runSplit(t, testWiring(), append([]string{"quit"}, c.args...)...)
			if code != c.code || out != "" || !strings.Contains(errOut, c.said) {
				t.Errorf("code %d out %q err %q", code, out, errOut)
			}
			out, _, code = runSplit(t, testWiring(), append([]string{"quit", "--json"}, c.args...)...)
			if got := strings.Join(strings.Fields(out), ""); code != c.code || got != `{"v":1,`+c.json+`}` {
				t.Errorf("code %d %s", code, got)
			}
		})
	}
}

func TestQuitArguments(t *testing.T) {
	dir, store := openEnv(t)
	quitTUI(t, dir, store, "", true, func(*tuictl.QuitAsk) { t.Error("asked") })
	for _, args := range [][]string{
		{"--lane", "a", "--to", "5"}, {"--lane", ""}, {"--lane", "a/b"}, {"--to", "0"}, {"--to", "-1"}, {"--to", "x"}, {"prj-a"}, {"--force"},
	} {
		if out, errOut, code := runSplit(t, testWiring(), append([]string{"quit"}, args...)...); code != 1 || out != "" || errOut == "" {
			t.Errorf("%v: code %d %q %q", args, code, out, errOut)
		}
	}
}

// ASAGAO_LANE labels approvals: it does not choose the TUI to end.
func TestQuitDoesNotReadTheEnvironmentsLane(t *testing.T) {
	dir, store := openEnv(t)
	quitTUI(t, dir, store, "prj-a", true, func(*tuictl.QuitAsk) { t.Error("asked") })
	t.Setenv("ASAGAO_LANE", "prj-a")
	if _, _, code := runSplit(t, testWiring(), "quit"); code != 3 {
		t.Errorf("code %d", code)
	}
}

func TestQuitAsksABusyTUIAgain(t *testing.T) {
	dir, store := openEnv(t)
	setFor(t, &tuictl.CloseWait, 50*time.Millisecond)
	var asked atomic.Int32
	quitTUI(t, dir, store, "prj-a", true, func(q *tuictl.QuitAsk) {
		if asked.Add(1) < 4 {
			q.Answer(tuictl.ReasonBusy)
			return
		}
		q.Claim()
	})
	if _, errOut, code := runSplit(t, testWiring(), "quit", "--lane", "prj-a"); code != 2 || asked.Load() != 4 || !strings.Contains(errOut, "まだ動いています") {
		t.Errorf("code %d, asked %d: %s", code, asked.Load(), errOut)
	}
	// busy all along: a second at most, then never again
	asked.Store(-1000)
	start := time.Now()
	if _, _, code := runSplit(t, testWiring(), "quit", "--lane", "prj-a"); code != 2 {
		t.Errorf("code %d", code)
	}
	if d, n := time.Since(start), asked.Load()+1000; d < 700*time.Millisecond || d > 3*time.Second || n < 3 || n > 11 {
		t.Errorf("%v, asked %d", d, n)
	}
}

func TestOpenListShowsVersionAndState(t *testing.T) {
	in := func(name string) tuictl.Running {
		return tuictl.Running{Path: name, Info: tuictl.Info{PID: 5, Name: name, Folder: "/f", LastInputAt: time.Now()}}
	}
	list := []tuictl.Listed{
		{Running: in("a"), Status: tuictl.Status{Version: "0.21.0", Activity: "writing"}},
		{Running: in("b"), Status: tuictl.Status{Version: "0.22.0", Activity: "idle"}},
		{Running: in("c"), Status: tuictl.Status{Version: "0.22.0", Activity: "busy"}},
		{Running: in("d")},
	}
	for lang, want := range map[i18n.Lang][]string{
		i18n.Ja: {"版 状態", "0.21.0 書きかけ", "0.22.0 なし", "0.22.0 処理中", "- -"},
		i18n.En: {"version state", "0.21.0 writing", "0.22.0 idle", "0.22.0 busy", "- -"},
	} {
		var b strings.Builder
		writeOpenList(&b, lang, list, tuictl.Running{}, false, time.Now())
		for i, line := range strings.Split(strings.TrimSpace(b.String()), "\n") {
			if got := strings.Join(strings.Fields(line), " "); !strings.HasSuffix(got, want[i]) {
				t.Errorf("%s: %q, want …%q", lang, got, want[i])
			}
		}
	}
}

// The words of the TUI and of the socket are the same.
func TestQuitWordsAgree(t *testing.T) {
	for _, w := range [][2]string{
		{tui.QuitWriting, tuictl.ReasonWriting}, {tui.QuitBusy, tuictl.ReasonBusy}, {tui.QuitRecentInput, tuictl.ReasonRecentInput},
		{tui.ActivityIdle, tuictl.ActivityIdle}, {tui.ActivityWriting, tuictl.ActivityWriting}, {tui.ActivityBusy, tuictl.ActivityBusy},
	} {
		if w[0] != w[1] {
			t.Errorf("%q and %q", w[0], w[1])
		}
	}
}

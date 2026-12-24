package tuictl

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// Asking a TUI to end (quit.go; openspec tui-quit design.md 2・3 章): what does not need a
// socket.

// The requests of before are the same bytes: a TUI of an earlier version takes no field it
// does not know.
func TestRequestsOfBeforeKeepTheirBytes(t *testing.T) {
	for want, req := range map[string]Request{
		`{"v":1,"op":"info"}`: {V: 1, Op: OpInfo},
		`{"v":1,"op":"open","from":"cli","task":"1","project":"p","view":"v"}`:     {V: 1, Op: OpOpen, From: "cli", Task: "1", Project: "p", View: "v"},
		`{"v":1,"op":"open","from":"cli","approvals":true,"approvals_lane":"prj"}`: {V: 1, Op: OpOpen, From: "cli", Approvals: true, ApprovalsLane: "prj"},
		`{"v":1,"op":"status"}`:         {V: 1, Op: OpStatus},
		`{"v":1,"op":"quit","until":5}`: {V: 1, Op: OpQuit, Until: 5},
	} {
		if b, err := json.Marshal(req); err != nil || string(b) != want {
			t.Errorf("%s, want %s (%v)", b, want, err)
		}
	}
	at := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	in := Info{PID: 5, PPID: 4, Name: "prj", Accepts: true, Store: "ab", StartedAt: at, Folder: "/f", LastInputAt: at}
	for want, a := range map[string]Answer{
		`{"info":{"pid":5,"ppid":4,"name":"prj","accepts":true,"store":"ab","started_at":"2026-12-18T09:00:00Z","folder":"/f","last_input_at":"2026-12-18T09:00:00Z"}}`: {Info: &in},
		`{"state":"held"}`:        {State: StateHeld},
		`{"error":"bad request"}`: {Error: ErrBadRequest},
	} {
		if b, err := json.Marshal(a); err != nil || string(b) != want {
			t.Errorf("%s, want %s (%v)", b, want, err)
		}
	}
}

func TestRequestKnown(t *testing.T) {
	now := time.Now()
	ms := func(d time.Duration) int64 { return now.Add(d).UnixMilli() }
	for name, c := range map[string]struct {
		req  Request
		want bool
	}{
		"info":              {Request{V: 1, Op: OpInfo}, true},
		"open":              {Request{V: 1, Op: OpOpen, Task: "1"}, true},
		"status":            {Request{V: 1, Op: OpStatus}, true},
		"quit":              {Request{V: 1, Op: OpQuit, Until: ms(time.Second)}, true},
		"quit, past":        {Request{V: 1, Op: OpQuit, Until: ms(-time.Second)}, true}, // (not ended: Claim)
		"quit, 5 s":         {Request{V: 1, Op: OpQuit, Until: ms(QuitFuture)}, true},
		"quit, over 5 s":    {Request{V: 1, Op: OpQuit, Until: ms(QuitFuture) + 1}, false},
		"quit, no until":    {Request{V: 1, Op: OpQuit}, false},
		"quit, before 1970": {Request{V: 1, Op: OpQuit, Until: -1}, false},
		"quit with a task":  {Request{V: 1, Op: OpQuit, Until: ms(time.Second), Task: "1"}, false},
		"status with until": {Request{V: 1, Op: OpStatus, Until: ms(time.Second)}, false},
		"info with until":   {Request{V: 1, Op: OpInfo, Until: ms(time.Second)}, false},
		"open with until":   {Request{V: 1, Op: OpOpen, Task: "1", Until: ms(time.Second)}, false},
		"v 2":               {Request{V: 2, Op: OpStatus}, false},
		"unknown":           {Request{V: 1, Op: "kill"}, false},
	} {
		if got := c.req.known(now); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestStatusChecked(t *testing.T) {
	good := Status{Version: "0.22.0-rc.1+dirty_x", Activity: ActivityBusy}
	if good.checked() != good || (Status{Version: "dev", Activity: ActivityIdle}).checked().Version != "dev" {
		t.Error("a good status is dropped")
	}
	for _, s := range []Status{
		{}, {Version: "0.22.0"}, {Activity: ActivityIdle},
		{Version: "0.22.0", Activity: "sleeping"},
		{Version: "0.22.0\x1b[31m", Activity: ActivityIdle},
		{Version: "0.22.0\n", Activity: ActivityIdle},
		{Version: "-1", Activity: ActivityIdle},
		{Version: strings.Repeat("1", 65), Activity: ActivityIdle},
	} {
		if s.checked() != (Status{}) {
			t.Errorf("%+v is taken", s)
		}
	}
	if s := (Status{Version: strings.Repeat("1", 64), Activity: ActivityIdle}); s.checked() != s {
		t.Error("64 characters are refused")
	}
}

func TestQuitAnswerOutcome(t *testing.T) {
	for _, c := range []struct {
		a             QuitAnswer
		state, reason string
	}{
		{QuitAnswer{State: "closing"}, "closing", ""},
		{QuitAnswer{State: "kept", Reason: "writing"}, "kept", "writing"},
		{QuitAnswer{State: "kept", Reason: "busy"}, "kept", "busy"},
		{QuitAnswer{State: "kept", Reason: "recent_input"}, "kept", "recent_input"},
		{QuitAnswer{State: "kept", Reason: "off"}, "kept", "off"},
		{QuitAnswer{State: "kept", Reason: "not_answering"}, "kept", "not_answering"},
		{QuitAnswer{State: "kept", Reason: "\x1b]0;x\x07"}, "kept", "not_answering"},
		{QuitAnswer{State: "closed"}, "kept", "not_answering"}, // (never taken at its word)
		{QuitAnswer{}, "kept", "not_answering"},
		{QuitAnswer{Error: "bad request"}, "kept", "unsupported"},
		{QuitAnswer{Error: "x", State: "closing"}, "kept", "not_answering"},
	} {
		if state, reason := c.a.outcome(); state != c.state || reason != c.reason {
			t.Errorf("%+v: %s %s", c.a, state, reason)
		}
	}
}

func TestQuitAskClaim(t *testing.T) {
	q := newQuitAsk(time.Now().Add(time.Minute))
	if !q.Claim() || q.Claim() || q.giveUp() {
		t.Error("claimed: once, and not given up after")
	}
	q = newQuitAsk(time.Now().Add(time.Minute))
	if !q.giveUp() || q.Claim() {
		t.Error("claimed after it was given up")
	}
	q = newQuitAsk(time.Now().Add(-time.Millisecond))
	if q.Claim() {
		t.Error("claimed past until")
	}
	q = newQuitAsk(time.Now().Add(time.Minute))
	q.Answer("a")
	q.Answer("b") // (it does not wait)
	if state, got := q.result(); state != askKept || got != "a" {
		t.Errorf("answer %d %q", state, got)
	}
	if q.Claim() {
		t.Error("claimed after the answer")
	}
}

// A request with more than one caller: it may be claimed while one of them waits.
func TestQuitAskJoin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		in := func(d time.Duration) time.Time { return time.Now().Add(d) }
		q := newQuitAsk(in(20 * time.Millisecond))
		if !q.join(in(time.Minute)) || !q.join(in(30*time.Millisecond)) {
			t.Fatal("not joined")
		}
		q.giveUp()
		time.Sleep(40 * time.Millisecond)
		if !q.giveUp() || !q.Claim() {
			t.Error("not claimed while the last caller waits")
		}
		if q.join(in(time.Minute)) {
			t.Error("joined after the claim")
		}
		q = newQuitAsk(in(time.Minute))
		q.join(in(time.Minute))
		q.giveUp()
		q.giveUp()
		if q.join(in(time.Minute)) || q.Claim() {
			t.Error("joined or claimed after all gave up")
		}
		q = newQuitAsk(in(time.Minute))
		if q.Answer(ReasonBusy); q.join(in(time.Minute)) {
			t.Error("joined after the answer")
		}
		if q = newQuitAsk(in(-time.Millisecond)); q.join(in(time.Minute)) {
			t.Error("joined past its time")
		}
	})
}

func TestQuitAskClaimAgainstGiveUp(t *testing.T) {
	for range 1000 {
		q := newQuitAsk(time.Now().Add(time.Minute))
		var claimed, gaveUp bool
		var wg sync.WaitGroup
		wg.Go(func() { claimed = q.Claim() })
		wg.Go(func() { gaveUp = q.giveUp() })
		wg.Wait()
		if claimed == gaveUp {
			t.Fatalf("claimed %v, given up %v", claimed, gaveUp)
		}
	}
}

func TestChooseQuit(t *testing.T) {
	a, b := run(10, 1, "", "/a", 1, true), run(11, 2, "", "/b", 9, true)
	off := run(12, 3, "", "/c", 5, false)
	lane := run(13, 4, "prj", "/a", 5, true)
	for name, c := range map[string]struct {
		list          []Running
		silent        []int
		to            int
		pid           int // chosen
		state, reason string
		outPID        int
	}{
		"none":                       {state: StateNotRunning},
		"only one with a lane":       {list: []Running{lane}, state: StateNotRunning},
		"one":                        {list: []Running{a, lane}, pid: 10},
		"two, whatever the folder":   {list: []Running{a, b}, state: StateKept, reason: ReasonAmbiguous},
		"one off":                    {list: []Running{off}, state: StateKept, reason: ReasonOff, outPID: 12},
		"one and one off":            {list: []Running{a, off}, state: StateKept, reason: ReasonAmbiguous},
		"one and one silent":         {list: []Running{a}, silent: []int{20}, state: StateKept, reason: ReasonAmbiguous},
		"one and more not read":      {list: []Running{a}, silent: []int{0}, state: StateKept, reason: ReasonAmbiguous},
		"one silent":                 {silent: []int{20}, state: StateKept, reason: ReasonNotAnswering, outPID: 20},
		"not read":                   {silent: []int{0}, state: StateKept, reason: ReasonNotAnswering},
		"to a pid":                   {list: []Running{a, b}, to: 11, pid: 11},
		"to a pid with a lane":       {list: []Running{a, lane}, to: 13, pid: 13},
		"to a parent":                {list: []Running{a, b}, to: 1, pid: 10},
		"to one off":                 {list: []Running{a, off}, to: 12, state: StateKept, reason: ReasonOff, outPID: 12},
		"to a silent one":            {list: []Running{a}, silent: []int{20}, to: 20, state: StateKept, reason: ReasonNotAnswering, outPID: 20},
		"to a pid, others silent":    {list: []Running{a}, silent: []int{20, silentLane}, to: 10, pid: 10},
		"to a parent, one silent":    {list: []Running{a}, silent: []int{20}, to: 1, state: StateKept, reason: ReasonNotAnswering},
		"to a parent, a lane silent": {list: []Running{a}, silent: []int{silentLane}, to: 1, state: StateKept, reason: ReasonNotAnswering},
		"to a pid of a silent lane":  {silent: []int{silentLane}, to: 99, state: StateKept, reason: ReasonNotAnswering},
		"one, and a lane silent":     {list: []Running{a}, silent: []int{silentLane}, pid: 10},
		"only a lane silent":         {silent: []int{silentLane}, state: StateNotRunning},
		"to none":                    {list: []Running{a}, to: 99, state: StateNotRunning},
		"to the parent of two TUIs":  {list: []Running{a, run(14, 1, "", "/", 1, true)}, to: 1, state: StateNotRunning},
	} {
		r, out := ChooseQuit(c.list, c.silent, c.to)
		pid := 0
		if out.TUI != nil {
			pid = out.TUI.Info.PID
		}
		if r.Info.PID != c.pid || out.State != c.state || out.Reason != c.reason || pid != c.outPID {
			t.Errorf("%s: chose %d, %+v (pid %d)", name, r.Info.PID, out, pid)
		}
	}
}

func TestQuitJSON(t *testing.T) {
	r := run(48213, 1, "prj-a", "/a", 1, true)
	for want, out := range map[string]QuitOutcome{
		`{"v":1,"state":"closed","pid":48213,"lane":"prj-a"}`:                  {State: StateClosed, TUI: &r},
		`{"v":1,"state":"kept","reason":"writing","pid":48213,"lane":"prj-a"}`: {State: StateKept, Reason: ReasonWriting, TUI: &r},
		`{"v":1,"state":"closing","pid":48213,"lane":"prj-a"}`:                 {State: StateClosing, TUI: &r},
		`{"v":1,"state":"not_running","lane":"prj-a"}`:                         {State: StateNotRunning},
	} {
		if b, _ := json.Marshal(out.JSON("prj-a")); string(b) != want {
			t.Errorf("%s, want %s", b, want)
		}
	}
	// --list's fields are the ones of before, and the two when they are known
	before, _ := json.Marshal(r.JSON())
	b, _ := json.Marshal(Listed{Running: r}.JSON())
	if string(b) != string(before) {
		t.Errorf("%s, before %s", b, before)
	}
	b, _ = json.Marshal(Listed{Running: r, Status: Status{Version: "0.22.0", Activity: "idle"}}.JSON())
	if want := strings.TrimSuffix(string(before), "}") + `,"version":"0.22.0","activity":"idle"}`; string(b) != want {
		t.Errorf("%s, want %s", b, want)
	}
}

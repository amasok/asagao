//go:build unix

package tuictl

import (
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// Hostile peers and crowds against asagao quit (openspec tui-quit design.md 3 章).

// hostileTUI is a socket at path that answers info as in would, and hands a quit to quit.
func hostileTUI(t *testing.T, path string, in Info, quit func(net.Conn)) {
	t.Helper()
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				var req Request
				if json.NewDecoder(io.LimitReader(c, MaxRequest)).Decode(&req) != nil {
					return
				}
				if req.Op == OpQuit {
					quit(c)
					return
				}
				_, _ = c.Write(encode(Answer{Info: &in}))
			}()
		}
	}()
}

func say(s string) func(net.Conn) {
	return func(c net.Conn) { _, _ = io.WriteString(c, s) }
}

// drip writes s again and again, a moment apart, until the other end is gone: what comes a
// little at a time must not put off the caller's deadline, which is a socket's and goes by
// the real clock.
func drip(c net.Conn, s string) {
	for {
		if _, err := io.WriteString(c, s); err != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// flood writes s again and again, until the other end is gone.
func flood(c net.Conn, s string) {
	for {
		if _, err := io.WriteString(c, s); err != nil {
			return
		}
	}
}

func TestAttackQuitHostileAnswers(t *testing.T) {
	setVar(t, &QueueWait, 200*time.Millisecond)
	setVar(t, &QuitGrace, 100*time.Millisecond)
	setVar(t, &CloseWait, 300*time.Millisecond)
	setVar(t, &NotAnsweringEvery, time.Millisecond)
	closing := `{"state":"closing"}` + "\n"
	kept := func(reason string) [2]string { return [2]string{StateKept, reason} }
	no := kept(ReasonNotAnswering)
	for name, c := range map[string]struct {
		quit func(net.Conn)
		want [2]string
	}{
		"nothing, then cut": {say(""), no},
		"cut in the middle": {say(`{"state":"clos`), no},
		"too large":         {say(`{"pad":"` + strings.Repeat("a", 4*MaxRequest) + `","state":"closing"}`), no},
		"never ends":        {func(c net.Conn) { _, _ = io.WriteString(c, "{"); drip(c, " ") }, no},
		"says closed":       {say(`{"state":"closed"}`), no},
		"unknown state":     {say(`{"state":"\u001b[2J"}`), no},
		"unknown reason":    {say(`{"state":"kept","reason":"\u001b]0;x\u0007"}`), no},
		"ambiguous":         {say(`{"state":"kept","reason":"ambiguous"}`), no},
		"an error":          {say(`{"error":"\u001b[31mboom","state":"closing"}`), no},
		"of another type":   {say(`{"state":1}`), no},
		"an array":          {say(`["closing"]`), no},
		"closing, then more": {func(c net.Conn) {
			_, _ = io.WriteString(c, closing)
			flood(c, strings.Repeat("x", 4096))
		}, [2]string{StateClosing, ""}},
		"closing, a trickle": {func(c net.Conn) { _, _ = io.WriteString(c, closing); drip(c, "x") }, [2]string{StateClosing, ""}},
		"closing, held":      {func(c net.Conn) { _, _ = io.WriteString(c, closing); _, _ = io.Copy(io.Discard, c) }, [2]string{StateClosing, ""}},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(shortDir(t), pidSockName(os.Getpid()))
			hostileTUI(t, path, testInfo(""), c.quit)
			outs := make(chan QuitOutcome, 1)
			go func() { outs <- Quit(Running{Path: path, Info: testInfo("")}) }()
			select {
			case out := <-outs:
				if got := [2]string{out.State, out.Reason}; got != c.want {
					t.Errorf("%q, want %q", got, c.want)
				}
			case <-time.After(20 * time.Second): // (the peer goes on for as long as it is listened to)
				t.Fatal("it waits for ever")
			}
		})
	}
}

// A request whose time is over, or too far ahead, never ends the TUI.
func TestAttackQuitSkewedUntil(t *testing.T) {
	var claimed atomic.Int32
	l := listenQuit(t, shortDir(t), testInfo(""), ActivityIdle, func(q *QuitAsk) {
		if q.Claim() {
			claimed.Add(1)
		}
	})
	now := time.Now().UnixMilli()
	for _, until := range []string{"1", strconv.FormatInt(now-60_000, 10), strconv.FormatInt(now, 10),
		"-1", "0", strconv.FormatInt(now+3600_000, 10), "9223372036854775807", "9223372036854775808", "1e300"} {
		got := raw(t, l.Path(), []byte(`{"v":1,"op":"quit","until":`+until+`}`))
		if strings.Contains(got, StateClosing) {
			t.Errorf("until %s: %s", until, got)
		}
	}
	if n := claimed.Load(); n != 0 {
		t.Errorf("claimed %d times", n)
	}
}

// Each of the two guards alone: past its until a request is not claimed, though not given up
// yet (a computer that slept); given up, it is not claimed, though until is still ahead.
func TestAttackQuitClaimGuards(t *testing.T) {
	if newQuitAsk(time.Now().Add(-time.Millisecond)).Claim() {
		t.Error("claimed past until")
	}
	synctest.Test(t, func(t *testing.T) {
		asks := make(chan *QuitAsk, 1)
		l := quitOnly(ActivityIdle, func(q *QuitAsk) { asks <- q })
		if state, reason := l.askQuit(time.Now().Add(time.Minute)); state != StateKept || reason != ReasonNotAnswering {
			t.Errorf("%s %s", state, reason)
		}
		if (<-asks).Claim() {
			t.Error("claimed after it was answered kept")
		}
	})
}

// More callers than MaxConns while the TUI does not take the request: none is told that the
// TUI ended or is not running, and none of the asks can be claimed afterwards.
func TestAttackQuitCrowd(t *testing.T) {
	setVar(t, &QueueWait, 150*time.Millisecond)
	setVar(t, &NotAnsweringEvery, 10*time.Millisecond)
	for _, lane := range []string{"", "prj"} {
		t.Run("lane "+lane, func(t *testing.T) {
			dir := shortDir(t)
			asks := make(chan *QuitAsk, 64)
			opt := Options{Dir: dir, Info: testInfo(lane), Version: "0.22.0",
				Deliver: func(Request, time.Time, chan<- string) {},
				Quit:    func(q *QuitAsk) { asks <- q }}
			if lane != "" {
				lock, _, err := TryLockName(dir, lane)
				if err != nil || lock == nil {
					t.Fatal("lock", err)
				}
				t.Cleanup(lock.Release)
				opt.Lock = lock
			}
			l, err := Listen(opt)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(l.Close)
			var wg sync.WaitGroup
			for range 3 * MaxConns {
				wg.Go(func() {
					var out QuitOutcome
					if lane == "" {
						out = Quit(Running{Path: l.Path(), Info: testInfo("")})
					} else {
						out, _ = QuitNamed(dir, lane, testStore)
					}
					if out.State != StateKept || out.Reason != ReasonNotAnswering {
						t.Errorf("%+v", out)
					}
				})
			}
			wg.Wait()
			for len(asks) > 0 {
				if (<-asks).Claim() {
					t.Error("claimed after its caller was told it was kept")
				}
			}
		})
	}
}

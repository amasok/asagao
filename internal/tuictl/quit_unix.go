//go:build unix

package tuictl

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// ---- the TUI's side ----

// answerStatus answers a status. It only reads: nothing of the TUI changes.
func (l *Listener) answerStatus(c *net.UnixConn) {
	s := Status{Version: l.o.Version}
	if l.o.Activity != nil {
		s.Activity = l.lastActivity()
	}
	_, _ = c.Write(encode(s))
}

// lastActivity is what the TUI is doing, asked StatusEvery at most.
func (l *Listener) lastActivity() string {
	l.quitMu.Lock()
	defer l.quitMu.Unlock()
	if l.saidAt.IsZero() || time.Since(l.saidAt) >= StatusEvery {
		l.activity, l.saidAt = l.o.Activity(), time.Now()
	}
	return l.activity
}

// answerQuit answers a quit with Until until. held is true when the TUI ends: c is then left
// open until the process ends (holdConn), which tells the caller that it did.
func (l *Listener) answerQuit(c *net.UnixConn, until time.Time) (held bool) {
	state, reason := StateKept, ReasonOff
	if l.o.Info.Accepts {
		state, reason = l.askQuit(until)
	}
	if state != StateClosing {
		_, _ = c.Write(encode(QuitAnswer{State: state, Reason: reason}))
		return false
	}
	if _, err := c.Write(encode(QuitAnswer{State: StateClosing})); err != nil {
		return false // (nobody waits any more)
	}
	_ = c.SetDeadline(time.Time{})
	holdConn(c)
	return true
}

// askQuit asks the TUI to end and waits for what it decides, QueueWait and until at most.
// Callers at the same time wait for the same request, and are answered the same. One that
// comes after the TUI decided to end is told so once it ends (l.quit), or when the time is
// over: it answers nothing any more. After it returned
// StateKept, the TUI does not end for this caller any more (it may for another that still
// waits).
func (l *Listener) askQuit(until time.Time) (state, reason string) {
	l.quitMu.Lock()
	q := l.asking
	if q == nil || !q.join(until) {
		if q != nil {
			state, _ := q.result()
			l.leaving = l.leaving || state == askTaken
		}
		q = newQuitAsk(until)
		l.asking = q
		go l.hand(q, QuitBurst, QuitEvery)
	}
	ends := l.leaving
	l.quitMu.Unlock()
	t := time.NewTimer(min(QueueWait, time.Until(until)))
	defer t.Stop()
	select {
	case <-q.over:
	case <-l.quit: // it ends by itself (the user's q)
		ends = true
	case <-t.C:
		q.giveUp()
	}
	switch state, why := q.result(); {
	case state == askKept:
		return StateKept, why
	case state == askTaken || ends:
		return StateClosing, ""
	}
	return StateKept, l.lateReason()
}

// hand hands q to the TUI, one at a time and every apart once burst came together; not at
// all when nobody waits for q any more. It blocks while the TUI's loop stops, for an editor.
func (l *Listener) hand(q *QuitAsk, burst int, every time.Duration) {
	select {
	case l.quitting <- struct{}{}:
		defer func() { <-l.quitting }()
	case <-q.over:
		return
	}
	t := time.NewTimer(time.Until(l.quitNext.Add(-time.Duration(burst-1) * every))) // (not taken off Until's result, which is as low as it goes at first)
	defer t.Stop()
	select {
	case <-t.C:
	case <-q.over:
	case <-l.quit:
	}
	select {
	case <-q.over: // (it does not count)
		return
	case <-l.quit:
		return
	default:
	}
	now := time.Now()
	if l.quitNext.Before(now) {
		l.quitNext = now
	}
	l.quitNext = l.quitNext.Add(every)
	l.o.Quit(q)
}

// lateReason is why the TUI is kept when it does not answer in time: writing when that is
// what it said it was doing last (an editor is open), else not_answering.
func (l *Listener) lateReason() string {
	if l.o.Activity != nil && l.lastActivity() == ActivityWriting {
		return ReasonWriting
	}
	return ReasonNotAnswering
}

// heldConns are the connections answered closing. They are kept here until the process ends,
// when the OS closes them: a connection nothing refers to is closed by the garbage collector.
var heldConns struct {
	mu sync.Mutex
	cs []*net.UnixConn
}

func holdConn(c *net.UnixConn) {
	heldConns.mu.Lock()
	defer heldConns.mu.Unlock()
	heldConns.cs = append(heldConns.cs, c)
}

// ---- the caller's side ----

// ask connects to r's socket, whose other end must be the user and r's pid (where it can be
// taken), and sends req. The answer is read into ans within timeout, MaxRequest at most;
// fields not known are skipped.
func ask(r Running, req Request, timeout time.Duration, ans any) (*net.UnixConn, error) {
	deadline := time.Now().Add(timeout)
	c, peer, err := dial(r.Path, timeout)
	if err != nil {
		return nil, err
	}
	if peer > 0 && peer != r.Info.PID {
		c.Close()
		return nil, i18n.Errorf(tBadInfo)
	}
	_ = c.SetDeadline(deadline)
	_, err = c.Write(encode(req))
	if err == nil {
		err = json.NewDecoder(io.LimitReader(c, MaxRequest)).Decode(ans)
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// ListStatus is List with what each TUI says of its version and of what it is doing, asked
// on a connection of its own (ListParallel at once, DialTimeout each, ListTimeout in all):
// a TUI of an earlier version refuses that request, and is listed without them.
func ListStatus(dir, store string) ([]Listed, error) {
	list, err := List(dir, store)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), ListTimeout)
	defer cancel()
	end, _ := ctx.Deadline()
	out := make([]Listed, len(list))
	sem := make(chan struct{}, ListParallel)
	var wg sync.WaitGroup
	for i, r := range list {
		out[i].Running = r
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			timeout := min(DialTimeout, time.Until(end))
			if timeout <= 0 {
				return
			}
			var s Status
			c, err := ask(r, Request{V: 1, Op: OpStatus}, timeout, &s)
			if err != nil {
				return
			}
			c.Close()
			out[i].Status = s.checked()
		})
	}
	wg.Wait()
	return out, nil
}

// ListQuit reads the TUIs for ChooseQuit: all that answer as TUIs of store (List keeps
// MaxLive), and silent, the pids of those that run but do not answer as a TUI (survey).
func ListQuit(dir, store string) (list []Running, silent []int, err error) {
	return survey(dir, store)
}

// Quit asks r (chosen by ChooseQuit) to end, and waits until its process ended (design.md
// 3.4).
func Quit(r Running) QuitOutcome {
	return quit(r, func() bool {
		if _, err := os.Lstat(r.Path); errors.Is(err, fs.ErrNotExist) {
			return true
		}
		return !alive(r.Info.PID)
	})
}

// QuitNamed asks the TUI named name (of store) to end. Like SendNamed, it asks no other TUI.
func QuitNamed(dir, name, store string) (QuitOutcome, error) {
	if !ValidLane(name) {
		return QuitOutcome{}, i18n.Errorf(tBadName)
	}
	if err := checkDir(dir); err != nil {
		return QuitOutcome{}, err
	}
	return quitNamedAt(dir, []string{filepath.Join(dir, nameSockName(name))}, name, store), nil
}

// quitNamedAt is QuitNamed over the sockets at paths (sendNamedAt).
func quitNamedAt(dir string, paths []string, name, store string) QuitOutcome {
	for try := 0; ; try++ {
		answered, _, unreached := probeNamed(paths, name, store)
		if len(answered) == 0 {
			if !unreached || !lockHeld(dir, name) {
				return QuitOutcome{State: StateNotRunning}
			}
			if try >= NotAnsweringTries {
				return QuitOutcome{State: StateKept, Reason: ReasonNotAnswering}
			}
			time.Sleep(NotAnsweringEvery)
			continue
		}
		r, k := pickNamed(answered, name)
		if k != "" {
			return QuitOutcome{State: StateKept, Reason: ReasonAmbiguous}
		}
		return quit(r, func() bool { return !lockHeld(dir, name) })
	}
}

// quit asks r to end. gone reports whether r does not run any more, for when it cannot be
// asked, or the connection was cut before it answered.
func quit(r Running, gone func() bool) QuitOutcome {
	until := time.Now().Add(QueueWait)
	var ans QuitAnswer
	c, err := ask(r, Request{V: 1, Op: OpQuit, Until: until.UnixMilli()}, QueueWait+QuitGrace, &ans)
	if err != nil {
		if !errors.Is(err, os.ErrDeadlineExceeded) && ended(r, gone) {
			return QuitOutcome{State: StateNotRunning} // (it fell, or ended by itself: not said to be closed)
		}
		return QuitOutcome{State: StateKept, Reason: ReasonNotAnswering, TUI: &r}
	}
	defer c.Close()
	state, reason := ans.outcome()
	if state != StateClosing {
		return QuitOutcome{State: state, Reason: reason, TUI: &r}
	}
	// The TUI's process holds the connection open until it ends, however it does: its end is
	// that of this very process, not of another that got its pid since.
	_ = c.SetDeadline(time.Now().Add(CloseWait))
	_, err = io.Copy(io.Discard, c)
	if err == nil || errors.Is(err, syscall.ECONNRESET) {
		return QuitOutcome{State: StateClosed, TUI: &r}
	}
	return QuitOutcome{State: StateClosing, TUI: &r}
}

// ended reports whether r, which did not answer a quit, does not run any more: it does not
// answer as itself, and gone says so. It looks NotAnsweringTries more times: a TUI that ends
// removes its socket a moment before it lets go of its lane.
func ended(r Running, gone func() bool) bool {
	for try := 0; ; try++ {
		if in, _, err := askInfo(r.Path, DialTimeout); err == nil && in.PID == r.Info.PID {
			return false
		}
		if gone() {
			return true
		}
		if try >= NotAnsweringTries {
			return false
		}
		time.Sleep(NotAnsweringEvery)
	}
}

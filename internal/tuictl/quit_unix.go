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
		s.Activity = l.o.Activity()
	}
	_, _ = c.Write(encode(s))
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

// askQuit hands the TUI a request to end and waits for what it decides, QueueWait and until
// at most. After it returned StateKept, the TUI does not end for this request any more.
func (l *Listener) askQuit(until time.Time) (state, reason string) {
	select {
	case l.quitting <- struct{}{}: // (one at a time: the last one was taken by the TUI's loop)
	default:
		return StateKept, l.lateReason()
	}
	q := newQuitAsk(until)
	go func() { // (it blocks while the TUI's loop stops, for an editor)
		defer func() { <-l.quitting }()
		l.o.Quit(q)
	}()
	t := time.NewTimer(min(QueueWait, time.Until(until)))
	defer t.Stop()
	select {
	case <-q.taken:
		return StateClosing, ""
	case why := <-q.reply:
		return StateKept, why
	case <-l.quit: // it ends by itself (the user's q)
		select {
		case why := <-q.reply:
			return StateKept, why
		default:
			return StateClosing, ""
		}
	case <-t.C:
	}
	if !q.giveUp() {
		return StateClosing, "" // (claimed at the same moment)
	}
	select {
	case why := <-q.reply:
		return StateKept, why
	default:
		return StateKept, l.lateReason()
	}
}

// lateReason is why the TUI is kept when it does not answer in time: writing when that is
// what it said it was doing last (an editor is open), else not_answering.
func (l *Listener) lateReason() string {
	if l.o.Activity != nil && l.o.Activity() == ActivityWriting {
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
// MaxLive), and silent, the pids of the sockets without a lane whose process runs but does
// not answer as a TUI (0: there are more sockets than MaxRead).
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

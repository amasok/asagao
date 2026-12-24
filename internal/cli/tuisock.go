package cli

import (
	"os"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/tui"
	"github.com/amasok/asagao/internal/tuictl"
	"github.com/amasok/asagao/internal/webctl"
)

// The TUI's socket (Issue #297, openspec/changes/archive/2026-12-19-tui-open design-socket.md 1.2・2.2,
// design-name.md 1・2 章): the TUI listens for asagao open, whose requests go into its
// program (tui.Arrived). A TUI started with --lane holds the lane's lock while it runs (the
// lane was its name before Issue #303: design.md 9 章の 6).

var (
	tTUIBadLane = i18n.New("--lane に使えるのは英数字と - _ . だけです (最初は英数字、64 文字まで)",
		"--lane may use only letters, digits and - _ . (starting with a letter or a digit, at most 64)")
	tTUILaneRunning = i18n.New("レーン %[1]s の asagao はもう動いています (pid %[2]d)。そちらに開くには asagao open --lane %[1]s --task …",
		"asagao of the lane %[1]s is already running (pid %[2]d): to open in it, asagao open --lane %[1]s --task …")
	tTUILaneRunningNoPID = i18n.New("レーン %[1]s の asagao はもう動いています。そちらに開くには asagao open --lane %[1]s --task …",
		"asagao of the lane %[1]s is already running: to open in it, asagao open --lane %[1]s --task …")
	tTUINoSocket     = i18n.New("外から開く口を作れません: %s", "The socket to open from outside cannot be made: %s")
	tTUILaneNoSock   = i18n.New("レーン %s の外から開く口を作れません: %s", "The socket to open from outside for the lane %s cannot be made: %s")
	tTUILaneNotHere  = i18n.New("この OS では TUI に --lane を使えません (動いている TUI に渡せないため)", "--lane cannot be given to the TUI on this system (a running TUI cannot be reached)")
	tTUILaneNotFound = i18n.New("レーン %s の asagao の TUI は動いていません", "No asagao TUI of the lane %s is running")
	// what the terminal says after asagao quit ended the TUI (Issue #368)
	tTUIEndedFromOutside = i18n.New("外からの頼み (asagao quit) で終わりました", "Ended at a request from outside (asagao quit)")
)

// exitLaneRunning is the exit code of asagao --lane when the lane's TUI already runs
// (design-name.md 1.1): the caller opens in it instead of starting one.
const exitLaneRunning = 4

// tuiLaneLock checks the TUI's --lane and takes its lock (design-name.md 1.1): nil for no
// lane. A TUI of the lane that runs already ends it with exitLaneRunning (and, with --json,
// a line on stdout saying so).
func (a *app) tuiLaneLock(cmd *cobra.Command) (*tuictl.NameLock, string, error) {
	name := a.laneFlag
	if name == "" && !cmd.Flags().Changed("lane") {
		return nil, "", nil
	}
	if !tuictl.ValidLane(name) {
		return nil, "", i18n.Errorf(tTUIBadLane)
	}
	if !webctl.PeerCheckable() {
		return nil, "", i18n.Errorf(tTUILaneNotHere)
	}
	dir, err := tuictl.Dir()
	if err != nil {
		return nil, "", err
	}
	lock, holder, err := tuictl.TryLockName(dir, name)
	if err != nil {
		return nil, "", err
	}
	if lock == nil {
		if a.json {
			_ = a.printJSON(struct {
				V       int    `json:"v"`
				Running bool   `json:"running"`
				Lane    string `json:"lane"`
				PID     int    `json:"pid,omitempty"`
			}{1, true, name, holder})
		}
		if holder > 0 {
			return nil, "", &exitError{code: exitLaneRunning, err: i18n.Errorf(tTUILaneRunning, name, holder)}
		}
		return nil, "", &exitError{code: exitLaneRunning, err: i18n.Errorf(tTUILaneRunningNoPID, name)}
	}
	return lock, dir, nil
}

// tuiSocket is the TUI's socket, listened on before the program exists: the requests wait
// for it (setProgram).
type tuiSocket struct {
	ln    *tuictl.Listener
	ready chan struct{} // closed once p and c are set
	done  chan struct{} // closed when the TUI ended (what waits gives up)
	p     *tea.Program
	c     *tui.Closing // p's model
}

// activity is what the TUI is doing ("" before its program began), for asagao open --list.
func (s *tuiSocket) activity() string {
	select {
	case <-s.ready:
		return s.c.Activity()
	default:
		return ""
	}
}

// program is the TUI's program once it exists (nil when the TUI ended first).
func (s *tuiSocket) program() *tea.Program {
	select {
	case <-s.ready:
		return s.p
	case <-s.done:
		return nil
	}
}

// listenTUI makes the TUI's socket (design-socket.md 1.2): nothing on a system where the
// other end cannot be checked (quietly), a note for the status line when an unnamed TUI's
// cannot be made, an error (the TUI does not start) when a named one's cannot.
func (a *app) listenTUI(lock *tuictl.NameLock, dir string, last *atomic.Int64) (s *tuiSocket, notice string, err error) {
	if !webctl.PeerCheckable() {
		return nil, "", nil
	}
	name := ""
	if lock != nil {
		name = lock.Name()
	}
	fail := func(err error) (*tuiSocket, string, error) {
		msg := termsafe.String(i18n.Message(a.lang, err))
		if name != "" {
			return nil, "", i18n.Errorf(tTUILaneNoSock, name, msg)
		}
		return nil, tTUINoSocket.F(a.lang, msg), nil
	}
	if dir == "" {
		if dir, err = tuictl.Dir(); err != nil {
			return fail(err)
		}
	}
	wd, err := getwd()
	if err != nil {
		wd = "/"
	}
	s = &tuiSocket{ready: make(chan struct{}), done: make(chan struct{})}
	info := tuictl.Info{PID: os.Getpid(), PPID: os.Getppid(), Name: name, Accepts: a.cfg.UI.RemoteOpenOn(),
		Store: tuictl.StoreMark(a.storePath()), StartedAt: time.Now().Truncate(time.Second), Folder: tuictl.FolderKey(wd)}
	s.ln, err = tuictl.Listen(tuictl.Options{
		Dir: dir, Info: info, Lock: lock,
		LastInput: func() time.Time {
			if v := last.Load(); v > 0 {
				return time.Unix(v, 0)
			}
			return time.Time{}
		},
		Deliver: func(req tuictl.Request, at time.Time, reply chan<- string) {
			if p := s.program(); p != nil {
				p.Send(tui.Arrived(tui.OpenRequest{From: req.From, Approval: req.Approval, At: at,
					Approvals: req.Approvals, ApprovalsLane: req.ApprovalsLane,
					StartAt: tui.StartAt{Task: req.Task, Project: req.Project, View: req.View}}, reply))
			}
		},
		Version: currentBuild().Version, Activity: s.activity,
		Quit: func(ask *tuictl.QuitAsk) {
			if p := s.program(); p != nil {
				p.Send(tui.QuitAsked(ask))
			}
		},
		OnEvent: func(e tuictl.Event) {
			ev := tui.RemoteRemade
			if e == tuictl.EventGaveUp {
				ev = tui.RemoteGaveUp
			}
			go func() { // (it must not block: the program's loop stops while an editor runs)
				if p := s.program(); p != nil {
					p.Send(tui.RemoteEventMsg(ev, name))
				}
			}()
		},
	})
	if err != nil {
		return fail(err)
	}
	return s, "", nil
}

// setProgram lets the requests waiting go into p, whose model is c.
func (s *tuiSocket) setProgram(p *tea.Program, c *tui.Closing) {
	if s == nil {
		return
	}
	s.p, s.c = p, c
	close(s.ready)
}

// close stops listening and removes the socket (the TUI ended).
func (s *tuiSocket) close() {
	if s == nil {
		return
	}
	close(s.done)
	s.ln.Close()
}

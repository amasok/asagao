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
// program (tui.Arrived). A TUI started with --name holds the name's lock while it runs.

var (
	tTUIBadName = i18n.New("--name に使えるのは英数字と - _ . だけです (最初は英数字、64 文字まで)",
		"--name may use only letters, digits and - _ . (starting with a letter or a digit, at most 64)")
	tTUINameRunning = i18n.New("名前 %[1]s の asagao はもう動いています (pid %[2]d)。そちらに開くには asagao open --name %[1]s --task …",
		"asagao named %[1]s is already running (pid %[2]d): to open in it, asagao open --name %[1]s --task …")
	tTUINameRunningNoPID = i18n.New("名前 %[1]s の asagao はもう動いています。そちらに開くには asagao open --name %[1]s --task …",
		"asagao named %[1]s is already running: to open in it, asagao open --name %[1]s --task …")
	tTUINoSocket     = i18n.New("外から開く口を作れません: %s", "The socket to open from outside cannot be made: %s")
	tTUINamedNoSock  = i18n.New("名前 %s の外から開く口を作れません: %s", "The socket to open from outside for the name %s cannot be made: %s")
	tTUINameNotHere  = i18n.New("この OS では --name を使えません (動いている TUI に渡せないため)", "--name cannot be used on this system (a running TUI cannot be reached)")
	tTUINameNotFound = i18n.New("名前 %s の asagao の TUI は動いていません", "No asagao TUI named %s is running")
)

// exitNameRunning is the exit code of asagao --name when the name's TUI already runs
// (design-name.md 1.1): the caller opens in it instead of starting one.
const exitNameRunning = 4

// tuiNameLock checks --name and takes its lock (design-name.md 1.1): nil for no name. A TUI
// of the name that runs already ends it with exitNameRunning (and, with --json, a line on
// stdout saying so).
func (a *app) tuiNameLock(cmd *cobra.Command) (*tuictl.NameLock, string, error) {
	name := a.tuiName
	if name == "" && !cmd.Flags().Changed("name") {
		return nil, "", nil
	}
	if !tuictl.ValidName(name) {
		return nil, "", i18n.Errorf(tTUIBadName)
	}
	if !webctl.PeerCheckable() {
		return nil, "", i18n.Errorf(tTUINameNotHere)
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
				Name    string `json:"name"`
				PID     int    `json:"pid,omitempty"`
			}{1, true, name, holder})
		}
		if holder > 0 {
			return nil, "", &exitError{code: exitNameRunning, err: i18n.Errorf(tTUINameRunning, name, holder)}
		}
		return nil, "", &exitError{code: exitNameRunning, err: i18n.Errorf(tTUINameRunningNoPID, name)}
	}
	return lock, dir, nil
}

// tuiSocket is the TUI's socket, listened on before the program exists: the requests wait
// for it (setProgram).
type tuiSocket struct {
	ln    *tuictl.Listener
	ready chan struct{} // closed once p is set
	done  chan struct{} // closed when the TUI ended (what waits gives up)
	p     *tea.Program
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
			return nil, "", i18n.Errorf(tTUINamedNoSock, name, msg)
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
					StartAt: tui.StartAt{Task: req.Task, Project: req.Project, View: req.View}}, reply))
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

// setProgram lets the requests waiting go into p.
func (s *tuiSocket) setProgram(p *tea.Program) {
	if s == nil {
		return
	}
	s.p = p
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

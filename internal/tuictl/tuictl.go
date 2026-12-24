// Package tuictl is how another process (asagao open, MCP's open_in_tui) hands a running
// TUI a place to open (Issue #297, openspec/changes/archive/2026-12-19-tui-open design-socket.md and
// design-name.md): the folder of the TUIs' sockets ($XDG_STATE_HOME/asagao/tui), a socket
// per TUI (<pid>.sock, or n-<key>.sock and the lock n-<key>.lock for a named TUI), the
// requests over it (info, open; status and quit, quit.go), reading the running TUIs and
// choosing one.
//
// It imports neither the TUI nor the CLI: the CLI joins them (it gives Listen a Deliver that
// sends the request into the TUI). It is unix only: elsewhere every function refuses.
package tuictl

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/repoctx"
	"github.com/amasok/asagao/internal/termsafe"
)

const (
	// SubdirName is the folder of the sockets, in $XDG_STATE_HOME/asagao.
	SubdirName = "tui"
	// MaxSockPath is the longest socket path taken (macOS's sun_path holds 104 bytes).
	MaxSockPath = 104
	// MaxRequest is the most a request (or an answer) may hold: three values of 256 bytes,
	// escaped, fit.
	MaxRequest = 4 << 10
	// MaxFolder is the longest folder an answer may give.
	MaxFolder = 1024
	// MaxName is the longest name of a TUI.
	MaxName = 64
	// MaxOpensPerMinute is how many open requests a TUI takes in a minute.
	MaxOpensPerMinute = 10
	// MaxConns is how many connections a TUI answers at once (the others are closed).
	MaxConns = 4
	// MaxRead is how many socket files List reads, and MaxLive how many answering TUIs
	// it keeps.
	MaxRead = 128
	MaxLive = 32
	// ListParallel is how many sockets List asks at once.
	ListParallel = 8
)

var (
	// ConnTimeout is how long a connection may take, in all.
	ConnTimeout = 2 * time.Second
	// DialTimeout is how long List and SendNamed wait for one socket to answer.
	DialTimeout = 300 * time.Millisecond
	// ListTimeout is how long List takes at most, in all.
	ListTimeout = time.Second
	// QueueWait is how long the TUI's socket waits for the TUI's answer to an open before it
	// answers "queued" (the TUI's loop stops while an editor runs).
	QueueWait = 1500 * time.Millisecond
	// FutureSkew is how far in the future an answer's times may be.
	FutureSkew = time.Minute
	// WatchEvery is how often a named TUI checks that its socket is still its own;
	// RemakeEvery and RemakeTries how it makes it again.
	WatchEvery  = 30 * time.Second
	RemakeEvery = time.Second
	RemakeTries = 3
	// LockTries and LockEvery are how TryLockName tries again (the check of a lock by open
	// holds it for a moment); NotAnsweringTries and NotAnsweringEvery how SendNamed tries a
	// named socket whose lock is held.
	LockTries         = 3
	LockEvery         = 50 * time.Millisecond
	NotAnsweringTries = 2
	NotAnsweringEvery = 100 * time.Millisecond
)

// The operations of a request.
const (
	OpInfo   = "info"
	OpOpen   = "open"
	OpStatus = "status" // answered with a Status
	OpQuit   = "quit"   // answered with a QuitAnswer
)

// The states an open is answered with.
const (
	StateOpened = "opened" // the TUI moved to it
	StateHeld   = "held"   // the TUI kept it, to move when the user asks
	StateQueued = "queued" // the TUI did not answer within QueueWait; it has it
)

// The errors a TUI answers with: short fixed marks, never a value it was sent.
const (
	ErrBadRequest = "bad request"
	ErrBadTarget  = "bad target"
	ErrTooMany    = "too many"
	ErrOff        = "off"
)

// Request is one request over a TUI's socket: info, open with where to open, status, or quit
// with until when.
type Request struct {
	V        int    `json:"v"`
	Op       string `json:"op"`
	From     string `json:"from,omitempty"`
	Task     string `json:"task,omitempty"`
	Project  string `json:"project,omitempty"`
	View     string `json:"view,omitempty"`
	Approval string `json:"approval,omitempty"`
	// Approvals opens the list of the approvals; ApprovalsLane (with it only) filters it by
	// that lane (Issue #303 design.md 6.1). A TUI before them refuses the request (it takes
	// no unknown field): they are left out when not set.
	Approvals     bool   `json:"approvals,omitempty"`
	ApprovalsLane string `json:"approvals_lane,omitempty"`
	// Until (Unix milliseconds, quit's only) is when the caller stops waiting for the answer:
	// past it, the TUI does not end for this request.
	Until int64 `json:"until,omitempty"`
}

// known reports whether req, received at now, is a request this TUI takes.
func (req Request) known(now time.Time) bool {
	if req.V != 1 {
		return false
	}
	switch req.Op {
	case OpInfo, OpOpen:
		return req.Until == 0
	case OpStatus:
		return req == Request{V: 1, Op: OpStatus}
	case OpQuit:
		return req.Until > 0 && req.Until <= now.Add(QuitFuture).UnixMilli() &&
			req == Request{V: 1, Op: OpQuit, Until: req.Until}
	}
	return false
}

// Info is what a TUI says of itself (design-socket.md 2.3).
type Info struct {
	PID         int       `json:"pid"`
	PPID        int       `json:"ppid"`
	Name        string    `json:"name"`
	Accepts     bool      `json:"accepts"`
	Store       string    `json:"store"`
	StartedAt   time.Time `json:"started_at"`
	Folder      string    `json:"folder"`
	LastInputAt time.Time `json:"last_input_at"`
}

// Answer is a TUI's answer: its Info, the State of an open, or an Error.
type Answer struct {
	Info  *Info  `json:"info,omitempty"`
	State string `json:"state,omitempty"`
	Error string `json:"error,omitempty"`
}

// Running is a TUI that answered: its socket and what it said.
type Running struct {
	Path string
	Info Info
}

// Kind is how handing a TUI a place to open ended (the CLI makes exit codes of it, MCP the
// reason of its answer).
type Kind string

const (
	KindOpened        Kind = "opened"
	KindHeld          Kind = "held"
	KindQueued        Kind = "queued"
	KindNotRunning    Kind = "not_running"    // no TUI to hand it to (start one)
	KindNotAnswering  Kind = "not_answering"  // the named TUI runs (its lock is held) but does not answer
	KindOff           Kind = "off"            // the TUI has [ui] remote_open = false
	KindTooMany       Kind = "too_many"       // more than MaxOpensPerMinute
	KindBadTarget     Kind = "bad_target"     // the TUI refused the values
	KindAmbiguousLane Kind = "ambiguous_lane" // two TUIs answered with the lane
	KindRefused       Kind = "refused"        // any other refusal
)

// Delivered reports whether the TUI has the place to open.
func (k Kind) Delivered() bool { return k == KindOpened || k == KindHeld || k == KindQueued }

// The reasons of KindNotRunning for a lane (design-name.md 3 章 4).
const (
	ReasonNotRunning   = "not_running"
	ReasonLaneMismatch = "lane_mismatch"
	ReasonOtherStore   = "other_store"
)

// The ways a TUI was chosen.
const (
	ChosenByLane   = "lane"
	ChosenByTo     = "to"
	ChosenByOnly   = "only"
	ChosenByFolder = "folder"
	ChosenByRecent = "recent"
)

// Outcome is how handing a place to open to a TUI ended.
type Outcome struct {
	Kind   Kind
	Reason string   // for KindNotRunning by lane: ReasonNotRunning, ReasonLaneMismatch, ReasonOtherStore
	TUI    *Running // the TUI chosen (nil when there was none)
}

// Event is what a named TUI's socket tells the TUI (to show on the bottom line).
type Event int

const (
	// EventRemade: the socket had been removed or replaced, and was made again.
	EventRemade Event = iota + 1
	// EventGaveUp: it could not be made again; the name was let go (the lock released).
	EventGaveUp
)

var (
	tNotUnix     = i18n.New("この OS では動いている TUI に渡せません", "a running TUI cannot be reached on this system")
	tLongPath    = i18n.New("ソケットのパス %s が長すぎます (%d バイトまで)", "the socket's path %s is too long (at most %d bytes)")
	tNoPeerCheck = i18n.New("この OS ではソケットの相手を確かめられません", "the socket's other end cannot be checked on this system")
	tBadName     = i18n.New("TUI のレーンに使えるのは英数字と - _ . だけです (最初は英数字、64 文字まで)", "a TUI's lane may use only letters, digits and - _ . (starting with a letter or a digit, at most 64)")
	tNoLock      = i18n.New("名前のロックを持っていません", "the name's lock is not held")
	tBadDir      = i18n.New("TUI のソケットのフォルダ %s を使えません (自分だけが使えるフォルダにしてください)", "the folder of the TUIs' sockets %s cannot be used (make it a folder only the user may use)")
	tBadLock     = i18n.New("名前のロック %s を使えません", "the name's lock %s cannot be used")
	tBadInfo     = i18n.New("TUI の待ち受けの情報が正しくありません", "the TUI's information for its socket is not valid")
)

// ValidLane reports whether lane may be a TUI's lane (asagao --lane; the socket's name of
// the TUI): the form of the approvals' lanes (approval.ValidLane, Issue #303), 1 to 64
// ASCII letters, digits, '-', '_' and '.', starting with a letter or a digit. Lanes are
// compared exactly (Prj and prj are two lanes).
func ValidLane(lane string) bool { return approval.ValidLane(lane) }

// NameKey is the key of name in its socket's and lock's file names: the first 16 bytes of
// its SHA-256, in hex (32 characters). Not the name itself: a long name would pass the
// socket path's limit, and macOS's file names do not tell Prj from prj.
func NameKey(name string) string {
	sum := sha256.Sum256([]byte(name))
	return hex.EncodeToString(sum[:16])
}

// StoreMark is the mark of a store (store.db) in Info.Store: the first 8 bytes of the
// SHA-256 of its real path, in hex. A TUI of another store (another XDG_DATA_HOME) is not
// handed anything.
func StoreMark(dbPath string) string {
	p, err := filepath.Abs(dbPath)
	if err != nil {
		p = dbPath
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	} else if r, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
		p = filepath.Join(r, filepath.Base(p)) // (the store not made yet)
	}
	sum := sha256.Sum256([]byte(p))
	return hex.EncodeToString(sum[:8])
}

// FolderKey is the folder a TUI started in dir answers for (design-socket.md 3.1): the
// folder of the .asana.json that repoctx.Find finds, else the root of dir's repository,
// else dir; its real path. A .asana.json that cannot be read is not an error here.
func FolderKey(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = filepath.Clean(dir)
	}
	key := abs
	if c, err := repoctx.Find(abs); err == nil && c != nil && c.Path != "" {
		key = filepath.Dir(c.Path)
	} else if root, ok := repoctx.RepoRoot(abs); ok {
		key = root
	}
	return RealPath(key)
}

// RealPath is dir's absolute path with symbolic links resolved (cleaned when that fails).
// The caller's folder given to Choose goes through it.
func RealPath(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = filepath.Clean(dir)
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return r
	}
	return abs
}

// The file names in the folder of the sockets; nothing else there is read or removed.
var (
	pidSockRE  = regexp.MustCompile(`^[1-9][0-9]{0,9}\.sock$`)
	nameFileRE = regexp.MustCompile(`^n-[0-9a-f]{32}\.(sock|lock)$`)
)

// sockFile is what a socket's file name says: the pid of an unnamed TUI, or the key of a
// named one. ok is false for any other file (a lock among them).
func sockFile(base string) (pid int, key string, ok bool) {
	switch {
	case pidSockRE.MatchString(base):
		n, err := strconv.Atoi(strings.TrimSuffix(base, ".sock"))
		if err != nil || n <= 0 {
			return 0, "", false
		}
		return n, "", true
	case nameFileRE.MatchString(base) && strings.HasSuffix(base, ".sock"):
		return 0, strings.TrimSuffix(strings.TrimPrefix(base, "n-"), ".sock"), true
	}
	return 0, "", false
}

// pidSockName and nameSockName, nameLockName are the file names of a TUI's socket.
func pidSockName(pid int) string      { return strconv.Itoa(pid) + ".sock" }
func nameSockName(name string) string { return "n-" + NameKey(name) + ".sock" }
func nameLockName(name string) string { return "n-" + NameKey(name) + ".lock" }

// validInfo reports whether in, read from the socket of file base, is the answer of a TUI
// to hand things to (design-socket.md 2.5): an unnamed socket's pid is its file name's and
// it has no name; a named socket's name makes its file name's key; the store is the
// caller's; the times are not in the future; the folder is an absolute path a terminal may
// show. Anything else is a socket of someone else's making: it is skipped.
func validInfo(in Info, base, store string, now time.Time) bool {
	pid, key, ok := sockFile(base)
	if !ok || in.PID <= 0 || in.PPID <= 0 {
		return false
	}
	if key == "" {
		if in.PID != pid || in.Name != "" {
			return false
		}
	} else if !ValidLane(in.Name) || NameKey(in.Name) != key {
		return false
	}
	if in.Store != store || store == "" {
		return false
	}
	if in.StartedAt.IsZero() || in.LastInputAt.IsZero() ||
		in.StartedAt.After(now.Add(FutureSkew)) || in.LastInputAt.After(now.Add(FutureSkew)) {
		return false
	}
	f := in.Folder
	if len(f) == 0 || len(f) > MaxFolder || !filepath.IsAbs(f) || !termsafe.Safe(f) ||
		strings.ContainsAny(f, "\n\r\t") {
		return false
	}
	return true
}

// within reports whether dir is folder or inside it (both real, absolute paths).
func within(dir, folder string) bool {
	if dir == folder {
		return true
	}
	if folder == "/" {
		return strings.HasPrefix(dir, "/")
	}
	return strings.HasPrefix(dir, folder+string(filepath.Separator))
}

// newer reports whether a is to be chosen before b among TUIs equally fit: the last input
// later, then started later, then the larger pid.
func newer(a, b Running) bool {
	if !a.Info.LastInputAt.Equal(b.Info.LastInputAt) {
		return a.Info.LastInputAt.After(b.Info.LastInputAt)
	}
	if !a.Info.StartedAt.Equal(b.Info.StartedAt) {
		return a.Info.StartedAt.After(b.Info.StartedAt)
	}
	return a.Info.PID > b.Info.PID
}

// SortRecent sorts list as --list shows it: the last input first.
func SortRecent(list []Running) {
	slices.SortStableFunc(list, func(a, b Running) int {
		switch {
		case newer(a, b):
			return -1
		case newer(b, a):
			return 1
		}
		return 0
	})
}

// Choose picks, from the TUIs List read, the one an unnamed open goes to (design-socket.md
// 3.2, design-name.md 4 章). caller is the caller's folder (a real path, RealPath); to is
// --to's pid (0 for none).
//
//   - to: the TUI with that pid, else the one TUI whose parent has it (a named TUI too: to
//     names it). None, or two parents, is KindNotRunning. ChosenByTo.
//   - otherwise only the TUIs without a name that accept opens are taken: one is
//     ChosenByOnly; those whose folder key holds caller, the deepest key and then the most
//     recent, ChosenByFolder; else the most recent, ChosenByRecent. When none is left but
//     some were left out for remote_open = false, KindOff; else KindNotRunning.
//
// kind is "" when a TUI was chosen.
func Choose(list []Running, caller string, to int) (r Running, chosenBy string, kind Kind) {
	if to > 0 {
		for _, x := range list {
			if x.Info.PID == to {
				if !x.Info.Accepts {
					return x, ChosenByTo, KindOff
				}
				return x, ChosenByTo, ""
			}
		}
		var byParent []Running
		for _, x := range list {
			if x.Info.PPID == to {
				byParent = append(byParent, x)
			}
		}
		if len(byParent) != 1 {
			return Running{}, "", KindNotRunning
		}
		if !byParent[0].Info.Accepts {
			return byParent[0], ChosenByTo, KindOff
		}
		return byParent[0], ChosenByTo, ""
	}
	var cands []Running
	off := false
	for _, x := range list {
		if x.Info.Name != "" {
			continue
		}
		if !x.Info.Accepts {
			off = true
			continue
		}
		cands = append(cands, x)
	}
	switch len(cands) {
	case 0:
		if off {
			return Running{}, "", KindOff
		}
		return Running{}, "", KindNotRunning
	case 1:
		return cands[0], ChosenByOnly, ""
	}
	best, found := Running{}, false
	for _, x := range cands {
		if !within(caller, x.Info.Folder) {
			continue
		}
		if !found || len(x.Info.Folder) > len(best.Info.Folder) ||
			len(x.Info.Folder) == len(best.Info.Folder) && newer(x, best) {
			best, found = x, true
		}
	}
	if found {
		return best, ChosenByFolder, ""
	}
	best = cands[0]
	for _, x := range cands[1:] {
		if newer(x, best) {
			best = x
		}
	}
	return best, ChosenByRecent, ""
}

// kindOf is the Kind of a TUI's answer to an open.
func kindOf(a Answer) Kind {
	switch {
	case a.Error == ErrOff:
		return KindOff
	case a.Error == ErrTooMany:
		return KindTooMany
	case a.Error == ErrBadTarget:
		return KindBadTarget
	case a.Error != "":
		return KindRefused
	case a.State == StateOpened:
		return KindOpened
	case a.State == StateHeld:
		return KindHeld
	case a.State == StateQueued:
		return KindQueued
	}
	return KindRefused
}

// pickNamed is the TUI of name among those that answered (design-name.md 1.1): none is
// KindNotRunning, two or more KindAmbiguousLane (hand it to none of them).
func pickNamed(answered []Running, name string) (Running, Kind) {
	var hit []Running
	for _, r := range answered {
		if r.Info.Name == name {
			hit = append(hit, r)
		}
	}
	switch len(hit) {
	case 0:
		return Running{}, KindNotRunning
	case 1:
		return hit[0], ""
	}
	return Running{}, KindAmbiguousLane
}

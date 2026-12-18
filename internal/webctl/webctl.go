// Package webctl is how `asagao web open` reaches a running asagao web (Issue #247,
// openspec/changes/web-passkey-approval design-web.md 4 章): the folder of its lock and
// socket ($XDG_RUNTIME_DIR/asagao, else $XDG_STATE_HOME/asagao), the lock that says it is
// running (web.lock), the socket that hands out a one-time URL (web.sock, 0600, the same
// uid only), and starting it in the background (`asagao web --serve`).
//
// It is unix only: elsewhere every function refuses (asagao web does not run there).
package webctl

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/i18n"
)

const (
	// LockName and SockName are the lock and the socket in Dir.
	LockName = "web.lock"
	SockName = "web.sock"
	// MaxSockPath is the longest socket path taken (macOS's sun_path holds 104 bytes).
	MaxSockPath = 104
	// MaxRequest is the most a request (or an answer) may hold.
	MaxRequest = 1 << 10
	// ConnTimeout is how long a connection may take, in all.
	ConnTimeout = 2 * time.Second
	// SpawnWait is how long `web open` waits for the socket of the asagao web it started.
	SpawnWait = 5 * time.Second
)

// request is what `web open` asks over the socket: a URL that opens Path once.
type request struct {
	V    int    `json:"v"`
	Op   string `json:"op"`
	Path string `json:"path"`
}

// answer is the socket's answer: the URL, or why there is none.
type answer struct {
	URL   string `json:"url,omitempty"`
	Error string `json:"error,omitempty"`
}

var (
	tNotUnix      = i18n.New("asagao web は Windows では動きません", "asagao web does not run on Windows")
	tBadDir       = i18n.New("asagao web のフォルダ %s を使えません: %w", "asagao web's folder %s cannot be used: %w")
	tSymlink      = i18n.New("シンボリックリンクです", "it is a symbolic link")
	tNotDir       = i18n.New("フォルダではありません", "it is not a folder")
	tNotOwn       = i18n.New("自分の持ち物ではありません", "it is not the user's own")
	tTooOpen      = i18n.New("ほかの人が使えます (0700 にしてください)", "others can use it (make it 0700)")
	tOpenParent   = i18n.New("ほかの人が書けるフォルダです (sticky でもありません)。その下に置かないでください", "others can write to it (and it is not sticky); do not put it under it")
	tNotOwnParent = i18n.New("自分のものでも root のものでもないフォルダです。その下に置かないでください", "it is neither the user's own nor root's; do not put it under it")
	tLongPath     = i18n.New("ソケットのパス %s が長すぎます (%d バイトまで)", "the socket's path %s is too long (at most %d bytes)")
	tStaleSocket  = i18n.New("%s が自分のソケットではないので消しません", "%s is not the user's own socket; it is not removed")
	tBadPath      = i18n.New("開けるのは / か /a/<承認の ID> だけです: %q", "only / or /a/<approval ID> can be opened: %q")
	tNotRunning   = i18n.New("asagao web が応えません: %w", "asagao web does not answer: %w")
	tBadAnswer    = i18n.New("asagao web の答えが読めません", "asagao web's answer cannot be read")
	tRefused      = i18n.New("asagao web が断りました: %s", "asagao web refused: %s")
	tOtherUser    = i18n.New("ソケットの相手が別のユーザーです", "the socket's other end is another user")
	tNoPeerCheck  = i18n.New("この OS ではソケットの相手を確かめられません", "the socket's other end cannot be checked on this system")
	tNoPeerPID    = i18n.New("この OS ではソケットの相手の pid を取れません", "the pid of the socket's other end cannot be taken on this system")
	tNoExecutable = i18n.New("asagao の実行ファイルが見つかりません: %w", "asagao's executable cannot be found: %w")
)

// ValidPath reports whether path is a page a URL may be asked for: /, /l/<lane> (the list
// filtered by a lane, approval.ValidLane) or /a/<approval ID> (not an entry's ID with #).
// Whether the approval exists is left to the page.
func ValidPath(path string) bool {
	if path == "/" {
		return true
	}
	if lane, ok := strings.CutPrefix(path, "/l/"); ok {
		return approval.ValidLane(lane)
	}
	id, ok := strings.CutPrefix(path, "/a/")
	return ok && approval.ValidID(id) && !strings.Contains(id, "#")
}

// validURL reports whether u is a URL asagao web gives for path:
// http://localhost:<port><path>?t=<token>, nothing a terminal or a browser reads otherwise.
func validURL(u, path string) bool {
	rest, ok := strings.CutPrefix(u, "http://localhost:")
	if !ok || len(u) > MaxRequest {
		return false
	}
	for _, r := range u {
		if r <= ' ' || r >= 0x7f {
			return false
		}
	}
	port, tail, ok := strings.Cut(rest, "/")
	if !ok || port == "" || strings.Trim(port, "0123456789") != "" {
		return false
	}
	tok, ok := strings.CutPrefix("/"+tail, path+"?t=")
	return ok && tok != "" && strings.Trim(tok, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_") == ""
}

// encode is v as one line of JSON.
func encode(v any) []byte {
	b, _ := json.Marshal(v)
	return append(b, '\n')
}

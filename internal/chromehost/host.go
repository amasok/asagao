// Package chromehost is the host of asagao's Chrome extension (Issue #367, openspec/changes/
// chrome-extension-view design.md): Chrome starts `asagao chrome host`, which answers the
// extension's messages on its standard input and output from the local store. It reads
// through Reader, and by itself sends nothing anywhere, reads no token and starts no
// program. The two things more are functions the cli gives it: getting a task the user asked
// for from Asana (Options.PullTask), and writing a comment in the local conversation of the
// task in front, as chrome (Options.AddComment; Issue #436). Nothing it writes goes to Asana.
package chromehost

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// ExtensionID is the only extension the host answers: what Chrome makes of the public key in
// the extension's manifest (internal/chromesetup/extension; a test of internal/cli compares
// them). The private key was not kept.
const ExtensionID = "phllaladfgfloaplakgfjpcifjhepdjb"

// Origin is what Chrome gives the host as its first argument when that extension calls.
const Origin = "chrome-extension://" + ExtensionID + "/"

// protocolVersion is the version of the messages. It goes up when what is there changes
// its meaning or goes, and when a command or an argument is added; not for a new item of an
// answer, which the extension ignores. 2 added the argument "of" of page, 3 the command
// add_comment (Issue #436).
const protocolVersion = 3

// oldestProtocol is the oldest version still taken: since it, commands and arguments were
// only added. An extension of an earlier asagao goes on working, and is answered in the
// version it asked in (it takes no other).
const oldestProtocol = 1

// commandTimeout is how long one command may take.
const commandTimeout = 10 * time.Second

// Options are what the host is started with.
type Options struct {
	// Open opens the store to read only. It is asked at the first command, and again at the
	// next one after it failed. A Code it returns is the answer.
	Open func(ctx context.Context) (*Store, error)
	// Busy reports whether an error of the store is its lock.
	Busy func(err error) bool
	// PullTask gets the Asana task gid into the store. It limits its own time, and returns
	// soon once ctx is done, whatever still goes on. Its error is a Code, or one of the store.
	PullTask func(ctx context.Context, gid string) error
	// AddComment adds text to the local conversation of the Asana task gid, as the Chrome
	// extension's user, while the comments they wrote there from Chrome are still mine; when
	// they are not, it has worked if the newest of them since is the same text, and is
	// CodeCommentChanged otherwise. Its error is a Code, or one of the store.
	AddComment func(ctx context.Context, gid, text string, mine readmodel.CommentsMine) error
	// Version is asagao's; Extension the hash of the extension's files in it.
	Version, Extension string
	// Log gets the command and the Code of each failure, and nothing else: no name, text or
	// path (where Chrome keeps it is not documented).
	Log io.Writer
	Now func() time.Time
}

// command is what the host does for one name.
type command struct {
	name string
	// writes: it may write to the store. It is then taken only as the first message, and the
	// host ends after it: what may write does not stay, nor keeps other commands waiting.
	writes bool
	// since is the version of the messages it came with (0: the first): asked in an older
	// one, it is not known.
	since int
	run   func(ctx context.Context, h *host, r request) (any, error)
}

// commands are all there are: a name not here is CodeUnknownCommand.
var commands = []command{
	{name: "hello", run: hello},
	{name: "poll", run: poll},
	{name: "page", run: page},
	{name: "local", run: local},
	{name: "project", run: project},
	{name: "task", run: task},
	{name: "queue", run: queue},
	{name: "answer", run: answer},
	{name: "pull_task", run: pullTask, writes: true},
	{name: "add_comment", run: addComment, writes: true, since: 3},
}

// request is a message of the extension, checked.
type request struct {
	v    int // the version of the messages it is in, which the answer is in too
	id   int64
	lang string // "ja" or "en"
	cmd  string
	args json.RawMessage // nil when there are none
}

// language is the language of the few words the host makes (who, and what they did).
func (r request) language() i18n.Lang {
	if r.lang == "en" {
		return i18n.En
	}
	return i18n.Ja
}

type response struct {
	V     int        `json:"v"`
	ID    int64      `json:"id"`
	OK    bool       `json:"ok"`
	Data  any        `json:"data,omitempty"`
	Error *errorBody `json:"error,omitempty"`
}

type errorBody struct {
	Code Code `json:"code"`
	// Supported is the version of the messages the host knows (CodeProtocol).
	Supported int `json:"supported,omitempty"`
}

// host is one run: the store it opened, and what it remembers between two commands.
type host struct {
	opt     Options
	store   *Store
	replies repliesSeen

	in    io.Reader
	asked int         // how many messages came, the present one included
	last  bool        // no message is taken after the present one
	gone  atomic.Bool // the input ended while a command ran: nobody waits for the answer
}

// Serve answers the messages of in, one by one in their order, on out until in ends. It
// also ends after a message too large, after a command that may write, and once the store is
// newer than this asagao: Chrome then starts the asagao that is installed now. Only an out
// that cannot be written is an error.
func Serve(ctx context.Context, in io.Reader, out io.Writer, opt Options) error {
	h := &host{opt: opt, in: in}
	defer h.close()
	for {
		body, err := readMessage(in)
		h.asked++
		if errors.Is(err, errTooLarge) {
			h.log("", CodeTooLarge)
			return h.write(out, "", failure(request{}, CodeTooLarge))
		}
		if err != nil {
			return nil // it ended, between two messages or within one
		}
		name, res := h.answer(ctx, body)
		if h.gone.Load() {
			return nil
		}
		if err := h.write(out, name, res); err != nil {
			return err
		}
		if h.last || res.Error != nil && res.Error.Code == CodeNewStore {
			return nil
		}
	}
}

// write sends res, or CodeTooLarge in its place when it is too long.
func (h *host) write(out io.Writer, name string, res response) error {
	err := writeMessage(out, res)
	if errors.Is(err, errTooLarge) {
		h.log(name, CodeTooLarge)
		err = writeMessage(out, failure(request{v: res.V, id: res.ID}, CodeTooLarge))
	}
	if err != nil {
		return errors.New("the answer could not be written")
	}
	return nil
}

// answer is the answer to the message body, and the name of its command ("" when it is
// none of commands).
func (h *host) answer(ctx context.Context, body []byte) (string, response) {
	r, err := parseRequest(body)
	if err != nil {
		code := codeOf(err, nil)
		h.log("", code)
		return "", failure(r, code)
	}
	for _, c := range commands {
		if c.name != r.cmd || r.v < c.since {
			continue
		}
		if c.writes {
			if h.asked != 1 {
				h.log(c.name, CodeBadRequest)
				return c.name, failure(r, CodeBadRequest)
			}
			h.last = true // (it limits its own time)
		} else {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, commandTimeout)
			defer cancel()
		}
		data, err := h.run(ctx, c, r)
		if err != nil {
			code := codeOf(err, h.opt.Busy)
			if ctx.Err() != nil {
				code = CodeBusy // (whatever SQLite says of a read that was stopped)
			}
			if !h.gone.Load() { // (what was stopped did not fail)
				h.log(c.name, code)
			}
			return c.name, failure(r, code)
		}
		return c.name, response{V: r.v, ID: r.id, OK: true, Data: data}
	}
	h.log("", CodeUnknownCommand)
	return "", failure(r, CodeUnknownCommand)
}

// run runs c over the store, opened first if it is not. The version of the store is looked
// at before every command, and again when one failed: another asagao may migrate it at any
// time, and what this one then reads is not to be trusted. A panic is CodeInternal: its
// trace is not to be on stderr (Options.Log), and the next command may do.
func (h *host) run(ctx context.Context, c command, r request) (_ any, err error) {
	defer func() {
		if recover() != nil {
			err = CodeInternal
		}
	}()
	if h.store == nil {
		st, err := h.opt.Open(ctx)
		if err != nil {
			return nil, err
		}
		h.store = st
	} else if err := h.checkSchema(ctx); err != nil {
		return nil, err
	}
	data, err := c.run(ctx, h, r)
	if err != nil {
		if e := h.checkSchema(ctx); errors.Is(e, CodeNewStore) {
			return nil, e
		}
		return nil, err
	}
	return data, nil
}

func (h *host) checkSchema(ctx context.Context) error {
	changed, err := h.store.Reader.SchemaChanged(ctx)
	if err == nil && changed {
		err = CodeNewStore
	}
	return err
}

func (h *host) close() {
	if h.store != nil {
		_ = h.store.Close()
	}
}

// log writes the failure of command name ("" when the message named none) to the log.
func (h *host) log(name string, code Code) {
	if h.opt.Log == nil {
		return
	}
	if name == "" {
		name = "-"
	}
	fmt.Fprintf(h.opt.Log, "asagao chrome host: %s: %s\n", name, code)
}

// failure is the answer to r that says code, in the version r asked in: the present one when
// that is not known, or is none the host takes.
func failure(r request, code Code) response {
	e := &errorBody{Code: code}
	if code == CodeProtocol {
		e.Supported = protocolVersion
	}
	v := r.v
	if v < oldestProtocol || v > protocolVersion {
		v = protocolVersion
	}
	return response{V: v, ID: r.id, Error: e}
}

// maxID is the largest id: the largest whole number JavaScript counts exactly to.
const maxID = 1<<53 - 1

// parseRequest checks the message body. Its error is CodeProtocol for a version of the
// messages the host does not take (oldestProtocol to protocolVersion), looked at before
// anything else (its other items may be new), else
// CodeBadRequest; the request has the id then too, when it could be read.
func parseRequest(body []byte) (request, error) {
	var r request
	var items map[string]json.RawMessage
	if !utf8.Valid(body) || json.Unmarshal(body, &items) != nil {
		return r, CodeBadRequest
	}
	id, idOK := wholeNumber(items["id"])
	if idOK = idOK && id <= maxID; idOK {
		r.id = id
	}
	v, ok := items["v"]
	if !ok || !digits(v) {
		return r, CodeBadRequest
	}
	n, ok := wholeNumber(v)
	if !ok || n < oldestProtocol || n > protocolVersion {
		return r, CodeProtocol
	}
	r.v = int(n)
	for k := range items {
		switch k {
		case "v", "id", "lang", "cmd", "args":
		default:
			return r, CodeBadRequest
		}
	}
	if !idOK || !text(items["lang"], &r.lang) || !text(items["cmd"], &r.cmd) || (r.lang != "ja" && r.lang != "en") {
		return r, CodeBadRequest
	}
	r.args = items["args"]
	return r, nil
}

// decodeArgs reads the arguments of r into v (a pointer to a struct): an object with no
// items v does not have; none at all is an empty one.
func decodeArgs(r request, v any) error {
	if r.args == nil {
		return nil
	}
	if r.args[0] != '{' { // (a RawMessage has no space around it)
		return CodeBadRequest
	}
	dec := json.NewDecoder(bytes.NewReader(r.args))
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil {
		return CodeBadRequest
	}
	return nil
}

// digits reports whether b is a whole number of 0 or more, written plainly.
func digits(b []byte) bool {
	return len(b) > 0 && len(bytes.Trim(b, "0123456789")) == 0
}

func wholeNumber(b []byte) (int64, bool) {
	var n int64
	if !digits(b) || json.Unmarshal(b, &n) != nil {
		return 0, false
	}
	return n, true
}

// text reads the JSON string b into s.
func text(b []byte, s *string) bool {
	return len(b) > 0 && b[0] == '"' && json.Unmarshal(b, s) == nil
}

// Package audit writes the record of the writes (Issue #190, openspec/changes/archive/2026-12-07-audit-log):
// one JSON line for each write queued in the outbox, sent (or not) by a push, or refused
// by a tool, appended to the file [audit] file names. It holds who writes (Who, carried by
// the context), the mark of the push's own rewrites (Internal), the mark of one call of an
// entry point (call), the line (Record) and how its strings are bounded, escaped and freed
// of secrets, and Log, which reads [audit] at each line and appends it.
//
// The record is for reading afterwards, never for deciding a write: a line that cannot be
// written is told, and the write goes ahead (design.md 0.3, 5).
package audit

import (
	"context"
	"crypto/rand"
	"sync/atomic"
)

// Who is who writes: the entry point (By: desk.ByTUI, ByCLI, ByCLIAgent, ByMCPClient(name))
// and its tool (Tool: MCP's tool name, the CLI's command words, the TUI's outbox kind).
// The entry points put it in the context of each write (design-record.md 2.1).
type Who struct {
	By   string
	Tool string
}

// ByWeb is Who.By of asagao web, the browser's human entry point (Issue #247): it only
// approves with a passkey (app.Approvals.ApproveVerified); the store refuses its other
// writes. Only internal/webui puts it in a context (archtest).
const ByWeb = "web"

type whoKey struct{}
type internalKey struct{}
type callKey struct{}

// WithWho returns ctx carrying w.
func WithWho(ctx context.Context, w Who) context.Context {
	return context.WithValue(ctx, whoKey{}, w)
}

// WhoFrom returns the Who ctx carries, if any.
func WhoFrom(ctx context.Context) (Who, bool) {
	w, ok := ctx.Value(whoKey{}).(Who)
	return w, ok
}

// Internal returns ctx marked as the push's own: the rewrites of the store under it (a
// created task moved, a check done again, a local gid replaced) are not queued writes,
// and write no queued line (design-record.md 2.1).
func Internal(ctx context.Context) context.Context {
	return context.WithValue(ctx, internalKey{}, true)
}

// IsInternal reports whether ctx is marked by Internal.
func IsInternal(ctx context.Context) bool {
	b, _ := ctx.Value(internalKey{}).(bool)
	return b
}

// PushDrop says what the push's wrapper is deciding when the store drops entries with
// the one it decides (design-record.md 2.2): the entries a sent delete, a target gone or a
// refused send takes with it. Under Internal, the store writes the discarded line of
// each entry it drops but Self (whose line is the wrapper's), with Reason, By and Tool.
type PushDrop struct {
	Reason Reason
	By     string
	Tool   string
	// Self is the entry the wrapper writes the line of itself (0: none).
	Self int64
}

type pushDropKey struct{}

// WithPushDrop returns ctx carrying d.
func WithPushDrop(ctx context.Context, d PushDrop) context.Context {
	return context.WithValue(ctx, pushDropKey{}, d)
}

// PushDropFrom returns the PushDrop ctx carries, if any.
func PushDropFrom(ctx context.Context) (PushDrop, bool) {
	d, ok := ctx.Value(pushDropKey{}).(PushDrop)
	return d, ok
}

// call is one call of an entry point (an MCP tool, a CLI command): its mark, written in
// the lines it makes, and how many queued and result lines it made (design-record.md 2.3:
// a call that made none and failed is refused).
type call struct {
	id    string
	lines atomic.Int64
}

// callIDLen is how many characters the mark of a call has.
const callIDLen = 16

const callAlphabet = "0123456789abcdefghijklmnopqrstuvwxyz"

// WithCall returns ctx carrying a new call, with a random mark of callIDLen characters.
func WithCall(ctx context.Context) context.Context {
	return context.WithValue(ctx, callKey{}, &call{id: newCallID()})
}

// CallID is the mark of the call ctx carries ("" when none).
func CallID(ctx context.Context) string {
	if c, ok := ctx.Value(callKey{}).(*call); ok {
		return c.id
	}
	return ""
}

// CallLines is how many queued and result lines were made under the call ctx carries
// (whether [audit] is on or not, and whether they could be written or not: it counts what
// the call did). 0 when ctx carries no call.
func CallLines(ctx context.Context) int {
	if c, ok := ctx.Value(callKey{}).(*call); ok {
		return int(c.lines.Load())
	}
	return 0
}

func countLine(ctx context.Context) {
	if c, ok := ctx.Value(callKey{}).(*call); ok {
		c.lines.Add(1)
	}
}

func newCallID() string {
	b := make([]byte, callIDLen)
	_, _ = rand.Read(b) // crypto/rand.Read does not fail (Go 1.24)
	for i := range b {
		b[i] = callAlphabet[int(b[i])%len(callAlphabet)]
	}
	return string(b)
}

type notifyKey struct{}

// WithNotify returns ctx carrying tell: Log.Write calls it with what it returns when that
// is not nil (the line could not be written, [audit] is wrong, ...), so that the entry point
// that made ctx tells it where it tells things (design.md 5), whatever wrote the line (the
// store, a push). tell may be called from any goroutine.
func WithNotify(ctx context.Context, tell func(error)) context.Context {
	return context.WithValue(ctx, notifyKey{}, tell)
}

// notify tells err to ctx's WithNotify, if any.
func notify(ctx context.Context, err error) {
	if err == nil {
		return
	}
	if tell, ok := ctx.Value(notifyKey{}).(func(error)); ok && tell != nil {
		tell(err)
	}
}

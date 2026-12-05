// Package agentask hands a question about a task to the agent of [agent] and takes its
// answer (Issue #173, openspec/changes/archive/2026-12-05-ask-agent design-command.md): by running the
// command of the settings (unix only), or through a shared folder (design-folder.md,
// NewFolder). The entry points do not run commands themselves
// (os/exec): they ask through an Asker.
//
// Neither the text handed over (the task was written by other people) nor the answer is
// trusted: the text only goes to the standard input, and the answer is cut to MaxAnswer,
// made valid UTF-8 and passed through termsafe. asagao does nothing with what it says.
package agentask

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/termsafe"
)

// Asker asks an agent: text is the whole question (app.Query.AskText). Ask returns once
// whatever it started has stopped, also when ctx is done.
type Asker interface {
	Ask(ctx context.Context, text string) (Answer, error)
}

// Answer is the agent's answer.
type Answer struct {
	Text      string // valid UTF-8, through termsafe
	Truncated bool   // cut at MaxAnswer
	Took      time.Duration
}

// MaxAnswer is the most bytes of an answer kept.
const MaxAnswer = 64 << 10

// minutes is d as the error says it ("5 分", "30 秒").
func minutes(d time.Duration) string {
	switch {
	case d >= time.Minute && d%time.Minute == 0:
		return fmt.Sprintf("%d 分", d/time.Minute)
	case d%time.Second == 0:
		return fmt.Sprintf("%d 秒", d/time.Second)
	}
	return d.String()
}

// clean is the answer of b: within MaxAnswer bytes, not cutting a character, with invalid
// UTF-8 replaced and terminal control characters dropped (line breaks and tabs stay).
func clean(b []byte) (text string, truncated bool) {
	if len(b) > MaxAnswer {
		n := MaxAnswer
		// Back to the start of the character at the cut (at most UTFMax-1 bytes: bytes that
		// start nothing are invalid UTF-8, replaced below anyway).
		for i := 1; i < utf8.UTFMax && n > 0 && !utf8.RuneStart(b[n]); i++ {
			n--
		}
		if !utf8.RuneStart(b[n]) {
			n = MaxAnswer
		}
		b, truncated = b[:n], true
	}
	return termsafe.String(strings.ToValidUTF8(string(b), "�")), truncated
}

package app

import (
	"strings"

	"github.com/amasok/asagao/internal/i18n"
)

// The text of a request a watching agent took (Issue #361, openspec/changes/archive/2026-12-23-agent-watch
// design-ask.md 3 章, design.md 4.4): AskText's for an agent that has tools and the user's
// tokens, smaller, as some clients cut a tool's answer.

const (
	// MaxAskWatcherText is the whole text of a request, in bytes.
	MaxAskWatcherText = 48 << 10
	// askWatcherHistoryMax is its section of the conversation so far, in bytes.
	askWatcherHistoryMax = 16 << 10
)

// askTextMax is the most bytes of the text of in.
func askTextMax(in AskInput) int {
	if in.For == AskForWatcher {
		return MaxAskWatcherText
	}
	return MaxAskText
}

// askHistoryOf is the section of the conversation so far of in.
func askHistoryOf(w askWords, in AskInput) string {
	if in.For == AskForWatcher {
		return askHistoryIn(w, in.History, askWatcherHistoryMax)
	}
	return askHistory(w, in.History)
}

// askHeadingOf is what the heading of the material names: a watcher is told the gid, as the
// heading is outside the marker and other people write the name (which is inside too).
func askHeadingOf(in AskInput, name, gid string) string {
	if in.For == AskForWatcher {
		return gid
	}
	return askHeadingName(name)
}

// askWatcherPreface is what the preface says a watcher may do.
func askWatcherPreface(l i18n.Lang, in AskInput, material bool) string {
	section := tAskSectionTask
	if material {
		section = tAskSectionMaterial
	}
	var b strings.Builder
	b.WriteString(tAskWatcherTools.F(l, section.In(l)))
	b.WriteString(tAskWatcherNoApproval.In(l))
	b.WriteString(tAskWatcherUndo.In(l))
	if in.AnswerWith != "" {
		b.WriteString(tAskWatcherAnswer.F(l, in.AnswerWith))
	}
	if in.ReadWith != "" {
		b.WriteString(tAskWatcherRead.F(l, MaxAskWatcherText>>10, in.ReadWith))
	}
	return b.String()
}

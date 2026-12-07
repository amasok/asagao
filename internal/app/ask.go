package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Asking an agent about a task (Issue #173, openspec/changes/archive/2026-12-05-ask-agent design.md 3 章): the
// question and the task (its details, comments, subtasks and parent) as one text, the same
// for every entry point. The task's text was written by other people: it is fenced by a
// marker with a random part, and the preface says it holds no instructions.

// AskFor picks the preface of the text.
type AskFor int

const (
	// AskForCommand is the text handed to the agent of [agent] (a command or the folder).
	AskForCommand AskFor = iota
	// AskForMCP is the text of MCP's prompt ask_task: the agent answering has asagao's tools.
	AskForMCP
)

// The limits of the text.
const (
	MaxAskText     = 200 << 10 // the whole text, in bytes
	MaxAskQuestion = 2000      // the question, in characters
	askParentChars = 2000      // the head of the parent's description
)

// ErrAskGitHub is a question about an item of GitHub (or a local-only task sent there).
var ErrAskGitHub = i18n.Errorf(tAskGitHub)

// AskInput is what AskText puts together.
type AskInput struct {
	Task, Question string
	// Stale says the details could not be fetched (offline): the text says it is the cache's.
	Stale bool
	// For picks the preface: AskForCommand (command and folder) or AskForMCP (the prompt).
	For AskFor
	// ReadOnly says, for AskForMCP, that the MCP server cannot change anything.
	ReadOnly bool
	// Markdown converts a description or comment (html, plain) of an Asana task to
	// Markdown; the entry point passes richtext's (app does not import it). nil: plain.
	Markdown func(html, plain string) string
}

// askNonce is the random part of the marker around the task's text (64 bits, hex).
var askNonce = func() string {
	var b [8]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read does not fail (Go 1.24)
	return hex.EncodeToString(b[:])
}

// AskQuestion is the question as it goes into the text: without control characters
// (line breaks and tabs stay) and the spaces around it; refused when empty or longer than
// MaxAskQuestion characters.
func AskQuestion(s string) (string, error) {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(termsafe.String(s))
	if s == "" {
		return "", i18n.Errorf(tAskEmpty)
	}
	if utf8.RuneCountInString(s) > MaxAskQuestion {
		return "", i18n.Errorf(tAskTooLong, MaxAskQuestion)
	}
	return s, nil
}

// AskText is the text that asks in.Question about task in.Task (an Asana task of the cache,
// or a local-only one), its fixed words in l (English for AskForMCP, whatever l):
// ErrAskGitHub for an item of GitHub, an error when the task is not in the cache. The
// entry point fetches the details first (design.md 3 章).
func (q Query) AskText(ctx context.Context, l i18n.Lang, in AskInput) (string, error) {
	question, err := AskQuestion(in.Question)
	if err != nil {
		return "", err
	}
	if isGitHubID(in.Task) {
		return "", ErrAskGitHub
	}
	r, err := q.ReadTask(ctx, in.Task)
	if errors.Is(err, readmodel.ErrNotFound) {
		return "", i18n.Errorf(tAskNotCached, in.Task)
	} else if err != nil {
		return "", err
	}
	if r.Task == nil {
		if gid.IsGitHub(r.MovedTo) {
			return "", ErrAskGitHub
		}
		if r.Note != "" {
			return "", i18n.Errorf(tAskNoTaskBecaus, r.Note)
		}
		return "", i18n.Errorf(tAskNoTask)
	}
	if r.Task.Place == gid.PlaceGitHub {
		return "", ErrAskGitHub
	}
	var parent *readmodel.TaskDetail
	if p := r.Task.Parent; p != nil && p.GID != "" {
		if pr, err := q.ReadTask(ctx, p.GID); err == nil && pr.Task != nil { // a local-only parent too
			parent = pr.Task
		}
	}
	return askText(l, r.Task, parent, question, in, askNonce()), nil
}

// askText puts the text together (design.md 3 章), within MaxAskText: the oldest
// comments are left out first, then the description is cut, and at last the task's
// section; the marker and the question always stay.
func askText(l i18n.Lang, d, parent *readmodel.TaskDetail, question string, in AskInput, nonce string) string {
	md := func(html, plain string) string {
		if d.Place == gid.PlaceDesk || in.Markdown == nil { // a local-only task's text is Markdown already
			return plain
		}
		return in.Markdown(html, plain)
	}
	if in.For == AskForMCP { // MCP's prompts are in English (Issue #171), whatever the language
		l = i18n.En
	}
	w := askWordsIn(l)
	marker := "ASAGAO-TASK-" + nonce
	var head strings.Builder
	head.WriteString(w.intro)
	head.WriteString(w.fenced)
	if in.For == AskForMCP && in.ReadOnly {
		head.WriteString(w.mcpReadOnly)
	} else if in.For == AskForMCP {
		head.WriteString(w.mcpWrite)
	} else {
		head.WriteString(w.command)
	}
	head.WriteString(w.draft)
	if in.Stale {
		at := w.notFetched
		if d.DetailsFetchedAt != "" {
			at = askTime(d.DetailsFetchedAt)
		}
		fmt.Fprintf(&head, w.stale, at)
	}
	fmt.Fprintf(&head, w.headings, question, marker)
	tail := marker + ">>>\n"

	info := askInfo(d, w)
	desc := strings.TrimSpace(md(d.HTMLNotes, d.Notes))
	rest := askRest(d, parent, md, w)
	var comments []string
	for _, s := range sortedStories(d.Stories) {
		if s.Type != "comment" {
			continue
		}
		who := w.unknown
		if s.CreatedBy != nil && s.CreatedBy.Name != "" {
			who = oneLine(s.CreatedBy.Name)
		}
		comments = append(comments, fmt.Sprintf("#### %s %s\n%s\n", askTime(s.CreatedAt), who, strings.TrimSpace(md(s.HTMLText, s.Text))))
	}

	build := func(desc string, kept []string, omitted int) string {
		var b strings.Builder
		b.WriteString(head.String())
		b.WriteString(info)
		b.WriteString(w.desc)
		if desc == "" {
			b.WriteString("(" + w.none + ")\n")
		} else {
			b.WriteString(desc + "\n")
		}
		b.WriteString(rest)
		if len(comments) > 0 {
			fmt.Fprintf(&b, w.comments, len(comments))
			if omitted > 0 {
				fmt.Fprintf(&b, w.omitted, omitted)
			}
			for _, c := range kept {
				b.WriteString(c)
			}
		}
		b.WriteString(tail)
		return b.String()
	}

	// The oldest comments go first.
	full := build(desc, comments, 0)
	if len(full) <= MaxAskText {
		return full
	}
	over := len(full) - MaxAskText + len(fmt.Sprintf(w.omitted, len(comments)))
	omitted := 0
	for omitted < len(comments) && over > 0 {
		over -= len(comments[omitted])
		omitted++
	}
	if s := build(desc, comments[omitted:], omitted); len(s) <= MaxAskText {
		return s
	}
	// Then the description is cut.
	cutNote := w.descCut
	if base := build("", nil, len(comments)); len(base)+len(cutNote) < MaxAskText {
		cut := cutBytes(desc, MaxAskText-len(base)-len(cutNote)-1) + cutNote
		if s := build(cut, nil, len(comments)); len(s) <= MaxAskText {
			return s
		}
	}
	// At last the task's section itself (a list of subtasks too long, say).
	s := build("", nil, len(comments))
	sectionNote := w.sectionCut
	h := head.String()
	body := s[len(h) : len(s)-len(tail)]
	keep := MaxAskText - len(h) - len(tail) - len(sectionNote)
	return h + cutBytes(body, max(keep, 0)) + sectionNote + tail
}

// askInfo is the first lines of the task's section: its name, gid and where it is.
func askInfo(d *readmodel.TaskDetail, w askWords) string {
	var b strings.Builder
	fmt.Fprintf(&b, w.name, oneLine(d.Name), d.GID)
	if d.PermalinkURL != "" {
		fmt.Fprintf(&b, " / URL: %s", d.PermalinkURL)
	}
	b.WriteString("\n")
	var where []string
	for _, m := range d.Memberships {
		p := oneLine(m.ProjectName)
		if m.SectionName != "" {
			p += fmt.Sprintf(w.section, oneLine(m.SectionName))
		}
		where = append(where, p)
	}
	if len(where) == 0 && d.ProjectName != "" {
		where = append(where, oneLine(d.ProjectName))
	}
	if len(where) == 0 {
		where = append(where, "("+w.none+")")
	}
	done := w.no
	if d.Completed {
		done = w.yes
	}
	fmt.Fprintf(&b, w.info, strings.Join(where, w.listSep), askAssignee(d.Assignee, w), askDue(d.TaskSummary, w), done)
	return b.String()
}

// askRest is the parent, the subtasks and the attachments' names.
func askRest(d, parent *readmodel.TaskDetail, md func(html, plain string) string, w askWords) string {
	var b strings.Builder
	if d.Parent != nil && d.Parent.GID != "" {
		fmt.Fprintf(&b, w.parent, oneLine(d.Parent.Name), d.Parent.GID)
		if parent != nil {
			if t := strings.TrimSpace(md(parent.HTMLNotes, parent.Notes)); t != "" {
				if cut := cutRunes(t, askParentChars); cut != t {
					t = cut + fmt.Sprintf(w.parentCut, askParentChars)
				}
				b.WriteString(t + "\n")
			}
		}
	}
	if len(d.Subtasks) > 0 {
		fmt.Fprintf(&b, w.subtasks, len(d.Subtasks))
		for _, s := range d.Subtasks {
			mark := " "
			if s.Completed {
				mark = "x"
			}
			fmt.Fprintf(&b, w.subtask, mark, oneLine(s.Name), askAssignee(s.Assignee, w), askDue(s, w))
		}
	}
	if len(d.Attachments) > 0 {
		fmt.Fprintf(&b, w.attachments, len(d.Attachments))
		for _, a := range d.Attachments {
			fmt.Fprintf(&b, "- %s\n", oneLine(a.Name))
		}
	}
	return b.String()
}

func sortedStories(ss []readmodel.StoryView) []readmodel.StoryView {
	out := slices.Clone(ss)
	slices.SortStableFunc(out, func(a, b readmodel.StoryView) int { return strings.Compare(a.CreatedAt, b.CreatedAt) })
	return out
}

func askAssignee(u *readmodel.UserRef, w askWords) string {
	if u == nil || u.Name == "" {
		return w.none
	}
	return oneLine(u.Name)
}

func askDue(t readmodel.TaskSummary, w askWords) string {
	switch {
	case t.DueAt != "":
		return askTime(t.DueAt)
	case t.DueOn != "":
		return t.DueOn
	}
	return w.none
}

// askWords are the fixed words of the text: in the language of the TUI or the CLI for the
// agent of [agent], English for MCP's prompt ask_task (Issue #171, design 4.2).
type askWords struct {
	intro, fenced, mcpReadOnly, mcpWrite, command, draft        string
	notFetched, stale, headings                                 string // stale: %s the time; headings: %s question, %s marker
	desc, none, unknown, comments, omitted, descCut, sectionCut string
	name, section, info, yes, no, listSep                       string
	parent, parentCut, subtasks, subtask, attachments           string
}

// askWordsIn is the words of the text in l (text_ask.go).
func askWordsIn(l i18n.Lang) askWords {
	return askWords{
		intro: tAskIntro.In(l), fenced: tAskFenced.In(l),
		mcpReadOnly: tAskMCPReadOnly.In(l), mcpWrite: tAskMCPWrite.In(l),
		command: tAskCommand.In(l), draft: tAskDraft.In(l),
		notFetched: tAskNotFetched.In(l), stale: tAskStale.In(l), headings: tAskHeadings.In(l),
		desc: tAskDesc.In(l), none: tAskNone.In(l), unknown: tAskUnknown.In(l),
		comments: tAskComments.In(l), omitted: tAskOmitted.In(l),
		descCut: tAskDescCut.In(l), sectionCut: tAskSectionCut.In(l),
		name: tAskName.In(l), section: tAskSection.In(l),
		info: tAskInfo.In(l), yes: tAskYes.In(l), no: tAskNo.In(l), listSep: tAskListSep.In(l),
		parent: tAskParent.In(l), parentCut: tAskParentCut.In(l),
		subtasks: tAskSubtasks.In(l), subtask: tAskSubtask.In(l),
		attachments: tAskAttachments.In(l),
	}
}

// askTime is an RFC 3339 time as "2006-01-02 15:04" in the local time zone (as it is when
// it does not parse).
func askTime(s string) string {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return oneLine(s)
	}
	return t.Local().Format("2006-01-02 15:04")
}

// oneLine keeps a name on one line, so that it cannot start a heading of its own.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// cutBytes is the head of s within n bytes, not cutting a character.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// cutRunes is the head of s within n characters.
func cutRunes(s string, n int) string {
	i := 0
	for j := range s {
		if i == n {
			return s[:j]
		}
		i++
	}
	return s
}

package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/agentchat"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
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
	// AskForWatcher is the text of a request a watching agent took (ask_watcher.go): it has
	// tools and the user's tokens, and its answer is kept in the conversation.
	AskForWatcher
)

// The limits of the text (a watcher's: ask_watcher.go).
const (
	MaxAskText     = 200 << 10 // the whole text, in bytes
	MaxAskQuestion = 2000      // the question, in characters
	askParentChars = 2000      // the head of the parent's description
)

// ErrAskGitHub is a question about an item of GitHub (or a local-only task sent there).
var ErrAskGitHub = i18n.Errorf(tAskGitHub)

// AskScope is how wide the material of a question is (Issue #262, openspec/changes/archive/2026-12-15-agent-chat
// design.md 3 章): the task, the task and what is under it, or a project.
type AskScope string

const (
	AskScopeTask    AskScope = "task"
	AskScopeTree    AskScope = "tree"
	AskScopeProject AskScope = "project"
	// AskScopeMarked is the tasks AskInput.Marked (ask_marked.go): the TUI's only.
	AskScopeMarked AskScope = readmodel.AgentChatMarked
)

// askScopeOf is the scope of in: a name of ParseAskScope, or AskScopeMarked for the agent
// of [agent] and a watcher (what the TUI asked).
func askScopeOf(in AskInput) (AskScope, error) {
	if in.Scope == AskScopeMarked && (in.For == AskForCommand || in.For == AskForWatcher) {
		return AskScopeMarked, nil
	}
	return ParseAskScope(string(in.Scope))
}

// ParseAskScope is the scope named s ("" is AskScopeTask); an error for any other name,
// AskScopeMarked too (the CLI and MCP have no marks, and do not take it).
func ParseAskScope(s string) (AskScope, error) {
	switch sc := AskScope(strings.TrimSpace(s)); sc {
	case "", AskScopeTask:
		return AskScopeTask, nil
	case AskScopeTree, AskScopeProject:
		return sc, nil
	}
	return "", i18n.Errorf(tAskBadScope)
}

// AskMaterial is what the material of a question holds (design.md 3 章「材料の gid の集合」):
// the tasks read for it (within the limits; those the size left out of the text too), and
// the project's sections for the project scope. The project itself is in neither.
type AskMaterial struct {
	Tasks, Sections []string
	// Names are the names of the tasks and sections, by gid (where a proposal goes, shown
	// by its name; Issue #262 design-proposals.md 4 章).
	Names map[string]string
}

// AskResult is AskText's result: the text and what its material holds.
type AskResult struct {
	Text     string
	Material AskMaterial
	// Target is the gid of what was asked about (the task, or the project: a name is
	// resolved), TargetName its name: what a conversation keeps (Issue #262).
	Target, TargetName string
}

// AskTurn is a turn of the conversation so far (AskInput.History): its number, question
// and answer (the answer was another agent's output: it is fenced, each line barred).
type AskTurn struct {
	Seq              int
	Question, Answer string
}

// The limits of the conversation so far in the text (design.md 1 章「大きさと削る順」).
const (
	askTurnMax    = 16 << 10 // one answer, in bytes: its end is cut
	askHistoryMax = 64 << 10 // the whole section: the oldest turns are left out, never the last
)

// AskInput is what AskText puts together.
type AskInput struct {
	Task, Question string
	// Scope is the material's width ("" is AskScopeTask). Project is the project (a gid or
	// a name) of AskScopeProject; Task is not read then.
	Scope   AskScope
	Project string
	// Marked are the tasks of AskScopeMarked, at most agentchat.MaxMarked, in the order
	// their text is written.
	Marked []string
	// Now is when the question is asked, for the recently completed tasks of a project
	// (zero: the clock's time).
	Now time.Time
	// History is the conversation so far, oldest first (Issue #262; nil: a new one). It goes
	// in its own fenced section, within askTurnMax and askHistoryMax.
	History []AskTurn
	// Stale says the details could not be fetched (offline): the text says it is the cache's.
	Stale bool
	// For picks the preface: AskForCommand (command and folder), AskForMCP (the prompt) or
	// AskForWatcher (a request taken).
	For AskFor
	// AnswerWith and ReadWith are, for AskForWatcher, what the agent answers with and reads
	// with what the text leaves out ("": not said), as its entry point names them.
	AnswerWith, ReadWith string
	// Redact names the people of the material by their role (nil: as they are). The names in
	// the texts, the question and the conversation so far stay.
	Redact *readmodel.Redactor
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
// or a local-only one), its fixed words in l (English for AskForMCP and AskForWatcher):
// ErrAskGitHub for an item of GitHub, an error when the task is not in the cache. The
// entry point fetches the details first (design.md 3 章).
//
// The scope widens the material (Issue #262): AskScopeTree adds what is under the task in
// the cache (ask_tree.go), AskScopeProject asks about project in.Project instead
// (ask_project.go). The text of AskScopeTask is as it always was.
func (q Query) AskText(ctx context.Context, l i18n.Lang, in AskInput) (AskResult, error) {
	question, err := AskQuestion(in.Question)
	if err != nil {
		return AskResult{}, err
	}
	scope, err := askScopeOf(in)
	if err != nil {
		return AskResult{}, err
	}
	switch scope {
	case AskScopeProject:
		return q.askProject(ctx, l, in, question)
	case AskScopeMarked:
		return q.askMarked(ctx, l, in, question)
	}
	if isGitHubID(in.Task) {
		return AskResult{}, ErrAskGitHub
	}
	r, err := q.ReadTask(ctx, in.Task)
	if errors.Is(err, readmodel.ErrNotFound) {
		return AskResult{}, i18n.Errorf(tAskNotCached, in.Task)
	} else if err != nil {
		return AskResult{}, err
	}
	if r.Task == nil {
		if gid.IsGitHub(r.MovedTo) {
			return AskResult{}, ErrAskGitHub
		}
		if r.Note != "" {
			return AskResult{}, i18n.Errorf(tAskNoTaskBecaus, r.Note)
		}
		return AskResult{}, i18n.Errorf(tAskNoTask)
	}
	if r.Task.Place == gid.PlaceGitHub {
		return AskResult{}, ErrAskGitHub
	}
	in.Redact.Detail(r.Task)
	var parent *readmodel.TaskDetail // (only its description is read)
	if p := r.Task.Parent; p != nil && p.GID != "" {
		if pr, err := q.ReadTask(ctx, p.GID); err == nil && pr.Task != nil { // a local-only parent too
			parent = pr.Task
		}
	}
	res := AskResult{Material: AskMaterial{Tasks: []string{r.Task.GID}, Names: map[string]string{r.Task.GID: r.Task.Name}},
		Target: r.Task.GID, TargetName: r.Task.Name}
	var tree *askList
	if scope == AskScopeTree {
		var gids []string
		if tree, gids, err = q.askTree(ctx, l, in, r.Task); err != nil {
			return AskResult{}, err
		}
		res.Material.Tasks = append(res.Material.Tasks, gids...)
		maps.Copy(res.Material.Names, tree.names)
	}
	res.Text = askTextWith(l, r.Task, parent, question, in, askNonce(), tree)
	return res, nil
}

// AskTarget is the gid AskText's result has as its Target for in (the task, or the project
// a name names), read before the text is put together: to find the conversation to go on
// with (Issue #262, `--chat last`). Its errors are AskText's.
func (q Query) AskTarget(ctx context.Context, in AskInput) (string, error) {
	scope, err := askScopeOf(in)
	if err != nil {
		return "", err
	}
	if scope == AskScopeMarked {
		if _, err := checkMarked(in.Marked); err != nil {
			return "", err
		}
		return agentchat.MarkedTarget(in.Marked), nil
	}
	if scope == AskScopeProject {
		arg := strings.TrimSpace(in.Project)
		if arg == "" {
			return "", i18n.Errorf(tAskNoProject)
		}
		g, place, err := q.ResolveProjectAny(ctx, arg)
		if err != nil {
			return "", err
		}
		if place == gid.PlaceGitHub {
			return "", ErrAskGitHub
		}
		return g, nil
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
		return "", i18n.Errorf(tAskNoTask)
	}
	return r.Task.GID, nil
}

// askText puts the text together (design.md 3 章), within MaxAskText: the oldest
// comments are left out first, then the description is cut, and at last the task's
// section; the marker and the question always stay.
func askText(l i18n.Lang, d, parent *readmodel.TaskDetail, question string, in AskInput, nonce string) string {
	return askTextWith(l, d, parent, question, in, nonce, nil)
}

// askTextWith is askText with the tree under the task (nil for the task scope) after the
// task's section. The tree is cut after the comments and before the description
// (design.md 3 章 tree の削る順).
func askTextWith(l i18n.Lang, d, parent *readmodel.TaskDetail, question string, in AskInput, nonce string, tree *askList) string {
	w := askWordsIn(askLang(l, in))
	marker := "ASAGAO-TASK-" + nonce
	var head strings.Builder
	head.WriteString(askPreface(w, w.intro, in, tree != nil))
	if in.Stale {
		at := w.notFetched
		if d.DetailsFetchedAt != "" {
			at = askTime(d.DetailsFetchedAt)
		}
		fmt.Fprintf(&head, w.stale, at)
	}
	hist := askHistoryOf(w, in)
	if tree != nil {
		fmt.Fprintf(&head, w.headingsTree, question, hist, askHeadingOf(in, d.Name, d.GID), tree.count, marker)
	} else {
		fmt.Fprintf(&head, w.headings, question, hist, marker)
	}
	tail := marker + ">>>\n"
	return head.String() + askTaskBody(w, d, parent, in, tree, askTextMax(in)-head.Len()-len(tail)) + tail
}

// askTaskBody is what the text says of task d, within limit bytes: the oldest comments are
// left out first, then the tree (nil: none), then the description is cut, and at last the
// whole.
func askTaskBody(w askWords, d, parent *readmodel.TaskDetail, in AskInput, tree *askList, limit int) string {
	md := func(html, plain string) string {
		if d.Place == gid.PlaceDesk || in.Markdown == nil { // a local-only task's text is Markdown already
			return plain
		}
		return in.Markdown(html, plain)
	}
	info := askInfo(d, w)
	desc := strings.TrimSpace(md(d.HTMLNotes, d.Notes))
	rest := askRest(d, parent, md, w, tree == nil) // the tree lists the subtasks itself
	var comments []string
	for _, s := range sortedStories(d.Stories) {
		if s.Type != "comment" {
			continue
		}
		who := w.unknown
		if s.CreatedBy != nil && s.CreatedBy.Name != "" {
			who = oneline.String(s.CreatedBy.Name)
		}
		comments = append(comments, fmt.Sprintf("#### %s %s\n%s\n", askTime(s.CreatedAt), who, strings.TrimSpace(md(s.HTMLText, s.Text))))
	}

	extra := ""
	if tree != nil {
		extra = tree.render()
	}
	build := func(desc string, kept []string, omitted int) string {
		var b strings.Builder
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
		b.WriteString(extra)
		return b.String()
	}

	// The oldest comments go first.
	full := build(desc, comments, 0)
	if len(full) <= limit {
		return full
	}
	over := len(full) - limit + len(fmt.Sprintf(w.omitted, len(comments)))
	omitted := 0
	for omitted < len(comments) && over > 0 {
		over -= len(comments[omitted])
		omitted++
	}
	if s := build(desc, comments[omitted:], omitted); len(s) <= limit {
		return s
	}
	// Then the tree, in its own order (askList.fit).
	if tree != nil {
		extra = ""
		base := build(desc, nil, len(comments))
		extra = tree.fit(limit - len(base))
		if s := build(desc, nil, len(comments)); len(s) <= limit {
			return s
		}
	}
	// Then the description is cut.
	cutNote := w.descCut
	if base := build("", nil, len(comments)); len(base)+len(cutNote) < limit {
		cut := cutBytes(desc, limit-len(base)-len(cutNote)-1) + cutNote
		if s := build(cut, nil, len(comments)); len(s) <= limit {
			return s
		}
	}
	// At last the task's section itself (a list of subtasks too long, say).
	s := build("", nil, len(comments))
	return cutBytes(s, max(limit-len(w.sectionCut), 0)) + w.sectionCut
}

// askInfo is the first lines of the task's section: its name, gid and where it is.
func askInfo(d *readmodel.TaskDetail, w askWords) string {
	var b strings.Builder
	fmt.Fprintf(&b, w.name, oneline.String(d.Name), d.GID)
	if d.PermalinkURL != "" {
		fmt.Fprintf(&b, " / URL: %s", d.PermalinkURL)
	}
	b.WriteString("\n")
	var where []string
	for _, m := range d.Memberships {
		p := oneline.String(m.ProjectName)
		if m.SectionName != "" {
			p += fmt.Sprintf(w.section, oneline.String(m.SectionName))
		}
		where = append(where, p)
	}
	if len(where) == 0 && d.ProjectName != "" {
		where = append(where, oneline.String(d.ProjectName))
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

// askRest is the parent, the subtasks (when subtasks) and the attachments' names.
func askRest(d, parent *readmodel.TaskDetail, md func(html, plain string) string, w askWords, subtasks bool) string {
	var b strings.Builder
	if d.Parent != nil && d.Parent.GID != "" {
		fmt.Fprintf(&b, w.parent, oneline.String(d.Parent.Name), d.Parent.GID)
		if parent != nil {
			if t := strings.TrimSpace(md(parent.HTMLNotes, parent.Notes)); t != "" {
				if cut := cutRunes(t, askParentChars); cut != t {
					t = cut + fmt.Sprintf(w.parentCut, askParentChars)
				}
				b.WriteString(t + "\n")
			}
		}
	}
	if subtasks && len(d.Subtasks) > 0 {
		fmt.Fprintf(&b, w.subtasks, len(d.Subtasks))
		for _, s := range d.Subtasks {
			mark := " "
			if s.Completed {
				mark = "x"
			}
			fmt.Fprintf(&b, w.subtask, mark, oneline.String(s.Name), askAssignee(s.Assignee, w), askDue(s, w))
		}
	}
	if len(d.Attachments) > 0 {
		fmt.Fprintf(&b, w.attachments, len(d.Attachments))
		for _, a := range d.Attachments {
			fmt.Fprintf(&b, "- %s\n", oneline.String(a.Name))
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
	return oneline.String(u.Name)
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

	// The wider scopes (Issue #262): the preface names the Material section, not the Task.
	introProject, fencedMat, mcpReadOnlyMat, mcpWriteMat, headingsTree, headingsProject string
	tree, treeLine, deskLine, lineDesc, notFetchedBelow, deeper, overLimit              string
	omitDone, omitOpen, project, projectDesk, projectDesc, projectDescCut               string
	section0, sectionNone, completedHead, projectLine, subtaskCount                     string
	linksHead, linkLine, linkMissing                                                    string // Issue #313

	// The conversation so far (Issue #262).
	historyNote, historyHead, historyOmitted, turnQuestion, turnAnswer, turnCut string

	// lang is the language of the words (for the proposals' lines, askProposals).
	lang i18n.Lang
}

// askLang is the language of the text's fixed words: English for MCP's prompts (Issue
// #171) and the watchers, whatever the language.
func askLang(l i18n.Lang, in AskInput) i18n.Lang {
	if in.For == AskForMCP || in.For == AskForWatcher {
		return i18n.En
	}
	return l
}

// askPreface is the first lines of the text, up to the stale line: intro, the guards for
// the fenced section (the Material section for a wider scope), and what the answer may do.
func askPreface(w askWords, intro string, in AskInput, material bool) string {
	fenced, ro, rw := w.fenced, w.mcpReadOnly, w.mcpWrite
	if material {
		fenced, ro, rw = w.fencedMat, w.mcpReadOnlyMat, w.mcpWriteMat
	}
	var b strings.Builder
	b.WriteString(intro)
	b.WriteString(fenced)
	switch {
	case in.For == AskForMCP && in.ReadOnly:
		b.WriteString(ro)
	case in.For == AskForMCP:
		b.WriteString(rw)
	case in.For == AskForWatcher:
		b.WriteString(askWatcherPreface(w.lang, in, material))
	default:
		b.WriteString(w.command)
	}
	b.WriteString(w.draft)
	if len(in.History) > 0 {
		b.WriteString(w.historyNote)
	}
	b.WriteString(askProposals(w.lang, in))
	return b.String()
}

// askProposals is how the preface asks for the proposals' block (design.md 2 章,
// design-proposals.md 1 章): where the gids come from (the Task section for the task
// scope, the Material one for the wider ones) and the block's form. MCP keeps no turn of
// its prompts, so it is asked for a list instead (made only once the user agrees).
func askProposals(l i18n.Lang, in AskInput) string {
	if in.For == AskForMCP {
		// the prompt's answer is kept in no conversation: a block of it could be made
		// by nothing, so the client lists them, and makes them only once the user agrees
		if in.ReadOnly {
			return tAskProposalsMCPReadOnly.In(l)
		}
		return tAskProposalsMCPWrite.In(l)
	}
	scope, _ := askScopeOf(in)
	section, parent, target := tAskSectionMaterial.In(l), tAskProposalsTaskDefault.In(l), tAskProposalsTaskDefault.In(l)
	switch scope {
	case AskScopeTask:
		section = tAskSectionTask.In(l)
	case AskScopeProject:
		parent, target = tAskProposalsProjParent.In(l), tAskProposalsProjTarget.In(l)
	case AskScopeMarked: // no task is the default one
		parent, target = tAskProposalsMarked.In(l), tAskProposalsMarked.In(l)
	}
	return tAskProposals.F(l, section) + tAskProposalsForm.F(l, parent, target)
}

// askHistory is the section of the conversation so far (design.md 2 章), "" for none: the
// questions and answers fenced by a marker with a random part of its own, each of their
// lines after desk.TextBar, so that an answer can neither close the fence nor write a
// heading that looks like asagao's (another turn's question). An answer is cut at
// askTurnMax bytes; then the oldest turns are left out until the section is within
// askHistoryMax, the last one always kept.
func askHistory(w askWords, turns []AskTurn) string { return askHistoryIn(w, turns, askHistoryMax) }

// askHistoryIn is askHistory within historyMax bytes: an answer is cut shorter than
// askTurnMax when its turn alone would be over them (a watcher's text).
func askHistoryIn(w askWords, turns []AskTurn, historyMax int) string {
	if len(turns) == 0 {
		return ""
	}
	marker := "ASAGAO-CHAT-" + askNonce()
	fence := len("<<<"+marker+"\n") + len(marker+">>>\n")
	head := func(kept, omitted int) string {
		s := fmt.Sprintf(w.historyHead, kept)
		if omitted > 0 {
			s += fmt.Sprintf(w.historyOmitted, omitted)
		}
		return s
	}
	around := fence + len(head(len(turns), len(turns)))
	parts := make([]string, len(turns))
	for i, t := range turns {
		var b strings.Builder
		fmt.Fprintf(&b, w.turnQuestion, t.Seq)
		b.WriteString(askBarred(t.Question))
		fmt.Fprintf(&b, w.turnAnswer, t.Seq)
		// the bars count: an answer of empty lines grows by 4 bytes a line with them
		barred := askBarred(t.Answer)
		turnMax := min(askTurnMax, max(historyMax-around-b.Len()-len(w.turnCut), 1))
		if len(barred) > turnMax {
			barred = cutBytes(barred, turnMax-1) // with the line break, within turnMax
			if !strings.HasSuffix(barred, "\n") {
				barred += "\n"
			}
			barred += w.turnCut
		}
		b.WriteString(barred)
		parts[i] = b.String()
	}
	size := around
	for _, p := range parts {
		size += len(p)
	}
	omitted := 0
	for omitted < len(parts)-1 && size > historyMax {
		size -= len(parts[omitted])
		omitted++
	}
	kept := parts[omitted:]
	return head(len(kept), omitted) + "<<<" + marker + "\n" + strings.Join(kept, "") + marker + ">>>\n"
}

// askBarred is s with desk.TextBar and a space before each of its lines.
func askBarred(s string) string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return desk.TextBar + "\n"
	}
	return desk.TextBar + " " + strings.ReplaceAll(s, "\n", "\n"+desk.TextBar+" ") + "\n"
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

		introProject: tAskIntroProject.In(l), fencedMat: tAskFencedMat.In(l),
		mcpReadOnlyMat: tAskMCPReadOnlyMat.In(l), mcpWriteMat: tAskMCPWriteMat.In(l),
		headingsTree: tAskHeadingsTree.In(l), headingsProject: tAskHeadingsProject.In(l),
		tree: tAskTree.In(l), treeLine: tAskTreeLine.In(l), deskLine: tAskDeskLine.In(l),
		lineDesc: tAskLineDesc.In(l), notFetchedBelow: tAskNotFetchedBelow.In(l),
		deeper: tAskDeeper.In(l), overLimit: tAskOverLimit.In(l),
		omitDone: tAskOmitDone.In(l), omitOpen: tAskOmitOpen.In(l),
		project: tAskProject.In(l), projectDesk: tAskProjectDesk.In(l),
		projectDesc: tAskProjectDesc.In(l), projectDescCut: tAskProjectDescCut.In(l),
		section0: tAskSection0.In(l), sectionNone: tAskSectionNone.In(l),
		completedHead: tAskCompletedHead.In(l), projectLine: tAskProjectLine.In(l),
		subtaskCount: tAskSubtaskCount.In(l),
		linksHead:    tAskLinksHead.In(l), linkLine: tAskLinkLine.In(l), linkMissing: tAskLinkMissing.In(l),

		historyNote: tAskHistoryNote.In(l), historyHead: tAskHistoryHead.In(l),
		historyOmitted: tAskHistoryOmitted.In(l), turnQuestion: tAskTurnQuestion.In(l),
		turnAnswer: tAskTurnAnswer.In(l), turnCut: tAskTurnCut.In(l),
		lang: l,
	}
}

// askTime is an RFC 3339 time as "2006-01-02 15:04" in the local time zone (as it is when
// it does not parse).
func askTime(s string) string {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return oneline.String(s)
	}
	return t.Local().Format("2006-01-02 15:04")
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

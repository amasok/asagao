// Package agentchat reads the proposals of an answer of the agent of [agent] (Issue #262,
// openspec/changes/archive/2026-12-15-agent-chat design-proposals.md 1 章): the last asagao-proposals block
// of the answer, one JSON object a line, or, without one, the answer's outermost list
// items. What it reads is another program's output: every field is cleaned of the
// characters that drive a terminal after the JSON is read (a "\u001b" in JSON comes back
// then), a name is put on one line, and the gids where the proposals go are checked for
// their form only (whether they are in the conversation's material is app's work).
package agentchat

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
)

// BlockName is the info string of the fenced block the proposals are in.
const BlockName = "asagao-proposals"

// The limits (design-proposals.md 1 章).
const (
	// MaxProposals is the most proposals read of one answer; the rest are counted.
	MaxProposals = 20
	// MaxLineBytes is the longest line of the block read; a longer one is a bad line.
	MaxLineBytes = 8 << 10
	// MaxName is the most characters of a subtask's name (the rest is cut).
	MaxName = 200
	// MaxText is the most characters of a subtask's notes or a memo's text (the rest is cut).
	MaxText = 4000
	// MaxPick is the most proposals MCP's apply_agent_chat_proposals takes at once.
	MaxPick = 10
)

// Kind is what a proposal makes.
type Kind string

const (
	// KindSubtask is a local-only subtask (or a local-only task in a project's section).
	KindSubtask Kind = "subtask"
	// KindMemo is a comment of a task's local thread (or, in a project without a target, a
	// local-only task that holds it).
	KindMemo Kind = "memo"
)

// Source is where the proposals were read from.
type Source string

const (
	// SourceBlock: the answer's last asagao-proposals block.
	SourceBlock Source = "block"
	// SourceList: the answer's outermost list items (no block).
	SourceList Source = "list"
)

// Proposal is one proposal, cleaned.
type Proposal struct {
	// N is its number, from 1, in the order read.
	N    int  `json:"n"`
	Kind Kind `json:"kind"`
	// Place is where it goes: a subtask's parent (a task, or in a project a section), a
	// memo's target task. "" is the conversation's target.
	Place string `json:"place,omitempty"`
	// Name is a subtask's name ("" for a memo).
	Name string `json:"name,omitempty"`
	// Text is a subtask's notes or a memo's text (Markdown).
	Text   string `json:"text,omitempty"`
	Source Source `json:"source"`
}

// Hash is the head (16 hex digits) of the SHA-256 of p's contents (kind, place, name,
// text; not its number): a proposal applied is marked by its number and this, so that
// another proposal given the same number (another reading of the answer) is not taken
// for it (design.md 4 章).
func (p Proposal) Hash() string {
	h := sha256.New()
	for _, s := range []string{string(p.Kind), p.Place, p.Name, p.Text} {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// Parsed is what Parse read of an answer.
type Parsed struct {
	Proposals []Proposal
	// Source is where they came from ("" when the answer has neither a block nor a list).
	Source Source
	// BadLines are the lines of the block that are not a JSON object of strings, or are
	// longer than MaxLineBytes.
	BadLines int
	// UnknownKinds are the lines of another kind than subtask and memo.
	UnknownKinds int
	// Skipped are the proposals left out: a subtask without a name, a memo without a
	// text, a parent or target that is not a gid.
	Skipped int
	// Over are the proposals past MaxProposals.
	Over int
}

// line is a line of the block, as JSON.
type line struct {
	Kind   string `json:"kind"`
	Parent string `json:"parent"`
	Target string `json:"target"`
	Name   string `json:"name"`
	Notes  string `json:"notes"`
	Text   string `json:"text"`
}

// Parse reads the proposals of answer: those of its last asagao-proposals block, or, when
// it has none, its outermost list items (design-proposals.md 1 章).
func Parse(answer string) Parsed {
	lines := strings.Split(strings.ReplaceAll(answer, "\r\n", "\n"), "\n")
	if block, ok := lastBlock(lines); ok {
		return parseBlock(block)
	}
	return parseList(lines)
}

// fence is the fence a line opens or closes: its character and length, and the info
// string after it; ok false when the line is no fence.
func fence(l string) (ch byte, n int, info string, ok bool) {
	t := strings.TrimLeft(l, " ")
	if len(l)-len(t) > 3 || len(t) < 3 || (t[0] != '`' && t[0] != '~') {
		return 0, 0, "", false
	}
	ch = t[0]
	for n < len(t) && t[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, "", false
	}
	info = strings.TrimSpace(t[n:])
	if ch == '`' && strings.Contains(info, "`") {
		return 0, 0, "", false
	}
	return ch, n, info, true
}

// walkFences walks the lines and calls fn with each line and whether it is inside a fenced
// block (fence lines are inside), and with the info string and the content lines of each
// block when it closes (or at the end, for one left open).
func walkFences(lines []string, inLine func(i int, inside bool), onBlock func(info string, body []string)) {
	var open bool
	var och byte
	var on int
	var info string
	var body []string
	for i, l := range lines {
		if !open {
			if ch, n, inf, ok := fence(l); ok {
				open, och, on, info, body = true, ch, n, inf, nil
				if inLine != nil {
					inLine(i, true)
				}
				continue
			}
			if inLine != nil {
				inLine(i, false)
			}
			continue
		}
		if inLine != nil {
			inLine(i, true)
		}
		if ch, n, inf, ok := fence(l); ok && ch == och && n >= on && inf == "" {
			open = false
			if onBlock != nil {
				onBlock(info, body)
			}
			continue
		}
		body = append(body, l)
	}
	if open && onBlock != nil {
		onBlock(info, body) // left open (an answer cut at its most bytes)
	}
}

// lastBlock is the content of the last block whose info string is BlockName.
func lastBlock(lines []string) (block []string, ok bool) {
	walkFences(lines, nil, func(info string, body []string) {
		if info == BlockName {
			block, ok = body, true
		}
	})
	return block, ok
}

// WithoutBlock is answer without the block its proposals were read from, for a screen that
// shows them by themselves. A block with a line that was not taken for a proposal stays:
// nothing the agent wrote goes unseen.
func WithoutBlock(answer string) string {
	lines := strings.Split(strings.ReplaceAll(answer, "\r\n", "\n"), "\n")
	var block []string
	from, to := 0, 0       // the lines of the last block, its fences too
	opened, last := -1, -1 // the line the block walked opened at, and the line walked
	walkFences(lines, func(i int, inside bool) {
		last = i
		if inside && opened < 0 {
			opened = i
		}
	}, func(info string, body []string) {
		if info == BlockName {
			block, from, to = body, opened, last+1
		}
		opened = -1
	})
	if to == 0 {
		return answer
	}
	p := parseBlock(block)
	if len(p.Proposals) == 0 || p.BadLines+p.UnknownKinds+p.Skipped+p.Over > 0 {
		return answer
	}
	return strings.TrimRight(strings.Join(append(lines[:from:from], lines[to:]...), "\n"), "\n")
}

func parseBlock(block []string) Parsed {
	out := Parsed{Source: SourceBlock}
	for _, l := range block {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if len(l) > MaxLineBytes {
			out.BadLines++
			continue
		}
		var v line
		if err := json.Unmarshal([]byte(l), &v); err != nil {
			out.BadLines++
			continue
		}
		p, ok := v.proposal()
		switch {
		case !ok && p.Kind == "":
			out.UnknownKinds++
			continue
		case !ok:
			out.Skipped++
			continue
		case len(out.Proposals) >= MaxProposals:
			out.Over++
			continue
		}
		p.N, p.Source = len(out.Proposals)+1, SourceBlock
		out.Proposals = append(out.Proposals, p)
	}
	return out
}

// proposal is v cleaned: false with Kind "" for an unknown kind, false with its Kind for
// one left out (no name or text, a place that is no gid).
func (v line) proposal() (Proposal, bool) {
	var p Proposal
	switch Kind(Clean(v.Kind)) {
	case KindSubtask:
		p = Proposal{Kind: KindSubtask, Place: strings.TrimSpace(Clean(v.Parent)), Name: Name(v.Name), Text: Text(v.Notes)}
		if p.Name == "" {
			return p, false
		}
	case KindMemo:
		p = Proposal{Kind: KindMemo, Place: strings.TrimSpace(Clean(v.Target)), Text: Text(v.Text)}
		if strings.TrimSpace(p.Text) == "" {
			return p, false
		}
	default:
		return Proposal{}, false
	}
	if p.Place != "" && !IsGID(p.Place) {
		return p, false
	}
	return p, true
}

// listItem is the text of an outermost list item ("- ", "* ", "1. " at the start of the
// line), false for any other line.
func listItem(l string) (string, bool) {
	if rest, ok := strings.CutPrefix(l, "- "); ok {
		return rest, true
	}
	if rest, ok := strings.CutPrefix(l, "* "); ok {
		return rest, true
	}
	i := 0
	for i < len(l) && i < 9 && l[i] >= '0' && l[i] <= '9' {
		i++
	}
	if i > 0 && strings.HasPrefix(l[i:], ". ") {
		return l[i+2:], true
	}
	return "", false
}

// parseList reads the outermost list items outside the fenced blocks as subtasks under the
// target, without notes (design-proposals.md 1 章「ブロックがないとき」).
func parseList(lines []string) Parsed {
	inside := make([]bool, len(lines))
	walkFences(lines, func(i int, in bool) { inside[i] = in }, nil)
	var out Parsed
	for i, l := range lines {
		if inside[i] {
			continue
		}
		rest, ok := listItem(l)
		if !ok {
			continue
		}
		name := Name(rest)
		if name == "" {
			continue
		}
		if len(out.Proposals) >= MaxProposals {
			out.Over++
			continue
		}
		out.Proposals = append(out.Proposals, Proposal{N: len(out.Proposals) + 1, Kind: KindSubtask, Name: name, Source: SourceList})
	}
	if len(out.Proposals) > 0 || out.Over > 0 {
		out.Source = SourceList
	}
	return out
}

// Clean is s without the characters that could drive a terminal or change how the text
// around it looks (oneline.Dropped), line breaks and tabs kept; invalid UTF-8 becomes
// U+FFFD. ("\r" is dropped: a line break is "\n".)
func Clean(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i, r := range s {
		switch {
		case r == utf8.RuneError && !validAt(s, i):
			b.WriteRune(utf8.RuneError)
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case oneline.Dropped(r):
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// validAt reports whether the U+FFFD at s[i] is written as one (not invalid UTF-8).
func validAt(s string, i int) bool {
	_, size := utf8.DecodeRuneInString(s[i:])
	return size == 3
}

// Name is s as a subtask's name: cleaned, on one line (desk.OneLine), at most MaxName
// characters.
func Name(s string) string {
	return strings.TrimRightFunc(cut(desk.OneLine(Clean(s)), MaxName), unicode.IsSpace)
}

// Text is s as notes or a memo's text: cleaned, the spaces at its ends trimmed, at most
// MaxText characters.
func Text(s string) string {
	return cut(strings.TrimSpace(Clean(s)), MaxText)
}

// cut is s cut at n characters.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// IsGID reports whether s has the form of a place: an Asana gid (digits only) or a desk
// gid ("desk:" and 16 hex digits).
func IsGID(s string) bool {
	if rest, ok := strings.CutPrefix(s, gid.DeskPrefix); ok {
		return len(rest) == 16 && strings.Trim(rest, "0123456789abcdef") == ""
	}
	return s != "" && len(s) <= 32 && strings.Trim(s, "0123456789") == ""
}

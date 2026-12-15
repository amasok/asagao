// Package commitref reads the Asana task references in a git commit message (#8).
//
// A reference is one of:
//
//   - "#<gid>" where gid has at least MinBareDigits digits. GitHub issue and pull request
//     numbers ("#123") are short; Asana task gids are long (13 to 16 digits and more), so a
//     short number after "#" is left alone.
//   - "asana#<gid>" (the prefix in any case) with any number of digits, to name a task
//     whose gid is shorter, or to make the reference explicit.
//   - "asana#<custom ID>": a task's custom ID (Asana's task IDs), letters and digits that
//     start with a letter, a "-" and digits: "asana#ENG-123" (Issue #36). Only with the
//     prefix: "UTF-8" or "SHA-256" in a message are not references.
//
// The "#" (or "asana") must not follow a letter, a digit, "_", "&", "/" or "#", so that
// "abc#1234567890", "&#1234567890;" and "owner/repo#1234567890" are not references, and
// the digits must not run into a letter, a digit or "_".
//
// A reference right after one of the GitHub closing keywords (fix, fixes, fixed, close,
// closes, closed, resolve, resolves, resolved; any case, then spaces or a colon on the same
// line) marks the task to be completed: "fixes #1204567890123456". As on GitHub, a keyword
// applies to the one reference after it ("fixes #A, #B" completes A and only mentions B).
// In a revert ("Revert \"...\"" as git writes it), references only mention the task:
// reverting a fix does not complete it again.
package commitref

import (
	"regexp"
	"strings"
)

// MinBareDigits is the number of digits a "#<gid>" reference needs without the "asana"
// prefix.
const MinBareDigits = 10

// maxDigits bounds a gid: longer runs of digits are not gids.
const maxDigits = 32

// Ref is a task referenced by a commit message.
type Ref struct {
	// TaskGID is the Asana gid of the task ("" for a reference by custom ID).
	TaskGID string
	// Fixes is set when a closing keyword comes before a reference to the task.
	Fixes bool
	// CustomID is the task's custom ID, as written ("ENG-123"), for a reference by custom
	// ID. The entry point finds the task's gid in Asana.
	CustomID string
	// Candidate marks a custom ID read from a branch name ("eng-42-login", Issue #104): it
	// may be no custom ID at all, so it is linked only when the cache knows it.
	Candidate bool
	// DeskID is the gid of a desk task ("desk:" and 16 lower-case hex digits, Issue #263),
	// read from a pull request's text or branch name only: never from a commit message
	// (Parse), so a commit completes no desk task.
	DeskID string
}

// Key is what identifies the referenced task within one commit: the gid, or the custom ID.
func (r Ref) Key() string {
	if r.DeskID != "" {
		return r.DeskID
	}
	if r.CustomID != "" {
		return "id:" + r.CustomID
	}
	return r.TaskGID
}

// refRE matches a reference with what comes before it: the start or a character that may
// come before a reference (group 1), a closing keyword (group 2), the "asana" prefix
// (group 3) and the gid or custom ID (group 4). The character after it is checked by Parse
// (RE2 has no lookahead).
var refRE = regexp.MustCompile(`(?i)(^|[^0-9a-z_&/#])(?:(fix|fixes|fixed|close|closes|closed|resolve|resolves|resolved)(?:[ \t]*:[ \t]*|[ \t]+))?(asana)?#([0-9]+|[a-z][0-9a-z]*-[0-9]+)`)

// maxCustomID bounds a custom ID.
const maxCustomID = 64

// Parse returns the tasks that msg references, in the order they first appear, each once.
// A task referenced several times is to be completed when any of its references is.
func Parse(msg string) []Ref {
	revert := strings.HasPrefix(msg, `Revert "`)
	var refs []Ref
	index := map[string]int{}
	for _, m := range refRE.FindAllStringSubmatchIndex(msg, -1) {
		id := msg[m[8]:m[9]]
		if m[9] < len(msg) && (isWordByte(msg[m[9]]) || msg[m[9]] == '-' && !isDigit(id[0])) {
			continue // "#1234567890abc", "asana#ENG-1-2": not a reference ("#<gid>-x" is)
		}
		prefixed := m[6] >= 0
		var ref Ref
		switch {
		case !isDigit(id[0]): // a custom ID: only after "asana"
			if !prefixed || len(id) > maxCustomID {
				continue
			}
			ref.CustomID = id
		case len(id) > maxDigits || (!prefixed && len(id) < MinBareDigits):
			continue
		default:
			ref.TaskGID = id
		}
		ref.Fixes = m[4] >= 0 && !revert
		if i, ok := index[ref.Key()]; ok {
			refs[i].Fixes = refs[i].Fixes || ref.Fixes
			continue
		}
		index[ref.Key()] = len(refs)
		refs = append(refs, ref)
	}
	return refs
}

func isDigit(b byte) bool { return '0' <= b && b <= '9' }

func isWordByte(b byte) bool {
	return b == '_' || '0' <= b && b <= '9' || 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z'
}

// Marker is the line a comment made for commit sha ends with. A task with a comment that
// ends with it (Marked) had the commit handled already, so handling it again (a second
// scan, the hook and a scan of the same range) adds nothing.
func Marker(sha string) string { return "asagao-git: " + sha }

// Marked reports whether a comment, given as its plain text and its rich text (html, ""
// when there is none), carries marker as the comment GitComment-like code writes it, not
// quoted: in the rich text, outside code (<pre> and <code>, where a commit message that
// copies another commit's comment puts it); without rich text, as the last line of the
// plain text (blank lines and spaces around it aside). The marker must not run on into
// more of an object name ("asagao-git: abc" is not in "asagao-git: abcd").
func Marked(text, html, marker string) bool {
	if marker == "" {
		return false
	}
	if html != "" {
		return containsWhole(codeRE.ReplaceAllString(html, ""), marker)
	}
	text = strings.TrimRight(text, " \t\r\n")
	if i := strings.LastIndexByte(text, '\n'); i >= 0 {
		text = text[i+1:]
	}
	return strings.TrimSpace(text) == marker
}

// codeRE matches code in Asana rich text.
var codeRE = regexp.MustCompile(`(?s)<pre[^>]*>.*?</pre>|<code[^>]*>.*?</code>`)

// containsWhole reports whether s has marker not followed by a hex digit.
func containsWhole(s, marker string) bool {
	for {
		i := strings.Index(s, marker)
		if i < 0 {
			return false
		}
		s = s[i+len(marker):]
		if s == "" || !isHex(s[0]) {
			return true
		}
	}
}

func isHex(b byte) bool { return '0' <= b && b <= '9' || 'a' <= b && b <= 'f' || 'A' <= b && b <= 'F' }

// Amended returns the refs of an amended commit that its previous version (whose refs are
// prev) did not have already: the previous version was handled when it was made, so a ref
// it had is left out unless the amend adds a closing keyword to it.
func Amended(prev, refs []Ref) []Ref {
	had := map[string]bool{} // Key -> fixes
	for _, r := range prev {
		had[r.Key()] = had[r.Key()] || r.Fixes
	}
	var out []Ref
	for _, r := range refs {
		if fixes, ok := had[r.Key()]; ok && (fixes || !r.Fixes) {
			continue
		}
		out = append(out, r)
	}
	return out
}

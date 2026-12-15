package commitref

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// The references of a GitHub pull request (Issue #104, design 3 章): its title and body are
// read as a commit message is, plus the URLs of Asana tasks; its branch name gives task gids
// and custom ID candidates. The closing keywords are read but never complete a task: a pull
// request does not complete anything in Asana (Fixes is always false).

// The bounds of what is read of a pull request.
const (
	MaxTextBytes   = 64 << 10 // the body is read up to its first 64 KiB
	MaxPullRefs    = 50       // references kept per pull request
	maxBranchBytes = 255      // a git ref name is no longer
)

// taskURLRE matches the URL of an Asana task on app.asana.com: the old form
// ".../0/<project>/<task>" (optionally "/f") and the new ".../1/<workspace>/(project/<p>/)?
// task/<task>". The task is group 1 or group 2. What follows is checked by ParseText.
var taskURLRE = regexp.MustCompile(`https://app\.asana\.com/(?:0/[0-9]{1,32}/([0-9]{1,32})|1/[0-9]{1,32}/(?:project/[0-9]{1,32}/)?task/([0-9]{1,32}))`)

// deskRE matches the gid of a desk task in a pull request's text (Issue #263, design 3.1):
// "desk:" and 16 lower-case hex digits, as desk gids are made. What comes before and after
// it is checked by ParseText.
var deskRE = regexp.MustCompile(`desk:[0-9a-f]{16}`)

// deskHexLen is the length of a desk task's id after "desk:".
const deskHexLen = 16

// isDeskHex reports whether s is the id of a desk task after "desk:": 16 lower-case hex
// digits.
func isDeskHex(s string) bool {
	if len(s) != deskHexLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !('0' <= s[i] && s[i] <= '9' || 'a' <= s[i] && s[i] <= 'f') {
			return false
		}
	}
	return true
}

type refAt struct {
	at  int
	ref Ref
}

// ParseText returns the tasks a pull request's title or body references, in the order they
// first appear, each once, at most MaxPullRefs: the references of a commit message (Parse,
// without completing anything), the URLs of Asana tasks, and the desk tasks
// ("desk:<16 lower-case hex>", not after a letter, a digit, "_" or ":", nor running into a
// letter, a digit or "_"; Issue #263). Only the first MaxTextBytes of s are read.
func ParseText(s string) []Ref {
	s = cutUTF8(s, MaxTextBytes)
	var all []refAt
	for _, m := range taskURLRE.FindAllStringSubmatchIndex(s, -1) {
		if m[1] < len(s) && isWordByte(s[m[1]]) {
			continue // runs on: "…/123456x"
		}
		g := 2
		if m[2] < 0 {
			g = 4
		}
		all = append(all, refAt{m[0], Ref{TaskGID: s[m[g]:m[g+1]]}})
	}
	for _, m := range deskRE.FindAllStringIndex(s, -1) {
		if m[0] > 0 && (isWordByte(s[m[0]-1]) || s[m[0]-1] == ':') || m[1] < len(s) && isWordByte(s[m[1]]) {
			continue // "xdesk:…", "a:desk:…", "desk:<17 hex>", "desk:<16 hex>z"
		}
		all = append(all, refAt{m[0], Ref{DeskID: s[m[0]:m[1]]}})
	}
	// A URL holds a "#" only after its digits ("…/123#c"), which Parse leaves alone (it
	// follows a digit): the two never read the same characters.
	all = append(all, parseAt(s)...)
	slices.SortStableFunc(all, func(a, b refAt) int { return a.at - b.at })
	var refs []Ref
	seen := map[string]bool{}
	for _, f := range all {
		if k := refKey(f.ref); !seen[k] && len(refs) < MaxPullRefs {
			seen[k] = true
			refs = append(refs, f.ref)
		}
	}
	return refs
}

// parseAt is Parse without the closing keywords' meaning, with where each reference is
// (every occurrence; ParseText keeps the first of each task).
func parseAt(s string) []refAt {
	var out []refAt
	for _, m := range refRE.FindAllStringSubmatchIndex(s, -1) {
		id := s[m[8]:m[9]]
		if m[9] < len(s) && (isWordByte(s[m[9]]) || s[m[9]] == '-' && !isDigit(id[0])) {
			continue
		}
		prefixed := m[6] >= 0
		var ref Ref
		switch {
		case !isDigit(id[0]):
			if !prefixed || len(id) > maxCustomID {
				continue
			}
			ref.CustomID = id
		case len(id) > maxDigits || (!prefixed && len(id) < MinBareDigits):
			continue
		default:
			ref.TaskGID = id
		}
		out = append(out, refAt{m[3], ref})
	}
	return out
}

// ParseBranch returns the tasks a branch name names: a part of it (between "/", "-", "_"
// and ".") of 10 to 32 digits is a task gid; a part that starts with a letter and holds
// letters and digits, followed by "-" and a part of digits ("eng-42"), is a custom ID
// candidate (Candidate); the part after a part "desk" (in any case) that is 16 lower-case
// hex digits is a desk task (DeskID, Issue #263), and only that: not a gid, nor a custom ID
// candidate ("desk-1234567890123456"). In the order they appear, each once, at most
// MaxPullRefs.
func ParseBranch(name string) []Ref {
	name = cutUTF8(name, maxBranchBytes)
	var parts, seps []string // seps[i] is the separator before parts[i] ("" for the first)
	start, sep := 0, ""
	for i := 0; i <= len(name); i++ {
		if i < len(name) && !strings.ContainsRune("/-_.", rune(name[i])) {
			continue
		}
		parts, seps = append(parts, name[start:i]), append(seps, sep)
		if i < len(name) {
			sep = name[i : i+1]
		}
		start = i + 1
	}
	var refs []Ref
	seen := map[string]bool{}
	add := func(r Ref) {
		if k := refKey(r); !seen[k] && len(refs) < MaxPullRefs {
			seen[k] = true
			refs = append(refs, r)
		}
	}
	desk := make([]bool, len(parts)) // parts read as a desk task's id: nothing else
	for i, p := range parts {
		if i+1 < len(parts) && strings.EqualFold(p, "desk") && isDeskHex(parts[i+1]) {
			desk[i+1] = true
		}
	}
	for i, p := range parts {
		if desk[i] {
			add(Ref{DeskID: "desk:" + p})
			continue
		}
		if allDigits(p) && len(p) >= MinBareDigits && len(p) <= maxDigits {
			add(Ref{TaskGID: p})
		}
		if i+1 < len(parts) && !desk[i+1] && seps[i+1] == "-" && isCustomPrefix(p) && allDigits(parts[i+1]) {
			if id := p + "-" + parts[i+1]; len(id) <= maxCustomID {
				add(Ref{CustomID: id, Candidate: true})
			}
		}
	}
	return refs
}

// ParsePull returns the references of a pull request: of its title, its body and its branch
// name, each task once (a custom ID by its letters in any case; one written in the text wins
// over the same read as a branch's candidate), at most MaxPullRefs.
func ParsePull(title, body, branch string) []Ref {
	var refs []Ref
	index := map[string]int{}
	for _, list := range [][]Ref{ParseText(title), ParseText(body), ParseBranch(branch)} {
		for _, r := range list {
			k := refKey(r)
			if i, ok := index[k]; ok {
				if refs[i].Candidate && !r.Candidate {
					refs[i] = r
				}
				continue
			}
			if len(refs) == MaxPullRefs {
				return refs
			}
			index[k] = len(refs)
			refs = append(refs, r)
		}
	}
	return refs
}

// refKey identifies the task of r across the places it is read from: the gid, or the custom
// ID in upper case (Asana's custom IDs do not differ by case).
func refKey(r Ref) string {
	if r.DeskID != "" {
		return r.DeskID // "desk:…": never a gid's or a custom ID's key
	}
	if r.CustomID != "" {
		return "id:" + strings.ToUpper(r.CustomID)
	}
	return r.TaskGID
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isDigit(s[i]) {
			return false
		}
	}
	return true
}

// isCustomPrefix: a letter, then letters and digits.
func isCustomPrefix(s string) bool {
	if s == "" || isDigit(s[0]) {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(isDigit(c) || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z') {
			return false
		}
	}
	return true
}

// cutUTF8 is s cut to at most n bytes, never inside a character.
func cutUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

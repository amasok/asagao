package pullreq

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The PR field (Issue #167): a task's text custom field where its pull requests' URLs are
// written by hand, compared with the pull requests linked to it. Its value is anyone's
// text, so it is read with care: only its first FieldReadBytes, at most FieldMaxPulls pull
// requests, of github.com and the short form only; the URLs shown are built again from
// what was checked, never copied from it.

const (
	// FieldReadBytes is how much of the PR field's value is read.
	FieldReadBytes = 4096
	// FieldMaxPulls is how many pull requests are read from it.
	FieldMaxPulls = 20
)

// Key is a pull request as a PR field or a link names it: Repo is "owner/repo" as written
// (compared without case), Number its number.
type Key struct {
	Repo   string
	Number int
}

// URL is the page of k (built, never copied).
func (k Key) URL() string { return URL(k.Repo, k.Number) }

// ID is k as one string for comparing: "owner/repo#number", lower case.
func (k Key) ID() string { return strings.ToLower(k.Repo) + "#" + strconv.Itoa(k.Number) }

// lower is k's key for comparing.
func (k Key) lower() Key { return Key{Repo: strings.ToLower(k.Repo), Number: k.Number} }

func compareKeys(a, b Key) int {
	a, b = a.lower(), b.lower()
	return cmp.Or(strings.Compare(a.Repo, b.Repo), cmp.Compare(a.Number, b.Number))
}

var (
	// fieldURL is a pull request's URL on github.com; what is before and after it is checked
	// apart (Go's regexp has no look-around).
	fieldURL = regexp.MustCompile(`(?i)(?:https?://)?(?:www\.)?github\.com/([a-z0-9-]{1,39})/([a-z0-9._-]{1,100})/pull/([0-9]{1,10})`)
	// fieldShort is "owner/repo#number", as `asagao pr link` takes it.
	fieldShort = regexp.MustCompile(`([A-Za-z0-9-]{1,39})/([A-Za-z0-9._-]{1,100})#([0-9]{1,10})`)
)

func isWord(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '_'
}

// urlMayFollow: what may be right before a URL (besides the value's start).
func urlMayFollow(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '\v', '\f', '(', '<', '[', '"', '\'':
		return true
	}
	return false
}

// shortMayFollow: what may be right before the short form (besides the value's start).
func shortMayFollow(c byte) bool {
	return !isWord(c) && c != '.' && c != '-' && c != '/'
}

type found struct {
	at  int
	key Key
}

// match reads the matches of re in s whose start may follow what is before it (before)
// and whose end is not followed by a letter, a digit or '_'.
func match(re *regexp.Regexp, s string, before func(byte) bool) []found {
	var out []found
	for _, m := range re.FindAllStringSubmatchIndex(s, -1) {
		if m[0] > 0 && !before(s[m[0]-1]) {
			continue
		}
		if m[1] < len(s) && isWord(s[m[1]]) {
			continue
		}
		owner, repo := s[m[2]:m[3]], s[m[4]:m[5]]
		if repo == "." || repo == ".." {
			continue
		}
		n, err := strconv.Atoi(s[m[6]:m[7]])
		if err != nil || n <= 0 {
			continue
		}
		out = append(out, found{at: m[0], key: Key{Repo: owner + "/" + repo, Number: n}})
	}
	return out
}

// ParseField reads the pull requests a PR field's value s names, in the order written, each
// once: truncated when s was cut (longer than FieldReadBytes, cut after the last space, ','
// or ';' in it, never inside a URL) or had more than FieldMaxPulls of them.
func ParseField(s string) (keys []Key, truncated bool) {
	const seps = " \t\n\r\v\f,;"
	if len(s) > FieldReadBytes {
		truncated = true
		next := s[FieldReadBytes]
		s = s[:FieldReadBytes]
		if !strings.ContainsRune(seps, rune(next)) { // else the limit is at a separator
			if i := strings.LastIndexAny(s, seps); i >= 0 {
				s = s[:i]
			} else {
				s = ""
			}
		}
	}
	all := append(match(fieldURL, s, urlMayFollow), match(fieldShort, s, shortMayFollow)...)
	slices.SortStableFunc(all, func(a, b found) int { return cmp.Compare(a.at, b.at) })
	seen := map[Key]bool{}
	for _, f := range all {
		k := f.key.lower()
		if seen[k] {
			continue
		}
		if len(keys) == FieldMaxPulls {
			return keys, true
		}
		seen[k] = true
		keys = append(keys, f.key)
	}
	return keys, truncated
}

// Diff is what only one side has of the pull requests linked to a task and those of its PR
// field, compared without case, each once, in the keys' order; each keeps its own spelling.
func Diff(linked, field []Key) (onlyLinked, onlyField []Key) {
	return only(linked, field), only(field, linked)
}

// only is what of a is not in b.
func only(a, b []Key) []Key {
	in := map[Key]bool{}
	for _, k := range b {
		in[k.lower()] = true
	}
	var out []Key
	for _, k := range a {
		if l := k.lower(); !in[l] {
			in[l] = true // each once
			out = append(out, k)
		}
	}
	slices.SortStableFunc(out, compareKeys)
	return out
}

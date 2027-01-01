package audit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// The bounds of a line (design.md 3, 4).
const (
	// MaxCut is how many characters of a long text the cut form keeps.
	MaxCut = 200
	// MaxName is how many characters of a name (and of reason.message) are kept.
	MaxName = 500
	// MaxShort is how many characters of any other string are kept: gids, by, tool, short
	// values, the names of the fields.
	MaxShort = 200
	// MaxFullBytes is how long one long text may be with text = "full".
	MaxFullBytes = 64 << 10
	// MaxFields is how many fields of changes are written.
	MaxFields = 100
	// MaxLine is the most bytes of a line, its newline included.
	MaxLine = 256 << 10
)

// The notes a line gets when it was made smaller (design.md 4).
const (
	NoteChangesCut     = "changes_cut"
	NoteChangesDropped = "changes_dropped"
)

const (
	tsLayout       = "2006-01-02T15:04:05.000Z07:00"
	queuedAtLayout = time.RFC3339
)

// longFields are the fields that are long text without Field.Long; nameFields are names.
var (
	longFields = []string{"notes", "html_notes", "text", "html_text", "body"}
	nameFields = []string{"name", "title"}
)

// cutText is the cut form: the first characters, with "…", and how many there were.
type cutText struct {
	Cut string `json:"cut"`
	Len int    `json:"len"`
}

// hiddenText is the hide form: only how many characters there were.
type hiddenText struct {
	Hidden bool `json:"hidden"`
	Len    int  `json:"len"`
}

// line is a Record as it is written: the order of its fields is the order of the line.
type line struct {
	V        int         `json:"v"`
	TS       string      `json:"ts"`
	Event    string      `json:"event"`
	Result   string      `json:"result,omitempty"`
	PID      int         `json:"pid"`
	By       string      `json:"by"`
	Tool     string      `json:"tool"`
	Place    string      `json:"place,omitempty"`
	Call     string      `json:"call,omitempty"`
	Attempts int         `json:"attempts,omitempty"`
	Op       int64       `json:"op,omitempty"`
	QueuedAt string      `json:"queued_at,omitempty"`
	Cancels  bool        `json:"cancels,omitempty"`
	PrevOp   int64       `json:"prev_op,omitempty"`
	Target   *lineTarget `json:"target,omitempty"`
	Changes  changes     `json:"changes,omitempty"`
	Item     *lineItem   `json:"item,omitempty"`
	Reason   *lineReason `json:"reason,omitempty"`
	Note     string      `json:"note,omitempty"`
	Verified bool        `json:"verified,omitempty"`
	// an approved line's (EventApproved)
	Approval  string `json:"approval,omitempty"`
	Passkey   string `json:"passkey,omitempty"`
	Challenge string `json:"challenge,omitempty"`
}

// lineTarget, lineItem and lineReason are Target, Item and Reason as written: a name or a
// message too long is in the cut form.
type lineTarget struct {
	Kind     string `json:"kind,omitempty"`
	GID      any    `json:"gid,omitempty"`
	LocalGID any    `json:"local_gid,omitempty"`
	Name     any    `json:"name,omitempty"`
}

type lineItem struct {
	GID  any `json:"gid,omitempty"`
	Name any `json:"name,omitempty"`
}

type lineReason struct {
	Code    string `json:"code"`
	Message any    `json:"message,omitempty"`
}

// optRedactCut is redactCut, nil for "".
func optRedactCut(s string, max int) any {
	if s == "" {
		return nil
	}
	return redactCut(s, max)
}

// optCut is cutString, nil for "" (left out of the line).
func optCut(s string, max int) any {
	if s == "" {
		return nil
	}
	return cutString(s, max)
}

// slot is one value of changes as written; orig is the long text it came from (for
// making it smaller when the line is too long).
type slot struct {
	v    any
	orig string
	long bool
	size int // jsonSize(v)
}

type change struct {
	name          string
	before, after *slot
}

// changes is written as an object, its fields in the order of the write.
type changes []change

func (cs changes) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, c := range cs {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(c.name)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteString(":{")
		sep := ""
		for _, p := range []struct {
			key string
			s   *slot
		}{{"before", c.before}, {"after", c.after}} {
			if p.s == nil {
				continue
			}
			v, err := json.Marshal(p.s.v)
			if err != nil {
				return nil, err
			}
			b.WriteString(sep + `"` + p.key + `":`)
			b.Write(v)
			sep = ","
		}
		b.WriteByte('}')
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// encode makes the line of r (without its newline), with ts and pid, long text written as
// mode says: every string bounded, the line within MaxLine, the characters that move a
// terminal escaped. r's By, Tool and Call are taken as they are.
func encode(r Record, mode string, ts time.Time, pid int) ([]byte, error) {
	l := line{
		V: Version, TS: ts.Format(tsLayout), PID: pid,
		Event: short(r.Event), Result: short(r.Result), By: short(r.By), Tool: short(r.Tool),
		Place: short(r.Place), Call: short(r.Call), Attempts: r.Attempts, Op: r.Op,
		Cancels: r.Cancels, PrevOp: r.PrevOp, Note: redactLimitString(r.Note, MaxName), Verified: r.Verified,
		Approval: short(r.Approval), Passkey: short(r.Passkey), Challenge: short(r.Challenge),
	}
	if !r.QueuedAt.IsZero() {
		l.QueuedAt = r.QueuedAt.Local().Format(queuedAtLayout)
	}
	if t := r.Target; t != nil {
		l.Target = &lineTarget{Kind: short(t.Kind), GID: optCut(t.GID, MaxShort), LocalGID: optCut(t.LocalGID, MaxShort), Name: optCut(t.Name, MaxName)}
	}
	if it := r.Item; it != nil {
		l.Item = &lineItem{GID: optCut(it.GID, MaxShort), Name: optCut(it.Name, MaxName)}
	}
	if rs := r.Reason; rs != nil {
		l.Reason = &lineReason{Code: short(rs.Code), Message: optRedactCut(rs.Message, MaxName)}
	}
	fields := r.Changes
	if len(fields) > MaxFields {
		fields = fields[:MaxFields]
		l.Note = addNote(l.Note, NoteChangesCut)
	}
	for _, f := range fields {
		c := change{name: short(f.Name)}
		if f.HasBefore {
			c.before = fieldSlot(f, f.Before, mode)
		}
		if f.HasAfter {
			c.after = fieldSlot(f, f.After, mode)
		}
		l.Changes = append(l.Changes, c)
	}

	// The size of the line is reckoned (jsonSize) before it is made, so that a line far too
	// long is not made at all: the line without changes, and each value of changes.
	cs := l.Changes
	l.Changes = nil
	rest, err := marshalLine(l)
	if err != nil {
		return nil, err
	}
	l.Changes = cs
	size := len(rest) + 1 + len(`,"changes":{}`)
	var longs []*slot
	for _, c := range cs {
		size += jsonSize(c.name) + len(`:{},`)
		for _, s := range []*slot{c.before, c.after} {
			if s == nil {
				continue
			}
			s.size = jsonSize(s.v)
			size += len(`"before":,`) + s.size
			if _, hidden := s.v.(hiddenText); s.long && !hidden { // hide never shows the text
				longs = append(longs, s)
			}
		}
	}
	if size > MaxLine {
		// Too long: the long texts, the longest first, to the cut form of MaxCut
		// characters, until it fits.
		slices.SortStableFunc(longs, func(a, b *slot) int { return len(b.orig) - len(a.orig) })
		for _, s := range longs {
			if size <= MaxLine {
				break
			}
			s.v = cutString(s.orig, MaxCut)
			n := jsonSize(s.v)
			size -= s.size - n
			s.size = n
		}
	}
	if size <= MaxLine {
		if b, err := marshalLine(l); err == nil && len(b)+1 <= MaxLine {
			return b, nil
		}
	}
	// Still too long (or changes could not be written): without changes. What is left is
	// names and short values.
	l.Changes = nil
	var b []byte
	l.Note = addNote(l.Note, NoteChangesDropped)
	if b, err = marshalLine(l); err != nil {
		return nil, err
	}
	if len(b)+1 > MaxLine { // cannot be: every string left is bounded
		return nil, i18n.Errorf(tTooLong, len(b))
	}
	return b, nil
}

// jsonSize is how many bytes v (a value as written: bound's kinds, cutText, hiddenText)
// takes in the line at most, reckoned without making it.
func jsonSize(v any) int {
	switch x := v.(type) {
	case nil:
		return len("null")
	case bool:
		return len("false")
	case json.Number:
		return len(x)
	case string:
		return stringSize(x)
	case cutText:
		return len(`{"cut":,"len":}`) + stringSize(x.Cut) + len(strconv.Itoa(x.Len))
	case hiddenText:
		return len(`{"hidden":true,"len":}`) + len(strconv.Itoa(x.Len))
	case []any:
		n := 2
		for _, e := range x {
			n += jsonSize(e) + 1
		}
		return n
	case map[string]any:
		n := 2
		for k, e := range x {
			n += stringSize(k) + 2 + jsonSize(e)
		}
		return n
	}
	b, _ := json.Marshal(v)
	return len(escapeLine(b))
}

// stringSize is how many bytes s takes as a JSON string of the line at most.
func stringSize(s string) int {
	n := 2
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r > 0xffff && needsEscape(r):
			n += 12
		case r == utf8.RuneError && size == 1, r < 0x20, r == '<', r == '>', r == '&', needsEscape(r):
			n += 6
		case r == '"', r == '\\':
			n += 2
		default:
			n += size
		}
		i += size
	}
	return n
}

// textLen is how many characters the strings in v (keys too) have together.
func textLen(v any) int {
	n := 0
	switch x := v.(type) {
	case string:
		n = utf8.RuneCountInString(x)
	case []any:
		for _, e := range x {
			n += textLen(e)
		}
	case map[string]any:
		for k, e := range x {
			n += utf8.RuneCountInString(k) + textLen(e)
		}
	}
	return n
}

func addNote(note, add string) string {
	if note == "" {
		return add
	}
	return note + "; " + add
}

// marshalLine writes l as JSON, escapes what encoding/json leaves (design-file.md 6.2) and
// makes sure the line has no newline.
func marshalLine(l line) ([]byte, error) {
	b, err := json.Marshal(l)
	if err != nil {
		return nil, err
	}
	b = escapeLine(b)
	if bytes.ContainsAny(b, "\n\r") { // a mistake of the making: encoding/json escapes them
		return nil, i18n.Errorf(tNewline)
	}
	return b, nil
}

// escapeLine writes as \uXXXX the characters a terminal or a viewer acts on that
// encoding/json leaves as they are: DEL, C1, the ones that change the direction of the
// text, the line and paragraph separators, the byte order mark and the invisible tag
// characters (all that termsafe drops, and more); and $ and `, so that a shell that reads
// the file (an rc it was pointed at) finds no command substitution in it (Issue #204).
// They can only be in strings (the rest of the JSON is ASCII), where \uXXXX (two of them
// past U+FFFF) reads back as the same character.
func escapeLine(b []byte) []byte {
	var out []byte
	for i := 0; i < len(b); {
		r, n := utf8.DecodeRune(b[i:])
		if needsEscape(r) {
			if out == nil {
				out = append(make([]byte, 0, len(b)+32), b[:i]...)
			}
			if hi, lo := utf16.EncodeRune(r); hi != unicode.ReplacementChar { // past U+FFFF: a pair
				out = fmt.Appendf(out, `\u%04x\u%04x`, hi, lo)
			} else {
				out = fmt.Appendf(out, `\u%04x`, r)
			}
		} else if out != nil {
			out = append(out, b[i:i+n]...)
		}
		i += n
	}
	if out == nil {
		return b
	}
	return out
}

func needsEscape(r rune) bool {
	switch {
	case r == '$', r == '`': // a shell that reads the file by mistake (an rc) runs neither (Issue #204)
		return true
	case r == 0x7f, r >= 0x80 && r <= 0x9f:
		return true
	case r == 0x061c, r == 0x200e, r == 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
		return true
	case r == 0x2028, r == 0x2029, r == 0xfeff:
		return true
	case r >= 0xe0000 && r <= 0xe007f: // tag characters: invisible, they can hide text
		return true
	case r >= 0x200b && r <= 0x200d, r >= 0x2060 && r <= 0x2064,
		r >= 0xfe00 && r <= 0xfe0f, r >= 0xe0100 && r <= 0xe01ef: // as can those without a width (oneline.Hidden, oneline.Placed)
		return true
	}
	return false
}

// fieldSlot is one value of f as written.
func fieldSlot(f Field, v any, mode string) *slot {
	v = normalize(v)
	s, isString := v.(string)
	long := f.Long || slices.Contains(longFields, f.Name)
	switch {
	case isString && long:
		return &slot{v: longText(s, mode), orig: s, long: true}
	case long && mode == settings.AuditTextHide && v != nil:
		// a long text given as something else (an object, an array): hide shows no
		// string of it either
		return &slot{v: hiddenText{Hidden: true, Len: textLen(v)}}
	case isString && slices.Contains(nameFields, f.Name):
		return &slot{v: cutString(s, MaxName)}
	}
	return &slot{v: bound(v)}
}

// longText is a long text as mode says (design.md 3).
func longText(s, mode string) any {
	switch mode {
	case settings.AuditTextHide:
		if s == "" {
			return ""
		}
		return hiddenText{Hidden: true, Len: utf8.RuneCountInString(s)}
	case settings.AuditTextFull:
		if len(s) <= MaxFullBytes {
			return s
		}
		return cutText{Cut: cutAt(s, len(s), MaxFullBytes) + "…", Len: utf8.RuneCountInString(s)}
	}
	return cutString(s, MaxCut)
}

// short bounds a short string that stays a string, with "…" when cut (the line's own
// fields such as by and tool, whose readers expect a string, and the keys of objects).
func short(s string) string { return limit(s, MaxShort) }

func limit(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return cutAt(s, max, len(s)) + "…"
}

// cutString is s when it has at most max characters, else its cut form.
func cutString(s string, max int) any {
	if n := utf8.RuneCountInString(s); n > max {
		return cutText{Cut: cutAt(s, max, len(s)) + "…", Len: n}
	}
	return s
}

// bound bounds every string of v (a value of encoding/json's kinds) to MaxShort
// characters, the keys of its objects too.
func bound(v any) any { return boundAt(v, 0) }

// MaxDepth is how deep arrays and objects in a value are written; deeper ones are written
// as TooDeep.
const MaxDepth = 32

// TooDeep stands for an array or object deeper than MaxDepth.
const TooDeep = "[too deep]"

func boundAt(v any, depth int) any {
	switch x := v.(type) {
	case string:
		return cutStringShort(x)
	case json.Number:
		if len(x) > MaxShort {
			return cutStringShort(string(x))
		}
		return x
	case []any:
		if depth >= MaxDepth {
			return TooDeep
		}
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = boundAt(e, depth+1)
		}
		return out
	case map[string]any:
		if depth >= MaxDepth {
			return TooDeep
		}
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[short(k)] = boundAt(e, depth+1)
		}
		return out
	}
	return v // nil, bool
}

func cutStringShort(s string) any { return cutString(s, MaxShort) }

// normalize turns v into encoding/json's kinds (string, json.Number, bool, nil, []any,
// map[string]any), so that its strings can be bounded.
func normalize(v any) any {
	switch v.(type) {
	case nil, string, bool, json.Number, []any, map[string]any:
		return v
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var out any
	if err := d.Decode(&out); err != nil {
		return string(b)
	}
	return out
}

// cutAt is the start of s of at most maxRunes characters and maxBytes bytes, ended where
// a character is whole: not in a UTF-8 sequence, and not inside what shows as one
// character (a letter and its combining marks, an emoji and its modifiers or joined
// emoji, a pair of regional indicators).
func cutAt(s string, maxRunes, maxBytes int) string {
	end, n := 0, 0
	for end < len(s) {
		_, size := utf8.DecodeRuneInString(s[end:]) // an invalid byte is one character
		if n == maxRunes || end+size > maxBytes {
			break
		}
		n++
		end += size
	}
	for end > 0 && end < len(s) && !boundary(s, end) {
		_, size := utf8.DecodeLastRuneInString(s[:end])
		end -= size
	}
	return strings.ToValidUTF8(s[:end], "�")
}

// boundary reports whether s may be cut at byte i (0 < i < len(s), at the start of a
// character).
func boundary(s string, i int) bool {
	next, _ := utf8.DecodeRuneInString(s[i:])
	prev, _ := utf8.DecodeLastRuneInString(s[:i])
	if extends(next) || prev == 0x200d {
		return false
	}
	if isRegional(next) {
		// regional indicators go in pairs: cut between two only after an even number
		k := 0
		for j := i; j > 0; {
			r, size := utf8.DecodeLastRuneInString(s[:j])
			if !isRegional(r) {
				break
			}
			k++
			j -= size
		}
		return k%2 == 0
	}
	return true
}

// extends reports whether r belongs with the character before it.
func extends(r rune) bool {
	switch {
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc):
		return true
	case r == 0x200d: // zero width joiner
		return true
	case r >= 0xfe00 && r <= 0xfe0f, r >= 0xe0100 && r <= 0xe01ef: // variation selectors
		return true
	case r >= 0x1f3fb && r <= 0x1f3ff: // skin tones
		return true
	case r >= 0xe0020 && r <= 0xe007f: // tags (flags of regions)
		return true
	case r >= 0x1160 && r <= 0x11ff: // Hangul vowels and finals of conjoining jamo
		return true
	}
	return false
}

func isRegional(r rune) bool { return r >= 0x1f1e6 && r <= 0x1f1ff }

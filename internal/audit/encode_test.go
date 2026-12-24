package audit

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/termsafe"
)

var testTS = time.Date(2026, 12, 7, 10, 15, 3, 120_000_000, time.FixedZone("JST", 9*3600))

func encodeMap(t *testing.T, r Record, mode string) (map[string]any, []byte) {
	t.Helper()
	b, err := encode(r, mode, testTS, 4312)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, b)
	}
	return m, b
}

func notesAfter(t *testing.T, s, mode string) any {
	t.Helper()
	m, _ := encodeMap(t, Record{Event: EventQueued, Changes: []Field{Changed("notes", "", s)}}, mode)
	return m["changes"].(map[string]any)["notes"].(map[string]any)["after"]
}

func TestLongTextForms(t *testing.T) {
	s200 := strings.Repeat("あ", 200)
	s201 := strings.Repeat("あ", 201)
	if got := notesAfter(t, s200, settings.AuditTextCut); got != s200 {
		t.Errorf("cut, 200 characters: %v", got)
	}
	got := notesAfter(t, s201, settings.AuditTextCut).(map[string]any)
	if got["cut"] != s200+"…" || got["len"] != float64(201) {
		t.Errorf("cut, 201 characters: %v", got)
	}
	if got := notesAfter(t, s201, "").(map[string]any); got["len"] != float64(201) {
		t.Errorf(`"" is not cut: %v`, got)
	}
	h := notesAfter(t, "secret plan", settings.AuditTextHide).(map[string]any)
	if h["hidden"] != true || h["len"] != float64(11) || len(h) != 2 {
		t.Errorf("hide: %v", h)
	}
	if got := notesAfter(t, "", settings.AuditTextHide); got != "" {
		t.Errorf("hide, empty: %v", got)
	}
	if got := notesAfter(t, s201, settings.AuditTextFull); got != s201 {
		t.Errorf("full: %v", got)
	}
	big := strings.Repeat("x", MaxFullBytes+10)
	f := notesAfter(t, big, settings.AuditTextFull).(map[string]any)
	if c := f["cut"].(string); len(c) > MaxFullBytes+len("…") || f["len"] != float64(len(big)) {
		t.Errorf("full past 64 KiB: %d bytes, len %v", len(c), f["len"])
	}
}

func TestLongMarkedAndNames(t *testing.T) {
	long := strings.Repeat("a", 300)
	m, _ := encodeMap(t, Record{
		Event:  EventQueued,
		Target: &Target{Kind: "task", GID: "1", Name: strings.Repeat("n", 501)},
		Changes: []Field{
			Changed("custom_fields.9", "", long).AsLong(),
			Changed("name", "", strings.Repeat("n", 500)),
			Changed("title", "", strings.Repeat("n", 501)),
			Changed("due_on", nil, long),
		},
	}, settings.AuditTextHide)
	ch := m["changes"].(map[string]any)
	if v := ch["custom_fields.9"].(map[string]any)["after"].(map[string]any); v["hidden"] != true {
		t.Errorf("a field marked long is not hidden: %v", v)
	}
	if v := ch["name"].(map[string]any)["after"]; v != strings.Repeat("n", 500) {
		t.Errorf("a name of 500 characters is changed (or hidden): %v", v)
	}
	if v := ch["title"].(map[string]any)["after"].(map[string]any); v["len"] != float64(501) || utf8.RuneCountInString(v["cut"].(string)) != 501 {
		t.Errorf("a title of 501: %v", v)
	}
	if v := ch["due_on"].(map[string]any)["after"].(map[string]any); v["len"] != float64(300) {
		t.Errorf("a short value of 300: %v", v)
	}
	if v, ok := ch["due_on"].(map[string]any)["before"]; !ok || v != nil {
		t.Errorf("before null is left out: %v", ch["due_on"])
	}
	if n := m["target"].(map[string]any)["name"].(map[string]any); n["len"] != float64(501) {
		t.Errorf("target name: %v", n)
	}
}

func TestCreatedAndRemoved(t *testing.T) {
	m, _ := encodeMap(t, Record{Event: EventQueued, Changes: []Field{Created("name", "x"), Removed("due_on", "2026-12-01")}}, "")
	ch := m["changes"].(map[string]any)
	if _, ok := ch["name"].(map[string]any)["before"]; ok {
		t.Error("created has before")
	}
	if _, ok := ch["due_on"].(map[string]any)["after"]; ok {
		t.Error("removed has after")
	}
}

func TestCutKeepsCharactersWhole(t *testing.T) {
	for name, tail := range map[string]string{
		"combining":  "é",
		"zwj family": "\U0001F468‍\U0001F469‍\U0001F467",
		"skin tone":  "\U0001F44D\U0001F3FD",
		"flag":       "\U0001F1EF\U0001F1F5",
		"keycap":     "1️⃣",
		"variation":  "❤️",
	} {
		t.Run(name, func(t *testing.T) {
			for pre := 190; pre <= 200; pre++ {
				s := strings.Repeat("a", pre) + tail + strings.Repeat("b", 50)
				v := notesAfter(t, s, settings.AuditTextCut).(map[string]any)
				c := strings.TrimSuffix(v["cut"].(string), "…")
				if !utf8.ValidString(c) || utf8.RuneCountInString(c) > MaxCut {
					t.Fatalf("pre %d: %q", pre, c)
				}
				// either all of the tail or none of it
				rest := strings.TrimLeft(c, "a")
				if rest != "" && !strings.HasPrefix(rest, tail) {
					t.Fatalf("pre %d: cut inside %q: %q", pre, tail, rest)
				}
				if rest == "" && len(c) < pre {
					t.Fatalf("pre %d: cut too early: %d", pre, len(c))
				}
			}
		})
	}
}

func TestEveryStringBounded(t *testing.T) {
	huge := strings.Repeat("9", 1<<20)
	_, b := encodeMap(t, Record{
		Event: EventRefused, By: huge, Tool: huge, Place: huge, Call: huge, Note: huge,
		Target: &Target{Kind: huge, GID: huge, LocalGID: huge, Name: huge},
		Item:   &Item{GID: huge, Name: huge},
		Reason: &Reason{Code: huge, Message: huge},
		Changes: []Field{Changed(huge, huge, []any{huge, map[string]any{huge: huge}}),
			Changed("n", json.RawMessage(`"`+huge+`"`), struct{ X string }{huge})},
	}, settings.AuditTextFull)
	if len(b) > 16<<10 {
		t.Errorf("a line with a 1 MB gid is %d bytes", len(b))
	}
}

func TestFieldsCut(t *testing.T) {
	var fs []Field
	for i := range MaxFields + 5 {
		fs = append(fs, Changed(strings.Repeat("f", i+1), 1, 2))
	}
	m, _ := encodeMap(t, Record{Event: EventQueued, Changes: fs}, "")
	if n := len(m["changes"].(map[string]any)); n != MaxFields || m["note"] != NoteChangesCut {
		t.Errorf("%d fields, note %v", n, m["note"])
	}
}

func TestLineSizeShrinksLongTexts(t *testing.T) {
	big := strings.Repeat("z", 66<<10) // 4 long texts of 64 KiB each pass 256 KiB
	r := Record{Event: EventQueued, Changes: []Field{
		Changed("notes", big, big+"1"), Changed("html_notes", big, big+"2"),
		Changed("text", "short", "short"), Changed("due_on", "2026-12-01", "2026-12-02"),
	}}
	m, b := encodeMap(t, r, settings.AuditTextFull)
	if len(b)+1 > MaxLine {
		t.Fatalf("%d bytes", len(b))
	}
	ch := m["changes"].(map[string]any)
	if ch["due_on"].(map[string]any)["after"] != "2026-12-02" || ch["text"].(map[string]any)["after"] != "short" {
		t.Errorf("the short values changed: %v", ch)
	}
	cut := 0
	for _, k := range []string{"notes", "html_notes"} {
		for _, side := range []string{"before", "after"} {
			if v, ok := ch[k].(map[string]any)[side].(map[string]any); ok && utf8.RuneCountInString(v["cut"].(string)) == MaxCut+1 {
				cut++
			}
		}
	}
	if cut == 0 || cut == 4 {
		t.Errorf("%d of the 4 long texts cut (some, the longest first, not all)", cut)
	}
	if m["note"] != nil {
		t.Errorf("note %v", m["note"])
	}
}

func TestLineSizeDropsChanges(t *testing.T) {
	var many []any
	for range 2000 {
		many = append(many, strings.Repeat("y", 199))
	}
	m, b := encodeMap(t, Record{Event: EventQueued, Target: &Target{Kind: "task", GID: "1"},
		Changes: []Field{Changed("followers", nil, many), Changed("notes", "a", "b")}}, settings.AuditTextFull)
	if len(b)+1 > MaxLine || m["changes"] != nil || m["note"] != NoteChangesDropped || m["target"] == nil {
		t.Errorf("%d bytes, changes %v, note %v", len(b), m["changes"] != nil, m["note"])
	}
}

func TestHideIsNotShownWhenShrinking(t *testing.T) {
	var many []any
	for range 2000 {
		many = append(many, strings.Repeat("y", 199))
	}
	_, b := encodeMap(t, Record{Event: EventQueued, Changes: []Field{
		Changed("followers", nil, many), Changed("notes", "", "top secret words")}}, settings.AuditTextHide)
	if bytes.Contains(b, []byte("top secret")) {
		t.Error("hide shows the text")
	}
}

func TestControlCharactersEscaped(t *testing.T) {
	chars := []rune{0x1b, 0x07, 0x00, '\n', '\r', '\t', 0x7f, 0x80, 0x9b, 0x9f, 0x061c, 0x200e, 0x200f, 0x202a, 0x202e, 0x2066, 0x2069, 0x2028, 0x2029, 0xfeff,
		0xe0000, 0xe0041, 0xe007f}
	for _, r := range chars {
		s := "a" + string(r) + "b"
		m, b := encodeMap(t, Record{Event: EventQueued, By: s, Target: &Target{Name: s}, Changes: []Field{Changed("notes", s, s)},
			Reason: &Reason{Code: "x", Message: s}}, "")
		if bytes.ContainsAny(b, "\n\r") || bytes.ContainsRune(b, r) {
			t.Errorf("U+%04X is in the line as it is: %q", r, b)
		}
		if m["by"] != s {
			t.Errorf("U+%04X does not read back: %q", r, m["by"])
		}
	}
	// what termsafe takes off the screen is not in the line as it is either
	for r := rune(0); r <= utf8.MaxRune; r++ {
		if utf8.ValidRune(r) && r >= 0x20 && !termsafe.Safe(string(r)) && !needsEscape(r) {
			t.Errorf("U+%04X is not escaped", r)
		}
	}
	// the size reckoned holds for the ones of two \uXXXX too
	tags := strings.Repeat(string(rune(0xe0041)), 1000)
	if j, _ := json.Marshal(tags); stringSize(tags) != len(escapeLine(j)) {
		t.Errorf("size %d, written %d", stringSize(tags), len(escapeLine(j)))
	}
	// invalid UTF-8 becomes U+FFFD
	_, b := encodeMap(t, Record{Event: EventQueued, By: "a\xffb"}, "")
	if !utf8.Valid(b) {
		t.Errorf("invalid UTF-8 in the line: %q", b)
	}
}

func TestRedact(t *testing.T) {
	for _, s := range []string{
		"Authorization: Bearer abc.def-ghi",
		"token ghp_ABCdef123456 refused", "gho_x1", "ghu_x1", "ghs_x1", "ghr_x1",
		"github_pat_11ABC_def",
		"pat 1/1201234567890:0123456789abcdef0123456789abcdef",
		"pat 2/1201234567890/1209876543210:0123456789abcdef",
		"https://x/cb?code=SECRETCODE&state=1", "access_token=SECRETAT", "refresh_token=SECRETRT",
		"client_secret=SECRETCS", `{"access_token":"SECRETJ","x":1}`,
	} {
		got := Redact(s)
		if !strings.Contains(got, Redacted) {
			t.Errorf("%q: %q", s, got)
		}
		for _, secret := range []string{"abc.def", "ABCdef", "x1", "_11ABC", "0123456789abcdef", "SECRET"} {
			if strings.Contains(s, secret) && strings.Contains(got, secret) {
				t.Errorf("%q leaves %q: %q", s, secret, got)
			}
		}
	}
	if got := Redact("due_on is 2026/12/07, status code 404"); got != "due_on is 2026/12/07, status code 404" {
		t.Errorf("redacts what is no secret: %q", got)
	}
}

func TestReasonRedactedAndCut(t *testing.T) {
	msg := "failed: Bearer abcdefgh " + strings.Repeat("e", 600)
	for _, mode := range []string{settings.AuditTextHide, settings.AuditTextCut, settings.AuditTextFull} {
		m, b := encodeMap(t, Record{Event: EventResult, Reason: &Reason{Code: "other", Message: msg}}, mode)
		if bytes.Contains(b, []byte("abcdefgh")) {
			t.Errorf("%s: the token is in the line", mode)
		}
		v := m["reason"].(map[string]any)["message"].(map[string]any)
		if utf8.RuneCountInString(v["cut"].(string)) != MaxName+1 {
			t.Errorf("%s: %v", mode, v)
		}
	}
}

func TestLineFields(t *testing.T) {
	q := time.Date(2026, 12, 7, 1, 15, 3, 0, time.UTC)
	m, _ := encodeMap(t, Record{Event: EventResult, Result: ResultSent, By: "tui", Tool: "push", Place: "asana",
		Attempts: 2, Op: 1832, QueuedAt: q, Verified: true, PrevOp: 3, Cancels: true}, "")
	if m["v"] != float64(1) || m["ts"] != "2026-12-07T10:15:03.120+09:00" || m["pid"] != float64(4312) ||
		m["op"] != float64(1832) || m["attempts"] != float64(2) || m["verified"] != true || m["prev_op"] != float64(3) || m["cancels"] != true {
		t.Errorf("%v", m)
	}
	if qa, err := time.Parse(time.RFC3339, m["queued_at"].(string)); err != nil || !qa.Equal(q) {
		t.Errorf("queued_at %v", m["queued_at"])
	}
	m, _ = encodeMap(t, Record{Event: EventQueued}, "")
	for _, k := range []string{"result", "call", "op", "queued_at", "target", "changes", "reason", "note", "verified"} {
		if _, ok := m[k]; ok {
			t.Errorf("%s is written empty", k)
		}
	}
}

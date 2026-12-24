package audit

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/settings"
)

func encodeOK(t *testing.T, r Record, mode string) []byte {
	t.Helper()
	b, err := encode(r, mode, testTS, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(b)+1 > MaxLine {
		t.Fatalf("line of %d bytes", len(b)+1)
	}
	if !utf8.Valid(b) || bytes.ContainsAny(b, "\n\r") {
		t.Fatalf("bad line %.200q", b)
	}
	if !json.Valid(b) {
		t.Fatalf("not JSON %.200q", b)
	}
	return b
}

func ptr[T any](v T) *T { return &v }

// 200 / 201 for every mode and for the kinds of character.
func TestAttackCutBoundaryKinds(t *testing.T) {
	for name, ch := range map[string]string{
		"ascii": "a", "ja": "あ", "emoji": "\U0001F600", "nul": "\x00", "lt": "<",
	} {
		for _, n := range []int{199, 200, 201} {
			s := strings.Repeat(ch, n)
			got := notesAfter(t, s, settings.AuditTextCut)
			if n <= 200 {
				if got != s {
					t.Errorf("%s %d: %v", name, n, got)
				}
				continue
			}
			m, ok := got.(map[string]any)
			if !ok || m["len"] != float64(n) || m["cut"] != strings.Repeat(ch, 200)+"…" {
				t.Errorf("%s %d: %.80v", name, n, got)
			}
		}
	}
	// 200 code points made of a base and combining marks is not cut
	s := "e" + strings.Repeat("́", 199)
	if got := notesAfter(t, s, settings.AuditTextCut); got != s {
		t.Errorf("200 code points cut: %.60v", got)
	}
	// a flag pair split across 200/201: never a lone regional indicator at the end
	for pre := 196; pre <= 201; pre++ {
		s := strings.Repeat("a", pre) + strings.Repeat("\U0001F1EF\U0001F1F5", 3)
		v, ok := notesAfter(t, s, "").(map[string]any)
		if !ok {
			t.Fatal("not cut")
		}
		c := strings.TrimSuffix(v["cut"].(string), "…")
		rs := []rune(c)
		k := 0
		for i := len(rs) - 1; i >= 0 && rs[i] >= 0x1f1e6 && rs[i] <= 0x1f1ff; i-- {
			k++
		}
		if k%2 != 0 {
			t.Errorf("pre %d: cut inside a flag", pre)
		}
	}
}

// Runs of combining marks, flags, joiners and bad bytes: no long wait, valid, bounded.
func TestAttackCutNoQuadratic(t *testing.T) {
	cases := map[string]string{
		"marks":   "e" + strings.Repeat("́", 1<<20),
		"flags":   strings.Repeat("\U0001F1EF", 1<<19),
		"zwj":     strings.Repeat("\U0001F468‍", 1<<18),
		"invalid": strings.Repeat("\xff", 1<<20),
		"mix":     strings.Repeat("a\xff", 1<<19),
	}
	for name, s := range cases {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			for _, mode := range []string{"", settings.AuditTextFull, settings.AuditTextHide} {
				encodeOK(t, Record{Event: EventQueued, Target: &Target{Name: s, GID: s},
					Changes: []Field{Changed("notes", s, s), Changed("x", s, s)}}, mode)
			}
			if d := time.Since(start); d > 3*time.Second {
				t.Errorf("took %v", d)
			}
		})
	}
}

// hide: nothing of the text, in any shape, big line or not.
func TestAttackHideNeverShowsText(t *testing.T) {
	const secret = "TOPSECRETWORDS"
	long := strings.Repeat("y", 199)
	var many []any
	for range 3000 {
		many = append(many, long)
	}
	recs := map[string]Record{
		"small": {Event: EventQueued, Changes: []Field{Changed("notes", secret, secret+"2")}},
		"html":  {Event: EventQueued, Changes: []Field{Changed("html_notes", secret, secret), Created("text", secret), Removed("html_text", secret), Changed("body", secret, secret)}},
		"marked": {Event: EventQueued, Changes: []Field{
			Changed("custom_fields.1", secret, secret).AsLong()}},
		"huge": {Event: EventQueued, Changes: []Field{
			Changed("notes", secret+strings.Repeat("q", 1<<20), secret+strings.Repeat("q", 1<<20)),
			Changed("followers", nil, many), Changed("custom_fields.2", secret, secret).AsLong()}},
		"through a pointer": {Event: EventQueued, Changes: []Field{Changed("notes", ptr(secret), ptr(secret))}},
		"RawMessage":        {Event: EventQueued, Changes: []Field{Changed("notes", json.RawMessage(`"`+secret+`"`), json.RawMessage(`"`+secret+`"`))}},
	}
	for name, r := range recs {
		t.Run(name, func(t *testing.T) {
			b := encodeOK(t, r, settings.AuditTextHide)
			if bytes.Contains(b, []byte(secret)) || bytes.Contains(b, []byte("qqqq")) {
				t.Errorf("hide shows the text: %.300s", b)
			}
		})
	}
}

// a long field given as a non-string (map or list) must not carry text under hide.
func TestAttackHideLongFieldNotString(t *testing.T) {
	const secret = "TOPSECRETWORDS"
	for name, v := range map[string]any{
		"map":  map[string]any{"k": secret},
		"list": []any{secret},
		"struct": struct {
			A string
		}{secret},
	} {
		b := encodeOK(t, Record{Event: EventQueued, Changes: []Field{Changed("notes", nil, v)}}, settings.AuditTextHide)
		if bytes.Contains(b, []byte(secret)) {
			t.Errorf("%s: hide shows the text: %s", name, b)
		}
	}
}

// A task name with a command substitution leaves no $ or ` in the line, so that a shell
// reading the file (an rc the record was pointed at) runs nothing; the JSON reads back as
// the same values (Issue #204).
func TestAttackShellSubstitutionEscaped(t *testing.T) {
	evil := "$(touch /tmp/pwned) `id` ${HOME} $"
	r := Record{Event: EventQueued, By: evil, Tool: "update_task",
		Target:  &Target{Kind: "task", GID: "1", Name: evil},
		Changes: []Field{Changed("name", "a", evil), Changed("notes", nil, evil), Changed(evil, "x", "y")}}
	for _, mode := range []string{"", settings.AuditTextFull} {
		b := encodeOK(t, r, mode)
		if bytes.ContainsAny(b, "$`") {
			t.Fatalf("%q: $ or ` in the line: %s", mode, b)
		}
		var back struct {
			By      string         `json:"by"`
			Target  Target         `json:"target"`
			Changes map[string]any `json:"changes"`
		}
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatal(err)
		}
		if back.By != evil || back.Target.Name != evil {
			t.Fatalf("%q: read back %q, %q", mode, back.By, back.Target.Name)
		}
		if _, ok := back.Changes[evil]; !ok {
			t.Fatalf("%q: field name %q lost: %v", mode, evil, back.Changes)
		}
		if n, _ := back.Changes["name"].(map[string]any); n["after"] != evil {
			t.Fatalf("%q: name = %v", mode, n)
		}
	}
}

// 1 MB values everywhere, with every character at its widest escape: the line fits.
func TestAttackHugeInputsFit(t *testing.T) {
	for _, ch := range []string{"\x00", "<", "$", "‮", "\xff", "あ", "\U0001F600"} {
		huge := strings.Repeat(ch, 1<<20)
		var fs []Field
		for i := range 150 {
			name := strings.Repeat(ch, 300) + string(rune('a'+i%26)) + strings.Repeat("n", i)
			fs = append(fs, Changed(name, huge, []any{huge, map[string]any{huge: huge}}).AsLong(),
				Changed("name", huge, huge), Changed("notes", huge, huge))
		}
		r := Record{Event: EventResult, Result: huge, By: huge, Tool: huge, Place: huge, Call: huge, Note: huge,
			Target: &Target{Kind: huge, GID: huge, LocalGID: huge, Name: huge},
			Item:   &Item{GID: huge, Name: huge}, Reason: &Reason{Code: huge, Message: huge}, Changes: fs}
		for _, mode := range []string{"", settings.AuditTextFull, settings.AuditTextHide} {
			start := time.Now()
			encodeOK(t, r, mode)
			// loose enough for a slow runner (macOS CI took 5.09s for one); a blow-up is
			// far beyond it
			if d := time.Since(start); d > 20*time.Second {
				t.Errorf("%q %q: %v", ch, mode, d)
			}
		}
	}
}

// 100 long texts of 64 KiB of characters that escape to 6 bytes: the shrink must not be slow.
func TestAttackShrinkSpeed(t *testing.T) {
	big := strings.Repeat("<", MaxFullBytes)
	var fs []Field
	for i := range MaxFields {
		fs = append(fs, Changed("custom_fields."+strings.Repeat("1", i+1), big, big).AsLong())
	}
	start := time.Now()
	encodeOK(t, Record{Event: EventQueued, Changes: fs}, settings.AuditTextFull)
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("shrinking took %v", d)
	}
}

func nest(depth int, leaf any) any {
	v := leaf
	for range depth {
		v = []any{v}
	}
	return v
}

func nestMap(depth int, leaf any) any {
	v := leaf
	for range depth {
		v = map[string]any{"k": v}
	}
	return v
}

// deep nesting: no crash, no stack blow up, and a line within the bound.
func TestAttackDeepNesting(t *testing.T) {
	for _, depth := range []int{100, 10_000, 200_000} {
		for name, v := range map[string]any{"list": nest(depth, "x"), "map": nestMap(depth, "x")} {
			func() {
				defer func() {
					if e := recover(); e != nil {
						t.Errorf("%s %d: panic %v", name, depth, e)
					}
				}()
				start := time.Now()
				encodeOK(t, Record{Event: EventQueued, Changes: []Field{Changed("custom_fields.1", nil, v)}}, "")
				if d := time.Since(start); d > 3*time.Second {
					t.Errorf("%s %d: %v", name, depth, d)
				}
			}()
		}
	}
}

// a huge array of small values, and an object with many keys.
func TestAttackWideValues(t *testing.T) {
	arr := make([]any, 2_000_000)
	for i := range arr {
		arr[i] = "g"
	}
	obj := map[string]any{}
	for i := range 300_000 {
		obj[strings.Repeat("k", i%50)+string(rune(0x4e00+i%20000))] = i
	}
	start := time.Now()
	for _, v := range []any{arr, obj} {
		b := encodeOK(t, Record{Event: EventQueued, Target: &Target{Kind: "task", GID: "1"},
			Changes: []Field{Changed("followers", nil, v), Changed("due_on", "a", "b")}}, "")
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		if m["target"] == nil {
			t.Error("the target is lost")
		}
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
}

// numbers too long, channels and funcs do not stop a line.
func TestAttackOddValues(t *testing.T) {
	for name, v := range map[string]any{
		"chan": make(chan int), "func": func() {}, "big number": json.Number(strings.Repeat("9", 1<<20)),
		"int64": int64(1) << 62, "float": 1.5e300, "time": time.Now(), "bytes": []byte("TOPSECRET"),
	} {
		func() {
			defer func() {
				if e := recover(); e != nil {
					t.Errorf("%s: panic %v", name, e)
				}
			}()
			b, err := encode(Record{Event: EventQueued, Changes: []Field{Changed("x", v, v)}}, "", testTS, 1)
			if err != nil || len(b)+1 > MaxLine {
				t.Errorf("%s: %v %d", name, err, len(b))
			}
		}()
	}
}

func rawBad(r rune) bool {
	return r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || r == 0x061c || (r >= 0xe0000 && r <= 0xe007f) || r == 0x200e || r == 0x200f ||
		(r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) || r == 0x2028 || r == 0x2029 || r == 0xfeff
}

// every place a string can be put: no raw control or direction character, in any mode.
func TestAttackControlEverywhere(t *testing.T) {
	nasty := "a\x1b[2J\x00‮⁦‏\u0085 " + string(rune(0xfeff)) + "\x7f\xff\xc0\xed\xa0\x80z"
	m := map[string]any{nasty: nasty}
	for _, mode := range []string{"", settings.AuditTextFull, settings.AuditTextHide} {
		b := encodeOK(t, Record{Event: nasty, Result: nasty, By: nasty, Tool: nasty, Place: nasty, Call: nasty, Note: nasty,
			Target: &Target{Kind: nasty, GID: nasty, LocalGID: nasty, Name: nasty},
			Item:   &Item{GID: nasty, Name: nasty}, Reason: &Reason{Code: nasty, Message: nasty},
			Changes: []Field{Changed(nasty, nasty, m), Changed("notes", nasty, nasty), Changed("name", nasty, nasty), Changed("n", nasty, nasty).AsLong()}}, mode)
		for _, r := range string(b) {
			if rawBad(r) {
				t.Fatalf("%q: U+%04X raw in %.200q", mode, r, b)
			}
		}
	}
	s := strings.Repeat("‮", 300)
	if v, ok := notesAfter(t, s, "").(map[string]any); !ok || v["len"] != float64(300) {
		t.Errorf("%v", v)
	}
}

// the cut of a text with a direction character at the border reads back as the same prefix.
func TestAttackReadsBack(t *testing.T) {
	s := strings.Repeat("a", 199) + "‮" + strings.Repeat("b", 10)
	v := notesAfter(t, s, "").(map[string]any)
	if v["cut"] != strings.Repeat("a", 199)+"‮…" {
		t.Errorf("%q", v["cut"])
	}
}

// the secret forms of design-file.md 6.3, in the shapes errors come in.
func TestAttackRedactShapes(t *testing.T) {
	const tok = "S3CR3TV4LUE"
	pats := []string{
		"Bearer " + tok, "bearer " + tok, "BEARER " + tok, "Bearer\t" + tok, "Bearer\n" + tok, "Bearer   " + tok,
		`"Authorization":"Bearer ` + tok + `"`, `{"Authorization": "Bearer ` + tok + `"}`,
		`Authorization: Bearer ` + tok + `, next`, `Bearer "` + tok + `"`, `Bearer '` + tok + `'`,
		"ghp_" + tok, "gho_" + tok, "ghu_" + tok, "ghs_" + tok, "ghr_" + tok, "github_pat_" + tok,
		"token=ghp_" + tok, "(ghp_" + tok + ")", `"ghp_` + tok + `"`,
		"1/123:abcdef0123456789", "2/123/456:abcdef0123456789abcdef", "pat=1/12345678:ABCDEF0123456789",
		"access_token=" + tok, "ACCESS_TOKEN=" + tok, "Access_Token = " + tok, "refresh_token=" + tok, "code=" + tok,
		"CODE=" + tok, "client_secret=" + tok, "?x=1&code=" + tok + "&y=2", "?client_secret=" + tok + "#frag",
		"https://example.com/cb?code=" + tok, "https://u:p@example.com/?access_token=" + tok,
		`{"access_token":"` + tok + `"}`, `{"ACCESS_TOKEN" : "` + tok + `"}`, `{"refresh_token":"` + tok + `"}`,
		`{"code":"` + tok + `"}`, `{"client_secret":"` + tok + `"}`,
		`{"access_token":"a\"b` + tok + `"}`,
		// JSON inside a JSON string (an error that holds Asana's body)
		`\"access_token\":\"` + tok + `\"`, `{"errors":[{"message":"{\"access_token\":\"` + tok + `\"}"}]}`,
		// the key then a bare word
		`{"code": ` + tok + `}`, "access_token: " + tok, "access_token:" + tok,
		// URL encoded
		"access_token%3D" + tok, "code%3D" + tok,
	}
	for _, p := range pats {
		if got := Redact(p); strings.Contains(got, tok) || strings.Contains(got, "abcdef0123456789") || strings.Contains(got, "ABCDEF0123456789") {
			t.Errorf("leaks: %q -> %q", p, got)
		}
	}
	for _, p := range pats {
		b := encodeOK(t, Record{Event: EventResult, Reason: &Reason{Code: "x", Message: strings.Repeat("e", 480) + " " + p}}, "")
		if bytes.Contains(b, []byte(tok)) {
			t.Errorf("record leaks: %q", p)
		}
	}
}

// redacting a huge message is not slow, and a token at the cut border does not survive in part.
func TestAttackRedactBigAndBorder(t *testing.T) {
	start := time.Now()
	msg := strings.Repeat("Bearer ", 1<<17) + strings.Repeat("a1/2:", 1<<17)
	// the way a message goes into the line (Redact itself is not meant for megabytes)
	got := redactCut(msg, MaxName).(cutText).Cut
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v", d)
	}
	if strings.Contains(got, "Bearer a") {
		t.Error("left a token")
	}
	for pre := 480; pre <= 500; pre++ {
		m := strings.Repeat("e", pre) + " ghp_ABCDEFGHIJKLMNOP"
		b := encodeOK(t, Record{Event: EventResult, Reason: &Reason{Code: "x", Message: m}}, "")
		if bytes.Contains(b, []byte("ghp_ABC")) {
			t.Errorf("pre %d: a part of the token is in the line", pre)
		}
	}
}

// Redact must not eat what is no secret.
func TestAttackRedactFalsePositives(t *testing.T) {
	for _, s := range []string{
		"status_code=404", "error_code=1", "zipcode=1234", "1/2 of 3:4", "see 2026/12/07 10:15:03",
		"encode=utf8", "barcode=1",
	} {
		if got := Redact(s); got != s {
			t.Errorf("%q -> %q", s, got)
		}
	}
}

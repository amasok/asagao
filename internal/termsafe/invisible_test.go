package termsafe

import (
	"bytes"
	"encoding/json"
	"html"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/oneline"
)

// The invisible characters by name, so that none is in the source.
const (
	vs16 = "\ufe0f"
	vs1  = "\ufe00"
	ivs  = "\U000e0100"
	ivs2 = "\U000e01ef"
	zwnj = "\u200c"
	zwj  = "\u200d"
)

// What is written with a joiner or a variation selector keeps it, one in its place; those
// anywhere else and the characters without a width go.
func TestInvisible(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"emoji", "❤" + vs16 + " 1" + vs16 + "\u20e3 👩" + zwj + "💻 🏳" + vs16 + zwj + "🌈", "❤" + vs16 + " 1" + vs16 + "\u20e3 👩" + zwj + "💻 🏳" + vs16 + zwj + "🌈"},
		{"Persian", "می" + zwnj + "خواهم", "می" + zwnj + "خواهم"},
		{"Devanagari", "क\u094d" + zwj + "ष", "क\u094d" + zwj + "ष"},
		{"kanji", "葛" + ivs + "城 辻" + ivs2, "葛" + ivs + "城 辻" + ivs2},
		{"an ideographic selector after another letter", "a" + ivs + "か" + ivs, "aか"},
		{"a run of selectors", "葛" + ivs + ivs2 + ivs + "❤" + vs16 + vs1 + vs16, "葛" + ivs + "❤" + vs16},
		{"two kinds of selectors", "葛" + ivs + vs1 + "葛" + vs1 + ivs, "葛" + ivs + "葛" + vs1},
		{"selectors at the start and after spaces", vs16 + "a " + vs16 + "b\n" + ivs + "c\u3000" + vs1, "a b\nc\u3000"},
		{"a run of joiners", "a" + zwj + zwnj + zwj + "b", "a" + zwj + "b"},
		{"joiners at the ends", zwj + "a" + zwj + "\n" + zwnj + "b" + zwnj, "a\nb"},
		{"joiners beside a space", "a" + zwj + " " + zwj + "b", "a b"},
		{"a selector after a joiner", "a" + zwj + vs16 + "b", "a" + zwj + "b"},
		{"a selector after a joiner that goes", "a" + zwj + vs16 + vs1 + "\n", "a\n"},
		{"through what is dropped", "葛\x1b" + ivs + "a" + zwj + "\u202e\u200b" + zwj + "b", "葛" + ivs + "a" + zwj + "b"},
		{"zero width", "a\u200bb\u2060c\u2061d\u2062e\u2063f\u2064g\ufeffh", "abcdefgh"},
		{"only invisible", strings.Repeat(ivs+zwj+"\u200b"+vs1, 50), ""},
	} {
		if got := String(c.in); got != c.want {
			t.Errorf("%s: String = %+q, want %+q", c.name, got, c.want)
		}
		if Safe(c.in) != (c.in == c.want) {
			t.Errorf("%s: Safe = %v", c.name, Safe(c.in))
		}
	}
}

// Every way a text goes through keeps and drops the same: a text with no breaks on one
// line, written in pieces, as JSON (raw and decoded), and as HTML with the characters as
// they are or as references. Doing it again changes nothing.
func TestInvisibleSameOnEveryPath(t *testing.T) {
	parts := []string{"a", "葛", "❤", " ", "\n", "\u3000", "é", "\u0301", "<", "&", "\"", "\\", "7",
		vs16, vs1, ivs, ivs2, zwj, zwnj, zwj, "\u200b", "\ufeff", "\u2060", "\x1b", "\u202e", "\U000e0041", "\u200e", "\ufffd"}
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 30000 {
		var b strings.Builder
		for range 1 + rnd.IntN(9) {
			b.WriteString(parts[rnd.IntN(len(parts))])
		}
		s := b.String()
		want := String(s)
		if !Safe(want) || String(want) != want {
			t.Fatalf("String(%+q) = %+q is not settled", s, want)
		}
		if got := strings.TrimSpace(want); String(got) != got {
			t.Fatalf("trimmed, String(%+q) = %+q is not settled", s, want)
		}
		if rep := Replace(s); !Safe(rep) || Replace(rep) != rep {
			t.Fatalf("Replace(%+q) = %+q is not settled", s, rep)
		}
		if one := oneline.Fold(s); oneline.Fold(one) != one || !Safe(one) {
			t.Fatalf("Fold(%+q) = %+q is not settled", s, one)
		} else if !strings.ContainsAny(s, "\n\u200e") && one != want {
			t.Fatalf("Fold(%+q) = %+q, String %+q", s, one, want)
		}

		var out bytes.Buffer
		w := Writer(&out)
		for rest := s; rest != ""; {
			n := 1 + rnd.IntN(min(5, len(rest)))
			if _, err := w.Write([]byte(rest[:n])); err != nil {
				t.Fatal(err)
			}
			rest = rest[n:]
		}
		if out.String() != want {
			t.Fatalf("Writer(%+q) = %+q, want %+q", s, out.String(), want)
		}

		raw, _ := json.Marshal(map[string]string{"k": s})
		var v struct{ K string }
		if err := Unmarshal(raw, &v); err != nil || v.K != want {
			t.Fatalf("Unmarshal(%+q) = %+q, %v, want %+q", s, v.K, err, want)
		}
		doc, ok := JSON(raw, " ")
		if !ok || !Safe(string(doc)) {
			t.Fatalf("JSON(%+q) = %+q %v", s, doc, ok)
		}
		if err := json.Unmarshal(doc, &v); err != nil || v.K != s {
			t.Fatalf("JSON(%+q) changed the value: %+q %v", s, v.K, err)
		}
		// what is left raw in the document is what String leaves
		for _, r := range string(doc) {
			if oneline.Placed(r) && !strings.ContainsRune(want, r) {
				t.Fatalf("JSON(%+q) = %+q has %U raw", s, doc, r)
			}
		}

		// HTML: what is read has nothing left to drop, U+FFFD standing for a reference
		h := strings.NewReplacer("&", "&amp;", "<", "&lt;").Replace(s)
		if got := html.UnescapeString(Refs(String(h))); String(got) != got {
			t.Fatalf("Refs(%+q) reads %+q", h, got)
		}
		var refs strings.Builder
		for _, r := range s {
			refs.WriteString("&#" + itoa(r) + ";")
		}
		if got := html.UnescapeString(Refs(refs.String())); got != Replace(s) {
			t.Fatalf("Refs of references %+q reads %+q, want %+q", s, got, Replace(s))
		}
	}
}

func itoa(r rune) string {
	b, _ := json.Marshal(r)
	return string(b)
}

// In HTML a tag is no part of the text: nothing hides one a tag, nor in an attribute, and
// what goes does not put a reference together.
func TestRefsInvisible(t *testing.T) {
	for in, want := range map[string]string{
		"<b>❤</b>" + vs16:                                  "<b>❤</b>",
		"葛&#xE0100;&#xE0101;":                              "葛&#xE0100;\ufffd",
		"葛&#xE0100" + ivs + ";":                            "葛&#xE0100\ufffd;",
		"👩&zwj;💻 a&zwj;<br>":                               "👩&zwj;💻 a\ufffd<br>",
		"<i>" + ivs + "</i><i>" + vs1 + "</i>":             "<i></i><i></i>",
		"<a href=\"" + vs1 + "x\">y</a>":                   "<a href=\"x\">y</a>",
		"&#x200b;&ZeroWidthSpace;&NoBreak;a":               "\ufffd\ufffd\ufffda",
		"&#x20" + zwj + "2e;":                              "&#x20\ufffd2e;",
		"&caps;":                                           "&caps;",
		strings.Repeat("<b>&#xfe01;</b>", 3):               strings.Repeat("<b>\ufffd</b>", 3),
		"می&zwnj;خواهم " + zwnj + "&#8204;" + "&lt;" + vs1: "می&zwnj;خواهم \ufffd&lt;" + vs1,
	} {
		if got := Refs(in); got != want {
			t.Errorf("Refs(%+q) = %+q, want %+q", in, got, want)
		}
	}
	if got := ReplacePart(vs16 + "\u20e3a" + zwj); got != vs16+"\u20e3a"+zwj {
		t.Errorf("ReplacePart = %+q", got)
	}
	if got := ReplacePart("a" + vs1 + vs1 + "\x1b"); got != "a"+vs1+"\ufffd\ufffd" {
		t.Errorf("ReplacePart = %+q", got)
	}
}

// A character above U+FFFF is written as the two escapes JSON has for it.
func TestJSONEscapesAbove(t *testing.T) {
	out, ok := JSON([]byte("[\"a\U000e0041"+ivs+"\"]"), "")
	if !ok || !strings.Contains(string(out), `a\udb40\udc41\udb40\udd00`) {
		t.Errorf("JSON = %+q %v", out, ok)
	}
}

// A long run is looked at once, not once for each of it.
func TestInvisibleLongRun(t *testing.T) {
	run := strings.Repeat(zwj+vs1+"\u200b", 300_000)
	for _, s := range []string{"a" + run, "a" + run + "b", "a" + run + "\nb"} {
		if got := String(s); len(got) > 5 {
			t.Errorf("%d bytes left", len(got))
		}
		var out bytes.Buffer
		if _, err := Writer(&out).Write([]byte(s)); err != nil || out.Len() > 5 {
			t.Errorf("Writer left %d bytes, %v", out.Len(), err)
		}
		if got := Refs(s); len(got) > 5 {
			t.Errorf("Refs left %d bytes", len(got))
		}
	}
}

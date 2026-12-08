package oneline

import "testing"

// The invisible characters are written as their UTF-8 bytes, so that none is in the source.
const (
	ideoSpace = "\xe3\x80\x80" // U+3000
	nbsp      = "\xc2\xa0"     // U+00A0
	lineSep   = "\xe2\x80\xa8" // U+2028
	rlo       = "\xe2\x80\xae" // U+202E RIGHT-TO-LEFT OVERRIDE
	lri       = "\xe2\x81\xa6" // U+2066
	pdi       = "\xe2\x81\xa9" // U+2069
	lrm       = "\xe2\x80\x8e" // U+200E
	rlm       = "\xe2\x80\x8f" // U+200F
	alm       = "\xd8\x9c"     // U+061C
	zwj       = "\xe2\x80\x8d" // U+200D
)

func TestString(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"plain", "fix the login", "fix the login"},
		{"empty", "", ""},
		{"line breaks and tabs", "a\nb\r\nc\td", "a b c d"},
		{"runs and ends", "  a   b \n\n c  ", "a b c"},
		{"other spaces", "a" + ideoSpace + "b" + nbsp + "c" + lineSep + "d\u0085e\v\ff", "a b c d e f"},
		{"ESC sequence", "a\x1b[31mred\x1b[0m", "a[31mred[0m"},
		{"OSC 52", "x\x1b]52;c;aGk=\x07y", "x]52;c;aGk=y"},
		{"C1 CSI", "a\u009b31mb", "a31mb"},
		{"DEL and NUL", "a\x7fb\x00c", "abc"},
		{"bidi override", "evil" + rlo + "txt.exe", "eviltxt.exe"},
		{"bidi isolates and marks", "a" + lri + "b" + pdi + "c" + lrm + "d" + rlm + "e" + alm + "f", "abcdef"},
		{"tag characters", "hi\U000E0041\U000E007F", "hi"},
		{"invalid UTF-8", "a\xffb", "a�b"},
		{"joiner kept", "👩" + zwj + "💻 work", "👩" + zwj + "💻 work"},
		{"japanese", "ログイン を 直す", "ログイン を 直す"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := String(c.in); got != c.want {
				t.Errorf("String(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestFoldKeepsSpacing(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"plain", "  a  b ", "  a  b "},
		{"line breaks and tabs one each", "a\r\nb\tc", "a  b c"},
		{"other spaces kept", "a" + ideoSpace + "b" + nbsp + "c", "a" + ideoSpace + "b" + nbsp + "c"},
		{"breaks folded", "a" + lineSep + "b\u0085c\vd\fe", "a b c d e"},
		{"ESC dropped", "\x1b[2Jtitle", "[2Jtitle"},
		{"C1 dropped", "a\u0090b\u009cc", "abc"},
		{"bidi dropped", "a" + rlo + "b", "ab"},
		{"invalid UTF-8", "\xc3", "�"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Fold(c.in); got != c.want {
				t.Errorf("Fold(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

// Nothing either function returns could drive the terminal or start a new line.
func TestNoControlLeft(t *testing.T) {
	var all []rune
	for r := rune(0); r < 0x3000; r++ {
		all = append(all, r)
	}
	all = append(all, 0xe0001, 0xe0041, 0xe007f)
	s := string(all)
	for name, f := range map[string]func(string) string{"String": String, "Fold": Fold} {
		for _, r := range f(s) {
			if r != ' ' && (Dropped(r) || r == '\n' || r == '\r' || r == '\t') {
				t.Errorf("%s kept %U", name, r)
			}
		}
	}
}

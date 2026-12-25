package explain

import (
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// The gids handed to the command (explain-command design.md 2 章): digits, or desk: and 16
// lower-case hexadecimal digits; nothing that could be an option, a path or two arguments.
func TestValidGID(t *testing.T) {
	for _, g := range []string{"1210512345678901", "desk:0123456789abcdef", "0", "7", strings.Repeat("9", 32)} {
		if !ValidGID(g) {
			t.Errorf("ValidGID(%q) = false", g)
		}
	}
	for _, g := range []string{
		"", "-1", "--help", "1 2", " 1", "1 ", "../1", "1/2", "1.5", "1%20", "'1'", `"1"`, "1\n", "1\n2", "1\x00", "\x1b[2J1",
		"desk:XYZ", "desk:0123456789abcde", "desk:0123456789abcdef0", "desk:0123456789ABCDEF", "desk:0123456789abcdeg", "desk:",
		"Desk:0123456789abcdef", "desk:0123456789abcde\n", "desk:-123456789abcdef",
		"local:1", "local:0123456789abcdef", "gh:PVTI_abc", "t1", "abc", strings.Repeat("9", 33),
		"１２３", "1２", "١٢٣", "{gid}", "+1", "0x10", "1e3",
	} {
		if ValidGID(g) {
			t.Errorf("ValidGID(%q) = true", g)
		}
	}
}

// The replacement (design.md 2 章): the whole of an argument, a part of it, several times,
// never the first word, and no other {…}.
func TestArgs(t *testing.T) {
	argv := []string{"view-{gid}", "{gid}", "--task={gid}", "/pages/{gid}/{gid}.html", "{name}", "{GID}", "{ gid }", "plain", ""}
	keep := slices.Clone(argv)
	got := Args(argv, "desk:0123456789abcdef")
	want := []string{"view-{gid}", "desk:0123456789abcdef", "--task=desk:0123456789abcdef",
		"/pages/desk:0123456789abcdef/desk:0123456789abcdef.html", "{name}", "{GID}", "{ gid }", "plain", ""}
	if !slices.Equal(got, want) {
		t.Errorf("Args = %q, want %q", got, want)
	}
	if !slices.Equal(argv, keep) {
		t.Errorf("Args changed its argument: %q", argv)
	}
	if got := Args(nil, "1"); len(got) != 0 {
		t.Errorf("Args(nil) = %q", got)
	}
}

func TestFirstLine(t *testing.T) {
	long := strings.Repeat("あ", 300)
	for _, tc := range []struct{ in, want string }{
		{"", ""},
		{"\n\n  \n\t\n", ""},
		{"page not found\nmore\nand more\n", "page not found"},
		{"\n\n  \r\n  second is first  \nthird", "second is first"},
		{"\x1b[2J\x1b[Hgone\x07\n", "[2J[Hgone"},
		{"\x1b\x07\x00\nreal\n", "real"}, // a line of controls only is an empty one
		{"bad \xff\xfe bytes\n", "bad \uFFFD bytes"},
		{"a\rb\n", "a"},
		{"\tname\tnot\t\tfound\t\n", "name not  found"},
		{long + "\n", strings.Repeat("あ", 200) + "…"},
		{strings.Repeat("x", 200), strings.Repeat("x", 200)},
		{"\u202Eevil\u2066\n", "evil"},
	} {
		if got := firstLine([]byte(tc.in)); got != tc.want {
			t.Errorf("firstLine(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestName(t *testing.T) {
	for argv0, want := range map[string]string{"my-explain": "my-explain", "/opt/bin/viewer": "viewer", "/opt/\x1b[2Jx": "[2Jx"} {
		if got := New([]string{argv0, "{gid}"}).Name(); got != want {
			t.Errorf("Name(%q) = %q, want %q", argv0, got, want)
		}
	}
	if got := New(nil).Name(); got != "" {
		t.Errorf("Name of no command = %q", got)
	}
}

// New keeps its own copy of argv.
func TestNewCopies(t *testing.T) {
	argv := []string{"a", "{gid}"}
	r := New(argv)
	argv[0] = "b"
	if r.Name() != "a" {
		t.Errorf("Name = %q", r.Name())
	}
}

func TestErrorsInBothLanguages(t *testing.T) {
	if ja, en := i18n.Message(i18n.Ja, ErrBadGID), i18n.Message(i18n.En, ErrBadGID); ja != "gid の形が正しくありません (数字か desk:…)" || !strings.Contains(en, "gid") || i18n.HasJapanese(en) {
		t.Errorf("ErrBadGID: %q / %q", ja, en)
	}
	if ja, en := i18n.Message(i18n.Ja, ErrBusy), i18n.Message(i18n.En, ErrBusy); ja != "説明のコマンドが 4 個動いています。終わるのを待ってください" || !strings.Contains(en, "4") || i18n.HasJapanese(en) {
		t.Errorf("ErrBusy: %q / %q", ja, en)
	}
}

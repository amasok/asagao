package sync

import "testing"

// Issue #246 段 3 (attack): sameApproved flattens texts and rich notes; what it must still
// tell apart, and what it must treat as the same.
func TestSameApprovedAttack(t *testing.T) {
	cases := []struct {
		name string
		key  string
		a, b any
		want bool
	}{
		{"white space runs", "notes", "a  b\n\tc ", "a b c", true},
		{"different text", "notes", "a b", "a c", false},
		{"text with control chars", "text", "a\x1b[31mb", "a[31mb", true},
		{"html tags only differ", "html_notes", "<body>hi <strong>there</strong></body>", "<body>hi there</body>", true},
		{"html text differs", "html_notes", "<body>hi</body>", "<body>ho</body>", false},
		{"entities", "html_notes", "<body>a &amp; b &lt;c&gt;</body>", "<body>a &amp; b &#60;c&#62;</body>", true},
		{"html vs escaped markup is not a tag", "html_notes", "<body>&lt;b&gt;x&lt;/b&gt;</body>", "<body>x</body>", false},
		{"empty", "html_notes", "", "<body></body>", true},
		{"empty vs text", "html_notes", "", "<body>x</body>", false},
		{"other key is exact", "name", "a  b", "a b", false},
		{"number", "due_on", 1.0, 1, true},
		{"non-string vs string notes", "notes", nil, "x", false},
		{"bool", "completed", true, false, false},
	}
	for _, c := range cases {
		if got := sameApproved(c.key, c.a, c.b); got != c.want {
			t.Errorf("%s: sameApproved(%s, %q, %q) = %v, want %v", c.name, c.key, c.a, c.b, got, c.want)
		}
	}
}

// A mention that points at another person (same visible text) is a different value: the
// check before sending must see it (the comparison only drops the markup, not what it links).
func TestSameApprovedAttackMentionTargetDiffers(t *testing.T) {
	a := `<body><A data-asana-gid="1" data-asana-type="user">@Mina</A> hi</body>`
	b := `<body><A data-asana-gid="2" data-asana-type="user">@Mina</A> hi</body>`
	if sameApproved("html_notes", a, b) {
		t.Error("two mentions of different people with the same text are taken as the same")
	}
}

// A link with another target (same visible text) is a different value too.
func TestSameApprovedAttackLinkTargetDiffers(t *testing.T) {
	a := `<body><a href="https://example.com/ok">docs</a></body>`
	b := `<body><a href="https://evil.example/ph">docs</a></body>`
	if sameApproved("html_text", a, b) {
		t.Error("two links with different targets and the same text are taken as the same")
	}
}

// Tags between words that touch must not make a space of their own where the text has none.
func TestSameApprovedAttackAdjacentTags(t *testing.T) {
	if !sameApproved("html_notes", "<body><strong>hello</strong>world</body>", "<body>helloworld</body>") {
		t.Error("<strong>hello</strong>world differs from helloworld")
	}
}

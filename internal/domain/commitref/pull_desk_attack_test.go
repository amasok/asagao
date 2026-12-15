package commitref

import (
	"fmt"
	"strings"
	"testing"
)

// Attacks on how a pull request's text and branch name give desk tasks (Issue #263, design 3.1).

func deskOf(refs []Ref) []string {
	var out []string
	for _, r := range refs {
		if r.DeskID != "" {
			out = append(out, r.DeskID)
		}
	}
	return out
}

func nthHex(i int) string { return fmt.Sprintf("%016x", i+1) }

// A desk id is never read as a gid or a custom ID, and a gid / custom ID is never a desk id.
func TestAttackDeskRefsAreOnlyDesk(t *testing.T) {
	for _, tc := range []struct{ name, text string }{
		{"text digits", "desk:1234567890123456"},
		{"text digits in a bracket", "(desk:1234567890123456)"},
		{"text digits after a hash", "#desk:1234567890123456"},
	} {
		for _, r := range ParseText(tc.text) {
			if r.TaskGID != "" || r.CustomID != "" {
				t.Errorf("%s: read as %+v", tc.name, r)
			}
		}
	}
	for _, b := range []string{"desk-1234567890123456", "desk/1234567890123456-x", "a/desk_1234567890123456"} {
		for _, r := range ParseBranch(b) {
			if r.TaskGID != "" || r.CustomID != "" || r.Candidate {
				t.Errorf("branch %q: read as %+v", b, r)
			}
		}
	}
	// gids and custom IDs never carry DeskID
	for _, r := range ParsePull("#1204567890123456 asana#ENG-1", "", "eng-42") {
		if r.DeskID != "" {
			t.Errorf("DeskID on %+v", r)
		}
	}
}

// Characters around the id: only a word byte or ":" before, or a word byte after, rejects.
func TestAttackDeskTextNeighbours(t *testing.T) {
	d := "desk:" + dk
	ok := []string{
		"\n" + d, "\t" + d, "(" + d + ")", "[" + d + "]", "\"" + d + "\"", "`" + d + "`", "<" + d + ">",
		"-" + d, "/" + d, "." + d, "," + d, "#" + d, "=" + d,
		d + "-x", d + ".", d + ",", d + ":", d + "/", d + ")", d + "\n",
		"日本語" + d, d + "日本語", "é" + d,
	}
	for _, s := range ok {
		if got := deskOf(ParseText(s)); len(got) != 1 || got[0] != d {
			t.Errorf("ParseText(%q) desk = %v", s, got)
		}
	}
	bad := []string{
		"Adesk:" + dk, "9desk:" + dk, "_desk:" + dk, ":desk:" + dk,
		d + "0", d + "f", d + "F", d + "Z", d + "_",
		"desk:" + dk[:15], "desk: " + dk, "desk::" + dk, "desk:0x" + dk,
		"DESK:" + dk, "Desk:" + dk, "dEsK:" + dk,
		"desk:" + dk[:1] + strings.ToUpper(dk[1:2]) + dk[2:], // one capital hex digit
		"desk:" + dk[:15] + "g",
		"desk:" + dk[:8] + " " + dk[8:],
		"desk:­" + dk, "desk:​" + dk, // zero-width characters
		"desk:" + "０１２３４５６７８９０１２３４５", // full-width digits
	}
	for _, s := range bad {
		if got := deskOf(ParseText(s)); len(got) != 0 {
			t.Errorf("ParseText(%q) desk = %v", s, got)
		}
	}
}

// Two ids joined, 17+ digits, or a long hex string hold no desk id; two ids apart hold two.
func TestAttackDeskTextRuns(t *testing.T) {
	a, b := nthHex(1), nthHex(2)
	if got := deskOf(ParseText("desk:" + a + "desk:" + b)); len(got) != 0 {
		t.Errorf("glued ids: %v", got) // the first runs into "d", the second follows a word byte
	}
	if got := deskOf(ParseText("desk:" + a + " desk:" + b)); len(got) != 2 || got[0] != "desk:"+a || got[1] != "desk:"+b {
		t.Errorf("two ids: %v", got)
	}
	if got := deskOf(ParseText("desk:" + strings.Repeat("a", 64))); len(got) != 0 {
		t.Errorf("a long hex string: %v", got)
	}
	if got := deskOf(ParseText("desk:" + a + "\u0000desk:" + b)); len(got) != 2 {
		t.Errorf("NUL between: %v", got)
	}
}

// 50 references at most; the 51st desk id is dropped, the order is that of the text.
func TestAttackDeskTextCap(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < MaxPullRefs+10; i++ {
		sb.WriteString("desk:" + nthHex(i) + " ")
	}
	got := deskOf(ParseText(sb.String()))
	if len(got) != MaxPullRefs {
		t.Fatalf("%d desk ids", len(got))
	}
	for i, g := range got {
		if g != "desk:"+nthHex(i) {
			t.Fatalf("order: %d is %s", i, g)
		}
	}
	// desk ids share the cap with the gids: 49 gids then desk ids
	var gs strings.Builder
	for i := 0; i < MaxPullRefs-1; i++ {
		fmt.Fprintf(&gs, "https://app.asana.com/0/1/%d ", 1000000000+i)
	}
	gs.WriteString("desk:" + nthHex(0) + " desk:" + nthHex(1))
	refs := ParseText(gs.String())
	if len(refs) != MaxPullRefs {
		t.Fatalf("%d refs", len(refs))
	}
	if d := deskOf(refs); len(d) != 1 || d[0] != "desk:"+nthHex(0) {
		t.Errorf("desk ids kept: %v", d)
	}
	// the same id 1000 times is one
	if got := deskOf(ParseText(strings.Repeat("desk:"+dk+" ", 1000))); len(got) != 1 {
		t.Errorf("repeated: %v", got)
	}
}

// Only the first 64 KiB is read; an id wholly inside is read, one beyond is not; a cut in
// the middle of a multi-byte character or of an id does no harm.
func TestAttackDeskText64KiB(t *testing.T) {
	d := "desk:" + dk
	const limit = 64 << 10 // the documented 64 KiB, not the constant under test
	if MaxTextBytes != limit {
		t.Fatalf("MaxTextBytes = %d, the design says 64 KiB", MaxTextBytes)
	}
	if got := deskOf(ParseText(strings.Repeat(" ", MaxTextBytes-len(d)) + d)); len(got) != 1 {
		t.Errorf("an id ending at the limit: %v", got)
	}
	if got := deskOf(ParseText(strings.Repeat(" ", MaxTextBytes-len(d)+1) + d)); len(got) != 0 {
		t.Errorf("an id ending past the limit: %v", got)
	}
	if got := deskOf(ParseText(strings.Repeat(" ", MaxTextBytes) + d)); len(got) != 0 {
		t.Errorf("an id beyond the limit: %v", got)
	}
	// a character cut at the limit
	for _, ch := range []string{"日", "🙂"} {
		s := strings.Repeat("a", MaxTextBytes-1) + ch + " " + d
		if got := ParseText(s); len(got) != 0 {
			t.Errorf("cut %q: %v", ch, got)
		}
	}
}

// Invalid UTF-8 neither panics nor hides or makes an id.
func TestAttackDeskTextBadUTF8(t *testing.T) {
	d := "desk:" + dk
	for _, s := range []string{
		"\xff" + d, d + "\xff", "\xc3" + d, "\xed\xa0\x80 " + d, "\xf4\x90\x80\x80" + d + "\xe3\x81",
		"desk:\xff" + dk, "desk:" + dk[:8] + "\xff" + dk[8:],
	} {
		got := deskOf(ParseText(s))
		for _, g := range got {
			if g != d {
				t.Errorf("ParseText(%q) made %q", s, g)
			}
		}
	}
	// a stray byte >= 0x80 is no word byte: the id next to it is read
	if got := deskOf(ParseText("\xff" + d)); len(got) != 1 {
		t.Errorf("after a stray byte: %v", got)
	}
	// an invalid branch name
	for _, b := range []string{"\xff/desk-" + dk, "desk-" + dk + "\xff", "desk-\xff" + dk, "\xe3\x81desk-" + dk} {
		_ = ParseBranch(b) // no panic
	}
	big := strings.Repeat("\xff", 4096)
	_ = ParseText(big + d)
	_ = ParseBranch(big)
}

// Branch names: the part after "desk" only; separators, case, doubled separators.
func TestAttackDeskBranch(t *testing.T) {
	d := "desk:" + dk
	for _, b := range []string{
		"desk-" + dk, "desk/" + dk, "desk_" + dk, "desk." + dk, "DESK-" + dk, "dEsK-" + dk,
		"feature/desk-" + dk + "/more", "a-b-desk-" + dk + "-c-d", "desk-desk-" + dk,
		"desk-" + dk + "-" + dk, // the second is after a hex part, not after "desk"
		"x.desk.y.desk-" + dk,
	} {
		if got := deskOf(ParseBranch(b)); len(got) != 1 || got[0] != d {
			t.Errorf("ParseBranch(%q) desk = %v", b, got)
		}
	}
	for _, b := range []string{
		"", "desk", "desk-", dk, "desk--" + dk, "desk-/" + dk, "desk-" + dk[:15], "desk-" + dk + "0",
		"desk-" + strings.ToUpper(dk), "desk:" + dk, "desk " + dk, "mydesk-" + dk, "desks-" + dk,
		dk + "-desk", "desk-x-" + dk, "d-e-s-k-" + dk, "desk​-" + dk,
	} {
		if got := deskOf(ParseBranch(b)); len(got) != 0 {
			t.Errorf("ParseBranch(%q) desk = %v", b, got)
		}
	}
	// two different ids after two "desk" parts
	b := "desk-" + nthHex(1) + "-desk-" + nthHex(2)
	if got := deskOf(ParseBranch(b)); len(got) != 2 {
		t.Errorf("ParseBranch(%q) = %v", b, got)
	}
}

// 255 bytes at most are read of a branch name; 50 ids at most.
func TestAttackDeskBranchLimits(t *testing.T) {
	d := "desk-" + dk
	long := strings.Repeat("a", 255-len(d)) + "/" // "/" is the separator at 255-len(d)
	_ = long
	pre := strings.Repeat("a", 255-len(d)-1) + "/"
	if got := deskOf(ParseBranch(pre + d)); len(got) != 1 {
		t.Errorf("an id ending at 255: %v", got)
	}
	if got := deskOf(ParseBranch(pre + "a" + d)); len(got) != 0 {
		t.Errorf("an id ending past 255: %v", got)
	}
	var sb strings.Builder
	for i := 0; i < 60; i++ {
		sb.WriteString("desk-" + nthHex(i) + "-")
	}
	if got := deskOf(ParseBranch(sb.String())); len(got) > MaxPullRefs || len(got) == 0 {
		t.Errorf("%d ids from a long branch", len(got))
	}
	// via ParsePull the cap holds over title, body and branch together
	var body strings.Builder
	for i := 0; i < MaxPullRefs; i++ {
		body.WriteString("desk:" + nthHex(i) + " ")
	}
	refs := ParsePull("", body.String(), "desk-"+nthHex(99))
	if len(refs) != MaxPullRefs {
		t.Errorf("ParsePull kept %d", len(refs))
	}
}

// ParsePull: the same desk id in the title, the body and the branch is one; a commit never
// gives one; Key and refKey do not collide with a gid of the same digits.
func TestAttackDeskParsePullOnce(t *testing.T) {
	d := "desk:" + dk
	refs := ParsePull(d, d+" "+d, "desk-"+dk)
	if len(refs) != 1 || refs[0].DeskID != d {
		t.Errorf("ParsePull = %+v", refs)
	}
	refs = ParsePull("", "desk:1234567890123456 https://app.asana.com/0/1/1234567890123456", "")
	if len(refs) != 2 {
		t.Errorf("a desk id and the gid of the same digits: %+v", refs)
	}
	if (Ref{DeskID: d}).Key() == (Ref{TaskGID: dk}).Key() {
		t.Error("Key collides")
	}
	for _, msg := range []string{"fixes desk:" + dk, "Closes #desk:" + dk, "desk:" + dk} {
		if got := Parse(msg); len(got) != 0 {
			t.Errorf("Parse(%q) = %+v", msg, got)
		}
	}
}

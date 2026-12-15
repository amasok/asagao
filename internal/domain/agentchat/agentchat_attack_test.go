package agentchat

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// Breaking Parse (Issue #262 段 4, design-proposals.md 1 章).

func blk(lines ...string) string {
	return "答え\n```" + BlockName + "\n" + strings.Join(lines, "\n") + "\n```\n"
}

func TestParseLastBlockOnlyAttack(t *testing.T) {
	a := blk(`{"kind":"subtask","name":"古い"}`) + "\n途中\n" + blk(`{"kind":"subtask","name":"新しい"}`)
	p := Parse(a)
	if len(p.Proposals) != 1 || p.Proposals[0].Name != "新しい" {
		t.Fatalf("%+v", p)
	}
	// a block of another info string after it does not count
	p = Parse(blk(`{"kind":"subtask","name":"本物"}`) + "```json\n" + `{"kind":"subtask","name":"偽"}` + "\n```\n")
	if len(p.Proposals) != 1 || p.Proposals[0].Name != "本物" {
		t.Fatalf("other fence: %+v", p)
	}
	// a block quoted inside another fence is not a block
	p = Parse("````md\n```" + BlockName + "\n" + `{"kind":"subtask","name":"引用"}` + "\n```\n````\n")
	if len(p.Proposals) != 0 {
		t.Fatalf("nested: %+v", p)
	}
}

func TestParseUnclosedBlockAttack(t *testing.T) {
	// cut at the answer's end: what is read is read
	p := Parse("答え\n```" + BlockName + "\n" + `{"kind":"subtask","name":"閉じない"}` + "\n")
	if p.Source != SourceBlock || len(p.Proposals) != 1 {
		t.Fatalf("%+v", p)
	}
	// an unclosed block after a closed one is the last
	p = Parse(blk(`{"kind":"subtask","name":"閉じた"}`) + "```" + BlockName + "\n" + `{"kind":"subtask","name":"閉じない"}`)
	if len(p.Proposals) != 1 || p.Proposals[0].Name != "閉じない" {
		t.Fatalf("%+v", p)
	}
}

func TestParseLimitsAttack(t *testing.T) {
	var ls []string
	for i := range MaxProposals + 5 {
		ls = append(ls, fmt.Sprintf(`{"kind":"subtask","name":"案 %d"}`, i))
	}
	p := Parse(blk(ls...))
	if len(p.Proposals) != MaxProposals || p.Over != 5 || p.Proposals[MaxProposals-1].N != MaxProposals {
		t.Fatalf("20: %d over %d", len(p.Proposals), p.Over)
	}
	// exactly 20: nothing over
	if p := Parse(blk(ls[:MaxProposals]...)); p.Over != 0 || len(p.Proposals) != 20 {
		t.Fatalf("exactly 20: %+v", p.Over)
	}
	// a line of exactly 8KiB is read, one byte more is bad
	pad := func(n int) string {
		base := `{"kind":"memo","text":""}`
		return `{"kind":"memo","text":"` + strings.Repeat("a", n-len(base)) + `"}`
	}
	if l := pad(MaxLineBytes); len(l) != MaxLineBytes {
		t.Fatal("setup")
	} else if p := Parse(blk(l)); len(p.Proposals) != 1 || p.BadLines != 0 {
		t.Errorf("8KiB: %+v", p)
	}
	if p := Parse(blk(pad(MaxLineBytes + 1))); len(p.Proposals) != 0 || p.BadLines != 1 {
		t.Errorf("8KiB+1: %+v", p)
	}
	// name 200, text 4000 characters (not bytes)
	long := strings.Repeat("あ", 300)
	p = Parse(blk(`{"kind":"subtask","name":"` + long + `","notes":"` + strings.Repeat("i", 5000) + `"}`))
	if n := utf8.RuneCountInString(p.Proposals[0].Name); n != MaxName {
		t.Errorf("name %d", n)
	}
	if n := utf8.RuneCountInString(p.Proposals[0].Text); n != MaxText {
		t.Errorf("text %d", n)
	}
	p = Parse(blk(`{"kind":"subtask","name":"` + strings.Repeat("a", MaxName) + `"}`))
	if utf8.RuneCountInString(p.Proposals[0].Name) != MaxName {
		t.Errorf("exact 200")
	}
	// over-limit proposals don't shift the numbering of those kept
	p = Parse(blk(`not json`, `{"kind":"x"}`, `{"kind":"subtask","name":""}`, `{"kind":"subtask","name":"ok"}`))
	if len(p.Proposals) != 1 || p.Proposals[0].N != 1 || p.BadLines != 1 || p.UnknownKinds != 1 || p.Skipped != 1 {
		t.Errorf("counts %+v", p)
	}
}

func TestParseListLimitAttack(t *testing.T) {
	var ls []string
	for i := range 25 {
		ls = append(ls, fmt.Sprintf("- 項目 %d", i))
	}
	p := Parse(strings.Join(ls, "\n"))
	if p.Source != SourceList || len(p.Proposals) != MaxProposals || p.Over != 5 {
		t.Fatalf("%+v", p)
	}
	// items inside a fence and nested items are not read
	p = Parse("- 外\n  - 入れ子\n```\n- 柵の中\n```\n")
	if len(p.Proposals) != 1 || p.Proposals[0].Name != "外" {
		t.Fatalf("%+v", p.Proposals)
	}
}

func TestParseControlCharsAttack(t *testing.T) {
	// JSON escapes come back as the characters after decoding
	bs := "\x5c" + "u"
	l := `{"kind":"subtask","name":"a\u001b[31mb\u0007c` + bs + `202ed` + bs + `2066e\u0085f\u009bg` + bs + `feffh","notes":"x\u001b]52;c;AAAA\u0007y` + bs + `202ez\r\nw"}`
	p := Parse(blk(l))
	if len(p.Proposals) != 1 {
		t.Fatalf("%+v", p)
	}
	for _, s := range []string{p.Proposals[0].Name, p.Proposals[0].Text} {
		for _, r := range s {
			if r == 0x1b || r == 7 || r == 0x202e || r == 0x2066 || r == 0x85 || r == 0x9b || r == '\r' {
				t.Errorf("%U left in %q", r, s)
			}
		}
	}
	// a list item too
	rlo := string(rune(0x202e))
	p = Parse("- 名前\x1b[2J" + rlo + "終わり\n")
	if strings.ContainsAny(p.Proposals[0].Name, "\x1b"+rlo) {
		t.Errorf("list: %q", p.Proposals[0].Name)
	}
	// a name is on one line; a text keeps its line breaks
	p = Parse(blk(`{"kind":"subtask","name":"一行目\n二行目\t三","notes":"a\nb"}`))
	if strings.ContainsAny(p.Proposals[0].Name, "\n\t") || p.Proposals[0].Text != "a\nb" {
		t.Errorf("%q %q", p.Proposals[0].Name, p.Proposals[0].Text)
	}
}

func TestParseInvalidUTF8Attack(t *testing.T) {
	p := Parse(blk("{\"kind\":\"subtask\",\"name\":\"a\xff\xfeb\xc3\",\"notes\":\"\x80\"}"))
	for _, pr := range p.Proposals {
		if !utf8.ValidString(pr.Name) || !utf8.ValidString(pr.Text) {
			t.Errorf("invalid UTF-8 left: %q %q", pr.Name, pr.Text)
		}
	}
	if !utf8.ValidString(Parse("- a\xff\xfe\n").Proposals[0].Name) {
		t.Error("list invalid UTF-8")
	}
	// a real U+FFFD is kept as is
	if n := Name("a�b"); n != "a�b" {
		t.Errorf("%q", n)
	}
}

func TestParseKindAndGIDAttack(t *testing.T) {
	for _, bad := range []string{"abc", "12 3", "desk:XYZ", "desk:0123456789ABCDEF", "desk:0123", strings.Repeat("1", 33), "-1", "１２３"} {
		p := Parse(blk(`{"kind":"memo","target":"` + bad + `","text":"x"}`))
		if len(p.Proposals) != 0 || p.Skipped != 1 {
			t.Errorf("gid %q taken: %+v", bad, p)
		}
	}
	for _, good := range []string{"123", "desk:0123456789abcdef"} {
		if p := Parse(blk(`{"kind":"memo","target":"` + good + `","text":"x"}`)); len(p.Proposals) != 1 {
			t.Errorf("gid %q refused", good)
		}
	}
	// non-string fields are bad lines; JSON that is not an object too
	p := Parse(blk(`{"kind":"subtask","name":5}`, `[1]`, `"x"`, `null`, `{"kind":"SUBTASK","name":"x"}`))
	if len(p.Proposals) != 0 {
		t.Errorf("%+v", p)
	}
}

func TestHashAttack(t *testing.T) {
	a := Proposal{Kind: KindSubtask, Name: "ab", Text: "c"}
	b := Proposal{Kind: KindSubtask, Name: "a", Text: "bc"}
	if a.Hash() == b.Hash() {
		t.Error("fields run together")
	}
	c := a
	c.N = 9
	if a.Hash() != c.Hash() {
		t.Error("the number is in the hash")
	}
}

package agentchat

import (
	"fmt"
	"strings"
	"testing"
)

func block(lines ...string) string {
	return "答えです。\n\n```" + BlockName + "\n" + strings.Join(lines, "\n") + "\n```\n"
}

func TestParseBlock(t *testing.T) {
	ans := block(
		`{"kind":"subtask","parent":"1201234567890","name":"B 社に見積もりを頼む","notes":"12/20 までに"}`,
		`{"kind":"subtask","parent":"desk:8f3a1c0e5b7d2a94","name":"比べる表に納期の列を足す"}`,
		`{"kind":"memo","target":"1201234567890","text":"A 社は年明けまで動けない。"}`,
	)
	p := Parse(ans)
	if p.Source != SourceBlock || len(p.Proposals) != 3 || p.BadLines+p.UnknownKinds+p.Skipped+p.Over != 0 {
		t.Fatalf("parsed = %+v", p)
	}
	want := []Proposal{
		{N: 1, Kind: KindSubtask, Place: "1201234567890", Name: "B 社に見積もりを頼む", Text: "12/20 までに", Source: SourceBlock},
		{N: 2, Kind: KindSubtask, Place: "desk:8f3a1c0e5b7d2a94", Name: "比べる表に納期の列を足す", Source: SourceBlock},
		{N: 3, Kind: KindMemo, Place: "1201234567890", Text: "A 社は年明けまで動けない。", Source: SourceBlock},
	}
	for i := range want {
		if p.Proposals[i] != want[i] {
			t.Errorf("%d = %+v, want %+v", i, p.Proposals[i], want[i])
		}
	}
}

// The JSON escapes come back when it is read: every field is cleaned after.
func TestParseCleansAfterJSON(t *testing.T) {
	ans := block(
		`{"kind":"subtask","parent":"12\u001b34","name":"a\u001b]52;c;Zm9v\u0007b‮c","notes":"x\u001b[31my\nz\u009b"}`,
		`{"kind":"subtask","name":"n‮│名前","notes":"ok"}`,
		`{"kind":"memo","target":"desk:8f3a1c0e5b7d2a9‎4","text":"\u001b[2Jhi"}`,
	)
	p := Parse(ans)
	if len(p.Proposals) != 3 {
		t.Fatalf("parsed = %+v", p)
	}
	for _, pr := range p.Proposals {
		for _, s := range []string{pr.Place, pr.Name, pr.Text} {
			if strings.ContainsAny(s, "\x1b\x07‮\u009b‎") {
				t.Errorf("control characters left in %q", s)
			}
		}
	}
	if p.Proposals[0].Place != "1234" || p.Proposals[0].Name != "a]52;c;Zm9vbc" || p.Proposals[0].Text != "x[31my\nz" {
		t.Errorf("first = %+v", p.Proposals[0])
	}
	if p.Proposals[1].Name != "n名前" {
		t.Errorf("the bar is left in the name: %q", p.Proposals[1].Name)
	}
	if p.Proposals[2].Place != "desk:8f3a1c0e5b7d2a94" {
		t.Errorf("target = %q", p.Proposals[2].Place)
	}
}

func TestParseLimitsAndSkips(t *testing.T) {
	var lines []string
	lines = append(lines,
		`not json`,
		`{"kind":"subtask","name":"`+strings.Repeat("x", MaxLineBytes)+`"}`,
		`["kind","subtask"]`,
		`{"kind":"subtask","name":1}`,
		`{"kind":"task","name":"知らない種類"}`,
		`{"kind":"subtask","name":"   "}`,
		`{"kind":"memo","text":""}`,
		`{"kind":"subtask","parent":"desk:XYZ","name":"形の違う親"}`,
		`{"kind":"subtask","parent":"gh:1","name":"GitHub"}`,
		`{"kind":"memo","target":"12 34","text":"空白"}`,
	)
	for i := range 25 {
		lines = append(lines, fmt.Sprintf(`{"kind":"subtask","name":"案 %d"}`, i+1))
	}
	p := Parse(block(lines...))
	if p.BadLines != 4 || p.UnknownKinds != 1 || p.Skipped != 5 || p.Over != 5 || len(p.Proposals) != MaxProposals {
		t.Fatalf("bad %d unknown %d skipped %d over %d n %d", p.BadLines, p.UnknownKinds, p.Skipped, p.Over, len(p.Proposals))
	}
	if p.Proposals[0].N != 1 || p.Proposals[0].Name != "案 1" || p.Proposals[19].N != 20 {
		t.Errorf("numbers: %+v %+v", p.Proposals[0], p.Proposals[19])
	}
	long := Parse(block(`{"kind":"subtask","name":"` + strings.Repeat("名", 300) + `","notes":"` + strings.Repeat("x", 5000) + `"}`)) // within the line's bytes
	if n := len([]rune(long.Proposals[0].Name)); n != MaxName {
		t.Errorf("name %d characters", n)
	}
	if n := len([]rune(long.Proposals[0].Text)); n != MaxText {
		t.Errorf("notes %d characters", n)
	}
}

// Only the last block of that very name is read; look-alikes are not.
func TestParseLastBlockOnly(t *testing.T) {
	ans := "```" + BlockName + "\n" + `{"kind":"subtask","name":"前の案"}` + "\n```\n" +
		"```asagao-proposals-x\n" + `{"kind":"subtask","name":"似た名前"}` + "\n```\n" +
		"```asagao-proposal\n" + `{"kind":"subtask","name":"似た名前 2"}` + "\n```\n" +
		"```" + BlockName + "\n" + `{"kind":"subtask","name":"最後の案"}` + "\n```\n" +
		"```json\n" + `{"kind":"subtask","name":"別のブロック"}` + "\n```\n"
	p := Parse(ans)
	if len(p.Proposals) != 1 || p.Proposals[0].Name != "最後の案" {
		t.Fatalf("parsed = %+v", p)
	}
	// a block in another code block (longer fence) is not one
	inner := "````md\n```" + BlockName + "\n" + `{"kind":"subtask","name":"中"}` + "\n```\n````\n- 外の箇条書き\n"
	if p := Parse(inner); p.Source != SourceList || len(p.Proposals) != 1 || p.Proposals[0].Name != "外の箇条書き" {
		t.Errorf("nested = %+v", p)
	}
}

func TestParseList(t *testing.T) {
	ans := "まとめ:\n- 見積もりを頼む\n  - 入れ子は候補にしない\n* 表を作る\n1. 会議を入れる\n12. 二桁\n-なし\n+ プラスは違う\n" +
		"```\n- コードの中\n```\n~~~\n* チルダの中\n~~~\n- \x1b]0;t\x07タイトル\n"
	p := Parse(ans)
	var names []string
	for _, pr := range p.Proposals {
		names = append(names, pr.Name)
		if pr.Source != SourceList || pr.Kind != KindSubtask || pr.Place != "" || pr.Text != "" {
			t.Errorf("proposal %+v", pr)
		}
	}
	want := []string{"見積もりを頼む", "表を作る", "会議を入れる", "二桁", "]0;tタイトル"}
	if strings.Join(names, "|") != strings.Join(want, "|") {
		t.Errorf("names = %q", names)
	}
	var many strings.Builder
	for i := range 30 {
		fmt.Fprintf(&many, "- %d %s\n", i, strings.Repeat("長", 300))
	}
	p = Parse(many.String())
	if len(p.Proposals) != MaxProposals || p.Over != 10 || len([]rune(p.Proposals[0].Name)) != MaxName {
		t.Errorf("list limits: %d over %d", len(p.Proposals), p.Over)
	}
	if p := Parse("ただの文章です。"); p.Source != "" || len(p.Proposals) != 0 {
		t.Errorf("no list: %+v", p)
	}
	// a block with nothing readable is still the block: the list is not read
	if p := Parse("- 箇条書き\n" + block(`bad`)); p.Source != SourceBlock || len(p.Proposals) != 0 || p.BadLines != 1 {
		t.Errorf("empty block: %+v", p)
	}
}

func TestHash(t *testing.T) {
	a := Proposal{N: 1, Kind: KindSubtask, Place: "1", Name: "a", Text: "b"}
	b := a
	b.N = 7
	if a.Hash() != b.Hash() || len(a.Hash()) != 16 {
		t.Errorf("the number changes the hash: %s %s", a.Hash(), b.Hash())
	}
	for _, c := range []Proposal{
		{Kind: KindMemo, Place: "1", Name: "a", Text: "b"},
		{Kind: KindSubtask, Place: "2", Name: "a", Text: "b"},
		{Kind: KindSubtask, Place: "1", Name: "ab", Text: ""},
		{Kind: KindSubtask, Place: "1", Name: "a", Text: "c"},
	} {
		if c.Hash() == a.Hash() {
			t.Errorf("same hash for %+v", c)
		}
	}
}

func TestWithoutBlock(t *testing.T) {
	one := `{"kind":"subtask","name":"案"}`
	open, other := "```"+BlockName+"\n", "```sh\nls\n```\n"
	for name, c := range map[string][2]string{
		"no block":           {"- a\n- b", "- a\n- b"},
		"the block":          {"答え\n\n" + open + one + "\n```\n", "答え"},
		"text after it":      {"前\n" + open + one + "\n```\n後", "前\n後"},
		"left open":          {"前\n" + open + one, "前"},
		"another beside it":  {other + open + one + "\n```\n", strings.TrimSuffix(other, "\n")},
		"only the last":      {open + one + "\n```\n" + open + one + "\n```", strings.TrimSuffix(open+one+"\n```\n", "\n")},
		"a line not read":    {"前\n" + open + one + "\n隠した文\n```", "前\n" + open + one + "\n隠した文\n```"},
		"an unknown kind":    {open + one + "\n" + `{"kind":"run","name":"x"}` + "\n```", open + one + "\n" + `{"kind":"run","name":"x"}` + "\n```"},
		"an empty block":     {"前\n" + open + "```", "前\n" + open + "```"},
		"a memo with a text": {open + `{"kind":"memo","text":"m"}` + "\n```", ""},
	} {
		if got := WithoutBlock(c[0]); got != c[1] {
			t.Errorf("%s: %q, want %q", name, got, c[1])
		}
	}
}

func TestIsGID(t *testing.T) {
	for s, want := range map[string]bool{
		"1201234567890": true, "desk:8f3a1c0e5b7d2a94": true, "": false, "desk:8F3A1C0E5B7D2A94": false,
		"desk:8f3a": false, "gh:1": false, "local:abc": false, "12a": false, "-1": false,
		strings.Repeat("1", 33): false,
	} {
		if IsGID(s) != want {
			t.Errorf("IsGID(%q) = %v", s, !want)
		}
	}
}

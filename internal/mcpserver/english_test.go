package mcpserver

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/wire"
)

// What an agent reads of the server is in English (Issue #171, design 4.2): the
// instructions, the tools' and their arguments' descriptions, and the prompts. The
// Japanese values the server really gives (a role of redact, the local project's name, the
// image link) are quoted as they are, with an English gloss; quotedJapanese lists them.
var quotedJapanese = []string{
	`"作業メモ"`, `"自分"`, `"担当者"`, `"フォロワー"`, `"書いた人"`, `"作成者"`, `"レビュアー"`,
	`![画像](asana:<gid>)`, `"<name> のコピー"`, `"未設定"`, `"未割り当て"`, `"期日"`, `"締め切り"`,
}

// japaneseRe matches kana, kanji and the full-width punctuation of Japanese text.
var japaneseRe = regexp.MustCompile(`[\x{3000}-\x{30FF}\x{3400}-\x{4DBF}\x{4E00}-\x{9FFF}\x{FF00}-\x{FFEF}]`)

func checkEnglish(t *testing.T, what, s string, alsoAllowed ...string) {
	t.Helper()
	for _, q := range append(quotedJapanese, alsoAllowed...) {
		s = strings.ReplaceAll(s, q, "")
	}
	if m := japaneseRe.FindAllString(s, -1); len(m) > 0 {
		t.Errorf("%s has Japanese %q outside a quoted value:\n%s", what, strings.Join(m, ""), s)
	}
}

// strs is every string inside v (a decoded JSON value).
func strs(v any) []string {
	switch v := v.(type) {
	case string:
		return []string{v}
	case []any:
		var out []string
		for _, e := range v {
			out = append(out, strs(e)...)
		}
		return out
	case map[string]any:
		var out []string
		for _, e := range v {
			out = append(out, strs(e)...)
		}
		return out
	}
	return nil
}

func TestMCPTextIsEnglish(t *testing.T) {
	ctx := context.Background()
	for _, readOnly := range []bool{false, true} {
		cs := connect(t, &Server{app: wire.AgentUseCases(seed(t)), ReadOnly: readOnly, ContextDir: t.TempDir()})
		checkEnglish(t, "instructions", cs.InitializeResult().Instructions)

		tools, err := cs.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(tools.Tools) < 20 {
			t.Fatalf("only %d tools", len(tools.Tools))
		}
		for _, tool := range tools.Tools {
			checkEnglish(t, tool.Name+" description", tool.Description)
			b, err := json.Marshal(tool.InputSchema)
			if err != nil {
				t.Fatal(err)
			}
			var schema any
			if err := json.Unmarshal(b, &schema); err != nil {
				t.Fatal(err)
			}
			for _, s := range strs(schema) {
				checkEnglish(t, tool.Name+" arguments", s)
			}
		}

		prompts, err := cs.ListPrompts(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range prompts.Prompts {
			checkEnglish(t, p.Name+" title", p.Title)
			checkEnglish(t, p.Name+" description", p.Description)
			for _, a := range p.Arguments {
				checkEnglish(t, p.Name+" argument "+a.Name, a.Description)
			}
		}
		// The prompts' text, for my tasks and for a project (its name comes from Asana).
		for _, name := range []string{"standup", "triage_overdue", "weekly_review"} {
			for _, args := range []map[string]string{nil, {"project": "p1"}} {
				text, err := getPrompt(t, cs, name, args)
				if err != nil {
					t.Fatalf("%s %v: %v", name, args, err)
				}
				checkEnglish(t, name+" text", text, "[家族]新居プロジェクト")
			}
		}
		// ask_task's text: the task's names come from Asana.
		text, err := getPrompt(t, cs, "ask_task", map[string]string{"task": "t1", "question": "what next?"})
		if err != nil {
			t.Fatal(err)
		}
		checkEnglish(t, "ask_task text", text, "[家族]新居プロジェクト", "ソファを買う", "家具")
	}
}

package cli

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/desk"
)

// [write] agent_comment_footer (Issue #248) through the CLI: only ASAGAO_ACTOR=agent gets
// the line; the dry run shows it; a footer that is refused stops the CLI.

const cliFooter = "🤖 AI エージェントによるコメント"

func footerCLI(t *testing.T, actor, footer string) string {
	t.Helper()
	path := fieldsCLIEnv(t)
	cfg := "[auth]\ntoken_store = \"file\"\n" + fmt.Sprintf("[write]\nagent_comment_footer = %q\n", footer)
	if err := os.WriteFile(config.FilePath(), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, k := range desk.AgentEnvs {
		t.Setenv(k, "")
	}
	t.Setenv(desk.ActorEnv, actor)
	return path
}

// commentsOf is the text and html_text of the comments of t1 in the store.
func commentsOf(t *testing.T, path string) (texts, htmls []string) {
	t.Helper()
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	d, err := st.GetTask(context.Background(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range d.Stories {
		if s.Type == "comment" {
			texts, htmls = append(texts, s.Text), append(htmls, s.HTMLText)
		}
	}
	return
}

func TestAttackFooterCLIAgentAdds(t *testing.T) {
	path := footerCLI(t, "agent", cliFooter)
	if out, err := runCLI(t, "comment", "add", "t1", "直しました"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	texts, htmls := commentsOf(t, path)
	if len(texts) != 1 || !strings.HasSuffix(texts[0], "\n\n"+cliFooter) ||
		(htmls[0] != "" && !strings.HasSuffix(htmls[0], "\n\n"+cliFooter+"</body>")) {
		t.Errorf("text %q html %q", texts, htmls)
	}
	// written back as it was read: still one line
	out, err := runCLI(t, "task", "show", "t1", "--offline")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(out, cliFooter) != 1 {
		t.Errorf("task show:\n%s", out)
	}
}

func TestAttackFooterCLIHumanNone(t *testing.T) {
	// any other value of ASAGAO_ACTOR ("AGENT", "agent ", "1") is cli:agent (desk.CLIActor)
	for _, actor := range []string{"", "0", "false", "no"} {
		path := footerCLI(t, actor, cliFooter)
		if out, err := runCLI(t, "comment", "add", "t1", "人の言葉"); err != nil {
			t.Fatalf("%q: %v\n%s", actor, err, out)
		}
		texts, htmls := commentsOf(t, path)
		for i := range texts {
			if strings.Contains(texts[i], cliFooter) || strings.Contains(htmls[i], cliFooter) {
				if actor == "mcp:x" {
					continue // an actor named mcp:… is an agent's name; the design may treat it as one
				}
				t.Errorf("actor %q: footer on %q / %q", actor, texts[i], htmls[i])
			}
		}
	}
}

func TestAttackFooterCLIDryRun(t *testing.T) {
	path := footerCLI(t, "agent", cliFooter)
	before := storeState(t, path)
	out, errOut, err := runCLISplit(t, "comment", "add", "t1", "確認", "--dry-run")
	if err != nil {
		t.Fatalf("%v\n%s%s", err, out, errOut)
	}
	if !strings.Contains(out, cliFooter) {
		t.Errorf("the dry run does not show the footer:\n%s", out)
	}
	if storeState(t, path) != before {
		t.Error("the dry run changed the store")
	}
	m := tokenRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no token:\n%s", out)
	}
	if _, _, err := runCLISplit(t, "comment", "add", "t1", "確認", "--confirm", m[1]); err != nil {
		t.Fatal(err)
	}
	texts, _ := commentsOf(t, path)
	if len(texts) != 1 || !strings.HasSuffix(texts[0], "\n\n"+cliFooter) {
		t.Errorf("texts %q", texts)
	}
}

func TestAttackFooterCLIEmptyBodyRefused(t *testing.T) {
	path := footerCLI(t, "agent", cliFooter)
	for _, body := range []string{cliFooter, "**" + cliFooter + "**", "   "} {
		if _, err := runCLI(t, "comment", "add", "t1", body); err == nil {
			t.Errorf("%q: comment of nothing but the footer was added", body)
		}
	}
	if texts, _ := commentsOf(t, path); len(texts) != 0 {
		t.Errorf("comments %q", texts)
	}
}

// A footer that CheckAgentFooter refuses stops the CLI at start, even for a human.
func TestAttackFooterCLIBadSettingStops(t *testing.T) {
	for name, v := range map[string]string{
		"newline":   "a\nb",
		"cr":        "a\rb",
		"two by":    "{by}{by}",
		"brace":     "{name}",
		"rlo":       "a" + string(rune(0x202E)) + "b",
		"zero wide": "a" + string(rune(0x200B)) + "b",
		"too long":  strings.Repeat("あ", 201),
		"esc":       "a" + string(rune(0x1b)) + "[31m",
	} {
		t.Run(name, func(t *testing.T) {
			footerCLI(t, "agent", v)
			out, err := runCLI(t, "comment", "add", "t1", "x")
			if err == nil {
				t.Fatalf("started with %q:\n%s", v, out)
			}
			if strings.ContainsFunc(err.Error(), func(r rune) bool { return r == 0x1b || r == 0x202E || r == 0x200B }) {
				t.Errorf("the error shows the character itself: %q", err)
			}
		})
	}
}

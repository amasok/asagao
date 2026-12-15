//go:build unix

package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// `chat apply` and the proposals of `chat show` (Issue #262 段 4, design-proposals.md 4 章).

const applyAgent = `cat >/dev/null
cat <<'EOF'
答えです。

` + "```asagao-proposals" + `
{"kind":"subtask","name":"B 社に見積もりを頼む","notes":"12/20 までに"}
{"kind":"memo","text":"A 社は年明けまで動けない。"}
{"kind":"subtask","parent":"999","name":"置けない"}
` + "```" + `
EOF`

// chatWithProposals asks t1 once with the agent above and returns the conversation.
func chatWithProposals(t *testing.T) string {
	t.Helper()
	askEnv(t, applyAgent)
	_, errOut, err := runAskCLI(t, "", "task", "ask", "t1", "どうする？")
	id := chatIDRe.FindString(errOut)
	if err != nil || id == "" {
		t.Fatalf("%v %q", err, errOut)
	}
	return id
}

func TestChatApplyCLI(t *testing.T) {
	id := chatWithProposals(t)
	// without a terminal and the flags: the list, nothing made
	out, errOut, err := runAskCLI(t, "", "chat", "apply", id)
	if err != nil || !strings.Contains(out, "回 1 の案 (エージェントの答えのブロックから、3 件):") ||
		!strings.Contains(out, "1. サブタスク「B 社に見積もりを頼む」 → ") || !strings.Contains(out, "     │ 12/20 までに\n") ||
		!strings.Contains(out, "3. サブタスク「置けない」") || !strings.Contains(out, "✗ 置き先が会話の材料にありません") ||
		!strings.Contains(errOut, "--pick と --yes") {
		t.Fatalf("%v %q\n%s", err, errOut, out)
	}
	if _, _, err := runAskCLI(t, "", "chat", "apply", id, "--pick", "1"); err != nil {
		t.Fatal(err)
	}
	if out, _, _ := runAskCLI(t, "", "chat", "show", id); strings.Contains(out, "済 (") {
		t.Fatalf("made without --yes:\n%s", out)
	}
	// --dry-run writes nothing
	out, _, err = runAskCLI(t, "", "chat", "apply", id, "--pick", "all", "--dry-run")
	if err != nil || !strings.Contains(out, "--dry-run: 作るのは次の 2 件です") || !strings.Contains(out, "3. 置き先が会話の材料にありません") {
		t.Fatalf("dry run: %v\n%s", err, out)
	}
	if out, _, _ := runAskCLI(t, "", "chat", "show", id); strings.Contains(out, "済 (") {
		t.Fatalf("made by --dry-run:\n%s", out)
	}
	// --pick and --yes make them; the gids are printed
	out, _, err = runAskCLI(t, "", "chat", "apply", id, "--pick", "1,2", "--yes")
	if err != nil || !strings.Contains(out, "作りました 2 件。") || strings.Count(out, "  desk:") != 2 {
		t.Fatalf("apply: %v\n%s", err, out)
	}
	// the second time without a terminal: not made again
	out, _, err = runAskCLI(t, "", "--json", "chat", "apply", id, "--pick", "1", "--yes")
	var res struct {
		Made    []struct{ GID string } `json:"made"`
		NotMade []struct {
			N      int    `json:"n"`
			Reason string `json:"reason"`
		} `json:"not_made"`
	}
	if err != nil || json.Unmarshal([]byte(out), &res) != nil || len(res.Made) != 0 || len(res.NotMade) != 1 ||
		!strings.Contains(res.NotMade[0].Reason, "もう作りました") {
		t.Fatalf("again: %v\n%s", err, out)
	}
	// show lists them with 済
	out, _, err = runAskCLI(t, "", "chat", "show", id)
	if err != nil || strings.Count(out, "済 (desk:") != 2 {
		t.Fatalf("show: %v\n%s", err, out)
	}
	if _, _, err := runAskCLI(t, "", "chat", "apply", id, "--pick", "x", "--yes"); err == nil {
		t.Error("a bad --pick")
	}
}

// On a terminal: the numbers are asked, then y/N; a proposal made is made again only
// after a y.
func TestChatApplyTerminal(t *testing.T) {
	id := chatWithProposals(t)
	old := terminalIO
	terminalIO = func(*cobra.Command) bool { return true }
	t.Cleanup(func() { terminalIO = old })
	out, _, err := runAskCLI(t, "1\nn\n", "chat", "apply", id)
	if err != nil || !strings.Contains(out, "作るものを番号で選んでください") || !strings.Contains(out, "サブタスク 1 件とメモ 0 件をローカルに作ります") ||
		!strings.Contains(out, "何も作りませんでした。") {
		t.Fatalf("no: %v\n%s", err, out)
	}
	out, _, err = runAskCLI(t, "1\ny\n", "chat", "apply", id)
	if err != nil || !strings.Contains(out, "作りました 1 件。") {
		t.Fatalf("yes: %v\n%s", err, out)
	}
	out, _, err = runAskCLI(t, "1\nn\ny\n", "chat", "apply", id)
	if err != nil || !strings.Contains(out, "案 1 はもう作りました。もう一度作りますか") || strings.Contains(out, "作りました 1 件。") {
		t.Fatalf("not again: %v\n%s", err, out)
	}
	out, _, err = runAskCLI(t, "1\ny\ny\n", "chat", "apply", id)
	if err != nil || !strings.Contains(out, "作りました 1 件。") {
		t.Fatalf("again: %v\n%s", err, out)
	}
	if out, _, _ := runAskCLI(t, "", "chat", "show", id); strings.Count(out, "desk:") < 2 {
		t.Errorf("made twice: \n%s", out)
	}
}

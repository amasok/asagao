//go:build unix

package cli

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// The conversations on the command line (Issue #262 段 2): task ask keeps each answered
// turn, --chat goes on with one, chat list|show|delete read and delete them.

var chatIDRe = regexp.MustCompile(`chat:[0-9a-f]{16}`)

func TestChatAskContinueAndCommands(t *testing.T) {
	askEnv(t, "cat >/dev/null; echo answer-$$")
	// --prompt-only keeps nothing
	if _, _, err := runAskCLI(t, "", "task", "ask", "t1", "--prompt-only", "q0"); err != nil {
		t.Fatal(err)
	}
	if out, _, err := runAskCLI(t, "", "chat", "list"); err != nil || !strings.Contains(out, "会話はありません") {
		t.Fatalf("after --prompt-only: %q %v", out, err)
	}
	out, errOut, err := runAskCLI(t, "", "task", "ask", "t1", "一つ目")
	if err != nil || !strings.HasPrefix(out, "answer-") {
		t.Fatalf("%v %q %q", err, out, errOut)
	}
	id := chatIDRe.FindString(errOut)
	if id == "" || !strings.Contains(errOut, "1 回目") {
		t.Fatalf("no chat id on stderr: %q", errOut)
	}
	first := strings.TrimSpace(out)
	// the next question has the conversation so far in its text
	text, _, err := runAskCLI(t, "", "task", "ask", "t1", "--chat", "last", "--prompt-only", "二つ目")
	if err != nil || !strings.Contains(text, "## これまでのやりとり (古い順、1 回)") || !strings.Contains(text, "│ 一つ目\n") ||
		!strings.Contains(text, "│ "+first+"\n") {
		t.Fatalf("%v\n%s", err, text)
	}
	_, errOut, err = runAskCLI(t, "", "task", "ask", "t1", "--chat", id, "二つ目")
	if err != nil || chatIDRe.FindString(errOut) != id || !strings.Contains(errOut, "2 回目") {
		t.Fatalf("%v %q", err, errOut)
	}
	// another scope or target is refused, and nothing is asked
	if _, _, err := runAskCLI(t, "", "task", "ask", "t1", "--tree", "--chat", id, "q"); err == nil {
		t.Error("--tree with a task conversation")
	}
	if _, _, err := runAskCLI(t, "", "project", "ask", "p1", "--chat", id, "q"); err == nil {
		t.Error("a project with a task conversation")
	}
	if _, _, err := runAskCLI(t, "", "task", "ask", "t1", "--chat", "chat:zz", "q"); err == nil {
		t.Error("a bad id")
	}
	// --chat last without a conversation of that scope starts one
	_, errOut, err = runAskCLI(t, "", "task", "ask", "t1", "--tree", "--chat", "last", "木")
	if err != nil || !strings.Contains(errOut, "新しい会話にします") {
		t.Fatalf("%v %q", err, errOut)
	}
	treeID := chatIDRe.FindString(errOut)
	if treeID == "" || treeID == id {
		t.Fatalf("tree chat %q", treeID)
	}

	out, _, err = runAskCLI(t, "", "chat", "list", "--task")
	if err != nil || !strings.Contains(out, id) || !strings.Contains(out, treeID) || !strings.Contains(out, "2 回") {
		t.Fatalf("list: %v\n%s", err, out)
	}
	if out, _, _ := runAskCLI(t, "", "chat", "list", "--project"); strings.Contains(out, id) {
		t.Errorf("--project lists a task chat:\n%s", out)
	}
	out, _, err = runAskCLI(t, "", "chat", "show", id)
	if err != nil || !strings.Contains(out, "一つ目") || !strings.Contains(out, "二つ目") || !strings.Contains(out, first) {
		t.Fatalf("show: %v\n%s", err, out)
	}
	out, _, err = runAskCLI(t, "", "--json", "chat", "show", id, "--turn", "2")
	var ch struct {
		ID       string `json:"id"`
		TurnList []struct {
			Seq      int    `json:"seq"`
			Question string `json:"question"`
		} `json:"turn_list"`
	}
	if err != nil || json.Unmarshal([]byte(out), &ch) != nil || ch.ID != id || len(ch.TurnList) != 1 || ch.TurnList[0].Question != "二つ目" {
		t.Fatalf("show --json --turn 2: %v\n%s", err, out)
	}
	if _, _, err := runAskCLI(t, "", "chat", "show", id, "--turn", "9"); err == nil {
		t.Error("a turn that is not there")
	}
	if _, _, err := runAskCLI(t, "", "chat", "delete", id); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runAskCLI(t, "", "chat", "show", id); err == nil {
		t.Error("shown after delete")
	}
	if _, _, err := runAskCLI(t, "", "chat", "delete", id); err == nil {
		t.Error("deleted twice")
	}
	// going on with the deleted one: refused before asking
	if _, _, err := runAskCLI(t, "", "task", "ask", "t1", "--chat", id, "q"); err == nil {
		t.Error("a deleted conversation")
	}
}

// A failed question keeps nothing.
func TestChatFailedTurnNotKept(t *testing.T) {
	askEnv(t, "exit 3")
	if _, _, err := runAskCLI(t, "", "task", "ask", "t1", "q"); err == nil {
		t.Fatal("the agent failed")
	}
	if out, _, _ := runAskCLI(t, "", "chat", "list"); !strings.Contains(out, "会話はありません") {
		t.Fatalf("kept:\n%s", out)
	}
}

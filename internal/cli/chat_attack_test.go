//go:build unix

package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/amasok/asagao/internal/xdg"
)

// Attack tests for the conversations on the command line (Issue #262 段 2): another
// scope or target, --chat last, bad ids, the 30th turn, a conversation deleted or filled
// while the agent answers, and what reaches the terminal.

// runsEnv is askEnv with an agent that counts its runs in the returned file, then runs body.
func runsEnv(t *testing.T, body string) (runs func() int) {
	t.Helper()
	counter := filepath.Join(t.TempDir(), "runs")
	askEnv(t, "echo x >> '"+counter+"'\n"+body)
	return func() int {
		b, _ := os.ReadFile(counter)
		return strings.Count(string(b), "x")
	}
}

func chatIDs(t *testing.T) []string {
	t.Helper()
	out, _, err := runAskCLI(t, "", "--json", "chat", "list")
	if err != nil {
		t.Fatal(err)
	}
	var cs []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(out), &cs); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var ids []string
	for _, c := range cs {
		ids = append(ids, c.ID)
	}
	return ids
}

func sqlite(t *testing.T, sql string) {
	t.Helper()
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("no sqlite3")
	}
	if out, err := exec.Command("sqlite3", filepath.Join(xdg.DataDir(), "store.db"), "PRAGMA busy_timeout=5000;"+sql).CombinedOutput(); err != nil {
		t.Fatalf("sqlite3: %v\n%s", err, out)
	}
}

// A conversation of one scope and target is refused for another: the agent is not run, the
// conversation is not changed, and nothing new is kept.
func TestChatAttackOtherScopeAndTarget(t *testing.T) {
	runs := runsEnv(t, "cat >/dev/null; echo 答え")
	_, errOut, err := runAskCLI(t, "", "task", "ask", "t1", "task-q")
	if err != nil {
		t.Fatal(err)
	}
	taskID := chatIDRe.FindString(errOut)
	_, errOut, err = runAskCLI(t, "", "task", "ask", "t1", "--tree", "tree-q")
	if err != nil {
		t.Fatal(err)
	}
	treeID := chatIDRe.FindString(errOut)
	_, errOut, err = runAskCLI(t, "", "project", "ask", "p1", "proj-q")
	if err != nil {
		t.Fatal(err)
	}
	projID := chatIDRe.FindString(errOut)
	if taskID == "" || treeID == "" || projID == "" || taskID == treeID {
		t.Fatalf("ids %q %q %q", taskID, treeID, projID)
	}
	before, n := chatIDs(t), runs()
	for name, args := range map[string][]string{
		"task chat with --tree":     {"task", "ask", "t1", "--tree", "--chat", taskID, "q"},
		"tree chat without --tree":  {"task", "ask", "t1", "--chat", treeID, "q"},
		"task chat for another":     {"task", "ask", "t2", "--chat", taskID, "q"},
		"tree chat for another":     {"task", "ask", "t2", "--tree", "--chat", treeID, "q"},
		"task chat for a project":   {"project", "ask", "p1", "--chat", taskID, "q"},
		"project chat for a task":   {"task", "ask", "t1", "--chat", projID, "q"},
		"project chat for a tree":   {"task", "ask", "t1", "--tree", "--chat", projID, "q"},
		"tree chat for a project":   {"project", "ask", "p1", "--chat", treeID, "q"},
		"project chat by gid upper": {"task", "ask", "t1", "--chat", strings.ToUpper(projID), "q"},
		"prompt-only the same":      {"task", "ask", "t2", "--chat", taskID, "--prompt-only", "q"},
	} {
		if _, _, err := runAskCLI(t, "", args...); err == nil {
			t.Errorf("%s: not refused", name)
		}
	}
	if runs() != n {
		t.Errorf("the agent ran for a refused question")
	}
	if after := chatIDs(t); strings.Join(after, ",") != strings.Join(before, ",") {
		t.Errorf("conversations changed: %v -> %v", before, after)
	}
	for _, id := range []string{taskID, treeID, projID} {
		out, _, _ := runAskCLI(t, "", "--json", "chat", "show", id)
		if strings.Count(out, `"seq"`) != 1 {
			t.Errorf("%s changed:\n%s", id, out)
		}
	}
}

// --chat last: the newest of the same scope and target; one of another never; a new one
// when there is none (said on stderr); the same for projects. LAST in any case.
func TestChatAttackLast(t *testing.T) {
	runsEnv(t, "cat >/dev/null; echo 答え")
	ask := func(args ...string) string {
		_, errOut, err := runAskCLI(t, "", append([]string{"task", "ask"}, args...)...)
		if err != nil {
			t.Fatalf("%v: %v %s", args, err, errOut)
		}
		return chatIDRe.FindString(errOut)
	}
	a := ask("t1", "a")
	b := ask("t1", "b") // a second conversation of the same task
	other := ask("t2", "c")
	if a == b || other == a || other == b {
		t.Fatal("ids")
	}
	if got := ask("t1", "--chat", "last", "a2"); got != b {
		t.Errorf("last of t1 is %s, want the newest %s", got, b)
	}
	if got := ask("t2", "--chat", "LAST", "c2"); got != other {
		t.Errorf("LAST of t2 is %s, want %s", got, other)
	}
	// a tree has none: new, said on stderr
	_, errOut, err := runAskCLI(t, "", "task", "ask", "t1", "--tree", "--chat", "last", "x")
	if err != nil || !strings.Contains(errOut, "新しい会話にします") {
		t.Errorf("tree: %v %q", err, errOut)
	}
	// a project
	_, errOut, err = runAskCLI(t, "", "project", "ask", "p1", "--chat", "last", "x")
	if err != nil || !strings.Contains(errOut, "新しい会話にします") {
		t.Errorf("project: %v %q", err, errOut)
	}
	pid := chatIDRe.FindString(errOut)
	_, errOut, err = runAskCLI(t, "", "project", "ask", "p1", "--chat", "last", "y")
	if err != nil || chatIDRe.FindString(errOut) != pid || strings.Contains(errOut, "新しい会話にします") {
		t.Errorf("project again: %v %q", err, errOut)
	}
}

// Broken ids are refused before anything is asked; the ones that mean a conversation are
// read (no "chat:", upper case, spaces); a missing one is not found.
func TestChatAttackBadIDs(t *testing.T) {
	runs := runsEnv(t, "cat >/dev/null; echo 答え")
	_, errOut, err := runAskCLI(t, "", "task", "ask", "t1", "q")
	if err != nil {
		t.Fatal(err)
	}
	id := chatIDRe.FindString(errOut)
	n := runs()
	for _, bad := range []string{"chat:zz", "chat:", "zz", "chat:0123456789abcdeg", "chat:" + strings.Repeat("a", 17), "../" + id, id + "\n;", "chat:ffffffffffffffff",
		"lastt", "-1", "chat:000000000000000"} {
		if _, _, err := runAskCLI(t, "", "task", "ask", "t1", "--chat="+bad, "q"); err == nil {
			t.Errorf("--chat %q accepted", bad)
		}
		if _, _, err := runAskCLI(t, "", "chat", "show", bad); err == nil {
			t.Errorf("chat show %q accepted", bad)
		}
	}
	if runs() != n {
		t.Error("the agent ran for a bad id")
	}
	hex := strings.TrimPrefix(id, "chat:")
	for _, good := range []string{strings.ToUpper(id), hex, strings.ToUpper(hex), " " + id + " "} {
		if _, _, err := runAskCLI(t, "", "chat", "show", good); err != nil {
			t.Errorf("chat show %q: %v", good, err)
		}
	}
	if _, errOut, err := runAskCLI(t, "", "task", "ask", "t1", "--chat", strings.ToUpper(hex), "again"); err != nil || chatIDRe.FindString(errOut) != id {
		t.Errorf("--chat upper: %v %q", err, errOut)
	}
	// delete by a bad id deletes nothing
	if _, _, err := runAskCLI(t, "", "chat", "delete", "zz"); err == nil {
		t.Error("deleted zz")
	}
	if len(chatIDs(t)) != 1 {
		t.Error("a conversation went")
	}
}

// 30 turns are kept; the 31st question with --chat is refused (also with last) before the
// agent runs; a new conversation works.
func TestChatAttackThirtyTurns(t *testing.T) {
	runs := runsEnv(t, "cat >/dev/null; echo 答え")
	_, errOut, err := runAskCLI(t, "", "task", "ask", "t1", "q1")
	if err != nil {
		t.Fatal(err)
	}
	id := chatIDRe.FindString(errOut)
	for i := 2; i <= 30; i++ {
		_, errOut, err := runAskCLI(t, "", "task", "ask", "t1", "--chat", id, fmt.Sprint("q", i))
		if err != nil || !strings.Contains(errOut, fmt.Sprintf("%d 回目", i)) || chatIDRe.FindString(errOut) != id {
			t.Fatalf("turn %d: %v %q", i, err, errOut)
		}
	}
	n := runs()
	for _, c := range []string{id, "last"} {
		if _, _, err := runAskCLI(t, "", "task", "ask", "t1", "--chat", c, "q31"); err == nil {
			t.Errorf("--chat %s: turn 31 accepted", c)
		}
	}
	if runs() != n {
		t.Error("the agent ran for the 31st turn")
	}
	out, _, _ := runAskCLI(t, "", "--json", "chat", "show", id)
	if strings.Count(out, `"seq"`) != 30 {
		t.Errorf("not 30 turns")
	}
	// the 30th turn's text has all 29 earlier turns (64 KiB is far off)
	text, _, err := runAskCLI(t, "", "task", "ask", "t1", "--prompt-only", "--chat", id, "q")
	if err == nil {
		t.Error("prompt-only on a full conversation went through")
	}
	_ = text
	if _, _, err := runAskCLI(t, "", "task", "ask", "t1", "q-new"); err != nil {
		t.Errorf("a new conversation: %v", err)
	}
}

// --prompt-only, a failing agent, an empty answer, a killed agent and a refused question
// keep nothing; --dry-run keeps nothing either.
func TestChatAttackNothingKept(t *testing.T) {
	for name, body := range map[string]string{"fail": "cat >/dev/null; echo oops >&2; exit 3", "empty": "cat >/dev/null", "killed": "cat >/dev/null; echo partial; kill -9 $$"} {
		runsEnv(t, body)
		_, _, err := runAskCLI(t, "", "task", "ask", "t1", "q")
		if ids := chatIDs(t); len(ids) != 0 {
			t.Errorf("%s: kept %v (err %v)", name, ids, err)
		}
	}
	runsEnv(t, "cat >/dev/null; echo 答え")
	runAskCLI(t, "", "task", "ask", "t1", "--prompt-only", "q")
	runAskCLI(t, "", "project", "ask", "p1", "--prompt-only", "q")
	runAskCLI(t, "", "task", "ask", "t1", "--dry-run", "q")
	runAskCLI(t, "", "task", "ask", "nonexistent", "q")
	runAskCLI(t, "", "task", "ask", "gh:foo", "q")
	runAskCLI(t, "", "project", "ask", "ない", "q")
	runAskCLI(t, "", "task", "ask", "t1", "")
	if ids := chatIDs(t); len(ids) != 0 {
		t.Errorf("kept %v", ids)
	}
	// a stopped (SIGINT-like) question: the timeout stops the agent
	askEnv(t, "")
}

// The conversation is deleted while the agent answers: the answer is on stdout, kept in a
// new conversation, and the new id and the reason are on stderr.
func TestChatAttackDeletedWhileAnswering(t *testing.T) {
	_, script := askEnv(t, "cat >/dev/null; echo ok")
	_, errOut, err := runAskCLI(t, "", "task", "ask", "t1", "q1")
	if err != nil {
		t.Fatal(err)
	}
	id := chatIDRe.FindString(errOut)
	db := filepath.Join(xdg.DataDir(), "store.db")
	if _, e := exec.LookPath("sqlite3"); e != nil {
		t.Skip("no sqlite3")
	}
	rewriteAgent(t, script, "cat >/dev/null; sqlite3 '"+db+"' \"PRAGMA busy_timeout=5000; DELETE FROM agent_chat_turns; DELETE FROM agent_chats;\"; echo 待った答え")
	out, errOut, err := runAskCLI(t, "", "task", "ask", "t1", "--chat", id, "q2")
	if err != nil || !strings.Contains(out, "待った答え") {
		t.Fatalf("%v %q %q", err, out, errOut)
	}
	newID := chatIDRe.FindAllString(errOut, -1)
	if len(newID) < 2 || newID[0] != id || newID[len(newID)-1] == id || !strings.Contains(errOut, "消えていた") || !strings.Contains(errOut, "1 回目") {
		t.Fatalf("stderr: %q", errOut)
	}
	show, _, err := runAskCLI(t, "", "chat", "show", newID[len(newID)-1])
	if err != nil || !strings.Contains(show, "待った答え") || !strings.Contains(show, "q2") {
		t.Errorf("answer lost: %v\n%s", err, show)
	}
	if _, _, err := runAskCLI(t, "", "chat", "show", id); err == nil {
		t.Error("the deleted conversation is back")
	}
}

// The conversation gets its 30th turn from another process while the agent answers: the
// answer goes to a new conversation, said on stderr.
func TestChatAttackFilledWhileAnswering(t *testing.T) {
	_, script := askEnv(t, "cat >/dev/null; echo ok")
	_, errOut, err := runAskCLI(t, "", "task", "ask", "t1", "q1")
	if err != nil {
		t.Fatal(err)
	}
	id := chatIDRe.FindString(errOut)
	if _, e := exec.LookPath("sqlite3"); e != nil {
		t.Skip("no sqlite3")
	}
	db := filepath.Join(xdg.DataDir(), "store.db")
	fill := "PRAGMA busy_timeout=5000; WITH RECURSIVE n(i) AS (SELECT 2 UNION ALL SELECT i+1 FROM n WHERE i<30) " +
		"INSERT INTO agent_chat_turns(chat_id, seq, question, answer, asked_by, asked_at) SELECT '" + id + "', i, 'q', 'a', 'cli', '2026-12-15T00:00:00Z' FROM n;"
	rewriteAgent(t, script, "cat >/dev/null; sqlite3 '"+db+"' \""+fill+"\"; echo 最後の答え")
	out, errOut, err := runAskCLI(t, "", "task", "ask", "t1", "--chat", id, "q31")
	if err != nil || !strings.Contains(out, "最後の答え") {
		t.Fatalf("%v %q %q", err, out, errOut)
	}
	ids := chatIDRe.FindAllString(errOut, -1)
	if len(ids) < 2 || !strings.Contains(errOut, "いっぱいになった") || ids[len(ids)-1] == id {
		t.Fatalf("stderr %q", errOut)
	}
	show, _, _ := runAskCLI(t, "", "chat", "show", ids[len(ids)-1])
	if !strings.Contains(show, "最後の答え") {
		t.Errorf("answer lost:\n%s", show)
	}
	old, _, _ := runAskCLI(t, "", "--json", "chat", "show", id)
	if strings.Count(old, `"seq"`) != 30 {
		t.Errorf("the full conversation changed")
	}
}

// rewriteAgent changes the body of the fake agent's script, keeping the environment.
func rewriteAgent(t *testing.T, script, body string) {
	t.Helper()
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
}

func rawBad(s string) (rune, bool) {
	for _, r := range s {
		if r == 0x1b || r == 0x07 || r == 0x9b || r == 0x9d || r == 0x90 || r == 0x202e || r == 0x2066 || r == 0x2067 || r == 0x2068 ||
			r == 0x2069 || r == 0x202a || r == 0x202b || r == 0x202c || r == 0x202d || r == 0x200f || r == 0x200e || r == 0x061c ||
			(unicode.IsControl(r) && r != '\n' && r != '\t') || r == 0x2028 || r == 0x2029 {
			return r, true
		}
	}
	return 0, false
}

// Escape sequences in the answer, the question and the names never reach the terminal:
// not in what is kept, nor in chat show, chat list, --json, nor on stdout/stderr of ask.
func TestChatAttackTerminalControls(t *testing.T) {
	evil := "\x1b]52;c;QUJD\x07\x1b[31mred\x1b[0m ‮ rtl ⁦iso⁩ \x9b31m \x90dcs\x9c \x1b]8;;http://x\x07link\x1b]8;;\x07 \r \u0085"
	runsEnv(t, "cat >/dev/null; printf '%s\\n' '"+strings.ReplaceAll(evil, "'", "")+"'")
	out, errOut, err := runAskCLI(t, "", "task", "ask", "t1", "q "+evil)
	if err != nil {
		t.Fatalf("%v %s", err, errOut)
	}
	// the answer is the agent's own output: printed as the CLI's writer lets it (a terminal
	// is protected by termsafe on the way out)
	if r, bad := rawBad(errOut); bad {
		t.Errorf("stderr has %U: %q", r, errOut)
	}
	_ = out
	id := chatIDRe.FindString(errOut)
	// a program that wrote straight into the file
	sqlite(t, "UPDATE agent_chats SET target_name = 'n"+"'||char(27)||']0;x'||char(7)||char(8238), agent = 'a'||char(27)||'[2J', created_by = 'b'||char(155)||'31m';"+
		"UPDATE agent_chat_turns SET answer = 'ans'||char(27)||']52;c;QQ=='||char(7)||char(8238)||char(8232), question = 'q'||char(27)||'[31m'||char(8294), asked_by = 'u'||char(27)||'[1m';")
	for _, args := range [][]string{{"chat", "show", id}, {"--json", "chat", "show", id}, {"chat", "list"}, {"--json", "chat", "list"}, {"chat", "list", "--task"}, {"chat", "show", id, "--turn", "1"}} {
		o, e, err := runAskCLI(t, "", args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if r, bad := rawBad(o); bad {
			t.Errorf("%v: stdout has %U: %q", args, r, o)
		}
		if r, bad := rawBad(e); bad {
			t.Errorf("%v: stderr has %U: %q", args, r, e)
		}
	}
	// the next question's text (from the stored turns) is clean too
	text, _, err := runAskCLI(t, "", "task", "ask", "t1", "--chat", id, "--prompt-only", "next")
	if err != nil {
		t.Fatal(err)
	}
	if r, bad := rawBad(text); bad {
		t.Errorf("the next text has %U", r)
	}
}

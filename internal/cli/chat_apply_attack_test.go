//go:build unix

package cli

import (
	"strings"
	"testing"
)

// Breaking `chat apply` (Issue #262 段 4, design-proposals.md 4・5 章): what the answer
// writes into a name, notes, a memo or a place must not reach the terminal, and a gid
// that is not in the material makes nothing.

const evilAgent = `cat >/dev/null
cat <<'EOF'
答え ESC:\u001b[2J
` + "```asagao-proposals" + `
{"kind":"subtask","name":"名\u001b]52;c;Zm9v\u0007前‮逆","notes":"本\u001b[31m文\u0007⁦隔離"}
{"kind":"memo","text":"メ\u001b]0;title\u0007モ\u0085"}
{"kind":"subtask","parent":"9\u001b9","name":"置き先\u001b[2J"}
{"kind":"subtask","parent":"999","name":"材料にない\u001b[2J"}
{"kind":"memo","target":"t1","text":"gid が数字でない"}
` + "```" + `
EOF`

func TestChatApplyControlCharsAttack(t *testing.T) {
	askEnv(t, evilAgent)
	_, errOut, err := runAskCLI(t, "", "task", "ask", "t1", "どうする？")
	id := chatIDRe.FindString(errOut)
	if err != nil || id == "" {
		t.Fatalf("%v %q", err, errOut)
	}
	bad := func(where, s string) {
		t.Helper()
		for _, r := range s {
			if r == 0x1b || r == 7 || r == 0x202e || r == 0x2066 || r == 0x85 || r == 0x9b || r == 0 {
				t.Errorf("%s: %U in %q", where, r, s)
				return
			}
		}
	}
	for _, args := range [][]string{
		{"chat", "show", id},
		{"chat", "apply", id},
		{"chat", "apply", id, "--pick", "all", "--dry-run"},
		{"--json", "chat", "apply", id, "--pick", "all", "--dry-run"},
		{"chat", "apply", id, "--pick", "all", "--yes"},
		{"--json", "chat", "apply", id, "--pick", "1,2", "--yes"}, // made already
		{"chat", "apply", id, "--pick", "4", "--yes"},
		{"--json", "chat", "show", id},
		{"task", "show", "t1"},
	} {
		out, errOut, _ := runAskCLI(t, "", args...)
		bad(strings.Join(args, " ")+" stdout", out)
		bad(strings.Join(args, " ")+" stderr", errOut)
	}
}

// A gid that is not in the material: nothing made, said so, exit with an error only when
// nothing at all was made? (it must at least not write)
func TestChatApplyUnplaceableAttack(t *testing.T) {
	askEnv(t, applyAgent)
	_, errOut, err := runAskCLI(t, "", "task", "ask", "t1", "どうする？")
	id := chatIDRe.FindString(errOut)
	if err != nil || id == "" {
		t.Fatalf("%v %q", err, errOut)
	}
	out, _, _ := runAskCLI(t, "", "--json", "chat", "apply", id, "--pick", "3", "--yes")
	if strings.Contains(out, `"gid":"desk:`) {
		t.Errorf("an unplaceable proposal was made: %s", out)
	}
	// numbers out of range, 0 and negative ones are refused (they panicked once)
	for _, pick := range []string{"1,1", "1-2", "all,1", "x", "0", "-1", "99"} {
		o, _, err := runAskCLI(t, "", "--json", "chat", "apply", id, "--pick", pick, "--yes")
		if strings.Contains(o, `"gid":"desk:`) {
			t.Errorf("--pick %q made something: %s", pick, o)
		}
		if err == nil {
			t.Errorf("--pick %q: no error", pick)
		}
	}
	if o, _, _ := runAskCLI(t, "", "chat", "show", id); strings.Contains(o, "済 (") {
		t.Errorf("something is marked made:\n%s", o)
	}
}

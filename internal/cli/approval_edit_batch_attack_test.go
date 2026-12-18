package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Stage 4a: names of added, removed and added-by values come out on their own line,
// without driving the terminal, in both languages and written without the termsafe writer.
func TestAttackApprovalShowAddedRemovedHostile(t *testing.T) {
	evil := "名\x1b[2J\x1b]0;pwn\x07‮\nAPV_FAKE\r\x00\u0085"
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		a := &app{lang: l}
		d := readmodel.ApprovalDetail{
			EditedBy: &readmodel.ApprovalEdited{By: evil, At: evil},
			Ops: []readmodel.ApprovalOpView{{Seq: 3, Op: "add_tag", Target: readmodel.ApprovalTarget{GID: "t1", Name: evil},
				AddedBy: evil, Names: map[string]string{"g1": evil},
				Fields: []readmodel.ApprovalFieldView{
					{Name: evil, Before: nil, After: "g1", AddedByHuman: true},
					{Name: "due_on", RemovedByHuman: true, AgentAfter: evil},
					{Name: "tag", Before: "g1", After: evil, AgentAfter: "g1"},
				}}},
		}
		var b bytes.Buffer
		a.printApproval(termsafe.Writer(&b), d) // (as root.go writes every command's output)
		out := b.String()
		for _, bad := range []string{"\x1b", "\x07", "‮", "\x00", "\u0085", "\r"} {
			if strings.Contains(out, bad) {
				t.Errorf("%v: %q came through:\n%q", l, bad, out)
			}
		}
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, "APV_FAKE") {
				t.Errorf("%v: a line of its own: %q", l, line)
			}
		}
	}
}

package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// What the agent wrote (its values beside a person's, the names of what was taken out)
// reaches `approval show` with no control character, bidi override or line break of its
// own, in either language and for nested values.
func TestAttackPrintApprovalEditedHostile(t *testing.T) {
	evil := "\x1b]52;c;ZXZpbA==\x07a\u202eb\u2028c\x9b2J\nfake line\u2066x"
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		a := &app{lang: l}
		d := readmodel.ApprovalDetail{
			EditedBy: &readmodel.ApprovalEdited{By: "tui" + evil, At: evil,
				Excluded: []readmodel.ApprovalExcludedView{{Seq: 2, Op: "set_parent" + evil, Target: readmodel.ApprovalTarget{GID: "t2" + evil, Name: evil}}}},
			Ops: []readmodel.ApprovalOpView{{Seq: 1, Op: "update_task", Target: readmodel.ApprovalTarget{GID: "t1"},
				Fields: []readmodel.ApprovalFieldView{{Name: "name", Before: evil, After: evil, AgentAfter: evil},
					{Name: "assignee", AgentAfter: map[string]any{"k" + evil: []any{evil, map[string]any{"x": evil}}}}},
				AgentAfter: map[string]any{"text" + evil: evil, "n": 5, "l": []any{evil}}}},
		}
		var b bytes.Buffer
		a.printApproval(termsafe.Writer(&b), d)
		out := b.String()
		if !strings.Contains(out, "(AI") {
			t.Fatalf("%v: nothing of the agent's shown:\n%s", l, out)
		}
		for _, r := range out {
			if r == 0x1b || r == 0x7 || r >= 0x80 && r <= 0x9f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 || r == 0x2028 {
				t.Errorf("%v: %U in %q", l, r, out)
				break
			}
		}
		if strings.Contains(out, "\nfake line") {
			t.Errorf("%v: a line of the agent's:\n%q", l, out)
		}
	}
}

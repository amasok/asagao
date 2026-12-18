package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Issue #296 (design-tui.md 7.6): `approval show` gives a local-only task's own assignee
// and prerequisites on the create that sends it.
func TestPrintApprovalLocal(t *testing.T) {
	a := &app{lang: i18n.Ja}
	d := readmodel.ApprovalDetail{Ops: []readmodel.ApprovalOpView{{Seq: 1, Op: "create_task", Target: readmodel.ApprovalTarget{GID: "local:a"},
		Local: &readmodel.ApprovalLocalView{Assignee: "agent", DependenciesSent: []readmodel.ApprovalLocalDep{{Seq: 2, Name: "テストを足す"}},
			DependenciesKept: 3}}}}
	var b bytes.Buffer
	a.printApproval(termsafe.Writer(&b), d)
	out := b.String()
	for _, want := range []string{"担当: @AI (Asana には送りません)", "前提: → [2] テストを足す", "前提 (上げずに残す): 3"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
}

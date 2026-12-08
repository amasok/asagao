package cli

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// In English, a count of 1 takes the singular (Issue #201): the tag on one task, and a
// --limit of 1 when grouping.
func TestEnglishSingularForOne(t *testing.T) {
	langCLIEnv(t)
	withLang(t, i18n.En)

	_, _, err := runCLISplit(t, "tag", "rm", "urgent")
	if err == nil {
		t.Fatal("tag rm without --yes should fail")
	}
	if msg := cliMessage(err); !strings.Contains(msg, "comes off 1 task in") {
		t.Errorf("tag rm = %q, want the singular", msg)
	}

	_, errOut := mustRun(t, "task", "list", "--project", "Home", "--group-by", "section", "--limit", "1")
	if !strings.Contains(errOut, "only the 1 task of --limit is grouped") {
		t.Errorf("task list --limit 1 stderr = %q, want the singular", errOut)
	}
}

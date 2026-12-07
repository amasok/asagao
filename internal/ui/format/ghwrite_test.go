package format

import (
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// A change of a GitHub field says the field and the value as shown; a cleared one says so;
// GitHub's text goes through termsafe.
func TestDescribeGitHubSetField(t *testing.T) {
	op := outbox.Op{Kind: outbox.KindGitHubSetField, TaskName: "Projects を読む", Payload: map[string]any{
		"project": "gh:PVT_1", "field": "F_1", "field_name": "Status", "type": "single_select", "value": "O_1", "display": "Done\x1b[31m"}}
	if got := DescribeOp(i18n.Ja, op); got != "Projects を読む: GitHub の Status を「Done[31m」に" {
		t.Errorf("got %q", got)
	}
	op.Payload["value"] = nil
	if got := DescribeChange(i18n.Ja, op); got != "GitHub の Status を空に" {
		t.Errorf("got %q", got)
	}
}

// A conflict of a GitHub field says both values by name (GitHub's from the conflict's
// display, its value when there is none; a clear as empty).
func TestConflictLinesGitHub(t *testing.T) {
	op := outbox.Op{Kind: outbox.KindGitHubSetField, Payload: map[string]any{
		"project": "gh:PVT_1", "field": "F_1", "field_name": "Status", "type": "single_select", "value": "O_1", "display": "Done"},
		Conflict: map[string]any{"value": "O_2", "display": "In Progress\x1b[31m"}}
	if got := ConflictLines(i18n.Ja, op); len(got) != 1 || got[0] != "Status: こちら=Done / GitHub=In Progress[31m" {
		t.Errorf("got %q", got)
	}
	op.Conflict = map[string]any{"value": "O_2"}
	op.Payload["value"] = nil
	if got := ConflictLines(i18n.Ja, op); got[0] != "Status: こちら=（空） / GitHub=O_2" {
		t.Errorf("got %q", got)
	}
	op.Conflict = map[string]any{"value": nil}
	if got := ConflictLines(i18n.Ja, op); got[0] != "Status: こちら=（空） / GitHub=（空）" {
		t.Errorf("got %q", got)
	}
}

// A change dropped for GitHub's reasons says why.
func TestDiscardLineGitHub(t *testing.T) {
	d := readmodel.Discard{Kind: outbox.KindGitHubSetField, TaskName: "item", Summary: "GitHub の Status を「Done」に",
		Reason: readmodel.DiscardReasonGitHubLoggedOut, Place: "github"}
	if got := DiscardLine(i18n.Ja, d); got != "「item」: GitHub の Status を「Done」に（GitHub からログアウトしました）" {
		t.Errorf("got %q", got)
	}
	d.Reason = "github_item_gone"
	if got := DiscardLine(i18n.Ja, d); got != "「item」: GitHub の Status を「Done」に（Item が Project から外されていました）" {
		t.Errorf("got %q", got)
	}
}

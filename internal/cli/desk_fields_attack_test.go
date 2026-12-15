package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
)

// Issue #151 stage 3a through the CLI: a task not placed says why, the limits, an Asana
// task still queues, a left field is cleared by name and by gid, and the names are clean.
func TestDeskFieldsCLIAttack(t *testing.T) {
	path := deskCLIEnv(t)
	ctx := context.Background()
	st, _ := openStore(t, ctx, path)
	settings := []model.CustomFieldSetting{
		{CustomField: model.CustomField{GID: "cf1", Name: "メモ\x1b[2J", ResourceSubtype: "text"}},
		{CustomField: model.CustomField{GID: "cf2", Name: "見積", ResourceSubtype: "number"}},
	}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", settings); err != nil {
		t.Fatal(err)
	}
	st.Close()

	out, _ := mustRun(t, "--json", "task", "create", "棚を測る", "--local-only", "--project", "新居")
	g := decode[writeResult](t, out).TaskGID
	// Limit: exactly 1024 goes, 1025 does not.
	mustRun(t, "task", "field", g, "cf1", strings.Repeat("あ", 1024))
	if _, _, err := runCLISplit(t, "task", "field", g, "cf1", strings.Repeat("あ", 1025)); err == nil {
		t.Error("1025 characters taken")
	}
	// The name shown has no control characters.
	text, errText := mustRun(t, "task", "field", g, "見積", "3")
	shown, _ := mustRun(t, "task", "show", g)
	for _, s := range []string{text, errText, shown} {
		if strings.Contains(s, "\x1b") {
			t.Errorf("ESC in output: %q", s)
		}
	}
	// Not placed: refused in words, and it says nothing was sent.
	out, _ = mustRun(t, "--json", "project", "create", "--local-only", "ブログ")
	_ = out
	blogTask, _ := mustRun(t, "--json", "task", "create", "下書き", "--local-only")
	b := decode[writeResult](t, blogTask).TaskGID
	_, _, err := runCLISplit(t, "task", "field", b, "見積", "3")
	if err == nil {
		t.Fatal("an unplaced task took a field")
	}
	if msg := cliMessage(err); !strings.Contains(msg, "ローカル") {
		t.Errorf("refusal not in words: %q", msg)
	}
	_, _, err = runCLISplit(t, "task", "field", b, "見積", "--clear")
	if err == nil {
		t.Error("an unplaced task cleared a field")
	}
	// The field leaves: cleared by gid.
	st, _ = openStore(t, ctx, path)
	if err := st.ReplaceProjectCustomFields(ctx, "p1", settings[:1]); err != nil {
		t.Fatal(err)
	}
	st.Close()
	mustRun(t, "task", "field", g, "cf2", "--clear")
	shown, _ = mustRun(t, "task", "show", g)
	if strings.Contains(shown, "使えなくなったフィールド") {
		t.Errorf("not cleared by gid: %s", shown)
	}
	// An Asana task keeps queueing.
	mustRun(t, "task", "field", "t1", "cf1", "4")
	st, _ = openStore(t, ctx, path)
	ops, _ := st.ListOps(ctx)
	st.Close()
	if len(ops) == 0 {
		t.Error("the Asana task's field was not queued")
	}
}

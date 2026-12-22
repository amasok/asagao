//go:build unix

package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #324 in the CLI: another writer's comment of a local-only task is neither changed
// nor deleted (dry run too), in the CLI's words; the activity rows name the comment.
func TestDeskCLICommentRights(t *testing.T) {
	path := deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "手順", "--local-only")
	task := decode[writeResult](t, out).TaskGID
	out, _ = mustRun(t, "--json", "comment", "add", task, "BODY-CLI")
	mine := decode[writeResult](t, out).CommentID
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	user, err := wire.UseCases(st).WithDesk(desk.ByTUI, t.TempDir()).Desk(time.Now).AddComment(context.Background(), task, "BODY-USER")
	st.Close()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	for _, c := range []struct {
		args []string
		ja   string
		en   string
	}{
		{[]string{"comment", "edit", user, "承認しました"},
			"ほかの書き手 (TUI の利用者) のコメントは直せません。新しいコメントとして書いてください（TUI で書いた本人は、TUI で直せます）",
			"Cannot edit what another writer (the TUI user) said: write it as a new comment (if you wrote it in the TUI, edit it there)"},
		{[]string{"comment", "delete", user, "--yes"},
			"ほかの書き手 (TUI の利用者) のコメントは消せません（消せるのは書いた本人と TUI だけです）",
			"Cannot delete what another writer (the TUI user) said (only its writer and the TUI can)"},
	} {
		for _, args := range [][]string{c.args, append(append([]string{}, c.args...), "--dry-run")} {
			out, _, err := runCLISplit(t, args...)
			if err == nil {
				t.Fatalf("%v accepted", args)
			}
			i18n.SetDefault(i18n.Ja)
			if msg := cliMessage(err); !strings.Contains(msg, c.ja) || strings.Contains(msg, "あなた") {
				t.Errorf("%v: %q", args, msg)
			}
			i18n.SetDefault(i18n.En)
			if msg := cliMessage(err); !strings.Contains(msg, c.en) {
				t.Errorf("%v in English: %q", args, msg)
			}
			if strings.Contains(out, "confirm") {
				t.Errorf("%v: a token: %s", args, out)
			}
		}
	}
	mustRun(t, "comment", "edit", mine, "BODY-CLI-2")

	out, _ = mustRun(t, "--json", "local", "activity")
	p := decode[usecase.LocalActivityPage](t, out)
	if len(p.Items) < 4 || p.Items[0].Op != "edit_comment" || p.Items[0].CommentGID != mine || p.Items[1].CommentGID != user {
		t.Errorf("local activity %+v", p.Items)
	}
	watched, errOut, err := runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--source", "local", "--after", "0")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	for _, s := range []string{out, watched} {
		if strings.Contains(s, "BODY-") {
			t.Errorf("a text is out:\n%s", s)
		}
	}
	lines := strings.Split(strings.TrimSpace(watched), "\n")
	for i, l := range lines {
		var v map[string]any
		if err := json.Unmarshal([]byte(l), &v); err != nil {
			t.Fatal(err)
		}
		g, ok := v["comment_gid"]
		if comment := strings.HasSuffix(v["op"].(string), "_comment"); comment != ok {
			t.Errorf("comment_gid %v on %s", g, l)
		}
		if i == len(lines)-1 && (g != mine || !strings.Contains(l, `"task_gid":"`+task+`","comment_gid":"`+mine+`"`)) {
			t.Errorf("the last line %s", l)
		}
	}
}

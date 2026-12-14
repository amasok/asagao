package cli

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// auth status says "not logged in" once (not again on the how-to line), in English in
// either language (Issue #171); not found and a bad duration are written in the CLI's
// language without a word said twice (#211).
func TestStatusAndErrorsInBothLanguages(t *testing.T) {
	for _, tc := range []struct {
		l        i18n.Lang
		notFound string
		duration string
	}{
		{i18n.Ja, `task "999": 手元のデータにありません（同期して取り込むか、gid を確かめてください）`,
			"時間は 90 / 90m / 1h30m / 1.5h / 1:30 のように書いてください"},
		{i18n.En, `task "999": not found in local store (sync to fetch it, or check the gid)`,
			"duration: write the time like 90 / 90m / 1h30m / 1.5h / 1:30"},
	} {
		t.Run(tc.l.String(), func(t *testing.T) {
			langCLIEnv(t)
			withLang(t, tc.l)

			out, _ := mustRun(t, "auth", "status")
			const want = "Not logged in (store: file)\nSave a Personal Access Token (made at https://app.asana.com/0/my-apps)" +
				" with `asagao auth login --pat`, or log in with OAuth by `asagao auth login`\n"
			if out != want {
				t.Errorf("auth status:\n%s\nwant:\n%s", out, want)
			}

			_, _, err := runCLISplit(t, "task", "show", "999", "--offline")
			if err == nil {
				t.Fatal("task show 999 should fail")
			}
			if got := cliMessage(err); !strings.HasPrefix(got, tc.notFound) {
				t.Errorf("task show 999: %q, want it to start with %q", got, tc.notFound)
			}

			_, _, err = runCLISplit(t, "time", "add", "t1", "abc")
			if err == nil {
				t.Fatal("time add abc should fail")
			}
			if got := cliMessage(err); got != tc.duration {
				t.Errorf("time add abc: %q, want %q", got, tc.duration)
			}
		})
	}
}

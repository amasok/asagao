package cli

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// sync status, auth status and a few errors are written in the CLI's language, without a
// word said twice, and not found says what to do next (#211).
func TestStatusAndErrorsInBothLanguages(t *testing.T) {
	for _, tc := range []struct {
		l        i18n.Lang
		sync     []string
		auth     []string
		notFound []string
		duration string
	}{
		{i18n.Ja,
			[]string{"前回の同期: まだ同期していません\n", "ワークスペース 1 / プロジェクト 1 / セクション 1 / タスク 2 (未完了 2)\n"},
			[]string{"ログインしていません (保存先: file)\n", "`asagao auth login --pat` で Personal Access Token"},
			[]string{"手元のデータにありません", "`asagao sync`", "`asagao project list`"},
			"時間は 90 / 90m / 1h30m / 1.5h / 1:30 のように書いてください"},
		{i18n.En,
			[]string{"Last sync: never\n", "workspaces 1 / projects 1 / sections 1 / tasks 2 (2 open)\n"},
			[]string{"Not logged in (store: file)\n", "Save a Personal Access Token"},
			[]string{"not found in local store", "`asagao sync`", "`asagao project list`"},
			"duration: write the time like 90 / 90m / 1h30m / 1.5h / 1:30"},
	} {
		t.Run(tc.l.String(), func(t *testing.T) {
			langCLIEnv(t)
			withLang(t, tc.l)
			check := func(args []string, got string, want []string) {
				t.Helper()
				for _, w := range want {
					if !strings.Contains(got, w) {
						t.Errorf("%v: no %q in\n%s", args, w, got)
					}
				}
				if tc.l == i18n.En {
					noJapanese(t, args, got)
				}
			}

			out, _ := mustRun(t, "sync", "status")
			check([]string{"sync", "status"}, out, tc.sync)

			out, _ = mustRun(t, "auth", "status")
			check([]string{"auth", "status"}, out, tc.auth)
			if n := strings.Count(strings.ToLower(out), strings.ToLower(strings.Fields(tc.auth[0])[0])); n != 1 {
				t.Errorf("auth status says it %d times:\n%s", n, out) // (once, not on two lines)
			}

			_, _, err := runCLISplit(t, "task", "show", "999", "--offline")
			if err == nil {
				t.Fatal("task show 999 should fail")
			}
			check([]string{"task", "show"}, cliMessage(err), tc.notFound)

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

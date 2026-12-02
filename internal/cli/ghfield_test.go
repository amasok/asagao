package cli

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/xdg"
)

// task field on a GitHub item takes GitHub's way: a project the viewer may not change is
// refused as such (not as Asana's read-only place), nothing is queued; GitHub's options are
// not added from asagao.
func TestTaskFieldGitHubRefused(t *testing.T) {
	projectsEnv(t)
	f := fakegithub.New(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"task", "field", "gh:PVTI_1", "Status", "Todo"}, "この Project を変える権利がありません"},
		{[]string{"task", "field", "gh:PVTI_1", "Status", "New", "--add-option"}, "選択肢は asagao から足せません"},
		{[]string{"task", "field", "gh:PR_kwDO1", "Status", "Todo"}, "gh:PVTI_"},
		{[]string{"task", "field", "gh:PVTI_1", "Status"}, "値を指定してください"},
	} {
		out, err := runPR(t, f, tc.args...)
		if err == nil || !strings.Contains(err.Error()+out, tc.want) {
			t.Errorf("%v: %v\n%s", tc.args, err, out)
		}
	}
	st, err := store.Open(context.Background(), filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Errorf("the outbox has %d", len(ops))
	}
}

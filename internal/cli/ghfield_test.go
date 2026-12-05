package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/readmodel"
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
	st, err := openStore(t, context.Background(), filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Errorf("the outbox has %d", len(ops))
	}
}

// A change GitHub refused fails (not sent again at every sync); outbox retry sends it to
// GitHub, not to Asana.
func TestOutboxRetryGitHubField(t *testing.T) {
	projectsEnvWith(t, true)
	f := fakegithub.New(t)
	items := f.ServeItems()
	items.Put("PVT_1", "PVTI_1")
	items.Set("PVTI_1", "F_S", map[string]any{"optionId": "O_T"})
	f.Fail("SetFields", http.StatusOK, "Something went wrong")
	out, err := runPR(t, f, "task", "field", "gh:PVTI_1", "Status", "Done")
	if err != nil || !strings.Contains(out, "受け付けませんでした") {
		t.Fatalf("refused: %v\n%s", err, out)
	}
	st, err := openStore(t, context.Background(), filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	ops, _ := st.ListOps(context.Background())
	st.Close()
	if len(ops) != 1 || ops[0].State != store.OpFailed {
		t.Fatalf("ops %+v", ops)
	}
	f.Clear("SetFields")
	out, err = runPR(t, f, "outbox", "retry", strconv.FormatInt(ops[0].ID, 10))
	if err != nil || !strings.Contains(out, "GitHub に送りました") {
		t.Errorf("retry: %v\n%s", err, out)
	}
	if v := items.Value("PVTI_1", "F_S"); v["optionId"] != "O_D" {
		t.Errorf("GitHub %v", v)
	}
}

// sync says what it sent of GitHub's changes, and why the rest wait.
func TestPrintProviderPush(t *testing.T) {
	a := &app{}
	cmd := &cobra.Command{}
	var out bytes.Buffer
	cmd.SetOut(&out)
	a.printProviderPush(cmd, readmodel.PlaceSyncResult{Place: "github"})
	a.printProviderPush(cmd, readmodel.PlaceSyncResult{Place: "github", Push: &readmodel.PushResult{Sent: 2, Conflicts: 1,
		Remaining: 3, Held: readmodel.HeldScope, Discarded: []readmodel.Discard{{ID: 1}}}})
	for _, want := range []string{"GitHub changes not sent yet: sent 2 / conflicts 1 / failed 0 / discarded 1", "asagao outbox list", "no permission to write to GitHub", "(not sent yet: 3)"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
}

// task field on a GitHub item, end to end against a fake GitHub: the option is matched
// but for case, sent at once (one mutation), said as the design says; asking GitHub's
// value again sends nothing; --json says the place; a date is set and cleared; a change
// GitHub could not be reached for stays queued and goes with the next send.
func TestTaskFieldGitHubEndToEnd(t *testing.T) {
	projectsEnvWith(t, true)
	f := fakegithub.New(t)
	items := f.ServeItems()
	items.Put("PVT_1", "PVTI_1")
	items.Set("PVTI_1", "F_S", map[string]any{"optionId": "O_T"})

	out, err := runPR(t, f, "task", "field", "gh:PVTI_1", "status", "done")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if want := "◇ asagao#142 の Status を Done にしました (GitHub に送りました)"; !strings.Contains(out, want) {
		t.Errorf("want %q in\n%s", want, out)
	}
	if got := items.Value("PVTI_1", "F_S"); got["optionId"] != "O_D" {
		t.Errorf("GitHub has %v", got)
	}
	if sets := items.Sets(); len(sets) != 1 || sets[0].Project != "PVT_1" || sets[0].Item != "PVTI_1" || sets[0].Field != "F_S" {
		t.Errorf("mutations %+v", sets)
	}

	out, err = runPR(t, f, "task", "field", "gh:PVTI_1", "Status", "Done")
	if err != nil || !strings.Contains(out, "はもう Done です") || len(items.Sets()) != 1 {
		t.Errorf("GitHub's value again: %v, %d mutations\n%s", err, len(items.Sets()), out)
	}

	out, err = runPR(t, f, "--json", "task", "field", "gh:PVTI_1", "締め切り", "2026-12-10")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var res struct {
		Place string `json:"place"`
		Sent  bool   `json:"sent"`
		GID   string `json:"task_gid"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || res.Place != "github" || !res.Sent || res.GID != "gh:PVTI_1" {
		t.Errorf("json %+v %v\n%s", res, err, out)
	}
	if got := items.Value("PVTI_1", "F_D"); got["date"] != "2026-12-10" {
		t.Errorf("GitHub's date %v", got)
	}
	out, err = runPR(t, f, "task", "field", "gh:PVTI_1", "締め切り", "--clear")
	if err != nil || !strings.Contains(out, "◇ asagao#142 の 締め切り を消しました (GitHub に送りました)") {
		t.Errorf("clear: %v\n%s", err, out)
	}
	if got := items.Value("PVTI_1", "F_D"); got != nil {
		t.Errorf("GitHub's date after clearing %v", got)
	}

	// GitHub cannot be reached: the change is queued, and the next send takes it.
	f.Fail("ItemValues", http.StatusBadGateway, "bad gateway")
	out, err = runPR(t, f, "task", "field", "gh:PVTI_1", "Status", "Todo")
	if err != nil || !strings.Contains(out, "積みました") {
		t.Errorf("offline: %v\n%s", err, out)
	}
	if got := items.Value("PVTI_1", "F_S"); got["optionId"] != "O_D" {
		t.Errorf("sent while GitHub could not be reached: %v", got)
	}
	f.Clear("ItemValues")
	out, err = runPR(t, f, "task", "field", "gh:PVTI_1", "締め切り", "+1d")
	if err != nil || !strings.Contains(out, "GitHub に送りました") {
		t.Errorf("back: %v\n%s", err, out)
	}
	if got := items.Value("PVTI_1", "F_S"); got["optionId"] != "O_T" {
		t.Errorf("the change queued was not sent: %v", got)
	}
	st, err := openStore(t, context.Background(), filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Errorf("left in the outbox: %+v", ops)
	}
}

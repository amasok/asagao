package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/xdg"
)

func outboxLen(t *testing.T) int {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ops, err := st.ListOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return len(ops)
}

// What a hostile argument can ask is refused with a message free of control characters,
// without asking GitHub, with nothing queued.
func TestAttackTaskFieldGitHubRefused(t *testing.T) {
	projectsEnvWith(t, true)
	f := fakegithub.New(t)
	f.ServeItems().Put("PVT_1", "PVTI_1")
	for _, args := range [][]string{
		{"gh:PVTI_9", "Status", "Todo"},                      // a project out of the settings
		{"gh:PVTI_none", "Status", "Todo"},                   // not kept
		{"gh:PVT_1", "Status", "Todo"},                       // a project, not an item
		{"gh:PR_kwDO1", "Status", "Todo"},                    // a pull request
		{"gh:PVTI_1", "Nope\x1b[31m", "Todo"},                // a field that is not there
		{"gh:PVTI_1", "Status", "Nope\x1b[31m\x07"},          // an option that is not there
		{"gh:PVTI_1", "締め切り", "2026-02-30"},                  // not a date
		{"gh:PVTI_1", "締め切り", "someday\x1b]0;x\x07"},         // not a date, with a title sequence
		{"gh:PVTI_1", "Status", strings.Repeat("あ", 100000)}, // huge
		{"gh:PVTI_1", "Status", "O_made_up"},                 // an id the definition does not have
		{"gh:PVTI_1", "Status", "Todo", "--add-option"},      // adding an option
	} {
		out, err := runPR(t, f, append([]string{"task", "field"}, args...)...)
		if err == nil && !strings.Contains(out, "もう") { // "Todo" is what the cache has
			t.Errorf("%.60v: accepted\n%s", args, out)
		}
		if strings.ContainsAny(out, "\x1b\x07") {
			t.Errorf("%.60v: control characters in the output %q", args, out)
		}
	}
	if n := len(f.Queries()); n != 0 {
		t.Errorf("GitHub was asked %d times", n)
	}
	if n := outboxLen(t); n != 0 {
		t.Errorf("%d queued", n)
	}
}

// A read-only project is refused, even with --json, and says so as GitHub's.
func TestAttackTaskFieldGitHubReadOnlyJSON(t *testing.T) {
	projectsEnvWith(t, false)
	f := fakegithub.New(t)
	out, err := runPR(t, f, "--json", "task", "field", "gh:PVTI_1", "Status", "Todo")
	if err == nil {
		t.Fatalf("accepted\n%s", out)
	}
	if len(f.Queries()) != 0 || outboxLen(t) != 0 {
		t.Error("something was asked or queued")
	}
}

// GitHub changed the field meanwhile: said as a conflict, GitHub's value stays, the entry
// is kept for the user to decide (--json says so too).
func TestAttackTaskFieldGitHubConflict(t *testing.T) {
	projectsEnvWith(t, true)
	f := fakegithub.New(t)
	items := f.ServeItems()
	items.Put("PVT_1", "PVTI_1")
	items.Set("PVTI_1", "F_S", map[string]any{"optionId": "O_other"})
	out, err := runPR(t, f, "task", "field", "gh:PVTI_1", "Status", "Done")
	if err != nil || !strings.Contains(out, "競合") {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := items.Value("PVTI_1", "F_S"); got["optionId"] != "O_other" || len(items.Sets()) != 0 {
		t.Errorf("GitHub's value %v, %d mutations", got, len(items.Sets()))
	}
	if outboxLen(t) != 1 {
		t.Error("the conflicting entry was not kept")
	}
}

// The item went from its project on GitHub: the change is dropped and said so; the item
// is no longer in the cache.
func TestAttackTaskFieldGitHubItemGone(t *testing.T) {
	projectsEnvWith(t, true)
	f := fakegithub.New(t)
	items := f.ServeItems() // GitHub knows no PVTI_1
	_ = items
	out, err := runPR(t, f, "task", "field", "gh:PVTI_1", "Status", "Done")
	if err != nil || !strings.Contains(out, "Project から外されていた") {
		t.Fatalf("%v\n%s", err, out)
	}
	if outboxLen(t) != 0 {
		t.Error("the entry stays")
	}
	if _, err := runPR(t, f, "task", "show", "gh:PVTI_1", "--offline"); err == nil {
		t.Error("the item is still in the cache")
	}
}

// A 502 after the read, on the mutation: the change stays queued, nothing is lost, and the
// next change sends both (each field once).
func TestAttackTaskFieldGitHubMutation502(t *testing.T) {
	projectsEnvWith(t, true)
	f := fakegithub.New(t)
	items := f.ServeItems()
	items.Put("PVT_1", "PVTI_1")
	items.Set("PVTI_1", "F_S", map[string]any{"optionId": "O_T"})
	f.Fail("SetFields", http.StatusBadGateway, "bad gateway")
	out, err := runPR(t, f, "task", "field", "gh:PVTI_1", "Status", "Done")
	if err != nil || !strings.Contains(out, "積みました") {
		t.Fatalf("%v\n%s", err, out)
	}
	f.Clear("SetFields")
	out, err = runPR(t, f, "--json", "task", "field", "gh:PVTI_1", "締め切り", "2026-12-24")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var res struct {
		Sent bool `json:"sent"`
	}
	if json.Unmarshal([]byte(out), &res) != nil || !res.Sent {
		t.Errorf("json %s", out)
	}
	if items.Value("PVTI_1", "F_S")["optionId"] != "O_D" || items.Value("PVTI_1", "F_D")["date"] != "2026-12-24" || outboxLen(t) != 0 {
		t.Errorf("GitHub %v %v, %d left", items.Value("PVTI_1", "F_S"), items.Value("PVTI_1", "F_D"), outboxLen(t))
	}
}

// A change and its undo: the second takes back the first (dropped before it was sent), so
// GitHub is asked for neither while it is unreachable.
func TestAttackTaskFieldGitHubUndoOffline(t *testing.T) {
	projectsEnvWith(t, true)
	f := fakegithub.New(t)
	items := f.ServeItems()
	items.Put("PVT_1", "PVTI_1")
	f.Fail("ItemValues", http.StatusBadGateway, "bad gateway")
	if out, err := runPR(t, f, "task", "field", "gh:PVTI_1", "Status", "Done"); err != nil || !strings.Contains(out, "積みました") {
		t.Fatalf("%v\n%s", err, out)
	}
	if outboxLen(t) != 1 {
		t.Fatal("not queued")
	}
	out, err := runPR(t, f, "task", "field", "gh:PVTI_1", "Status", "Todo")
	if err != nil || !strings.Contains(out, "取り消し") {
		t.Fatalf("%v\n%s", err, out)
	}
	if outboxLen(t) != 0 || len(items.Sets()) != 0 {
		t.Errorf("%d left, %d mutations", outboxLen(t), len(items.Sets()))
	}
}

// The viewer asked in GitHub's read is someone else: nothing is sent, said so.
func TestAttackTaskFieldGitHubOtherAccount(t *testing.T) {
	projectsEnvWith(t, true)
	f := fakegithub.New(t)
	items := f.ServeItems()
	items.ViewerID, items.ViewerLogin = "U_stranger", "stranger"
	items.Put("PVT_1", "PVTI_1")
	items.Set("PVTI_1", "F_S", map[string]any{"optionId": "O_T"})
	out, err := runPR(t, f, "task", "field", "gh:PVTI_1", "Status", "Done")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(items.Sets()) != 0 {
		t.Errorf("sent as another account: %+v", items.Sets())
	}
	if strings.Contains(out, "GitHub に送りました") {
		t.Errorf("said sent\n%s", out)
	}
}

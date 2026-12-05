package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	stdsync "sync"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// Issue #165 (design 5 章): task field --append, and --dry-run / --confirm.

// confirmCLIEnv is fieldsCLIEnv with a text field PR (cf4) on p1, t1 having 優先度 中 and
// PR "A".
func confirmCLIEnv(t *testing.T) string {
	t.Helper()
	path := fieldsCLIEnv(t)
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	on := true
	opts := []asana.EnumOption{{GID: "o1", Name: "高", Enabled: &on}, {GID: "o2", Name: "中", Enabled: &on}}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{
		{GID: "s1", CustomField: asana.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "enum", EnumOptions: opts}},
		{GID: "s4", CustomField: asana.CustomField{GID: "cf4", Name: "PR", ResourceSubtype: "text"}},
	}); err != nil {
		t.Fatal(err)
	}
	a, mid := "A", "中"
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", Assignee: &asana.Ref{GID: "me"}, Workspace: &asana.Ref{GID: "w1"},
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}},
		CustomFields: []asana.CustomField{
			{GID: "cf1", Name: "優先度", ResourceSubtype: "enum", EnumValue: &opts[1], DisplayValue: &mid},
			{GID: "cf4", Name: "PR", ResourceSubtype: "text", TextValue: &a, DisplayValue: &a}}}}); err != nil {
		t.Fatal(err)
	}
	return path
}

var tokenRE = regexp.MustCompile(`確認札: ([0-9a-f]{20})`)

func TestTaskFieldAppendDryRunAndConfirm(t *testing.T) {
	path := confirmCLIEnv(t)
	before := storeState(t, path)
	out, _, err := runCLISplit(t, "task", "field", "t1", "PR", "--append", "https://example.com/pull/2", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"PR (テキスト) に追記", "前: A", "後: A https://example.com/pull/2", "--confirm "} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run lacks %q:\n%s", want, out)
		}
	}
	m := tokenRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no token:\n%s", out)
	}
	if after := storeState(t, path); after != before {
		t.Fatal("the dry run changed the store")
	}
	// --json: the same form as MCP's.
	js, _, err := runCLISplit(t, "task", "field", "t1", "PR", "--append", "https://example.com/pull/2", "--dry-run", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		DryRun  bool              `json:"dry_run"`
		Planned []json.RawMessage `json:"planned"`
		Changes []fieldChangeJSON `json:"changes"`
		Confirm string            `json:"confirm"`
	}
	if err := json.Unmarshal([]byte(js), &r); err != nil {
		t.Fatalf("%v: %s", err, js)
	}
	if !r.DryRun || len(r.Planned) != 1 || len(r.Changes) != 1 || r.Changes[0].Op != "append" || r.Changes[0].Before != "A" || r.Confirm != m[1] {
		t.Fatalf("json = %s", js)
	}
	// A wrong token writes nothing.
	if _, _, err := runCLISplit(t, "task", "field", "t1", "PR", "--append", "https://example.com/pull/2", "--confirm", strings.Repeat("0", 20)); err == nil ||
		!strings.Contains(err.Error(), "--dry-run からやり直してください") {
		t.Fatalf("wrong token: %v", err)
	}
	if after := storeState(t, path); after != before {
		t.Fatal("a wrong token changed the store")
	}
	// The token writes it (offline: queued).
	out, _, err = runCLISplit(t, "task", "field", "t1", "PR", "--append", "https://example.com/pull/2", "--confirm", m[1])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "「PR」に追記しました: A https://example.com/pull/2") {
		t.Fatalf("out = %s", out)
	}
	ops := cliOps(t, path)
	if len(ops) != 1 || ops[0].Payload["confirmed"] != true {
		t.Fatalf("ops = %+v", ops)
	}
}

func TestTaskFieldSetDryRunShowsToken(t *testing.T) {
	path := confirmCLIEnv(t)
	out, _, err := runCLISplit(t, "task", "field", "t1", "優先度", "高", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "優先度 (単一選択) を設定") || !strings.Contains(out, "前: 中") || !strings.Contains(out, "後: 高") {
		t.Fatalf("out = %s", out)
	}
	m := tokenRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no token: %s", out)
	}
	// Another after does not take the token.
	if _, _, err := runCLISplit(t, "task", "field", "t1", "優先度", "中", "--confirm", m[1]); err == nil {
		t.Fatal("another value took the token")
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Fatalf("ops = %+v", ops)
	}
	// Nothing to change: no token.
	out, _, err = runCLISplit(t, "task", "field", "t1", "優先度", "中", "--dry-run")
	if err != nil || tokenRE.MatchString(out) || !strings.Contains(out, "変わる項目がありません") {
		t.Fatalf("unchanged: %v\n%s", err, out)
	}
}

func TestTaskFieldConfirmRefusals(t *testing.T) {
	path := confirmCLIEnv(t)
	before := storeState(t, path)
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"empty confirm":       {[]string{"優先度", "高", "--confirm", ""}, "--confirm が空です"},
		"blank confirm":       {[]string{"優先度", "高", "--confirm", "  "}, "--confirm が空です"},
		"confirm and dry-run": {[]string{"優先度", "高", "--confirm", "abc", "--dry-run"}, "--dry-run と一緒に使えません"},
		"append and value":    {[]string{"PR", "x", "--append", "y"}, "--append は"},
		"append and clear":    {[]string{"PR", "--append", "y", "--clear"}, "--append は"},
		"append to enum":      {[]string{"優先度", "--append", "y"}, "テキストの項目だけ"},
		"append newline":      {[]string{"PR", "--append", "a\nb"}, "--append:"},
		"append empty":        {[]string{"PR", "--append", " "}, "--append:"},
		"append too long":     {[]string{"PR", "--append", strings.Repeat("a", 1025)}, "--append:"},
		"append ZWSP":         {[]string{"PR", "--append", "a" + string(rune(0x200b))}, "--append:"},
	} {
		_, _, err := runCLISplit(t, append([]string{"task", "field", "t1"}, c.args...)...)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
		if after := storeState(t, path); after != before {
			t.Fatalf("%s: the store changed", name)
		}
	}
	if _, _, err := runCLISplit(t, "task", "field", "gh:PVTI_x", "Status", "--append", "a"); err == nil ||
		!strings.Contains(err.Error(), "GitHub") {
		t.Fatalf("gh: --append: %v", err)
	}
}

// cliFieldAsana is a fake Asana with t1's fields 優先度 (cf1) and PR (cf4).
type cliFieldAsana struct {
	mu       stdsync.Mutex
	priority string
	pr       string
	puts     int
}

func (a *cliFieldAsana) taskJSON() string {
	names := map[string]string{"o1": "高", "o2": "中"}
	ev, dv := "null", "null"
	if a.priority != "" {
		ev = fmt.Sprintf(`{"gid":%q,"name":%q,"enabled":true}`, a.priority, names[a.priority])
		dv = fakeasana.Quote(names[a.priority])
	}
	return fmt.Sprintf(`{"gid":"t1","name":"ソファを買う","modified_at":"2026-11-13T00:00:00Z","workspace":{"gid":"w1"},`+
		`"memberships":[{"project":{"gid":"p1"},"section":{"gid":"s1"}}],`+
		`"custom_fields":[{"gid":"cf1","name":"優先度","resource_subtype":"enum","enum_value":%s,"display_value":%s},`+
		`{"gid":"cf4","name":"PR","resource_subtype":"text","text_value":%s,"display_value":%s}]}`,
		ev, dv, fakeasana.Quote(a.pr), fakeasana.Quote(a.pr))
}

func (a *cliFieldAsana) state() (string, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.priority, a.puts
}

func cliFieldServer(t *testing.T, a *cliFieldAsana) string {
	t.Helper()
	srv := fakeasana.New(t)
	srv.Me("me", "Me")
	srv.Handle("GET /tasks/t1", func(w http.ResponseWriter, _ *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		fakeasana.WriteData(w, a.taskJSON())
	})
	srv.Handle("PUT /tasks/t1", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.puts++
		if cf, ok := fakeasana.Body(r)["custom_fields"].(map[string]any); ok {
			if v, ok := cf["cf1"].(string); ok {
				a.priority = v
			}
			if v, ok := cf["cf4"].(string); ok {
				a.pr = v
			}
		}
		fakeasana.WriteData(w, a.taskJSON())
	})
	srv.NotFound()
	return srv.URL
}

func TestTaskFieldConfirmNotSentWhenAsanaChanged(t *testing.T) {
	path := confirmCLIEnv(t)
	a := &cliFieldAsana{priority: "o2", pr: "A"}
	url := cliFieldServer(t, a)
	out, _, err := runLazyCLI(t, url, "task", "field", "t1", "優先度", "高", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	m := tokenRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no token: %s", out)
	}
	t.Setenv(auth.EnvToken, "test-pat")
	a.mu.Lock()
	a.pr = "A X" // someone changed PR only: 優先度 is still 中
	a.mu.Unlock()
	out, _, err = runLazyCLI(t, url, "task", "field", "t1", "優先度", "高", "--confirm", m[1])
	if err != nil || !strings.Contains(out, "Asana に送信しました") {
		t.Fatalf("sent: %v\n%s", err, out)
	}
	if p, _ := a.state(); p != "o1" {
		t.Fatalf("Asana has %q", p)
	}
	// Again, now with 優先度 cleared in Asana between the dry run and the write: not sent,
	// said so, and the exit status is 1.
	out, _, err = runLazyCLI(t, url, "task", "field", "t1", "優先度", "中", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	m = tokenRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no token: %s", out)
	}
	a.mu.Lock()
	a.priority = ""
	puts := a.puts
	a.mu.Unlock()
	out, _, err = runLazyCLI(t, url, "task", "field", "t1", "優先度", "中", "--confirm", m[1])
	if err == nil || err.Error() != errBeforeChanged.Error() {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if !strings.Contains(out, "送らずに破棄しました") || !strings.Contains(out, "変わっていたので送りませんでした") {
		t.Fatalf("out = %s", out)
	}
	if p, n := a.state(); p != "" || n != puts {
		t.Fatalf("Asana has %q after %d PUT", p, n-puts)
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Fatalf("left queued: %+v", ops)
	}
}

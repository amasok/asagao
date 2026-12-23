package cli

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
)

// `batch run` with appends (Issue #337): refused whole when one is wrong, else one
// approval that `approval list --json` gives with what is appended (Issue #338).
func TestAttackBatchRunAppend(t *testing.T) {
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	st := a.store()
	if err := st.ReplaceProjectCustomFields(context.Background(), "p1", []asana.CustomFieldSetting{
		{CustomField: asana.CustomField{GID: "71", Name: "PR", ResourceSubtype: "text"}}}); err != nil {
		t.Fatal(err)
	}
	const good = `{"op": "update_task", "args": {"gid": "1001", "append_custom_fields": {"PR": "https://example.com/1"}, "append_separator": "newline"}}`
	for name, bad := range map[string]string{
		"set too":   `{"op": "update_task", "args": {"gid": "1001", "custom_fields": {"71": "x"}}}`,
		"$ref":      `{"op": "update_task", "args": {"gid": "$m", "append_custom_fields": {"PR": "x"}}}`,
		"escape":    `{"op": "update_task", "args": {"gid": "1001", "append_custom_fields": {"PR": "a\u001b[31m"}}}`,
		"separator": `{"op": "update_task", "args": {"gid": "1001", "append_custom_fields": {"PR": "x"}, "append_separator": ","}}`,
	} {
		out, err := a.run("batch", "run", "--file", writeFile(t, "plan.json", `{"writes": [`+good+`,`+bad+`]}`))
		if err == nil {
			t.Errorf("%s: taken:\n%s", name, out)
		} else if strings.Contains(err.Error(), "\x1b") {
			t.Errorf("%s: the error holds an escape: %q", name, err)
		}
	}
	if items, err := st.ListApprovals(context.Background(), true); err != nil || len(items) != 0 {
		t.Fatalf("refused: %+v, %v", items, err)
	}
	if out, err := a.run("batch", "run", "--file", writeFile(t, "plan.json", `{"writes": [`+good+`]}`)); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err := a.run("approval", "list", "--json")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var j struct {
		Approvals []struct {
			Targets []string `json:"target_gids"`
			Changes []struct {
				Fields []struct {
					Name   string   `json:"name"`
					Append []string `json:"append"`
				} `json:"fields"`
			} `json:"changes"`
		} `json:"approvals"`
	}
	if err := json.Unmarshal([]byte(out), &j); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(j.Approvals) != 1 || !slices.Equal(j.Approvals[0].Targets, []string{"1001"}) || len(j.Approvals[0].Changes) != 1 {
		t.Fatalf("list = %s", out)
	}
	f := j.Approvals[0].Changes[0].Fields
	if len(f) != 1 || f[0].Name != "PR" || !slices.Equal(f[0].Append, []string{"https://example.com/1"}) {
		t.Errorf("list = %s", out)
	}
	if c := a.calls(); len(c) != 0 {
		t.Errorf("Asana got %q", c)
	}
}

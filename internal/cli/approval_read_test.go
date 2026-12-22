package cli

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/xdg"
)

// Issue #246 段 3 (受け入れ条件 6・7): `approval list|show` read what an agent's command
// queued, in the shape of design-read.md 2・3 章, without the key; the CLI has no command
// that approves, rejects or discards one.
func TestApprovalListAndShow(t *testing.T) {
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	if out, err := a.run("task", "complete", "1001"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err := a.run("approval", "list", "--json")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var list struct {
		SchemaVersion int              `json:"schema_version"`
		ReadAt        string           `json:"read_at"`
		Approvals     []map[string]any `json:"approvals"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if list.SchemaVersion != 1 || list.ReadAt == "" || len(list.Approvals) != 1 {
		t.Fatalf("list = %s", out)
	}
	it := list.Approvals[0]
	for _, k := range []string{"tool", "scope", "id", "kind", "summary", "fingerprint", "created_by", "created_at", "state",
		"target_gids", "changes"} {
		if _, ok := it[k]; !ok {
			t.Errorf("no %s in %v", k, it)
		}
	}
	// what it changes (Issue #338)
	if b, _ := json.Marshal([]any{it["target_gids"], it["changes"]}); string(b) !=
		`[["1001"],[{"fields":[{"after":true,"before":false,"name":"completed"}],"op":"update_task","seq":1,"target_gid":"1001"}]]` {
		t.Errorf("changes = %s", b)
	}
	if _, ok := it["reason"]; ok {
		t.Errorf("reason in %v (omitted until it has a value)", it)
	}
	id, _ := it["id"].(string)
	// its page in asagao web, whatever [web_approval] says (#247, design.md 5 章)
	if it["web_path"] != "/a/"+id {
		t.Errorf("web_path = %v, want /a/%s", it["web_path"], id)
	}
	if it["tool"] != "asagao" || it["state"] != "awaiting_approval" || it["created_by"] != "cli:agent" ||
		!regexp.MustCompile(`^apv_[a-z2-7]{20}$`).MatchString(id) || len(it["fingerprint"].(string)) != 64 {
		t.Fatalf("item = %v", it)
	}

	out, err = a.run("approval", "show", id, "--json")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var show struct {
		Approval struct {
			ID  string `json:"id"`
			Ops []struct {
				Op     string `json:"op"`
				Target struct {
					GID, Name string
				} `json:"target"`
				Fields []struct {
					Name          string `json:"name"`
					Before, After any
				} `json:"fields"`
			} `json:"ops"`
			Recorded *json.RawMessage `json:"recorded"`
		} `json:"approval"`
	}
	if err := json.Unmarshal([]byte(out), &show); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	ap := show.Approval
	if ap.ID != id || len(ap.Ops) != 1 || ap.Ops[0].Op != "update_task" || ap.Ops[0].Target.GID != "1001" ||
		ap.Ops[0].Target.Name != "牛乳を買う" || len(ap.Ops[0].Fields) != 1 || ap.Ops[0].Fields[0].Name != "completed" ||
		ap.Ops[0].Fields[0].Before != false || ap.Ops[0].Fields[0].After != true || ap.Recorded != nil {
		t.Fatalf("show = %s", out)
	}

	// the table and the text
	out, err = a.run("approval", "list")
	if err != nil || !strings.Contains(out, id) || !strings.Contains(out, "awaiting approval") {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err = a.run("approval", "show", id)
	if err != nil || !strings.Contains(out, "completed: false → true") {
		t.Fatalf("%v\n%s", err, out)
	}
	// an unknown ID, or not an ID
	for _, bad := range []string{"apv_zzzzzzzzzzzzzzzzzzzz", "1001", id + "#1"} {
		if out, err := a.run("approval", "show", bad); err == nil || !strings.Contains(err.Error()+out, "approval not found") {
			t.Errorf("show %s: %v\n%s", bad, err, out)
		}
	}
	if c := a.calls(); len(c) != 0 {
		t.Errorf("Asana got %q", c)
	}
	if _, err := os.Lstat(xdg.ApprovalKeyFile()); !os.IsNotExist(err) {
		t.Errorf("the key file is there after reading: %v", err)
	}
}

// No command of the CLI approves, rejects or discards an approval.
func TestNoApprovalWritingCommand(t *testing.T) {
	root := newRoot(&app{wiring: testWiring()})
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			n := strings.ToLower(sub.Name())
			// (task approve sets Asana's approval status of an approval task: a write to Asana
			// like the others, which waits for approval itself)
			if (strings.Contains(n, "approve") || strings.Contains(n, "reject")) && sub.CommandPath() != "asagao task approve" {
				t.Errorf("command %s", sub.CommandPath())
			}
			if strings.Contains(sub.CommandPath(), "approval") && sub.HasParent() && sub.Parent().Name() == "approval" &&
				n != "list" && n != "show" {
				t.Errorf("command %s", sub.CommandPath())
			}
			walk(sub)
		}
	}
	walk(root)
}

package cli

import (
	"testing"
)

// A dry run asks Asana for nothing even where a name is unknown to the cache (the lookup
// of an assignee or a tag goes through the Remote when run for real), and a second command
// shape that connects (reopen, quick add with unknown names) stays off Asana as well.
func TestAttackDryRunNeverReachesAsanaForNames(t *testing.T) {
	for name, args := range map[string][]string{
		"quick unknown assignee and tag": {"task", "create", "--quick", "牛乳を買う @NobodyKnown #brandnewtag 明日"},
		"assign unknown":                 {"task", "assign", "t1", "NobodyKnown"},
		"tag unknown":                    {"task", "tag", "t1", "--add", "brandnewtag"},
		"reopen":                         {"task", "reopen", "t1"},
		"members unknown":                {"project", "members", "新居", "--add", "NobodyKnown"},
	} {
		t.Run(name, func(t *testing.T) {
			path, requests, run := dryRunEnv(t)
			before := storeState(t, path)
			out, errOut, err := run(append(args, "--dry-run")...)
			if n := requests.Load(); n != 0 {
				t.Fatalf("%d requests to Asana (err %v)\n%s%s", n, err, out, errOut)
			}
			if after := storeState(t, path); after != before {
				t.Errorf("the store changed:\nbefore %s\nafter  %s", before, after)
			}
		})
	}
}

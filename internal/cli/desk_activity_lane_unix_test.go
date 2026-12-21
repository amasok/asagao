//go:build unix

package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
)

// Issue #315 in the CLI (openspec/changes/archive/2026-12-22-activity-lane design.md 10 章の 3・7): a write's
// local activity row carries the call's lane (ASAGAO_LANE, --lane wins), in local activity
// --json and watch --jsonl; none, no "lane" key.
func TestDeskCLIActivityLane(t *testing.T) {
	deskCLIEnv(t)
	t.Setenv("ASAGAO_LANE", "prj-d")
	mustRun(t, "--json", "local", "comment", "t1", "env")
	mustRun(t, "--json", "--lane", "prj-e", "local", "comment", "t1", "flag")
	t.Setenv("ASAGAO_LANE", "")
	mustRun(t, "--json", "local", "comment", "t1", "none")

	out, _ := mustRun(t, "--json", "local", "activity", "--limit", "3")
	p := decode[usecase.LocalActivityPage](t, out)
	if len(p.Items) != 3 {
		t.Fatalf("items = %+v", p.Items)
	}
	if got := []string{p.Items[2].Lane, p.Items[1].Lane, p.Items[0].Lane}; got[0] != "prj-d" || got[1] != "prj-e" || got[2] != "" {
		t.Fatalf("lanes (oldest first) = %q", got)
	}
	var raw struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw.Items[0]["lane"]; ok {
		t.Errorf("a row without a lane has the key: %v", raw.Items[0])
	}

	stdout, _, err := runWatchAt(t, context.Background(), unreachableAsana(t), nil, "watch", "--jsonl", "--once", "--source", "local", "--after", "0")
	if err != nil {
		t.Fatal(err)
	}
	var lanes []string
	for line := range strings.SplitSeq(strings.TrimSpace(stdout), "\n") {
		var l map[string]any
		if err := json.Unmarshal([]byte(line), &l); err != nil {
			t.Fatalf("line %q: %v", line, err)
		}
		if l["op"] == "gap" {
			if _, ok := l["lane"]; ok {
				t.Errorf("a gap has a lane: %s", line)
			}
			continue
		}
		lane, _ := l["lane"].(string)
		lanes = append(lanes, lane)
	}
	if n := len(lanes); n < 3 || lanes[n-3] != "prj-d" || lanes[n-2] != "prj-e" || lanes[n-1] != "" {
		t.Fatalf("watch lanes = %q\n%s", lanes, stdout)
	}
}

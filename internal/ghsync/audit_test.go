package ghsync

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/settings"
)

// recordTo makes e's store record its writes (the process's entry point: tui); the lines
// are read with the returned function. Call it after queueing (the queued lines are the
// store's, tested there).
func (e *pushEnv) recordTo(t *testing.T) func() []map[string]any {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.log")
	e.st.SetAudit(audit.New("tui", func() (settings.AuditConfig, error) {
		return settings.AuditConfig{File: path}, nil
	}))
	return func() []map[string]any {
		f, err := os.Open(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		var out []map[string]any
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			var m map[string]any
			if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
				t.Fatal(err)
			}
			out = append(out, m)
		}
		return out
	}
}

func byOp(ls []map[string]any) map[float64]map[string]any {
	out := map[float64]map[string]any{}
	for _, l := range ls {
		op, _ := l["op"].(float64)
		out[op] = l
	}
	return out
}

// A field sent is a sent line by the process that pushed (tool push, place github).
func TestAuditGitHubSent(t *testing.T) {
	e := newPushEnv(t, 2)
	id := e.queue(t, "PVT_1", item0, "o_done", "U_me")
	lines := e.recordTo(t)
	e.push(t)
	ls := lines()
	if len(ls) != 1 {
		t.Fatalf("lines = %v", ls)
	}
	l := ls[0]
	if l["event"] != "result" || l["result"] != "sent" || l["by"] != "tui" || l["tool"] != "push" ||
		l["place"] != "github" || l["op"] != float64(id) || l["attempts"] != float64(1) {
		t.Fatalf("line = %v", l)
	}
}

// A value GitHub already has is sent as found there (verified); one GitHub changed
// meanwhile is a conflict.
func TestAuditGitHubSettledAndConflict(t *testing.T) {
	e := newPushEnv(t, 2)
	had := e.queue(t, "PVT_1", item0, "o_done", "U_me")
	changed := e.queue(t, "PVT_1", "PVTI_PVT_1_1", "o_done", "U_me")
	e.setFake("PVT_1", item0, "o_done")
	e.setFake("PVT_1", "PVTI_PVT_1_1", "o_other")
	lines := e.recordTo(t)
	e.push(t)
	ls := byOp(lines())
	if len(ls) != 2 {
		t.Fatalf("lines = %v", ls)
	}
	if l := ls[float64(had)]; l["result"] != "sent" || l["verified"] != true {
		t.Fatalf("settled = %v", l)
	}
	if l := ls[float64(changed)]; l["result"] != "conflict" {
		t.Fatalf("conflict = %v", l)
	}
}

// An item gone is discarded (gone); a project GitHub refuses fails.
func TestAuditGitHubGoneAndFailed(t *testing.T) {
	e := newPushEnv(t, 2)
	gone := e.queue(t, "PVT_1", item0, "o_done", "U_me")
	failed := e.queue(t, "PVT_1", "PVTI_PVT_1_1", "o_done", "U_me")
	e.f.mu.Lock()
	e.f.items["PVT_1"] = e.f.items["PVT_1"][1:]
	e.f.mu.Unlock()
	e.f.setFail["PVTI_PVT_1_1"] = gqlErr{"FORBIDDEN", "Resource not accessible by integration"}
	lines := e.recordTo(t)
	if _, err := e.p.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	ls := byOp(lines())
	r, _ := ls[float64(gone)]["reason"].(map[string]any)
	if ls[float64(gone)]["result"] != "discarded" || r["code"] != "gone" {
		t.Fatalf("gone = %v", ls[float64(gone)])
	}
	r, _ = ls[float64(failed)]["reason"].(map[string]any)
	if ls[float64(failed)]["result"] != "failed" || r["code"] != "other" {
		t.Fatalf("failed = %v", ls[float64(failed)])
	}
}

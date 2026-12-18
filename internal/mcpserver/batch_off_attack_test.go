package mcpserver

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// Not waiting for approval, a write refused when it is written stops the batch: the answer
// is an error that still says what was done, so that the agent does not write it again.
func TestWriteBatchOffStopsAtTheRefusedWrite(t *testing.T) {
	s, st := allowServer(t, filepath.Join(t.TempDir(), "audit.log"))
	cs := connectEn(t, s)
	var out WriteBatchOutput
	res := call(t, cs, "write_batch", map[string]any{"reason": "kept?", "writes": []any{
		map[string]any{"op": "set_parent", "group": "g", "args": map[string]any{"gid": "t1", "parent": "t2"}},
		map[string]any{"op": "set_parent", "args": map[string]any{"gid": "t2", "parent": "t1"}}, // a loop, seen when written
		map[string]any{"op": "update_task", "args": map[string]any{"gid": "t3", "name": "never"}},
	}}, nil)
	if err := json.Unmarshal([]byte(toolError(res)), &out); err != nil {
		t.Fatalf("answer is not the batch's JSON: %v\n%s", err, toolError(res))
	}
	if !res.IsError || out.Error == "" || len(out.Writes) != 3 {
		t.Fatalf("res.IsError=%v out=%+v text=%s", res.IsError, out, toolError(res))
	}
	if out.Writes[0].Done == nil || !*out.Writes[0].Done || out.Writes[1].Error == "" || out.Writes[2].Done == nil || *out.Writes[2].Done {
		t.Errorf("writes = %+v", out.Writes)
	}
	if out.ReasonKept || out.AwaitingApproval {
		t.Errorf("a reason kept without an approval: %+v", out)
	}
	if strings.ContainsAny(out.Error, "\x1b\x00") {
		t.Errorf("error = %q", out.Error)
	}
	if got, err := st.GetTask(context.Background(), "t1"); err != nil || got.ParentGID != "t2" {
		t.Errorf("t1 = %+v, %v", got, err)
	}
	if got, err := st.GetTask(context.Background(), "t3"); err != nil || got.Name == "never" {
		t.Errorf("t3 = %+v, %v", got, err)
	}
}

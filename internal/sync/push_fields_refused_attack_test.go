package sync

import (
	"context"
	"testing"
)

// Issue #231: when adding a field to a project succeeds, the project's settings were
// readable, so the 402 flag is forgotten.
func TestAttackPushAddFieldSettingForgetsRefused(t *testing.T) {
	_, s, st := setupOptions(t)
	ctx := context.Background()
	if err := st.SetProjectCustomFieldsRefused(ctx, "p1", true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProjectFieldLocal(ctx, "p1", "cf3", true, now); err != nil {
		t.Fatal(err)
	}
	res, err := s.Push(ctx)
	if err != nil || res.Sent != 1 || res.Failed != 0 {
		t.Fatalf("push = %+v, %v", res, err)
	}
	if got, err := st.ProjectCustomFieldsRefused(ctx, "p1"); err != nil || got {
		t.Fatalf("refused = %v %v, want forgotten", got, err)
	}
}

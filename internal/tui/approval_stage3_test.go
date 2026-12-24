package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/store"
)

// The approval's screen names the people and the workspace by their cached name (with
// their gid), not by the gid alone: the assignee, the mentioned, the follower.
func TestApprovalScreenNamesPeople(t *testing.T) {
	st := fixtureStore(t)
	ctx := context.Background()
	if err := st.UpsertUsers(ctx, []model.User{{GID: "u2", Name: "Partner"}, {GID: "u3", Name: "Carol"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertWorkspaces(ctx, []model.Workspace{{GID: "w1", Name: "わが家"}}); err != nil {
		t.Fatal(err)
	}
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"assignee": "u2"}, testNow); err != nil {
			return err
		}
		_, err := st.AddRichCommentLocal(ctx, "t2", "見て",
			`<body><a data-asana-gid="u3"/> 見て</body>`,
			store.UserRef{GID: "me", Name: "Me"}, testNow)
		return err
	})
	h := storeHarness(t, st, 140, 60)
	h.openApprovals()
	h.key("enter")
	if h.m.apv.screen == nil || h.m.apv.screen.phase == apvLoading || h.m.apv.screen.err != nil {
		t.Fatalf("enter does not show the approval: %+v", h.m.apv.screen)
	}
	s := strings.Join(h.m.approvalScreenLines(h.m.apv.screen, 130), "\n")
	for _, want := range []string{"Partner (u2)", "Carol (u3)", "わが家 (w1)"} {
		if !strings.Contains(s, want) {
			t.Errorf("the screen lacks %q:\n%s", want, s)
		}
	}
}

// An approval that changes a field an approval queued earlier (and not decided) changes is
// not shown for approving: the screen says which one to decide first.
func TestApprovalStackedRefusedWithReason(t *testing.T) {
	st := fixtureStore(t)
	const second = "apv_bcdefghijklmnopqrstu"
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow)
	})
	agentCall(t, st, second, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-31"}, testNow)
	})
	h := storeHarness(t, st, 140, 40)
	h.openApprovals()
	h.key("down")
	h.key("enter")
	if v := h.m.apv.screen; v == nil || v.id != second || v.err == nil {
		t.Fatalf("the second approval is shown for approving: %+v", v)
	}
	if !strings.Contains(h.m.status, tuiApvID) || !strings.Contains(h.m.status, "先に") {
		t.Errorf("status = %q (it must name the approval to decide first)", h.m.status)
	}
}

// Issue #246 段 3 (what 段 2b left): the append prompt of a text field an agent's change
// awaiting approval changes shows the value now and after from Asana's value (the base),
// as the write appends to it, not from the agent's value in the cache.
func TestAppendPreviewStartsFromBaseWhileAwaiting(t *testing.T) {
	h := appendHarness(t)
	st := storeOf(h.m)
	if _, err := st.SetCustomFieldLocal(context.Background(), "t1", "cp", "人の値", testNow); err != nil {
		t.Fatal(err)
	}
	if err := st.CompleteOp(context.Background(), h.ops()[0].ID); err != nil {
		t.Fatal(err)
	}
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		_, err := st.SetCustomFieldLocal(ctx, "t1", "cp", "エージェントの値", testNow)
		return err
	})
	h.openPlacedDetail("t1", itemCustomField, "PR")
	if _, ok := h.m.detail.task.AwaitingFields["custom_field:cp"]; !ok {
		t.Fatalf("the field does not await approval: %+v", h.m.detail.task.AwaitingFields)
	}
	h.appendTo("PR")
	h.typeText("追記")
	s := norm(h.screen())
	if !strings.Contains(s, "今: 人の値") || !strings.Contains(s, "後: 人の値 追記") || strings.Contains(s, "今: エージェントの値") {
		t.Fatalf("the prompt must start from Asana's value:\n%s", h.screen())
	}
}

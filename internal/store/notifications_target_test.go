package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/asana"
)

// Notifications saved before the inbox asked for the work object's resource_type (#228)
// have no target type; the next fetch saves them again with it, so they become about the
// task without anything else to do.
func TestReplaceNotificationsFillsTargetTypeOfSavedOnes(t *testing.T) {
	ctx := context.Background()
	st := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	untyped := []asana.Notification{{GID: "n1", WorkObjects: []asana.WorkRef{{GID: "t1", Name: "タスク"}}}}
	if err := st.ReplaceNotifications(ctx, "w1", untyped); err != nil {
		t.Fatal(err)
	}
	if ns, _ := st.ListNotifications(ctx, NotificationFilter{}); len(ns) != 1 || ns[0].IsTask() {
		t.Fatalf("before: %+v", ns)
	}
	typed := []asana.Notification{{GID: "n1", WorkObjects: []asana.WorkRef{{GID: "t1", ResourceType: "task", Name: "タスク"}}}}
	if err := st.ReplaceNotifications(ctx, "w1", typed); err != nil {
		t.Fatal(err)
	}
	ns, err := st.ListNotifications(ctx, NotificationFilter{})
	if err != nil || len(ns) != 1 || !ns[0].IsTask() || ns[0].TargetGID != "t1" {
		t.Fatalf("after the next fetch: %+v %v", ns, err)
	}
}

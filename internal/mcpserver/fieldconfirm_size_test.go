package mcpserver

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #165: an append that would make the value too long is refused before anything of
// the call (the name, tags) is written.
func TestUpdateTaskAppendTooLongWritesNothing(t *testing.T) {
	st := confirmFields(t)
	ctx := context.Background()
	long := strings.Repeat("a", 1000)
	ref := func(gid string) *asana.Ref { return &asana.Ref{GID: gid} }
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", Workspace: ref("w1"), Assignee: &asana.Ref{GID: "me", Name: "Me"},
		Memberships:  []asana.Membership{{Project: ref("p1"), Section: ref("s1")}},
		CustomFields: []asana.CustomField{{GID: "cf4", Name: "PR", ResourceSubtype: "text", TextValue: &long, DisplayValue: &long}}}}); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	before := take(t, st, "t1")
	wantError(t, cs, "update_task", map[string]any{"gid": "t1", "name": "新しい名前",
		"append_custom_fields": map[string]any{"PR": "https://example.com/pull/" + strings.Repeat("9", 40)}}, "PR")
	if after := take(t, st, "t1"); !reflect.DeepEqual(before, after) {
		t.Fatal("the name was written")
	}
	if n := opCount(t, st); n != 0 {
		t.Fatalf("%d queued", n)
	}
}

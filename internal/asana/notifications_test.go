package asana

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Asana returns only the fields asked for: without work_objects.resource_type a
// notification's task comes without its type, and the inbox cannot open it (#228).
func TestNotificationsAskForWorkObjectType(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		fields := strings.Split(r.URL.Query().Get("opt_fields"), ",")
		typ := ""
		if slices.Contains(fields, "work_objects.resource_type") {
			typ = `,"resource_type":"task"`
		}
		fmt.Fprintf(w, `{"data":[{"gid":"n1","work_objects":[{"gid":"t1","name":"タスク"%s}]}]}`, typ)
	})
	ns, err := c.Notifications(context.Background(), "w1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(ns) != 1 || len(ns[0].WorkObjects) != 1 || ns[0].WorkObjects[0].ResourceType != "task" {
		t.Fatalf("notifications %+v: the work object's resource_type should be asked for", ns)
	}
}

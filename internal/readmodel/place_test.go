package readmodel

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/gid"
)

// Issue #107: the views carry a Place instead of a LocalOnly flag, and their JSON (the
// CLI's --json, the MCP tools') still has "local_only": true for a local-only task or
// project, and nothing for Asana's, as before.
func TestPlaceIsWrittenAsLocalOnly(t *testing.T) {
	for _, tc := range []struct {
		name string
		v    any
		want string // "" for left out
	}{
		{"asana task", TaskSummary{GID: "1"}, ""},
		{"desk task", TaskSummary{GID: "desk:1", Place: gid.PlaceDesk}, `"local_only":true`},
		{"desk task detail", TaskDetail{TaskSummary: TaskSummary{GID: "desk:1", Place: gid.PlaceDesk}}, `"local_only":true`},
		{"asana project", ProjectView{GID: "1"}, ""},
		{"desk project", ProjectView{GID: "desk:1", Place: gid.PlaceDesk}, `"local_only":true`},
	} {
		b, err := json.Marshal(tc.v)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		if tc.want == "" && strings.Contains(s, "local_only") || tc.want != "" && strings.Count(s, tc.want) != 1 {
			t.Errorf("%s: %s, want %q", tc.name, s, tc.want)
		}
		if strings.Contains(s, `"place"`) || strings.Contains(s, `"Place"`) {
			t.Errorf("%s: a new key: %s", tc.name, s)
		}
	}
	// and read back
	var ts TaskSummary
	if err := json.Unmarshal([]byte(`{"gid":"desk:1","local_only":true}`), &ts); err != nil || !ts.Place.IsDesk() {
		t.Errorf("read back: %+v %v", ts, err)
	}
}

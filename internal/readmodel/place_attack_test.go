package readmodel

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/gid"
)

// Issue #107 attack: only the desk shows local_only; a view of an unknown place must not
// start printing "local_only":false (it was omitted before), and null/garbage reads back.
func TestPlaceJSONAttack(t *testing.T) {
	b, _ := json.Marshal(TaskSummary{GID: "1", Place: gid.PlaceUnknown})
	if strings.Contains(string(b), "local_only") {
		t.Errorf("unknown place writes local_only: %s", b)
	}
	b, _ = json.Marshal(struct {
		TaskSummary
		P ProjectView `json:"p"`
	}{TaskSummary{GID: "1"}, ProjectView{GID: "2", Place: gid.PlaceDesk}})
	if strings.Count(string(b), `"local_only":true`) != 1 {
		t.Errorf("embedded: %s", b)
	}
	var ts TaskSummary
	for _, bad := range []string{`{"local_only":1}`, `{"local_only":"true"}`} {
		if err := json.Unmarshal([]byte(bad), &ts); err == nil {
			t.Errorf("%s accepted as %v", bad, ts.Place)
		}
	}
	if err := json.Unmarshal([]byte(`{"local_only":null}`), &ts); err != nil || ts.Place != gid.PlaceAsana {
		t.Errorf("null: %v %v", ts.Place, err)
	}
}

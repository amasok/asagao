package fakegithub

import (
	"encoding/json"
	"net/http"
	"testing"
)

// SetFields changes the items it finds, answers NOT_FOUND on the alias of one it does not
// (with the data of the others), and ItemValues reads the values back in the order asked;
// a failure put in with Fail wins until Clear.
func TestItemsSetFieldsAndItemValues(t *testing.T) {
	s := New(t)
	items := s.ServeItems()
	items.Put("PVT_1", "PVTI_1")
	items.Set("PVTI_1", "F_T", map[string]any{"text": "old"})

	mutation, _ := json.Marshal(map[string]any{
		"query": "mutation SetFields($p0: ID!, $i0: ID!, $f0: ID!, $v0: ProjectV2FieldValue!, $p1: ID!, $i1: ID!, $f1: ID!) {\n" +
			"  s0: updateProjectV2ItemFieldValue(input: {projectId: $p0, itemId: $i0, fieldId: $f0, value: $v0}) { projectV2Item { id } }\n" +
			"  c1: clearProjectV2ItemFieldValue(input: {projectId: $p1, itemId: $i1, fieldId: $f1}) { projectV2Item { id } }\n}",
		"variables": map[string]any{"p0": "PVT_1", "i0": "PVTI_1", "f0": "F_S", "v0": map[string]any{"singleSelectOptionId": "O_D"},
			"p1": "PVT_1", "i1": "PVTI_gone", "f1": "F_T"},
	})
	code, body := post(t, s, string(mutation))
	var got struct {
		Data   map[string]*struct{ ProjectV2Item struct{ ID string } }
		Errors []struct {
			Type string
			Path []string
		}
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil || code != http.StatusOK {
		t.Fatalf("%d %s %v", code, body, err)
	}
	if got.Data["s0"] == nil || got.Data["s0"].ProjectV2Item.ID != "PVTI_1" || got.Data["c1"] != nil ||
		len(got.Errors) != 1 || got.Errors[0].Type != "NOT_FOUND" || got.Errors[0].Path[0] != "c1" {
		t.Errorf("answer %s", body)
	}
	if v := items.Value("PVTI_1", "F_S"); v["optionId"] != "O_D" {
		t.Errorf("F_S %v", v)
	}
	if sets := items.Sets(); len(sets) != 2 || sets[1].Value != nil || sets[1].Item != "PVTI_gone" {
		t.Errorf("sets %+v", sets)
	}

	read, _ := json.Marshal(map[string]any{"query": "query ItemValues($ids: [ID!]!) { x }", "variables": map[string]any{"ids": []string{"PVTI_gone", "PVTI_1"}}})
	_, body = post(t, s, string(read))
	var values struct {
		Data struct {
			Viewer struct{ ID string }
			Nodes  []*struct {
				ID          string
				FieldValues struct{ Nodes []map[string]any }
			}
		}
	}
	if err := json.Unmarshal([]byte(body), &values); err != nil {
		t.Fatal(err)
	}
	n := values.Data.Nodes
	if values.Data.Viewer.ID != "U_me" || len(n) != 2 || n[0] != nil || n[1] == nil || n[1].ID != "PVTI_1" || len(n[1].FieldValues.Nodes) != 2 {
		t.Errorf("ItemValues %s", body)
	}

	s.Fail("ItemValues", http.StatusBadGateway, "down")
	if code, _ := post(t, s, string(read)); code != http.StatusBadGateway {
		t.Errorf("Fail did not win: %d", code)
	}
	s.Clear("ItemValues")
	if code, _ := post(t, s, string(read)); code != http.StatusOK {
		t.Errorf("after Clear: %d", code)
	}
}

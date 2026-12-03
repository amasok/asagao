package fakegithub

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"sync"
)

// Items is GitHub's state of the field values of project items (Issue #106): ItemValues
// (the read before a send, `nodes`) answers from it, and SetFields
// (updateProjectV2ItemFieldValue / clearProjectV2ItemFieldValue, one alias each) changes
// it, recording each field set in order.
//
//	items := fake.ServeItems()
//	items.Put("PVT_1", "PVTI_1")
//	items.Set("PVTI_1", "F_S", map[string]any{"optionId": "O_T"})
//	// ... asagao sends a change ...
//	items.Value("PVTI_1", "F_S") // {"optionId": "O_D"}
//	items.Sets()                 // what the mutations asked
//
// A value is kept as GitHub answers it: {"optionId"}, {"iterationId"}, {"date"},
// {"number"} or {"text"}. Answer or Fail for "ItemValues" or "SetFields" wins over Items
// (to put a failure in); Clear takes it away.
type Items struct {
	mu sync.Mutex
	// ViewerID and ViewerLogin are the account the answers say asks ("U_me", "me").
	ViewerID, ViewerLogin string
	items                 map[string]*itemState
	sets                  []FieldSet
}

type itemState struct {
	project string
	values  map[string]map[string]any // by the field's id
}

// FieldSet is one field a SetFields asked to set (Value as GitHub keeps it) or to clear
// (Value nil).
type FieldSet struct {
	Project, Item, Field string
	Value                map[string]any
}

// ServeItems answers ItemValues and SetFields from the Items it returns (empty).
func (s *Server) ServeItems() *Items {
	it := &Items{ViewerID: "U_me", ViewerLogin: "me", items: map[string]*itemState{}}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.funcs["ItemValues"] = it.itemValues
	s.funcs["SetFields"] = it.setFields
	return it
}

// Put adds item id to project, without values (or empties the values of one there).
func (it *Items) Put(project, id string) {
	it.mu.Lock()
	defer it.mu.Unlock()
	it.items[id] = &itemState{project: project, values: map[string]map[string]any{}}
}

// Remove takes item id out of its project (GitHub then gives nothing for it).
func (it *Items) Remove(id string) {
	it.mu.Lock()
	defer it.mu.Unlock()
	delete(it.items, id)
}

// Set sets item id's field to value (as GitHub answers it; nil clears it), as if changed
// on GitHub.
func (it *Items) Set(id, field string, value map[string]any) {
	it.mu.Lock()
	defer it.mu.Unlock()
	st, ok := it.items[id]
	if !ok {
		panic("fakegithub: Set of an item not Put: " + id)
	}
	if value == nil {
		delete(st.values, field)
		return
	}
	st.values[field] = maps.Clone(value)
}

// Value is item id's value of field (nil: none).
func (it *Items) Value(id, field string) map[string]any {
	it.mu.Lock()
	defer it.mu.Unlock()
	if st, ok := it.items[id]; ok {
		return maps.Clone(st.values[field])
	}
	return nil
}

// Sets are the fields the SetFields mutations asked, in order.
func (it *Items) Sets() []FieldSet {
	it.mu.Lock()
	defer it.mu.Unlock()
	return slices.Clone(it.sets)
}

func (it *Items) itemValues(q Query) answer {
	it.mu.Lock()
	defer it.mu.Unlock()
	ids, _ := q.Variables["ids"].([]any)
	nodes := make([]any, 0, len(ids))
	for _, raw := range ids {
		id, _ := raw.(string)
		st, ok := it.items[id]
		if !ok {
			nodes = append(nodes, nil)
			continue
		}
		var values []any
		for _, field := range slices.Sorted(maps.Keys(st.values)) {
			v := maps.Clone(st.values[field])
			v["field"] = map[string]any{"id": field}
			values = append(values, v)
		}
		nodes = append(nodes, map[string]any{"id": id, "isArchived": false, "project": map[string]any{"id": st.project},
			"fieldValues": map[string]any{"nodes": values}})
	}
	return it.data(map[string]any{"rateLimit": map[string]any{"remaining": 4999, "resetAt": "2099-01-01T00:00:00Z", "cost": 1}, "nodes": nodes})
}

// alias is an alias of SetFields: s<i> sets, c<i> clears.
var alias = regexp.MustCompile(`(?m)^\s*([sc])(\d+):\s*(update|clear)ProjectV2ItemFieldValue`)

// inputKeys are a ProjectV2FieldValue's keys and the keys of the value GitHub answers.
var inputKeys = map[string]string{"singleSelectOptionId": "optionId", "iterationId": "iterationId", "date": "date", "number": "number", "text": "text"}

func (it *Items) setFields(q Query) answer {
	it.mu.Lock()
	defer it.mu.Unlock()
	data := map[string]any{}
	var errs []any
	for _, m := range alias.FindAllStringSubmatch(q.Query, -1) {
		name, i := m[1]+m[2], m[2]
		str := func(k string) string { s, _ := q.Variables[k+i].(string); return s }
		set := FieldSet{Project: str("p"), Item: str("i"), Field: str("f")}
		if m[1] == "s" {
			in, _ := q.Variables["v"+i].(map[string]any)
			set.Value = map[string]any{}
			for k, v := range in {
				if key, ok := inputKeys[k]; ok {
					set.Value[key] = v
				}
			}
		}
		it.sets = append(it.sets, set)
		st, ok := it.items[set.Item]
		if !ok || st.project != set.Project {
			data[name] = nil
			errs = append(errs, map[string]any{"type": "NOT_FOUND", "path": []any{name},
				"message": fmt.Sprintf("Could not resolve to a node with the global id of '%s'", set.Item)})
			continue
		}
		if set.Value == nil {
			delete(st.values, set.Field)
		} else {
			st.values[set.Field] = maps.Clone(set.Value)
		}
		data[name] = map[string]any{"projectV2Item": map[string]any{"id": set.Item}}
	}
	a := it.data(data)
	if len(errs) > 0 {
		b, _ := json.Marshal(errs)
		a.errors = string(b) // with the data: GitHub answers what it did and what it did not
	}
	return a
}

// data is the answer {"data": d}, with the viewer.
func (it *Items) data(d map[string]any) answer {
	d["viewer"] = map[string]any{"id": it.ViewerID, "login": it.ViewerLogin}
	b, err := json.Marshal(d)
	if err != nil {
		panic("fakegithub: " + err.Error())
	}
	return answer{data: string(b), status: http.StatusOK}
}

package model

import (
	"errors"
	"testing"
)

// Issue #107 attack: escapes of the allow list in paths, queries and bodies.
func TestCheckAsanaPathAttack(t *testing.T) {
	refuse := []string{
		"/tasks/gh%3aPVTI_x", "/tasks/gh%3APVTI_x", "/tasks/gh%253APVTI_x", "/tasks/PVTI%5Fx",
		"/tasks/%50VTI_x", "/tasks/1%00", "/tasks/1%0a", "/tasks/1 /stories", "/tasks/1\\2",
		"/tasks?project=1,gh:PVTI_x", "/tasks?project=1,,PVTI_x", "/tasks?project=%50VTI_x",
		"/tasks?project=1&project=PVTI_x", "/tasks?project[]=PVTI_x", "/tasks?assignee=ME",
		"/tasks?project=1%2CPR_kwDOx", "/tasks?completed_since=PVTI_x", "/tasks?opt_fields=name&x=PVTI_x",
		"/tasks?PVTI_x=1" + "&project=gh:a", "/tasks?project=MDU6SXNzdWUxMjM0NTY3ODk=",
		"https://app.asana.com/api/1.0/tasks/PVTI_x", "https://app.asana.com/api/1.0/tasks?parent=gh:1",
		"/tasks/1;gh:x",
	}
	for _, u := range refuse {
		if err := CheckAsanaPath(u); !errors.Is(err, ErrNotAsanaGID) {
			t.Errorf("CheckAsanaPath(%q) = %v, want refused", u, err)
		}
	}
	allow := []string{
		"/tasks/1?opt_fields=name,due_on,custom_fields.enum_value.name,memberships.section.name",
		"/tasks?modified_since=2026-12-02T09:00:00%2B09:00&limit=100",
		"/tasks?completed_since=2026-12-02T09:00:00.123456789Z",
		"/workspaces/1/tasks/search?text=PVTI_x+gh:y&completed=false&sort_by=modified_at&limit=20",
		"/workspaces/1/typeahead?resource_type=project&query=PVTI_x&count=5",
		"/events?resource=1&sync=abc:def:3",
		"/workspaces/1/tasks/custom_id/ENG-123", "/workspaces/1/tasks/custom_id/Eng-7",
		"/tasks?offset=eyJ0eXAi.Oi/J+K1QiL==",
		"/task_templates?project=1&limit=100", "/projects?workspace=1&archived=false&limit=100",
		"/users/me/favorites?resource_type=project&workspace=1",
		"/users/me/notifications?workspace=1&limit=50",
		"/goals?supported_goal=1&workspace=1&owner=me",
		"/tasks?due_on=2026-12-02&assignee=me&workspace=1",
	}
	for _, u := range allow {
		if err := CheckAsanaPath(u); err != nil {
			t.Errorf("CheckAsanaPath(%q) = %v, want allowed", u, err)
		}
	}
}

func TestCheckAsanaBodyAttack(t *testing.T) {
	refuse := []string{
		`{"data":{"parent":"PVTI_x"}}`,
		`{"data":{"projects":["1","gh:PVTI_x"]}}`,
		`{"data":{"memberships":[{"project":"1","section":"PR_kwDOx"}]}}`,
		`{"data":{"memberships":[{"project":{"gid":"gh:x"}}]}}`,
		`{"data":{"followers":"1,PVTI_x"}}`,
		`{"data":{"custom_fields":{"PVTI_x":"1"}}}`,
		`{"data":{"custom_fields":{"1":["2","gh:PVTI_x"]}}}`,
		`{"data":{"custom_fields":{"1":{"id":"PVTI_x"}}}}`,
		`{"data":{"custom_fields":["PVTI_x"]}}`,
		`{"data":{"actions":[{"method":"post","relative_path":"/tasks/PVTI_x/addTag","data":{"tag":"1"}}]}}`,
		`{"data":{"actions":[{"method":"post","relative_path":"/tasks/1/addTag","data":{"tag":"gh:x"}}]}}`,
		`{"data":{"actions":[{"relative_path":"/tasks/1?x=PVTI_x"}]}}`,
		`{"data":{"insert_after":"MDU6abc="}}`,
		`{"data":{"assignee":"ME"}}`,
		`{"data":{"nested":{"deep":{"x":["a",{"y":"DESK:abc"}]}}}}`,
		`{"data":{"parent":"1"}} trailing`,
		`not json`,
	}
	for _, b := range refuse {
		if err := CheckAsanaBody([]byte(b)); !errors.Is(err, ErrNotAsanaGID) {
			t.Errorf("CheckAsanaBody(%s) = %v, want refused", b, err)
		}
	}
	allow := []string{
		`{"data":{"name":"gh:PVTI_x","notes":"desk:1 PR_kw","text":"gh:x","title":"PVTI_x","description":"MDU6","html_notes":"<body>desk:1</body>","html_text":"<body>gh:</body>","html_foo":"x"}}`,
		`{"data":{"due_on":"2026-12-02","due_at":"2026-12-02T09:00:00.000Z","start_on":"2026-12-01","completed":true,"assignee":"me","resource_subtype":"default_task"}}`,
		`{"data":{"custom_fields":{"1":"PVTI_x free text","2":123,"3":null,"4":["5","6"],"7":{"date":"2026-12-02"}}}}`,
		`{"data":{"color":"dark-pink","status_type":"on_track","approval_status":"pending"}}`,
		`{"data":{"actions":[{"method":"post","relative_path":"/tasks/1/addTag","data":{"tag":"2"},"options":{"fields":["name","PVTI"]}}]}}`,
		`{"data":{"duration_minutes":30,"entered_on":"2026-12-02","insert_before":null}}`,
		``,
	}
	for _, b := range allow {
		if err := CheckAsanaBody([]byte(b)); err != nil {
			t.Errorf("CheckAsanaBody(%s) = %v, want allowed", b, err)
		}
	}
}

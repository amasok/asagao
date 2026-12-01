package model

import (
	"errors"
	"testing"
)

func TestCheckAsanaPath(t *testing.T) {
	for _, tc := range []struct {
		url    string
		refuse bool
	}{
		{"https://app.asana.com/api/1.0/tasks/123", false},
		{"/tasks/123/addProject", false},
		{"/users/me/notifications/markRead", false},
		{"/tasks/p1/time_tracking_entries", false}, // the fakes of the tests
		{"https://app.asana.com/api/1.0/tasks?project=123&opt_fields=name,memberships.project.name", false},
		{"/projects/1/tasks?completed_since=now&limit=100&offset=eyJ0eXAiOiJKV1QiLCJhbGciOiJIUzI1NiJ9", false},
		{"/tasks?modified_since=2026-12-02T09:00:00.000Z&assignee=me&workspace=1", false},
		{"/events?resource=1&sync=de4774f6915eae04714ca93bb2f5ee81:3", false},
		{"/projects/1/addMembers?members=1,2", false},
		{"/workspaces/1/tasks/custom_id/ENG-123", false}, // a custom ID
		{"/workspaces/1/tasks/custom_id/eng-1", false},
		{"/workspaces/1/tasks/custom_id/PVTI_x", true},
		{"/workspaces/1/tasks/custom_id/ENG-1x", true},
		{"/workspaces/1/tasks/custom_id/gh:ENG-1", true},
		{"/workspaces/1/tasks/ENG-123", true}, // only after custom_id
		{"/tasks/pVTI_lADOABCD", true},        // a lower-case first letter does not make it Asana's
		{"/tasks/addProjectX", true},
		{"/tasks/add_Project", true},
		// what the user typed is not a gid: any id may be a word of a search
		{"https://app.asana.com/api/1.0/workspaces/1/tasks/search?text=desk:+the+word+gh:PVTI_x", false},
		{"https://app.asana.com/api/1.0/workspaces/1/typeahead?query=desk:", false},

		// local-only (Issue #99)
		{"https://app.asana.com/api/1.0/tasks/desk:0123456789abcdef", true},
		{"/tasks/desk%3A0123456789abcdef/stories", true},
		{"https://app.asana.com/api/1.0/tasks?project=desk:0123456789abcdef", true},
		{"https://app.asana.com/api/1.0/tasks?project=DESK%3A0123456789abcdef&limit=100", true},
		{"https://app.asana.com/api/1.0/task_templates?project=+desk:0123456789abcdef", true},
		// an id of another service, with or without its prefix (Issue #107)
		{"/tasks/gh:PVTI_lADOABCD1234", true},
		{"/tasks/gh%3APVTI_lADOABCD1234/stories", true},
		{"/tasks/PVTI_lADOABCD1234", true},
		{"/tasks/PR_kwDOABCD1234/addProject", true},
		{"/tasks/MDU6SXNzdWUxMjM0NTY3ODk=", true},
		{"/tasks?project=gh:PVTI_lADOABCD1234", true},
		{"/tasks?project=PVTI_lADOABCD1234", true},
		{"/tasks?parent=1&section=PVTI_lADOABCD1234", true},
		{"/projects/1/addMembers?members=1,PVTI_x", true},
		{"/tasks?project=jira:ABC-1", true}, // a prefix nobody knows
		{"/tasks?project=local:0123456789abcdef", true},
		{"/tasks/local:0123456789abcdef", true},
		{"/tasks/1/../2", true},
		{"/tasks/1%2F..%2F2", true},
		{"/tasks/%zz", true},
		{"/tasks?project=%zz", true},
		{"/tasks?project=1;2", true},
	} {
		err := CheckAsanaPath(tc.url)
		if got := errors.Is(err, ErrNotAsanaGID); got != tc.refuse {
			t.Errorf("CheckAsanaPath(%q) = %v, want refused %v", tc.url, err, tc.refuse)
		}
		if err != nil && !errors.Is(err, ErrNotAsanaGID) {
			t.Errorf("CheckAsanaPath(%q) = %v, not ErrNotAsanaGID", tc.url, err)
		}
	}
}

func TestCheckAsanaBody(t *testing.T) {
	for _, tc := range []struct {
		name   string
		body   string
		refuse bool
	}{
		{"none", ``, false},
		{"a task's changes", `{"data":{"name":"desk:1 gh:PVTI_x","notes":"PVTI_x","html_notes":"<body>gh:PVTI_x</body>",
			"due_at":"2026-12-02T09:00:00+09:00","start_on":"2026-12-01","completed":true,"assignee":"me","resource_subtype":"default_task",
			"projects":["1","2"],"memberships":[{"project":"1","section":"2"}],"followers":["p1"],"tags":[],"parent":null,"approval_status":"changes_requested"}}`, false},
		{"custom fields", `{"data":{"custom_fields":{"1":"PVTI_x is text","2":"3","4":["5","6"],"7":12.5,"8":{"date":"2026-12-02"},"9":null}}}`, false},
		{"a comment", `{"data":{"text":"gh:PVTI_x","html_text":"<body>desk:1</body>","is_pinned":false}}`, false},
		{"a status", `{"data":{"parent":"1","status_type":"on_track","title":"desk:1","text":"gh:x"}}`, false},
		{"a project", `{"data":{"name":"x","color":"dark-pink","default_view":"list","team":"1","workspace":"2"}}`, false},
		{"members", `{"data":{"members":"1,2"}}`, false},
		{"duplicate", `{"data":{"name":"x","include":"notes,assignee,subtasks"}}`, false},
		{"a batch", `{"data":{"actions":[{"method":"get","relative_path":"/tasks/1/subtasks","options":{"fields":["name","memberships.project.name"],"limit":100}}]}}`, false},
		{"notifications", `{"data":{"workspace":"1","notification_gids":["2","3"]}}`, false},

		{"a desk parent", `{"data":{"name":"x","parent":"desk:0123456789abcdef"}}`, true},
		{"a github parent", `{"data":{"name":"x","parent":"gh:PVTI_lADOABCD1234"}}`, true},
		{"a bare github project", `{"data":{"projects":["1","PVTI_lADOABCD1234"]}}`, true},
		{"a github membership", `{"data":{"memberships":[{"project":"1","section":"gh:PVTI_x"}]}}`, true},
		{"a github assignee", `{"data":{"assignee":"MDQ6VXNlcjE="}}`, true},
		{"a github dependency", `{"data":{"dependencies":["PR_kwDOABCD1234"]}}`, true},
		{"github members", `{"data":{"members":"1,PVTI_x"}}`, true},
		{"a local parent", `{"data":{"parent":"local:0123456789abcdef"}}`, true},
		{"a custom field key", `{"data":{"custom_fields":{"gh:PVTI_x":"1"}}}`, true},
		{"a custom field option", `{"data":{"custom_fields":{"1":["2","gh:PVTI_x"]}}}`, true},
		{"a batch path", `{"data":{"actions":[{"method":"get","relative_path":"/tasks/gh:PVTI_x"}]}}`, true},
		{"a batch query", `{"data":{"actions":[{"method":"get","relative_path":"/tasks?project=PVTI_x"}]}}`, true},
		{"a batch's data", `{"data":{"actions":[{"method":"post","relative_path":"/tasks/1/addProject","data":{"project":"desk:1"}}]}}`, true},
		{"a path in a value", `{"data":{"parent":"1/../2"}}`, true},
		{"not JSON", `{"data":`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckAsanaBody([]byte(tc.body))
			if got := errors.Is(err, ErrNotAsanaGID); got != tc.refuse {
				t.Errorf("CheckAsanaBody = %v, want refused %v", err, tc.refuse)
			}
		})
	}
}

func TestValue(t *testing.T) {
	for _, tc := range []struct {
		s    string
		want bool
	}{
		{"", true}, {"1201234567890", true}, {"p1", true}, {"me", true}, {"true", true},
		{"on_track", true}, {"dark-pink", true}, {"2026-12-02", true},
		{"2026-12-02T09:00:00Z", true}, {"2026-12-02T09:00:00.123+09:00", true},
		{"desk:1", false}, {"gh:1", false}, {"local:1", false}, {"PVTI_x", false},
		{"MDU6SXNzdWUx", false}, {"a b", false}, {"1/2", false}, {"-1", false}, {"x.y", false},
	} {
		if got := Value(tc.s); got != tc.want {
			t.Errorf("Value(%q) = %v, want %v", tc.s, got, tc.want)
		}
	}
}

func TestForeignID(t *testing.T) {
	for _, tc := range []struct {
		s    string
		want bool
	}{
		{"desk:1", true}, {"gh:PVTI_x", true}, {"local:1", true}, {"jira:ABC-1", true}, {"GH:x", true},
		{"PVTI_lADOABCD", true}, {"PR_kwDOABCD", true}, {"I_kwDO-ab_c", true},
		{"", false}, {"1201234567890", false}, {"me", false}, {"JPY", false}, {"a@example.com", false},
		{"https://example.com/hook", false}, {"mailto:a@example.com", false}, {"件", false},
		{"2026-12-02T09:00:00Z", false}, {"default_task", false}, {"High", false}, {"_x", false}, {"A_", false},
	} {
		if got := ForeignID(tc.s); got != tc.want {
			t.Errorf("ForeignID(%q) = %v, want %v", tc.s, got, tc.want)
		}
	}
}

func TestCheckRawRequest(t *testing.T) {
	for _, tc := range []struct {
		url, body string
		refuse    bool
	}{
		{"/users/a@example.com", ``, false},
		{"/workspaces/1/tasks/search?custom_fields.1.value=High&assignee.any=a@example.com", ``, false},
		{"/custom_fields", `{"data":{"currency_code":"JPY","custom_label":"件","name":"desk:1"}}`, false},
		{"/tasks", `not JSON`, false},
		{"/tasks/desk:1", ``, true},
		{"/tasks/desk%3A1", ``, true},
		{"/tasks?parent=PVTI_x", ``, true},
		{"/tasks", `{"data":{"memberships":[{"project":"gh:PVT_x"}]}}`, true},
		{"/tasks", `{"data":{"custom_fields":{"gh:x":"1"}}}`, true},
		{"/tasks", `{"data":{"custom_fields":{"1":["2","PVTI_x"]}}}`, true},
		{"/batch", `{"data":{"actions":[{"relative_path":"/tasks?project=desk:1"}]}}`, true},
	} {
		err := CheckRawRequest(tc.url, []byte(tc.body))
		if got := errors.Is(err, ErrNotAsanaGID); got != tc.refuse {
			t.Errorf("CheckRawRequest(%q, %s) = %v, want refused %v", tc.url, tc.body, err, tc.refuse)
		}
	}
}

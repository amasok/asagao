package model

import (
	"errors"
	"testing"
)

func TestCheckNoDeskPath(t *testing.T) {
	for _, tc := range []struct {
		url  string
		desk bool
	}{
		{"https://app.asana.com/api/1.0/tasks/123", false},
		{"https://app.asana.com/api/1.0/tasks/desk:0123456789abcdef", true},
		{"/tasks/desk%3A0123456789abcdef/stories", true},
		{"https://app.asana.com/api/1.0/tasks?project=desk:0123456789abcdef", true},
		{"https://app.asana.com/api/1.0/tasks?project=DESK%3A0123456789abcdef&limit=100", true},
		{"https://app.asana.com/api/1.0/task_templates?project=+desk:0123456789abcdef", true},
		{"https://app.asana.com/api/1.0/tasks?project=123&opt_fields=name", false},
		// what the user typed is not a gid: "desk:" may be a word of a search
		{"https://app.asana.com/api/1.0/workspaces/1/tasks/search?text=desk:+the+word", false},
		{"https://app.asana.com/api/1.0/workspaces/1/typeahead?query=desk:", false},
	} {
		err := CheckNoDeskPath(tc.url)
		if got := errors.Is(err, ErrDeskGID); got != tc.desk {
			t.Errorf("CheckNoDeskPath(%q) = %v, want desk %v", tc.url, err, tc.desk)
		}
	}
}

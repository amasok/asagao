package model

import (
	"errors"
	"testing"
)

// Issue #107 attack: the lenient rules of `asagao api` and the strict camelWord.
func TestCheckRawRequestAttack(t *testing.T) {
	refuse := []struct{ url, body string }{
		{"/tasks/desk:0123456789abcdef", ""},
		{"/tasks/gh%3aPVTI_x", ""},
		{"/tasks?project=gh:PVTI_x", ""},
		{"/tasks?project=1,PVTI_x", ""},
		{"/tasks/PR_kwDOABC", ""},
		{"/tasks", `{"data":{"parent":"PVTI_x"}}`},
		{"/tasks", `{"data":{"projects":["1","desk:abc"]}}`},
		{"/tasks", `{"data":{"custom_fields":{"gh:x":"1"}}}`},
		{"/tasks", `{"data":{"memberships":[{"section":"local:abc"}]}}`},
		{"/tasks", `{"data":{"actions":[{"relative_path":"/tasks/desk:1"}]}}`},
		{"/tasks/local:0123456789abcdef", ""},
		{"/tasks", `{"data":{"parent":"DESK:abc"}}`},
	}
	for _, tc := range refuse {
		if err := CheckRawRequest(tc.url, []byte(tc.body)); !errors.Is(err, ErrNotAsanaGID) {
			t.Errorf("CheckRawRequest(%q, %s) = %v, want refused", tc.url, tc.body, err)
		}
	}
	allow := []struct{ url, body string }{
		{"/users/me/x?email=a@b.co", `{"data":{"email":"taro@example.com","currency_code":"JPY","label":"進行中","url":"https://example.com/a?b=c:d"}}`},
		{"/tasks", `{"data":{"name":"desk:1","notes":"PVTI_x","due_on":"2026-12-02","homepage":"mailto:a@b.co"}}`},
		{"/workspaces/1/tasks/search?text=desk:x&due_on.before=2026-12-02", ``},
		{"/tasks/1", `plain text not json`},
		{"/tasks?opt_fields=name,memberships.project.name&limit=5", ``},
		{"/tasks", `{"data":{"note":"メモ: これ","time":"10:30","ratio":"1:2"}}`},
	}
	for _, tc := range allow {
		if err := CheckRawRequest(tc.url, []byte(tc.body)); err != nil {
			t.Errorf("CheckRawRequest(%q, %s) = %v, want allowed", tc.url, tc.body, err)
		}
	}
}

// A "//" after the prefix is only a URL when the scheme is one: desk:// and gh:// are not.
func TestForeignIDSchemeAttack(t *testing.T) {
	for _, s := range []string{"desk://abc", "gh://PVTI_x", "local://abc", "DESK://abc"} {
		if !ForeignID(s) {
			t.Errorf("ForeignID(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"https://x.co/a", "http://x.co", "mailto:a@b.co", "1", "me", "JPY", "日本語", "ENG-123", ""} {
		if ForeignID(s) {
			t.Errorf("ForeignID(%q) = true, want false", s)
		}
	}
}

func TestCamelWordAttack(t *testing.T) {
	for _, s := range []string{"addProject", "markRead", "addCustomFieldSetting", "tasks", "me"} {
		if !camelWord(s) {
			t.Errorf("camelWord(%q) = false", s)
		}
	}
	for _, s := range []string{"", "PVTI", "PVTI_x", "addPR", "gh:x", "a_b", "a1", "Task", "addProject_", "x-y", "tasks.1"} {
		if camelWord(s) {
			t.Errorf("camelWord(%q) = true", s)
		}
	}
	for _, u := range []string{"/tasks/1/addPR", "/tasks/aBC", "/projects/1/addMembersX1"} {
		if err := CheckAsanaPath(u); !errors.Is(err, ErrNotAsanaGID) {
			t.Errorf("CheckAsanaPath(%q) = %v", u, err)
		}
	}
}

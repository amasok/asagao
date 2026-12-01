package asana

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
)

// Issue #107: an id that is not Asana's (GitHub's, with its "gh:" prefix or without it; a
// local-only one) never reaches Asana, in the path, the query or the body of a request,
// through any of the client's calls: the client refuses it before sending anything.
func TestClientSendsOnlyAsanaGIDs(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.String())
		mu.Unlock()
		http.NotFound(w, r)
	})
	ctx := context.Background()
	for _, id := range []string{"gh:PVTI_lADOABCD1234", "PVTI_lADOABCD1234", "PR_kwDOABCD1234", "desk:0123456789abcdef", "local:0123456789abcdef"} {
		calls := map[string]func() error{
			"TaskDetail (path)": func() error { _, err := c.TaskDetail(ctx, id); return err },
			"Tasks (query)": func() error {
				_, err := c.Tasks(ctx, model.TaskQuery{Project: id})
				return err
			},
			"Tasks (assignee query)": func() error {
				_, err := c.Tasks(ctx, model.TaskQuery{Assignee: "me", Workspace: id})
				return err
			},
			"UpdateTask (path)": func() error {
				_, err := c.UpdateTask(ctx, id, map[string]any{"name": "x"})
				return err
			},
			"UpdateTask (body)": func() error {
				_, err := c.UpdateTask(ctx, "1", map[string]any{"assignee": id})
				return err
			},
			"CreateTask (body)": func() error {
				_, err := c.CreateTask(ctx, map[string]any{"name": "x", "workspace": "1", "projects": []string{"2", id}})
				return err
			},
			"CreateTask (membership)": func() error {
				_, err := c.CreateTask(ctx, map[string]any{"name": "x", "memberships": []map[string]any{{"project": "2", "section": id}}})
				return err
			},
			"CreateTask (custom field)": func() error {
				_, err := c.CreateTask(ctx, map[string]any{"name": "x", "custom_fields": map[string]any{id: "1"}})
				return err
			},
			"CreateSubtask (path)": func() error {
				_, err := c.CreateSubtask(ctx, id, map[string]any{"name": "x"})
				return err
			},
			"AddProject (body)":       func() error { return c.AddProject(ctx, "1", id, "") },
			"AddProject (section)":    func() error { return c.AddProject(ctx, "1", "2", id) },
			"AddFollowers (body)":     func() error { return c.AddFollowers(ctx, "1", []string{"2", id}) },
			"AddDependencies (body)":  func() error { return c.AddDependencies(ctx, "1", []string{id}) },
			"AddMembers (body)":       func() error { _, err := c.AddMembers(ctx, "1", []string{"2", id}); return err },
			"UploadAttachment (form)": func() error { _, err := c.UploadAttachment(ctx, id, "a.txt", []byte("x")); return err },
			"Batch (path)": func() error {
				_, err := c.Batch(ctx, []model.BatchWrite{{Kind: model.BatchKindAddTag, TaskGID: id, TagGID: "2"}})
				return err
			},
			"Batch (body)": func() error {
				_, err := c.Batch(ctx, []model.BatchWrite{{Kind: model.BatchKindAddTag, TaskGID: "1", TagGID: id}})
				return err
			},
			"Batch (fields)": func() error {
				_, err := c.Batch(ctx, []model.BatchWrite{{Kind: model.BatchKindUpdateTask, TaskGID: "1", Fields: map[string]any{"parent": id}}})
				return err
			},
			"Raw (path)": func() error { _, _, err := c.Raw(ctx, http.MethodGet, "/tasks/"+id, nil); return err },
			"Raw (query)": func() error {
				_, _, err := c.Raw(ctx, http.MethodGet, "/tasks?project="+id, nil)
				return err
			},
			"Raw (body)": func() error {
				_, _, err := c.Raw(ctx, http.MethodPost, "/tasks", []byte(`{"data":{"name":"x","parent":"`+id+`"}}`))
				return err
			},
		}
		for name, call := range calls {
			if err := call(); !errors.Is(err, model.ErrNotAsanaGID) {
				t.Errorf("%s with %q = %v, want ErrNotAsanaGID", name, id, err)
			}
		}
	}
	if len(seen) != 0 {
		t.Errorf("sent to Asana: %v", seen)
	}

	// The same calls with Asana's gids, and the ids in the text, are sent.
	_, _ = c.UpdateTask(ctx, "1", map[string]any{"name": "gh:PVTI_x", "notes": "PVTI_x", "html_notes": "<body>desk:1</body>", "assignee": "me"})
	_, _ = c.CreateTask(ctx, map[string]any{"name": "x", "workspace": "1", "projects": []string{"2"}, "due_at": "2026-12-02T09:00:00Z",
		"custom_fields": map[string]any{"3": "PVTI_x is a text value"}})
	if len(seen) != 2 {
		t.Errorf("sent: %v, want the 2 requests", seen)
	}
}

// `asagao api` (Raw) sends what the user wrote: values Asana takes that are not gids (an
// e-mail, a currency code, a URL, a label in any language) go out; only another place's
// ids are refused (model.CheckRawRequest).
func TestRawSendsWhatTheUserWrote(t *testing.T) {
	var seen []string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.String())
		fmt.Fprint(w, `{"data":{}}`)
	})
	ctx := context.Background()
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/custom_fields", `{"data":{"workspace":"1","name":"金額","resource_subtype":"number","currency_code":"JPY","custom_label":"件"}}`},
		{http.MethodPut, "/tasks/1", `{"data":{"assignee":"a@example.com"}}`},
		{http.MethodGet, "/users/a@example.com", ``},
		{http.MethodPost, "/webhooks", `{"data":{"resource":"1","target":"https://example.com/hook"}}`},
		{http.MethodGet, "/workspaces/1/tasks/search?custom_fields.123.value=High&text=gh:x", ``},
		{http.MethodPost, "/tasks", `not JSON`},
	} {
		if _, _, err := c.Raw(ctx, tc.method, tc.path, []byte(tc.body)); err != nil {
			t.Errorf("%s %s %s: %v", tc.method, tc.path, tc.body, err)
		}
	}
	if len(seen) != 6 {
		t.Errorf("sent: %v", seen)
	}
	seen = nil
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPut, "/tasks/1", `{"data":{"parent":"gh:PVTI_lADOABCD1234"}}`},
		{http.MethodPut, "/tasks/1", `{"data":{"projects":["1","PVTI_lADOABCD1234"]}}`},
		{http.MethodPut, "/tasks/1", `{"data":{"custom_fields":{"desk:1":"x"}}}`},
		{http.MethodGet, "/tasks/I_kwDOABCD1234", ``},
		{http.MethodGet, "/tasks?project=local:0123456789abcdef", ``},
		{http.MethodPost, "/batch", `{"data":{"actions":[{"method":"get","relative_path":"/tasks/gh:x"}]}}`},
	} {
		if _, _, err := c.Raw(ctx, tc.method, tc.path, []byte(tc.body)); !errors.Is(err, model.ErrNotAsanaGID) {
			t.Errorf("%s %s %s: %v, want ErrNotAsanaGID", tc.method, tc.path, tc.body, err)
		}
	}
	if len(seen) != 0 {
		t.Errorf("sent: %v", seen)
	}
}

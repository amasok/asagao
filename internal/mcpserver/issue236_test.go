package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #236: the errors and descriptions an agent reads say what to do next.

// get_task of a gid neither cached nor in Asana says what Asana answered (its 404), not
// only that the cache lacks it.
func TestGetTaskNotFoundSaysWhatAsanaSaid(t *testing.T) {
	st := seed(t)
	srv := fakeasana.New(t)
	srv.Error("GET /tasks/", http.StatusNotFound, "task: Unknown object: 999999999")
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st), Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
		api := asana.NewClient(srv.Client())
		api.BaseURL = srv.URL
		return &sync.Syncer{API: api, Store: st}, nil
	}, nil)})
	msg := toolError(call(t, cs, "get_task", map[string]any{"gid": "999999999"}, nil))
	if !strings.Contains(msg, "見つかりません") || !strings.Contains(msg, "Unknown object") {
		t.Errorf("get_task of an unknown gid: %q", msg)
	}
}

// A gid with a space around it shows the space (quoted).
func TestGetTaskNotFoundQuotesTheGID(t *testing.T) {
	cs := connectEn(t, &Server{app: wire.AgentUseCases(seed(t))})
	msg := toolError(call(t, cs, "get_task", map[string]any{"gid": "t1 ", "offline": true}, nil))
	if !strings.Contains(msg, `"t1 "`) {
		t.Errorf("get_task of a gid with a space: %q", msg)
	}
}

// A section not found lists the project's sections; a name not found says to check the
// name, not the gid.
func TestSectionNotFoundListsTheSections(t *testing.T) {
	cs := connectEn(t, &Server{app: wire.AgentUseCases(seed(t))})
	msg := toolError(call(t, cs, "list_tasks", map[string]any{"project": "p1", "section": "家"}, nil))
	if !strings.Contains(msg, `"家具", "手続き"`) || !strings.Contains(msg, "check the name or gid") {
		t.Errorf("an unknown section: %q", msg)
	}
	msg = toolError(call(t, cs, "list_tasks", map[string]any{"project": "存在しない"}, nil))
	if !strings.Contains(msg, "名前か gid を確かめる") {
		t.Errorf("an unknown project name: %q", msg)
	}
}

// An option an enum field does not have names the options and add_missing_options.
func TestUnknownOptionSaysAddMissingOptions(t *testing.T) {
	cs := connectEn(t, &Server{app: wire.AgentUseCases(seedFields(t))})
	msg := toolError(call(t, cs, "update_task", map[string]any{"gid": "t1", "custom_fields": map[string]any{"優先度": "最高"}}, nil))
	if !strings.Contains(msg, "高, 中") || !strings.Contains(msg, "add_missing_options: true") {
		t.Errorf("an unknown option: %q", msg)
	}
	// with add_missing_options the hint is not given (the option is added instead)
	res := call(t, cs, "update_task", map[string]any{"gid": "t1", "add_missing_options": true, "custom_fields": map[string]any{"優先度": "最高"}}, nil)
	if strings.Contains(toolError(res), "add_missing_options: true") {
		t.Errorf("add_missing_options told to use itself: %q", toolError(res))
	}
}

// The text arguments say how to mention, and a dry run with a bare @name says it mentions
// no one.
func TestMentionHowTo(t *testing.T) {
	st := seed(t)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"add_comment": "text", "update_comment": "text", "create_task": "notes", "update_task": "notes"}
	for _, tool := range tools.Tools {
		arg, ok := want[tool.Name]
		if !ok {
			continue
		}
		delete(want, tool.Name)
		if d := propertyDescription(t, tool, arg); !strings.Contains(d, "[@Name](asana:user:<gid>)") || !strings.Contains(d, "list_users") {
			t.Errorf("%s %s: %q", tool.Name, arg, d)
		}
	}
	if len(want) > 0 {
		t.Errorf("tools not listed: %v", want)
	}

	var out WriteOutput
	call(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "@test 見てください", "dry_run": true}, &out)
	if !strings.Contains(out.Note, "mentions no one") {
		t.Errorf("a bare @name: %q", out.Note)
	}
	call(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "mail a@example.com", "dry_run": true}, &out)
	if strings.Contains(out.Note, "mentions no one") {
		t.Errorf("an email address taken for an @name: %q", out.Note)
	}
	call(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "[@Me](asana:user:me) 見てください", "dry_run": true}, &out)
	if strings.Contains(out.Note, "mentions no one") {
		t.Errorf("a real mention: %q", out.Note)
	}
}

// search_tasks says its own defaults (everyone, open and completed); list_tasks keeps its.
func TestSearchTasksDescribesItsDefaults(t *testing.T) {
	cs := connectEn(t, &Server{app: wire.AgentUseCases(seed(t))})
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		switch tool.Name {
		case "search_tasks":
			if d := propertyDescription(t, tool, "assignee"); strings.Contains(d, "list_tasks") || !strings.Contains(d, `"any" (default`) {
				t.Errorf("search_tasks assignee: %q", d)
			}
			if d := propertyDescription(t, tool, "completion"); strings.Contains(d, "list_tasks") || !strings.Contains(d, `"all" (default`) {
				t.Errorf("search_tasks completion: %q", d)
			}
			if propertyDescription(t, tool, "query") == "" {
				t.Error("search_tasks lost its other arguments")
			}
		case "list_tasks":
			if d := propertyDescription(t, tool, "completion"); !strings.Contains(d, `"open" (default for list_tasks)`) {
				t.Errorf("list_tasks completion: %q", d)
			}
		}
	}
}

func propertyDescription(t *testing.T, tool *mcp.Tool, name string) string {
	t.Helper()
	b, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var sc struct {
		Properties map[string]struct {
			Description string `json:"description"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(b, &sc); err != nil {
		t.Fatal(err)
	}
	return sc.Properties[name].Description
}

// standup follows the server: read-only only when it is.
func TestStandupFollowsReadOnly(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		cs := connect(t, &Server{app: wire.AgentUseCases(seed(t)), ReadOnly: readOnly})
		text, err := getPrompt(t, cs, "standup", nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(text, "This server is read-only"); got != readOnly {
			t.Errorf("read-only %v: standup says read-only %v:\n%s", readOnly, got, text)
		}
	}
}

// A prompt that fails on its arguments is invalid params (-32602), not code 0.
func TestPromptErrorsAreInvalidParams(t *testing.T) {
	cs := connectEn(t, &Server{app: wire.AgentUseCases(seed(t))})
	for _, tc := range []struct {
		name string
		args map[string]string
	}{
		{"standup", map[string]string{"project": "存在しない"}},
		{"ask_task", map[string]string{"task": "", "question": "なに?"}},
		{"ask_task", map[string]string{"task": "nope", "question": "なに?"}},
	} {
		_, err := cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: tc.name, Arguments: tc.args})
		var wire *jsonrpc.Error
		if !errors.As(err, &wire) || wire.Code != jsonrpc.CodeInvalidParams || wire.Message == "" {
			t.Errorf("%s %v: %v (%#v)", tc.name, tc.args, err, wire)
		}
	}
}

// get_local_thread and list_time_entries of a gid that is nowhere are errors, not empty.
func TestUnknownGIDIsAnError(t *testing.T) {
	cs := connectEn(t, &Server{app: wire.AgentUseCases(seed(t))})
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"get_local_thread", map[string]any{"gid": "424242"}},
		{"list_time_entries", map[string]any{"task": "424242"}},
	} {
		if msg := toolError(call(t, cs, tc.tool, tc.args, nil)); !strings.Contains(msg, "見つかりません") {
			t.Errorf("%s of an unknown gid: %q", tc.tool, msg)
		}
	}
	// a cached task with nothing is still an empty result
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"get_local_thread", map[string]any{"gid": "t1"}},
		{"list_time_entries", map[string]any{"task": "t1"}},
	} {
		if res := call(t, cs, tc.tool, tc.args, nil); res.IsError {
			t.Errorf("%s of a cached task: %s", tc.tool, toolError(res))
		}
	}
}

package mcpserver

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/wire"
)

// readSpec is the spec of a tool a test adds that writes nothing.
func readSpec(name string) toolSpec { return toolSpec{Name: name, Group: "core", Kind: kindRead} }

// panicOf is what f panics with ("" when it does not).
func panicOf(f func()) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprint(r)
		}
	}()
	f()
	return ""
}

// A spec that leaves out what the lists are made of, or contradicts itself, is refused
// (Issue #385).
func TestToolSpecCheck(t *testing.T) {
	remote := toolSpec{Name: "x", Group: "core", Kind: kindRemoteWrite, Destructive: hintNo}
	for _, tc := range []struct {
		name string
		edit func(*toolSpec)
		want string
	}{
		{"whole", func(*toolSpec) {}, ""},
		{"no name", func(sp *toolSpec) { sp.Name = "" }, "no name"},
		{"no kind", func(sp *toolSpec) { sp.Kind = kindUnset }, "does not say what it writes"},
		{"unknown kind", func(sp *toolSpec) { sp.Kind = 99 }, "does not say what it writes"},
		{"no group", func(sp *toolSpec) { sp.Group = "" }, "groupOrder"},
		{"unknown group", func(sp *toolSpec) { sp.Group = "cor" }, "groupOrder"},
		{"a write that does not say Destructive", func(sp *toolSpec) { sp.Destructive = hintUnsaid }, "Destructive"},
		{"a remote write that says OpenWorld", func(sp *toolSpec) { sp.OpenWorld = hintNo }, "OpenWorld"},
		{"a remote write with Out", func(sp *toolSpec) { sp.Out = true }, "Out"},
		{"a local write with a Target", func(sp *toolSpec) { sp.Kind, sp.Target = kindLocalWrite, "task" }, "remote write's"},
		{"a local write with DryRun", func(sp *toolSpec) { sp.Kind, sp.DryRun = kindLocalWrite, true }, "remote write's"},
		{"a local write with Direct", func(sp *toolSpec) { sp.Kind, sp.Direct = kindLocalWrite, true }, "remote write's"},
		{"a read that says Destructive", func(sp *toolSpec) { sp.Kind = kindRead }, "Destructive"},
		{"a read with NotWithApproval", func(sp *toolSpec) { sp.Kind, sp.Destructive, sp.NotWithApproval = kindRead, hintUnsaid, true }, "NotWithApproval"},
	} {
		sp := remote
		tc.edit(&sp)
		err := sp.check()
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: %v, want %q", tc.name, err, tc.want)
		}
	}
	if got := panicOf(func() { checkedSpecs([]toolSpec{remote, remote}) }); !strings.Contains(got, "twice") {
		t.Errorf("a name twice: %q", got)
	}
	if got := panicOf(func() { specOf("no_such_tool") }); !strings.Contains(got, "not in toolSpecs") {
		t.Errorf("an unknown name: %q", got)
	}
}

// addTool refuses a tool that does not say what it writes, and one that writes on a
// --read-only server: such a tool is not shown there, whatever New's conditions say.
func TestAddToolRefusesBadSpecs(t *testing.T) {
	add := func(s *Server, sp toolSpec, tool *mcp.Tool) string {
		srv := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, nil)
		return panicOf(func() {
			addTool(s, srv, sp, tool, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, WriteOutput, error) {
				return nil, WriteOutput{}, nil
			})
		})
	}
	if got := add(&Server{}, toolSpec{Name: "x", Group: "core"}, &mcp.Tool{}); !strings.Contains(got, "does not say what it writes") {
		t.Errorf("no kind: %q", got)
	}
	for _, k := range []toolKind{kindLocalWrite, kindRemoteWrite} {
		sp := toolSpec{Name: "x", Group: "core", Kind: k, Destructive: hintNo}
		if got := add(&Server{ReadOnly: true}, sp, &mcp.Tool{}); !strings.Contains(got, "read-only") {
			t.Errorf("kind %d on a read-only server: %q", k, got)
		}
		if got := add(&Server{}, sp, &mcp.Tool{}); got != "" {
			t.Errorf("kind %d: %q", k, got)
		}
	}
	if got := add(&Server{ReadOnly: true}, readSpec("x"), &mcp.Tool{}); got != "" {
		t.Errorf("a read on a read-only server: %q", got)
	}
	if got := add(&Server{}, readSpec("x"), &mcp.Tool{Annotations: &mcp.ToolAnnotations{}}); !strings.Contains(got, "come from its spec") {
		t.Errorf("annotations of its own: %q", got)
	}
	for _, direct := range []bool{false, true} {
		got := panicOf(func() {
			addTool(&Server{}, mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, nil),
				toolSpec{Name: "x", Group: "core", Kind: kindRemoteWrite, Direct: direct, Destructive: hintNo}, &mcp.Tool{},
				func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, struct{ answerNote }, error) {
					return nil, struct{ answerNote }{}, nil
				})
		})
		if strings.Contains(got, "awaitingAnswer") == direct {
			t.Errorf("a remote write (Direct %v) that cannot say it waits for approval: %q", direct, got)
		}
	}
}

// A tool whose name says it writes is not declared a read: --read-only would show it.
func TestToolSpecReadsDoNotSoundLikeWrites(t *testing.T) {
	reads := regexp.MustCompile(`^(list|get|search|run|wait|open)_`)
	for n, sp := range toolSpecs {
		if (sp.Kind == kindRead) != (reads.MatchString(n) || n == "sync_status") {
			t.Errorf("%s: declared kind %d; is it one? (a new verb goes in this test)", n, sp.Kind)
		}
		if (sp.Kind == kindSync) != (n == "sync") {
			t.Errorf("%s: kindSync is sync's alone", n)
		}
	}
}

// A tool whose Target says a kind has an argument its refused line takes the gid from.
func TestToolSpecTargets(t *testing.T) {
	s := &Server{app: wire.AgentUseCases(seedNumeric(t)), ContextDir: t.TempDir()}
	seen := 0
	for tool, err := range connect(t, s).Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		if toolSpecs[tool.Name].Target == "" {
			continue
		}
		seen++
		args := strings.Fields(strings.ReplaceAll(schemaArgs(t, tool.InputSchema), "!", ""))
		if !slices.ContainsFunc(auditTargetKeys, func(k string) bool { return slices.Contains(args, k) }) {
			t.Errorf("%s: none of its arguments %v is in auditTargetKeys", tool.Name, args)
		}
	}
	if seen == 0 {
		t.Error("no tool with a Target listed")
	}
}

// The hook's rules are the specs' own: a rule that allows a remote write always would let
// an agent write Asana unasked.
func TestToolSpecHookRulesOfRemoteWrites(t *testing.T) {
	for n, sp := range toolSpecs {
		if sp.Kind == kindRemoteWrite && sp.Hook != nil && sp.Hook.Always {
			t.Errorf("%s writes to Asana or GitHub, and its Hook allows every call", n)
		}
		if got, ok := LocalOnlyHookRules[n]; ok != (sp.Hook != nil) || ok && fmt.Sprint(got) != fmt.Sprint(*sp.Hook) {
			t.Errorf("%s: LocalOnlyHookRules %+v, its spec %+v", n, got, sp.Hook)
		}
	}
}

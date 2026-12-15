package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

// hookRaw runs the hook with stdin in and returns stdout, stderr and the exit code as main
// gives it.
func hookRaw(t *testing.T, in string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var o, e bytes.Buffer
	a := &app{wiring: testWiring(), baseURL: unreachableAsana(t)}
	cmdIn := bytes.NewBufferString(in)
	root := newRoot(a)
	root.SetIn(cmdIn)
	root.SetOut(&o)
	root.SetErr(&e)
	root.SetArgs(append([]string{"hook", "allow-local-only"}, args...))
	if err := root.ExecuteContext(context.Background()); err != nil {
		code = 1
		e.WriteString("error: " + err.Error() + "\n")
	}
	return o.String(), e.String(), code
}

// A wrong --tool-prefix says nothing on stdout even for the input that is allowed, whatever
// the input is, and whatever the wrong value is made of (Unicode, control, a collision).
func TestHookToolPrefixWrongNeverAllows(t *testing.T) {
	local := map[string]any{"local_only": true}
	wrong := []string{
		"un",                // un + link_pull_request is a tool
		"ａsagao_",           // fullwidth a
		"asagao_\n",         // a newline after a valid value
		"asagao_\x00",       //
		"asagao_ ",          //
		"ASAGAO_",           //
		"asagao-",           //
		"é",                 //
		"a‍",                // zero width joiner
		"abcdefghijklmnopq", // 17
		"١",                 // arabic-indic digit
		"K",                 // kelvin
		"asagao_\r\n",       //
		"asagao_;touch /x",  //
		"$(id)",             //
		"../",               //
		"asagao_\"",         //
		strings.Repeat("a", 4096),
	}
	inputs := []string{
		hookInputJSON(t, "mcp__asana__create_task", local),
		hookInputJSON(t, "mcp__asana__asagao_create_task", local),
		hookInputJSON(t, "mcp__asana__add_local_comment", map[string]any{}),
		"",
		"{",
	}
	for _, v := range wrong {
		for _, form := range [][]string{{"--tool-prefix", v}, {"--tool-prefix=" + v}, {"--server", "asana", "--tool-prefix", v}, {"--tool-prefix", "asagao_", "--tool-prefix", v}} {
			for _, in := range inputs {
				stdout, stderr, code := hookRaw(t, in, form...)
				if stdout != "" {
					t.Errorf("%q %v: stdout %q", v, form, stdout)
				}
				if code != 1 {
					t.Errorf("%q %v: exit %d", v, form, code)
				}
				if strings.Count(stderr, "\n") != 1 {
					t.Errorf("%q %v: stderr is not one line: %q", v, form, stderr)
				}
			}
		}
	}
}

// --server and --tool-prefix together, and the way the flag is given.
func TestHookToolPrefixWithServer(t *testing.T) {
	local := map[string]any{"local_only": true}
	for _, tc := range []struct {
		name  string
		tool  string
		args  []string
		allow bool
	}{
		{"equal sign", "mcp__asana__asagao_create_task", []string{"--tool-prefix=asagao_"}, true},
		{"the last one wins", "mcp__asana__asagao_create_task", []string{"--tool-prefix", "zz_", "--tool-prefix", "asagao_"}, true},
		{"the last one wins, the other way", "mcp__asana__asagao_create_task", []string{"--tool-prefix", "asagao_", "--tool-prefix", "zz_"}, false},
		{"prefix reset to empty", "mcp__asana__create_task", []string{"--tool-prefix", "asagao_", "--tool-prefix", ""}, true},
		{"server and prefix glued into the server", "mcp__asana__asagao_create_task", []string{"--server", "asana__asagao_"}, false},
		{"server holds the prefix, name as the server", "mcp__asana__asagao_create_task", []string{"--server", "asana__asagao_", "--tool-prefix", "asagao_"}, false},
		{"empty server is the default", "mcp__asana__asagao_create_task", []string{"--server", "", "--tool-prefix", "asagao_"}, true},
		{"another server", "mcp__work__asagao_create_task", []string{"--server", "asana", "--tool-prefix", "asagao_"}, false},
		{"upper server", "mcp__ASANA__asagao_create_task", []string{"--tool-prefix", "asagao_"}, false},
		{"prefix twice in the name", "mcp__asana__asagao_asagao_create_task", []string{"--tool-prefix", "asagao_"}, false},
		{"fullwidth in the name", "mcp__asana__ａsagao_create_task", []string{"--tool-prefix", "asagao_"}, false},
		{"trailing newline in the name", "mcp__asana__asagao_create_task\n", []string{"--tool-prefix", "asagao_"}, false},
		{"the bare name of a prefix that is its head", "mcp__asana__update_task", []string{"--tool-prefix", "update_"}, false},
	} {
		stdout, stderr, code := hookRaw(t, hookInputJSON(t, tc.tool, local), tc.args...)
		if code != 0 || stderr != "" {
			t.Errorf("%s: exit %d, stderr %q", tc.name, code, stderr)
		}
		if (stdout != "") != tc.allow {
			t.Errorf("%s: stdout %q, want allow=%v", tc.name, stdout, tc.allow)
		}
	}
	// an input with a key twice is not allowed with a prefix either
	dup := `{"tool_name":"mcp__asana__asagao_create_task","tool_input":{"local_only":true,"local_only":false}}`
	if out, _, _ := hookRaw(t, dup, "--tool-prefix", "asagao_"); out != "" {
		t.Errorf("duplicate keys: %q", out)
	}
	// the name of a tool key given twice
	dup = `{"tool_name":"mcp__asana__create_task","tool_name":"mcp__asana__asagao_create_task","tool_input":{"local_only":true}}`
	if out, _, _ := hookRaw(t, dup, "--tool-prefix", "asagao_"); out != "" {
		t.Errorf("duplicate tool_name: %q", out)
	}
}

// A wrong --tool-prefix of `asagao mcp` stops it before the store is opened, as main runs
// it: exit code 1, nothing on stdout, one line on stderr.
func TestMCPToolPrefixRefusedExitAndStderr(t *testing.T) {
	writeCLIEnv(t)
	for _, v := range []string{"un", "Asagao_", "asagao_\n", "ａ", "abcdefghij0123456", " "} {
		opened := false
		w := testWiring()
		w.OpenStore = func(context.Context, string) (*Local, error) {
			opened = true
			return nil, errors.New("the store is opened")
		}
		var stdout, stderr bytes.Buffer
		code := run(w, []string{"mcp", "--tool-prefix", v}, &stdout, &stderr)
		if code != 1 || stdout.Len() != 0 || strings.Count(stderr.String(), "\n") != 1 || !strings.Contains(stderr.String(), "--tool-prefix") {
			t.Errorf("%q: exit %d, stdout %q, stderr %q", v, code, stdout.String(), stderr.String())
		}
		if opened {
			t.Errorf("%q: the store was opened", v)
		}
	}
}

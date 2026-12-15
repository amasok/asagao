package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A wrong --tool-prefix is refused before the store is opened (Issue #258, design.md 1):
// nothing of the store is touched on a value that stops it.
func TestMCPToolPrefixRefusedBeforeStore(t *testing.T) {
	writeCLIEnv(t)
	for _, v := range []string{"Asagao-", "un", "abcdefghij0123456"} {
		opened := false
		w := testWiring()
		w.OpenStore = func(context.Context, string) (*Local, error) {
			opened = true
			return nil, errors.New("the store is opened")
		}
		cmd := newRoot(&app{wiring: w, baseURL: unreachableAsana(t)})
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs([]string{"mcp", "--tool-prefix", v})
		err := cmd.ExecuteContext(context.Background())
		if err == nil || !strings.Contains(err.Error(), "--tool-prefix") {
			t.Errorf("%q: %v\n%s", v, err, out.String())
		}
		if opened {
			t.Errorf("%q: the store was opened before --tool-prefix was refused", v)
		}
	}
}

// runMCPStderr runs `asagao mcp <args>` over pipes in place of stdin and stdout, lists its
// tools once, stops it, and returns the tool names and what it wrote to stderr.
func runMCPStderr(t *testing.T, args ...string) (tools []string, stderr string) {
	t.Helper()
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = inR, outW
	defer func() {
		os.Stdin, os.Stdout = oldIn, oldOut
		inR.Close()
		outR.Close()
		outW.Close()
	}()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var errOut bytes.Buffer
	cmd := newTestRoot(unreachableAsana(t))
	cmd.SetErr(&errOut)
	cmd.SetArgs(append([]string{"mcp"}, args...))
	done := make(chan error, 1)
	go func() { done <- cmd.ExecuteContext(ctx) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).
		Connect(ctx, &mcp.IOTransport{Reader: outR, Writer: inW}, nil)
	if err != nil {
		cancel()
		inW.Close()
		<-done
		t.Fatal(err)
	}
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		tools = append(tools, tool.Name)
	}
	cs.Close()
	cancel()
	inW.Close()
	<-done
	return tools, errOut.String() // (read after the command ended)
}

// With --tool-prefix, asagao mcp says once on stderr that the names changed and that
// Claude Code's rules (deny included) and the hook need rewriting (design.md 1, 4.3).
func TestMCPToolPrefixNoticeOnStderr(t *testing.T) {
	writeCLIEnv(t)
	t.Setenv("ASAGAO_LANG", "en")
	tools, stderr := runMCPStderr(t, "--tool-prefix", "asagao_")
	if len(tools) == 0 || !strings.HasPrefix(tools[0], "asagao_") {
		t.Errorf("tools: %v", tools)
	}
	lines := 0
	for _, l := range strings.Split(stderr, "\n") {
		if strings.Contains(l, "--tool-prefix") {
			lines++
			for _, want := range []string{"asagao_add_comment", "deny", "asagao hook allow-local-only"} {
				if !strings.Contains(l, want) {
					t.Errorf("the line lacks %q: %s", want, l)
				}
			}
		}
	}
	if lines != 1 {
		t.Errorf("want one line on --tool-prefix, stderr:\n%s", stderr)
	}

	_, stderr = runMCPStderr(t)
	if strings.Contains(stderr, "--tool-prefix") {
		t.Errorf("said without --tool-prefix:\n%s", stderr)
	}
}

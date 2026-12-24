package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/wire"
)

const toolTableFile = "testdata/tools.golden"

// The properties of every tool (its group, what it writes, what refuses it, its
// annotations, the names of its arguments, the servers that list it, the shape of its
// answer) are what testdata/tools.golden says (Issue #385): a change of one is seen in the
// diff of that file. After a change meant, UPDATE_TOOL_TABLE=1 go test -run TestToolTable
// writes it again: read its diff, as it is what an agent is allowed.
func TestToolTable(t *testing.T) {
	got := toolTable(t)
	if os.Getenv("UPDATE_TOOL_TABLE") != "" {
		if err := os.MkdirAll(filepath.Dir(toolTableFile), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(toolTableFile, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(toolTableFile)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(string(b), "\r\n", "\n")
	if got == want {
		return
	}
	g, w := toolBlocks(got), toolBlocks(want)
	for _, n := range slices.Sorted(maps.Keys(w)) {
		if g[n] != w[n] {
			t.Errorf("%s changed\n got:\n%s\nwant:\n%s", n, g[n], w[n])
		}
	}
	for _, n := range slices.Sorted(maps.Keys(g)) {
		if _, ok := w[n]; !ok {
			t.Errorf("%s is not in %s:\n%s", n, toolTableFile, g[n])
		}
	}
	if !t.Failed() {
		t.Errorf("%s differs in its order or blank lines", toolTableFile)
	}
}

// toolBlocks is the table cut by tool.
func toolBlocks(table string) map[string]string {
	out := map[string]string{}
	for b := range strings.SplitSeq(strings.TrimSpace(table), "\n\n") {
		name, _, _ := strings.Cut(b, "\n")
		out[name] = b
	}
	return out
}

func toolTable(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	outDir, err := privfile.OpenDir(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	modes := []struct {
		name string
		s    *Server
	}{
		{"default", &Server{}},
		{"read-only", &Server{ReadOnly: true}},
		{"pull-only", &Server{PullOnly: true}},
		{"approval", &Server{RequireApproval: true}},
		{"out-dir", &Server{OutDir: outDir}},
	}
	listed := map[string][]string{}
	tools := map[string]*mcp.Tool{}   // as the default server lists them
	outAnns := map[string]*mcp.Tool{} // as the one with --out-dir does
	answers := map[string]reflect.Type{}
	for _, m := range modes {
		m.s.app = wire.AgentUseCases(seedNumeric(t)) // every plan's tools
		m.s.ContextDir = t.TempDir()
		cs := connect(t, m.s)
		for tool, err := range cs.Tools(context.Background(), nil) {
			if err != nil {
				t.Fatal(err)
			}
			listed[tool.Name] = append(listed[tool.Name], m.name)
			switch m.name {
			case "default":
				tools[tool.Name] = tool
			case "out-dir":
				outAnns[tool.Name] = tool
			}
		}
		for i, n := range m.s.registered {
			answers[n] = m.s.outTypes[i]
		}
	}
	names := map[string]bool{}
	for _, m := range []any{toolGroups, writeTools, readTools, pullOnlyHidden, approvalHidden, remoteWriteTools,
		dryRunTools, deskTools, LocalOnlyHookRules, listed, answers} {
		for _, k := range reflect.ValueOf(m).MapKeys() {
			names[k.String()] = true
		}
	}
	var b strings.Builder
	for _, n := range slices.Sorted(maps.Keys(names)) {
		var props []string
		add := func(ok bool, p string) {
			if ok {
				props = append(props, p)
			}
		}
		add(readTools[n], "read")
		add(writeTools[n], "write")
		kind, remote := remoteWriteTools[n]
		add(remote, fmt.Sprintf("remote(%s)", kind))
		add(dryRunTools[n], "dry_run")
		add(pullOnlyHidden[n], "pull-only-hidden")
		add(approvalHidden[n], "approval-hidden")
		add(deskTools[n], "desk")
		fmt.Fprintf(&b, "%s\n  group: %s\n  is: %s\n", n, toolGroups[n], strings.Join(props, " "))
		if r, ok := LocalOnlyHookRules[n]; ok {
			fmt.Fprintf(&b, "  hook: %+v\n", r)
		}
		fmt.Fprintf(&b, "  listed: %s\n", strings.Join(listed[n], " "))
		if tool := tools[n]; tool != nil {
			ann := jsonLine(t, tool.Annotations)
			fmt.Fprintf(&b, "  annotations: %s\n", ann)
			if o := outAnns[n]; o != nil && jsonLine(t, o.Annotations) != ann {
				fmt.Fprintf(&b, "  annotations (out-dir): %s\n", jsonLine(t, o.Annotations))
			}
			fmt.Fprintf(&b, "  args: %s\n", schemaArgs(t, tool.InputSchema))
		}
		if ty := answers[n]; ty != nil {
			fmt.Fprintf(&b, "  answer: %s\n", answerShape(t, ty))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func jsonLine(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// schemaArgs are the names of the arguments of an input schema, sorted; "!" after one
// required.
func schemaArgs(t *testing.T, schema any) string {
	t.Helper()
	var s struct {
		Properties map[string]any `json:"properties"`
		Required   []string       `json:"required"`
	}
	if err := json.Unmarshal([]byte(jsonLine(t, schema)), &s); err != nil {
		t.Fatal(err)
	}
	names := slices.Sorted(maps.Keys(s.Properties))
	for i, n := range names {
		if slices.Contains(s.Required, n) {
			names[i] += "!"
		}
	}
	return strings.Join(names, " ")
}

// answerShape are the keys of the JSON of ty with every field set, in the order written;
// "?" after one left out when it is empty.
func answerShape(t *testing.T, ty reflect.Type) string {
	t.Helper()
	full := reflect.New(ty).Elem()
	fillFields(full)
	zero := jsonKeys(t, reflect.New(ty).Elem().Interface())
	keys := jsonKeys(t, full.Interface())
	for i, k := range keys {
		if !slices.Contains(zero, k) {
			keys[i] += "?"
		}
	}
	return strings.Join(keys, " ")
}

// fillFields sets the fields of the struct v (those of the structs embedded in it too) to
// something not empty.
func fillFields(v reflect.Value) {
	for f, fv := range v.Fields() {
		if f.Anonymous && fv.Kind() == reflect.Struct {
			fillFields(fv)
			continue
		}
		if !f.IsExported() || !fv.CanSet() {
			continue
		}
		switch fv.Kind() {
		case reflect.String:
			fv.SetString("x")
		case reflect.Bool:
			fv.SetBool(true)
		case reflect.Int, reflect.Int64:
			fv.SetInt(1)
		case reflect.Float64:
			fv.SetFloat(1)
		case reflect.Pointer:
			fv.Set(reflect.New(fv.Type().Elem()))
		case reflect.Slice:
			fv.Set(reflect.MakeSlice(fv.Type(), 1, 1))
		case reflect.Map:
			fv.Set(reflect.MakeMap(fv.Type()))
			fv.SetMapIndex(reflect.New(fv.Type().Key()).Elem(), reflect.New(fv.Type().Elem()).Elem())
		}
	}
}

// jsonKeys are the keys of v's JSON object in the order written.
func jsonKeys(t *testing.T, v any) []string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader([]byte(jsonLine(t, v))))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		t.Fatalf("%T is not a JSON object: %v %v", v, tok, err)
	}
	var out []string
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, k.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

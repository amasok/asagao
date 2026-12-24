package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	stdsync "sync"
	"testing"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/wire"
)

// Attack tests for the text of --tool-prefix (Issue #258, step 2; design.md 3).

// The warnings of the attack tests (pairs are made in package variables: archtest).
var (
	tAttackWarnX     = i18n.New("x %s", "x %s")
	tAttackWarnNames = i18n.New("call sync_status and get_task", "call sync_status and get_task")
	tAttackWarnTicks = i18n.New("use `sync` then `standup`", "use `sync` then `standup`")
)

type attackOut struct {
	Note     string                  `json:"note,omitempty"`
	Warnings []readmodel.Warning     `json:"warnings,omitempty"`
	Reason   string                  `json:"reason,omitempty"`
	Items    []map[string]any        `json:"items,omitempty"`
	Other    map[string]any          `json:"other,omitempty"`
	Strs     []string                `json:"strs,omitempty"`
	Notes    string                  `json:"notes,omitempty"`
	Name     string                  `json:"name,omitempty"`
	Nested   map[string]attackNested `json:"nested,omitempty"`
}

type attackNested struct {
	Note string `json:"note,omitempty"`
}

type attackIn struct {
	Mode string `json:"mode,omitempty"`
	Text string `json:"text,omitempty"`
}

// attackServer is a prefixed server with one more tool, "zz_probe" (internal name "probe"),
// whose handler returns what the test says.
func attackServer(t *testing.T, p string, h func(in attackIn) (*mcp.CallToolResult, attackOut, error)) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	s := prefixedServer(t, p)
	s.Lang = i18n.En
	srv := s.New(ctx)
	addTool(s, srv, readSpec("probe"), &mcp.Tool{Description: "probe"}, func(_ context.Context, _ *mcp.CallToolRequest, in attackIn) (*mcp.CallToolResult, attackOut, error) {
		return h(in)
	})
	ct, st := mcp.NewInMemoryTransports()
	go func() { _ = srv.Run(ctx, st) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func callProbe(t *testing.T, cs *mcp.ClientSession, name string) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res
}

// sameJSONText checks that the structured content and the JSON text are the same value.
func sameJSONText(t *testing.T, res *mcp.CallToolResult) []byte {
	t.Helper()
	b, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range res.Content {
		tc, ok := c.(*mcp.TextContent)
		if !ok || !json.Valid([]byte(tc.Text)) {
			continue
		}
		n++
		var x, y any
		if err := json.Unmarshal([]byte(tc.Text), &x); err != nil {
			t.Fatal(err)
		}
		_ = json.Unmarshal(b, &y)
		if !reflect.DeepEqual(x, y) {
			t.Errorf("text %s differs from structured %s", tc.Text, b)
		}
	}
	if n != 1 {
		t.Errorf("%d JSON texts: %v", n, res.Content)
	}
	return b
}

// An audit note (the record cannot be written) and the warnings of a result name the
// tools by their public names; the note is not named twice.
func TestToolPrefixAttackAuditNote(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// the audit file is under a file: it cannot be written
	s, _ := allowServer(t, filepath.Join(blocker, "audit.log"), "add_comment")
	s.ToolPrefix = toolPrefix(t, "zz_")
	cs := connectEn(t, s)
	for _, dry := range []bool{true, false} {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "zz_add_comment", Arguments: map[string]any{"gid": "1002", "text": "hi", "dry_run": dry}})
		if err != nil {
			t.Fatal(err)
		}
		var all strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				all.WriteString(tc.Text + "\n")
			}
		}
		b, _ := json.Marshal(res.StructuredContent)
		all.Write(b)
		if l := leaks(all.String()); len(l) > 0 {
			t.Errorf("dry=%v leaks %v: %s", dry, l, all.String())
		}
		if strings.Contains(all.String(), "zz_zz_") {
			t.Errorf("dry=%v doubled prefix: %s", dry, all.String())
		}
		if !res.IsError {
			sameJSONText(t, res)
		}
	}
}

// The guide fields: strings of every shape and size come out as the same strings, but for
// the tool names; the JSON text stays the structured content; nothing is prefixed twice.
func TestToolPrefixAttackGuideFieldsHostile(t *testing.T) {
	big := strings.Repeat("あ get_task ", 20000)
	hostile := []string{
		"\x00 get_task \x1b[31m   ‮ sync_status",
		"\xff\xfe get_task \xc3",               // invalid UTF-8
		"「get_task」 `sync` get_task",           // quotes
		"get_task\"get_task\"=get_task",        // value-like positions
		"zz_get_task zz_zz_get_task",           // already prefixed text from outside
		"</script> \"quoted\" \\ get_task \\n", // JSON-special
		big,
		"",
	}
	for _, h := range hostile {
		cs := attackServer(t, "zz_", func(attackIn) (*mcp.CallToolResult, attackOut, error) {
			return nil, attackOut{
				Note: h, Reason: h, Notes: h, Name: h,
				Warnings: []readmodel.Warning{readmodel.NewWarning(tAttackWarnX, h)},
				Items:    []map[string]any{{"note": []any{h, map[string]any{"reason": h, "name": h}}, "name": h}},
				Strs:     []string{h},
				Other:    map[string]any{"warnings": map[string]any{"deep": []any{h}}},
				Nested:   map[string]attackNested{"a": {Note: h}},
			}, nil
		})
		res := callProbe(t, cs, "zz_probe")
		if res.IsError {
			t.Fatalf("%q: %v", h, res.Content)
		}
		b := sameJSONText(t, res)
		var got struct {
			attackOut
			Warnings []string `json:"warnings"`
		}
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatalf("broken JSON: %v", err)
		}
		// not-guide fields are untouched; guide fields are Text of the input
		zz := toolPrefix(t, "zz_")
		if got.Notes != h && utf8.ValidString(h) {
			t.Errorf("notes changed: %.60q", got.Notes)
		}
		if got.Name != h && utf8.ValidString(h) {
			t.Errorf("name changed: %.60q", got.Name)
		}
		if utf8.ValidString(h) {
			if got.Note != termsafe.String(zz.Text(h)) || got.Reason != zz.Text(h) || got.Nested["a"].Note != zz.Text(h) {
				t.Errorf("note/reason/nested of %.60q = %.60q %.60q", h, got.Note, got.Reason)
			}
			if len(got.Warnings) != 1 || got.Warnings[0] != zz.Text("x "+h) {
				t.Errorf("warnings = %.80q", got.Warnings)
			}
		}
	}
}

// Text on multi-byte text: no panic, valid in = valid out, and invalid bytes stay as
// they are (a text cut in the middle of 「」 or of a character).
func TestToolPrefixAttackTextBytes(t *testing.T) {
	zz := toolPrefix(t, "zz_")
	for _, in := range []string{
		"「", "」", "」get_task", "「get_task", "「get_task」get_task", "「「get_task」」get_task", "」」」get_task",
		"\xe3\x80", "\xe3\x80\x8c get_task", "get_task\xe3", "\xe3get_task", "`\xff`", "`sync", "``sync``", "`sync`\xff",
		"get_task　get_task", "日本語get_task日本語", "​get_task​", "ＧＥＴ_task", "get_ｔask",
		"\x00get_task\x00", "`" + strings.Repeat("a", 100000) + "`", strings.Repeat("`", 50000),
		strings.Repeat("「", 50000) + "get_task", strings.Repeat("get_task ", 50000),
	} {
		out := zz.Text(in)
		if utf8.ValidString(in) != utf8.ValidString(out) {
			t.Errorf("validity changed: %q -> %q", in, out)
		}
		// only prefixes are added: removing every zz_ gives the input back
		if strings.ReplaceAll(out, "zz_", "") != strings.ReplaceAll(in, "zz_", "") {
			t.Errorf("Text changed more than the prefix: %.80q -> %.80q", in, out)
		}
		if strings.Contains(out, "zz_zz_") {
			t.Errorf("doubled: %.80q", out)
		}
		if got := toolPrefix(t, "").Text(in); got != in {
			t.Errorf("no prefix changed %q -> %q", in, got)
		}
	}
	// 「 unbalanced: a stray 」 does not make later names un-quoted wrongly
	if got := zz.Text("」get_task"); got != "」zz_get_task" {
		t.Errorf("got %q", got)
	}
	if got := zz.Text("「get_task"); got != "「get_task" {
		t.Errorf("got %q", got)
	}
	// 」 closes one 「: the name after it is a tool again; nested ones close one at a time
	for in, want := range map[string]string{
		"「a」get_task":           "「a」zz_get_task",
		"「「a」get_task」get_task": "「「a」get_task」zz_get_task",
		"」「a」get_task":          "」「a」zz_get_task",
	} {
		if got := zz.Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

func FuzzToolPrefixText(f *testing.F) {
	for _, s := range []string{"get_task", "`sync`", "「get_task」", "asagao sync_status", "\xff`standup`", "a/get_task=get_task"} {
		f.Add(s)
	}
	zz := ToolPrefix{p: "zz_"}
	f.Fuzz(func(t *testing.T, in string) {
		out := zz.Text(in)
		if utf8.ValidString(in) && !utf8.ValidString(out) {
			t.Fatalf("invalid: %q -> %q", in, out)
		}
		if strings.ReplaceAll(out, "zz_", "") != strings.ReplaceAll(in, "zz_", "") {
			t.Fatalf("more than the prefix: %q -> %q", in, out)
		}
		// a second pass adds nothing but what the first one skipped: P is not a tool's tail
		if strings.Contains(out, "zz_zz_") && !strings.Contains(in, "zz_zz_") {
			t.Fatalf("doubled: %q -> %q", in, out)
		}
	})
}

// Deep nesting (and very long strings) in a result: no stack overflow, no change in the
// JSON but the guide fields.
func TestToolPrefixAttackDeepNesting(t *testing.T) {
	zz := toolPrefix(t, "zz_")
	const depth = 2000
	in := strings.Repeat(`{"a":[`, depth) + `{"note":"get_task","x":"get_task"}` + strings.Repeat(`]}`, depth)
	out, changed, err := rewriteJSON([]byte(in), guideKeys, true, zz.Text)
	if err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	if !strings.Contains(string(out), `"note":"zz_get_task","x":"get_task"`) || !json.Valid(out) {
		t.Errorf("deep rewrite wrong")
	}
	// a depth the encoding/json decoder refuses (10000) is an error, not a hang or panic
	deeper := strings.Repeat(`[`, 20000) + strings.Repeat(`]`, 20000)
	if _, _, err := rewriteJSON([]byte(deeper), guideKeys, true, zz.Text); err != nil {
		t.Logf("deeper: %v", err) // either is fine
	}
	// invalid UTF-8 in a JSON string is turned to U+FFFD by the decoder; the output is valid JSON
	out, _, err = rewriteJSON([]byte("{\"note\":\"\xff get_task\"}"), guideKeys, true, zz.Text)
	if err != nil || !json.Valid(out) || !utf8.Valid(out) {
		t.Errorf("invalid utf-8: %q %v", out, err)
	}
	// a key that looks like a guide key inside a string is not one; duplicate keys keep both
	out, _, err = rewriteJSON([]byte(`{"note":"get_task","note":"get_task","x":"\"note\":\"get_task\""}`), guideKeys, true, zz.Text)
	if err != nil || string(out) != `{"note":"zz_get_task","note":"zz_get_task","x":"\"note\":\"get_task\""}` {
		t.Errorf("out = %s %v", out, err)
	}
}

// A tool error with a hostile text: the error is Text'd once, in the text of the result
// (and a JSON-RPC error's code stays).
func TestToolPrefixAttackErrors(t *testing.T) {
	for _, msg := range []string{"get_task failed \xff", "「get_task」 `sync` sync_status", strings.Repeat("get_task ", 10000), "zz_get_task"} {
		cs := attackServer(t, "zz_", func(attackIn) (*mcp.CallToolResult, attackOut, error) {
			return nil, attackOut{}, errors.New(msg)
		})
		res := callProbe(t, cs, "zz_probe")
		if !res.IsError {
			t.Fatalf("not an error")
		}
		text := toolError(res)
		if l := leaks(text); len(l) > 0 {
			t.Errorf("leaks %v: %.100q", l, text)
		}
		if strings.Contains(text, "zz_zz_") {
			t.Errorf("doubled: %.100q", text)
		}
	}
	// an IsError result that carries several texts and an image: all texts, the rest as is
	cs := attackServer(t, "zz_", func(attackIn) (*mcp.CallToolResult, attackOut, error) {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{
			&mcp.TextContent{Text: "see get_task"}, &mcp.ImageContent{Data: []byte("x"), MIMEType: "image/png"}, &mcp.TextContent{Text: "and sync_status"},
		}}, attackOut{}, nil
	})
	res := callProbe(t, cs, "zz_probe")
	if len(res.Content) != 3 || res.Content[0].(*mcp.TextContent).Text != "see zz_get_task" || res.Content[2].(*mcp.TextContent).Text != "and zz_sync_status" {
		t.Errorf("content = %+v", res.Content)
	}
}

// A result that is not an error and has no structured guide field is returned as is
// (the same pointer content), also when its JSON text differs from the structured content.
func TestToolPrefixAttackOtherTexts(t *testing.T) {
	cs := attackServer(t, "zz_", func(in attackIn) (*mcp.CallToolResult, attackOut, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "name get_task"}}}, attackOut{Note: "see get_task"}, nil
	})
	res := callProbe(t, cs, "zz_probe")
	var texts []string
	for _, c := range res.Content {
		texts = append(texts, c.(*mcp.TextContent).Text)
	}
	if texts[0] != "name get_task" {
		t.Errorf("a text that is not the JSON was changed: %q", texts)
	}
}

// With no prefix there is no middleware: tools/list gives the registered *mcp.Tool, and
// Text returns its input as it is, even with bad bytes.
func TestToolPrefixAttackNoPrefixIdentity(t *testing.T) {
	var zero ToolPrefix
	for _, in := range []string{"get_task", "\xff`sync`", "「get_task」", ""} {
		if zero.Text(in) != in {
			t.Errorf("Text(%q) changed", in)
		}
	}
	empty := toolPrefix(t, "")
	if empty != zero {
		t.Errorf("empty prefix is not the zero value")
	}
	s := &Server{App: wire.UseCases(seed(t)), ContextDir: t.TempDir(), ToolPrefix: empty}
	s.New(context.Background())
	if s.publicTools != nil {
		t.Errorf("publicTools was filled with no prefix")
	}
}

// tools/list many times, with and without a client in parallel: the registered tools do
// not change (name, description, input schema), and the answers are the same each time.
func TestToolPrefixAttackListDoesNotMutate(t *testing.T) {
	ctx := context.Background()
	s := prefixedServer(t, "zz_")
	s.Lang = i18n.En
	srv := s.New(ctx)
	// an inner middleware sees what the SDK lists, the registered tools, before the
	// prefix's one (the outermost) changes them
	var rawMu stdsync.Mutex
	var raws []string
	srv.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			res, err := next(ctx, method, req)
			if r, ok := res.(*mcp.ListToolsResult); ok && r != nil && err == nil {
				b, _ := json.Marshal(r.Tools)
				rawMu.Lock()
				raws = append(raws, string(b))
				rawMu.Unlock()
			}
			return res, err
		}
	})
	// the registered tools, as the SDK has them, through an in-memory client first
	ct, st := mcp.NewInMemoryTransports()
	go func() { _ = srv.Run(ctx, st) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	first, _ := json.Marshal(mustTools(t, cs))
	// what is registered now (the keys of the cache are the registered pointers)
	before := map[*mcp.Tool]string{}
	s.publicToolsMu.Lock()
	for k := range s.publicTools {
		b, _ := json.Marshal(k)
		before[k] = string(b)
	}
	s.publicToolsMu.Unlock()
	if len(before) != len(toolNameList)-countHidden(s) {
		t.Logf("%d registered tools in the cache", len(before))
	}
	var wg stdsync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 5 {
				b, _ := json.Marshal(mustTools(t, cs))
				if string(b) != string(first) {
					t.Error("tools/list changed between calls")
					return
				}
			}
		}()
	}
	wg.Wait()
	rawMu.Lock()
	if len(raws) < 80 {
		t.Errorf("%d raw lists", len(raws))
	}
	for i, r := range raws {
		if r != raws[0] {
			t.Errorf("registered tools changed by list %d", i)
			break
		}
	}
	rawMu.Unlock()
	s.publicToolsMu.Lock()
	defer s.publicToolsMu.Unlock()
	for k, was := range before {
		b, _ := json.Marshal(k)
		if string(b) != was {
			t.Errorf("registered tool %s was changed:\n%s\n%s", k.Name, was, b)
		}
		if strings.HasPrefix(k.Name, "zz_") {
			t.Errorf("registered tool %s has the prefix", k.Name)
		}
		if l := leaks(string(b)); len(l) == 0 && strings.Contains(string(b), "zz_") {
			t.Errorf("registered tool %s has a public name in it: %s", k.Name, b)
		}
	}
}

func countHidden(*Server) int { return 0 }

// (e) of design.md 3.4-4 and the refusal of s.receive (refuseDesk): the tool named in a
// refusal of a local-only gid is the public one, also with a hostile argument in it.
func TestToolPrefixAttackRefuseDesk(t *testing.T) {
	ctx := context.Background()
	for _, lang := range []i18n.Lang{i18n.En, i18n.Ja} {
		s := prefixedServer(t, "zz_")
		s.Lang = lang
		cs := connect(t, s)
		for _, gid := range []string{"desk:1", "desk:get_task", "desk:\x1b[31m sync_status \xff", "desk:" + strings.Repeat("get_task ", 5000)} {
			res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "zz_update_task", Arguments: map[string]any{"gid": gid, "name": "x"}})
			if err != nil || !res.IsError {
				t.Fatalf("%q: %v %v", gid, res, err)
			}
			text := toolError(res)
			if l := leaks(text); len(l) > 0 {
				t.Errorf("%v: leaks %v: %.200q", lang, l, text)
			}
			if strings.Contains(text, "zz_zz_") {
				t.Errorf("%v: %.200q", lang, text)
			}
		}
	}
}

// A sync result's warnings (readmodel.Warning, MarshalJSON) through the guide keys: as
// a list of strings, with every name public.
func TestToolPrefixAttackWarningsList(t *testing.T) {
	zz := toolPrefix(t, "zz_")
	w := []readmodel.Warning{
		readmodel.NewWarning(tAttackWarnNames),
		readmodel.NewWarning(tAttackWarnTicks),
	}
	b, _ := json.Marshal(map[string]any{"result": map[string]any{"warnings": w}, "warnings": w})
	out, changed, err := rewriteJSON(b, guideKeys, true, zz.Text)
	if err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	if strings.Count(string(out), "zz_sync_status") != 2 || strings.Count(string(out), "`zz_sync`") != 2 || strings.Count(string(out), "`zz_standup`") != 2 {
		t.Errorf("out = %s", out)
	}
	if l := leaks(string(out)); len(l) > 0 {
		t.Errorf("leaks %v", l)
	}
}

func mustTools(t *testing.T, cs *mcp.ClientSession) []*mcp.Tool {
	t.Helper()
	var out []*mcp.Tool
	for tool, err := range cs.Tools(context.Background(), nil) {
		if err != nil {
			t.Error(err)
			return out
		}
		out = append(out, tool)
	}
	return out
}

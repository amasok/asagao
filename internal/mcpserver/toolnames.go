package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
)

// ToolPrefix is `asagao mcp --tool-prefix` (Issue #258): what the names of the tools and
// prompts start with, as the client sees them (the public names). Inside, everything
// (--allow-write, the record of the writes, the approvals) keeps the names without it
// (the internal names). The zero value adds nothing.
type ToolPrefix struct{ p string }

// toolPrefixForm is the form of a prefix (design.md 1).
var toolPrefixForm = regexp.MustCompile(`^[a-z0-9_]{1,16}$`)

// toolNameList and promptNameList are every tool and prompt the server may register in
// any mode (read-only, plans, --allow-write, --out-dir included), by their internal names.
// toolNameList is the keys of toolGroups (Issue #314), sorted; TestToolNameListIsRegistered
// matches it with what New registers, so a tool added without its group fails it.
var (
	toolNameList   = slices.Sorted(maps.Keys(toolGroups))
	promptNameList = []string{"ask_project", "ask_task", "standup", "triage_overdue", "weekly_review"}
)

// openQuote and closeQuote are the Japanese quotes, 「」, in which Text changes nothing
// (runes, not strings: no Japanese text outside pairs, archtest).
const openQuote, closeQuote = '「', '」'

// textWords are the names of the list with "_", which Text changes as words, and
// textQuoted those without (sync, standup), which it changes only in backquotes: they are
// also plain words (design.md 3.1).
var textWords, textQuoted = func() (words, quoted map[string]bool) {
	words, quoted = map[string]bool{}, map[string]bool{}
	// the removed tools' names too: their answer names them (retiredTools)
	for _, name := range slices.Concat(toolNameList, promptNameList, slices.Collect(maps.Keys(retiredTools))) {
		if strings.Contains(name, "_") {
			words[name] = true
		} else {
			quoted[name] = true
		}
	}
	return words, quoted
}()

// ParseToolPrefix checks the value of --tool-prefix (design.md 1): "" is no prefix; else
// a-z, 0-9 and _, at most 16 characters, and not one that would make a name of the list
// another name of it (un + link_pull_request = unlink_pull_request). asagao mcp and
// asagao hook allow-local-only both check it here, before anything starts.
func ParseToolPrefix(s string) (ToolPrefix, error) {
	if s == "" {
		return ToolPrefix{}, nil
	}
	if !toolPrefixForm.MatchString(s) {
		return ToolPrefix{}, i18n.Errorf(tErrToolPrefixForm, s)
	}
	names := slices.Concat(toolNameList, promptNameList)
	for _, name := range names {
		if other := s + name; slices.Contains(names, other) {
			return ToolPrefix{}, i18n.Errorf(tErrToolPrefixCollides, s, name, other)
		}
	}
	return ToolPrefix{p: s}, nil
}

// String is the prefix ("" for none).
func (p ToolPrefix) String() string { return p.p }

// Public is the name the client sees for the internal name.
func (p ToolPrefix) Public(name string) string { return p.p + name }

// Internal is the internal name of a public one; false when it does not start with the
// prefix. Without a prefix, every name is its own.
func (p ToolPrefix) Internal(name string) (string, bool) {
	return strings.CutPrefix(name, p.p)
}

// InternalTool is the internal name of a public tool name: false when there is no prefix,
// the name does not start with it, or what follows is no tool. asagao mcp uses it to say
// that --allow-write takes the internal names (design.md 1).
func (p ToolPrefix) InternalTool(name string) (string, bool) {
	if p.p == "" {
		return "", false
	}
	name, ok := p.Internal(name)
	return name, ok && slices.Contains(toolNameList, name)
}

// Text names the tools and prompts in s by their public names (design.md 3.1), in one
// pass over s (what it put in is not looked at again, so a prefix like get_ is not added
// twice; and ParseToolPrefix refuses a prefix that makes a name another one, so passing a
// text twice changes nothing more):
//   - a name with "_" where it is a whole word (between characters other than
//     [A-Za-z0-9_], or the ends), Japanese next to it too;
//   - a name without "_" (sync, standup) only as `name`, in backquotes;
//   - not after "asagao " (a command: `asagao sync`), not after / \ ~ . - " = and not
//     before / \ - " = (a path, a value quoted with %q, custom_fields=…), and not in 「」.
func (p ToolPrefix) Text(s string) string { return p.text(s, nil) }

// toolValues are, by tool (internal name), the values of its arguments that are spelled
// as tools: in what the tool says (its description, its schema, its results and errors)
// they are the values to give, not tools to call, so they get no prefix (Issue #437).
var toolValues = map[string][]string{"write_batch": app.BatchOps}

// textOf is Text for what the tool (internal name) says: its toolValues stay.
func (p ToolPrefix) textOf(tool string) func(string) string {
	return func(s string) string { return p.text(s, toolValues[tool]) }
}

// text is Text, with the words of keep as they are.
func (p ToolPrefix) text(s string, keep []string) string {
	if p.p == "" {
		return s
	}
	var b strings.Builder
	quoted := 0 // depth in 「」
	for i := 0; i < len(s); {
		switch {
		case strings.HasPrefix(s[i:], string(openQuote)):
			quoted++
			b.WriteRune(openQuote)
			i += utf8.RuneLen(openQuote)
		case strings.HasPrefix(s[i:], string(closeQuote)):
			if quoted > 0 {
				quoted--
			}
			b.WriteRune(closeQuote)
			i += utf8.RuneLen(closeQuote)
		case s[i] == '`':
			b.WriteByte('`')
			i++
			j := i
			for j < len(s) && isNameByte(s[j]) {
				j++
			}
			if j < len(s) && s[j] == '`' && quoted == 0 && textQuoted[s[i:j]] {
				b.WriteString(p.p)
				b.WriteString(s[i:j])
				i = j
			}
			// else the word after it (if any) is looked at as any word
		case isNameByte(s[i]):
			// a whole word: i is after a byte that is not of a name (each word is taken whole)
			j := i
			for j < len(s) && isNameByte(s[j]) {
				j++
			}
			if quoted == 0 && textWords[s[i:j]] && !slices.Contains(keep, s[i:j]) && !keptName(s, i, j) {
				b.WriteString(p.p)
			}
			b.WriteString(s[i:j])
			i = j
		default:
			b.WriteByte(s[i])
			i++
		}
	}
	return b.String()
}

// isNameByte: c is of a word, [A-Za-z0-9_]. The bytes of other UTF-8 characters are not.
func isNameByte(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// keptName: the word s[i:j] is the user's value or the CLI's word, not a tool to call
// (design.md 3.1 「替えないもの」).
func keptName(s string, i, j int) bool {
	if i > 0 && strings.IndexByte(`/\~.-"=`, s[i-1]) >= 0 {
		return true
	}
	if j < len(s) && strings.IndexByte(`/\-"=`, s[j]) >= 0 {
		return true
	}
	return strings.HasSuffix(s[:i], "asagao ")
}

// guideKeys are the keys of a tool's result whose values guide the agent (design.md 3.3):
// every string in them (in a list, in the objects of a list) is passed through Text.
var guideKeys = map[string]bool{"note": true, "local_note": true, "warnings": true, "reason": true}

// schemaKeys: in an input schema only the descriptions are text (design.md 2).
var schemaKeys = map[string]bool{"description": true}

// rewriteJSON passes through f the strings of data under keys: deep, every string in
// the value (an object's keys stay); else only a value that is a string. The keys keep
// their order, and the numbers their text. changed is false (and out is data) when f
// changed nothing.
func rewriteJSON(data []byte, keys map[string]bool, deep bool, f func(string) string) (out []byte, changed bool, err error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	w := &jsonRewriter{dec: dec, keys: keys, deep: deep, f: f}
	if err := w.value(false); err != nil {
		return data, false, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return data, false, errors.New("mcpserver: more than one JSON value")
	}
	if !w.changed {
		return data, false, nil
	}
	return w.buf.Bytes(), true, nil
}

type jsonRewriter struct {
	dec     *json.Decoder
	buf     bytes.Buffer
	keys    map[string]bool
	deep    bool
	f       func(string) string
	changed bool
}

// value writes the next value; apply: its strings go through f.
func (w *jsonRewriter) value(apply bool) error {
	tok, err := w.dec.Token()
	if err != nil {
		return err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			w.buf.WriteByte('{')
			for first := true; w.dec.More(); first = false {
				k, err := w.dec.Token()
				if err != nil {
					return err
				}
				key, ok := k.(string)
				if !ok {
					return errors.New("mcpserver: a JSON key that is not a string")
				}
				if !first {
					w.buf.WriteByte(',')
				}
				w.str(key)
				w.buf.WriteByte(':')
				if err := w.value(apply && w.deep || w.keys[key]); err != nil {
					return err
				}
			}
			w.buf.WriteByte('}')
		case '[':
			w.buf.WriteByte('[')
			for first := true; w.dec.More(); first = false {
				if !first {
					w.buf.WriteByte(',')
				}
				if err := w.value(apply && w.deep); err != nil {
					return err
				}
			}
			w.buf.WriteByte(']')
		}
		_, err := w.dec.Token() // the closing } or ]
		return err
	case string:
		if apply {
			if s := w.f(t); s != t {
				t, w.changed = s, true
			}
		}
		w.str(t)
	case json.Number:
		w.buf.WriteString(t.String())
	case bool:
		w.buf.WriteString(fmt.Sprint(t))
	case nil:
		w.buf.WriteString("null")
	}
	return nil
}

// str writes s as encoding/json does (as the SDK wrote the result).
func (w *jsonRewriter) str(s string) {
	b, _ := json.Marshal(s) // a string always marshals
	w.buf.Write(b)
}

// publicNames is the outermost receiving middleware (design.md 2): the client sees and
// calls the tools and prompts by their public names, and everything after it sees the
// internal ones. What it returns names the tools by their public names too (design.md 3).
// New adds it only with a prefix.
func (s *Server) publicNames(next mcp.MethodHandler) mcp.MethodHandler {
	p := s.ToolPrefix
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		text := p.Text // for a call, its tool's (textOf)
		switch r := req.(type) {
		case *mcp.CallToolRequest:
			if r.Params == nil {
				break
			}
			name, ok := p.Internal(r.Params.Name)
			// a removed tool goes on to its answer (receive, Issue #314)
			if !ok || !slices.Contains(s.registered, name) && !isRetired(name) {
				// as the SDK says it, with the name the client gave (not through Text)
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("unknown tool %q", r.Params.Name)}
			}
			r.Params.Name = name
			text = p.textOf(name)
		case *mcp.GetPromptRequest:
			if r.Params == nil {
				break
			}
			name, ok := p.Internal(r.Params.Name)
			if !ok || !slices.Contains(s.registeredPrompts, name) {
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("unknown prompt %q", r.Params.Name)}
			}
			r.Params.Name = name
		}
		res, err := next(ctx, method, req)
		if err != nil {
			// The result is not read: it may be a typed nil (a list with a wrong cursor, say).
			switch req.(type) {
			case *mcp.CallToolRequest, *mcp.GetPromptRequest:
				err = textErr(err, text)
			}
			return res, err
		}
		switch r := res.(type) {
		case *mcp.ListToolsResult:
			if r == nil {
				break
			}
			tools := make([]*mcp.Tool, len(r.Tools))
			for i, t := range r.Tools {
				tools[i] = s.publicTool(t)
			}
			r.Tools = tools
		case *mcp.ListPromptsResult:
			if r == nil {
				break
			}
			prompts := make([]*mcp.Prompt, len(r.Prompts))
			for i, pr := range r.Prompts {
				prompts[i] = p.publicPrompt(pr)
			}
			r.Prompts = prompts
		case *mcp.CallToolResult:
			if r != nil {
				publicResult(r, text)
			}
		}
		return res, err
	}
}

// publicTool is the tool as tools/list shows it: a copy (the SDK gives the tools as
// registered, which must not change) with the public name, and its description and
// those of its input schema through Text. Made once for each tool.
func (s *Server) publicTool(t *mcp.Tool) *mcp.Tool {
	s.publicToolsMu.Lock()
	defer s.publicToolsMu.Unlock()
	if c, ok := s.publicTools[t]; ok {
		return c
	}
	p := s.ToolPrefix
	c := *t
	text := p.textOf(t.Name)
	c.Name = p.Public(t.Name)
	c.Description = text(t.Description)
	if t.InputSchema != nil {
		if b, err := json.Marshal(t.InputSchema); err == nil {
			if out, changed, err := rewriteJSON(b, schemaKeys, false, text); err == nil && changed {
				c.InputSchema = json.RawMessage(out)
			}
		}
	}
	if s.publicTools == nil {
		s.publicTools = map[*mcp.Tool]*mcp.Tool{}
	}
	s.publicTools[t] = &c
	return &c
}

// publicPrompt is the prompt as prompts/list shows it: a copy with the public name, and
// its description and those of its arguments through Text.
func (p ToolPrefix) publicPrompt(pr *mcp.Prompt) *mcp.Prompt {
	c := *pr
	c.Name = p.Public(pr.Name)
	c.Description = p.Text(pr.Description)
	if pr.Arguments != nil {
		c.Arguments = make([]*mcp.PromptArgument, len(pr.Arguments))
		for i, a := range pr.Arguments {
			ac := *a
			ac.Description = p.Text(a.Description)
			c.Arguments[i] = &ac
		}
	}
	return &c
}

// publicResult names the tools in the result of a call by their public names: an error's
// text, or the fields that guide the agent (design.md 3.3) in the structured content and
// in the text that is the same JSON. Other texts (an attachment's name and path, the
// record's note, already through Text) stay. text is the tool's textOf.
func publicResult(r *mcp.CallToolResult, text func(string) string) {
	if r.IsError {
		for i, c := range r.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				n := *tc
				n.Text = text(tc.Text)
				r.Content[i] = &n
			}
		}
		return
	}
	if r.StructuredContent == nil {
		return
	}
	orig, ok := r.StructuredContent.(json.RawMessage)
	if !ok {
		b, err := json.Marshal(r.StructuredContent)
		if err != nil {
			return
		}
		orig = b
	}
	out, changed, err := rewriteJSON(orig, guideKeys, true, text)
	if err != nil || !changed {
		return
	}
	r.StructuredContent = json.RawMessage(out)
	for i, c := range r.Content {
		if tc, ok := c.(*mcp.TextContent); ok && tc.Text == string(orig) {
			n := *tc
			n.Text = string(out)
			r.Content[i] = &n
		}
	}
}

// textErr is err with its text through text (Text, or a tool's textOf): a JSON-RPC error
// keeps its code and data.
func textErr(err error, text func(string) string) error {
	if e, ok := err.(*jsonrpc.Error); ok {
		c := *e
		c.Message = text(e.Message)
		return &c
	}
	return &localizedError{msg: text(err.Error()), err: err}
}

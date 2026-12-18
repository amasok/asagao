package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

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
// They are kept by hand; TestToolNameListIsRegistered matches them with what New
// registers, so a tool added without its name here fails it.
var (
	toolNameList = []string{
		"add_comment", "add_local_comment", "add_time_entry", "apply_agent_chat_proposals", "copy_to_local", "create_project",
		"create_project_from_template", "create_section", "create_status_update", "create_task",
		"create_task_from_template", "delete_attachment", "delete_comment", "delete_local_project",
		"delete_section", "delete_tag", "delete_task", "delete_time_entry", "delete_view",
		"duplicate_project", "duplicate_task", "get_agent_chat", "get_approval", "get_attachment", "get_context", "get_goal",
		"get_local_thread", "get_portfolio", "get_project", "get_project_brief", "get_pull_request_reviews",
		"get_task", "link_pull_request", "list_approvals", "list_goals", "list_inbox", "list_my_sections",
		"list_agent_chats", "list_local_activity", "list_portfolios", "list_project_templates", "list_projects", "list_pull_request_links", "list_saved_searches", "list_tags",
		"list_task_changes", "list_task_templates", "list_tasks", "list_time_entries", "list_users", "list_views",
		"mark_notifications", "move_section", "move_task", "open_in_tui", "rename_section", "resolve_outbox",
		"run_saved_search", "save_view", "search_tasks", "send_comment_to_asana", "send_to_asana",
		"send_to_github", "set_parent", "sync", "sync_status", "unlink_pull_request", "update_comment",
		"update_project", "update_project_brief", "update_project_custom_fields", "update_tag",
		"update_task", "update_time_entry", "upload_attachment", "write_batch",
	}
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
	for _, name := range slices.Concat(toolNameList, promptNameList) {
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
func (p ToolPrefix) Text(s string) string {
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
			if quoted == 0 && textWords[s[i:j]] && !keptName(s, i, j) {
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
		switch r := req.(type) {
		case *mcp.CallToolRequest:
			if r.Params == nil {
				break
			}
			name, ok := p.Internal(r.Params.Name)
			if !ok || !slices.Contains(s.registered, name) {
				// as the SDK says it, with the name the client gave (not through Text)
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("unknown tool %q", r.Params.Name)}
			}
			r.Params.Name = name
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
				err = p.textErr(err)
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
				p.publicResult(r)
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
	c.Name = p.Public(t.Name)
	c.Description = p.Text(t.Description)
	if t.InputSchema != nil {
		if b, err := json.Marshal(t.InputSchema); err == nil {
			if out, changed, err := rewriteJSON(b, schemaKeys, false, p.Text); err == nil && changed {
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
// record's note, already through Text) stay.
func (p ToolPrefix) publicResult(r *mcp.CallToolResult) {
	if r.IsError {
		for i, c := range r.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				n := *tc
				n.Text = p.Text(tc.Text)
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
	out, changed, err := rewriteJSON(orig, guideKeys, true, p.Text)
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

// textErr is err with its text through Text: a JSON-RPC error keeps its code and data.
func (p ToolPrefix) textErr(err error) error {
	if e, ok := err.(*jsonrpc.Error); ok {
		c := *e
		c.Message = p.Text(e.Message)
		return &c
	}
	return &localizedError{msg: p.Text(err.Error()), err: err}
}

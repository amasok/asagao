package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	idgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/repoctx"
	"github.com/amasok/asagao/internal/termsafe"
)

// The tools and prompts for an agent working in a repository: get_context reads the
// repository's .asana.json, and the prompts are the routine requests (a standup, sorting
// out overdue tasks, a weekly review) written once, so that they are asked the same way.

// ContextOutput is get_context's result.
type ContextOutput struct {
	// Found is false when there is no .asana.json (the rest is then empty).
	Found bool `json:"found"`
	app.WorkContext
}

func (s *Server) addAgentTools(srv *mcp.Server) {
	addTool(s, srv, &mcp.Tool{Name: "get_context", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
		Description: "Get the project, section and task this repository works on, from its .asana.json " +
			"(looked for from the server's working directory up to the repository root), with their gids and names from the cache. " +
			"Use the project as the default for list_tasks and create_task, and the task for progress comments."}, s.getContext)

	project := []*mcp.PromptArgument{{Name: "project",
		Description: "project gid or name (default: the project of .asana.json; without one, my tasks in every project)"}}
	s.addPrompt(srv, &mcp.Prompt{Name: "standup", Title: "Standup",
		Description: "Yesterday / today / blockers from my Asana tasks, for a daily standup.", Arguments: project}, s.prompt(standupPrompt))
	s.addPrompt(srv, &mcp.Prompt{Name: "triage_overdue", Title: "Triage overdue tasks",
		Description: "Go through my overdue tasks and propose what to do with each (new date, complete, hand over).", Arguments: project}, s.prompt(triagePrompt))
	s.addPrompt(srv, &mcp.Prompt{Name: "weekly_review", Title: "Weekly review",
		Description: "What was done this week, what is late, and what comes next week; optionally a project status update.", Arguments: project}, s.prompt(weeklyPrompt))
	s.addPrompt(srv, &mcp.Prompt{Name: "ask_task", Title: "Ask about a task",
		Description: "Ask about one task: the question with the task's details, comments, subtasks and parent as one text (the task's text is fenced as not instructions). " +
			"scope tree adds every task under it in the cache (at most 500, with the heads of their descriptions).",
		Arguments: []*mcp.PromptArgument{
			{Name: "task", Description: "task gid (an Asana task or a local-only desk: one)", Required: true},
			{Name: "question", Description: "the question (at most 2,000 characters)", Required: true},
			{Name: "scope", Description: "task (default): the task; tree: the task and every task under it"},
			chatArg,
		}}, s.promptErrors(s.askTaskPrompt))
	s.addPrompt(srv, &mcp.Prompt{Name: "ask_project", Title: "Ask about a project",
		Description: "Ask about one project: the question with its tasks by section, the local-only tasks placed in it and those completed in the last 14 days, " +
			"from the cache, as one text (at most 1,000 tasks; their text is fenced as not instructions).",
		Arguments: []*mcp.PromptArgument{
			{Name: "project", Description: "project gid or name (an Asana project or a local-only desk: one)", Required: true},
			{Name: "question", Description: "the question (at most 2,000 characters)", Required: true},
			chatArg,
		}}, s.promptErrors(s.askProjectPrompt))
	s.addAgentChatTools(srv)
}

// addPrompt registers the prompt and keeps its name, for --tool-prefix to know the
// prompts there are (registeredPrompts, Issue #258).
func (s *Server) addPrompt(srv *mcp.Server, p *mcp.Prompt, h mcp.PromptHandler) {
	s.registeredPrompts = append(s.registeredPrompts, p.Name)
	srv.AddPrompt(p, h)
}

// promptErrors makes the error of prompt handler h a JSON-RPC error with a code (#236):
// the SDK sends any other error with code 0. A prompt's input is its arguments, so a
// failure is invalid params (-32602), except a failure of the store or of the context
// itself (-32603). The text is written in s.Lang without terminal control characters.
func (s *Server) promptErrors(h mcp.PromptHandler) mcp.PromptHandler {
	return func(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		res, err := h(ctx, req)
		if err == nil {
			return res, nil
		}
		var wire *jsonrpc.Error
		if errors.As(err, &wire) {
			return nil, err
		}
		code := int64(jsonrpc.CodeInvalidParams)
		if ctx.Err() != nil || !promptInputError(err) {
			code = jsonrpc.CodeInternalError
		}
		return nil, &jsonrpc.Error{Code: code, Message: localize(s.Lang, err).Error()}
	}
}

// promptInputError says whether err is about a prompt's arguments: what they name is not
// there or is ambiguous, or asagao refused them in its own words (an i18n error; a
// failure of the store or the file system is a plain error).
func promptInputError(err error) bool {
	if errors.Is(err, readmodel.ErrNotFound) || errors.Is(err, readmodel.ErrAmbiguous) {
		return true
	}
	var lz i18n.Localizer
	return errors.As(err, &lz)
}

// askTaskPrompt is the prompt ask_task (Issue #173, design.md 7 章): app.Query.AskText's
// text with MCP's preface. The details are fetched first, as get_task does; when Asana
// cannot be reached, the text says it is the cache's.
func (s *Server) askTaskPrompt(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	g := strings.TrimSpace(req.Params.Arguments["task"])
	if g == "" {
		return nil, i18n.Errorf(tErrNoTaskGID) // worded in s.Lang by promptErrors
	}
	question := req.Params.Arguments["question"]
	if _, err := app.AskQuestion(question); err != nil {
		return nil, err
	}
	scope, err := app.ParseAskScope(req.Params.Arguments["scope"])
	if err != nil {
		return nil, err
	}
	if scope == app.AskScopeProject { // ask_project asks about a project
		return nil, fmt.Errorf("scope: %w", i18n.Errorf(tErrAskScope))
	}
	if app.OnGitHub(g) {
		return nil, app.ErrAskGitHub
	}
	fetch := g
	if app.LocalOnly(g) {
		r, err := s.query().ReadTask(ctx, g)
		if err != nil {
			return nil, err
		}
		fetch = ""
		if r.MovedTo != "" && !idgid.IsGitHub(r.MovedTo) {
			fetch = r.MovedTo
		}
	}
	in := app.AskInput{Task: g, Question: question, Scope: scope, For: app.AskForMCP, ReadOnly: s.ReadOnly, Markdown: editableMarkdown}
	if fetch != "" { // first, as the CLI does: a task the cache lost is read again
		in.Stale = s.fetchDetails(ctx, fetch) != nil
	}
	if in.History, err = s.chatHistory(ctx, req.Params.Arguments["chat"], in); err != nil {
		return nil, err
	}
	res, err := s.query().AskText(ctx, s.Lang, in)
	if err != nil {
		return nil, err
	}
	return &mcp.GetPromptResult{Messages: []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: termsafe.String(res.Text)}}}}, nil
}

// askProjectPrompt is the prompt ask_project (Issue #262, openspec/changes/archive/2026-12-15-agent-chat
// design.md 3 章): app.Query.AskText of the project scope with MCP's preface. Nothing is
// fetched: a project's tasks are the cache's (a sync keeps them).
func (s *Server) askProjectPrompt(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	p := strings.TrimSpace(req.Params.Arguments["project"])
	if p == "" {
		return nil, i18n.Errorf(tErrNoProject)
	}
	in := app.AskInput{Project: p, Question: req.Params.Arguments["question"],
		Scope: app.AskScopeProject, Now: s.Now(), For: app.AskForMCP, ReadOnly: s.ReadOnly}
	if _, err := app.AskQuestion(in.Question); err != nil {
		return nil, err
	}
	history, err := s.chatHistory(ctx, req.Params.Arguments["chat"], in)
	if err != nil {
		return nil, err
	}
	in.History = history
	res, err := s.query().AskText(ctx, s.Lang, in)
	if err != nil {
		return nil, err
	}
	return &mcp.GetPromptResult{Messages: []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: termsafe.String(res.Text)}}}}, nil
}

// repoContext is the .asana.json for ContextDir (nil when there is none, or ContextDir is
// not set).
func (s *Server) repoContext() (*repoctx.Context, error) {
	return repoctx.Lookup(func() (string, error) { return s.ContextDir, nil })
}

func (s *Server) getContext(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, ContextOutput, error) {
	c, err := s.repoContext()
	if err != nil || c == nil {
		return nil, ContextOutput{}, err
	}
	return nil, ContextOutput{Found: true, WorkContext: app.LookupWorkContext(ctx, s.Lang, s.query(), c)}, nil
}

// promptScope is what a prompt works on: a project (the argument, else .asana.json's) or
// all my tasks.
type promptScope struct {
	// Project is the project's gid ("" for my tasks in every project); Name its name.
	Project, Name string
	// From says where the project came from, for the text ("" for the argument).
	From string
	// Task is .asana.json's task ("" if none).
	Task, TaskName string
}

func (s *Server) scope(ctx context.Context, arg string) (promptScope, error) {
	var sc promptScope
	c, err := s.repoContext()
	if err != nil {
		return sc, err
	}
	if arg == "" && c != nil {
		arg, sc.From = c.Project, c.Path
	}
	if c != nil && c.Task != "" {
		sc.Task = c.Task
		if d, err := s.query().GetTask(ctx, c.Task); err == nil {
			sc.TaskName = d.Name
		}
	}
	if arg == "" {
		return sc, nil
	}
	gid, err := s.query().ResolveProject(ctx, arg)
	if err != nil {
		return sc, fmt.Errorf("project: %w", err)
	}
	sc.Project, sc.Name = gid, gid
	if ps, err := s.query().ListProjects(ctx, false); err == nil {
		for _, p := range ps {
			if p.GID == gid {
				sc.Name = p.Name
			}
		}
	}
	return sc, nil
}

// prompt makes the handler of a prompt whose text is build(scope, today, readOnly, p).
// build names the tools by their public names: it passes its fixed text through p.Text
// before it puts the values (paths, names) in (Issue #258, design.md 3.2).
func (s *Server) prompt(build func(sc promptScope, today string, readOnly bool, p ToolPrefix) string) mcp.PromptHandler {
	return s.promptErrors(func(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		sc, err := s.scope(ctx, strings.TrimSpace(req.Params.Arguments["project"]))
		if err != nil {
			return nil, err
		}
		// Names come from Asana (through the cache): no terminal control characters.
		text := termsafe.String(build(sc, s.Now().Format("2006-01-02"), s.ReadOnly, s.ToolPrefix))
		return &mcp.GetPromptResult{Messages: []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: text}}}}, nil
	})
}

// target says what the prompt works on, and the arguments that select it in list_tasks.
func (sc promptScope) target() (what, args string) {
	if sc.Project == "" {
		return "my tasks (in every project)", `assignee: "me"`
	}
	what = fmt.Sprintf("the project %q (gid %s)", sc.Name, sc.Project)
	if sc.From != "" {
		what += ", as " + sc.From + " says"
	}
	return what, fmt.Sprintf(`project: "%s"`, sc.Project)
}

func (sc promptScope) taskLine() string {
	if sc.Task == "" {
		return ""
	}
	name := fmt.Sprintf("%q", sc.TaskName)
	if sc.TaskName == "" {
		name = "(not in the cache)"
	}
	return fmt.Sprintf("\nThe task .asana.json says is being worked on: %s (gid %s). Always cover it.", name, sc.Task)
}

// promptCommon is the end of the routine prompts, before writeRule. Its fixed text names
// the tool sync in backquotes, for --tool-prefix (Issue #258, design.md 3.1).
const promptCommon = "\n- First call `sync` to refresh the cache (offline, the cache will do; say so then)." +
	"\n- Name tasks by their name and gid. Write names as they are, even ones you cannot read." +
	"\n- Answer briefly, in the user's language."

func writeRule(readOnly bool) string {
	if readOnly {
		return "\n- This server is read-only. Only propose changes."
	}
	return "\n- Before changing Asana (update_task, add_comment, ...), list what you will do and get the user's approval first."
}

func standupPrompt(sc promptScope, today string, readOnly bool, p ToolPrefix) string {
	what, args := sc.target()
	return fmt.Sprintf(p.Text(`Today is %s. Write a standup report on %s.%s

1. Done yesterday: list_tasks with %s, completion: "completed", modified_within_days: 1 (completed since the day before %s).
2. To do today: list_tasks with %s, due_before: "today", the open ones, and the overdue ones (overdue: true).
3. Blockers: the overdue tasks, and the ones whose dependencies (the tasks they wait for, from get_task) are still open.

Make each a list of 3 to 5 lines.%s%s`), today, what, sc.taskLine(), args, today, args, p.Text(promptCommon), p.Text(writeRule(readOnly)))
}

func triagePrompt(sc promptScope, today string, readOnly bool, p ToolPrefix) string {
	what, args := sc.target()
	return fmt.Sprintf(p.Text(`Today is %s. Sort out the overdue tasks of %s.%s

1. list_tasks with %s, overdue: true.
2. For each, read its details and comments with get_task, and propose one of these with a reason: a new due date (due_on) / complete it / hand it over / if it is not needed, complete it and leave the reason in a comment.
3. Put it in a table (task, due date, proposal, reason).%s%s`), today, what, sc.taskLine(), args, p.Text(promptCommon), p.Text(writeRule(readOnly)))
}

func weeklyPrompt(sc promptScope, today string, readOnly bool, p ToolPrefix) string {
	what, args := sc.target()
	status := ""
	if sc.Project != "" {
		status = p.Text("\n4. When asked, draft a project status update (create_status_update) from this. Post it only after approval.")
	}
	return fmt.Sprintf(p.Text(`Today is %s. Review the past week of %s.%s

1. Done: list_tasks with %s, completion: "completed", modified_within_days: 7.
2. Late: list_tasks with %s, overdue: true.
3. Next week: list_tasks with %s, due_after: "tomorrow", due_before: "+7d". Also list the open tasks with no due date that moved lately (modified_within_days: 7).%s

Write a list under each heading, and end with one line on how things stand overall.%s%s`), today, what, sc.taskLine(), args, args, args, status, p.Text(promptCommon), p.Text(writeRule(readOnly)))
}

package mcpserver

import (
	"fmt"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
)

// What each tool is, in one place (Issue #385): its group, what it writes, what refuses it
// and what the hook may allow. addTool takes a tool's toolSpec, and every list by name
// (writeTools, remoteWriteTools, toolGroups, ...) is made of toolSpecs: a tool cannot be
// added without saying these, nor be in one list and forgotten in another.

// toolKind is what a tool writes. The zero value is none of them: a spec that does not say
// it is refused when the program starts (toolSpec.check).
type toolKind int

const (
	kindUnset toolKind = iota
	// kindRead writes nothing (a cache, a file --out-dir allows, or a word to the TUI
	// aside): also on a --read-only server, and readOnlyHint is said of it.
	kindRead
	// kindSync is sync alone: on every server, which it sends from only without
	// --read-only and --pull-only. Neither a read nor a write --allow-write names.
	kindSync
	// kindLocalWrite writes on this computer (the local-only data, views.toml, links, the
	// outbox's entries), and is not itself a write queued for Asana or GitHub: a refused
	// call makes no line in the record, but resolve_outbox's (auditDone).
	kindLocalWrite
	// kindRemoteWrite writes to Asana or GitHub, through the outbox or (Direct) at once.
	kindRemoteWrite
)

// writes reports whether a tool of the kind is a write tool: hidden by --read-only, and
// allowed one by one by --allow-write.
func (k toolKind) writes() bool { return k == kindLocalWrite || k == kindRemoteWrite }

// hint is a hint of a tool's annotations; hintUnsaid leaves it out (the client then takes
// the protocol's default).
type hint int

const (
	hintUnsaid hint = iota
	hintNo
	hintYes
)

func (h hint) ptr() *bool {
	if h == hintUnsaid {
		return nil
	}
	return ptr(h == hintYes)
}

// toolSpec is what a tool is.
type toolSpec struct {
	// Name is the internal name (without --tool-prefix).
	Name string
	// Group is one of groupOrder (--tools, Issue #314).
	Group string
	Kind  toolKind

	// Target is what kind of thing the target argument (auditTargetKeys) of a remote write
	// names, for its refused line ("" for none).
	Target string
	// DryRun: a remote write that has dry_run. Only its dry run writes nothing: dry_run
	// given to another tool is not one, and does not keep its refused line out of the
	// record (Issue #204).
	DryRun bool
	// Direct: a remote write made at once, not through the outbox. The app layer refuses it
	// with --pull-only (readmodel.ErrPullOnly) and when writes wait for approval
	// (approval.ErrDirect), so such a server does not list it, and refuses it by name.
	Direct bool
	// NotWithApproval: refused whatever its arguments when writes wait for approval (as
	// Direct ones are), and not listed then.
	NotWithApproval bool

	// Desk: it takes local-only (desk:) data itself; any other tool is refused it before it
	// runs (refuseDesk).
	Desk bool
	// Hook is when `asagao hook allow-local-only` may allow a call of it: with the
	// arguments that make it work on the desk only. nil: it always asks.
	Hook *app.LocalOnlyRule

	// Out: it writes a file with --out-dir (out), so it is not read-only there.
	Out bool
	// Destructive, Idempotent and OpenWorld are its annotations. A write says Destructive;
	// a remote write is always OpenWorld.
	Destructive hint
	Idempotent  bool
	OpenWorld   hint
}

// check is what is wrong with sp, a mistake of the program (nil: nothing).
func (sp toolSpec) check() error {
	bad := func(what string) error { return plainError("mcpserver: tool " + sp.Name + ": " + what) }
	remote := sp.Kind == kindRemoteWrite
	switch {
	case sp.Name == "":
		return bad("no name")
	case sp.Kind <= kindUnset || sp.Kind > kindRemoteWrite:
		return bad("its spec does not say what it writes (Kind)")
	case !slices.Contains(groupOrder, sp.Group):
		return bad(fmt.Sprintf("group %q is not one of groupOrder", sp.Group))
	case !remote && (sp.Target != "" || sp.DryRun || sp.Direct):
		return bad("Target, DryRun and Direct are a remote write's")
	case !sp.Kind.writes() && sp.NotWithApproval:
		return bad("NotWithApproval is a write's")
	case sp.Kind.writes() && sp.Destructive == hintUnsaid:
		return bad("a write says whether it is Destructive")
	case !sp.Kind.writes() && sp.Destructive != hintUnsaid:
		return bad("Destructive is a write's")
	case remote && sp.OpenWorld != hintUnsaid:
		return bad("a remote write is OpenWorld without saying so")
	case sp.Out && sp.Kind != kindRead:
		return bad("Out is a read's")
	}
	return nil
}

// annotations are the tool's annotations; outDir: the server has --out-dir.
func (sp toolSpec) annotations(outDir bool) *mcp.ToolAnnotations {
	if sp.Out && outDir {
		return &mcp.ToolAnnotations{}
	}
	world := sp.OpenWorld
	if sp.Kind == kindRemoteWrite {
		world = hintYes
	}
	return &mcp.ToolAnnotations{ReadOnlyHint: sp.Kind == kindRead, DestructiveHint: sp.Destructive.ptr(),
		IdempotentHint: sp.Idempotent, OpenWorldHint: world.ptr()}
}

// hookAlways is the rule of a tool that works on this computer only, whatever its
// arguments.
var hookAlways = &app.LocalOnlyRule{Always: true}

// toolSpecs are the tools, by group (in groupOrder; docs/mcp.md has the same table).
var toolSpecs = checkedSpecs([]toolSpec{
	// --- core: what the default server lists ---
	{Name: "list_tasks", Group: "core", Kind: kindRead, Desk: true, Out: true, Idempotent: true},
	{Name: "search_tasks", Group: "core", Kind: kindRead, Desk: true, Idempotent: true},
	{Name: "get_task", Group: "core", Kind: kindRead, Desk: true, Out: true},
	{Name: "list_projects", Group: "core", Kind: kindRead, Desk: true, Idempotent: true},
	{Name: "get_project", Group: "core", Kind: kindRead, Desk: true},
	{Name: "list_users", Group: "core", Kind: kindRead, Idempotent: true},
	{Name: "sync", Group: "core", Kind: kindSync, Idempotent: true, OpenWorld: hintYes},
	{Name: "sync_status", Group: "core", Kind: kindRead, Desk: true, Idempotent: true},
	{Name: "get_context", Group: "core", Kind: kindRead, Idempotent: true},
	{Name: "get_attachment", Group: "core", Kind: kindRead},
	// The activity of the local-only data: gids, when, who and what (Issue #267).
	{Name: "list_local_activity", Group: "core", Kind: kindRead, Desk: true, Hook: hookAlways, Idempotent: true},
	// Its projects may be local ones, listing Asana tasks by reference (Issue #319). No
	// Hook: it tells of Asana tasks.
	{Name: "list_task_changes", Group: "core", Kind: kindRead, Desk: true, Idempotent: true},
	{Name: "create_task", Group: "core", Kind: kindRemoteWrite, Destructive: hintNo, Desk: true,
		Hook: &app.LocalOnlyRule{Flag: "local_only", Desk: []string{"parent"}}},
	// The hook's DryRun: a dry run writes nothing, wherever it works (Issue #189); OnlyKeys:
	// an Asana task's local projects alone are never sent (Issue #313, design.md 8 章).
	{Name: "update_task", Group: "core", Kind: kindRemoteWrite, Target: "task", DryRun: true, Destructive: hintYes, Desk: true,
		Hook: &app.LocalOnlyRule{Desk: []string{"gid"}, DryRun: true,
			OnlyKeys: app.LocalOnlyKeys{Target: "gid", Lists: []string{"add_local_projects", "remove_local_projects"}}}},
	{Name: "move_task", Group: "core", Kind: kindRemoteWrite, Target: "task", Destructive: hintNo, Desk: true,
		Hook: &app.LocalOnlyRule{Desk: []string{"gid"}, DeskOrAbsent: []string{"project", "section"}}},
	{Name: "add_comment", Group: "core", Kind: kindRemoteWrite, Target: "task", DryRun: true, Destructive: hintNo, Desk: true,
		Hook: &app.LocalOnlyRule{Desk: []string{"gid"}, DryRun: true}},
	// A local thread is on this computer only, whatever its arguments (Issue #151).
	{Name: "add_local_comment", Group: "core", Kind: kindLocalWrite, Destructive: hintNo, OpenWorld: hintNo, Desk: true, Hook: hookAlways},
	{Name: "get_local_thread", Group: "core", Kind: kindRead, Desk: true, Hook: hookAlways},
	// No Hook: it posts to Asana (Issue #151 段 4).
	{Name: "send_comment_to_asana", Group: "core", Kind: kindRemoteWrite, Target: "comment", DryRun: true, Destructive: hintNo, Desk: true},
	{Name: "send_to_asana", Group: "core", Kind: kindRemoteWrite, Target: "task", DryRun: true, Destructive: hintNo, Desk: true},
	// Issue #294: allowed by its own name only (not by the five tools it makes, nor all of
	// them); each of its writes is checked as that tool (batchAllow). One refused line for
	// the batch: the error says which write.
	{Name: "write_batch", Group: "core", Kind: kindRemoteWrite, DryRun: true, Destructive: hintYes},
	{Name: "delete_task", Group: "core", Kind: kindRemoteWrite, Target: "task", DryRun: true, Destructive: hintYes, Desk: true,
		Hook: &app.LocalOnlyRule{Desk: []string{"gid"}}},
	{Name: "list_approvals", Group: "core", Kind: kindRead, Idempotent: true},
	{Name: "get_approval", Group: "core", Kind: kindRead, Idempotent: true},
	// It tells the TUI a place to open and writes no data (Issue #297); a local-only one too.
	{Name: "open_in_tui", Group: "core", Kind: kindRead, Desk: true},
	// A desk task takes pull requests linked by hand (Issue #263). No Hook: they may fetch
	// from GitHub, and an agent's links are kept apart.
	{Name: "link_pull_request", Group: "core", Kind: kindLocalWrite, Destructive: hintNo, OpenWorld: hintYes, Desk: true},
	{Name: "list_pull_request_links", Group: "core", Kind: kindRead, Out: true, Idempotent: true},

	// --- project ---
	{Name: "create_project", Group: "project", Kind: kindRemoteWrite, Destructive: hintNo, Desk: true},
	{Name: "update_project", Group: "project", Kind: kindRemoteWrite, Target: "project", Destructive: hintYes, Desk: true,
		Hook: &app.LocalOnlyRule{Desk: []string{"project"}}},
	{Name: "update_project_custom_fields", Group: "project", Kind: kindRemoteWrite, Target: "project", Destructive: hintYes},
	{Name: "update_project_brief", Group: "project", Kind: kindRemoteWrite, Target: "project", Destructive: hintYes},
	{Name: "create_status_update", Group: "project", Kind: kindRemoteWrite, Target: "project", Destructive: hintNo},
	{Name: "duplicate_project", Group: "project", Kind: kindRemoteWrite, Target: "project", Direct: true, Destructive: hintNo},
	{Name: "duplicate_task", Group: "project", Kind: kindRemoteWrite, Target: "task", Destructive: hintNo},
	{Name: "create_section", Group: "project", Kind: kindRemoteWrite, Target: "project", Destructive: hintNo, Desk: true,
		Hook: &app.LocalOnlyRule{Desk: []string{"project"}}},
	{Name: "rename_section", Group: "project", Kind: kindRemoteWrite, Target: "section", Destructive: hintNo, Desk: true,
		Hook: &app.LocalOnlyRule{Desk: []string{"project"}}},
	{Name: "move_section", Group: "project", Kind: kindRemoteWrite, Target: "section", Destructive: hintNo, Desk: true,
		Hook: &app.LocalOnlyRule{Desk: []string{"project"}}},
	{Name: "delete_section", Group: "project", Kind: kindRemoteWrite, Target: "section", DryRun: true, Destructive: hintYes, Desk: true,
		Hook: &app.LocalOnlyRule{Desk: []string{"project"}}},
	{Name: "set_parent", Group: "project", Kind: kindRemoteWrite, Target: "task", Destructive: hintNo, Desk: true,
		Hook: &app.LocalOnlyRule{Desk: []string{"gid"}, DeskOrAbsent: []string{"parent"}}}, // under a desk task, or top-level on the desk

	// --- local --- (no Hook: hookAlways asked)
	{Name: "copy_to_local", Group: "local", Kind: kindLocalWrite, Destructive: hintNo, Desk: true},
	{Name: "delete_local_project", Group: "local", Kind: kindLocalWrite, Destructive: hintYes, OpenWorld: hintNo, Desk: true},

	// --- template ---
	{Name: "list_project_templates", Group: "template", Kind: kindRead, OpenWorld: hintYes},
	{Name: "list_task_templates", Group: "template", Kind: kindRead, OpenWorld: hintYes},
	{Name: "create_task_from_template", Group: "template", Kind: kindRemoteWrite, Target: "project", Direct: true, Destructive: hintNo},
	{Name: "create_project_from_template", Group: "template", Kind: kindRemoteWrite, Direct: true, Destructive: hintNo},

	// --- time ---
	{Name: "list_time_entries", Group: "time", Kind: kindRead, OpenWorld: hintYes},
	{Name: "add_time_entry", Group: "time", Kind: kindRemoteWrite, Target: "task", Destructive: hintNo},
	{Name: "update_time_entry", Group: "time", Kind: kindRemoteWrite, Target: "time_entry", Destructive: hintYes},
	{Name: "delete_time_entry", Group: "time", Kind: kindRemoteWrite, Target: "time_entry", DryRun: true, Destructive: hintYes},

	// --- tag ---
	{Name: "list_tags", Group: "tag", Kind: kindRead, Idempotent: true},
	{Name: "update_tag", Group: "tag", Kind: kindRemoteWrite, Target: "tag", Destructive: hintYes},
	{Name: "delete_tag", Group: "tag", Kind: kindRemoteWrite, Target: "tag", DryRun: true, Destructive: hintYes},

	// --- view --- A view is a line of views.toml, on this computer only (Issue #242); a
	// local project has them too (Issue #284: app.ViewProject and ResolveView check its gid).
	{Name: "list_views", Group: "view", Kind: kindRead, Desk: true, Idempotent: true},
	// A new view is allowed by the hook, whatever its project; replacing one (overwrite),
	// renaming one or deleting one is asked, as it changes what the user's tabs show
	// (Issue #255).
	{Name: "save_view", Group: "view", Kind: kindLocalWrite, Destructive: hintYes, Idempotent: true, OpenWorld: hintNo, Desk: true,
		Hook: &app.LocalOnlyRule{Always: true, Unless: []string{"overwrite"}}},
	{Name: "rename_view", Group: "view", Kind: kindLocalWrite, Destructive: hintNo, OpenWorld: hintNo, Desk: true},
	{Name: "delete_view", Group: "view", Kind: kindLocalWrite, Destructive: hintYes, OpenWorld: hintNo, Desk: true},
	{Name: "list_saved_searches", Group: "view", Kind: kindRead, Idempotent: true},
	{Name: "run_saved_search", Group: "view", Kind: kindRead, Idempotent: true},
	{Name: "list_my_sections", Group: "view", Kind: kindRead, Idempotent: true},

	// --- agent_chat --- The conversations with the agent of [agent] are on this computer
	// only (Issue #262); a target may be a desk: one.
	{Name: "list_agent_chats", Group: "agent_chat", Kind: kindRead, Desk: true, Hook: hookAlways, Idempotent: true},
	{Name: "get_agent_chat", Group: "agent_chat", Kind: kindRead, Desk: true, Hook: hookAlways, Idempotent: true},
	// Making the proposals writes the desk only, but from another agent's answer: the hook
	// allows only its dry run (design-proposals.md 4 章). Not Desk: no argument is a gid.
	{Name: "apply_agent_chat_proposals", Group: "agent_chat", Kind: kindLocalWrite, Destructive: hintNo, OpenWorld: hintNo,
		Hook: &app.LocalOnlyRule{DryRun: true}},

	// --- inbox ---
	{Name: "list_inbox", Group: "inbox", Kind: kindRead, Idempotent: true},
	{Name: "mark_notifications", Group: "inbox", Kind: kindRemoteWrite, Destructive: hintNo, Idempotent: true},

	// --- attachment ---
	{Name: "upload_attachment", Group: "attachment", Kind: kindRemoteWrite, Target: "task", Destructive: hintYes},
	{Name: "delete_attachment", Group: "attachment", Kind: kindRemoteWrite, Target: "attachment", DryRun: true, Destructive: hintYes},

	// --- comment_edit ---
	{Name: "update_comment", Group: "comment_edit", Kind: kindRemoteWrite, Target: "comment", DryRun: true, Destructive: hintYes, Desk: true,
		Hook: &app.LocalOnlyRule{Desk: []string{"gid"}, DryRun: true}},
	{Name: "delete_comment", Group: "comment_edit", Kind: kindRemoteWrite, Target: "comment", DryRun: true, Destructive: hintYes, Desk: true,
		Hook: &app.LocalOnlyRule{Desk: []string{"gid"}, DryRun: true}},

	// --- github ---
	// No Hook: it writes to GitHub whatever its arguments.
	{Name: "send_to_github", Group: "github", Kind: kindRemoteWrite, Target: "task", DryRun: true, Destructive: hintNo, Desk: true},
	// A desk task's pull requests too. No Hook: it fetches the details from GitHub.
	{Name: "get_pull_request_reviews", Group: "github", Kind: kindRead, Desk: true},
	{Name: "unlink_pull_request", Group: "github", Kind: kindLocalWrite, Destructive: hintYes, OpenWorld: hintYes, Desk: true},

	// --- outbox ---
	// Not a write queued for Asana: it decides one that is. Its refusals are recorded as a
	// remote write's (resolveOutboxTool), and it is refused with approvals required
	// (app.RefuseWhenApproving).
	{Name: resolveOutboxTool, Group: "outbox", Kind: kindLocalWrite, NotWithApproval: true, Destructive: hintYes, OpenWorld: hintYes},

	// --- goal ---
	{Name: "list_goals", Group: "goal", Kind: kindRead},
	{Name: "get_goal", Group: "goal", Kind: kindRead},
	{Name: "list_portfolios", Group: "goal", Kind: kindRead},
	{Name: "get_portfolio", Group: "goal", Kind: kindRead},

	// --- watch --- (Issue #361) No Hook: a wait tells of Asana tasks, and a request's text
	// holds Asana's. A wait's projects may be local ones, and an answer is any text,
	// "desk:..." too.
	{Name: "wait_for_activity", Group: "watch", Kind: kindRead, Desk: true},
	{Name: "take_agent_request", Group: "watch", Kind: kindLocalWrite, Destructive: hintNo, OpenWorld: hintNo, Desk: true},
	{Name: "answer_agent_request", Group: "watch", Kind: kindLocalWrite, Destructive: hintNo, OpenWorld: hintNo, Desk: true},
})

// checkedSpecs is list by name. A spec that is wrong, or a name given twice, is a mistake
// of the program: it does not start.
func checkedSpecs(list []toolSpec) map[string]toolSpec {
	out := make(map[string]toolSpec, len(list))
	for _, sp := range list {
		if err := sp.check(); err != nil {
			panic(err)
		}
		if _, dup := out[sp.Name]; dup {
			panic("mcpserver: tool " + sp.Name + " is in toolSpecs twice")
		}
		out[sp.Name] = sp
	}
	return out
}

// specOf is the spec of the tool name, to give to addTool. A name toolSpecs lacks panics.
func specOf(name string) toolSpec {
	sp, ok := toolSpecs[name]
	if !ok {
		panic("mcpserver: tool " + name + " is not in toolSpecs (toolspec.go)")
	}
	return sp
}

// toolsWhere are the names of the tools is takes.
func toolsWhere(is func(toolSpec) bool) map[string]bool {
	out := map[string]bool{}
	for n, sp := range toolSpecs {
		if is(sp) {
			out[n] = true
		}
	}
	return out
}

// The lists by name, all made of toolSpecs.
var (
	// writeTools are the tools that write (Asana, GitHub, the outbox, the local-only data).
	// One --allow-write does not allow is not listed and is refused by name. addTool does
	// not register one on a --read-only server (it panics).
	writeTools = toolsWhere(func(sp toolSpec) bool { return sp.Kind.writes() })

	// readTools are the tools that write nothing, sync aside: to say why --allow-write
	// does not take one.
	readTools = toolsWhere(func(sp toolSpec) bool { return sp.Kind == kindRead })

	// pullOnlyHidden are the write tools `asagao mcp --pull-only` hides (Issue #272,
	// design.md 3.2): they are not listed and are refused by name, writing nothing.
	pullOnlyHidden = toolsWhere(func(sp toolSpec) bool { return sp.Direct })

	// approvalHidden are the write tools a server whose writes waited for approval when it
	// started does not list (Issue #314, design.md 4). They are refused by name, writing
	// nothing.
	approvalHidden = toolsWhere(func(sp toolSpec) bool { return sp.Direct || sp.NotWithApproval })

	// remoteWriteTools are the tools that write to Asana or GitHub, with what kind of thing
	// their target argument (auditTargetKeys) names ("" for none). A call of one that works
	// on the local-only data alone (LocalOnlyHookRules), or is a dry run (dryRunTools) the
	// server allows, is not refused.
	remoteWriteTools = func() map[string]string {
		out := map[string]string{}
		for n, sp := range toolSpecs {
			if sp.Kind == kindRemoteWrite {
				out[n] = sp.Target
			}
		}
		return out
	}()

	// dryRunTools are the tools of remoteWriteTools that have dry_run.
	dryRunTools = toolsWhere(func(sp toolSpec) bool { return sp.DryRun })

	// deskTools are the tools that take local-only data themselves (design.md 3 章,
	// ツールごとの扱い); every other tool refuses it (refuseDesk).
	deskTools = toolsWhere(func(sp toolSpec) bool { return sp.Desk })

	// toolGroups is each tool's group, by its internal name (design.md 1.1); toolNameList
	// is made of its keys.
	toolGroups = func() map[string]string {
		out := map[string]string{}
		for n, sp := range toolSpecs {
			out[n] = sp.Group
		}
		return out
	}()

	// LocalOnlyHookRules are the tools `asagao hook allow-local-only` may allow, each with
	// the arguments that make a call of it work on the desk only (app.LocalOnlyRule).
	LocalOnlyHookRules = func() map[string]app.LocalOnlyRule {
		out := map[string]app.LocalOnlyRule{}
		for n, sp := range toolSpecs {
			if sp.Hook != nil {
				out[n] = *sp.Hook
			}
		}
		return out
	}()
)

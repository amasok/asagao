package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/mcpserver"
	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/tuictl"
	"github.com/amasok/asagao/internal/xdg"
)

func (a *app) mcpCmd() *cobra.Command {
	var readOnly, pullOnly, requireConfirm bool
	var outDir, toolPrefix string
	var allowWrite, tools []string
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run as an MCP server (stdio)",
		Long: `An MCP server, for MCP clients such as Claude Code to use asagao's data.

To register it (Claude Code):
  claude mcp add asana -- asagao mcp
  claude mcp add asana -- asagao mcp --read-only   # no write tools (sync only fetches)
  claude mcp add -s user asana -- asagao mcp --pull-only   # writes are queued, never sent (you send them with asagao sync)
  claude mcp add -s user asana -- asagao mcp --require-confirm   # custom fields and comments need a dry run's confirm token
  claude mcp add -s user asana -- asagao mcp --allow-write 'update_task:append_custom_fields=PR' --allow-write add_comment

By default only the core tools are listed (27: reading and writing tasks, comments, the local
thread, approvals, pull request links). --tools (or [mcp] tools in config.toml) picks the groups:
  claude mcp add -s user asana -- asagao mcp --tools core,time,view
Groups: core, project, local, template, time, tag, view, agent_chat, inbox, attachment,
comment_edit, github, outbox, goal, watch (wait for what you do); a tool's name adds that tool;
all lists every tool.
A tool not listed is refused when called. --tools replaces [mcp] tools.

With --allow-write (any number of times), only the writes named are allowed; the other write tools are not listed
and are refused. Each value is a write tool (add_comment), update_task:<argument> (update_task:completed), or
update_task:custom_fields=<field>,<field> / update_task:append_custom_fields=<field> (by name or gid; gh:<field>
for a GitHub item's field, custom_fields only). Reads and sync need no allowance; sync still sends the whole outbox
(use --pull-only, or --read-only, to send nothing). It cannot be used with --read-only. Register it with -s user,
where an agent cannot change it.

With --pull-only, the server sends nothing to Asana or GitHub: the writes are applied to the local data and queued
(also the send tools: send_to_asana, send_to_github, send_comment_to_asana), and sync only fetches. The changes
are sent when you sync (the TUI or asagao sync), yours and the agent's alike. The tools that write Asana at once
(create_task_from_template, create_project_from_template, duplicate_project) are not listed and are refused.
It can be used with --allow-write, but not with --read-only (which sends nothing either, and has no write tools).

With --require-confirm (or [write] require_confirm = true in config.toml, which the CLI follows too),
update_task's custom_fields / append_custom_fields of an Asana task and add_comment / update_comment / delete_comment
on Asana are refused without the confirm token of a dry run. Nothing else is covered (local-only tasks and comments,
GitHub items, names and other changes are not). It is a guard rail, not a boundary: register it in the user's settings
(-s user), not in a project's .mcp.json an agent can edit, and use the setting if agents may run the CLI.

With --require-approval (or ASAGAO_REQUIRE_APPROVAL=1 in its environment, or [write] approval = "required" in
config.toml, which the CLI follows too), every write
of a call waits for the user's approval in the TUI and is not sent until then; the outbox tools are refused, and so
are the writes that would go to Asana at once (project creation and the like).

Reads come from the local store, so they are fast and work offline.
Writes go through the outbox (changes not sent yet), as in the TUI, and are sent to Asana at once when online
(not with --pull-only).

upload_attachment can send only files in the folder it was started in (except /, the home folder and hidden folders in it),
~/Downloads, ~/Desktop, and the folders listed in [mcp] upload_dirs of config.toml.
Hidden files and folders, and asagao's own settings, data and cache, cannot be sent.

With --out-dir, out of list_tasks and get_task writes the result to a .json in that folder
(to hand it to another tool or container without going through the conversation). Make a folder only for this and pass it.
/, the home folder, folders starting with . and what is in them, ~/Library, folders with .git, and folders others can write to are refused.
Only files it wrote before (0600) are overwritten. It writes even with --read-only.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			// --tool-prefix is checked first (Issue #258), then --allow-write (Issue #188):
			// a wrong value stops here, before anything starts
			prefix, err := mcpserver.ParseToolPrefix(toolPrefix)
			if err != nil {
				return err
			}
			if readOnly && pullOnly { // --read-only already sends nothing (Issue #272)
				return i18n.Errorf(tMCPReadOnlyPullOnly)
			}
			if readOnly && len(allowWrite) > 0 {
				return i18n.Errorf(tMCPReadOnlyAllowWrite)
			}
			if pullOnly { // a tool --pull-only hides cannot be used even if allowed
				if err := mcpserver.CheckPullOnlyAllow(allowWrite); err != nil {
					return err
				}
			}
			allow, err := mcpserver.ParseAllowWrite(allowWrite)
			if err != nil {
				return allowWritePrefixed(err, prefix, allowWrite)
			}
			// --tools, else [mcp] tools, else core (Issue #314, design.md 2.1, 3.2)
			toolSet, err := a.mcpToolSet(cmd.Flags().Changed("tools"), tools, allow, prefix, cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			var out *privfile.Dir
			if outDir != "" { // checked before anything starts: a wrong folder stops here
				if out, err = privfile.OpenDir(outDir, xdg.OwnDirs()); err != nil {
					return fmt.Errorf("--out-dir: %w", err)
				}
			}
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			s := a.mcpServer(mcpOptions{readOnly: readOnly, pullOnly: pullOnly, requireConfirm: requireConfirm, allow: allow, out: out, toolPrefix: prefix, tools: toolSet})
			s.SetUseCases(st.App)
			// The connection outlives the tool call that makes it, so it lives with the
			// server's context, not the request's (token refresh may write to 1Password).
			// Offline, it gives the attachments downloaded before.
			s.Remote = a.remote(ctx, st)
			// a field no project of the cache has is likely a typo: said, not refused
			if unknown, err := s.UnknownAllowedFields(ctx); err == nil && len(unknown) > 0 {
				quoted := make([]string, len(unknown))
				for i, n := range unknown {
					quoted[i] = strconv.Quote(termsafe.String(n))
				}
				fmt.Fprintln(cmd.ErrOrStderr(), tMCPUnknownFields.F(a.lang, strings.Join(quoted, ", ")))
			}
			if p := prefix.String(); p != "" { // one line, kept in the client's log
				fmt.Fprintln(cmd.ErrOrStderr(), tMCPToolPrefixNotice.F(a.lang, p))
			}
			s.StoreMoved = storeMoved(a.storePath(), tMCPStoreMoved)
			defer s.StopWatching() // (before the store is closed)
			return s.New(ctx).Run(ctx, &mcp.StdioTransport{})
		},
	}
	cmd.Flags().StringVar(&outDir, "out-dir", "", "Folder that out of list_tasks and get_task writes to (a folder only for this; without it, out cannot be used)")
	cmd.Flags().BoolVar(&readOnly, "read-only", false, "Disable the write tools (create_task / update_task / add_comment and others) and make sync only fetch (changes not sent yet are not sent; see also --pull-only)")
	cmd.Flags().BoolVar(&pullOnly, "pull-only", false, "Send nothing to Asana or GitHub: the writes are only queued (you send them with asagao sync or the TUI) and sync only fetches; the tools that write Asana at once are hidden")
	// StringArray, not StringSlice: a value's commas separate fields, not values
	cmd.Flags().StringArrayVar(&allowWrite, "allow-write", nil, "Allow only this write (repeatable): a write tool, update_task:<argument>, or update_task:custom_fields=<field>,<field> (see above); the other write tools are hidden and refused")
	cmd.Flags().StringArrayVar(&tools, "tools", nil, "List only these groups of tools (repeatable, or joined by \",\"): core, project, local, template, time, tag, view, agent_chat, inbox, attachment, comment_edit, github, outbox, goal, watch, a tool's name, or all (default: [mcp] tools, else core)")
	cmd.Flags().StringVar(&toolPrefix, "tool-prefix", "", "Start the names of the tools and prompts the client sees with this (a-z, 0-9 and _, at most 16 characters; e.g. asagao_). --allow-write and the record of the writes keep the names without it")
	cmd.Flags().BoolVar(&requireConfirm, "require-confirm", false, "Refuse custom field changes of Asana tasks and comments on Asana without the confirm token of a dry run (also on when [write] require_confirm is; this flag cannot turn it off)")
	// --require-approval is the root's flag (Issue #250): asagao mcp --require-approval reads it as before.
	return cmd
}

// mcpOptions are asagao mcp's own flags, for mcpServer.
type mcpOptions struct {
	readOnly, pullOnly, requireConfirm bool
	allow                              *mcpserver.WriteAllow
	out                                *privfile.Dir
	toolPrefix                         mcpserver.ToolPrefix
	tools                              *mcpserver.ToolSet // nil: every tool
}

// mcpToolSet is the tools asagao mcp lists (Issue #314, design.md 2.1): --tools when it is
// given (flagSet; [mcp] tools is not read then), else [mcp] tools, else core. The write
// tools --allow-write names are added whatever their group, each said on stderr, and a
// set without core is said too (it does not stop the server).
func (a *app) mcpToolSet(flagSet bool, flag []string, allow *mcpserver.WriteAllow, prefix mcpserver.ToolPrefix, stderr io.Writer) (*mcpserver.ToolSet, error) {
	var set *mcpserver.ToolSet
	var err error
	switch {
	case flagSet:
		if set, err = mcpserver.ParseToolSet(flag); err != nil {
			return nil, toolsPrefixed(err, prefix, flag)
		}
	case a.cfg.MCP.Tools != nil:
		values := *a.cfg.MCP.Tools
		if set, err = mcpserver.ParseToolSetConfig(values); err != nil {
			return nil, toolsPrefixed(err, prefix, values)
		}
	default:
		set, _ = mcpserver.ParseToolSet([]string{"core"})
	}
	for _, tool := range set.AddAllowed(allow) {
		fmt.Fprintln(stderr, tMCPToolsAllowAdded.F(a.lang, tool, mcpserver.ToolGroup(tool)))
	}
	if missing := set.MissingCore(); len(missing) > 2 {
		fmt.Fprintln(stderr, tMCPToolsNoCore.F(a.lang, strings.Join(missing[:2], tMCPToolsSep.In(a.lang))))
	} else if len(missing) > 0 { // nearly all of core is there: only what is not
		fmt.Fprintln(stderr, tMCPToolsCoreLacks.F(a.lang, strings.Join(missing, tMCPToolsSep.In(a.lang))))
	}
	return set, nil
}

// toolsPrefixed is err of ParseToolSet, or the error that a value is a tool by its name
// with --tool-prefix (design.md 2.2): --tools takes the names without it.
func toolsPrefixed(err error, prefix mcpserver.ToolPrefix, values []string) error {
	for _, raw := range values {
		for _, v := range strings.Split(raw, ",") {
			if name, ok := prefix.InternalTool(strings.TrimSpace(v)); ok {
				return i18n.Errorf(tMCPToolsPrefixed, name)
			}
		}
	}
	return err
}

// allowWritePrefixed is err of ParseAllowWrite, with a sentence when a value is a tool
// by its name with --tool-prefix (design.md 1): --allow-write takes the names without it.
// What is refused stays the same.
func allowWritePrefixed(err error, prefix mcpserver.ToolPrefix, values []string) error {
	for _, v := range values {
		tool, _, _ := strings.Cut(strings.TrimSpace(v), ":")
		if name, ok := prefix.InternalTool(strings.TrimSpace(tool)); ok {
			return i18n.Errorf(tMCPAllowWritePrefixed, err, name)
		}
	}
	return err
}

// mcpServer is the MCP server of asagao mcp, without the store's App and the Remote over it
// (the command opens the store). Its writes wait for the user's approval with
// --require-approval or ASAGAO_REQUIRE_APPROVAL, decided once at the start (Issue #250);
// the settings are read again for each call.
func (a *app) mcpServer(o mcpOptions) *mcpserver.Server {
	cwd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	upload := mcpserver.NewUploadPolicy(cwd, home, a.cfg.MCP.ExpandedUploadDirs(),
		xdg.OwnDirs())
	contextDir := "" // where .asana.json is looked for from
	if !a.noContext {
		contextDir, _ = getwd()
	}
	tuiFolder := "/" // open_in_tui chooses the TUI by the server's folder (Issue #297)
	if cwd != "" {
		tuiFolder = tuictl.RealPath(cwd)
	}
	return &mcpserver.Server{
		ContextDir: contextDir,
		TUIStore:   tuictl.StoreMark(a.storePath()),
		TUIFolder:  tuiFolder,
		Upload:     upload,
		ReadOnly:   o.readOnly,
		// nothing is sent, the writes are queued (Issue #272)
		PullOnly: o.pullOnly,
		// goals and portfolios are listed only once Asana told the plan offers them (Issue #239)
		ProbePlan: true,
		// a confirm token for custom fields and comments (Issue #189)
		RequireConfirm: o.requireConfirm,
		// the writes wait for the user's approval (Issues #246, #250)
		RequireApproval: a.requireApproval || a.envRequireApproval,
		// the lane of the approvals a call gives none to (Issue #303)
		Lane:       a.lane,
		CacheDir:   filepath.Join(xdg.CacheDir(), "attachments"),
		Version:    currentBuild().Version,
		AuthScopes: a.cfg.Auth.Scopes,
		Searches:   a.wiring.Searches,
		Views:      a.wiring.Views,
		Lang:       a.lang,
		// what is deleted or overwritten of the local-only data is kept there
		BackupDir: backupDir(),
		OutDir:    o.out,
		// the record of the writes: the server is the process's entry point (mcp, then
		// mcp:<the client's name>), says who calls each tool, and tells in note what
		// the record could not write (Issue #190)
		Audit:      a.wiring.Audit,
		AllowWrite: o.allow,
		// the names the client sees and calls (Issue #258)
		ToolPrefix: o.toolPrefix,
		// the groups of tools listed (Issue #314)
		Tools: o.tools,
	}
}

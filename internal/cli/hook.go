package cli

import (
	"encoding/json"
	"io"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/mcpserver"
	"github.com/amasok/asagao/internal/settings"
)

// maxHookInput bounds what a hook reads from its standard input.
const maxHookInput = 1 << 20

// hookInput is the part of Claude Code's PreToolUse hook input the hook reads.
type hookInput struct {
	ToolName  string         `json:"tool_name"`
	ToolInput map[string]any `json:"tool_input"`
}

// hookAllow is Claude Code's PreToolUse hook output that allows the call without asking.
type hookAllow struct {
	HookSpecificOutput struct {
		HookEventName            string `json:"hookEventName"`
		PermissionDecision       string `json:"permissionDecision"`
		PermissionDecisionReason string `json:"permissionDecisionReason"`
	} `json:"hookSpecificOutput"`
}

func (a *app) hookCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "hook",
		Short: "Commands called from hooks of Claude Code and the like",
		Args:  cobra.NoArgs,
		// A hook runs before every tool call: it reads no settings and moves no folders.
		// The language comes from the environment alone (ASAGAO_LANG, then auto).
		PersistentPreRunE: func(*cobra.Command, []string) error {
			a.decideLang(settings.Config{})
			return nil
		},
	}
	var server, toolPrefix string
	allow := &cobra.Command{
		Use:   "allow-local-only",
		Short: "Allow MCP calls that work on local-only (desk:) data without asking (a Claude Code PreToolUse hook)",
		Long: `Read the input (JSON) of a Claude Code PreToolUse hook from stdin, and print "allow" to stdout only when
the call of an asagao MCP server tool works on local-only (desk:) data alone. Otherwise it prints nothing
and leaves it to the usual confirmation (it never denies).

Only fixed tools are allowed (create_task, update_task, delete_task, move_task, set_parent,
add_comment, update_comment, delete_comment, the 4 section tools, update_project), and only when fixed
arguments start with desk:. send_to_asana, copy_to_local, delete_local_project and tools not in the list
are never allowed, whatever the arguments.

update_task, add_comment, update_comment and delete_comment are also allowed with dry_run true (the JSON
boolean) and no confirm, wherever they work: a dry run writes nothing, so the user is asked once, at the
call with the confirm token. Input with a key given twice is never allowed.

--server is the name given with claude mcp add (tool names are mcp__<name>__<tool>).

--tool-prefix is the value given to asagao mcp --tool-prefix (tool names are then mcp__<name>__<prefix><tool>):
the hook looks up the tool by what follows the prefix, and never allows a name without it. Without it, the
hook allows nothing of a server started with --tool-prefix (the user is asked as usual). A wrong value prints
nothing to stdout, one line to stderr, and exits with 1 (Claude Code then asks as usual).`,
		Example: `  # in hooks.PreToolUse of settings.json, with matcher "mcp__asana__.*":
  asagao hook allow-local-only --server asana
  # for a server started with asagao mcp --tool-prefix asagao_:
  asagao hook allow-local-only --server asana --tool-prefix asagao_`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// checked as asagao mcp checks it (design.md 4.2), before the input is read
			prefix, err := mcpserver.ParseToolPrefix(toolPrefix)
			if err != nil {
				return err
			}
			b, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), maxHookInput))
			if err != nil {
				return nil // nothing said: Claude Code asks as usual
			}
			var in hookInput
			if usecase.DuplicateKeys(b) || json.Unmarshal(b, &in) != nil || !mcpserver.AllowLocalOnlyCall(server, prefix, in.ToolName, in.ToolInput) {
				return nil
			}
			var out hookAllow
			out.HookSpecificOutput.HookEventName = "PreToolUse"
			out.HookSpecificOutput.PermissionDecision = "allow"
			out.HookSpecificOutput.PermissionDecisionReason = "asagao: this call works on local-only (desk:) data only, or is a dry run that writes nothing"
			return json.NewEncoder(cmd.OutOrStdout()).Encode(out)
		},
	}
	allow.Flags().StringVar(&server, "server", usecase.DefaultHookServer, "Name of the MCP server (the name given with claude mcp add)")
	allow.Flags().StringVar(&toolPrefix, "tool-prefix", "", "The value given to asagao mcp --tool-prefix (tool names are mcp__<server>__<prefix><tool>)")
	cmd.AddCommand(allow)
	return cmd
}

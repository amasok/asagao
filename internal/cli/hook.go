package cli

import (
	"encoding/json"
	"io"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/mcpserver"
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
		Short: "Claude Code などのフックから呼ぶコマンド",
		Args:  cobra.NoArgs,
		// A hook runs before every tool call: it reads no settings and moves no folders.
		PersistentPreRunE: func(*cobra.Command, []string) error { return nil },
	}
	var server string
	allow := &cobra.Command{
		Use:   "allow-local-only",
		Short: "手元だけ (desk:) に効く MCP の呼び出しを、確認なしで許可する (Claude Code の PreToolUse フック)",
		Long: `Claude Code の PreToolUse フックの入力 (JSON) を標準入力から読み、asagao の MCP サーバーのツールの
呼び出しが手元だけ (desk:) に効くときだけ、「許可」を標準出力に出します。それ以外は何も出力せず、
ふつうの確認に任せます (拒否はしません)。

許可するのは決まったツールだけで (create_task・update_task・delete_task・move_task・set_parent・
add_comment・update_comment・delete_comment・セクションの 4 つ・update_project)、決まった引数が
desk: で始まるときだけです。send_to_asana・copy_to_local・delete_local_project と、一覧に無いツールは、
どんな引数でも許可しません。

--server は claude mcp add で付けた登録名です (ツール名は mcp__<登録名>__<ツール>)。`,
		Example: `  settings.json の hooks.PreToolUse に、matcher "mcp__asana__.*" で
  asagao hook allow-local-only --server asana`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			b, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), maxHookInput))
			if err != nil {
				return nil // nothing said: Claude Code asks as usual
			}
			var in hookInput
			if json.Unmarshal(b, &in) != nil || !mcpserver.AllowLocalOnlyCall(server, in.ToolName, in.ToolInput) {
				return nil
			}
			var out hookAllow
			out.HookSpecificOutput.HookEventName = "PreToolUse"
			out.HookSpecificOutput.PermissionDecision = "allow"
			out.HookSpecificOutput.PermissionDecisionReason = "asagao: this call works on local-only (desk:) data only"
			return json.NewEncoder(cmd.OutOrStdout()).Encode(out)
		},
	}
	allow.Flags().StringVar(&server, "server", usecase.DefaultHookServer, "MCP サーバーの登録名 (claude mcp add で付けた名前)")
	cmd.AddCommand(allow)
	return cmd
}

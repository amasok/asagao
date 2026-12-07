package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/mcpserver"
	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/xdg"
)

func (a *app) mcpCmd() *cobra.Command {
	var readOnly, requireConfirm bool
	var outDir string
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run as an MCP server (stdio)",
		Long: `An MCP server, for MCP clients such as Claude Code to use asagao's data.

To register it (Claude Code):
  claude mcp add asana -- asagao mcp
  claude mcp add asana -- asagao mcp --read-only   # no write tools (sync only fetches)
  claude mcp add -s user asana -- asagao mcp --require-confirm   # custom fields and comments need a dry run's confirm token

With --require-confirm (or [write] require_confirm = true in config.toml, which the CLI follows too),
update_task's custom_fields / append_custom_fields of an Asana task and add_comment / update_comment / delete_comment
on Asana are refused without the confirm token of a dry run. Nothing else is covered (local-only tasks and comments,
GitHub items, names and other changes are not). It is a guard rail, not a boundary: register it in the user's settings
(-s user), not in a project's .mcp.json an agent can edit, and use the setting if agents may run the CLI.

Reads come from the local store, so they are fast and work offline.
Writes go through the outbox (changes not sent yet), as in the TUI, and are sent to Asana at once when online.

upload_attachment can send only files in the folder it was started in (except /, the home folder and hidden folders in it),
~/Downloads, ~/Desktop, and the folders listed in [mcp] upload_dirs of config.toml.
Hidden files and folders, and asagao's own settings, data and cache, cannot be sent.

With --out-dir, out of list_tasks and get_task writes the result to a .json in that folder
(to hand it to another tool or container without going through the conversation). Make a folder only for this and pass it.
/, the home folder, folders starting with . and what is in them, ~/Library, folders with .git, and folders others can write to are refused.
Only files it wrote before (0600) are overwritten. It writes even with --read-only.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			var out *privfile.Dir
			if outDir != "" { // checked before anything starts: a wrong folder stops here
				var err error
				if out, err = privfile.OpenDir(outDir, xdg.OwnDirs()); err != nil {
					return fmt.Errorf("--out-dir: %w", err)
				}
			}
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			cwd, _ := os.Getwd()
			home, _ := os.UserHomeDir()
			upload := mcpserver.NewUploadPolicy(cwd, home, a.cfg.MCP.ExpandedUploadDirs(),
				xdg.OwnDirs())
			contextDir := "" // where .asana.json is looked for from
			if !a.noContext {
				contextDir, _ = getwd()
			}
			s := &mcpserver.Server{
				ContextDir: contextDir,
				Upload:     upload,
				App:        st.App,
				ReadOnly:   readOnly,
				// a confirm token for custom fields and comments (Issue #189)
				RequireConfirm: requireConfirm,
				CacheDir:       filepath.Join(xdg.CacheDir(), "attachments"),
				Version:        currentBuild().Version,
				AuthScopes:     a.cfg.Auth.Scopes,
				Searches:       a.wiring.Searches,
				Lang:           a.lang,
				// what is deleted or overwritten of the local-only data is kept there
				BackupDir: backupDir(),
				OutDir:    out,
				// The connection outlives the tool call that makes it, so it lives with the
				// server's context, not the request's (token refresh may write to 1Password).
				// Offline, it gives the attachments downloaded before.
				Remote: a.remote(ctx, st),
				// the record of the writes: the server is the process's entry point (mcp, then
				// mcp:<the client's name>), says who calls each tool, and tells in note what
				// the record could not write (Issue #190)
				Audit: a.wiring.Audit,
			}
			return s.New().Run(ctx, &mcp.StdioTransport{})
		},
	}
	cmd.Flags().StringVar(&outDir, "out-dir", "", "Folder that out of list_tasks and get_task writes to (a folder only for this; without it, out cannot be used)")
	cmd.Flags().BoolVar(&readOnly, "read-only", false, "Disable the write tools (create_task / update_task / add_comment and others) and make sync only fetch (changes not sent yet are not sent)")
	cmd.Flags().BoolVar(&requireConfirm, "require-confirm", false, "Refuse custom field changes of Asana tasks and comments on Asana without the confirm token of a dry run (also on when [write] require_confirm is; this flag cannot turn it off)")
	return cmd
}

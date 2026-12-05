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
	var readOnly bool
	var outDir string
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "MCP サーバーとして起動する（stdio）",
		Long: `Claude Code などの MCP クライアントから asagao のデータを使うための MCP サーバーです。

登録例（Claude Code）:
  claude mcp add asana -- asagao mcp
  claude mcp add asana -- asagao mcp --read-only   # 書き込みツールを無効化（sync は取得のみ）

読み取りはローカルストアから行うので、高速でオフラインでも動きます。
書き込みは TUI と同じ「未送信の変更」を通り、オンラインならすぐに Asana へ送ります。

upload_attachment で送れるのは、起動したフォルダ（/・ホームフォルダ・その隠しフォルダを除く）、
~/Downloads、~/Desktop と、config.toml の [mcp] upload_dirs に書いたフォルダの中のファイルだけです。
隠しファイル・隠しフォルダと、asagao 自身の設定・データ・キャッシュは送れません。

--out-dir を付けると、list_tasks と get_task の out で、結果をそのフォルダの中の .json に書き出せます
（会話を通さずに、別のツールやコンテナに渡すため）。書き出し専用のフォルダを作って渡してください。
/・ホームフォルダ・. で始まるフォルダとその中・~/Library・.git のあるフォルダ・ほかの人も書けるフォルダは使えません。
上書きするのは、前に書き出したファイル（0600）だけです。--read-only でも書き出せます。`,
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
				CacheDir:   filepath.Join(xdg.CacheDir(), "attachments"),
				Version:    currentBuild().Version,
				AuthScopes: a.cfg.Auth.Scopes,
				Searches:   a.wiring.Searches,
				// what is deleted or overwritten of the local-only data is kept there
				BackupDir: backupDir(),
				OutDir:    out,
				// The connection outlives the tool call that makes it, so it lives with the
				// server's context, not the request's (token refresh may write to 1Password).
				// Offline, it gives the attachments downloaded before.
				Remote: a.remote(ctx, st),
			}
			return s.New().Run(ctx, &mcp.StdioTransport{})
		},
	}
	cmd.Flags().StringVar(&outDir, "out-dir", "", "list_tasks・get_task の out で書き出すフォルダ（書き出し専用のフォルダ。省くと out は使えない）")
	cmd.Flags().BoolVar(&readOnly, "read-only", false, "書き込みツール（create_task / update_task / add_comment など）を無効にし、sync は取得だけにする（未送信の変更は送らない）")
	return cmd
}

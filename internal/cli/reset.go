package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
	"github.com/amasok/asagao/internal/xdg"
)

// backupDir is where unsent changes are written before a reset.
func backupDir() string { return filepath.Join(xdg.DataDir(), "backups") }

func (a *app) resetCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "reset",
		Short: "Reset the local data (when using another Asana account)",
		Long: "Delete all the local data: tasks, projects, changes not sent yet and so on. The login is kept.\n" +
			"The next sync brings in the data of the logged-in account again.\n" +
			"With changes not sent yet, --force is needed. Before deleting, the changes not sent yet and the record of discarded changes\n" +
			"are written to a JSON file automatically (if that fails, nothing is deleted).",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			// --force agrees to delete whatever is unsent when it runs (the count is shown
			// without it, and afterwards with the backup and in `outbox discarded`).
			upTo := int64(0)
			if force {
				upTo = readmodel.AnyUnsent
			}
			res, err := st.App.Reset(ctx, backupDir(), upTo, time.Now())
			switch {
			case errors.Is(err, readmodel.ErrUnsentChanges):
				return fmt.Errorf("Asana に送っていない変更が %d 件あり、初期化すると消えます。"+
					"消した変更の内容は、初期化の後も `asagao outbox discarded` で確認できます（JSON ファイルにも自動でバックアップします）。"+
					"今の内容は `asagao outbox list` で見られます。よろしければ --force を付けて実行してください", res.Unsent)
			case isErr(err, readmodel.ErrPushBusy):
				return errors.New("別の asagao が同期・送信中のため初期化できません。終わってからやり直してください")
			case err != nil:
				return err
			}
			if a.json {
				return a.printJSON(res)
			}
			out := cmd.OutOrStdout()
			fmt.Fprintln(out, "ローカルのデータを初期化しました。次の `asagao sync` で、ログイン中のアカウントのデータを取り込みます")
			if res.BackupPath != "" {
				fmt.Fprintf(out, "消す前に、未送信の変更 %d 件と破棄した変更の記録を書き出しました: %s\n", res.Unsent, res.BackupPath)
			}
			if res.Unsent > 0 {
				fmt.Fprintln(out, "消した変更の内容は `asagao outbox discarded` でも確認できます")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "Reset even with changes not sent yet (they are backed up automatically first)")
	return cmd
}

// accountChanged explains readmodel.ErrAccountChanged with the number of unsent changes.
func accountChanged(ctx context.Context, st *Local) error {
	n, _ := st.App.Query().UnsentCount(ctx)
	return fmt.Errorf("%s: %w", format.AccountChangedHelp(i18n.Default(), n, "asagao reset"), readmodel.ErrAccountChanged)
}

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
	var yes bool
	cmd := &cobra.Command{
		Use:   "reset",
		Short: "Reset the local data (when using another Asana account)",
		Long: "Delete all the local data: tasks, projects, changes not sent yet and so on. The login is kept.\n" +
			"The next sync brings in the data of the logged-in account again.\n" +
			"With changes not sent yet, --yes is needed (--force works the same). Before deleting, the changes not sent yet and the record of discarded changes\n" +
			"are written to a JSON file automatically (if that fails, nothing is deleted).",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			// --yes (or --force) agrees to delete whatever is unsent when it runs (the count
			// is shown without it, and afterwards with the backup and in `outbox discarded`).
			upTo := int64(0)
			if yes {
				upTo = readmodel.AnyUnsent
			}
			res, err := st.App.Reset(ctx, backupDir(), upTo, time.Now())
			switch {
			case errors.Is(err, readmodel.ErrUnsentChanges):
				return &hintError{err: i18n.Errorf(tResetUnsent, res.Unsent), sep: sepSentence, hint: hResetUnsent}
			case readmodel.IsErrorIn(err, readmodel.ErrPushBusy):
				return i18n.Errorf(tResetBusy)
			case err != nil:
				return err
			}
			if a.json {
				return a.printJSON(res)
			}
			out := cmd.OutOrStdout()
			fmt.Fprintln(out, tResetDone.In(a.lang))
			if res.BackupPath != "" {
				fmt.Fprintln(out, tResetBackup.F(a.lang, res.Unsent, res.BackupPath))
			}
			if res.Unsent > 0 {
				fmt.Fprintln(out, tResetDiscards.In(a.lang))
			}
			return nil
		},
	}
	// --yes is the name the other deletes use; --force, the former name, stays as the same
	// switch (not deprecated, so scripts using it print nothing new).
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Reset even with changes not sent yet (they are backed up automatically first)")
	cmd.Flags().BoolVar(&yes, "force", false, "The same as --yes (the former name)")
	cmd.Flags().SortFlags = false // the help lists --yes before --force
	return cmd
}

// accountChanged explains readmodel.ErrAccountChanged with the number of unsent changes, in l.
func accountChanged(ctx context.Context, l i18n.Lang, st *Local) error {
	n, _ := st.App.Query().UnsentCount(ctx)
	return fmt.Errorf("%s: %w", format.AccountChangedHelp(l, n, "asagao reset"), readmodel.ErrAccountChanged)
}

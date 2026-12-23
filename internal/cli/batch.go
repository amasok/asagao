package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/i18n"
)

// `asagao batch run` (Issue #294, openspec/changes/archive/2026-12-18-approval-edit-batch design-batch.md
// 2.2): an agent's writes to Asana tasks, all checked before any is written, given in a
// file as MCP's write_batch takes them. When they wait for approval they are one approval,
// with the reason the agent gives.

// The bounds of what batch run reads (design-batch.md 2.2): the plan and the reason are
// read up to one byte more, and refused when they have it.
const (
	batchFileMax   = usecase.MaxBatchBytes
	batchReasonMax = 8 << 10
)

var (
	tBatchStdinTwice = i18n.New("--file - と --reason-file - は一緒に使えません (標準入力は 1 つです)",
		"--file - and --reason-file - cannot be used together (there is one standard input)")
	tBatchFileLarge   = i18n.New("%s が大きすぎます (%d バイトまで)", "%s is too large (up to %d bytes)")
	tBatchFileNotFile = i18n.New("%s は普通のファイルではありません (シンボリックリンク・FIFO・デバイスは読みません)",
		"%s is not a regular file (symbolic links, FIFOs and devices are not read)")
	tBatchPlanBad  = i18n.New("--file を読めません: %v", "cannot read --file: %v")
	tBatchQueued   = i18n.New("承認待ちに積みました (%s、指紋 %s、%d 件)。ユーザーが TUI で承認します", "Queued awaiting approval (%s, fingerprint %s, %d writes). The user approves it in the TUI")
	tBatchWritten  = i18n.New("書きました (%d 件)", "Wrote %d writes")
	tBatchChecked  = i18n.New("確かめました (%d 件)。何も書いていません", "Checked %d writes; nothing was written")
	tBatchConfirm  = i18n.New("確認札: %s (同じまとめを --confirm 付きの plan で渡してください)", "Confirm token: %s (give the same batch with it as confirm)")
	tBatchReason   = i18n.NewN("理由を残しました (%d 行)", "Kept the reason (%d line)", "Kept the reason (%d lines)")
	tBatchFolded   = i18n.New("(%d 行目にまとめました)", "(folded into entry %d)")
	tBatchNotDone  = i18n.New("(書いていません)", "(not written)")
	tBatchStoppedN = i18n.New("止まりました: %s", "stopped: %s")
)

// batchPlan is the file batch run reads: write_batch's arguments.
type batchPlan struct {
	Reason  string               `json:"reason"`
	Writes  []usecase.BatchWrite `json:"writes"`
	Confirm *string              `json:"confirm"`
	DryRun  bool                 `json:"dry_run"`
}

// batchOutput is batch run's --json: the fields of write_batch's answer.
type batchOutput struct {
	Sent bool `json:"sent"`
	approvalFields
	DryRun     bool                       `json:"dry_run,omitempty"`
	Confirm    string                     `json:"confirm,omitempty"`
	Writes     []usecase.BatchWriteResult `json:"writes"`
	ReasonKept bool                       `json:"reason_kept"`
	Error      string                     `json:"error,omitempty"`
}

func (a *app) batchCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "batch",
		Short: "Make several writes to Asana tasks at once (one approval when writes wait for one)",
	}
	var file, reason, reasonFile string
	run := &cobra.Command{
		Use:   "run --file <plan.json|-> [--reason <text> | --reason-file <path|->]",
		Short: "Check, then write, the writes of a plan (write_batch's arguments: writes, reason, confirm)",
		Long: "The plan is the arguments of MCP's write_batch: {\"writes\": [{\"op\": …, \"ref\": …, \"args\": {…}}], \"reason\": …, \"confirm\": …}.\n" +
			"op is create_task, update_task, move_task, set_parent or add_comment; args take gids only, and $<ref> names a task\n" +
			"an earlier create_task (with that ref) makes. Every write is checked before any is written. When writes wait for\n" +
			"the user's approval, all of them are one approval and the reason is shown with it; else they are written in order\n" +
			"up to the first refused one. --reason replaces the plan's reason: it says only why the user is asked to approve\n" +
			"these writes (not an approval of a plan). A write's \"group\" (1 to 64 letters, digits, - _ .) names writes that\n" +
			"only make sense together: a person who takes one of them out of the approval takes the whole group out.\n" +
			"update_task takes append_custom_fields ({\"<field>\": \"<text>\"}) and append_separator (space or newline) too:\n" +
			"the text is added after the value Asana has when it is sent.",
		Example: `  asagao batch run --file plan.json --reason "Put the v1.0 work under its milestone"
  asagao batch run --file - --reason-file reason.txt < plan.json
  asagao batch run --file plan.json --dry-run --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if file == "-" && reasonFile == "-" {
				return i18n.Errorf(tBatchStdinTwice)
			}
			raw, err := readBatchInput(cmd.InOrStdin(), "--file", file, batchFileMax)
			if err != nil {
				return err
			}
			var plan batchPlan
			d := json.NewDecoder(bytes.NewReader(raw))
			d.DisallowUnknownFields()
			if err := d.Decode(&plan); err != nil {
				return i18n.Errorf(tBatchPlanBad, err)
			}
			switch {
			case cmd.Flags().Changed("reason"):
				plan.Reason = reason
			case reasonFile != "":
				b, err := readBatchInput(cmd.InOrStdin(), "--reason-file", reasonFile, batchReasonMax)
				if err != nil {
					return err
				}
				plan.Reason = string(b)
			}
			return a.runBatch(cmd, plan)
		},
	}
	run.Flags().StringVar(&file, "file", "", "The plan (JSON, up to 1 MiB; - reads standard input)")
	run.Flags().StringVar(&reason, "reason", "", "Why you ask the user to approve these writes, shown with the approval (500 characters, 20 lines)")
	run.Flags().StringVar(&reasonFile, "reason-file", "", "Read the reason from this file (up to 8 KiB; - reads standard input)")
	_ = run.MarkFlagRequired("file")
	run.MarkFlagsMutuallyExclusive("reason", "reason-file")
	cmd.AddCommand(a.addDryRunFlag(run))
	return cmd
}

// readBatchInput reads what flag names (path, or "-" for in) up to max bytes: more is
// refused, and so is a path that is not a regular file (a symbolic link, a FIFO, a device).
func readBatchInput(in io.Reader, flag, path string, max int) ([]byte, error) {
	r := in
	if path != "-" {
		f, err := openBatchFile(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		r = f
	}
	b, err := io.ReadAll(io.LimitReader(r, int64(max)+1))
	if err != nil {
		return nil, err
	}
	if len(b) > max {
		return nil, i18n.Errorf(tBatchFileLarge, flag, max)
	}
	return b, nil
}

// openBatchFile opens path, a regular file: not a symbolic link, a FIFO nor a device (it
// is checked before and after it is opened, so that it cannot be swapped between).
func openBatchFile(path string) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, i18n.Errorf(tBatchFileNotFile, path)
	}
	f, err := openNoBlock(path)
	if err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) {
		_ = f.Close()
		if err != nil {
			return nil, err
		}
		return nil, i18n.Errorf(tBatchFileNotFile, path)
	}
	return f, nil
}

func (a *app) runBatch(cmd *cobra.Command, plan batchPlan) error {
	ctx := cmd.Context()
	st, err := a.openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	res, err := st.App.Batch(time.Now, nil).Run(ctx, usecase.BatchInput{Writes: plan.Writes, Reason: plan.Reason,
		DryRun: plan.DryRun || a.dryRun, Confirm: plan.Confirm})
	out := batchOutput{Writes: res.Writes, ReasonKept: res.ReasonKept, DryRun: res.DryRun, Confirm: res.Confirm}
	if out.Writes == nil {
		out.Writes = []usecase.BatchWriteResult{}
	}
	w := cmd.OutOrStdout()
	if err != nil {
		var be *usecase.BatchError
		if !errors.As(err, &be) || len(res.Writes) == 0 {
			return err
		}
		// not waiting for approval: the writes before it were written, and are sent
		out.Error = i18n.Message(a.lang, err)
		for i := range out.Writes {
			if x := &out.Writes[i]; x.N == be.N && x.Error != "" {
				x.Error = i18n.Message(a.lang, be.Err)
			}
		}
		out.Sent = a.pushBatch(cmd, st, res)
		if a.json {
			if perr := a.printJSON(out); perr != nil {
				return perr
			}
		} else {
			a.printBatchWrites(w, out.Writes)
		}
		return err
	}
	switch {
	case res.DryRun:
		if a.json {
			return a.printJSON(out)
		}
		fmt.Fprintln(w, tBatchChecked.F(a.lang, len(res.Writes)))
		a.printBatchWrites(w, out.Writes)
		if res.Confirm != "" {
			fmt.Fprintln(w, tBatchConfirm.F(a.lang, res.Confirm))
		}
		return nil
	}
	if f, _, ok := a.awaiting(ctx, st, ""); ok { // nothing of it can be sent (Issue #246)
		out.approvalFields = f
		if a.json {
			return a.printJSON(out)
		}
		fmt.Fprintln(w, tBatchQueued.F(a.lang, apvOne(f.ApprovalID), f.Fingerprint, len(res.Writes)))
		a.printBatchWrites(w, out.Writes)
		if res.ReasonKept {
			lines := len(approval.RationaleLines(strings.TrimSpace(plan.Reason)))
			fmt.Fprintln(w, tBatchReason.N(a.lang, lines, lines))
		}
		return nil
	}
	if !a.json {
		fmt.Fprintln(w, tBatchWritten.F(a.lang, len(res.Writes)))
		a.printBatchWrites(w, out.Writes)
	}
	out.Sent = a.pushBatch(cmd, st, res)
	if a.json {
		return a.printJSON(out)
	}
	return nil
}

// pushBatch sends what a batch wrote that does not wait for approval, saying on stderr
// (text) what the push did; whether it was sent.
func (a *app) pushBatch(cmd *cobra.Command, st *Local, res usecase.BatchResult) bool {
	if len(res.Results) == 0 || a.dryRun {
		return false
	}
	var gids []string
	for _, x := range res.Writes {
		if x.GID != "" && (x.Done == nil || *x.Done) {
			gids = append(gids, x.GID)
		}
	}
	ctx := cmd.Context()
	rep := a.pushUseCase(st).Run(ctx, a.pushConnect(st), usecase.PushTarget{TaskGIDs: gids})
	if !a.json {
		fmt.Fprintln(cmd.ErrOrStderr(), a.pushText(ctx, st, rep, tBatchWritten.F(a.lang, len(res.Results))))
	}
	return rep.Sent
}

// printBatchWrites prints each write of a batch on a line: its number, tool, task, ref,
// and the fields of a dry run, what it folded into, or why it was not written.
func (a *app) printBatchWrites(w io.Writer, writes []usecase.BatchWriteResult) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, x := range writes {
		extra := ""
		if x.Ref != "" {
			extra = "(" + apvOne(x.Ref) + ")"
		}
		if len(x.Fields) > 0 {
			extra = strings.TrimSpace(extra + " " + apvOne(strings.Join(x.Fields, ", ")))
		}
		if x.FoldedInto != 0 {
			extra = strings.TrimSpace(extra + " " + tBatchFolded.F(a.lang, x.FoldedInto))
		}
		switch {
		case x.Error != "":
			extra = strings.TrimSpace(extra + " " + tBatchStoppedN.F(a.lang, apvOne(x.Error)))
		case x.Done != nil && !*x.Done:
			extra = strings.TrimSpace(extra + " " + tBatchNotDone.In(a.lang))
		}
		fmt.Fprintf(tw, "  %d\t%s\t%s\t%s\n", x.N, apvOne(x.Op), apvOne(x.GID), extra)
	}
	_ = tw.Flush()
}

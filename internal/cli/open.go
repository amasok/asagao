package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/tui"
	"github.com/amasok/asagao/internal/tuictl"
	"github.com/amasok/asagao/internal/webctl"
)

// asagao open (Issue #297, openspec/changes/archive/2026-12-19-tui-open design.md 1 章, design-name.md 3・6 章):
// hands the running TUI a place to open, through its socket (internal/tuictl). The TUI
// moves to it or holds it (its bottom line shows ↪, ctrl+o moves). The exit codes: 0 it
// has it, 1 the arguments, 2 the TUI refused (or the named one does not answer), 3 no TUI
// to hand it to (start one).

var (
	tOpenNothing      = i18n.New("開く先を 1 つ書いてください (--task・--project・--approval・--approvals)", "Give one place to open (--task, --project, --approval or --approvals)")
	tOpenApprovalsAnd = i18n.New("--approvals・--approvals-lane は --task・--project・--view・--approval・--list と一緒に使えません",
		"--approvals and --approvals-lane cannot be given with --task, --project, --view, --approval or --list")
	tOpenBadApprovalsLane = i18n.New("--approvals-lane に使えるのは英数字と - _ . だけです (最初は英数字、64 文字まで)",
		"--approvals-lane may use only letters, digits and - _ . (starting with a letter or a digit, at most 64)")
	tOpenRestartTUI  = i18n.New("%s (TUI を新しい版で起動し直してください)", "%s (start the TUI again with the new version)")
	tOpenApprovalAnd = i18n.New("--approval は --task・--project・--view と一緒に使えません", "--approval cannot be given with --task, --project or --view")
	tOpenBadApproval = i18n.New("--approval には承認の ID (apv_…) を書いてください", "--approval takes an approval's ID (apv_…)")
	tOpenLaneAnd     = i18n.New("--lane は --to・--folder と一緒に使えません", "--lane cannot be given with --to or --folder")
	tOpenBadTo       = i18n.New("--to には pid (正の数) を書いてください", "--to takes a pid (a positive number)")
	tOpenListAnd     = i18n.New("--list は開く先と一緒に使えません", "--list cannot be given with a place to open")
	tOpenOpened      = i18n.New("asagao (%s) に開きました", "Opened in asagao (%s)")
	tOpenHeld        = i18n.New("asagao (%s) に届けました。TUI で移るかを聞きます", "Handed to asagao (%s): the TUI asks whether to move to it")
	tOpenRefused     = i18n.New("asagao (%s) が断りました: %s", "asagao (%s) refused: %s")
	tOpenRefusedAny  = i18n.New("asagao の TUI が断りました: %s", "The asagao TUI refused: %s")
	tOpenRefusedLane = i18n.New("レーン %s の asagao の TUI が断りました: %s", "The asagao TUI of the lane %s refused: %s")
	tOpenNotAnswer   = i18n.New("レーン %s の asagao の TUI が答えません (動いていますが、外から開く先を受けられません)", "The asagao TUI of the lane %s does not answer (it runs, but cannot take a place to open)")
	tOpenAmbiguous   = i18n.New("レーン %s で答えた asagao の TUI が 2 つあるので、どちらにも渡しませんでした", "Two asagao TUIs answered as the lane %s: it was handed to neither")
	tOpenNoneRunning = i18n.New("動いている asagao の TUI がありません", "No asagao TUI is running")
	tOpenNoPID       = i18n.New("pid %d の asagao の TUI は動いていません", "No asagao TUI of pid %d is running")
	tOpenNotHere     = i18n.New("この OS では動いている TUI に渡せません", "A running TUI cannot be reached on this system")
	tOpenListHead    = i18n.New("レーン\tpid\t起動したフォルダ\t最後の操作\t版\t状態", "lane\tpid\tstarted in\tlast input\tversion\tstate")
	tOpenListIdle    = i18n.New("なし", "idle")
	tOpenListWriting = i18n.New("書きかけ", "writing")
	tOpenListBusy    = i18n.New("処理中", "busy")
	tOpenListNone    = i18n.New("動いている asagao の TUI はありません", "No asagao TUI is running")
)

// openFlags are asagao open's flags.
type openFlags struct {
	task, project, view, approval string
	lane, folder                  string
	to                            int
	list                          bool
	// approvals: --approvals; approvalsLane: --approvals-lane, the lane the list is
	// filtered by (not the TUI's: --lane chooses the TUI)
	approvals     bool
	approvalsLane string
}

// approvalsMode reports whether the list of the approvals is opened: --approvals, or
// --approvals-lane alone (taken as --approvals too).
func (f openFlags) approvalsMode(cmd *cobra.Command) bool {
	return f.approvals || cmd.Flags().Changed("approvals-lane")
}

func (a *app) openCmd() *cobra.Command {
	var f openFlags
	cmd := &cobra.Command{
		Use:   "open [--task <task>] [--project <project>] [--view <view>] [--approval <approval_id>] [--approvals] [--approvals-lane <lane>] [--lane <lane> | --to <pid>] [--folder <dir>] [--list]",
		Short: "Hand the running TUI a place to open: a task, a project (and its view) or an approval",
		Long: "Hands a running asagao TUI a place to open, through its socket. --task, --project and --view take what\n" +
			"asagao --task, --project and --view take; --approval an approval awaiting approval. The TUI moves to it,\n" +
			"or holds it while something is being written (its bottom line shows ↪; ctrl+o moves to it).\n" +
			"--approvals opens the list of the approvals; --approvals-lane <lane> filters it by the lane the approvals\n" +
			"are labeled with (not the TUI's: --lane chooses the TUI).\n\n" +
			"Which TUI: --lane, the TUI started with asagao --lane (no other one is ever handed it); --to, the TUI\n" +
			"of that pid or whose parent (its pane's shell) has it; else the only TUI without a lane, the one started\n" +
			"in the folder holding this one (--folder) or the one used last.\n\n" +
			"--list lists them and hands nothing. It shows each TUI's version and state: idle, writing (ending it would\n" +
			"lose something) or busy; neither for a TUI of an earlier version. asagao quit ends one that is idle.\n\n" +
			"Exit codes: 0 handed (opened, or held to be asked), 1 the arguments, 2 the TUI refused or does not answer,\n" +
			"3 no TUI to hand it to (start one), 4 is asagao --lane's for a lane already running.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return a.runOpen(cmd, f) },
	}
	fl := cmd.Flags()
	fl.StringVar(&f.task, "task", "", "The task to open: a gid, an Asana task URL, desk:… or gh:PVTI_…")
	fl.StringVar(&f.project, "project", "", "The project to open: a gid, a name (or a part of it), an Asana URL, desk:…, gh:PVT_… or owner/number")
	fl.StringVar(&f.view, "view", "", "The named view to apply (with --project or --task)")
	fl.StringVar(&f.approval, "approval", "", "The approval awaiting approval to open (apv_…); it is not chosen: the user looks at it first")
	fl.BoolVar(&f.approvals, "approvals", false, "Open the list of the approvals (as the TUI's filter has it, or its own lane's)")
	fl.StringVar(&f.approvalsLane, "approvals-lane", "", "Open the list of the approvals filtered by this lane (the lane the approvals are labeled with; --approvals is implied)")
	fl.StringVar(&f.lane, "lane", "", "Hand it to the TUI started with asagao --lane <lane> only")
	fl.IntVar(&f.to, "to", 0, "Hand it to the TUI of this pid, or whose parent has this pid")
	fl.StringVar(&f.folder, "folder", "", "Choose the TUI as if called in this folder (default: the current one)")
	fl.BoolVar(&f.list, "list", false, "List the running TUIs (the one an open without --lane or --to goes to is marked ▸)")
	return cmd
}

// openTUIJSON is a running TUI in --list --json, and openJSON asagao open --json (design.md
// 1.2): the same as MCP's open_in_tui answers (tuictl).
type (
	openTUIJSON = tuictl.ListedJSON
	openJSON    = tuictl.Result
)

// openTarget checks where to open (design.md 1.1): an approval's ID alone, or where to start
// as asagao --task, --project and --view take it.
func openTarget(cmd *cobra.Command, f openFlags) (tuictl.Request, error) {
	ch := cmd.Flags().Changed
	if f.approvalsMode(cmd) { // the list of the approvals, filtered by a lane (Issue #303)
		if f.task != "" || f.project != "" || f.view != "" || f.approval != "" || ch("task") || ch("project") || ch("view") || ch("approval") {
			return tuictl.Request{}, i18n.Errorf(tOpenApprovalsAnd)
		}
		if ch("approvals-lane") && !approval.ValidLane(f.approvalsLane) {
			return tuictl.Request{}, i18n.Errorf(tOpenBadApprovalsLane)
		}
		return tuictl.Request{From: desk.ByCLI, Approvals: true, ApprovalsLane: f.approvalsLane}, nil
	}
	if ch("approval") {
		if f.task != "" || f.project != "" || f.view != "" || ch("task") || ch("project") || ch("view") {
			return tuictl.Request{}, i18n.Errorf(tOpenApprovalAnd)
		}
		if !approval.ValidID(f.approval) || strings.Contains(f.approval, "#") {
			return tuictl.Request{}, i18n.Errorf(tOpenBadApproval)
		}
		return tuictl.Request{From: desk.ByCLI, Approval: f.approval}, nil
	}
	start, err := startFlags(cmd, f.project, f.view, f.task)
	if err != nil {
		return tuictl.Request{}, err
	}
	if start == (tui.StartAt{}) {
		return tuictl.Request{}, i18n.Errorf(tOpenNothing)
	}
	// always "cli", whoever runs it (design.md 2.1 の 3): the TUI holds only MCP's
	return tuictl.Request{From: desk.ByCLI, Task: start.Task, Project: start.Project, View: start.View}, nil
}

func (a *app) runOpen(cmd *cobra.Command, f openFlags) error {
	ch := cmd.Flags().Changed
	if f.list {
		if ch("task") || ch("project") || ch("view") || ch("approval") || ch("to") || f.approvalsMode(cmd) {
			return i18n.Errorf(tOpenListAnd)
		}
	}
	if ch("lane") && (ch("to") || ch("folder")) {
		return i18n.Errorf(tOpenLaneAnd)
	}
	if ch("lane") && !tuictl.ValidLane(f.lane) {
		return i18n.Errorf(tTUIBadLane)
	}
	if ch("to") && f.to <= 0 {
		return i18n.Errorf(tOpenBadTo)
	}
	var req tuictl.Request
	if !f.list {
		var err error
		if req, err = openTarget(cmd, f); err != nil {
			return err
		}
	}
	if !webctl.PeerCheckable() { // (Windows: no socket to reach)
		if a.json && !f.list {
			_ = a.printJSON(openJSON{V: 1, Reason: string(tuictl.KindNotRunning), Lane: f.lane})
		}
		return &exitError{code: 3, err: i18n.Errorf(tOpenNotHere)}
	}
	dir, err := tuictl.Dir()
	if err != nil {
		return err
	}
	store := tuictl.StoreMark(a.storePath())
	caller := f.folder
	if caller == "" {
		if caller, err = getwd(); err != nil {
			caller = "/"
		}
	}
	caller = tuictl.RealPath(caller)
	if f.list {
		return a.openList(cmd, dir, store, caller, f.lane)
	}
	if ch("lane") {
		out, err := tuictl.SendNamed(dir, f.lane, store, req)
		if err != nil {
			return err
		}
		n := 0
		if out.TUI != nil {
			n = 1
		}
		return a.openResult(cmd, f, out, tuictl.ChosenByLane, n)
	}
	list, err := tuictl.List(dir, store)
	if err != nil {
		return err
	}
	r, by, kind := tuictl.Choose(list, caller, f.to)
	out := tuictl.Outcome{Kind: kind}
	if r.Path != "" {
		out.TUI = &r
	}
	if kind == "" {
		out.Kind = tuictl.Send(r, req)
	}
	return a.openResult(cmd, f, out, by, len(list))
}

// openResult says how handing it ended (design.md 1.2): a line on stderr (or the JSON on
// stdout) and the exit code.
func (a *app) openResult(cmd *cobra.Command, f openFlags, out tuictl.Outcome, by string, n int) error {
	l := a.lang
	j := tuictl.MakeResult(out, f.lane, by, n)
	label := ""
	if out.TUI != nil {
		label = tuiLabel(out.TUI.Info)
	}
	if a.json {
		if err := a.printJSON(j); err != nil {
			return err
		}
	}
	var err error
	switch {
	case out.Kind == tuictl.KindOpened:
		if !a.json {
			fmt.Fprintln(cmd.ErrOrStderr(), tOpenOpened.F(l, label))
		}
		return nil
	case j.Delivered:
		if !a.json {
			fmt.Fprintln(cmd.ErrOrStderr(), tOpenHeld.F(l, label))
		}
		return nil
	case out.Kind == tuictl.KindNotRunning:
		switch {
		case f.lane != "":
			err = i18n.Errorf(tTUILaneNotFound, f.lane)
		case f.to > 0:
			err = i18n.Errorf(tOpenNoPID, f.to)
		default:
			err = i18n.Errorf(tOpenNoneRunning)
		}
		return &exitError{code: 3, err: err}
	case out.Kind == tuictl.KindNotAnswering:
		err = i18n.Errorf(tOpenNotAnswer, f.lane)
	case out.Kind == tuictl.KindAmbiguousLane:
		err = i18n.Errorf(tOpenAmbiguous, f.lane)
	case label != "":
		err = i18n.Errorf(tOpenRefused, label, string(out.Kind))
	case f.lane != "":
		err = i18n.Errorf(tOpenRefusedLane, f.lane, string(out.Kind))
	default:
		err = i18n.Errorf(tOpenRefusedAny, string(out.Kind))
	}
	if f.approvalsMode(cmd) && (out.Kind == tuictl.KindRefused || out.Kind == tuictl.KindBadTarget) {
		// a TUI before --approvals refuses a request it does not know (design.md 6.1)
		err = i18n.Errorf(tOpenRestartTUI, i18n.Message(l, err))
	}
	return &exitError{code: 2, err: err}
}

// tuiLabel names a TUI in the lines of asagao open: prj-security, pid 48213; or for one
// without a lane pid 48213, ~/src/madoguchi.
func tuiLabel(in tuictl.Info) string {
	if in.Name != "" {
		return in.Name + ", pid " + strconv.Itoa(in.PID)
	}
	return "pid " + strconv.Itoa(in.PID) + ", " + homeShort(in.Folder)
}

// homeShort is dir with the home folder written ~, without terminal control characters.
func homeShort(dir string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if dir == home {
			dir = "~"
		} else if rest, ok := strings.CutPrefix(dir, home+string(filepath.Separator)); ok {
			dir = "~" + string(filepath.Separator) + rest
		}
	}
	return termsafe.String(dir)
}

// openList is asagao open --list (design-name.md 6 章): the running TUIs, the last used
// first; ▸ marks the one an open without --lane or --to goes to.
func (a *app) openList(cmd *cobra.Command, dir, store, caller, lane string) error {
	list, err := tuictl.ListStatus(dir, store)
	if err != nil {
		return err
	}
	if lane != "" { // (--lane: only that one, as it says itself)
		var keep []tuictl.Listed
		for _, r := range list {
			if r.Info.Name == lane {
				keep = append(keep, r)
			}
		}
		list = keep
	}
	if a.json {
		tuis := []openTUIJSON{}
		for _, r := range list {
			tuis = append(tuis, r.JSON())
		}
		return a.printJSON(struct {
			V    int           `json:"v"`
			TUIs []openTUIJSON `json:"tuis"`
		}{1, tuis})
	}
	w := cmd.OutOrStdout()
	if len(list) == 0 {
		fmt.Fprintln(w, tOpenListNone.In(a.lang))
		return nil
	}
	running := make([]tuictl.Running, len(list))
	for i, r := range list {
		running[i] = r.Running
	}
	chosen, _, kind := tuictl.Choose(running, caller, 0)
	writeOpenList(w, a.lang, list, chosen, kind == "", time.Now())
	return nil
}

func writeOpenList(w io.Writer, l i18n.Lang, list []tuictl.Listed, chosen tuictl.Running, marked bool, now time.Time) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "  "+tOpenListHead.In(l))
	for _, r := range list {
		mark := "  "
		if marked && r.Path == chosen.Path {
			mark = "▸ "
		}
		name := r.Info.Name
		if name == "" {
			name = "-"
		}
		last := r.Info.LastInputAt.Local()
		when := last.Format("15:04")
		if y, m, d := last.Date(); y != now.Year() || m != now.Month() || d != now.Day() {
			when = last.Format("01/02 15:04")
		}
		version, state := "-", "-" // (a TUI of an earlier version does not say them)
		if r.Status.Version != "" {
			version = r.Status.Version
		}
		switch r.Status.Activity {
		case tuictl.ActivityIdle:
			state = tOpenListIdle.In(l)
		case tuictl.ActivityWriting:
			state = tOpenListWriting.In(l)
		case tuictl.ActivityBusy:
			state = tOpenListBusy.In(l)
		}
		fmt.Fprintf(tw, "%s%s\t%d\t%s\t%s\t%s\t%s\n", mark, termsafe.String(name), r.Info.PID, homeShort(r.Info.Folder), when, version, state)
	}
	_ = tw.Flush()
}

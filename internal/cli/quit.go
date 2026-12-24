package cli

import (
	"fmt"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/tuictl"
	"github.com/amasok/asagao/internal/webctl"
)

// asagao quit (Issue #368, openspec/changes/archive/2026-12-24-tui-quit design.md 2 章): asks a
// running TUI to end, as the user's q does, when nothing would be lost, and returns once its process ended.
// The exit codes are asagao open's: 0 it ended, 1 the arguments, 2 it was kept (or still
// ends), 3 no TUI to end.

var (
	tQuitLaneAnd   = i18n.New("--lane と --to は一緒に使えません", "--lane and --to cannot be given together")
	tQuitClosed    = i18n.New("asagao (%s) が終わりました", "asagao (%s) ended")
	tQuitKept      = i18n.New("asagao (%s) を残しました: %s", "asagao (%s) was kept: %s")
	tQuitKeptLane  = i18n.New("レーン %s の asagao の TUI を残しました: %s", "The asagao TUI of the lane %s was kept: %s")
	tQuitKeptAny   = i18n.New("asagao の TUI を残しました: %s", "The asagao TUI was kept: %s")
	tQuitClosing   = i18n.New("asagao (%s) は終わると答えましたが、まだ動いています", "asagao (%s) said it ends, but is still running")
	tQuitAmbiguous = i18n.New("レーンの無い asagao の TUI が 2 つ以上あるので、どれも終わらせませんでした (--lane か --to で決めてください)",
		"More than one asagao TUI has no lane: none was ended (name one with --lane or --to)")
	tQuitAmbiguousLane = i18n.New("レーン %s で答えた asagao の TUI が 2 つあるので、どちらも終わらせませんでした", "Two asagao TUIs answered as the lane %s: neither was ended")
	tQuitNoneRunning   = i18n.New("レーンの無い asagao の TUI は動いていません (レーンのある TUI は --lane か --to で決めてください)",
		"No asagao TUI without a lane is running (name one that has a lane with --lane or --to)")

	tQuitWriting      = i18n.New("書きかけがあります", "something is being written")
	tQuitBusy         = i18n.New("処理中のものがあります", "something is under way")
	tQuitRecentInput  = i18n.New("たった今キーが押されました", "a key was pressed just now")
	tQuitOff          = i18n.New("外からの頼みを受けない設定です ([ui] remote_open = false)", "it takes nothing from outside ([ui] remote_open = false)")
	tQuitNotAnswering = i18n.New("答えません (終わったかを確かめられませんでした)", "it does not answer (whether it ended could not be checked)")
	tQuitUnsupported  = i18n.New("前の版の TUI なので、外からは終わらせられません (TUI で q を押して閉じてください)",
		"it is of an earlier version, which cannot be ended from outside (press q in it)")
)

// A TUI that is busy is asked again every quitAgainEvery until quitAgainFor after the first
// time: reading its lists again takes it some milliseconds now and then (design.md 4 章).
var (
	quitAgainEvery = 100 * time.Millisecond
	quitAgainFor   = time.Second
)

type quitFlags struct {
	lane string
	to   int
}

func (a *app) quitCmd() *cobra.Command {
	var f quitFlags
	cmd := &cobra.Command{
		Use:   "quit [--lane <lane> | --to <pid>]",
		Short: "End a running TUI, only when nothing would be lost",
		Long: "Asks a running asagao TUI to end, as q does, and returns once its process ended: its lane may be started\n" +
			"again at once. The TUI ends only when nothing is being written, nothing is under way, and no key was pressed\n" +
			"in the last 2 seconds. Otherwise it stays as it is, and does not end later. Nothing forces it.\n\n" +
			"Which TUI: --lane, the TUI started with asagao --lane; --to, the TUI of that pid or whose parent (its pane's\n" +
			"shell) has it; else the only TUI without a lane (with more than one, none is ended).\n\n" +
			"Exit codes: 0 it ended, 1 the arguments, 2 it was kept or has not ended yet (--json: state is kept, with the\n" +
			"reason, or closing), 3 no TUI to end.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return a.runQuit(cmd, f) },
	}
	fl := cmd.Flags()
	fl.StringVar(&f.lane, "lane", "", "End the TUI started with asagao --lane <lane>")
	fl.IntVar(&f.to, "to", 0, "End the TUI of this pid, or whose parent has this pid")
	return cmd
}

func (a *app) runQuit(cmd *cobra.Command, f quitFlags) error {
	ch := cmd.Flags().Changed
	if ch("lane") && ch("to") {
		return i18n.Errorf(tQuitLaneAnd)
	}
	if ch("lane") && !tuictl.ValidLane(f.lane) {
		return i18n.Errorf(tTUIBadLane)
	}
	if ch("to") && f.to <= 0 {
		return i18n.Errorf(tOpenBadTo)
	}
	if !webctl.PeerCheckable() { // (Windows: no socket to reach)
		if a.json {
			_ = a.printJSON(tuictl.QuitOutcome{State: tuictl.StateNotRunning}.JSON(f.lane))
		}
		return &exitError{code: 3, err: i18n.Errorf(tOpenNotHere)}
	}
	dir, err := tuictl.Dir()
	if err != nil {
		return err
	}
	store := tuictl.StoreMark(a.storePath())
	var ask func() (tuictl.QuitOutcome, error)
	if f.lane != "" {
		ask = func() (tuictl.QuitOutcome, error) { return tuictl.QuitNamed(dir, f.lane, store) }
	} else {
		list, silent, err := tuictl.ListQuit(dir, store)
		if err != nil {
			return err
		}
		r, out := tuictl.ChooseQuit(list, silent, f.to)
		if out.State != "" {
			return a.quitResult(cmd, f, out)
		}
		ask = func() (tuictl.QuitOutcome, error) { return tuictl.Quit(r), nil }
	}
	out, err := quitAgain(ask)
	if err != nil {
		return err
	}
	return a.quitResult(cmd, f, out)
}

// quitAgain asks, and asks again while the TUI is busy, for quitAgainFor.
func quitAgain(ask func() (tuictl.QuitOutcome, error)) (tuictl.QuitOutcome, error) {
	last := time.Now().Add(quitAgainFor)
	for {
		out, err := ask()
		if err != nil || out.Reason != tuictl.ReasonBusy || time.Now().Add(quitAgainEvery).After(last) {
			return out, err
		}
		time.Sleep(quitAgainEvery)
	}
}

// quitResult says how it ended: a line on stderr (or the JSON on stdout) and the exit code.
func (a *app) quitResult(cmd *cobra.Command, f quitFlags, out tuictl.QuitOutcome) error {
	if a.json {
		if err := a.printJSON(out.JSON(f.lane)); err != nil {
			return err
		}
	}
	label := ""
	if out.TUI != nil {
		if label = tuiLabel(out.TUI.Info); out.TUI.Info.Folder == "" { // (it did not answer: only its pid is known)
			label = "pid " + strconv.Itoa(out.TUI.Info.PID)
		}
	}
	switch out.State {
	case tuictl.StateClosed:
		if !a.json {
			fmt.Fprintln(cmd.ErrOrStderr(), tQuitClosed.F(a.lang, label))
		}
		return nil
	case tuictl.StateClosing:
		return &exitError{code: 2, err: i18n.Errorf(tQuitClosing, label)}
	case tuictl.StateNotRunning:
		err := i18n.Errorf(tQuitNoneRunning)
		if f.lane != "" {
			err = i18n.Errorf(tTUILaneNotFound, f.lane)
		} else if f.to > 0 {
			err = i18n.Errorf(tOpenNoPID, f.to)
		}
		return &exitError{code: 3, err: err}
	}
	why := quitReason(out.Reason).In(a.lang)
	err := i18n.Errorf(tQuitKeptAny, why)
	switch {
	case out.Reason == tuictl.ReasonAmbiguous && f.lane != "":
		err = i18n.Errorf(tQuitAmbiguousLane, f.lane)
	case out.Reason == tuictl.ReasonAmbiguous:
		err = i18n.Errorf(tQuitAmbiguous)
	case label != "":
		err = i18n.Errorf(tQuitKept, label, why)
	case f.lane != "":
		err = i18n.Errorf(tQuitKeptLane, f.lane, why)
	}
	return &exitError{code: 2, err: err}
}

// quitReason is the words of why a TUI was kept.
func quitReason(reason string) i18n.Text {
	switch reason {
	case tuictl.ReasonWriting:
		return tQuitWriting
	case tuictl.ReasonBusy:
		return tQuitBusy
	case tuictl.ReasonRecentInput:
		return tQuitRecentInput
	case tuictl.ReasonOff:
		return tQuitOff
	case tuictl.ReasonUnsupported:
		return tQuitUnsupported
	}
	return tQuitNotAnswering
}

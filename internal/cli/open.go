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

// asagao open (Issue #297, openspec/changes/tui-open design.md 1 章, design-name.md 3・6 章):
// hands the running TUI a place to open, through its socket (internal/tuictl). The TUI
// moves to it or holds it (its bottom line shows ↪, ctrl+o moves). The exit codes: 0 it
// has it, 1 the arguments, 2 the TUI refused (or the named one does not answer), 3 no TUI
// to hand it to (start one).

var (
	tOpenNothing     = i18n.New("開く先を 1 つ書いてください (--task・--project・--approval)", "Give one place to open (--task, --project or --approval)")
	tOpenApprovalAnd = i18n.New("--approval は --task・--project・--view と一緒に使えません", "--approval cannot be given with --task, --project or --view")
	tOpenBadApproval = i18n.New("--approval には承認の ID (apv_…) を書いてください", "--approval takes an approval's ID (apv_…)")
	tOpenNameAnd     = i18n.New("--name は --to・--folder と一緒に使えません", "--name cannot be given with --to or --folder")
	tOpenBadTo       = i18n.New("--to には pid (正の数) を書いてください", "--to takes a pid (a positive number)")
	tOpenListAnd     = i18n.New("--list は開く先と一緒に使えません", "--list cannot be given with a place to open")
	tOpenOpened      = i18n.New("asagao (%s) に開きました", "Opened in asagao (%s)")
	tOpenHeld        = i18n.New("asagao (%s) に届けました。TUI で移るかを聞きます", "Handed to asagao (%s): the TUI asks whether to move to it")
	tOpenRefused     = i18n.New("asagao (%s) が断りました: %s", "asagao (%s) refused: %s")
	tOpenRefusedAny  = i18n.New("asagao の TUI が断りました: %s", "The asagao TUI refused: %s")
	tOpenRefusedName = i18n.New("名前 %s の asagao の TUI が断りました: %s", "The asagao TUI named %s refused: %s")
	tOpenNotAnswer   = i18n.New("名前 %s の asagao の TUI が答えません (動いていますが、外から開く先を受けられません)", "The asagao TUI named %s does not answer (it runs, but cannot take a place to open)")
	tOpenAmbiguous   = i18n.New("名前 %s で答えた asagao の TUI が 2 つあるので、どちらにも渡しませんでした", "Two asagao TUIs answered as %s: it was handed to neither")
	tOpenNoneRunning = i18n.New("動いている asagao の TUI がありません", "No asagao TUI is running")
	tOpenNoPID       = i18n.New("pid %d の asagao の TUI は動いていません", "No asagao TUI of pid %d is running")
	tOpenNotHere     = i18n.New("この OS では動いている TUI に渡せません", "A running TUI cannot be reached on this system")
	tOpenListHead    = i18n.New("名前\tpid\t起動したフォルダ\t最後の操作", "name\tpid\tstarted in\tlast input")
	tOpenListNone    = i18n.New("動いている asagao の TUI はありません", "No asagao TUI is running")
)

// openFlags are asagao open's flags.
type openFlags struct {
	task, project, view, approval string
	name, folder                  string
	to                            int
	list                          bool
}

func (a *app) openCmd() *cobra.Command {
	var f openFlags
	cmd := &cobra.Command{
		Use:   "open [--task <task>] [--project <project>] [--view <view>] [--approval <approval_id>] [--name <name> | --to <pid>] [--folder <dir>] [--list]",
		Short: "Hand the running TUI a place to open: a task, a project (and its view) or an approval",
		Long: "Hands a running asagao TUI a place to open, through its socket. --task, --project and --view take what\n" +
			"asagao --task, --project and --view take; --approval an approval awaiting approval. The TUI moves to it,\n" +
			"or holds it while something is being written (its bottom line shows ↪; ctrl+o moves to it).\n\n" +
			"Which TUI: --name, the TUI started with asagao --name (no other one is ever handed it); --to, the TUI\n" +
			"of that pid or whose parent (its pane's shell) has it; else the only TUI without a name, the one started\n" +
			"in the folder holding this one (--folder) or the one used last. --list lists them and hands nothing.\n\n" +
			"Exit codes: 0 handed (opened, or held to be asked), 1 the arguments, 2 the TUI refused or does not answer,\n" +
			"3 no TUI to hand it to (start one), 4 is asagao --name's for a name already running.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return a.runOpen(cmd, f) },
	}
	fl := cmd.Flags()
	fl.StringVar(&f.task, "task", "", "The task to open: a gid, an Asana task URL, desk:… or gh:PVTI_…")
	fl.StringVar(&f.project, "project", "", "The project to open: a gid, a name (or a part of it), an Asana URL, desk:…, gh:PVT_… or owner/number")
	fl.StringVar(&f.view, "view", "", "The named view to apply (with --project or --task)")
	fl.StringVar(&f.approval, "approval", "", "The approval awaiting approval to open (apv_…); it is not chosen: the user looks at it first")
	fl.StringVar(&f.name, "name", "", "Hand it to the TUI started with asagao --name <name> only")
	fl.IntVar(&f.to, "to", 0, "Hand it to the TUI of this pid, or whose parent has this pid")
	fl.StringVar(&f.folder, "folder", "", "Choose the TUI as if called in this folder (default: the current one)")
	fl.BoolVar(&f.list, "list", false, "List the running TUIs (the one an open without --name or --to goes to is marked ▸)")
	return cmd
}

// openTUIJSON is a running TUI in --json.
type openTUIJSON struct {
	PID         int    `json:"pid"`
	PPID        int    `json:"ppid"`
	Name        string `json:"name"`
	StartedAt   string `json:"started_at"`
	Folder      string `json:"folder"`
	LastInputAt string `json:"last_input_at"`
}

func tuiJSON(r tuictl.Running) *openTUIJSON {
	in := r.Info
	return &openTUIJSON{PID: in.PID, PPID: in.PPID, Name: in.Name, StartedAt: in.StartedAt.Format(time.RFC3339),
		Folder: in.Folder, LastInputAt: in.LastInputAt.Format(time.RFC3339)}
}

// openJSON is asagao open --json (design.md 1.2).
type openJSON struct {
	V          int          `json:"v"`
	Delivered  bool         `json:"delivered"`
	State      string       `json:"state,omitempty"`
	Reason     string       `json:"reason,omitempty"`
	PID        int          `json:"pid,omitempty"`
	Name       string       `json:"name"`
	ChosenBy   string       `json:"chosen_by,omitempty"`
	Candidates int          `json:"candidates"`
	TUI        *openTUIJSON `json:"tui,omitempty"`
}

// openTarget checks where to open (design.md 1.1): an approval's ID alone, or where to start
// as asagao --task, --project and --view take it.
func openTarget(cmd *cobra.Command, f openFlags) (tuictl.Request, error) {
	ch := cmd.Flags().Changed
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
		if ch("task") || ch("project") || ch("view") || ch("approval") || ch("to") {
			return i18n.Errorf(tOpenListAnd)
		}
	}
	if ch("name") && (ch("to") || ch("folder")) {
		return i18n.Errorf(tOpenNameAnd)
	}
	if ch("name") && !tuictl.ValidName(f.name) {
		return i18n.Errorf(tTUIBadName)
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
			_ = a.printJSON(openJSON{V: 1, Reason: string(tuictl.KindNotRunning), Name: f.name})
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
		return a.openList(cmd, dir, store, caller, f.name)
	}
	if ch("name") {
		out, err := tuictl.SendNamed(dir, f.name, store, req)
		if err != nil {
			return err
		}
		n := 0
		if out.TUI != nil {
			n = 1
		}
		return a.openResult(cmd, f, out, tuictl.ChosenByName, n)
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
	j := openJSON{V: 1, Delivered: out.Kind.Delivered(), Name: f.name, Candidates: n}
	label := ""
	if out.TUI != nil {
		j.PID, j.Name, j.TUI = out.TUI.Info.PID, out.TUI.Info.Name, tuiJSON(*out.TUI)
		label = tuiLabel(out.TUI.Info)
	}
	if j.Delivered {
		j.State, j.ChosenBy = string(out.Kind), by
	} else {
		j.Reason = string(out.Kind)
		if out.Kind == tuictl.KindNotRunning && out.Reason != "" && f.name != "" {
			j.Reason = out.Reason
		}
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
		case f.name != "":
			err = i18n.Errorf(tTUINameNotFound, f.name)
		case f.to > 0:
			err = i18n.Errorf(tOpenNoPID, f.to)
		default:
			err = i18n.Errorf(tOpenNoneRunning)
		}
		return &exitError{code: 3, err: err}
	case out.Kind == tuictl.KindNotAnswering:
		err = i18n.Errorf(tOpenNotAnswer, f.name)
	case out.Kind == tuictl.KindAmbiguousName:
		err = i18n.Errorf(tOpenAmbiguous, f.name)
	case label != "":
		err = i18n.Errorf(tOpenRefused, label, string(out.Kind))
	case f.name != "":
		err = i18n.Errorf(tOpenRefusedName, f.name, string(out.Kind))
	default:
		err = i18n.Errorf(tOpenRefusedAny, string(out.Kind))
	}
	return &exitError{code: 2, err: err}
}

// tuiLabel names a TUI in the lines of asagao open: prj-security, pid 48213; or for one
// without a name pid 48213, ~/src/madoguchi.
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
// first; ▸ marks the one an open without --name or --to goes to.
func (a *app) openList(cmd *cobra.Command, dir, store, caller, name string) error {
	list, err := tuictl.List(dir, store)
	if err != nil {
		return err
	}
	if name != "" { // (--name: only that one, as it says itself)
		var keep []tuictl.Running
		for _, r := range list {
			if r.Info.Name == name {
				keep = append(keep, r)
			}
		}
		list = keep
	}
	if a.json {
		tuis := []*openTUIJSON{}
		for _, r := range list {
			tuis = append(tuis, tuiJSON(r))
		}
		return a.printJSON(struct {
			V    int            `json:"v"`
			TUIs []*openTUIJSON `json:"tuis"`
		}{1, tuis})
	}
	w := cmd.OutOrStdout()
	if len(list) == 0 {
		fmt.Fprintln(w, tOpenListNone.In(a.lang))
		return nil
	}
	chosen, _, kind := tuictl.Choose(list, caller, 0)
	writeOpenList(w, a.lang, list, chosen, kind == "", time.Now())
	return nil
}

func writeOpenList(w io.Writer, l i18n.Lang, list []tuictl.Running, chosen tuictl.Running, marked bool, now time.Time) {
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
		fmt.Fprintf(tw, "%s%s\t%d\t%s\t%s\n", mark, termsafe.String(name), r.Info.PID, homeShort(r.Info.Folder), when)
	}
	_ = tw.Flush()
}

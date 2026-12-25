package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/chromehost"
	"github.com/amasok/asagao/internal/chromesetup"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/webctl"
	"github.com/amasok/asagao/internal/xdg"
)

// asagao chrome (Issue #367, openspec/changes/archive/2026-12-24-chrome-extension-view): the
// Chrome extension that shows what is on the desk beside Asana. `chrome host` is what Chrome starts; it
// answers on its standard output, where nothing but the messages may be written, and reads
// the store only. install, uninstall and status are for what lets Chrome start it
// (internal/chromesetup).

func (a *app) chromeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "chrome",
		Short: "The Chrome extension that shows the local-only data beside Asana",
	}
	cmd.AddCommand(a.chromeInstallCmd(), a.chromeUninstallCmd(), a.chromeStatusCmd(), a.chromeHostCmd())
	return cmd
}

// chromeTarget is chromesetup.Target (the tests: their own program is a temporary one).
var chromeTarget = chromesetup.Target

// chromeNames are what the browsers call themselves.
var chromeNames = map[chromesetup.Browser]string{
	chromesetup.Chrome:           "Google Chrome",
	chromesetup.Chromium:         "Chromium",
	chromesetup.ChromeForTesting: "Google Chrome for Testing",
}

// browserFlag adds --browser to cmd; the function reads it.
func browserFlag(cmd *cobra.Command) func() (chromesetup.Browser, error) {
	name := cmd.Flags().String("browser", string(chromesetup.Chrome), "The browser: chrome, chromium or chrome-for-testing")
	return func() (chromesetup.Browser, error) { return chromesetup.ParseBrowser(*name) }
}

// chromeLine is the command that does verb ("install", "uninstall") for b.
func chromeLine(verb string, b chromesetup.Browser) string {
	line := "asagao chrome " + verb
	if b != chromesetup.Chrome {
		line += " --browser " + string(b)
	}
	return line
}

func (a *app) chromeInstallCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Let Chrome call asagao, and write the extension's files to load in Chrome",
		Long: "Writes the extension's files, a script that starts this asagao, and the setting that lets only this\n" +
			"extension call it. Load the folder it prints in chrome://extensions once. After upgrading asagao, run\n" +
			"it again to renew the extension.",
		Args: cobra.NoArgs,
	}
	browser := browserFlag(cmd)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		b, err := browser()
		if err != nil {
			return err
		}
		file, err := chromesetup.HostFile(b)
		if err != nil {
			return err
		}
		target, err := chromeTarget()
		if err != nil {
			return err
		}
		dir, err := chromeDir(true)
		if err != nil {
			return err
		}
		if err := chromesetup.Install(b, dir, target, chromehost.Origin); err != nil {
			return err
		}
		ext := chromesetup.ExtensionPath(dir)
		if moved := chromesetup.ConfigHomeMoved(); moved != "" {
			fmt.Fprintln(cmd.ErrOrStderr(), tChromeConfigHome.F(a.lang, moved, file))
		}
		if a.json {
			return a.printJSON(struct {
				Browser   chromesetup.Browser `json:"browser"`
				Extension string              `json:"extension"`
				Setting   string              `json:"setting"`
			}{b, ext, file})
		}
		out := cmd.OutOrStdout()
		fmt.Fprintln(out, tChromeInstalled.F(a.lang, chromeNames[b]))
		fmt.Fprintln(out, tChromeExtension.F(a.lang, ext))
		fmt.Fprintln(out)
		steps := []i18n.Text{tChromeFirstTime, tChromeStepDev, tChromeStepLoad}
		if runtime.GOOS == "darwin" {
			steps = append(steps, tChromeStepLoadMac)
		}
		for _, t := range append(steps, tChromeNextTime) {
			fmt.Fprintln(out, t.In(a.lang))
		}
		return nil
	}
	return cmd
}

// chromeDir is the folder of what chrome install writes, <data>/chrome, where it really is.
// With make it is made when missing, and checked to be only the user's (a script there is
// what Chrome starts).
func chromeDir(make bool) (string, error) {
	const name = "chrome"
	data := xdg.DataDir()
	if !filepath.IsAbs(data) {
		return "", i18n.Errorf(tChromeRelative, data)
	}
	if make {
		return webctl.PrivateSubdir(data, name)
	}
	if real, err := filepath.EvalSymlinks(data); err == nil {
		data = real
	}
	return filepath.Join(data, name), nil
}

func (a *app) chromeUninstallCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "uninstall",
		Short: "Stop Chrome from calling asagao, and remove what chrome install wrote",
		Long: "Removes the setting that lets the browser call asagao and, when no other browser uses them, the script\n" +
			"and the extension's files. The extension itself is removed in chrome://extensions.",
		Args: cobra.NoArgs,
	}
	browser := browserFlag(cmd)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		b, err := browser()
		if err != nil {
			return err
		}
		dir, err := chromeDir(false)
		if err != nil {
			return err
		}
		r, err := chromesetup.Uninstall(b, dir)
		if err != nil {
			return err
		}
		if a.json {
			return a.printJSON(struct {
				Browser chromesetup.Browser   `json:"browser"`
				Removed bool                  `json:"removed"`
				Others  []chromesetup.Browser `json:"others"`
				Left    string                `json:"left,omitempty"`
				// Elsewhere is a folder of another XDG_DATA_HOME, left as it is.
				Elsewhere string `json:"elsewhere,omitempty"`
			}{b, r.Setting, append([]chromesetup.Browser{}, r.Others...), r.Left, termsafe.String(r.Elsewhere)})
		}
		out := cmd.OutOrStdout()
		done := tChromeNotThere
		if r.Setting {
			done = tChromeRemoved
		}
		fmt.Fprintln(out, done.F(a.lang, chromeNames[b]))
		if len(r.Others) > 0 {
			var names []string
			for _, o := range r.Others {
				names = append(names, chromeNames[o])
			}
			fmt.Fprintln(out, tChromeOthersUse.F(a.lang, strings.Join(names, tChromeOthersSep.In(a.lang))))
		}
		if r.Left != "" {
			fmt.Fprintln(out, tChromeLeft.F(a.lang, r.Left))
		}
		if r.Elsewhere != "" { // (what a file said)
			fmt.Fprintln(out, tChromeElsewhere.F(a.lang, termsafe.String(r.Elsewhere), chromeLine("uninstall", b)))
		}
		fmt.Fprintln(out, tChromeRemoveSelf.In(a.lang))
		return nil
	}
	return cmd
}

// chromeStatus is what chrome status --json prints.
type chromeStatus struct {
	Browser chromesetup.Browser `json:"browser"`
	// SettingsError is why config.toml cannot be read.
	SettingsError string `json:"settings_error,omitempty"`
	chromesetup.Report
	Store chromesetup.Item `json:"store"`
}

// The states of the store beside chromesetup's.
const (
	chromeStoreNew    chromesetup.State = "new"
	chromeStoreUnread chromesetup.State = "unreadable"
)

func (a *app) chromeStatusCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Say whether Chrome can call asagao, and what to do when it cannot",
		Long:  "Looks at what chrome install wrote and at the local data, and changes nothing.",
		Args:  cobra.NoArgs,
	}
	browser := browserFlag(cmd)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		b, err := browser()
		if err != nil {
			return err
		}
		dir, err := chromeDir(false)
		if err != nil {
			return err
		}
		s := chromeStatus{Browser: b}
		if s.Report, err = chromesetup.Status(b, dir, chromehost.Origin); err != nil {
			return err
		}
		if a.settingsErr != nil {
			s.SettingsError = i18n.Message(a.lang, a.settingsErr)
		}
		s.Store = chromesetup.Item{Path: a.storePath(), State: a.chromeStoreState(cmd.Context())}
		if a.json {
			return a.printJSON(s)
		}
		a.printChromeStatus(cmd.OutOrStdout(), s)
		return nil
	}
	return cmd
}

// chromeStoreState is whether the host could read the store.
func (a *app) chromeStoreState(ctx context.Context) chromesetup.State {
	st, err := a.openReadOnly(ctx)
	switch {
	case err == nil:
		_ = st.Close()
		return chromesetup.OK
	case errors.Is(err, fs.ErrNotExist):
		return chromesetup.Missing
	case errors.Is(err, readmodel.ErrOlderSchema):
		return chromesetup.Old
	case errors.Is(err, readmodel.ErrNewerSchema):
		return chromeStoreNew
	}
	return chromeStoreUnread
}

// printChromeStatus prints a line for each thing looked at, with what puts it right.
func (a *app) printChromeStatus(out io.Writer, s chromeStatus) {
	l := a.lang
	install := chromeLine("install", s.Browser)
	line := func(t i18n.Text, args ...any) { fmt.Fprintln(out, t.F(l, args...)) }
	fix := func(how string) { fmt.Fprintln(out, "  "+tChromeFix.F(l, how)) }
	row := func(name i18n.Text, it chromesetup.Item, says map[chromesetup.State]i18n.Text) {
		say, ok := says[it.State]
		if !ok {
			say = map[chromesetup.State]i18n.Text{chromesetup.OK: tChromeOK, chromesetup.Missing: tChromeMissing,
				chromesetup.Wrong: tChromeWrong, chromesetup.Unknown: tChromeUnknown}[it.State]
		}
		if it.Path == "" {
			line(tChromeRow, name.In(l), say.In(l))
			return
		}
		line(tChromeRowPath, name.In(l), say.In(l), it.Path)
	}

	fmt.Fprintln(out, chromeNames[s.Browser])
	if s.SettingsError != "" {
		line(tChromeRow, tChromeRowSettings.In(l), s.SettingsError)
	}
	for _, r := range []struct {
		name i18n.Text
		it   chromesetup.Item
		says map[chromesetup.State]i18n.Text
	}{
		{tChromeRowSetting, s.Setting, nil},
		{tChromeRowScript, s.Script, nil},
		{tChromeRowTarget, s.Target, map[chromesetup.State]i18n.Text{chromesetup.Wrong: tChromeNotRun}},
		{tChromeRowExtension, s.Extension, map[chromesetup.State]i18n.Text{chromesetup.Old: tChromeOldFiles}},
	} {
		row(r.name, r.it, r.says)
		switch {
		case r.it.State == chromesetup.OK || r.it.State == chromesetup.Unknown:
		case r.it == s.Extension && r.it.State == chromesetup.Old:
			fix(tChromeFixReload.F(l, install))
		case r.it == s.Extension && r.it.State == chromesetup.Wrong: // the panel cannot tell
			fix(tChromeFixUpdate.F(l, install))
		default:
			fix(install)
		}
	}
	row(tChromeRowStore, s.Store, map[chromesetup.State]i18n.Text{chromesetup.Old: tChromeOldStore,
		chromeStoreNew: tChromeNewStore, chromeStoreUnread: tChromeUnread})
	if how, ok := map[chromesetup.State]i18n.Text{chromesetup.Missing: tChromeFixSync, chromesetup.Old: tChromeFixStart,
		chromeStoreNew: tChromeFixNewer}[s.Store.State]; ok {
		fix(how.In(l))
	}
	fmt.Fprintln(out)
	line(tChromePolicy)
}

// isChromeStatusCmd reports whether cmd is asagao chrome status.
func isChromeStatusCmd(cmd *cobra.Command) bool { return commandWords(cmd) == "chrome status" }

// prepareChromeStatus is what the root does before asagao chrome status, in place of what it
// does before the other commands: it moves no folder and keeps no record, and settings that
// cannot be read are one of the things it says.
func (a *app) prepareChromeStatus(cmd *cobra.Command) error {
	a.cfg, a.settingsErr = a.wiring.LoadSettings()
	a.decideLang(a.cfg)
	a.jsonOut = cmd.OutOrStdout()
	cmd.SetOut(termsafe.Writer(cmd.OutOrStdout()))
	cmd.SetErr(termsafe.Writer(cmd.ErrOrStderr()))
	return nil
}

func (a *app) chromeHostCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "host <origin>",
		Short:  "Answer the Chrome extension (Chrome starts this)",
		Hidden: true,
		// Chrome may add arguments of its own: none is a flag, nor too many.
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return chromehost.Serve(cmd.Context(), cmd.InOrStdin(), a.jsonOut, chromehost.Options{
				Open:       a.openChromeStore,
				Busy:       a.wiring.StoreBusy,
				PullTask:   a.pullTask,
				AddComment: a.chromeAddComment,
				Version:    currentBuild().Version,
				Extension:  chromesetup.Hash(),
				Log:        cmd.ErrOrStderr(),
				Now:        time.Now,
			})
		},
	}
}

// isChromeHostCmd reports whether cmd is asagao chrome host.
func isChromeHostCmd(cmd *cobra.Command) bool {
	return cmd.Name() == "host" && cmd.HasParent() && commandWords(cmd) == "chrome host"
}

// errChromeOrigin is a caller that is not the extension. Like all the host says on stderr,
// it names only the kind.
var errChromeOrigin = errors.New("bad_origin")

// prepareChromeHost is what the root does before asagao chrome host, in place of what it
// does before the other commands: it refuses any caller but the extension (exit code 2)
// before the settings or the store are read, moves no folder and keeps no record. Settings
// that cannot be read are told to the extension, not here (openChromeStore).
func (a *app) prepareChromeHost(cmd *cobra.Command, args []string) error {
	if len(args) == 0 || args[0] != chromehost.Origin {
		return &exitError{code: 2, err: errChromeOrigin}
	}
	a.jsonOut = cmd.OutOrStdout() // (termsafe's writer would break the lengths of the messages)
	cmd.SetOut(termsafe.Writer(cmd.OutOrStdout()))
	cmd.SetErr(termsafe.Writer(cmd.ErrOrStderr()))
	return nil
}

// openChromeStore reads the settings and opens the store for the host. It is called again
// after it failed, so that settings put right are followed.
func (a *app) openChromeStore(ctx context.Context) (*chromehost.Store, error) {
	cfg, err := a.wiring.LoadSettings()
	if err != nil {
		return nil, chromehost.CodeBadConfig
	}
	a.cfg = cfg
	st, err := a.openReadOnly(ctx)
	if err != nil {
		return nil, err
	}
	return &chromehost.Store{Reader: chromeReader{st}, ApproveIn: a.chromeApproveIn, Close: st.Close}, nil
}

// chromeApproveIn is where the user approves, by the settings read again.
func (a *app) chromeApproveIn() (string, error) {
	cfg, err := a.wiring.LoadSettings()
	if err != nil {
		return "", chromehost.CodeBadConfig
	}
	if on := a.wiring.WebApprovalEnabled; on != nil && on(cfg, nil) {
		return chromehost.ApproveInWeb, nil
	}
	return chromehost.ApproveInTUI, nil
}

// chromeReader is the host's reads over the use cases.
type chromeReader struct{ st *Local }

func (r chromeReader) SchemaChanged(ctx context.Context) (bool, error) {
	return r.st.SchemaChanged(ctx)
}

func (r chromeReader) Stats(ctx context.Context) (readmodel.Stats, error) {
	return r.st.App.Query().Stats(ctx)
}

func (r chromeReader) Revs(ctx context.Context) (readmodel.Revs, error) {
	return r.st.App.Query().Revs(ctx)
}

func (r chromeReader) AwaitingReplies(ctx context.Context) ([]readmodel.AwaitingReply, error) {
	return r.st.App.Query().AwaitingReplies(ctx)
}

func (r chromeReader) ApprovalList(ctx context.Context) (readmodel.ApprovalList, error) {
	return r.st.App.ApprovalReads(time.Now).ListView(ctx, false, "")
}

func (r chromeReader) AgentRequests(ctx context.Context) ([]agentwatch.Request, error) {
	return r.st.App.AgentRequests(time.Now).List(ctx)
}

func (r chromeReader) AgentChat(ctx context.Context, id string) (readmodel.AgentChat, error) {
	return r.st.App.AgentChats(time.Now).Get(ctx, id)
}

func (r chromeReader) Task(ctx context.Context, gid string) (usecase.TaskRead, error) {
	return r.st.App.Query().ReadTask(ctx, gid)
}

func (r chromeReader) DeleteQueued(ctx context.Context, gid string) (bool, error) {
	return r.st.App.Query().TaskDeleteQueued(ctx, gid)
}

func (r chromeReader) Tasks(ctx context.Context, in usecase.TaskList) ([]readmodel.TaskSummary, error) {
	return r.st.App.Query().ListTasksWhere(ctx, in)
}

func (r chromeReader) Anchored(ctx context.Context, gid string, newest int) (readmodel.DeskAnchored, error) {
	return r.st.App.Query().Anchored(ctx, gid, newest)
}

func (r chromeReader) CommentsMine(ctx context.Context, gid string) (readmodel.CommentsMine, error) {
	return r.st.App.Query().CommentsMine(ctx, gid, desk.ByChrome)
}

func (r chromeReader) AnchorSummaries(ctx context.Context) ([]readmodel.DeskAnchorSummary, error) {
	return r.st.App.Query().AnchorSummaries(ctx)
}

func (r chromeReader) Pulls(ctx context.Context, gid string) (usecase.TaskPullsView, error) {
	return r.st.App.Query().PullsOfTask(ctx, gid)
}

func (r chromeReader) Project(ctx context.Context, gid string) (*readmodel.ProjectOverview, error) {
	return r.st.App.Query().ProjectOverview(ctx, gid)
}

func (r chromeReader) ProjectSections(ctx context.Context, gid string) ([]readmodel.SectionView, error) {
	return r.st.App.Query().ProjectSections(ctx, gid)
}

func (r chromeReader) DeskProjects(ctx context.Context) ([]readmodel.ProjectView, error) {
	return r.st.App.Query().DeskProjects(ctx)
}

func (r chromeReader) DeskActivity(ctx context.Context, newest int) ([]readmodel.DeskActivity, error) {
	return r.st.App.Query().DeskActivity(ctx, 0, newest)
}

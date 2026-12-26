package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"text/tabwriter"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/agentask"
	"github.com/amasok/asagao/internal/browser"
	"github.com/amasok/asagao/internal/clipboard"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/explain"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/imageview"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/tui"
	"github.com/amasok/asagao/internal/xdg"
)

// tuiSyncInterval is the background sync interval (requirements 8 章: default 5 minutes).
const tuiSyncInterval = 5 * time.Minute

// tRequireApprovalHuman refuses --require-approval on the TUI (Issue #250, design.md 2.3):
// the user's own entry point, whose writes do not wait for approval.
var tRequireApprovalHuman = i18n.New("--require-approval は CLI と MCP の書き込みに効きます。TUI は利用者の入口なので付けられません",
	"--require-approval is for the writes of the CLI and MCP; the TUI is the user's own entry point, so it cannot be given")

// tStartEmptyFlag is a flag of where to start given as empty (--task ""): said by the CLI,
// which knows it was given (the TUI's CheckStart sees an empty value as none).
var tStartEmptyFlag = i18n.New("--%s が空です", "--%s is empty")

// startFlags checks the flags --project, --view and --task of cmd, valued project, view and
// task (their form only, tui.CheckStart: what they name is looked for in the TUI), and
// gives them as where to start (or open).
func startFlags(cmd *cobra.Command, project, view, task string) (tui.StartAt, error) {
	for _, f := range []struct{ name, v string }{{"project", project}, {"view", view}, {"task", task}} {
		if f.v == "" && cmd.Flags().Changed(f.name) {
			return tui.StartAt{}, i18n.Errorf(tStartEmptyFlag, f.name)
		}
	}
	s := tui.StartAt{Project: project, View: view, Task: task}
	if err := tui.CheckStart(s); err != nil {
		return tui.StartAt{}, err
	}
	return tui.TrimStart(s), nil
}

// startArgs checks the root's --project, --view and --task and gives them as where the TUI
// starts.
func (a *app) startArgs(cmd *cobra.Command) (tui.StartAt, error) {
	return startFlags(cmd, a.startProject, a.startView, a.startTask)
}

// knownKeys fails when [keys] names what is neither an action nor one of the ScreenSettings.
func knownKeys(keys map[string][]string) error {
	for id := range keys {
		if !slices.Contains(tui.ActionIDs(), id) &&
			!slices.ContainsFunc(tui.ScreenSettings(), func(s tui.ScreenSetting) bool { return s.ID == id }) {
			return fmt.Errorf("config [keys]: unknown action %q (see `asagao keys`)", id)
		}
	}
	return nil
}

func (a *app) runTUI(cmd *cobra.Command) error {
	ctx := cmd.Context()
	start, err := a.startArgs(cmd)
	if err != nil {
		return err
	}
	lock, sockDir, err := a.tuiLaneLock(cmd) // (--lane: one TUI of a lane, Issue #297・#303)
	if err != nil {
		return err
	}
	if lock != nil {
		defer lock.Release()
	}
	st, err := a.openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	keys, err := a.cfg.KeyBindings()
	if err != nil {
		return err
	}
	if err := knownKeys(keys); err != nil {
		return err
	}
	// the TUI writes local-only data as itself, not as the CLI (openStore), and the person at
	// it is never asked for a confirm token
	deps := tui.Deps{App: st.App.ForTUI(backupDir()), SyncInterval: tuiSyncInterval, OpenURL: browser.Open, ViewImages: a.viewImages,
		InlineImages: a.inlineImages(), RunEditor: a.runEditor,
		Theme: a.cfg.UI.Theme, Accent: a.cfg.UI.Accent, KeyBindings: keys, Keymap: a.cfg.UI.Keymap, ConfigFile: xdg.ConfigFile(),
		CacheDir: filepath.Join(xdg.CacheDir(), "attachments"), BackupDir: backupDir(), AuthScopes: a.cfg.Auth.Scopes,
		Searches: a.wiring.Searches, Views: a.wiring.Views, DeskPoll: tui.DeskPollInterval, Lang: a.lang, Audit: a.wiring.Audit,
		Start: start, CopyText: copyText, RemoteSession: remoteSession(os.Getenv)}
	a.wiring.Audit.SetEntry(desk.ByTUI) // the process is the TUI (its push's lines, Issue #190)
	// The connection outlives the call that makes it: it lives with the TUI's context.
	deps.Remote = a.remote(ctx, st)
	if a.offline {
		deps.Remote = a.offlineRemote(st)
	}
	deps.Agent = a.tuiAgent()
	deps.Explain = a.tuiExplain()
	a.tuiWeb(&deps)
	// the socket asagao open hands the TUI a place to open through (tuisock.go, Issue #297)
	var last atomic.Int64
	deps.LastInput = &last
	sock, notice, err := a.listenTUI(lock, sockDir, &last)
	if err != nil {
		return err // (a named TUI no open can reach is not started: design-name.md 2.2)
	}
	defer sock.close()
	deps.RemoteNotice = notice
	if lock != nil { // the approvals start filtered by the TUI's lane (Issue #303)
		deps.Lane = lock.Name()
	}
	m := tui.New(ctx, deps)
	closing := tui.NewClosing(m)
	p := tea.NewProgram(closing, tea.WithContext(ctx))
	sock.setProgram(p, closing)
	_, err = p.Run()
	m.StopAgent() // a question still being asked: its processes are stopped first
	if err == nil && closing.EndedFromOutside() {
		// (the user did not end it: it must not look as if it had fallen)
		fmt.Fprintln(cmd.ErrOrStderr(), tTUIEndedFromOutside.In(a.lang))
	}
	return err
}

// copyText is the TUI's y (Issue #287): text on the system clipboard with the OS's command,
// told by its name.
func copyText(ctx context.Context, text string) (string, error) {
	res, err := clipboard.Copy(ctx, text)
	return res.Command, err
}

// remoteSession reports whether asagao runs on the far side of SSH, where the OS's
// clipboard command would fill that computer's clipboard, not the user's.
func remoteSession(getenv func(string) string) bool {
	return getenv("SSH_CONNECTION") != "" || getenv("SSH_TTY") != ""
}

// tuiWeb gives the TUI the passkeys of asagao web (P, Issue #247): whether
// [web_approval] is on, the passkeys' file and the registration's server.
func (a *app) tuiWeb(deps *tui.Deps) {
	w := a.wiring
	if w.WebApprovalEnabled != nil {
		deps.WebApproval = w.WebApprovalEnabled(a.cfg, nil)
	}
	deps.WebApprovalOthersCanWrite = a.cfg.WebApproval.Enabled && a.cfg.Write.OthersCanWrite
	if w.WebCredentials != nil && w.WebRegistrar != nil {
		deps.WebCredentials, deps.WebRegistrar = w.WebCredentials(), w.WebRegistrar(a.lang)
	}
	deps.PrepareApprovalKey = w.PrepareApprovalKey
	deps.OpenLoopback = browser.OpenLoopback
}

// tuiAgent is [agent] for the TUI's questions (Issue #173).
func (a *app) tuiAgent() tui.AgentDeps {
	ag := tui.AgentDeps{Timeout: a.cfg.Agent.TimeoutDuration(), Markdown: askMarkdown}
	if a.wiring.Asker != nil {
		cfg := a.cfg
		// The agent asked gets ASAGAO_REQUIRE_APPROVAL=1 when the environment has it on
		// (Issue #250, design.md 2.4); the TUI's own writes do not wait for approval.
		requireApproval := a.envRequireApproval
		ag.Asker = func() (agentask.Asker, error) { return a.wiring.Asker(cfg, requireApproval) }
	}
	switch {
	case len(a.cfg.Agent.Command) > 0:
		ag.Name = filepath.Base(a.cfg.Agent.Command[0])
	case a.cfg.Agent.ExchangeDir != "":
		ag.Name = tAgentSharedDir.In(a.lang)
	}
	return ag
}

// tuiExplain is [explain] for the TUI's o p (Issue #445): nothing without a command, and
// only that it is refused when others can write config.toml. Any other error of the
// settings is told when the command is asked for.
func (a *app) tuiExplain() tui.ExplainDeps {
	if a.cfg.ExplainRefused != "" {
		return tui.ExplainDeps{Refused: true}
	}
	if a.wiring.Explainer == nil {
		return tui.ExplainDeps{}
	}
	runner, err := a.wiring.Explainer(a.cfg)
	switch {
	case err != nil:
		name := ""
		if c := a.cfg.Explain.Command; len(c) > 0 {
			name = termsafe.String(filepath.Base(c[0]))
		}
		return tui.ExplainDeps{Name: name, Start: func(string) (*explain.Run, error) { return nil, err }}
	case runner == nil:
		return tui.ExplainDeps{}
	}
	return tui.ExplainDeps{Start: runner.Start, Name: runner.Name()}
}

// viewImages shows images: inline in a full-screen viewer (a child process that takes over
// the terminal while the TUI is suspended), or in the OS image viewer.
func (a *app) viewImages(paths []string) tea.Cmd {
	protocol := imageview.Resolve(a.cfg.UI.ImageProtocol)
	self, err := os.Executable()
	if protocol == imageview.ProtocolOpen || err != nil {
		return func() tea.Msg {
			_ = imageview.OpenExternal(paths...)
			return tui.ImagesClosed()
		}
	}
	args := append([]string{"image-view", "--protocol", protocol}, paths...)
	return tea.ExecProcess(exec.Command(self, args...), func(error) tea.Msg { return tui.ImagesClosed() })
}

// inlineImages reports whether to draw images inside the detail pane (kitty Unicode
// placeholders; supported by kitty and Ghostty, not through multiplexers).
func (a *app) inlineImages() bool {
	return inlineImagesEnabled(a.cfg.UI.InlineImages, a.cfg.UI.ImageProtocol, os.Getenv)
}

// inlineImagesEnabled decides ui.inline_images. "auto" turns it on only when the terminal
// is known to draw Unicode placeholders (kitty, Ghostty, herdr): ui.image_protocol = "kitty"
// is not enough, as tmux and zellij pass kitty images through but leave placeholders blank.
// Otherwise images are shown as "[画像N]（i で表示）"; inline_images = "on" forces it.
func inlineImagesEnabled(setting, protocol string, getenv func(string) string) bool {
	switch setting {
	case "on":
		return true
	case "off":
		return false
	}
	if protocol != "" && protocol != imageview.ProtocolAuto && protocol != imageview.ProtocolKitty {
		return false // iterm / open chosen explicitly
	}
	return imageview.PlaceholdersSupported(getenv)
}

// runEditor opens path in ui.editor, $VISUAL, $EDITOR, nvim or vi (in that order) while the
// TUI is suspended.
func (a *app) runEditor(path string, done func(error) tea.Msg) tea.Cmd {
	args := strings.Fields(a.editorCommand())
	return tea.ExecProcess(exec.Command(args[0], append(args[1:], path)...), done)
}

func (a *app) keysCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "keys",
		Short: "List the TUI's action names (for changing keys in [keys] of config.toml)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			fmt.Fprintln(cmd.OutOrStdout(), tKeysExample.In(a.lang))
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			for _, k := range tui.DefaultKeys() {
				fmt.Fprintf(w, "  %s\t%s\n", k.ID, k.Keys)
			}
			if err := w.Flush(); err != nil {
				return err
			}
			if n := tui.ClassicNotice(a.lang, a.cfg.UI.Keymap); n != "" {
				fmt.Fprintln(cmd.OutOrStdout(), "\n"+n)
			}
			if keys, err := a.cfg.KeyBindings(); err == nil {
				for _, c := range slices.Concat(tui.KeyConflicts(a.lang, keys), tui.LostKeys(a.lang, keys), tui.ScreenKeyNotices(a.lang, keys)) {
					fmt.Fprintln(cmd.ErrOrStderr(), tKeysConflict.F(a.lang, c))
				}
			}
			return nil
		},
	}
}

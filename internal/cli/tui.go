package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/agentask"
	usecase "github.com/amasok/asagao/internal/app" // the cli package has its own type app
	"github.com/amasok/asagao/internal/browser"
	"github.com/amasok/asagao/internal/clipboard"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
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

// The checks of where the TUI starts (Issue #281, design.md 1.3): the value given is never
// put in the error, only which flag it is.
var (
	tStartEmpty   = i18n.New("--%s が空です", "--%s is empty")
	tStartLong    = i18n.New("--%s が長すぎます (%d バイトまで)", "--%s is too long (%d bytes at most)")
	tStartChars   = i18n.New("--%s に使えない文字があります", "--%s has characters that cannot be used")
	tStartTaskArg = i18n.New("--task には gid か desk:… か gh:PVTI_… か Asana のタスクの URL を書いてください (名前で探すには、開いてから / で検索します)",
		"--task takes a gid, desk:…, gh:PVTI_… or the URL of an Asana task (to find one by its name, search with / once it is open)")
	tStartTaskLocal = i18n.New("--task の local:…・gh:new:… は送ると変わる仮の gid です。送ったあとの gid を書いてください",
		"--task's local:… or gh:new:… is a temporary gid that changes once it is sent: give the gid it has after it was sent")
	tStartViewAlone = i18n.New("--view には --project か --task を付けてください (ビューはプロジェクトごとにあります)",
		"--view needs --project or --task (views belong to a project)")
)

// startArgMax is the most bytes --project, --view and --task take.
const startArgMax = 256

// startArgs checks the root's --project, --view and --task (their form only: what they
// name is looked for in the TUI) and gives them as where the TUI starts.
func (a *app) startArgs(cmd *cobra.Command) (tui.StartAt, error) {
	for _, f := range []struct{ name, v string }{{"project", a.startProject}, {"view", a.startView}, {"task", a.startTask}} {
		if f.v == "" && !cmd.Flags().Changed(f.name) {
			continue
		}
		switch {
		case strings.TrimSpace(f.v) == "":
			return tui.StartAt{}, i18n.Errorf(tStartEmpty, f.name)
		case len(f.v) > startArgMax:
			return tui.StartAt{}, i18n.Errorf(tStartLong, f.name, startArgMax)
		case !termsafe.Safe(f.v) || strings.ContainsAny(f.v, "\n\r\t"):
			return tui.StartAt{}, i18n.Errorf(tStartChars, f.name)
		}
	}
	task := strings.TrimSpace(a.startTask)
	switch {
	case task == "":
	case gid.IsLocal(task) || gid.IsGitHubNew(task):
		return tui.StartAt{}, i18n.Errorf(tStartTaskLocal)
	case !gid.IsServer(task) && !usecase.LocalOnly(task) && !usecase.IsGitHubItemID(task):
		return tui.StartAt{}, i18n.Errorf(tStartTaskArg)
	}
	if a.startView != "" && a.startProject == "" && a.startTask == "" {
		return tui.StartAt{}, i18n.Errorf(tStartViewAlone)
	}
	return tui.StartAt{Project: strings.TrimSpace(a.startProject), View: strings.TrimSpace(a.startView), Task: task}, nil
}

func (a *app) runTUI(cmd *cobra.Command) error {
	ctx := cmd.Context()
	start, err := a.startArgs(cmd)
	if err != nil {
		return err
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
	for id := range keys {
		if !slices.Contains(tui.ActionIDs(), id) {
			return fmt.Errorf("config [keys]: unknown action %q (see `asagao keys`)", id)
		}
	}
	// the TUI writes local-only data as itself, not as the CLI (openStore)
	deps := tui.Deps{App: st.App.WithDesk(desk.ByTUI, backupDir()), SyncInterval: tuiSyncInterval, OpenURL: browser.Open, ViewImages: a.viewImages,
		InlineImages: a.inlineImages(), RunEditor: a.runEditor,
		Theme: a.cfg.UI.Theme, Accent: a.cfg.UI.Accent, KeyBindings: keys,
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
	a.tuiWeb(&deps)
	m := tui.New(ctx, deps)
	_, err = tea.NewProgram(m, tea.WithContext(ctx)).Run()
	m.StopAgent() // a question still being asked: its processes are stopped first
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

// viewImages shows images: inline in a full-screen viewer (a child process that takes over
// the terminal while the TUI is suspended), or in the OS image viewer.
func (a *app) viewImages(paths []string) tea.Cmd {
	protocol := imageview.Resolve(a.cfg.UI.ImageProtocol)
	self, err := os.Executable()
	if protocol == imageview.ProtocolOpen || err != nil {
		return func() tea.Msg {
			_ = imageview.OpenExternal(paths...)
			return nil
		}
	}
	args := append([]string{"image-view", "--protocol", protocol}, paths...)
	return tea.ExecProcess(exec.Command(self, args...), func(error) tea.Msg { return nil })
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
			for _, id := range tui.ActionIDs() {
				fmt.Fprintln(cmd.OutOrStdout(), "  "+id)
			}
			if keys, err := a.cfg.KeyBindings(); err == nil {
				for _, c := range tui.KeyConflicts(a.lang, keys) {
					fmt.Fprintln(cmd.ErrOrStderr(), tKeysConflict.F(a.lang, c))
				}
			}
			return nil
		},
	}
}

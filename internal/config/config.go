// Package config loads asagao settings from ~/.config/asagao/config.toml.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/xdg"
)

const appName = xdg.AppName

// The settings' types are internal/settings's; config reads them from config.toml.
type (
	Config            = settings.Config
	UIConfig          = settings.UIConfig
	MCPConfig         = settings.MCPConfig
	AuthConfig        = settings.AuthConfig
	OnePasswordConfig = settings.OnePasswordConfig
	SyncConfig        = settings.SyncConfig
)

// Token store backends (settings').
const (
	TokenStoreKeychain  = settings.TokenStoreKeychain
	TokenStore1Password = settings.TokenStore1Password
	TokenStoreFile      = settings.TokenStoreFile
)

// Default is settings.Default.
func Default() Config { return settings.Default() }

// Load reads the config file, falling back to defaults when it does not exist.
// ASANA_CLIENT_ID overrides auth.client_id.
func Load() (Config, error) {
	cfg := Default()
	path := FilePath()
	b, fi, err := readConfig(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return cfg, err
	default:
		if err := parse(b, &cfg); err != nil {
			return cfg, fmt.Errorf("parse %s: %w", path, err)
		}
	}
	if v := os.Getenv("ASANA_CLIENT_ID"); v != "" {
		cfg.Auth.ClientID = v
	}
	if err := validate(cfg); err != nil {
		cfg.Agent.Command = nil // not run from settings that were refused
		cfg.Explain.Command = nil
		return cfg, err
	}
	// Someone else can write config.toml, or could take it away or put another in its place
	// (its folder or a folder on the way to it is not safe, or it is a link), even when
	// there is no file.
	others := fi != nil && writableByOthers(fi) || othersCanReplace(path, fi)
	if len(cfg.Agent.Command) > 0 && others {
		// why [agent] command is not used (wire says it again in the language shown)
		cfg.Agent.Command, cfg.AgentRefused = nil, tAgentRefused.In(i18n.Default())
	}
	if len(cfg.Explain.Command) > 0 && others {
		// why [explain] command is not used (Issue #445; wire says it again in the language shown)
		cfg.Explain.Command, cfg.ExplainRefused = nil, tExplainRefused.In(i18n.Default())
	}
	if cfg.Audit.File != "" && others {
		// another could name any file of the user's to append to (Issue #190)
		cfg.Audit.File, cfg.Audit.OthersCanWrite = "", true
	}
	if others {
		// another could turn the approvals off (Issue #246): they are required
		cfg.Write.OthersCanWrite = true
	}
	return cfg, nil
}

// othersCanReplace reports whether someone else could change which config.toml is at path
// (placeUnsafe), or whether the file read (fi, nil when there was none) is not the one
// at path now.
func othersCanReplace(path string, fi fs.FileInfo) bool {
	if placeUnsafe(path) {
		return true
	}
	if fi == nil {
		return false
	}
	lfi, err := os.Lstat(path)
	return err != nil || !os.SameFile(lfi, fi)
}

// WebApprovalEnabled reports whether [web_approval] enabled is on, as Load returned cfg
// and err (Issue #247, design.md 1 章の 1): settings that could not be read or are wrong
// (err), or that someone else can write (Write.OthersCanWrite: they could turn it on),
// are read as off. Call it as WebApprovalEnabled(config.Load()).
func WebApprovalEnabled(cfg Config, err error) bool {
	return err == nil && cfg.WebApproval.Enabled && !cfg.Write.OthersCanWrite
}

// maxConfigSize is the most config.toml may hold (#383): it is read again and again while
// asagao runs, and a hand-written one takes a few KiB.
const maxConfigSize = 1 << 20

// readConfig reads the config file, with what the open file is (its owner and mode, for
// [agent] command), so that both are of the same file. A symbolic link is followed (a
// dotfiles folder; Load then takes the file for one others may change). What is not a
// regular file, or holds more than maxConfigSize, is an error, without waiting on a FIFO.
func readConfig(path string) ([]byte, fs.FileInfo, error) {
	b, fi, err := privfile.ReadLimited(path, privfile.FollowLink, maxConfigSize, nil)
	switch {
	case errors.Is(err, privfile.ErrTooLarge):
		return nil, nil, i18n.Errorf(tConfigTooLarge, path)
	case errors.Is(err, privfile.ErrNotRegular):
		return nil, nil, i18n.Errorf(tConfigNotRegular, path)
	}
	return b, fi, err
}

// parse decodes TOML into cfg. Asana client IDs are all digits, so an unquoted
// `client_id = 123` (a TOML integer) is accepted as well as the string form; so is a
// field's gid in `[github] pr_field`.
func parse(b []byte, cfg *Config) error {
	var raw map[string]any
	if err := toml.Unmarshal(b, &raw); err != nil {
		return err
	}
	if a, ok := raw["auth"].(map[string]any); ok {
		if n, ok := a["client_id"].(int64); ok {
			a["client_id"] = strconv.FormatInt(n, 10)
		}
		if op, ok := a["onepassword"].(map[string]any); ok {
			if _, ok := op["item"]; ok {
				cfg.Auth.OnePassword.LegacyItem = ""
			}
		}
	}
	// [github] pr_field may be a field's gid, all digits as well (Issue #167).
	if g, ok := raw["github"].(map[string]any); ok {
		if n, ok := g["pr_field"].(int64); ok {
			g["pr_field"] = strconv.FormatInt(n, 10)
		}
	}
	// [explain] command written as one string (a shell line) is told how to write it; other
	// wrong types are left to the decoder's error.
	explain, _ := raw["explain"].(map[string]any)
	if _, ok := explain["command"].(string); ok {
		return i18n.Errorf(tExplainNotArray)
	}
	normalized, err := toml.Marshal(raw)
	if err != nil {
		return err
	}
	if err := toml.Unmarshal(normalized, cfg); err != nil {
		return typeNameError{err}
	}
	if _, ok := explain["command"]; ok && cfg.Explain.Command == nil {
		cfg.Explain.Command = []string{}
	}
	// `command = []` is a command written empty (refused), not one left out.
	if a, ok := raw["agent"].(map[string]any); ok {
		if _, ok := a["command"]; ok && cfg.Agent.Command == nil {
			cfg.Agent.Command = []string{}
		}
	}
	return nil
}

// settingsType matches the Go type names a decode error shows (struct field
// settings.SyncConfig.CompletedDays).
var settingsType = regexp.MustCompile(`\bsettings\.(\w*Config)\b`)

// typeNameError shows a decode error as before the types moved to internal/settings: the
// struct fields are named config.X, as they were. It unwraps to the error it holds.
type typeNameError struct{ err error }

func (e typeNameError) Error() string {
	return settingsType.ReplaceAllString(e.err.Error(), "config.$1")
}
func (e typeNameError) Unwrap() error { return e.err }

func validate(c Config) error {
	switch c.Auth.TokenStore {
	case TokenStoreKeychain, TokenStore1Password, TokenStoreFile:
	default:
		return fmt.Errorf("auth.token_store: unknown value %q (want keychain, 1password or file)", c.Auth.TokenStore)
	}
	switch c.UI.ImageProtocol {
	case "auto", "iterm", "kitty", "open":
	default:
		return fmt.Errorf("ui.image_protocol: unknown value %q (want auto, iterm, kitty or open)", c.UI.ImageProtocol)
	}
	switch c.UI.Theme {
	case "", "auto", "dark", "light":
	default:
		return fmt.Errorf("ui.theme: unknown value %q (want auto, dark or light)", c.UI.Theme)
	}
	switch c.UI.Keymap {
	case "", settings.KeymapVerbs, settings.KeymapClassic: // (classic is gone, but a file that says so still starts)
	default:
		return fmt.Errorf("ui.keymap: unknown value %q (want verbs)", c.UI.Keymap)
	}
	switch c.UI.Language {
	case "", "auto", "ja", "en":
	default:
		return fmt.Errorf("ui.language: unknown value %q (want auto, ja or en)", c.UI.Language)
	}
	if _, err := c.KeyBindings(); err != nil {
		return err
	}
	switch c.UI.InlineImages {
	case "auto", "on", "off":
	default:
		return fmt.Errorf("ui.inline_images: unknown value %q (want auto, on or off)", c.UI.InlineImages)
	}
	for _, d := range c.MCP.UploadDirs {
		if d != "~" && !strings.HasPrefix(d, "~/") && !filepath.IsAbs(d) {
			return fmt.Errorf("mcp.upload_dirs: %q must be an absolute path or start with ~/", d)
		}
	}
	switch c.Write.Approval {
	case "", settings.ApprovalOff, settings.ApprovalRequired:
	default:
		return fmt.Errorf("write.approval: unknown value %q (want off or required)", c.Write.Approval)
	}
	if c.Auth.RedirectPort <= 0 || c.Auth.RedirectPort > 65535 {
		return fmt.Errorf("auth.redirect_port: invalid port %d", c.Auth.RedirectPort)
	}
	if err := validateAgent(c.Agent); err != nil {
		return err
	}
	if err := validateExplain(c.Explain); err != nil {
		return err
	}
	if err := settings.CheckAgentFooter(c.Write.AgentCommentFooter); err != nil {
		return err
	}
	if err := settings.CheckSendWarnWords(c.Local.SendWarnWords); err != nil {
		return err
	}
	return validateGitHub(c.GitHub)
}

// validateGitHub checks [github] (#104): a known token source, and repositories that are
// "owner/name", at most settings.MaxGitHubRepos of them.
func validateGitHub(g settings.GitHubConfig) error {
	switch g.Token {
	case settings.GitHubTokenStore, settings.GitHubTokenGH:
	default:
		return fmt.Errorf("github.token: unknown value %q (want store or gh)", g.Token)
	}
	if len(g.Repos) > settings.MaxGitHubRepos {
		return fmt.Errorf("github.repos: %d repositories (at most %d)", len(g.Repos), settings.MaxGitHubRepos)
	}
	for _, r := range g.Repos {
		if !settings.ValidGitHubRepo(r) {
			return fmt.Errorf("github.repos: %q is not owner/name", r)
		}
	}
	if len(g.Projects) > settings.MaxGitHubProjects {
		return fmt.Errorf("github.projects: %d projects (at most %d)", len(g.Projects), settings.MaxGitHubProjects)
	}
	seen := map[string]bool{}
	for _, p := range g.Projects {
		if !settings.ValidGitHubProject(p) {
			return fmt.Errorf("github.projects: %q is not owner/number", p)
		}
		if k := strings.ToLower(p); seen[k] {
			return fmt.Errorf("github.projects: %q is listed twice", p)
		} else {
			seen[k] = true
		}
	}
	if utf8.RuneCountInString(g.PRField) > settings.MaxPRFieldLen {
		return fmt.Errorf("github.pr_field: longer than %d characters", settings.MaxPRFieldLen)
	}
	if !utf8.ValidString(g.PRField) || strings.ContainsFunc(g.PRField, unicode.IsControl) {
		return errors.New("github.pr_field: must not have line breaks or control characters")
	}
	return nil
}

// ConfigDir follows XDG: $XDG_CONFIG_HOME/asagao or ~/.config/asagao (also on macOS).
func ConfigDir() string { return xdg.ConfigDir() }

// DataDir follows XDG: $XDG_DATA_HOME/asagao or ~/.local/share/asagao.
func DataDir() string { return xdg.DataDir() }

// CacheDir follows XDG: $XDG_CACHE_HOME/asagao or ~/.cache/asagao (downloaded attachments).
func CacheDir() string { return xdg.CacheDir() }

func FilePath() string { return xdg.ConfigFile() }

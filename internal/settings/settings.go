// Package settings holds asagao's settings as types: what config.toml sets (internal/config
// reads it) and the defaults. It has no file or TOML code, so the entry points can take the
// settings without importing the config adapter (the shared types layer, like readmodel).
package settings

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/xdg"
)

// Token store backends.
const (
	TokenStoreKeychain  = "keychain"
	TokenStore1Password = "1password"
	TokenStoreFile      = "file"
)

// Config is all the settings.
type Config struct {
	Auth AuthConfig `toml:"auth"`
	Sync SyncConfig `toml:"sync"`
	UI   UIConfig   `toml:"ui"`
	MCP  MCPConfig  `toml:"mcp"`
	// GitHub is where asagao looks for the pull requests of the Asana tasks (#104).
	GitHub GitHubConfig `toml:"github"`
	// Local is [local]: the local-only data.
	Local LocalConfig `toml:"local"`
	// Write is [write]: the rules of every write by the CLI and MCP (Issue #189).
	Write WriteConfig `toml:"write"`
	// Keys rebinds TUI shortcuts: action name = "key" or ["key", ...] (see `asagao keys`).
	Keys map[string]any `toml:"keys"`
	// Agent is [agent]: the agent asked about a task (Issue #173).
	Agent AgentConfig `toml:"agent"`
	// Audit is [audit]: the record of the writes (Issue #190).
	Audit AuditConfig `toml:"audit"`
	// WebApproval is [web_approval]: approving the agents' writes in the browser with a
	// passkey (asagao web, Issue #247).
	WebApproval WebApprovalConfig `toml:"web_approval"`
	// AgentRefused says why [agent] command is not used ("" when it is): config.toml can be
	// written by someone else (internal/config sets it, and empties Agent.Command).
	AgentRefused string `toml:"-"`
	// Explain is [explain]: the user's own command that opens the explanation of a task
	// (Issue #445).
	Explain ExplainConfig `toml:"explain"`
	// ExplainRefused says why [explain] command is not used ("" when it is): config.toml
	// can be written by someone else (internal/config sets it, and empties Explain.Command).
	ExplainRefused string `toml:"-"`
}

// AgentConfig is [agent] (Issue #173): how a question about a task is handed to an agent,
// by running Command (argv, no shell) or through the shared folder ExchangeDir (one of the
// two), and how long the answer is waited for.
type AgentConfig struct {
	Command     []string `toml:"command"`
	ExchangeDir string   `toml:"exchange_dir"`
	// Timeout is a duration ("5m"); "" is DefaultAgentTimeout.
	Timeout string `toml:"timeout"`
}

// The bounds of [agent] timeout, and its default.
const (
	DefaultAgentTimeout = 5 * time.Minute
	MinAgentTimeout     = 10 * time.Second
	MaxAgentTimeout     = 30 * time.Minute
)

// TimeoutDuration is [agent] timeout as a duration: DefaultAgentTimeout when it is not set
// or not a duration within the bounds (internal/config refuses those).
func (c AgentConfig) TimeoutDuration() time.Duration {
	d, err := time.ParseDuration(c.Timeout)
	if err != nil || d < MinAgentTimeout || d > MaxAgentTimeout {
		return DefaultAgentTimeout
	}
	return d
}

// ExpandedCommand is [agent] command with a leading "~/" of its first word replaced by the
// home folder (nil when there is no command, or no home folder to expand it with).
func (c AgentConfig) ExpandedCommand() []string { return expandCommand(c.Command) }

// expandCommand is argv with a leading "~/" of its first word replaced by the home folder
// (nil when argv is empty, or there is no home folder to expand it with). The other words
// are left as they are: no shell reads them.
func expandCommand(argv []string) []string {
	if len(argv) == 0 {
		return nil
	}
	out := slices.Clone(argv)
	if strings.HasPrefix(out[0], "~/") {
		home, _ := os.UserHomeDir()
		if home == "" {
			return nil
		}
		out[0] = filepath.Join(home, out[0][2:])
	}
	return out
}

// ExplainConfig is [explain] (Issue #445): the user's own command that opens the
// explanation of a task. Command is argv (no shell); "{gid}" in its arguments (not in its
// first word) is replaced by the task's gid, and nothing else of the task is handed to it.
type ExplainConfig struct {
	Command []string `toml:"command"`
}

// ExpandedCommand is [explain] command with a leading "~/" of its first word replaced by
// the home folder (nil when there is no command, or no home folder to expand it with).
func (c ExplainConfig) ExpandedCommand() []string { return expandCommand(c.Command) }

// ExpandedExchangeDir is [agent] exchange_dir with a leading "~/" replaced by the home
// folder ("" when it is not set, or there is no home folder to expand it with).
func (c AgentConfig) ExpandedExchangeDir() string {
	d := c.ExchangeDir
	if d == "" {
		return ""
	}
	if d == "~" || strings.HasPrefix(d, "~/") {
		home, _ := os.UserHomeDir()
		if home == "" {
			return ""
		}
		d = filepath.Join(home, strings.TrimPrefix(d, "~"))
	}
	return filepath.Clean(d)
}

// keySafe reports whether s (a key or an action of [keys]) can be shown as it is: no
// control character (a tab neither) and nothing else termsafe takes out.
func keySafe(s string) bool {
	return termsafe.Safe(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}

// KeyBindings returns [keys] as action -> keys.
func (c Config) KeyBindings() (map[string][]string, error) {
	out := map[string][]string{}
	for action, v := range c.Keys {
		switch v := v.(type) {
		case string:
			out[action] = []string{v}
		case []any:
			for _, k := range v {
				s, ok := k.(string)
				if !ok {
					return nil, fmt.Errorf("keys.%s: keys must be strings", action)
				}
				out[action] = append(out[action], s)
			}
		default:
			return nil, fmt.Errorf("keys.%s: want a string or a list of strings", action)
		}
		for _, k := range out[action] {
			// A key is shown in the header, the footer and the help: a control character
			// there would reach the terminal (#308), and so would what termsafe takes out
			// besides (bidi controls, U+2028/2029, tag characters). The key is quoted, not printed.
			if !keySafe(k) {
				name := action
				if !keySafe(name) {
					name = strconv.Quote(name)
				}
				return nil, fmt.Errorf("keys.%s: key %q has a control character", name, k)
			}
		}
	}
	return out, nil
}

type UIConfig struct {
	// ImageProtocol is how images are shown: "auto" (detect the terminal), "iterm"
	// (iTerm2 / WezTerm), "kitty" (kitty / Ghostty) or "open" (the OS image viewer).
	ImageProtocol string `toml:"image_protocol"`
	// InlineImages draws images inside the detail pane where they appear in the text:
	// "auto" (when the image protocol is kitty), "on" or "off".
	InlineImages string `toml:"inline_images"`
	// Editor is the command used to edit tasks and comments (default: $VISUAL, $EDITOR, nvim).
	Editor string `toml:"editor"`
	// Theme is "auto" (follow the terminal background), "dark" or "light".
	Theme string `toml:"theme"`
	// Accent is the accent color, e.g. "#7aa2f7" ("" = default).
	Accent string `toml:"accent"`
	// Language is the display language of the TUI, the CLI and MCP: "auto" (or "")
	// follows the environment, "ja" or "en" (#184). ASAGAO_LANG overrides it.
	Language string `toml:"language"`
	// RemoteOpen lets another process (asagao open, MCP's open_in_tui) hand the running
	// TUI a place to open (Issue #297). nil (not written) is on; false makes the TUI answer
	// "off" to every open (it still answers info, and a named TUI still holds its name).
	RemoteOpen *bool `toml:"remote_open"`
	// Keymap chooses nothing any more: the TUI has one set of keys, KeymapVerbs (Issue
	// #326). It is read so that a file with KeymapClassic still starts and is told so.
	Keymap string `toml:"keymap"`
}

// The values of UIConfig.Keymap.
const (
	KeymapClassic = "classic" // the keys before, gone since v0.22.0
	KeymapVerbs   = "verbs"   // one key per verb, the same on every screen
)

// RemoteOpenOn reports whether [ui] remote_open is on (on when it is not written).
func (c UIConfig) RemoteOpenOn() bool { return c.RemoteOpen == nil || *c.RemoteOpen }

type MCPConfig struct {
	// UploadDirs are folders (besides the current folder, ~/Downloads and ~/Desktop) whose
	// files the MCP tool upload_attachment may send to Asana. "~/" is the home folder.
	UploadDirs []string `toml:"upload_dirs"`
	// Tools are the groups and tools asagao mcp lists (Issue #314) when --tools is not
	// given: nil when [mcp] tools is not written (core then), an empty list when it is
	// written empty (an error).
	Tools *[]string `toml:"tools,omitempty"`
}

// ExpandedUploadDirs returns [mcp] upload_dirs with "~" replaced by the home folder.
func (c MCPConfig) ExpandedUploadDirs() []string {
	home, _ := os.UserHomeDir()
	var out []string
	for _, d := range c.UploadDirs {
		if d == "~" || strings.HasPrefix(d, "~/") {
			if home == "" {
				continue
			}
			d = filepath.Join(home, strings.TrimPrefix(d, "~"))
		}
		out = append(out, filepath.Clean(d))
	}
	return out
}

// GitHub's token sources (GitHubConfig.Token).
const (
	// GitHubTokenStore is the Personal Access Token saved by `asagao auth login --provider github`.
	GitHubTokenStore = "store"
	// GitHubTokenGH borrows `gh auth token`; asagao saves nothing.
	GitHubTokenGH = "gh"
)

// MaxGitHubRepos is the most repositories [github] repos may list.
const MaxGitHubRepos = 30

// githubRepo is "owner/name" as GitHub allows them: an owner of 1-39 letters, digits and
// '-', a name of 1-100 letters, digits, '.', '_' and '-'.
var githubRepo = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}/[A-Za-z0-9._-]{1,100}$`)

// ValidGitHubRepo reports whether s is "owner/name" (a name of only dots is refused).
func ValidGitHubRepo(s string) bool {
	if !githubRepo.MatchString(s) {
		return false
	}
	name := s[strings.IndexByte(s, '/')+1:]
	return strings.Trim(name, ".") != ""
}

// MaxGitHubProjects is the most Projects (v2) [github] projects may list (Issue #105).
const MaxGitHubProjects = 10

// githubProject is "owner/number" of a GitHub Project (v2): the owner (a user or an
// organization) as a repository's, and the project's number.
var githubProject = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}/[0-9]{1,9}$`)

// ValidGitHubProject reports whether s is "owner/number" (a number from 1).
func ValidGitHubProject(s string) bool {
	if !githubProject.MatchString(s) {
		return false
	}
	return strings.TrimLeft(s[strings.IndexByte(s, '/')+1:], "0") != ""
}

// NormalizeGitHubProject is project s as asagao keeps it: the owner lowercased, the
// number without leading zeros ("" when s is not ValidGitHubProject).
func NormalizeGitHubProject(s string) string {
	if !ValidGitHubProject(s) {
		return ""
	}
	owner, num, _ := strings.Cut(s, "/")
	return strings.ToLower(owner) + "/" + strings.TrimLeft(num, "0")
}

// NormalizeGitHubProjects are ps normalized (NormalizeGitHubProject), the invalid ones and
// the repeated ones left out, in their order.
func NormalizeGitHubProjects(ps []string) []string {
	var out []string
	for _, p := range ps {
		if s := NormalizeGitHubProject(p); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// LocalConfig is [local]: the local-only data (docs/local.md).
type LocalConfig struct {
	// AgentSend lets an agent send its own thread comments to Asana by itself (Issue #151
	// 段 4: MCP's send_comment_to_asana, the CLI's local send --yes). Unset: allowed.
	AgentSend *bool `toml:"agent_send"`
	// SendWarnWords are the words the confirmations and dry runs of a send to Asana or
	// GitHub tell about when they are in what is sent (Issue #328; none by default).
	// CheckSendWarnWords checks them.
	SendWarnWords []string `toml:"send_warn_words"`
}

// WarnWords is [local] send_warn_words as they are looked for: without the spaces (U+0020,
// U+3000) around each.
func (c LocalConfig) WarnWords() []string {
	var out []string
	for _, w := range c.SendWarnWords {
		if w = strings.Trim(w, footerSpaces); w != "" {
			out = append(out, w)
		}
	}
	return out
}

// AgentSendOn reports whether [local] agent_send allows an agent's sends by itself.
func (c LocalConfig) AgentSendOn() bool { return c.AgentSend == nil || *c.AgentSend }

// WriteConfig is [write] (Issue #189).
type WriteConfig struct {
	// RequireConfirm refuses, in the CLI and MCP (not the TUI), a change of an Asana task's
	// custom fields and a comment written without the confirm token of a dry run.
	RequireConfirm bool `toml:"require_confirm"`
	// AgentCommentFooter is the line added at the end of an Asana comment an agent writes
	// (Issue #248; "": none). "{by}" in it is the writer's name. CheckAgentFooter checks it.
	AgentCommentFooter string `toml:"agent_comment_footer"`
	// Approval is ApprovalOff ("" is the same) or ApprovalRequired: the agents' writes
	// (MCP, the CLI) wait for the user's approval in the TUI before they are sent (Issue
	// #246).
	Approval string `toml:"approval"`
	// OthersCanWrite: the settings file can be written by someone else, so that its
	// [write] cannot be trusted to turn the approvals off (internal/config sets it, and
	// the approvals are then required).
	OthersCanWrite bool `toml:"-"`
}

// WebApprovalConfig is [web_approval] (Issue #247): Enabled lets asagao web approve the
// agents' writes with a passkey (off by default). internal/config reads it as off when
// the settings cannot be read, are wrong or can be written by someone else
// (config.WebApprovalEnabled).
type WebApprovalConfig struct {
	Enabled bool `toml:"enabled"`
}

// The values of [write] approval.
const (
	ApprovalOff      = "off"
	ApprovalRequired = "required"
)

// AgentFooter is [write] agent_comment_footer as it is used: without the spaces (U+0020,
// U+3000) around it ("" when only those).
func (c WriteConfig) AgentFooter() string { return strings.Trim(c.AgentCommentFooter, footerSpaces) }

// AuditConfig is [audit] (Issue #190): the file the writes are recorded in, one JSON line
// each. Its values are checked by internal/audit when it writes, not by internal/config:
// a wrong [audit] must not keep the entry points from starting.
type AuditConfig struct {
	// File is an absolute path, or one that starts with "~/"; "" records nothing.
	File string `toml:"file"`
	// Text is how long text (task descriptions, comments, ...) is written: AuditTextCut
	// (the default; "" is the same), AuditTextHide or AuditTextFull.
	Text string `toml:"text"`
	// OthersCanWrite: the settings file can be written by someone else, so internal/config
	// emptied File (they could name any file of the user's to append to, such as a
	// shell's settings), and internal/audit tells that nothing is recorded.
	OthersCanWrite bool `toml:"-"`
}

// The values of [audit] text.
const (
	AuditTextCut  = "cut"
	AuditTextHide = "hide"
	AuditTextFull = "full"
)

type GitHubConfig struct {
	// Token is where the token comes from: "store" (the default) or "gh".
	Token string `toml:"token"`
	// Repos are the repositories ("owner/name") whose pull requests are all looked at.
	Repos []string `toml:"repos"`
	// Involves also looks for the pull requests I am involved in (is:pr involves:@me),
	// in any repository. Default true.
	Involves bool `toml:"involves"`
	// Projects are the GitHub Projects (v2) synced ("owner/number", Issue #105): none, and
	// no Projects query is sent.
	Projects []string `toml:"projects"`
	// PRField is the name of the tasks' text custom field where their pull requests are
	// written (Issue #167), or its gid when only digits; empty: DefaultPRField.
	PRField string `toml:"pr_field"`
}

// DefaultPRField is the PR field's name when [github] pr_field is not set.
const DefaultPRField = "PR"

// MaxPRFieldLen is the most characters [github] pr_field may have.
const MaxPRFieldLen = 100

// PRFieldName is the PR field's name (or gid) the settings choose.
func (g GitHubConfig) PRFieldName() string {
	if g.PRField == "" {
		return DefaultPRField
	}
	return g.PRField
}

type AuthConfig struct {
	// ClientID of the OAuth app registered in the Asana developer console.
	ClientID string `toml:"client_id"`
	// RedirectPort is the localhost port for the OAuth callback.
	// The redirect URL http://localhost:<port>/callback must be registered on the app.
	RedirectPort int `toml:"redirect_port"`
	// Scopes to request. Empty means the app's "Full permissions" (default scope).
	Scopes []string `toml:"scopes"`
	// TokenStore is one of "keychain", "1password", "file".
	TokenStore  string            `toml:"token_store"`
	OnePassword OnePasswordConfig `toml:"onepassword"`
}

type OnePasswordConfig struct {
	Vault string `toml:"vault"`
	Item  string `toml:"item"`
	// LegacyItem is the item read when Item has nothing yet: the default item name before
	// the rename (asana-tui). Empty when config.toml sets item (a name chosen is kept).
	LegacyItem string `toml:"-"`
	Account    string `toml:"account"` // optional, for multiple 1Password accounts
}

type SyncConfig struct {
	// CompletedDays is how many days of completed tasks to keep in the local store.
	CompletedDays int `toml:"completed_days"`
	// AllProjects syncs every project in the workspace instead of only projects you are a member of.
	AllProjects bool `toml:"all_projects"`
	// LazyProjects fetches a project's tasks only once it is opened (and from then on), plus
	// those of the favorites and My Tasks (#54); the other projects are only listed. false
	// fetches every project I am a member of from the start, as before. AllProjects fetches
	// every project from the start either way.
	LazyProjects bool `toml:"lazy_projects"`
}

// Default is the settings when config.toml sets nothing.
func Default() Config {
	return Config{
		Auth: AuthConfig{
			RedirectPort: 8976,
			TokenStore:   TokenStoreKeychain,
			OnePassword:  OnePasswordConfig{Vault: "Private", Item: xdg.AppName, LegacyItem: xdg.LegacyAppName},
		},
		Sync:   SyncConfig{CompletedDays: 14, LazyProjects: true},
		UI:     UIConfig{ImageProtocol: "auto", InlineImages: "auto", Language: "auto"},
		GitHub: GitHubConfig{Token: GitHubTokenStore, Involves: true},
		Audit:  AuditConfig{Text: AuditTextCut},
	}
}

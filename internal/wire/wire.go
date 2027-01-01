// Package wire builds the adapters (the store, the Asana client, the token store) and hands
// them to the application and the sync engine. It is the only package besides cmd/asagao
// that may import everything (architecture.md, 依存の決まり 6); the entry points get what
// it builds through cli.Wiring, which cmd/asagao fills with these functions.
package wire

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/approvalkey"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/auth/tokenstore"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
	"github.com/amasok/asagao/internal/webui"
	"github.com/amasok/asagao/internal/xdg"
)

// APIClient is the Asana client for the login in the token store of cfg (ASANA_TOKEN
// first). baseURL overrides Asana's URL ("" for the real one; tests). With no login it
// returns auth.ErrNotLoggedIn, and a nil client. The credentials are read within load;
// the client (refreshing and saving the tokens) lives with base (auth.TokenSourceFor).
func APIClient(base, load context.Context, cfg config.Config, baseURL string) (app.AsanaClient, error) {
	ts, err := tokenstore.New(cfg.Auth, tokenstore.ProviderAsana)
	if err != nil {
		return nil, err
	}
	src, err := auth.TokenSourceFor(base, load, cfg.Auth, ts)
	if err != nil {
		return nil, err
	}
	return loginClient(base, src, baseURL), nil
}

// loginClient is the Asana client for a login's token source. It sends through the
// *auth.Source itself (src.Client), which marks a request without a token
// (*auth.TokenError): that is how sync knows the request was not sent.
func loginClient(ctx context.Context, src *auth.Source, baseURL string) *asana.Client {
	c := newClient(src.Client(ctx), baseURL)
	c.AuthHint = src.UnauthorizedHint()
	return c
}

func newClient(hc *http.Client, baseURL string) *asana.Client {
	c := asana.NewClient(hc)
	if baseURL != "" {
		c.BaseURL = baseURL
	}
	return c
}

// Syncer is the Syncer for api and st, with the [sync] settings of cfg and the rich text
// conversion. A nil api leaves Syncer.API unset (offline).
func Syncer[S sync.LocalStore](api sync.AsanaAPI, st S, cfg config.Config) *sync.Syncer {
	return &sync.Syncer{API: api, Store: st, Cfg: sync.Config(cfg.Sync), RichText: richtext.Converter{},
		ApprovalKey: ApprovalKey()}
}

// ApprovalKey is the key that signs the user's approvals of the agents' writes, and the
// list of the revoked ones, in the settings folder (Issue #246, design.md 6.4).
func ApprovalKey() *approvalkey.Key { return approvalkey.New(xdg.ApprovalKeyFile()) }

// WebCredentials are the passkeys asagao web approves with (web-credentials.json next to
// the approval key, signed with it; Issue #247, design.md 3.2).
func WebCredentials() *approvalkey.WebCredentials {
	return approvalkey.NewWebCredentials(xdg.ConfigDir(), ApprovalKey())
}

// PrepareApprovalKey makes the approval key when there is none (the TUI, before a
// passkey's registration, whose file the key signs; Issue #247, design.md 3.1).
func PrepareApprovalKey() error { return ApprovalKey().Prepare() }

// WebRegistrar starts the TUI's registrations of a passkey, with pages in l (Issue #247,
// design.md 3.1). Why a request was refused is not written anywhere: the TUI holds the
// terminal, and the registration is called off.
func WebRegistrar(l i18n.Lang) app.WebRegistrar { return webui.Registrar{Lang: l} }

// CheckApprovalKey checks the approval key as the send does, without making it: asagao
// web does not start without one (Issue #247, design.md 1 章の 3).
func CheckApprovalKey() error { return ApprovalKey().Check() }

// WebOpen is what asagao web is started with: the use cases over the store, the Remote
// that reads Asana and pushes after an approval, the record of the writes, where the log
// goes, and how the store's version is looked at.
type WebOpen struct {
	Lang          i18n.Lang
	App           *app.UseCases
	Remote        *app.Remote
	Audit         *audit.Log
	Log           io.Writer
	SchemaChanged func(ctx context.Context) (bool, error)
	// SocketDir is the folder of web.sock (webctl.Dir; "" none).
	SocketDir string
}

// OpenWeb starts asagao web (Issue #247, design.md 1 章): webui's options from in. The
// approvals are made here and handed to webui only; the passkeys' file is the one next to
// the approval key.
func OpenWeb(ctx context.Context, in WebOpen) (*webui.Server, error) {
	var readers app.ApprovalReaders // (a nil *Remote must not be a non-nil interface)
	if in.Remote != nil {
		readers = in.Remote
	}
	opt := webui.Options{Lang: in.Lang, Approvals: in.App.Approvals(readers, time.Now), WebCredentials: WebCredentials(),
		Audit: in.Audit, Log: in.Log, VersionChanged: in.SchemaChanged, SocketDir: in.SocketDir}
	if in.Remote != nil {
		opt.Push = in.Remote
	}
	opt.Desk = in.App.Desk(time.Now)
	return webui.Start(ctx, opt)
}

// asagao web puts the desk right after its push, as the TUI does (Issue #247).
var _ webui.DeskSettler = (*app.Desk)(nil)

// The Asana service of app.Remote is a Syncer.
var _ app.AsanaPort = (*sync.Syncer)(nil)

// The push writes its result lines through the store (Issue #190): a store that lost a
// method of these would record no result, silently (GitHub's: github.go).
var _ sync.AuditSource = (*store.Store)(nil)

// Port is the Asana service for app.Remote: a Syncer over st for api (nil: none, for the
// attachments downloaded before) with the settings of cfg, downloading attachments to
// cacheDir ("" the default). api is what APIClient made. Its direct writes write no
// record: the entry points get AuditedPort.
func Port[S sync.LocalStore](api app.AsanaClient, st S, cfg config.Config, cacheDir string) (app.AsanaPort, error) {
	var a sync.AsanaAPI
	if api != nil {
		var ok bool
		if a, ok = api.(sync.AsanaAPI); !ok {
			return nil, fmt.Errorf("not an Asana client: %T", api)
		}
	}
	s := Syncer(a, st, cfg)
	s.CacheDir = cacheDir
	return s, nil
}

// UseCaseStore is the store as every use case's port: *store.Store (or, in a test, a
// wrapper of one). Only the wiring sees it whole; each use case gets its own port.
type UseCaseStore interface {
	app.TaskStore
	app.CommentStore
	app.StatusStore
	app.BriefStore
	app.ProjectStore
	app.RelationStore
	app.SectionStore
	app.TaskOpsStore
	app.TagStore
	app.CopyStore
	app.FieldOptionStore
	app.ProjectFieldStore
	app.NotificationStore
	app.OutboxStore
	app.GoalStore
	app.TimeTrackingStore
	app.PushStore
	app.GitLinkStore
	app.CustomIDStore
	app.QuickAddStore
	app.QueryStore
	app.ProjectOpenStore
	app.ViewStateStore
	app.ResetStore
	app.DeskStore
	app.DeskQueryStore
	app.PullLinkWriter
	app.PullQueryStore
	app.GitHubProjectStore
	app.GitHubWriteStore
	app.ApprovalStore
	app.ApprovalDecisionStore
	app.AgentChatStore
	app.AgentWatchStore
	app.BatchStore
}

// UseCases are the use cases over st, writing rich text with richtext.Converter: what the
// entry points (tui, cli, mcpserver) write and read the local cache with.
func UseCases[S UseCaseStore](st S) *app.UseCases {
	return app.NewUseCases(app.Ports{
		Tasks: st, Comments: st, Status: st, Briefs: st, Projects: st, Relations: st,
		Sections: st, TaskOps: st, Tags: st, Copies: st, FieldOptions: st, ProjectFields: st,
		Notifications: st, Outbox: st, Goals: st, TimeTracking: st, Push: st, GitLink: st,
		CustomIDs: st, QuickAdd: st, Query: st, ProjectOpen: st, ViewState: st, Reset: st,
		Desk: st, DeskQuery: st, PullLinks: st, PullQuery: st, GitHubProjects: st, GitHubWrites: st,
		AgentSend: reloadAgentSend, RequireConfirm: reloadRequireConfirm, AgentFooter: reloadAgentFooter,
		ApprovalRequired: reloadApproval, Approvals: st, AgentChats: st, AgentWatch: st, Batches: st,
		ApprovalDecisions: st, ApprovalKey: ApprovalKey(), WebCredentials: WebCredentials(),
		SendWarnWords: reloadSendWarnWords, Fold: richtext.Fold,
	}, richtext.Converter{})
}

// AgentUseCases are UseCases as the agents' entry point holds them (app.AgentUseCases):
// what mcpserver.Server.SetUseCases makes of them, for the server's own tests.
func AgentUseCases[S UseCaseStore](st S) *app.AgentUseCases { return UseCases(st).ForAgents() }

// reloadSendWarnWords reads [local] send_warn_words from config.toml again, at every
// preview of a send (Issue #328).
func reloadSendWarnWords() ([]string, error) {
	c, err := config.Load()
	if err != nil {
		return nil, err
	}
	return c.Local.WarnWords(), nil
}

// reloadAgentFooter reads [write] agent_comment_footer from config.toml again, at every
// comment an agent writes to Asana (Issue #248): a running MCP server follows it without
// starting again. It is the line as written ({by} not filled in), trimmed.
func reloadAgentFooter() (string, error) {
	c, err := config.Load()
	if err != nil {
		return "", err
	}
	return c.Write.AgentFooter(), nil
}

// reloadApproval reads [write] approval from config.toml again, at every call of an
// agent's entry point (Issue #246, design.md 2 章): the agents' writes wait for approval
// when it is "required", and also when the settings cannot be read or are wrong (with the
// error) or someone else can write them. Without a settings file, it is off.
func reloadApproval() (bool, error) {
	c, err := config.Load()
	if err != nil {
		return true, err
	}
	return c.Write.Approval == settings.ApprovalRequired || c.Write.OthersCanWrite, nil
}

// reloadRequireConfirm reads [write] require_confirm from config.toml again, at every write
// (Issue #189): a running MCP server follows it without starting again.
func reloadRequireConfirm() (bool, error) {
	c, err := config.Load()
	if err != nil {
		return true, err
	}
	return c.Write.RequireConfirm, nil
}

// reloadAgentSend reads [local] agent_send from config.toml again: a running MCP server
// follows it without starting again (Issue #151 段 4).
func reloadAgentSend() (bool, error) {
	c, err := config.Load()
	if err != nil {
		return false, err
	}
	return c.Local.AgentSendOn(), nil
}

// LoginHelp is how to log in to Asana again after err ("" when err is no login problem):
// the authentication's (auth.LoginHelp), for app.RemoteConfig.LoginHelp. The entry points
// ask the Remote (Remote.Help), which knows GitHub's too.
func LoginHelp(err error) string { return auth.LoginHelp(err) }

// CLIActor is who the CLI writes local-only data as (UseCases.WithDesk): desk.ByCLIAgent
// when the environment says an agent runs it (ASAGAO_ACTOR=agent, CLAUDECODE=1, …;
// desk.CLIActor), else desk.ByCLI.
func CLIActor() string { return desk.CLIActor(os.Getenv) }

// noticeOut is where OpenStore tells what the store's opening has to tell (stderr).
var noticeOut io.Writer = os.Stderr

// OpenStore opens (creating it if need be) the local store at path. Dropped changes are
// recorded with the display's description of them, in the language of the moment
// (format.DescribeChangeNow).
func OpenStore(ctx context.Context, path string) (*store.Store, error) {
	st, err := store.Open(ctx, path)
	if err != nil {
		return nil, err
	}
	if n := st.BackupNotice(); n != "" {
		// Migrated without a copy of the store (Issue #123): said on stderr, which an MCP
		// client keeps as the server's log.
		fmt.Fprintln(noticeOut, tNotice.F(i18n.Default(), termsafe.String(n)))
	}
	st.SetDescribeChange(format.DescribeChangeNow)
	st.SetAudit(processAudit)
	// What an older asagao process sent of the local-only data is put right (Issue #99,
	// design.md 5 章 "片付けの見回り"); best effort: a busy store leaves it for the next push.
	// It finishes the push's work: not a write queued (audit.Internal).
	_, _ = st.SettleDeskSends(audit.Internal(ctx), time.Now())
	return st, nil
}

// OpenStoreReadOnly opens the local store at path to read only, for the Chrome extension's
// host (Issue #367): nothing is made, migrated, settled nor recorded (store.OpenReadOnly).
func OpenStoreReadOnly(ctx context.Context, path string) (*store.Store, error) {
	return store.OpenReadOnly(ctx, path)
}

// OpenStoreCurrent opens the local store at path to write, only as it is, for the one task
// the Chrome extension's user asks for (Issue #367): nothing is made, migrated, copied,
// settled nor recorded (store.OpenCurrent).
func OpenStoreCurrent(ctx context.Context, path string) (*store.Store, error) {
	return store.OpenCurrent(ctx, path)
}

// StopKeychain ends the programs this process started to read the keychain and that still
// wait for the user (auth.StopKeychain).
func StopKeychain() { auth.StopKeychain() }

// The store turns Asana rich text into Markdown for the local-only data (a send that
// comes back with its description changed in the cache, a copy of an Asana task) with
// richtext's conversion: the store does not import richtext itself.
func init() {
	store.SetDeskMarkdown(func(html string) string { return richtext.ToEditableMarkdown(richtext.SafeHTML(html)) })
}

// CheckPAT asks Asana who a Personal Access Token belongs to (GET /users/me), for a login.
// The user is waiting, so a busy or failing Asana is retried once, after retryDelay at most
// (not with a sync's backoff, #24), and onRetry is told.
func CheckPAT(ctx context.Context, token, baseURL string, retryDelay time.Duration, onRetry func(status int, wait time.Duration)) (*model.User, error) {
	c := newClient(auth.PATClient(ctx, token), baseURL)
	c.MaxRetries, c.MaxRetryDelay = 1, retryDelay
	c.OnRetry = onRetry
	return c.Me(ctx)
}

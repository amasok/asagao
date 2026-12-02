package app

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
)

// Linking a pull request to a task by hand, and removing a link (Issue #104, design 3 章
// 「手で結ぶ・外す」「MCP から結ぶ・外すときの決まり」).

// MaxManualPulls is how many pull requests one task can have linked by hand.
const MaxManualPulls = 20

// PullFetchInterval is how often one pull request is fetched from GitHub to link it.
const PullFetchInterval = 60 * time.Second

// The errors of linking by hand, as the user (or the agent) reads them.
var (
	ErrPullSpec          = errors.New("PR の URL か owner/name#番号で指定してください")
	ErrPullNotLinkable   = errors.New("この PR は結べません (TUI の詳細の画面からなら結べます)")
	ErrPullNotOnGitHub   = errors.New("この PR は GitHub に見つかりません (消されたか、トークンで見られません)")
	ErrGitHubUnreachable = errors.New("GitHub につながらないので結び付けられません")
	ErrGitHubNotInUse    = errors.New("GitHub を使っていないので結び付けられません (asagao auth login --provider github でログインしてください)")
	ErrGitHubLoginMoved  = errors.New("GitHub のログインが変わったので結び付けられませんでした (同期してからもう一度試してください)")
	ErrPullFetchedLately = errors.New("この PR は 1 分以内に GitHub に問い合わせたばかりです。少し待ってからもう一度試してください")
	ErrLinkTask          = errors.New("結べるのは、キャッシュにある Asana のタスクだけです (タスクの gid を指定してください)")
	ErrPullNoLink        = errors.New("この PR とタスクの結び付けはありません")
)

// ParsePullSpec reads a pull request as the user or an agent names it: its URL
// (https://github.com/<owner>/<name>/pull/<number>, what follows the number and the query
// are left out) or <owner>/<name>#<number>; with withID, also its id ("gh:<node id>", for
// MCP). The owner and the name are of GitHub's forms, the number has 1 to 10 digits.
// Anything else is ErrPullSpec.
func ParsePullSpec(s string, withID bool) (readmodel.PullSpec, error) {
	s = strings.TrimSpace(s)
	if withID {
		if id, ok := strings.CutPrefix(s, "gh:"); ok {
			if !nodeID(id) {
				return readmodel.PullSpec{}, ErrPullSpec
			}
			return readmodel.PullSpec{ID: "gh:" + id}, nil
		}
	}
	var repo, num string
	if strings.HasPrefix(s, "https://github.com/") {
		u, err := url.Parse(s)
		if err != nil || u.Host != "github.com" || u.User != nil {
			return readmodel.PullSpec{}, ErrPullSpec
		}
		parts := strings.Split(strings.TrimPrefix(u.EscapedPath(), "/"), "/")
		if len(parts) < 4 || parts[2] != "pull" {
			return readmodel.PullSpec{}, ErrPullSpec
		}
		repo, num = parts[0]+"/"+parts[1], parts[3]
	} else {
		var ok bool
		if repo, num, ok = strings.Cut(s, "#"); !ok {
			return readmodel.PullSpec{}, ErrPullSpec
		}
	}
	n, ok := pullNumber(num)
	if !ok || !settings.ValidGitHubRepo(repo) {
		return readmodel.PullSpec{}, ErrPullSpec
	}
	return readmodel.PullSpec{Repo: repo, Number: n}, nil
}

func pullNumber(s string) (int, bool) {
	if s == "" || len(s) > 10 {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n > 0
}

// nodeID says whether s is of a GraphQL node id's form (as GitHub's client checks it).
func nodeID(s string) bool {
	if s == "" || len(s) > 100 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '-' || c == '_' || c == '=') {
			return false
		}
	}
	return true
}

// PullLinkWriter is the store as linking by hand reads and writes it (*store.Store).
type PullLinkWriter interface {
	CachedTasks(ctx context.Context, gids []string) (map[string]bool, error)
	GitHubPullOf(ctx context.Context, spec readmodel.PullSpec) (string, error)
	PullLinked(ctx context.Context, pullID, taskGID string) (bool, error)
	SetPullLink(ctx context.Context, w readmodel.ManualLink, now time.Time) error
	GitHubPullBrief(ctx context.Context, id string) (readmodel.PullBrief, error)
}

// PullFetcher fetches a pull request from GitHub (*Remote).
type PullFetcher interface {
	FetchPull(ctx context.Context, spec readmodel.PullSpec) (readmodel.FetchedPull, error)
}

// ManualLinks links pull requests to tasks by hand, and removes links, as By (desk's
// writers). Only the TUI (desk.ByTUI) is a person deciding: the others (MCP, the CLI,
// which agents run too, written as desk.ByCLIAgent) link only the pull requests in
// GitHub's cache, of a watched repository or by the user, and leave what the TUI decided.
type ManualLinks struct {
	Store PullLinkWriter
	Fetch PullFetcher // nil: GitHub cannot be reached
	By    string
	Clock Clock
}

// PullLinkResult is a link made or removed by hand (design 7 章 MCP link_pull_request; the
// CLI's --json is the same).
type PullLinkResult struct {
	Task  string              `json:"task"`
	Pull  readmodel.PullBrief `json:"pull_request"`
	Link  string              `json:"link"`  // manual
	State string              `json:"state"` // active | removed
	Actor string              `json:"actor"`
}

// insiders are the author associations of the pull requests not "external" (design 3 章
// 「外の人の PR」).
var insiders = map[string]bool{"OWNER": true, "MEMBER": true, "COLLABORATOR": true}

// result is the output of a link by hand of pull request id.
func (m *ManualLinks) result(ctx context.Context, task, id, state, actor string) (PullLinkResult, error) {
	b, err := m.Store.GitHubPullBrief(ctx, id)
	if err != nil {
		return PullLinkResult{}, err
	}
	if b.Repo != "" && b.Number > 0 {
		b.URL = "https://github.com/" + b.Repo + "/pull/" + strconv.Itoa(b.Number) // built, never GitHub's url
		mine := b.Author != "" && strings.EqualFold(b.Author, b.Viewer)
		b.External = !mine && !insiders[b.AuthorAssociation]
	}
	return PullLinkResult{Task: task, Pull: b, Link: "manual", State: state, Actor: actor}, nil
}

// PullLinks is linking pull requests by hand over the store, fetching from GitHub through
// fetch (nil: never), written as the entry point's writer (WithDesk).
func (u *UseCases) PullLinks(fetch PullFetcher, clock Clock) *ManualLinks {
	return &ManualLinks{Store: u.ports.PullLinks, Fetch: fetch, By: u.deskBy, Clock: clock}
}

func (m *ManualLinks) actor() (string, bool) {
	switch m.By {
	case desk.ByTUI:
		return desk.ByTUI, false
	case "", desk.ByCLI:
		return desk.ByCLIAgent, true // the CLI is run by agents too
	}
	return m.By, true
}

func (m *ManualLinks) now() time.Time {
	if m.Clock == nil {
		return time.Now()
	}
	return m.Clock()
}

func (m *ManualLinks) task(ctx context.Context, task string) error {
	if route(task) != gid.PlaceAsana || !gid.IsServer(task) {
		return ErrLinkTask
	}
	got, err := m.Store.CachedTasks(ctx, []string{task})
	if err != nil {
		return err
	}
	if !got[task] {
		return ErrLinkTask
	}
	return nil
}

// Link links pull request spec to Asana task task by hand. A pull request not in GitHub's
// cache is fetched first (its id is needed), and written with the link; when GitHub cannot
// be reached, nothing is written.
func (m *ManualLinks) Link(ctx context.Context, task string, spec readmodel.PullSpec) (PullLinkResult, error) {
	actor, agent := m.actor()
	if err := m.task(ctx, task); err != nil {
		return PullLinkResult{}, err
	}
	w := readmodel.ManualLink{Task: task, Actor: actor, Agent: agent, Max: MaxManualPulls}
	id, err := m.Store.GitHubPullOf(ctx, spec)
	switch {
	case err == nil:
		w.Pull = id
	case errors.Is(err, readmodel.ErrNotFound):
		fp, err := m.fetch(ctx, spec, agent)
		if err != nil {
			return PullLinkResult{}, err
		}
		if agent && !fp.Watched && !fp.Mine {
			return PullLinkResult{}, ErrPullNotLinkable // and nothing of it is kept
		}
		w.Pull, w.Fetched = "gh:"+strings.TrimPrefix(fp.Pull.ID, "gh:"), &fp
	default:
		return PullLinkResult{}, err
	}
	if err := m.Store.SetPullLink(ctx, w, m.now()); err != nil {
		if errors.Is(err, readmodel.ErrGitHubGeneration) {
			return PullLinkResult{}, ErrGitHubLoginMoved
		}
		return PullLinkResult{}, err
	}
	return m.result(ctx, task, w.Pull, "active", actor)
}

func (m *ManualLinks) fetch(ctx context.Context, spec readmodel.PullSpec, agent bool) (readmodel.FetchedPull, error) {
	if m.Fetch == nil {
		return readmodel.FetchedPull{}, ErrGitHubUnreachable
	}
	fp, err := m.Fetch.FetchPull(ctx, spec)
	var rl *ghmodel.RateLimitedError
	switch {
	case err == nil:
		return fp, nil
	case errors.Is(err, ghmodel.ErrPullNotFound):
		if agent {
			return fp, ErrPullNotLinkable // the same words: whether a private one exists is not told
		}
		return fp, ErrPullNotOnGitHub
	case errors.Is(err, ErrProviderNotSetUp):
		return fp, ErrGitHubNotInUse
	case errors.Is(err, ErrPullFetchedLately):
		return fp, err
	case errors.Is(err, readmodel.ErrGitHubGeneration):
		return fp, ErrGitHubLoginMoved
	case errors.Is(err, readmodel.ErrTokenRefused):
		return fp, errors.New(ErrGitHubUnreachable.Error() + " (GitHub がトークンを受け付けません。" + GitHubLoginHelp + ")")
	case errors.As(err, &rl):
		return fp, errors.New(ErrGitHubUnreachable.Error() + " (GitHub の上限のため " + rl.Until.Local().Format("15:04") + " まで休みます)")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return fp, err
	}
	return fp, ErrGitHubUnreachable
}

// Unlink removes the link of pull request spec and Asana task task by hand: its manual
// link becomes removed, which also hides the same pair read from the pull request's text.
// The pull request is one in GitHub's cache, or (by its id) one the task has a link with:
// nothing is asked of GitHub.
func (m *ManualLinks) Unlink(ctx context.Context, task string, spec readmodel.PullSpec) (PullLinkResult, error) {
	actor, agent := m.actor()
	if err := m.task(ctx, task); err != nil {
		return PullLinkResult{}, err
	}
	id, err := m.Store.GitHubPullOf(ctx, spec)
	switch {
	case errors.Is(err, readmodel.ErrNotFound) && spec.ID != "":
		linked, lerr := m.Store.PullLinked(ctx, spec.ID, task)
		if lerr != nil {
			return PullLinkResult{}, lerr
		}
		if !linked {
			return PullLinkResult{}, ErrPullNoLink
		}
		id = spec.ID
	case errors.Is(err, readmodel.ErrNotFound):
		return PullLinkResult{}, ErrPullNoLink
	case err != nil:
		return PullLinkResult{}, err
	}
	w := readmodel.ManualLink{Pull: id, Task: task, Actor: actor, Agent: agent, Remove: true}
	if err := m.Store.SetPullLink(ctx, w, m.now()); err != nil {
		return PullLinkResult{}, err
	}
	return m.result(ctx, task, id, "removed", actor)
}

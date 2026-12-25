package chromehost

import (
	"context"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/readmodel"
)

// Reader is all the host reads the local store with. It has nothing that writes, and
// nothing that reaches Asana or GitHub (archtest keeps app.UseCases, app.Remote and the
// writing use cases out of this package); the cli makes it over a store opened to read
// only.
type Reader interface {
	// SchemaChanged reports whether another asagao migrated the store meanwhile.
	SchemaChanged(ctx context.Context) (bool, error)
	// Stats is what is in the store, with the last sync.
	Stats(ctx context.Context) (readmodel.Stats, error)
	// Revs is the desk's revision and Asana's cache's (app.Query.Revs).
	Revs(ctx context.Context) (readmodel.Revs, error)
	// AwaitingReplies are the tasks awaiting the user's reply, as the TUI counts them
	// (app.Query.AwaitingReplies).
	AwaitingReplies(ctx context.Context) ([]readmodel.AwaitingReply, error)
	// ApprovalList are the approvals not done nor discarded (app.Approvals.ListView).
	ApprovalList(ctx context.Context) (readmodel.ApprovalList, error)
	// AgentRequests are the requests kept, the State of each what it is now
	// (app.AgentRequests.List). Their watchers' ids are never to be sent.
	AgentRequests(ctx context.Context) ([]agentwatch.Request, error)
	// AgentChat is a conversation with its turns (app.AgentChats.Get); readmodel.ErrNotFound
	// when it was deleted.
	AgentChat(ctx context.Context, id string) (readmodel.AgentChat, error)

	// Task is a task by its gid, local or in Asana's cache (app.Query.ReadTask);
	// readmodel.ErrNotFound when there is none.
	Task(ctx context.Context, gid string) (app.TaskRead, error)
	// DeleteQueued reports whether a delete of the Asana task, or of one it is under, waits
	// to be sent (app.Query.TaskDeleteQueued).
	DeleteQueued(ctx context.Context, gid string) (bool, error)
	// Tasks are the tasks of a list (app.Query.ListTasksWhere).
	Tasks(ctx context.Context, in app.TaskList) ([]readmodel.TaskSummary, error)
	// Anchored is what is on an Asana task here, with the newest comments of its
	// conversation (app.Query.Anchored), whether or not the task is in the cache.
	Anchored(ctx context.Context, gid string, newest int) (readmodel.DeskAnchored, error)
	// CommentsMine is how many comments of an Asana task's local conversation the Chrome
	// extension's user wrote from Chrome, and the last one's gid (app.Query.CommentsMine).
	CommentsMine(ctx context.Context, gid string) (readmodel.CommentsMine, error)
	// AnchorSummaries are all the Asana tasks something is on here, the last changed first
	// (app.Query.AnchorSummaries).
	AnchorSummaries(ctx context.Context) ([]readmodel.DeskAnchorSummary, error)
	// Pulls are the pull requests linked to a task (app.Query.PullsOfTask).
	Pulls(ctx context.Context, gid string) (app.TaskPullsView, error)
	// Project is an Asana project of the cache, readmodel.ErrNotFound when it is not there;
	// ProjectSections its sections in their order.
	Project(ctx context.Context, gid string) (*readmodel.ProjectOverview, error)
	ProjectSections(ctx context.Context, gid string) ([]readmodel.SectionView, error)
	// DeskProjects are the local projects, DeskActivity the newest things done on the desk.
	DeskProjects(ctx context.Context) ([]readmodel.ProjectView, error)
	DeskActivity(ctx context.Context, newest int) ([]readmodel.DeskActivity, error)
}

// Store is a local store opened to read only.
type Store struct {
	Reader Reader
	// ApproveIn is where the user approves, ApproveInWeb or ApproveInTUI, as the settings
	// are now: they may change while the host runs.
	ApproveIn func() (string, error)
	Close     func() error
}

// Where the user approves (Store.ApproveIn).
const (
	ApproveInWeb = "web" // asagao web ([web_approval] is on)
	ApproveInTUI = "tui"
)

package chromehost

import (
	"context"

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

package app

import (
	"context"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
)

// AgentUseCases is the use cases as the agents' entry point (the MCP server) holds them
// (Issue #385): it reads, and gives the use cases that write only for one call of an agent
// (For), whose writer is an agent's and which ask for the confirm token. The server has no
// other way to write: a tool that forgets who calls does not compile. It is made of a
// UseCases (ForAgents), which it does not give back.
type AgentUseCases struct{ u *UseCases }

// AgentCall is the call of an agent the use cases are for (AgentUseCases.For).
type AgentCall struct {
	// By is who writes the local-only data (desk.ByMCPClient(name)); one that is not an
	// agent's (desk.IsAI) is written as desk.ByMCP.
	By string
	// BackupDir keeps what the call deletes or overwrites of the local-only data.
	BackupDir string
	// RequireConfirm requires a confirm token whatever [write] require_confirm says.
	RequireConfirm bool
}

// ForAgents is u for the agents' entry point.
func (u *UseCases) ForAgents() *AgentUseCases { return &AgentUseCases{u: u} }

// For is the use cases for one call of an agent: they write the local-only data as c.By,
// and refuse a change of custom fields and a comment without a confirm token while one is
// required (c.RequireConfirm, or the settings, read at each write), whatever the UseCases
// ForAgents was called on asks for (the TUI's would never ask).
func (a *AgentUseCases) For(c AgentCall) *UseCases {
	by := c.By
	if !desk.IsAI(by) {
		by = desk.ByMCP
	}
	mode := confirmBySettings
	if c.RequireConfirm {
		mode = confirmAlways
	}
	return a.u.WithDesk(by, c.BackupDir).withConfirm(mode)
}

// Query reads the local cache.
func (a *AgentUseCases) Query() Query { return a.u.Query() }

// ConfirmRequired reads whether [write] require_confirm asks for a confirm token now (an
// error: the settings cannot be read, taken as required).
func (a *AgentUseCases) ConfirmRequired() (bool, error) {
	if a.u.ports.RequireConfirm == nil {
		return false, nil
	}
	return a.u.ports.RequireConfirm()
}

// ApprovalRequired: see UseCases.ApprovalRequired.
func (a *AgentUseCases) ApprovalRequired() (bool, error) { return a.u.ApprovalRequired() }

// ApprovalOf: see UseCases.ApprovalOf.
func (a *AgentUseCases) ApprovalOf(ctx context.Context) (ApprovalCall, bool) {
	return a.u.ApprovalOf(ctx)
}

// EndApproval: see UseCases.EndApproval.
func (a *AgentUseCases) EndApproval(ctx context.Context, now time.Time) error {
	return a.u.EndApproval(ctx, now)
}

// Watchers is where the server says that it waits for the user (Issue #361), also while no
// call goes on.
func (a *AgentUseCases) Watchers() AgentWatchStore { return a.u.ports.AgentWatch }

// GitHubViaGH: see UseCases.GitHubViaGH.
func (a *AgentUseCases) GitHubViaGH() bool { return a.u.GitHubViaGH() }

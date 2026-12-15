package mcpserver

import (
	"context"

	"github.com/amasok/asagao/internal/app"
)

// A confirm token is required (Issue #189): with `asagao mcp --require-confirm`
// (Server.RequireConfirm), or while [write] require_confirm is on (read again at every
// write; a settings file that cannot be read counts as on), a change of an Asana task's
// custom fields and a comment on Asana are refused without the token of a dry run.

// required says whether a confirm token is required now.
func (s *Server) required() (bool, error) {
	if s.RequireConfirm {
		return true, nil
	}
	if s.App == nil {
		return false, nil
	}
	if read := s.App.RequireConfirm(); read != nil {
		return read()
	}
	return false, nil
}

// requiredAtStart is whether the descriptions and the instructions say that a token is
// required: decided when the server starts (a settings file that cannot be read counts
// as on, as it does at a write).
func (s *Server) requiredAtStart() bool {
	on, err := s.required()
	return on || err != nil
}

// relations is the use cases on a task's relations, refusing custom fields without a token
// while one is required.
func (s *Server) relations(ab *app.UseCases, clock app.Clock) *app.Relations {
	return ab.Relations(clock).Guarded(s.required)
}

// comments is the comment use cases for the call of ctx, refusing a comment on Asana
// without a token while one is required.
func (s *Server) comments(ctx context.Context) *app.Comments {
	return s.usecases(ctx).Comments(s.Now).Guarded(s.required)
}

// Words of the descriptions and the instructions while a token is required (decided when
// the server starts, as ReadOnly is). agentFooterDesc is said by add_comment and
// update_comment whatever the settings (Issue #248).
const (
	agentFooterDesc      = "If the user's settings set a footer for agent comments ([write] agent_comment_footer), asagao adds it as the last line; do not write it yourself (it is not added twice)."
	requiredInstructions = `
- This server requires a confirm token for the custom fields of Asana tasks (update_task's custom_fields and append_custom_fields)
  and for comments on Asana (add_comment, update_comment, delete_comment): always call with dry_run: true first, show the user
  what it returns, then call again with the same arguments and its confirm. Pass custom fields to update_task in a call of their
  own. The token is a hash of the changes, not a proof that the user saw or approved them. Local-only tasks and comments and
  GitHub items need none.`
	requiredToolDesc   = " This server requires a confirm token for comments on Asana: call with dry_run: true first, show the user the result, then call again with its confirm (a call without one is refused; local-only comments need none)."
	requiredFieldsDesc = " This server requires a confirm token for custom_fields and append_custom_fields of an Asana task: pass them alone with dry_run: true first, show the user the result, then call again with its confirm (a call without one is refused, and so are the other arguments given with them)."
)

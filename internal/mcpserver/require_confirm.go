package mcpserver

// A confirm token is required (Issue #189): with `asagao mcp --require-confirm`
// (Server.RequireConfirm), or while [write] require_confirm is on (read again at every
// write; a settings file that cannot be read counts as on), a change of an Asana task's
// custom fields and a comment on Asana are refused without the token of a dry run. The use
// cases of a call refuse them (usecases, app.AgentUseCases.For).

// required says whether a confirm token is required now.
func (s *Server) required() (bool, error) {
	if s.RequireConfirm {
		return true, nil
	}
	if s.app == nil {
		return false, nil
	}
	return s.app.ConfirmRequired()
}

// requiredAtStart is whether the descriptions and the instructions say that a token is
// required: decided when the server starts (a settings file that cannot be read counts
// as on, as it does at a write).
func (s *Server) requiredAtStart() bool {
	on, err := s.required()
	return on || err != nil
}

// Words of the descriptions while a token is required (decided when the server starts, as
// ReadOnly is; the instructions': requiredParts). agentFooterDesc is said by add_comment
// and update_comment whatever the settings (Issue #248).
const (
	agentFooterDesc    = "asagao adds the user's footer for agent comments ([write] agent_comment_footer), if set, as the last line: do not write it yourself."
	requiredToolDesc   = " This server requires a confirm token for comments on Asana: call with dry_run: true first, show the user the result, then call again with its confirm (a call without one is refused; local-only comments need none)."
	requiredFieldsDesc = " This server requires a confirm token for custom_fields and append_custom_fields of an Asana task: pass them alone with dry_run: true first, show the user the result, then call again with its confirm (a call without one is refused, and so are the other arguments given with them)."
)

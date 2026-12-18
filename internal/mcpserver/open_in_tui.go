package mcpserver

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/tuictl"
	"github.com/amasok/asagao/internal/webctl"
)

// open_in_tui (Issue #297, openspec/changes/archive/2026-12-19-tui-open design.md 4 章): tells the user's
// running TUI a place to open, through its socket (internal/tuictl), as asagao open does.
// It is handed as mcp:<the client's name>, so the TUI always holds it: its bottom line
// shows ↪, and only the user's ctrl+o moves the screen. It writes no data, so
// --read-only, --pull-only and --allow-write do not touch it. Not reaching a TUI is an
// answer (delivered false, with the reason), not an error; only the arguments' form is.

var (
	tOpenNothing      = i18n.New("開く先を 1 つ渡してください (task・project・approval)", "Give one place to open (task, project or approval)")
	tOpenApprovalAnd  = i18n.New("approval は task・project・view と一緒に使えません", "approval cannot be given with task, project or view")
	tOpenBadApproval  = i18n.New("approval には承認の ID (apv_…) を渡してください", "approval takes an approval's ID (apv_…)")
	tOpenLaneAndTo    = i18n.New("lane と to_pid は一緒に使えません", "lane cannot be given with to_pid")
	tOpenBadLane      = i18n.New("lane は asagao --lane で付けたレーン (英数字と . _ -、最初は英数字、64 文字まで) です", "lane is the lane given with asagao --lane (letters, digits, . _ -, starting with a letter or a digit, at most 64)")
	tOpenBadPID       = i18n.New("to_pid には pid (正の数) を渡してください", "to_pid takes a pid (a positive number)")
	tOpenApprovalsAnd = i18n.New("approvals・approvals_lane は task・project・view・approval と一緒に使えません",
		"approvals and approvals_lane cannot be given with task, project, view or approval")
	tOpenBadApprovalsLane = i18n.New("approvals_lane は承認待ちのレーン (英数字と . _ -、最初は英数字、64 文字まで) です",
		"approvals_lane is an approvals' lane (letters, digits, . _ -, starting with a letter or a digit, at most 64)")
)

// OpenInTUIInput is open_in_tui's arguments.
type OpenInTUIInput struct {
	Task     string `json:"task,omitempty" jsonschema:"the task's gid (same as gid in get_task): the task to open; also an Asana task URL, a local-only desk:… or a GitHub Project item gh:PVTI_…"`
	Project  string `json:"project,omitempty" jsonschema:"the project to open: a gid, a name (or a part of it), an Asana project URL, desk:…, gh:PVT_… or owner/number"`
	View     string `json:"view,omitempty" jsonschema:"the named view to apply (with project or task)"`
	Approval string `json:"approval,omitempty" jsonschema:"an approval awaiting approval to open (apv_…), alone; the user reads it before approving"`
	// the list of the approvals (Issue #303): not task, project, view nor approval
	Approvals     bool   `json:"approvals,omitempty" jsonschema:"open the list of the approvals awaiting approval, alone"`
	ApprovalsLane string `json:"approvals_lane,omitempty" jsonschema:"with approvals: filter the list by this approvals' lane (default: the server's --lane)"`
	Lane          string `json:"lane,omitempty" jsonschema:"only the TUI started with asagao --lane <lane> (when the user says which); no other TUI is ever handed it"`
	ToPID         int    `json:"to_pid,omitempty" jsonschema:"only the TUI of this pid, or whose parent (its pane's shell) has it (when the user says which); not with lane"`
}

func (s *Server) addOpenTool(srv *mcp.Server) {
	addTool(s, srv, &mcp.Tool{Name: "open_in_tui",
		// it moves nothing by itself, but each call shows the user a new place to open
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		Description: "Tell the user's running asagao TUI a place to open: a task, a project (and its view) or an approval awaiting approval. " +
			"The TUI only shows it (↪ on its bottom line); its screen moves only when the user presses ctrl+o. " +
			"task or project (view with either), approval alone, or approvals alone (the list of the approvals; approvals_lane filters it by the approvals' lane, the server's --lane by default). lane or to_pid pick a TUI only when the user says which; " +
			"without them the TUI started in or above this server's folder, else the one used last, is told (a TUI started with a lane is told only through lane or to_pid). " +
			"Answers {v, delivered, state (opened, held or queued), pid, lane, chosen_by, candidates, tui}; " +
			"when it was not delivered, delivered false and reason: not_running (no TUI, or none of that lane: start one), " +
			"refused (detail: off, too_many, bad_target or ambiguous_lane) or not_answering. Writes no data."},
		s.openInTUI)
}

// openRequest checks in's form (as asagao open does: app.CheckStartAt, approval.ValidID)
// and makes the request handed as from. The list of the approvals without approvals_lane
// is filtered by lane, the server's (asagao mcp --lane; "" leaves the TUI's filter).
func openRequest(in OpenInTUIInput, from, lane string) (tuictl.Request, error) {
	if in.Lane != "" && in.ToPID != 0 {
		return tuictl.Request{}, i18n.Errorf(tOpenLaneAndTo)
	}
	if in.Lane != "" && !tuictl.ValidLane(in.Lane) {
		return tuictl.Request{}, i18n.Errorf(tOpenBadLane)
	}
	if in.ToPID < 0 {
		return tuictl.Request{}, i18n.Errorf(tOpenBadPID)
	}
	if in.Approvals || in.ApprovalsLane != "" { // the list of the approvals (Issue #303)
		if in.Task != "" || in.Project != "" || in.View != "" || in.Approval != "" {
			return tuictl.Request{}, i18n.Errorf(tOpenApprovalsAnd)
		}
		if in.ApprovalsLane != "" && !approval.ValidLane(in.ApprovalsLane) {
			return tuictl.Request{}, i18n.Errorf(tOpenBadApprovalsLane)
		}
		if in.ApprovalsLane == "" && approval.ValidLane(lane) {
			in.ApprovalsLane = lane
		}
		return tuictl.Request{From: from, Approvals: true, ApprovalsLane: in.ApprovalsLane}, nil
	}
	if in.Approval != "" {
		if in.Task != "" || in.Project != "" || in.View != "" {
			return tuictl.Request{}, i18n.Errorf(tOpenApprovalAnd)
		}
		if !approval.ValidID(in.Approval) || strings.Contains(in.Approval, "#") {
			return tuictl.Request{}, i18n.Errorf(tOpenBadApproval)
		}
		return tuictl.Request{From: from, Approval: in.Approval}, nil
	}
	if err := app.CheckStartAt(in.Project, in.View, in.Task); err != nil {
		return tuictl.Request{}, err
	}
	task, project, view := strings.TrimSpace(in.Task), strings.TrimSpace(in.Project), strings.TrimSpace(in.View)
	if task == "" && project == "" {
		return tuictl.Request{}, i18n.Errorf(tOpenNothing)
	}
	return tuictl.Request{From: from, Task: task, Project: project, View: view}, nil
}

// maxTUIFrom is the most bytes of the client's name the TUI takes in from (tui's
// maxFromName): the name the desk records may be longer in bytes.
const maxTUIFrom = 128

// tuiFrom is who the TUI is told asks: mcp:<the client's name>, its name cut to what the
// TUI takes (at a character's boundary), so that a long name is not refused as a bad
// request; mcp for none. Never cli: the TUI holds what an agent sends.
func tuiFrom(actor string) string {
	name, ok := strings.CutPrefix(actor, desk.ByMCP+":")
	if !ok || name == "" {
		return desk.ByMCP
	}
	if len(name) > maxTUIFrom {
		cut := maxTUIFrom
		for cut > 0 && !utf8.RuneStart(name[cut]) {
			cut--
		}
		name = name[:cut]
	}
	return desk.ByMCPClient(name)
}

func (s *Server) openInTUI(ctx context.Context, _ *mcp.CallToolRequest, in OpenInTUIInput) (*mcp.CallToolResult, tuictl.Result, error) {
	req, err := openRequest(in, tuiFrom(s.actor(ctx)), s.Lane)
	if err != nil {
		return nil, tuictl.Result{}, err
	}
	if !webctl.PeerCheckable() { // (Windows: no socket to reach)
		return nil, tuictl.Result{V: 1, Reason: tuictl.ReasonNotRunning, Detail: "unsupported", Lane: in.Lane}, nil
	}
	s.openTUIMu.Lock() // (one at a time: the TUIs' sockets take a few connections at once)
	defer s.openTUIMu.Unlock()
	dir := s.TUIDir
	if dir == "" {
		if dir, err = tuictl.Dir(); err != nil {
			return nil, tuictl.Result{}, err
		}
	}
	if in.Lane != "" {
		out, err := tuictl.SendNamed(dir, in.Lane, s.TUIStore, req)
		if err != nil {
			return nil, tuictl.Result{}, err
		}
		n := 0
		if out.TUI != nil {
			n = 1
		}
		return nil, tuictl.MCPResult(out, in.Lane, tuictl.ChosenByLane, n), nil
	}
	list, err := tuictl.List(dir, s.TUIStore)
	if err != nil {
		return nil, tuictl.Result{}, err
	}
	folder := s.TUIFolder
	if folder == "" {
		folder = "/"
	}
	r, by, kind := tuictl.Choose(list, folder, in.ToPID)
	out := tuictl.Outcome{Kind: kind}
	if r.Path != "" {
		out.TUI = &r
	}
	if kind == "" {
		out.Kind = tuictl.Send(r, req)
	}
	return nil, tuictl.MCPResult(out, "", by, len(list)), nil
}

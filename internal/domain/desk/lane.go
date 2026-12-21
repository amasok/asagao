package desk

import "context"

// The lane of the writes made under a context (Issue #315,
// openspec/changes/archive/2026-12-22-activity-lane design.md 4.1): the TUI, the MCP server and the CLI put
// theirs in (asagao --lane, asagao mcp --lane or a tool's lane, ASAGAO_LANE), and the
// store writes it on the activity rows of those writes. Like an approval's lane, it is an
// unchecked label: any agent may give any lane. The store keeps only a lane that is
// approval.ValidLane.

type laneKey struct{}

// WithLane returns ctx carrying the lane of the writes made under it ("" for none).
func WithLane(ctx context.Context, lane string) context.Context {
	return context.WithValue(ctx, laneKey{}, lane)
}

// LaneFrom is the lane ctx carries ("" when none).
func LaneFrom(ctx context.Context) string {
	lane, _ := ctx.Value(laneKey{}).(string)
	return lane
}

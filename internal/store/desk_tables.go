package store

// deskTables are the local-only data's tables in tables: here, as they are named only in
// the desk's files.
var deskTables = []tableEntry{
	{name: "desk_projects", owner: ownerDesk, reset: resetKeeps, why: deskStays},
	{name: "desk_sections", owner: ownerDesk, reset: resetKeeps, why: deskStays},
	{name: "desk_tasks", owner: ownerDesk, reset: resetKeeps, why: deskStays},
	{name: "desk_comments", owner: ownerDesk, reset: resetKeeps, why: deskStays},
	{name: "desk_activity", owner: ownerDesk, reset: resetKeeps, why: deskStays},
	{name: "desk_anchors", owner: ownerDesk, reset: resetKeeps, why: deskStays},
	{name: "desk_field_values", owner: ownerDesk, reset: resetKeeps, why: deskStays},
	{name: "desk_task_deps", owner: ownerDesk, reset: resetKeeps, why: deskStays},
	{name: "desk_links", owner: ownerDesk, reset: resetKeeps, why: deskStays},
	{name: "desk_meta", owner: ownerDesk, reset: resetKeeps, why: "the revisions other processes compare go on"},
}

const deskStays = "the only copy of the local-only data (Issue #99): deskSettleTx settles what was being sent"

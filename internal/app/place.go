package app

import (
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/gid"
)

// Where a write goes (Issue #108): the use cases ask route which place a gid belongs to and
// hand the write to that place's backend; the entry points do not look at a gid's prefix.
// They read what the use cases return instead: the place's capabilities (Capabilities,
// CapabilitiesOf) and, after a write, a WriteResult that says whether it is to be sent.

// route is the place whose backend takes the writes to g: the desk for a desk: gid, Asana
// for everything else. A gid that is not Asana's either (PlaceUnknown) goes to the Asana
// backend too, whose outbox refuses it by its allow list (#107): so that it is refused with
// that one error, wherever it was given.
func route(g string) gid.Place {
	if gid.IsDesk(g) {
		return gid.PlaceDesk
	}
	return gid.PlaceAsana
}

// isDesk reports whether g's writes go to the desk.
func isDesk(g string) bool { return route(g) == gid.PlaceDesk }

// Capabilities is what place p can do: its fields and its operations.
func Capabilities(p gid.Place) capability.Table { return capability.Of(p) }

// CapabilitiesOf is what the place that takes the writes to g (a task's, project's,
// section's or comment's gid) can do.
func CapabilitiesOf(g string) capability.Table { return capability.Of(route(g)) }

// LocalOnly reports whether the writes to g stay on this computer: its place sends nothing
// (it has no OpSend). The entry points ask it, not g's prefix, when what they show or
// offer differs for local-only data.
func LocalOnly(g string) bool { return !CapabilitiesOf(g).Can(capability.OpSend) }

// Can reports whether op works in the place that takes the writes to g.
func Can(g string, op capability.Op) bool { return CapabilitiesOf(g).Can(op) }

// NoteLocalOnly is the note of a write that stays on this computer: nothing is sent, so
// nothing is to be retried or synced (the MCP tools' and `--json`'s "note").
const NoteLocalOnly = "local-only: kept on this computer, nothing to send to Asana"

// WriteResult is what a write did: where it went (Place), whether it was queued in the
// outbox to be sent (NeedsPush: an entry point that sends at once pushes it), and the gids
// it wrote (a task's, or the one it created: GIDs, "" left out).
type WriteResult struct {
	Place     gid.Place
	NeedsPush bool
	GIDs      []string
}

// wrote is the result of a write to place p of gids.
func wrote(p gid.Place, gids ...string) WriteResult {
	r := WriteResult{Place: p, NeedsPush: capability.Of(p).Can(capability.OpSend)}
	for _, g := range gids {
		if g != "" {
			r.GIDs = append(r.GIDs, g)
		}
	}
	return r
}

// wroteTo is the result of a write routed by g, of gids.
func wroteTo(g string, gids ...string) WriteResult { return wrote(route(g), gids...) }

// GID is the first gid written ("" for none).
func (r WriteResult) GID() string {
	if len(r.GIDs) == 0 {
		return ""
	}
	return r.GIDs[0]
}

// LocalOnly reports whether the write stays on this computer: its place sends nothing.
// (A write that reached Asana at once needs no push either, but is not local-only.)
func (r WriteResult) LocalOnly() bool { return !capability.Of(r.Place).Can(capability.OpSend) }

// --- the fields a place does not have ---

// refuseFields refuses, all at once, the fields of given (in its order) that the place of
// g does not have for kind k. Only the desk lacks fields today; its refusal is
// DeskUnsupportedError.
func refuseFields(k capability.Kind, g string, given ...string) error {
	fs := CapabilitiesOf(g).Unsupported(k, given...)
	if len(fs) == 0 {
		return nil
	}
	return &DeskUnsupportedError{What: k.String(), GID: g, Fields: fs}
}

// given is a field's name with whether it is set.
type given struct {
	name string
	set  bool
}

func setFields(fs ...given) []string {
	var out []string
	for _, f := range fs {
		if f.set {
			out = append(out, f.name)
		}
	}
	return out
}

// RefuseUnsupported refuses, before anything is resolved or written, the fields of an
// update of task g (in, its relations rel, and custom fields when customFields) that g's
// place does not have, all at once. An assignee of "me" or "" is not counted: on the desk
// it changes nothing, and an agent may pass it out of habit.
func (t *Tasks) RefuseUnsupported(g string, in UpdateTaskInput, rel RelationsInput, customFields bool) error {
	return refuseFields(capability.Task, g, setFields(
		given{capability.FieldAssignee, in.Assignee != nil && *in.Assignee != "me" && *in.Assignee != ""},
		given{capability.FieldTags, len(rel.AddTags)+len(rel.RemoveTags) > 0},
		given{capability.FieldFollowers, len(rel.AddFollowers)+len(rel.RemoveFollowers) > 0},
		given{capability.FieldLiked, in.Liked != nil},
		given{capability.FieldProjects, len(rel.AddProjects)+len(rel.RemoveProjects) > 0},
		given{capability.FieldResourceSubtype, in.Subtype != nil},
		given{capability.FieldCustomType, in.CustomType != nil},
		given{capability.FieldCustomTypeStatus, in.CustomTypeStatus != nil},
		given{capability.FieldApprovalStatus, in.Approval != nil},
		given{capability.FieldDependencies, len(rel.AddDependencies)+len(rel.RemoveDependencies) > 0},
		given{capability.FieldDependents, len(rel.AddDependents)+len(rel.RemoveDependents) > 0},
		given{capability.FieldCustomFields, customFields},
	)...)
}

// RefuseUnsupported refuses, before anything is resolved or written, the fields of an
// update of project g (in, and its members when members) that g's place does not have,
// all at once.
func (p *Projects) RefuseUnsupported(g string, in UpdateProjectInput, members bool) error {
	return refuseFields(capability.Project, g, setFields(
		given{capability.FieldOwner, in.Owner != nil},
		given{capability.FieldStartOn, in.StartOn != nil},
		given{capability.FieldDueOn, in.DueOn != nil},
		given{capability.FieldMembers, members},
	)...)
}

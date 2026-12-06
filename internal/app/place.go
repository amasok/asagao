package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
)

// Where a write goes (Issue #108): the use cases ask route which place a gid belongs to and
// hand the write to that place's backend; the entry points do not look at a gid's prefix.
// They read what the use cases return instead: the place's capabilities (Capabilities,
// CapabilitiesOf) and, after a write, a WriteResult that says whether it is to be sent.

// route is the place whose backend takes the writes to g: the desk for a desk: gid, GitHub
// for a gh: id (which has no backend: its writes are refused with ErrReadOnlyPlace, #104),
// Asana for everything else. A gid that is no place's (PlaceUnknown) goes to the Asana
// backend too, whose outbox refuses it by its allow list (#107): so that it is refused with
// that one error, wherever it was given.
func route(g string) gid.Place {
	switch p := gid.PlaceOf(g); p {
	case gid.PlaceDesk, gid.PlaceGitHub:
		return p
	}
	return gid.PlaceAsana
}

// ErrReadOnlyPlace is the error of a write to a place asagao only reads (GitHub, #104):
// nothing is written, here or in any outbox.
var ErrReadOnlyPlace = errors.New("read-only place")

// ReadOnlyPlaceError is the refusal of a write to GID, of a place asagao only reads. It is
// ErrReadOnlyPlace (errors.Is).
type ReadOnlyPlaceError struct {
	Place gid.Place
	GID   string
}

func (e *ReadOnlyPlaceError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *ReadOnlyPlaceError) Localize(l i18n.Lang) string {
	return tReadOnlyPlace.F(l, placeTitle(e.Place), e.GID)
}

func (e *ReadOnlyPlaceError) Unwrap() error { return ErrReadOnlyPlace }

func placeTitle(p gid.Place) string {
	if p == gid.PlaceGitHub {
		return "GitHub"
	}
	return p.String()
}

// refuseReadOnly refuses a write naming any of gs that is of a place asagao only reads,
// before anything is resolved or written (the writes that do not go through a backend:
// the relations, the online writes).
func refuseReadOnly(gs ...string) error {
	for _, g := range gs {
		if p := route(g); p == gid.PlaceGitHub {
			return &ReadOnlyPlaceError{Place: p, GID: g}
		}
	}
	return nil
}

// isDesk reports whether g's writes go to the desk.
func isDesk(g string) bool { return route(g) == gid.PlaceDesk }

// Capabilities is what place p can do: its fields and its operations.
func Capabilities(p gid.Place) capability.Table { return capability.Of(p) }

// CapabilitiesOf is what the place that takes the writes to g (a task's, project's,
// section's or comment's gid) can do.
func CapabilitiesOf(g string) capability.Table { return capability.Of(route(g)) }

// LocalOnly reports whether the writes to g stay on this computer: g is the desk's (PP
// design 7 章: by its place, not by whether the place sends, since GitHub's things send
// nothing either and are not local). The entry points ask it, not g's prefix, when what
// they show or offer differs for local-only data.
func LocalOnly(g string) bool { return route(g) == gid.PlaceDesk }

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
	// Placed says where a new top-level local-only task went (nil otherwise), for the
	// entry points to say it (Issue #151 段 2, design 3 章).
	Placed *DeskPlaced
}

// DeskPlaced is where a new local-only task went: a local project, or an Asana project
// (InAsana: placed there, still local-only, never sent). AlsoInAsana: the name given
// matched an Asana project too, and the local one was taken.
type DeskPlaced struct {
	ProjectGID, ProjectName, SectionName string
	InAsana, AlsoInAsana                 bool
}

// Note says it for an agent, in English.
func (p DeskPlaced) Note() string {
	if p.InAsana {
		return fmt.Sprintf("placed in Asana project %q as a local-only task (not sent to Asana, nobody is notified)", p.ProjectName)
	}
	note := fmt.Sprintf("placed in local-only project %q", p.ProjectName)
	if p.AlsoInAsana {
		note += "; an Asana project of the same name exists too: pass its gid as project to place the task there"
	}
	return note
}

// Said says it for a person, in l.
func (p DeskPlaced) Said(l i18n.Lang) string {
	switch {
	case p.InAsana && p.SectionName != "":
		return tPlacedInAsanaSection.F(l, p.ProjectName, p.SectionName)
	case p.InAsana:
		return tPlacedInAsana.F(l, p.ProjectName)
	case p.AlsoInAsana && p.SectionName != "":
		return tPlacedLocalSectionAlso.F(l, p.ProjectName, p.SectionName)
	case p.AlsoInAsana:
		return tPlacedLocalAlso.F(l, p.ProjectName)
	case p.SectionName != "":
		return tPlacedLocalSection.F(l, p.ProjectName, p.SectionName)
	}
	return tPlacedLocal.F(l, p.ProjectName)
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
func (r WriteResult) LocalOnly() bool { return r.Place == gid.PlaceDesk }

// --- the fields a place does not have ---

// refuseFields refuses, all at once, the fields of given (in its order) that the place of
// g does not have for kind k. Only the desk lacks fields today; its refusal is
// DeskUnsupportedError.
func refuseFields(k capability.Kind, g string, given ...string) error {
	if err := refuseReadOnly(g); err != nil {
		return err // a read-only place has no field to set: refused as read-only, not as the desk
	}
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

// RefuseUnsupportedAt is RefuseUnsupported, except that a local-only task placed in an
// Asana project or under an Asana task has custom fields (Issue #151 段 3): those of
// where it is placed (and the values it keeps of fields it can no longer have).
func (t *Tasks) RefuseUnsupportedAt(ctx context.Context, g string, in UpdateTaskInput, rel RelationsInput, customFields bool) error {
	if customFields && isDesk(g) && t.Desk != nil && t.Desk.Store != nil {
		if has, err := t.Desk.Store.DeskHasFields(ctx, g); err == nil && has {
			customFields = false
		}
	}
	return t.RefuseUnsupported(g, in, rel, customFields)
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

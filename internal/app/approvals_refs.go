package app

import (
	"context"
	stdhtml "html"
	"regexp"
	"slices"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// ApprovalRefs are the cached names of whom the texts of an approval mention and of the
// projects, sections and tasks its entries name.
type ApprovalRefs = readmodel.ApprovalRefNames

// ApprovalBodyKeys are the items of the payload of op, an entry that is a text (a comment,
// a status update, a brief), that its screen shows as the text, its title or its deletion:
// any other, or one that is not what it should be, is listed among the items.
func ApprovalBodyKeys(op outbox.Op) []string {
	titled := op.Kind == outbox.KindCreateStatus || op.Kind == outbox.KindUpdateProjectBrief
	var out []string
	for _, k := range []string{"text", "html_text", "title"} {
		if _, ok := op.Payload[k].(string); ok && (k != "title" || titled) {
			out = append(out, k)
		}
	}
	if d, _ := op.Payload["delete"].(bool); d && op.Kind == outbox.KindUpdateProjectBrief {
		out = append(out, "delete")
	}
	return out
}

// approvalPlaceKeys are the items of a payload that name a project, a section or a task.
var approvalPlaceKeys = []string{"project", "section", "parent", "dependency", "before", "after", "insert_before", "insert_after"}

// ApprovalPlaceKey reports whether item k of a payload names a project, a section or a task
// by its gid.
func ApprovalPlaceKey(k string) bool { return slices.Contains(approvalPlaceKeys, k) }

// ApprovalOwnItem reports whether item k of entry op is only asagao's own and is never
// sent: the cache's local id of the comment or the status update it adds. (Anything else
// there is shown.)
func ApprovalOwnItem(op outbox.Op, k string) bool {
	s, ok := op.Payload[k].(string)
	return ok && gid.IsLocal(s) && (op.Kind == outbox.KindAddComment && k == "story_gid" || op.Kind == outbox.KindCreateStatus && k == "status")
}

// mentionGIDRe matches whom a rich text mentions, as asagao and as Asana write it.
var mentionGIDRe = regexp.MustCompile(`data-asana-gid="([^"]*)"`)

// Refs are the cached names of what the entries of approval screen sc name (empty when they
// cannot be read: the screen shows the gids).
func (a *Approvals) Refs(ctx context.Context, sc readmodel.ApprovalScreen) ApprovalRefs {
	if a.Store == nil {
		return ApprovalRefs{}
	}
	var people, places []string
	for _, e := range sc.Entries {
		for _, vals := range []map[string]any{e.Op.Payload, e.Op.Base, e.Before} {
			for _, k := range []string{"html_notes", "html_text"} {
				s, _ := vals[k].(string)
				for _, m := range mentionGIDRe.FindAllStringSubmatch(s, -1) {
					people = append(people, stdhtml.UnescapeString(m[1]))
				}
			}
		}
		places = append(places, approvalPlaces(e.Op)...)
	}
	out, err := a.Store.ApprovalRefNames(ctx, people, places)
	if err != nil {
		return ApprovalRefs{}
	}
	for _, e := range sc.Entries { // (the tasks it makes itself: the cache's names leave them out)
		if g := e.Op.TaskGID; e.Op.Kind == outbox.KindCreateTask && gid.IsLocal(g) && e.Op.TaskName != "" && out.Places[g] == "" {
			out.Places[g] = e.Op.TaskName
		}
	}
	return out
}

// approvalPlaces are the gids of the projects, sections and tasks the payload of op names.
func approvalPlaces(op outbox.Op) []string {
	var out []string
	for _, k := range approvalPlaceKeys {
		if s, ok := op.Payload[k].(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

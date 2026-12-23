package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The material of a question about a task and what is under it (Issue #262,
// openspec/changes/archive/2026-12-15-agent-chat design.md 3 章 tree): Asana's subtasks in the cache
// (SubtaskTree) and the local-only subtasks hung under them, read from the cache only.

// The limits of the tree's material.
const (
	AskTreeMax       = 500 // tasks under the task
	askTreeDescChars = 300 // the head of each description
)

// askLine is a line of a list in the material (a task), with the head of its description.
type askLine struct {
	line, desc string
	depth      int
	done       bool
	group      int // the group (a project's section) the line is listed under
	noDesc     bool
	gone       bool
}

// askList is a list of tasks in the material, cut line by line in its own order.
type askList struct {
	head   string   // always kept
	groups []string // the heading of each group, kept even when its lines are gone
	lines  []askLine
	order  []askCut // what goes first when the text is too large
	count  int      // the tasks listed (for the heading of the material)
	w      askWords
	// cutHead is the last resort before the section is cut (a project's description):
	// called with the bytes the head may take, it returns the new head.
	cutHead func(budget int) string
	// names are the names of the tasks listed, by gid (AskMaterial.Names).
	names map[string]string
}

// askCut is one step of cutting: the description of a line, or the line.
type askCut struct {
	i    int
	desc bool
}

// render is the list as it stands.
func (a *askList) render() string {
	var b strings.Builder
	b.WriteString(a.head)
	doneGone, openGone := 0, 0
	at := 0
	for g := range max(len(a.groups), 1) {
		if g < len(a.groups) {
			b.WriteString(a.groups[g])
		}
		for ; at < len(a.lines) && a.lines[at].group == g; at++ {
			l := a.lines[at]
			if l.gone {
				if l.done {
					doneGone++
				} else {
					openGone++
				}
				continue
			}
			b.WriteString(l.line)
			if !l.noDesc {
				b.WriteString(l.desc)
			}
		}
	}
	if doneGone > 0 {
		fmt.Fprintf(&b, a.w.omitDone, doneGone)
	}
	if openGone > 0 {
		fmt.Fprintf(&b, a.w.omitOpen, openGone)
	}
	return b.String()
}

// askNoteSlack is room kept for the notes of what was left out, while cutting.
const askNoteSlack = 128

// fit is the list within budget bytes, cut in a.order (and then a.cutHead); the least it
// can be when even that is too large (the caller cuts the section then).
func (a *askList) fit(budget int) string {
	s := a.render()
	size := len(s)
	if size <= budget {
		return s
	}
	for _, c := range a.order {
		l := &a.lines[c.i]
		if l.gone || (c.desc && (l.noDesc || l.desc == "")) || (!c.desc && a.keptBelow(c.i)) {
			continue // a line with a line kept under it stays, so that no line looks like another's child
		}
		if !l.noDesc {
			size -= len(l.desc)
			l.noDesc = true
		}
		if !c.desc {
			size -= len(l.line)
			l.gone = true
		}
		if size+askNoteSlack <= budget {
			if s = a.render(); len(s) <= budget {
				return s
			}
			size = len(s)
		}
	}
	s = a.render()
	if len(s) > budget && a.cutHead != nil {
		a.head = a.cutHead(max(len(a.head)-(len(s)-budget), 0))
		s = a.render()
	}
	return s
}

// keptBelow says whether a line under line i (the lines are depth first) is still kept.
func (a *askList) keptBelow(i int) bool {
	for j := i + 1; j < len(a.lines) && a.lines[j].depth > a.lines[i].depth; j++ {
		if !a.lines[j].gone {
			return true
		}
	}
	return false
}

// askHeadingName is a name in the heading of the material, which stays when the material
// is cut: on one line, within 200 characters.
func askHeadingName(name string) string { return askDescHead(name, 200) }

// askDescHead is the head of a description on one line, within n characters ("" for none).
func askDescHead(notes string, n int) string {
	t := oneline.String(notes)
	if cut := cutRunes(t, n); cut != t {
		return cut + "…"
	}
	return t
}

// askTree is the tree under task d (read from the cache; nothing is fetched), as a list for
// the material, and the gids it read (at most AskTreeMax, in the order listed).
func (q Query) askTree(ctx context.Context, l i18n.Lang, in AskInput, d *readmodel.TaskDetail) (*askList, []string, error) {
	w := askWordsIn(askLang(l, in))
	root := d.GID
	children := map[string][]string{}
	rows := map[string]readmodel.TaskSummary{}
	deeper := false
	var all []string
	if d.Place != gid.PlaceDesk {
		nodes, more, err := q.SubtaskTree(ctx, []string{root})
		if err != nil {
			return nil, nil, err
		}
		deeper = more
		for _, n := range nodes {
			children[n.ParentGID] = append(children[n.ParentGID], n.GID)
			all = append(all, n.GID)
		}
		for rest := all; len(rest) > 0; {
			n := min(len(rest), subtaskRowsBatch)
			got, err := q.ListTasks(ctx, readmodel.TaskFilter{GIDs: rest[:n]})
			if err != nil {
				return nil, nil, err
			}
			in.Redact.Tasks(got)
			for _, r := range got {
				rows[r.GID] = r
			}
			rest = rest[n:]
		}
	}
	// The local-only tasks under the task and under each Asana task of the tree, level by
	// level (a local-only task may have its own), after Asana's under each parent.
	if q.Desk != nil {
		frontier := append([]string{root}, all...)
		seen := map[string]bool{root: true}
		for _, g := range all {
			seen[g] = true
		}
		for level := 0; len(frontier) > 0 && level < readmodel.MaxAncestors && len(seen) <= AskTreeMax+1; level++ {
			got, err := q.Desk.DeskTasks(ctx, readmodel.TaskFilter{ParentGIDs: frontier})
			if err != nil {
				return nil, nil, err
			}
			frontier = nil
			in.Redact.Tasks(got)
			for _, r := range got {
				if seen[r.GID] || gid.IsGitHub(r.SendingTo) { // sent to GitHub: not asked about (design.md 3 章)
					continue
				}
				seen[r.GID] = true
				rows[r.GID] = r
				children[r.ParentGID] = append(children[r.ParentGID], r.GID)
				frontier = append(frontier, r.GID)
			}
		}
	}

	// Depth first in the order of each parent, at most AskTreeMax.
	type entry struct {
		gid   string
		depth int
	}
	var list []entry
	over := false
	visited := map[string]bool{root: true}
	var visit func(parent string, depth int)
	visit = func(parent string, depth int) {
		for _, c := range children[parent] {
			if visited[c] {
				continue
			}
			if _, ok := rows[c]; !ok {
				continue
			}
			if len(list) == AskTreeMax {
				over = true
				return
			}
			visited[c] = true
			list = append(list, entry{c, depth})
			visit(c, depth+1)
		}
	}
	visit(root, 1)

	var asana, local, gids []string
	for _, e := range list {
		gids = append(gids, e.gid)
		if isDesk(e.gid) {
			local = append(local, e.gid)
		} else {
			asana = append(asana, e.gid)
		}
	}
	notes, err := q.askNotes(ctx, asana, local)
	if err != nil {
		return nil, nil, err
	}

	a := &askList{w: w, count: len(list), names: map[string]string{}}
	maxDepth := 0
	for _, e := range list {
		r := rows[e.gid]
		a.names[r.GID] = r.Name
		maxDepth = max(maxDepth, e.depth)
		indent := strings.Repeat("  ", e.depth-1)
		mark := " "
		if r.Completed {
			mark = "x"
		}
		var line string
		if r.Place == gid.PlaceDesk {
			line = fmt.Sprintf(w.deskLine, indent, mark, oneline.String(r.Name), r.GID)
		} else {
			line = fmt.Sprintf(w.treeLine, indent, mark, oneline.String(r.Name), r.GID, askAssignee(r.Assignee, w), askDue(r, w))
			known := 0 // (Asana counts its own subtasks, not the local-only ones)
			for _, c := range children[r.GID] {
				if !isDesk(c) {
					known++
				}
			}
			if r.NumSubtasks > known && notes[r.GID].DetailsFetchedAt == "" {
				line += fmt.Sprintf(w.notFetchedBelow, indent)
			}
		}
		desc := ""
		if h := askDescHead(notes[r.GID].Notes, askTreeDescChars); h != "" {
			desc = fmt.Sprintf(w.lineDesc, indent, h)
		}
		a.lines = append(a.lines, askLine{line: line, desc: desc, depth: e.depth, done: r.Completed})
	}
	a.head = fmt.Sprintf(w.tree, len(list), maxDepth)
	if deeper {
		a.head += fmt.Sprintf(w.deeper, readmodel.MaxAncestors)
	}
	if over {
		a.head += fmt.Sprintf(w.overLimit, AskTreeMax)
	}
	a.order = askTreeOrder(a.lines)
	return a, gids, nil
}

// askTreeOrder is the order the tree is cut in (design.md 3 章): the descriptions of the
// completed tasks, then of the others, then the completed tasks' lines, then the lines
// from the deepest; each from the bottom. A completed line with a line kept under it is
// left for the deepest-first step (askList.fit skips it until what is under it is gone).
func askTreeOrder(lines []askLine) []askCut {
	var out []askCut
	for _, pass := range []struct{ desc, done bool }{{true, true}, {true, false}, {false, true}} {
		for i := len(lines) - 1; i >= 0; i-- {
			if lines[i].done == pass.done {
				out = append(out, askCut{i: i, desc: pass.desc})
			}
		}
	}
	maxDepth := 0
	for _, l := range lines {
		maxDepth = max(maxDepth, l.depth)
	}
	for d := maxDepth; d >= 1; d-- {
		for i := len(lines) - 1; i >= 0; i-- {
			if lines[i].depth == d {
				out = append(out, askCut{i: i})
			}
		}
	}
	return out
}

// askNotes reads the descriptions of Asana tasks asana and local-only tasks local.
func (q Query) askNotes(ctx context.Context, asana, local []string) (map[string]readmodel.TaskNote, error) {
	notes := map[string]readmodel.TaskNote{}
	if len(asana) > 0 {
		got, err := q.TaskNotes(ctx, asana)
		if err != nil {
			return nil, err
		}
		for g, n := range got {
			notes[g] = n
		}
	}
	if len(local) > 0 && q.Desk != nil {
		got, err := q.Desk.DeskTaskNotes(ctx, local)
		if err != nil {
			return nil, err
		}
		for g, n := range got {
			notes[g] = n
		}
	}
	return notes, nil
}

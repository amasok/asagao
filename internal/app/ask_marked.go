package app

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/domain/agentchat"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Asking the agent about several marked tasks (Issue #326, openspec/changes/archive/2026-12-23-tui-verbs
// design-5.md 1 章): what the task scope says of a task, for each of them, in one fenced
// Material section. A proposal must name which of them it goes under.

// askMarkedNameChars is the most characters of the names that name the conversation.
const askMarkedNameChars = 200

// checkMarked is gids without the ones given twice: refused when there are none, or more
// than agentchat.MaxMarked, and for an item of GitHub.
func checkMarked(gids []string) ([]string, error) {
	var out []string
	for _, g := range gids {
		if isGitHubID(g) {
			return nil, ErrAskGitHub
		}
		if g != "" && !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	if len(out) == 0 {
		return nil, i18n.Errorf(tAskMarkedNone)
	}
	if len(out) > agentchat.MaxMarked {
		return nil, i18n.Errorf(tAskMarkedMax, agentchat.MaxMarked, len(out))
	}
	return out, nil
}

// askMarked is AskText for AskScopeMarked. A task that is gone (deleted, or now an item of
// GitHub) is left out, so that a conversation goes on with the others; with none left it is
// refused. The target is that of the tasks asked about, the gone ones too: it says which
// conversation this is.
func (q Query) askMarked(ctx context.Context, l i18n.Lang, in AskInput, question string) (AskResult, error) {
	gids, err := checkMarked(in.Marked)
	if err != nil {
		return AskResult{}, err
	}
	type one struct{ task, parent *readmodel.TaskDetail }
	var tasks []one
	res := AskResult{Target: agentchat.MarkedTarget(gids), Material: AskMaterial{Names: map[string]string{}}}
	var names []string
	for _, g := range gids {
		r, err := q.ReadTask(ctx, g)
		if errors.Is(err, readmodel.ErrNotFound) {
			continue
		} else if err != nil {
			return AskResult{}, err
		}
		if r.Task == nil || r.Task.Place == gid.PlaceGitHub || slices.Contains(res.Material.Tasks, r.Task.GID) {
			continue
		}
		in.Redact.Detail(r.Task)
		t := one{task: r.Task}
		if p := r.Task.Parent; p != nil && p.GID != "" {
			if pr, err := q.ReadTask(ctx, p.GID); err == nil && pr.Task != nil {
				t.parent = pr.Task
			}
		}
		tasks = append(tasks, t)
		res.Material.Tasks = append(res.Material.Tasks, r.Task.GID)
		res.Material.Names[r.Task.GID] = r.Task.Name
		names = append(names, oneline.String(r.Task.Name))
	}
	if len(tasks) == 0 {
		return AskResult{}, i18n.Errorf(tAskMarkedGone)
	}
	res.TargetName = askDescHead(strings.Join(names, " / "), askMarkedNameChars)

	w := askWordsIn(askLang(l, in))
	marker := "ASAGAO-TASK-" + askNonce()
	head := askPreface(w, tAskIntroMarked.In(w.lang), in, true)
	if in.Stale {
		oldest := tasks[0].task.DetailsFetchedAt
		for _, t := range tasks {
			oldest = min(oldest, t.task.DetailsFetchedAt)
		}
		at := w.notFetched
		if oldest != "" {
			at = askTime(oldest)
		}
		head += tAskStale.F(w.lang, at)
	}
	head += tAskHeadingsMarked.F(w.lang, question, askHistoryOf(w, in), len(tasks), marker)
	tail := marker + ">>>\n"

	// Each task's own heading, and what is left for their texts: the small ones whole, the
	// large ones cut to the same size.
	left := askTextMax(in) - len(head) - len(tail)
	heads, sizes := make([]string, len(tasks)), make([]int, len(tasks))
	for i, t := range tasks {
		heads[i] = tAskMarkedTask.F(w.lang, i+1, len(tasks))
		left -= len(heads[i])
		sizes[i] = len(askTaskBody(w, t.task, t.parent, in, nil, int(^uint(0)>>1)))
	}
	var b strings.Builder
	b.WriteString(head)
	for i, limit := range shareBytes(sizes, left) {
		b.WriteString(heads[i])
		b.WriteString(askTaskBody(w, tasks[i].task, tasks[i].parent, in, nil, limit))
	}
	b.WriteString(tail)
	res.Text = b.String()
	return res, nil
}

// shareBytes shares total among texts of sizes bytes: each gets its size when that is
// within an even share of what the smaller ones leave, else that share.
func shareBytes(sizes []int, total int) []int {
	order := make([]int, len(sizes))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return sizes[a] - sizes[b] })
	out := make([]int, len(sizes))
	for k, i := range order {
		out[i] = min(sizes[i], max(total, 0)/(len(order)-k))
		total -= out[i]
	}
	return out
}

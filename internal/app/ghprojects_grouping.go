package app

import (
	"context"
	"fmt"
	"strings"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Grouping a GitHub Project's items (Issue #105, design 6 章「リスト」): by a single-select
// field (its options in the project's order and colors) or an iteration field (by start),
// never by a section, an assignee or Asana's fields. Moving an item to a group sets the
// field (GitHubFields, Issue #106; refused there when the project is only read).

// GitHubGroupFields are the fields GitHub Project g's items can be grouped by, as group
// fields (not editable): its single-select fields, then iterations, in the project's order.
// An iteration's option is enabled unless it is completed.
func (q Query) GitHubGroupFields(ctx context.Context, g string) ([]readmodel.GroupField, error) {
	p, err := q.githubProjectRow(ctx, g)
	if err != nil {
		return nil, err
	}
	return githubGroupFields(p.Fields), nil
}

func githubGroupFields(fields []ghmodel.ProjectField) []readmodel.GroupField {
	var out []readmodel.GroupField
	for _, f := range fields {
		gf := readmodel.GroupField{GID: f.ID, Name: f.Name, Options: []readmodel.EnumOptionView{}}
		switch f.Type {
		case ghmodel.FieldSingleSelect:
			for _, o := range f.Options {
				gf.Options = append(gf.Options, readmodel.EnumOptionView{GID: o.ID, Name: o.Name, Color: GitHubColor(o.Color), Enabled: true})
			}
		case ghmodel.FieldIteration:
			for _, it := range sortedIterations(f.Iterations) {
				gf.Options = append(gf.Options, readmodel.EnumOptionView{GID: it.ID, Name: it.Title, Enabled: !it.Completed})
			}
		default:
			continue
		}
		out = append(out, gf)
	}
	return out
}

// DefaultGitHubGrouping is how a GitHub Project's items are grouped unless one is chosen
// (design 6 章): by its single-select field named Status (any case), else by its first
// single-select field; ok is false when it has none (not grouped).
func DefaultGitHubGrouping(fields []ghmodel.ProjectField) (g Grouping, ok bool) {
	groups := githubGroupFields(fields)
	first := -1
	for i, f := range fields {
		if f.Type != ghmodel.FieldSingleSelect {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(f.Name), "status") {
			return Grouping{Kind: GroupByGitHubField, Field: groupOf(groups, f.ID)}, true
		}
		if first < 0 {
			first = i
		}
	}
	if first < 0 {
		return Grouping{}, false
	}
	return Grouping{Kind: GroupByGitHubField, Field: groupOf(groups, fields[first].ID)}, true
}

// GitHubNoGrouping is the stored grouping (ViewState.GroupBy) of a GitHub Project whose
// items are not grouped (the TUI's 「分けない」); "" is the default (DefaultGitHubGrouping).
const GitHubNoGrouping = "none"

// GitHubGrouping is how the TUI groups GitHub Project g's items: by the grouping stored
// (ViewState.GroupBy) while its field is still a single-select or iteration field of the
// project, not at all for GitHubNoGrouping, else by the default (DefaultGitHubGrouping).
// The zero Grouping is "not grouped".
func (q Query) GitHubGrouping(ctx context.Context, g, stored string) (Grouping, error) {
	if stored == GitHubNoGrouping {
		return Grouping{}, nil
	}
	p, err := q.githubProjectRow(ctx, g)
	if err != nil {
		return Grouping{}, err
	}
	// one axis only: of two stored (as an Asana project's), the first (#241, design 6 章)
	first, _, _ := strings.Cut(stored, ",")
	if gr := StoredGrouping(first, githubGroupFields(p.Fields)); gr.Kind == GroupByGitHubField {
		return gr, nil
	}
	gr, _ := DefaultGitHubGrouping(p.Fields)
	return gr, nil
}

func groupOf(groups []readmodel.GroupField, id string) readmodel.GroupField {
	for _, g := range groups {
		if g.GID == id {
			return g
		}
	}
	return readmodel.GroupField{}
}

// ParseGitHubGroupBy reads what the CLI's --group-by and MCP's group_by name for a GitHub
// Project: one of its single-select or iteration fields, by id or name (any case). Another
// is an error that names those that can.
func ParseGitHubGroupBy(arg string, fields []readmodel.GroupField) (Grouping, error) {
	arg = strings.TrimSpace(arg)
	for _, f := range fields {
		if f.GID == arg {
			return Grouping{Kind: GroupByGitHubField, Field: f}, nil
		}
	}
	for _, f := range fields {
		if strings.EqualFold(f.Name, arg) {
			return Grouping{Kind: GroupByGitHubField, Field: f}, nil
		}
	}
	if len(fields) == 0 {
		return Grouping{}, fmt.Errorf("%q: this GitHub project has no single-select or iteration field to group its items by", arg)
	}
	names := make([]string, len(fields))
	for i, f := range fields {
		names[i] = f.Name
	}
	return Grouping{}, fmt.Errorf("%q is not a single-select or iteration field of the GitHub project; choose one of %q", arg, names)
}

// githubColors are GitHub's colors of a single-select option as Asana's (the TUI's).
var githubColors = map[string]string{
	"GRAY": "cool-gray", "BLUE": "blue", "GREEN": "green", "YELLOW": "yellow", "ORANGE": "orange",
	"RED": "red", "PINK": "pink", "PURPLE": "purple",
}

// GitHubColor is GitHub's color name c as Asana's ("" for one not known).
func GitHubColor(c string) string { return githubColors[c] }

// githubItemOption is the option (or iteration) item t has in field ("" none).
func githubItemOption(t readmodel.TaskSummary, field string) string {
	if t.GitHub == nil {
		return ""
	}
	for _, v := range t.GitHub.Fields {
		if v.FieldID == field {
			return v.OptionID
		}
	}
	return ""
}

// githubFieldGroups groups items by the options of f in order; an option not enabled (a
// completed iteration) is shown only while items have it; items with no value are under
// 未設定, last (moved there, an item's value is cleared). Every group is settable, a
// completed iteration too (design 3 章).
func githubFieldGroups(l i18n.Lang, f readmodel.GroupField, tasks []readmodel.TaskSummary) ([]TaskGroup, func(readmodel.TaskSummary) int) {
	prefix := groupByGitHubPrefix + f.GID + ":"
	groups := make([]TaskGroup, 0, len(f.Options)+1)
	index := map[string]int{}
	for _, o := range f.Options {
		index[o.GID] = len(groups)
		groups = append(groups, TaskGroup{Key: prefix + o.GID, Name: o.Name, Color: o.Color, Value: o.GID,
			Settable: true, KeepList: o.Enabled, KeepBoard: o.Enabled})
	}
	none := len(groups)
	groups = append(groups, TaskGroup{Key: prefix + "none", Name: tGroupNone.In(l), Settable: true, KeepBoard: true})
	return groups, func(t readmodel.TaskSummary) int {
		if i, ok := index[githubItemOption(t, f.GID)]; ok {
			return i
		}
		return none
	}
}

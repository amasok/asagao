package app

import (
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func enumTask(gid, opt, display string) readmodel.TaskSummary {
	t := readmodel.TaskSummary{GID: gid}
	t.CustomFields = []readmodel.CustomFieldView{{GID: "cf", Value: opt, Display: display}}
	return t
}

// Every task lands in exactly one group, whatever the values: unknown options (shared or
// not), a non-string value, no custom fields, assignees of the same name or with no name,
// a membership in another project.
func TestGroupTasksPartition(t *testing.T) {
	field := readmodel.GroupField{GID: "cf", Name: "S", Editable: true, Options: []readmodel.EnumOptionView{
		{GID: "a", Name: "A", Enabled: true}, {GID: "b", Name: "B", Enabled: false},
	}}
	odd := readmodel.TaskSummary{GID: "odd", CustomFields: []readmodel.CustomFieldView{{GID: "cf", Value: 42.0}}}
	tasks := []readmodel.TaskSummary{
		enumTask("1", "a", "A"), enumTask("2", "zz", "Z"), enumTask("3", "zz", "Z"), enumTask("4", "yy", ""),
		enumTask("5", "b", "B"), odd, {GID: "bare"},
	}
	for name, g := range map[string]Grouping{
		"field":    {Kind: GroupByField, Field: field},
		"assignee": {Kind: GroupByAssignee},
		"section":  {},
	} {
		ts := slices.Clone(tasks)
		if name == "assignee" {
			ts[0].Assignee = &readmodel.UserRef{GID: "u1", Name: "同名"}
			ts[1].Assignee = &readmodel.UserRef{GID: "u2", Name: "同名"}
			ts[2].Assignee = &readmodel.UserRef{GID: "u3"}
			ts[3].Assignee = &readmodel.UserRef{}
		}
		if name == "section" {
			ts[0].Memberships = []readmodel.MembershipView{{ProjectGID: "other", SectionGID: "s1"}, {ProjectGID: "p", SectionGID: "s1"}}
			ts[1].Memberships = []readmodel.MembershipView{{ProjectGID: "other", SectionGID: "s1"}}
		}
		groups, bucket := GroupTasks(i18n.Ja, g, "p", []readmodel.SectionView{{GID: "s1", Name: "S1"}}, ts)
		for _, tk := range ts {
			if i := bucket(tk); i < 0 || i >= len(groups) {
				t.Fatalf("%s: task %s bucket %d of %d", name, tk.GID, i, len(groups))
			}
		}
		keys := map[string]bool{}
		for _, gr := range groups {
			if keys[gr.Key] {
				t.Errorf("%s: duplicate group key %q", name, gr.Key)
			}
			keys[gr.Key] = true
		}
	}
	// section grouping: a task in another project's section with the same gid is not in ours
	groups, bucket := GroupTasks(i18n.Ja, Grouping{}, "p", []readmodel.SectionView{{GID: "s1", Name: "S1"}}, nil)
	other := readmodel.TaskSummary{Memberships: []readmodel.MembershipView{{ProjectGID: "other", SectionGID: "s1"}}}
	if groups[bucket(other)].Name != "その他" {
		t.Errorf("another project's section leaked: %s", groups[bucket(other)].Name)
	}
}

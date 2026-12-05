package readmodel

import (
	"encoding/json"
	"strings"
	"testing"

	ghmodel "github.com/amasok/asagao/internal/github/model"
)

// Every field that names a person is redacted (#169): neither the name nor the gid of
// anyone is left in the JSON, and the texts are kept.
func TestRedactorDetail(t *testing.T) {
	me, other := &UserRef{GID: "gid-me", Name: "Name-Me"}, &UserRef{GID: "gid-other", Name: "Name-Other"}
	d := &TaskDetail{
		TaskSummary: TaskSummary{GID: "t1", Name: "task", Assignee: other,
			CustomFields: []CustomFieldView{{GID: "f1", Name: "Owner", Type: CFPeople, Value: []string{"gid-other", "gid-me"}, Display: "Name-Other, Name-Me"}},
			GitHub: &GitHubItem{Author: "login-author", Assignees: []string{"login-assignee"},
				GitHubItemDetails: &GitHubItemDetails{Comments: []ghmodel.Comment{{Author: "login-commenter", Body: "body kept"}}}}},
		Notes:     "notes about Name-Other kept",
		Subtasks:  []TaskSummary{{GID: "t2", Assignee: me}},
		Followers: []UserRef{*me, *other},
		Stories: []StoryView{
			{GID: "c1", Type: "comment", Text: "comment text kept", CreatedBy: other},
			{GID: "c2", Type: "system", Text: "Name-Other assigned to Name-Me", HTMLText: "<body>Name-Other</body>", CreatedBy: me},
		},
	}
	(&Redactor{Me: "gid-me"}).Detail(d)
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.ReplaceAll(string(b), "notes about Name-Other kept", "")
	for _, leak := range []string{"Name-Me", "Name-Other", "gid-me", "gid-other", "login-"} {
		if strings.Contains(s, leak) {
			t.Errorf("%q left in %s", leak, s)
		}
	}
	if d.Assignee.Name != RoleAssignee || d.Subtasks[0].Assignee.Name != RoleMe {
		t.Errorf("assignees %+v %+v", d.Assignee, d.Subtasks[0].Assignee)
	}
	if d.Followers[0].Name != RoleMe || d.Followers[1].Name != RoleFollower {
		t.Errorf("followers %+v", d.Followers)
	}
	if c := d.Stories[0]; c.CreatedBy.Name != RoleWriter || c.Text != "comment text kept" {
		t.Errorf("comment %+v", c)
	}
	if a := d.Stories[1]; a.CreatedBy.Name != RoleMe || a.Text != "" || a.HTMLText != "" {
		t.Errorf("activity %+v", a)
	}
	if f := d.CustomFields[0]; f.Value != nil || f.Display != "2 人" {
		t.Errorf("people field %+v", f)
	}
	if !strings.Contains(s, "body kept") || !strings.Contains(s, "comment text kept") {
		t.Errorf("texts changed: %s", s)
	}
}

func TestRedactorPullsAndNil(t *testing.T) {
	ps := []PullSummary{{Author: "login-a", Reviews: []ghmodel.Review{{Author: "login-r"}}, Requested: []ghmodel.Request{{Login: "login-q"}, {Team: "team-kept"}}}}
	(&Redactor{}).Pulls(ps)
	b, _ := json.Marshal(ps)
	if strings.Contains(string(b), "login-") || !strings.Contains(string(b), "team-kept") {
		t.Errorf("pulls %s", b)
	}
	var none *Redactor // not redacting: nothing changes
	ts := []TaskSummary{{Assignee: &UserRef{GID: "g", Name: "N"}}}
	none.Tasks(ts)
	none.Detail(&TaskDetail{})
	none.Pulls(ps)
	if ts[0].Assignee.Name != "N" || ts[0].Assignee.GID != "g" {
		t.Errorf("nil redactor changed %+v", ts[0].Assignee)
	}
}

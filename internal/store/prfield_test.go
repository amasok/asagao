package store

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// The PR fields (Issue #167) are the text fields named like the setting (spaces around,
// without case) or of its gid: a task's own values, else its projects' fields with no
// value; several are joined, named by the first; a task without one is not in the map.
// Control characters do not come out.
func TestPRFieldValues(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	for _, q := range []string{
		`INSERT INTO tasks(gid, name) VALUES('11','a'),('12','b'),('13','c'),('14','d')`,
		`INSERT INTO custom_fields(gid, name, type) VALUES('901',' pr ','text'),('902','PR','number'),('903','Pr','text'),('904','Other','text')`,
		`INSERT INTO task_custom_fields(task_gid, field_gid, position, value) VALUES
			('11','901',0,'"https://github.com/o/r/pull/1\u001b[31m"'),('11','903',1,'"o/r#2"'),('11','902',2,'3'),
			('12','904',0,'"o/r#9"')`,
		`INSERT INTO task_memberships(task_gid, project_gid) VALUES('13','p1'),('14','p2')`,
		`INSERT INTO project_custom_fields(project_gid, field_gid, position) VALUES('p1','903',0),('p2','904',0)`,
	} {
		if _, err := st.db.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	got, err := st.PRFieldValues(ctx, []string{"11", "12", "13", "14", "99"}, "PR")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]readmodel.PRFieldValue{
		"11": {Field: " pr ", Text: "https://github.com/o/r/pull/1[31m\no/r#2"},
		"13": {Field: "Pr"},
	}
	if len(got) != len(want) || got["11"] != want["11"] || got["13"] != want["13"] {
		t.Errorf("by name: %+v", got)
	}
	got, err = st.PRFieldValues(ctx, []string{"11", "12"}, "904")
	if err != nil || len(got) != 1 || got["12"] != (readmodel.PRFieldValue{Field: "Other", Text: "o/r#9"}) {
		t.Errorf("by gid: %+v %v", got, err)
	}
	if got, err := st.PRFieldValues(ctx, []string{"11"}, "902"); err != nil || len(got) != 0 {
		t.Errorf("a number field: %+v %v", got, err)
	}
}

// KeptPulls are the pull requests of GitHub's cache, not missing, without case.
func TestKeptPulls(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	ref := readmodel.PullRef{TaskGID: "1204567890123456"} // kept: it names a task
	a := pulled("PR_a", ghNow, ref)
	b := pulled("PR_b", ghNow, ref)
	b.Number = 2
	if _, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{a, b}, State: map[string]string{}}, ghNow); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, `UPDATE gh_pulls SET missing = 1 WHERE number = 2`); err != nil {
		t.Fatal(err)
	}
	if n := count(t, st, "SELECT count(*) FROM gh_pulls WHERE missing = 1"); n != 1 {
		t.Fatalf("missing rows: %d", n)
	}
	got, err := st.KeptPulls(ctx, []readmodel.PullSpec{{Repo: "AmaSok/Asagao", Number: 1}, {Repo: "amasok/asagao", Number: 2},
		{Repo: "amasok/asagao", Number: 3}, {Repo: "other/asagao", Number: 1}})
	if err != nil || len(got) != 1 || !got["amasok/asagao#1"] {
		t.Errorf("kept = %v, %v", got, err)
	}
}

// Only the start of a huge value is read, said Cut; a value that is not a string (or not
// JSON) is none, without failing the read.
func TestPRFieldValuesCut(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	huge := `"o/r#1 ` + strings.Repeat("x", 100000) + `"`
	for _, q := range []string{
		`INSERT INTO tasks(gid, name) VALUES('11','a'),('12','b'),('13','c')`,
		`INSERT INTO custom_fields(gid, name, type) VALUES('901','PR','text')`,
		`INSERT INTO task_custom_fields(task_gid, field_gid, position, value) VALUES('11','901',0,'` + huge + `'),
			('12','901',0,'{"a":1}'),('13','901',0,'not json')`,
	} {
		if _, err := st.db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	got, err := st.PRFieldValues(ctx, []string{"11", "12", "13"}, "PR")
	if err != nil {
		t.Fatal(err)
	}
	if v := got["11"]; !v.Cut || len(v.Text) != 8192 || !strings.HasPrefix(v.Text, "o/r#1 ") {
		t.Errorf("huge: cut %v, %d bytes", v.Cut, len(v.Text))
	}
	if got["12"] != (readmodel.PRFieldValue{Field: "PR"}) || got["13"] != (readmodel.PRFieldValue{Field: "PR"}) {
		t.Errorf("not a string: %+v %+v", got["12"], got["13"])
	}
}

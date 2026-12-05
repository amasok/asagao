package store

import (
	"context"
	"fmt"
	"strings"
	"testing"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// KeptPulls reads 200 keys at a time: those on either side of the batch edge are found,
// a repo or number that is only half of a key is not, and a missing row is not kept.
func TestKeptPullsAttackBatches(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	var pulls []readmodel.PulledPR
	var keys []readmodel.PullSpec
	for i := 1; i <= 450; i++ {
		repo := fmt.Sprintf("Owner%d/Repo", i%7)
		pulls = append(pulls, readmodel.PulledPR{Pull: ghmodel.Pull{ID: fmt.Sprintf("PR_%d", i), Repo: repo, Number: i, State: "open", UpdatedAt: ghNow},
			Refs: []readmodel.PullRef{{TaskGID: "1204567890123456"}}})
		keys = append(keys, readmodel.PullSpec{Repo: strings.ToLower(repo), Number: i})
	}
	if _, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{Pulls: pulls, State: map[string]string{}}, ghNow); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, `UPDATE gh_pulls SET missing = 1 WHERE number IN (200, 201, 400)`); err != nil {
		t.Fatal(err)
	}
	// keys that are not there: right repo with a number of another repo, a zero, an empty repo
	keys = append(keys, readmodel.PullSpec{Repo: "owner1/repo", Number: 2}, readmodel.PullSpec{Repo: "x/y", Number: 0}, readmodel.PullSpec{Repo: "", Number: 5})
	got, err := st.KeptPulls(ctx, keys)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 447 {
		t.Errorf("kept %d, want 447", len(got))
	}
	for _, n := range []int{199, 202, 399, 401, 450, 1} {
		if !got[PullKey(fmt.Sprintf("Owner%d/Repo", n%7), n)] {
			t.Errorf("%d not kept", n)
		}
	}
	for _, n := range []int{200, 201, 400} {
		if got[PullKey(fmt.Sprintf("Owner%d/Repo", n%7), n)] {
			t.Errorf("missing %d kept", n)
		}
	}
	if got[PullKey("owner1/repo", 2)] {
		t.Error("a half-matching key was kept")
	}
	if got, err := st.KeptPulls(ctx, nil); err != nil || len(got) != 0 {
		t.Errorf("none: %v %v", got, err)
	}
	// SQL metacharacters in a repo are only text.
	if got, err := st.KeptPulls(ctx, []readmodel.PullSpec{{Repo: "o/r' OR '1'='1", Number: 1}, {Repo: "%", Number: 1}}); err != nil || len(got) != 0 {
		t.Errorf("injection: %v %v", got, err)
	}
}

// PRFieldValues reads 500 tasks at a time: tasks on both sides of the edge are all found.
func TestPRFieldValuesAttackBatches(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	var gids []string
	for i := 1; i <= 1100; i++ {
		g := fmt.Sprintf("%d", 5000+i)
		gids = append(gids, g)
		if _, err := st.db.ExecContext(ctx, `INSERT INTO tasks(gid, name) VALUES(?, 'x')`, g); err != nil {
			t.Fatal(err)
		}
		if i%3 != 0 {
			if _, err := st.db.ExecContext(ctx, `INSERT INTO task_custom_fields(task_gid, field_gid, position, value) VALUES(?, '901', 0, ?)`, g, fmt.Sprintf(`"o/r#%d"`, i)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := st.db.ExecContext(ctx, `INSERT INTO custom_fields(gid, name, type) VALUES('901','PR','text')`); err != nil {
		t.Fatal(err)
	}
	got, err := st.PRFieldValues(ctx, gids, "PR")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1100-366 {
		t.Errorf("found %d, want %d", len(got), 1100-366)
	}
	for _, i := range []int{1, 499, 500, 501, 502, 1000, 1001, 1099, 1100} {
		g := fmt.Sprintf("%d", 5000+i)
		_, has := got[g]
		if has != (i%3 != 0) {
			t.Errorf("task %d: has=%v", i, has)
		}
		if has && got[g].Text != fmt.Sprintf("o/r#%d", i) {
			t.Errorf("task %d: %q", i, got[g].Text)
		}
	}
	// A blank or digit-edge field name finds nothing wrong.
	for _, name := range []string{"", "  ", "9999", "p r", "%"} {
		if got, err := st.PRFieldValues(ctx, gids[:3], name); err != nil || len(got) != 0 {
			t.Errorf("name %q: %d %v", name, len(got), err)
		}
	}
}

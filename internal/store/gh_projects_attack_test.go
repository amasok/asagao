package store

import (
	"context"
	"strings"
	"sync"
	"testing"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

func saveP(t *testing.T, st *Store, specs []string, ws ...readmodel.GitHubProjectWrite) {
	t.Helper()
	saveProjects(t, st, 0, readmodel.GitHubProjectsSave{Specs: specs, Projects: ws})
}

// A round that ends with no items (the project was emptied) removes every item of the
// rounds before; a round that is not complete removes none, whatever its items.
func TestAttackEmptyCompleteRoundRemovesAll(t *testing.T) {
	st := openGH(t)
	saveP(t, st, []string{"o/1"}, projectWrite("o/1", "PVT_1", "PVTI_1", "PVTI_2"))
	w := projectWrite("o/1", "PVT_1")
	w.Pass, w.Complete, w.Cursor = "pass2", false, "c1"
	saveP(t, st, []string{"o/1"}, w)
	if n := count(t, st, "SELECT count(*) FROM gh_project_items"); n != 2 {
		t.Fatalf("a half-way round removed items: %d", n)
	}
	w.Complete, w.Cursor, w.NewPass = true, "", false
	saveP(t, st, []string{"o/1"}, w)
	if n := count(t, st, "SELECT count(*) FROM gh_project_items"); n != 0 {
		t.Errorf("%d items stayed after a complete empty round", n)
	}
}

// Hostile text in every column goes through as a value (no SQL), at any size; the item and
// project ids with quotes do not break the statements.
func TestAttackHostileValuesAreOnlyValues(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	evil := "'); DROP TABLE gh_projects; --\x1b[2J\x00‮" + strings.Repeat("あ", 1<<16)
	w := projectWrite("o/1", "PVT_'1", "PVTI_'1")
	w.Project.Title = evil
	w.Items[0].Item.Title = evil
	w.Items[0].Item.Repo = evil
	w.Items[0].Item.Author = evil
	w.Items[0].Item.Assignees = []string{evil}
	w.Items[0].Item.Labels = []ghmodel.Label{{Name: evil}}
	w.Items[0].Item.Values = map[string]ghmodel.FieldValue{evil: {Text: evil}}
	saveP(t, st, []string{"o/1"}, w)
	if count(t, st, "SELECT count(*) FROM gh_projects") != 1 || count(t, st, "SELECT count(*) FROM gh_project_items") != 1 {
		t.Fatal("rows lost")
	}
	// Reading goes through termsafe: no escape comes back out of the store.
	var title string
	must(t, st.db.QueryRowContext(ctx, "SELECT title FROM gh_project_items").Scan(&title))
	for _, r := range title {
		if r == 0x1b || r == 0 {
			t.Fatalf("a control character read back: %q", title[:20])
		}
	}
	// And a body with an escape is read back without it.
	must(t, st.SaveGitHubItemDetails(ctx, 0, "PVTI_'1", ghmodel.ItemDetails{Body: "a\x1b[2Jb\x1b]0;x\x07"}, testNow))
	var body string
	must(t, st.db.QueryRowContext(ctx, "SELECT body FROM gh_project_items").Scan(&body))
	if strings.ContainsRune(body, 0x1b) {
		t.Errorf("the body read back keeps an escape: %q", body)
	}
}

// Details of an item with no content id do not go to the other items with none.
func TestAttackDetailsOnlyToTheSameContent(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	w := projectWrite("o/1", "PVT_1", "PVTI_1", "PVTI_2", "PVTI_3")
	w.Items[0].Item.ContentID, w.Items[1].Item.ContentID = "", ""
	w.Items[2].Item.ContentID = "I_other"
	saveP(t, st, []string{"o/1"}, w)
	must(t, st.SaveGitHubItemDetails(ctx, 0, "gh:PVTI_1", ghmodel.ItemDetails{Body: "only the first"}, testNow))
	if n := count(t, st, "SELECT count(*) FROM gh_project_items WHERE body <> ''"); n != 1 {
		t.Errorf("details written to %d items", n)
	}
	// An unknown item: nothing written, no error.
	must(t, st.SaveGitHubItemDetails(ctx, 0, "gh:PVTI_none", ghmodel.ItemDetails{Body: "x"}, testNow))
	if n := count(t, st, "SELECT count(*) FROM gh_project_items WHERE body = 'x'"); n != 0 {
		t.Errorf("details of an unknown item written to %d", n)
	}
}

// A sync at another generation writes nothing of the Projects: no rows, no deletions.
func TestAttackStaleGenerationWritesNoProjects(t *testing.T) {
	st := openGH(t)
	saveP(t, st, []string{"o/1"}, projectWrite("o/1", "PVT_1", "PVTI_1"))
	w := projectWrite("o/1", "PVT_2", "PVTI_9")
	if _, err := st.SaveGitHub(context.Background(), 7, readmodel.GitHubSave{Projects: &readmodel.GitHubProjectsSave{Specs: []string{}, Projects: []readmodel.GitHubProjectWrite{w}, ForgetPasses: true}}, testNow); err == nil {
		t.Fatal("a stale generation was written")
	}
	if count(t, st, "SELECT count(*) FROM gh_projects WHERE id = 'gh:PVT_1'") != 1 || count(t, st, "SELECT count(*) FROM gh_project_items WHERE id = 'gh:PVTI_1'") != 1 ||
		count(t, st, "SELECT count(*) FROM gh_project_items WHERE id = 'gh:PVTI_9'") != 0 || count(t, st, "SELECT count(*) FROM gh_projects WHERE pass <> ''") != 1 {
		t.Error("a stale write changed the Projects")
	}
}

// A missing project found again clears the reason; the status counts the projects given
// (not the missing ones with no id) and the items.
func TestAttackMissingThenFoundAndStatus(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	_, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{State: map[string]string{"fetched_at": "2026-12-02T09:00:00Z"}, Projects: &readmodel.GitHubProjectsSave{
		Specs: []string{"o/1", "o/2"}, Projects: []readmodel.GitHubProjectWrite{{Spec: "o/1", Missing: ghmodel.MissingScope}, projectWrite("o/2", "PVT_2", "PVTI_1", "PVTI_2")}}}, testNow)
	must(t, err)
	s, err := st.GitHubStatus(ctx, []string{"o/1", "o/2"})
	must(t, err)
	if s == nil || s.Projects != 1 || s.Items != 2 {
		t.Errorf("status %+v", s)
	}
	// a project out of the settings is not counted, before the next sync removes it
	if s, _ := st.GitHubStatus(ctx, []string{"o/1"}); s == nil || s.Projects != 0 || s.Items != 0 {
		t.Errorf("status with o/2 out of the settings %+v", s)
	}
	if ids, _ := st.GitHubProjectItemIDs(ctx, "o/1"); len(ids) != 0 {
		t.Errorf("items of a project never given: %v", ids)
	}
	saveP(t, st, []string{"o/1", "o/2"}, projectWrite("o/1", "PVT_1", "PVTI_3"))
	if n := count(t, st, "SELECT count(*) FROM gh_projects WHERE spec = 'o/1' AND missing = ''"); n != 1 {
		t.Error("the reason stayed after the project was given")
	}
}

// Project A missing while another is given: A's round state is kept so its next round goes
// on (a missing project must not lose the cursor).
func TestAttackMissingKeepsTheCursor(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	w := projectWrite("o/1", "PVT_1", "PVTI_1")
	w.Complete, w.Cursor = false, "c9"
	saveP(t, st, []string{"o/1"}, w)
	saveP(t, st, []string{"o/1"}, readmodel.GitHubProjectWrite{Spec: "o/1", Missing: ghmodel.MissingNotFound})
	states, _ := st.GitHubProjectsState(ctx)
	if s := states["o/1"]; s.Cursor != "c9" || s.Pass != "pass1" || s.ID != "gh:PVT_1" {
		t.Errorf("state %+v", s)
	}
}

// The login's reset removes the Projects and the sync's own marks; a sync's save at the new
// generation afterwards works from nothing.
func TestAttackResetThenSave(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	saveP(t, st, []string{"o/1"}, projectWrite("o/1", "PVT_1", "PVTI_1"))
	must(t, st.ResetGitHub(ctx))
	gen, err := st.GitHubGeneration(ctx)
	must(t, err)
	if states, _ := st.GitHubProjectsState(ctx); len(states) != 0 {
		t.Errorf("states after the reset: %+v", states)
	}
	if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{Projects: &readmodel.GitHubProjectsSave{Specs: []string{"o/1"},
		Projects: []readmodel.GitHubProjectWrite{projectWrite("o/1", "PVT_1", "PVTI_1")}}}, testNow); err != nil {
		t.Fatal(err)
	}
	if count(t, st, "SELECT count(*) FROM gh_project_items") != 1 {
		t.Error("not saved after the reset")
	}
	// The old generation's save is refused.
	if _, err := st.SaveGitHub(ctx, gen-1, readmodel.GitHubSave{Projects: &readmodel.GitHubProjectsSave{Specs: []string{}}}, testNow); err == nil {
		t.Error("an old generation wrote")
	}
}

// Several syncs saving at once (two processes' worth of goroutines) end with every project
// whole and no error besides the busy one.
func TestAttackConcurrentSaves(t *testing.T) {
	st := openGH(t)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			spec := "o/" + string(rune('1'+i))
			id := "PVT_" + string(rune('1'+i))
			w := projectWrite(spec, id, id+"_a", id+"_b")
			for range 5 {
				if _, err := st.SaveGitHub(context.Background(), 0, readmodel.GitHubSave{Projects: &readmodel.GitHubProjectsSave{
					Specs: []string{spec}, Projects: []readmodel.GitHubProjectWrite{w}}}, testNow); err != nil {
					t.Errorf("%s: %v", spec, err)
				}
			}
		}()
	}
	wg.Wait()
}

// Items keep their order by position; two items at the same position come out in a stable
// order; an item moved between positions in a later round follows the new one.
func TestAttackItemOrder(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	w := projectWrite("o/1", "PVT_1", "PVTI_b", "PVTI_a")
	w.Items[0].Position, w.Items[1].Position = 1, 0
	saveP(t, st, []string{"o/1"}, w)
	ids, _ := st.GitHubProjectItemIDs(ctx, "o/1")
	if len(ids) != 2 || ids[0] != "gh:PVTI_a" {
		t.Errorf("order %v", ids)
	}
	w = projectWrite("o/1", "PVT_1", "PVTI_b", "PVTI_a")
	w.Pass, w.NewPass = "pass2", true
	saveP(t, st, []string{"o/1"}, w)
	ids, _ = st.GitHubProjectItemIDs(ctx, "o/1")
	if len(ids) != 2 || ids[0] != "gh:PVTI_b" {
		t.Errorf("order after a round %v", ids)
	}
}

// A project made again under the same spec, whose first round stops half-way: the old
// project's items are already gone (they are not shown under the new one).
func TestAttackRecreatedProjectHalfWay(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	saveP(t, st, []string{"o/1"}, projectWrite("o/1", "PVT_1", "PVTI_old"))
	w := projectWrite("o/1", "PVT_2", "PVTI_new")
	w.Pass, w.Complete, w.Cursor = "pass2", false, "c1"
	saveP(t, st, []string{"o/1"}, w)
	ids, _ := st.GitHubProjectItemIDs(ctx, "o/1")
	if len(ids) != 1 || ids[0] != "gh:PVTI_new" || count(t, st, "SELECT count(*) FROM gh_project_items WHERE project_id = 'gh:PVT_1'") != 0 {
		t.Errorf("items %v", ids)
	}
}

package tui

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// pfTUIStore is the fixture with o/r#7 linked to t1, o/r#13 in the cache linked to no task,
// and t1's PR field (a real text custom field) holding text.
func pfTUIStore(t *testing.T, text string) *store.Store {
	t.Helper()
	st := fixtureStore(t)
	keepTUIPull(t, st)
	ctx := context.Background()
	gen, err := st.LoginGitHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := testNow
	seven := readmodel.PulledPR{Pull: ghmodel.Pull{ID: "PR_7", Repo: "o/r", Number: 7, Title: "t", State: "open", UpdatedAt: now.Add(-time.Hour)},
		Refs: []readmodel.PullRef{{TaskGID: "t1"}}}
	thirteen := readmodel.PulledPR{Pull: ghmodel.Pull{ID: "PR_13", Repo: "o/r", Number: 13, Title: "u", State: "open", UpdatedAt: now.Add(-time.Hour)},
		Refs: []readmodel.PullRef{{TaskGID: "t2"}}}
	state := map[string]string{"viewer_login": "me", "viewer_id": "U_me", "fetched_at": now.UTC().Format(time.RFC3339),
		"synced_at": now.UTC().Format(time.RFC3339)}
	if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{seven, thirteen}, State: state}, now); err != nil {
		t.Fatal(err)
	}
	open, err := st.GitHubOpenRefs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range open {
		var tasks []string
		for _, r := range o.Refs {
			tasks = append(tasks, r.TaskGID)
		}
		if err := st.SetGitHubRefs(ctx, o.ID, o.Version, tasks, false, "", now); err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if text != "\x00none" {
		if _, err := db.ExecContext(ctx, `INSERT INTO custom_fields(gid, name, type) VALUES('901','PR','text')`); err != nil {
			t.Fatal(err)
		}
		v := `"` + text + `"`
		if _, err := db.ExecContext(ctx, `INSERT INTO task_custom_fields(task_gid, field_gid, position, value) VALUES('t1', '901', 0, ?)`, v); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

func kinds(h *harness) []itemKind {
	var out []itemKind
	for _, it := range h.m.detail.items {
		out = append(out, it.kind)
	}
	return out
}

// Spec scenario, end to end in the TUI: a real PR field and the cache give the line in the
// detail; no line when the field agrees, when there is no PR field, and not in the list.
func TestTUIFieldMismatchEndToEnd(t *testing.T) {
	t.Parallel()
	const line = "! PR 欄と食い違い: 結び付きだけ o/r#7 / PR 欄だけ o/r#13"
	h := pullHarness(t, pfTUIStore(t, "o/r#13"))
	// the list's own column (before the detail preview) never has it.
	for _, l := range strings.Split(h.screen(), "\n") {
		if i := strings.Index(l, "食い違い"); i >= 0 && i < 70 {
			t.Fatalf("in the list: %q", l)
		}
	}
	h.key("enter")
	h.showTab(tabPulls)
	if s := h.screen(); !strings.Contains(s, line) {
		t.Fatalf("no line:\n%s", s)
	}
	withLine := kinds(h)

	for _, text := range []string{"o/r#7", "https://github.com/o/r/pull/7/files", "\x00none"} {
		h := pullHarness(t, pfTUIStore(t, text))
		h.key("enter")
		h.showTab(tabPulls)
		if s := h.screen(); strings.Contains(s, "食い違い") || !strings.Contains(s, "プルリクエスト (1)") {
			t.Errorf("field %q:\n%s", text, s)
		}
		// the same rows and the same number of items: the line is not one to choose.
		// (without a PR field there is no custom field row either: not comparable)
		if got := kinds(h); text != "\x00none" && len(got) != len(withLine) {
			t.Errorf("field %q: %d items, with the line %d", text, len(got), len(withLine))
		}
	}
}

// The line is not a row to choose: walking the cursor over the detail never stops on it,
// the item kinds are the same as without it, and the cursor wraps/ends as before.
func TestTUIFieldMismatchNotSelectable(t *testing.T) {
	t.Parallel()
	with := pullHarness(t, pfTUIStore(t, "o/r#13"))
	with.key("enter")
	without := pullHarness(t, pfTUIStore(t, "o/r#7"))
	without.key("enter")
	with.showTab(tabPulls)
	without.showTab(tabPulls)
	a, b := kinds(with), kinds(without)
	if len(a) != len(b) {
		t.Fatalf("items %d vs %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Errorf("item %d: %v vs %v", i, a[i], b[i])
		}
	}
	// visit every item with j; the cursor advances one by one and the line's row is never
	// the highlighted one.
	with.key("g")
	seen := 0
	for range len(a) + 5 {
		before := with.m.detail.cursor
		with.key("j")
		if with.m.detail.cursor < before {
			t.Fatalf("cursor went back %d -> %d", before, with.m.detail.cursor)
		}
		if with.m.detail.cursor-before > 1 {
			t.Fatalf("cursor jumped %d -> %d", before, with.m.detail.cursor)
		}
		seen++
		for _, l := range strings.Split(with.m.render(), "\n") {
			if strings.Contains(ansi.Strip(l), "食い違い") && strings.Contains(l, "\x1b[7m") {
				t.Fatalf("the line is highlighted: %q", l)
			}
		}
	}
	if with.m.detail.cursor != len(a)-1 {
		t.Errorf("end of the cursor %d, want %d", with.m.detail.cursor, len(a)-1)
	}
	// Enter on every pull row opens the actions of that pull request, not of the line.
	if !with.reachItem(itemPull) {
		t.Fatal("no pull row")
	}
	with.key("enter")
	labels := with.pickerLabels()
	if len(labels) == 0 {
		t.Fatal("no actions")
	}
	for _, l := range labels {
		if strings.Contains(l, "食い違い") {
			t.Errorf("label %q", l)
		}
	}
}

// Narrow width (a split with the list, and a very narrow one): no line is wider than the
// screen, the long line is cut with an ellipsis, and nothing control-like is drawn.
func TestTUIFieldMismatchNarrow(t *testing.T) {
	t.Parallel()
	var many []string
	for i := range 12 {
		many = append(many, "o/a-long-repository-name#"+strings.Repeat("9", i%5+1))
	}
	for _, w := range []int{30, 50, 80} {
		st := pfTUIStore(t, "o/r#13 \x1b[31m\x1b]0;x\x07")
		h := deskHarness(t, st, w, 70)
		h.key("h", "j", "j", "j", "j", "j", "l")
		h.key("enter")
		h.showTab(tabPulls)
		h.m.detail.pulls.FieldMismatch = &readmodel.PRFieldMismatch{Field: "PR",
			OnlyLinked:  []string{"https://github.com/o/r/pull/7\x1b[2J"},
			OnlyInField: []string{"https://github.com/owner/a-long-repository-name/pull/99999", "https://evil\x1b]0;x\x07.example/\x1b[31m"}}
		h.m.refreshDetailView()
		raw := h.m.render()
		for _, bad := range []string{"\x1b]", "\x07", "\x1b[2J"} {
			if strings.Contains(raw, bad) {
				t.Errorf("w=%d: %q drawn", w, bad)
			}
		}
		for _, l := range strings.Split(raw, "\n") {
			if got := ansi.StringWidth(l); got > w {
				t.Errorf("w=%d: a line of %d columns: %q", w, got, ansi.Strip(l))
			}
		}
		if w <= 50 && !strings.Contains(ansi.Strip(raw), "…") {
			t.Errorf("w=%d: not cut:\n%s", w, ansi.Strip(raw))
		}
	}
	_ = many
}

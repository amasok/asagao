package store

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
)

func searchGIDs(t *testing.T, s *Store, q string) []string {
	t.Helper()
	got, err := s.ListTasks(context.Background(), TaskFilter{Query: q})
	if err != nil {
		t.Fatal(err)
	}
	return gids(got)
}

func wantSearch(t *testing.T, s *Store, q string, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if got := searchGIDs(t, s, q); !equal(got, want) {
		t.Errorf("%q: got %v, want %v", q, got, want)
	}
}

// Several terms are ANDed: a word only in a system story and a word in a comment must
// not match together (#229), in both the FTS and the LIKE branch.
func TestSearchSystemAndCommentMixedAttack(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	must(t, s.ReplaceStories(ctx, "t1", []asana.Story{
		{GID: "s1", Type: "system", Text: "someone added this task to Quarterly plan XQ"},
		{GID: "c1", Type: "comment", Text: "remember the cushion YZ"},
	}, time.Now()))

	wantSearch(t, s, "Quarterly cushion") // FTS terms
	wantSearch(t, s, "XQ YZ")             // LIKE terms
	wantSearch(t, s, "Quarterly YZ")      // mixed
	wantSearch(t, s, "cushion YZ", "t1")  // comment terms still AND together
	wantSearch(t, s, "cushion ソファ", "t1") // task name + comment
	wantSearch(t, s, "cushion Quarterly")
}

// The same word in a system story and a comment of one task: the comment still matches.
func TestSearchSameWordSystemAndCommentAttack(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	must(t, s.ReplaceStories(ctx, "t1", []asana.Story{
		{GID: "s1", Type: "system", Text: "someone moved Zebrafish and QJ"},
		{GID: "c1", Type: "comment", Text: "about the Zebrafish and QJ"},
	}, time.Now()))
	wantSearch(t, s, "Zebrafish", "t1")
	wantSearch(t, s, "QJ", "t1")

	// Delete the comment: only the system story is left, so nothing matches.
	if _, err := s.db.ExecContext(ctx, "DELETE FROM stories WHERE gid = 'c1'"); err != nil {
		t.Fatal(err)
	}
	wantSearch(t, s, "Zebrafish")
	wantSearch(t, s, "QJ")
}

// Updating the text of a system story keeps it out of search, old and new text.
func TestSearchSystemStoryUpdateAttack(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	must(t, s.ReplaceStories(ctx, "t1", []asana.Story{
		{GID: "s1", Type: "system", Text: "old Hippogriff text QK"},
	}, time.Now()))
	if _, err := s.db.ExecContext(ctx, "UPDATE stories SET text = 'new Manticore text QL' WHERE gid = 's1'"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"Hippogriff", "Manticore", "QK", "QL"} {
		wantSearch(t, s, q)
	}

	// Re-syncing the same gid as a system story again (upsert) also stays out.
	must(t, s.ReplaceStories(ctx, "t1", []asana.Story{
		{GID: "s1", Type: "system", Text: "third Chimera text QM"},
	}, time.Now()))
	wantSearch(t, s, "Chimera")
	wantSearch(t, s, "QM")

	// A comment that is updated is found by its new text only.
	must(t, s.ReplaceStories(ctx, "t1", []asana.Story{
		{GID: "c1", Type: "comment", Text: "first Griffin QN"},
	}, time.Now()))
	if _, err := s.db.ExecContext(ctx, "UPDATE stories SET text = 'second Sphinx QO' WHERE gid = 'c1'"); err != nil {
		t.Fatal(err)
	}
	wantSearch(t, s, "Griffin")
	wantSearch(t, s, "QN")
	wantSearch(t, s, "Sphinx", "t1")
	wantSearch(t, s, "QO", "t1")
}

// A story whose type changes between system and comment follows the new type.
func TestSearchStoryTypeChangeAttack(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	must(t, s.ReplaceStories(ctx, "t1", []asana.Story{
		{GID: "x1", Type: "system", Text: "Wyvernword QP"},
	}, time.Now()))
	wantSearch(t, s, "Wyvernword")
	if _, err := s.db.ExecContext(ctx, "UPDATE stories SET type = 'comment' WHERE gid = 'x1'"); err != nil {
		t.Fatal(err)
	}
	wantSearch(t, s, "Wyvernword", "t1")
	wantSearch(t, s, "QP", "t1")
}

// A comment written locally (a local: gid, queued in the outbox) is searchable, before
// and after it is sent.
func TestSearchLocalCommentAttack(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	g, err := s.AddCommentLocal(ctx, "t2", "Pegasusword QR 手元の合言葉", UserRef{GID: "me", Name: "Me"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	wantSearch(t, s, "Pegasusword", "t2")
	wantSearch(t, s, "QR", "t2")
	wantSearch(t, s, "手元の合言葉", "t2")
	wantSearch(t, s, "手元", "t2")

	// Asana returns it as a real comment: still found.
	must(t, s.ReplaceLocalStory(ctx, g, "t2", asana.Story{GID: "real1", Type: "comment", Text: "Pegasusword QR 手元の合言葉"}))
	wantSearch(t, s, "Pegasusword", "t2")
	wantSearch(t, s, "QR", "t2")
}

// Old rows with an empty type are not system stories: they are still searched.
func TestSearchEmptyTypeStoryAttack(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	must(t, s.ReplaceStories(ctx, "t1", []asana.Story{
		{GID: "old1", Type: "", Text: "Oldtimeword QS"},
	}, time.Now()))
	wantSearch(t, s, "Oldtimeword", "t1")
	wantSearch(t, s, "QS", "t1")
}

// Name and notes still match, and a name hit is not hidden by a system story of another word.
func TestSearchNameNotesStillMatchAttack(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	must(t, s.ReplaceStories(ctx, "t1", []asana.Story{
		{GID: "s1", Type: "system", Text: "someone added this task to ソファ置き場"},
	}, time.Now()))
	wantSearch(t, s, "ソファ", "t1")      // name (LIKE, 3 chars is FTS: "ソファ")
	wantSearch(t, s, "リビング", "t1")     // notes
	wantSearch(t, s, "置き場")            // only in the system story
	wantSearch(t, s, "added")          // ditto
	wantSearch(t, s, "added ソファ")      // AND: name + system-only word
	wantSearch(t, s, "リビング 置き場")       // notes + system-only word
	wantSearch(t, s, "ソファ リビング", "t1") // both in the task
}

// Quotes, wildcards and LIKE metacharacters in the term do not bring system stories back.
func TestSearchSystemStoryMetacharsAttack(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	must(t, s.ReplaceStories(ctx, "t1", []asana.Story{
		{GID: "s1", Type: "system", Text: `100% "quoted" a_b \ secret`},
	}, time.Now()))
	for _, q := range []string{"%", "_", `"`, `\`, `%%`, "a_", `"quoted"`, "100%", "secret", "a_b"} {
		wantSearch(t, s, q)
	}
	// FTS syntax in a term is a phrase, not an operator.
	wantSearch(t, s, "secret OR Sofa")
	wantSearch(t, s, `secret*`)
}

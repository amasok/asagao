package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on Issue #194: a confirm token is used once, a refused write does not use it up,
// and a desk comment's dry run checks what the write checks, and writes nothing.

func usedTokens(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	must(t, s.db.QueryRowContext(context.Background(), "SELECT count(*) FROM comment_confirms_used").Scan(&n))
	return n
}

// deskDump is every desk row a dry run must leave as it was.
func deskDump(t *testing.T, s *Store) string {
	t.Helper()
	var b strings.Builder
	for _, q := range []string{
		"SELECT * FROM desk_meta ORDER BY key",
		"SELECT * FROM desk_activity ORDER BY id",
		"SELECT * FROM desk_comments ORDER BY gid",
		"SELECT * FROM desk_anchors ORDER BY 1",
		"SELECT * FROM comment_confirms_used ORDER BY token",
	} {
		rows, err := s.db.QueryContext(context.Background(), q)
		must(t, err)
		cols, _ := rows.Columns()
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			must(t, rows.Scan(ptrs...))
			fmt.Fprintf(&b, "%v\n", vals)
		}
		must(t, rows.Err())
		rows.Close()
	}
	return b.String()
}

// The same token given at once many times: one write goes through, in every kind of
// comment write (Asana comment add / edit / delete, desk add / edit / delete).
func TestAttackConfirmTokenConcurrentUsesOnce(t *testing.T) {
	ctx := context.Background()
	const workers = 12
	me := UserRef{GID: "me", Name: "Me"}
	const by = "mcp:claude-code"

	run := func(t *testing.T, fn func() error) {
		t.Helper()
		var wg sync.WaitGroup
		errs := make([]error, workers)
		start := make(chan struct{})
		for i := range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				errs[i] = fn()
			}()
		}
		close(start)
		wg.Wait()
		ok := 0
		for _, err := range errs {
			switch {
			case err == nil:
				ok++
			case errors.Is(err, readmodel.ErrCommentChanged):
			default:
				// a busy database is not "used", but it must not be a write either
				t.Logf("other error: %v", err)
			}
		}
		if ok != 1 {
			t.Errorf("%d writes went through with one token, want 1", ok)
		}
	}

	t.Run("asana add", func(t *testing.T) {
		s := newTestStore(t)
		must(t, s.SetMeGID(ctx, "me"))
		must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "タスク"}}))
		run(t, func() error {
			m := readmodel.CommentsMine{Token: "tok"}
			_, err := s.AddRichCommentLocalExpect(ctx, "t1", "x", "", me, &m, testNow)
			return err
		})
		if n := usedTokens(t, s); n != 1 {
			t.Errorf("%d tokens", n)
		}
		if ops, _ := s.ListOps(ctx); len(ops) != 1 {
			t.Errorf("%d queued", len(ops))
		}
	})

	t.Run("asana add, count back to what it was between the tries", func(t *testing.T) {
		// the loser would pass the comparison if the comment were deleted again; the token
		// alone must stop it
		s := newTestStore(t)
		must(t, s.SetMeGID(ctx, "me"))
		must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "タスク"}}))
		m := readmodel.CommentsMine{Token: "tok"}
		for i := range 5 {
			c, err := s.AddRichCommentLocalExpect(ctx, "t1", "x", "", me, &m, testNow)
			if i == 0 {
				must(t, err)
				must(t, s.DeleteCommentLocal(ctx, c, testNow))
				continue
			}
			if !errors.Is(err, readmodel.ErrCommentChanged) {
				t.Fatalf("try %d: %v", i, err)
			}
		}
	})

	t.Run("asana edit", func(t *testing.T) {
		s := newTestStore(t)
		seedComments(t, s)
		run(t, func() error {
			ex := readmodel.CommentExpect{Text: "元の文", HTMLText: "<body>元の文</body>", Token: "tok"}
			return s.EditCommentLocalExpect(ctx, "c-me", "新", "", &ex, testNow)
		})
	})

	t.Run("asana delete", func(t *testing.T) {
		s := newTestStore(t)
		seedComments(t, s)
		run(t, func() error {
			ex := readmodel.CommentExpect{Text: "元の文", HTMLText: "<body>元の文</body>", Token: "tok"}
			return s.DeleteCommentLocalExpect(ctx, "c-me", &ex, testNow)
		})
	})

	deskWith := func(t *testing.T) (*Store, string, string) {
		s := newTestStore(t)
		proj, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "調べもの"}, by, testNow)
		must(t, err)
		task, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "手元", ProjectGID: proj}, by, testNow)
		must(t, err)
		c, err := s.DeskAddComment(ctx, task, "一", by, testNow)
		must(t, err)
		return s, task, c
	}

	t.Run("desk add", func(t *testing.T) {
		s, task, _ := deskWith(t)
		mine, err := s.DeskCommentTarget(ctx, task, by)
		must(t, err)
		run(t, func() error {
			m := mine.Mine
			m.Token = "tok"
			_, err := s.DeskAddCommentExpect(ctx, task, "二", by, &m, testNow)
			return err
		})
	})

	t.Run("desk edit", func(t *testing.T) {
		s, _, c := deskWith(t)
		run(t, func() error {
			return s.DeskEditCommentExpect(ctx, c, "二", by, &readmodel.CommentExpect{Text: "一", Token: "tok"}, testNow)
		})
	})

	t.Run("desk delete", func(t *testing.T) {
		s, _, c := deskWith(t)
		run(t, func() error {
			_, err := s.DeskDeleteCommentExpect(ctx, c, by, &readmodel.CommentExpect{Text: "一", Token: "tok"}, testNow, nil)
			return err
		})
	})
}

// A write that is refused does not use its token up: it still writes once what it was
// made for, after the refusal's cause is gone.
func TestAttackRefusedWriteDoesNotUseToken(t *testing.T) {
	ctx := context.Background()
	const by = "mcp:claude-code"
	me := UserRef{GID: "me", Name: "Me"}

	t.Run("stale asana expectation", func(t *testing.T) {
		s := newTestStore(t)
		seedComments(t, s)
		stale := readmodel.CommentExpect{Text: "古い", HTMLText: "<body>古い</body>", Token: "tok"}
		if err := s.EditCommentLocalExpect(ctx, "c-me", "新", "", &stale, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
			t.Fatal(err)
		}
		if err := s.DeleteCommentLocalExpect(ctx, "c-me", &stale, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
			t.Fatal(err)
		}
		if n := usedTokens(t, s); n != 0 {
			t.Fatalf("a refused write recorded %d tokens", n)
		}
		ok := readmodel.CommentExpect{Text: "元の文", HTMLText: "<body>元の文</body>", Token: "tok"}
		must(t, s.EditCommentLocalExpect(ctx, "c-me", "新", "", &ok, testNow))
	})

	t.Run("stale add", func(t *testing.T) {
		s := newTestStore(t)
		seedComments(t, s)
		bad := readmodel.CommentsMine{Count: 9, Token: "tok"}
		if _, err := s.AddRichCommentLocalExpect(ctx, "t1", "x", "", me, &bad, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
			t.Fatal(err)
		}
		if n := usedTokens(t, s); n != 0 {
			t.Fatalf("recorded %d", n)
		}
	})

	t.Run("add to a task that is not there", func(t *testing.T) {
		s := newTestStore(t)
		must(t, s.SetMeGID(ctx, "me"))
		m := readmodel.CommentsMine{Token: "tok"}
		if _, err := s.AddRichCommentLocalExpect(ctx, "nope", "x", "", me, &m, testNow); err == nil {
			t.Fatal("added to a task that is not there")
		}
		if n := usedTokens(t, s); n != 0 {
			t.Fatalf("recorded %d for a write that failed", n)
		}
	})

	t.Run("desk: someone else's comment", func(t *testing.T) {
		s := newTestStore(t)
		must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "タスク"}}))
		c, err := s.DeskAddComment(ctx, "t1", "ほかの人", "mcp:other", testNow)
		must(t, err)
		ex := readmodel.CommentExpect{Text: "ほかの人", Token: "tok"}
		if err := s.DeskEditCommentExpect(ctx, c, "x", by, &ex, testNow); !errors.Is(err, desk.ErrNotAuthor) {
			t.Fatalf("edit: %v", err)
		}
		if _, err := s.DeskDeleteCommentExpect(ctx, c, by, &ex, testNow, nil); !errors.Is(err, desk.ErrNotAuthor) {
			t.Fatalf("delete: %v", err)
		}
		if n := usedTokens(t, s); n != 0 {
			t.Fatalf("refused desk writes recorded %d tokens", n)
		}
		// the author with the same token goes through once
		must(t, s.DeskEditCommentExpect(ctx, c, "x", "mcp:other", &ex, testNow))
	})

	t.Run("desk: a stale text", func(t *testing.T) {
		s := newTestStore(t)
		must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "タスク"}}))
		c, err := s.DeskAddComment(ctx, "t1", "一", by, testNow)
		must(t, err)
		ex := readmodel.CommentExpect{Text: "古い", Token: "tok"}
		if err := s.DeskEditCommentExpect(ctx, c, "x", by, &ex, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
			t.Fatal(err)
		}
		if _, err := s.DeskDeleteCommentExpect(ctx, c, by, &ex, testNow, nil); !errors.Is(err, readmodel.ErrCommentChanged) {
			t.Fatal(err)
		}
		if n := usedTokens(t, s); n != 0 {
			t.Fatalf("recorded %d", n)
		}
	})

	t.Run("desk delete: keep refuses", func(t *testing.T) {
		s := newTestStore(t)
		must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "タスク"}}))
		c, err := s.DeskAddComment(ctx, "t1", "一", by, testNow)
		must(t, err)
		boom := errors.New("backup failed")
		ex := readmodel.CommentExpect{Text: "一", Token: "tok"}
		if _, err := s.DeskDeleteCommentExpect(ctx, c, by, &ex, testNow, func(readmodel.DeskRows) error { return boom }); !errors.Is(err, boom) {
			t.Fatalf("%v", err)
		}
		if n := usedTokens(t, s); n != 0 {
			t.Fatalf("a delete that was not made recorded %d tokens", n)
		}
		if _, err := s.DeskDeleteCommentExpect(ctx, c, by, &ex, testNow, nil); err != nil {
			t.Fatalf("the token was used up by the failed delete: %v", err)
		}
	})

	t.Run("desk add over the limit", func(t *testing.T) {
		s := newTestStore(t)
		must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "タスク"}}))
		m := readmodel.CommentsMine{Token: "tok"}
		huge := strings.Repeat("あ", 1<<20)
		if _, err := s.DeskAddCommentExpect(ctx, "t1", huge, by, &m, testNow); err == nil {
			t.Skip("no limit on text here")
		}
		if n := usedTokens(t, s); n != 0 {
			t.Fatalf("a refused add recorded %d tokens", n)
		}
	})

	t.Run("no token records nothing", func(t *testing.T) {
		s := newTestStore(t)
		seedComments(t, s)
		for range 2 {
			ex := readmodel.CommentExpect{Text: "元の文", HTMLText: "<body>元の文</body>"}
			_ = s.DeleteCommentLocalExpect(ctx, "c-me", &ex, testNow)
			m := readmodel.CommentsMine{Count: 1, Last: "c-me"}
			_, _ = s.AddRichCommentLocalExpect(ctx, "t1", "x", "", me, &m, testNow)
		}
		if n := usedTokens(t, s); n != 0 {
			t.Fatalf("empty tokens recorded %d", n)
		}
	})
}

// A token used for one kind of write is used for every kind, and odd token strings are
// plain data.
func TestAttackConfirmTokenAcrossKindsAndOddStrings(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	seedComments(t, s)
	me := UserRef{GID: "me", Name: "Me"}

	ex := readmodel.CommentExpect{Text: "元の文", HTMLText: "<body>元の文</body>", Token: "same"}
	must(t, s.EditCommentLocalExpect(ctx, "c-me", "新", "", &ex, testNow))
	m := readmodel.CommentsMine{Token: "same"}
	target, err := s.CommentTarget(ctx, "t1", "me")
	must(t, err)
	m.Count, m.Last = target.Mine.Count, target.Mine.Last
	if _, err := s.AddRichCommentLocalExpect(ctx, "t1", "x", "", me, &m, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("an edit's token for an add: %v", err)
	}

	for _, tok := range []string{"'; DROP TABLE comment_confirms_used; --", strings.Repeat("a", 100000), "TOK", "tok", "  tok", "あ"} {
		m.Token = tok
		if _, err := s.AddRichCommentLocalExpect(ctx, "t1", "x", "", me, &m, testNow); err != nil {
			t.Fatalf("token %.20q: %v", tok, err)
		}
		target, err = s.CommentTarget(ctx, "t1", "me")
		must(t, err)
		m.Count, m.Last = target.Mine.Count, target.Mine.Last
		m.Used, err = s.CommentConfirmsUsed(ctx, "t1")
		must(t, err)
	}
	if n := usedTokens(t, s); n != 7 {
		t.Errorf("%d tokens, want 7 (case and spaces tell tokens apart)", n)
	}
}

// DeskCommentRecord on a thread (a comment on an Asana task): another's comment is refused
// for an edit and a delete, a comment being sent (maybe) too, a sent one is refused for an
// edit and allowed for a delete; the TUI may delete another's, and nothing is written.
func TestAttackDeskCommentRecordThread(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "タスク"}}))
	const agent = "mcp:claude-code"
	other, err := s.DeskAddComment(ctx, "t1", "ほかの人", "mcp:other", testNow)
	must(t, err)
	cli, err := s.DeskAddComment(ctx, "t1", "cli", "cli:agent", testNow)
	must(t, err)
	mine, err := s.DeskAddComment(ctx, "t1", "自分", agent, testNow)
	must(t, err)
	sent, err := s.DeskAddComment(ctx, "t1", "送った", agent, testNow)
	must(t, err)
	maybe, err := s.DeskAddComment(ctx, "t1", "送信中", agent, testNow)
	must(t, err)
	link := func(g, state string) {
		_, err := s.db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, since, target, sent_values, returned_at)
			VALUES('sent', 'desk', ?, 'asana', 'story9', ?, '2026-12-01T00:00:00Z', '', '', '')`, g, state)
		must(t, err)
	}
	link(sent, "done")
	link(maybe, "maybe")
	before := deskDump(t, s)

	for _, edit := range []bool{true, false} {
		// another agent's comment, and the CLI's, are not an MCP agent's
		for _, g := range []string{other, cli} {
			if _, err := s.DeskCommentRecord(ctx, g, agent, edit, testNow); !errors.Is(err, desk.ErrNotAuthor) {
				t.Errorf("edit=%v %s by another: %v", edit, g, err)
			}
		}
		// being sent: neither
		if _, err := s.DeskCommentRecord(ctx, maybe, agent, edit, testNow); !errors.Is(err, ErrDeskSending) {
			t.Errorf("edit=%v maybe: %v", edit, err)
		}
		if _, err := s.DeskCommentRecord(ctx, maybe, desk.ByTUI, edit, testNow); !errors.Is(err, ErrDeskSending) {
			t.Errorf("edit=%v maybe in the TUI: %v", edit, err)
		}
		if _, err := s.DeskCommentRecord(ctx, mine, agent, edit, testNow); err != nil {
			t.Errorf("edit=%v own: %v", edit, err)
		}
	}
	if _, err := s.DeskCommentRecord(ctx, sent, agent, true, testNow); !errors.Is(err, readmodel.ErrDeskSent) {
		t.Errorf("edit of a sent one: %v", err)
	}
	if _, err := s.DeskCommentRecord(ctx, sent, agent, false, testNow); err != nil {
		t.Errorf("delete of a sent one: %v", err)
	}
	// the TUI deletes another's comment (desk.CanDeleteComment), and what the store says
	// about its edit follows the same rule as the write
	if _, err := s.DeskCommentRecord(ctx, other, desk.ByTUI, false, testNow); err != nil {
		t.Errorf("TUI delete of another's: %v", err)
	}
	_, planErr := s.DeskCommentRecord(ctx, other, desk.ByTUI, true, testNow)
	editErr := s.DeskEditComment(ctx, other, "x", desk.ByTUI, testNow)
	if (planErr == nil) != (editErr == nil) {
		t.Errorf("TUI edit of another's: dry run %v, write %v", planErr, editErr)
	}
	// the write, not the dry run, is what changed: put the text back for the dump below
	_ = s.DeskEditComment(ctx, other, "ほかの人", desk.ByTUI, testNow)

	// who the comment's reader is, not what is passed: a dry run of the write that refuses
	// leaves everything as it was
	if planErr != nil {
		if after := deskDump(t, s); after != before {
			t.Errorf("dry runs changed the desk:\n%s\n---\n%s", before, after)
		}
	}
}

// DeskCommentRecord writes nothing: not an activity, not desk_meta's rev, not the anchor,
// and the same through a thread, a local-only task, an unknown gid and an empty one.
func TestAttackDeskCommentRecordWritesNothing(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "タスク"}}))
	const by = "mcp:claude-code"
	proj, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "調べもの"}, by, testNow)
	must(t, err)
	task, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "手元", ProjectGID: proj}, by, testNow)
	must(t, err)
	local, err := s.DeskAddComment(ctx, task, "手元の", by, testNow)
	must(t, err)
	thread, err := s.DeskAddComment(ctx, "t1", "スレッド", by, testNow)
	must(t, err)
	before := deskDump(t, s)
	for _, g := range []string{local, thread} {
		for _, edit := range []bool{true, false} {
			for _, who := range []string{by, "mcp:other", desk.ByTUI} {
				// a later time: a touch of the anchor that stayed would show in changed_at
				_, _ = s.DeskCommentRecord(ctx, g, who, edit, testNow.Add(time.Hour))
			}
		}
	}
	for _, g := range []string{"", "nope", "desk:", "t1", "desk:comment:zzz", "'; DROP TABLE desk_comments; --"} {
		if _, err := s.DeskCommentRecord(ctx, g, by, true, testNow); err == nil {
			t.Errorf("record of %q: no error", g)
		}
	}
	// an empty author, and a zero time, are refused as a write refuses them
	if _, err := s.DeskCommentRecord(ctx, local, "", true, testNow); err == nil {
		t.Error("empty by accepted")
	}
	if after := deskDump(t, s); after != before {
		t.Errorf("the checks changed the desk:\n%s\n---\n%s", before, after)
	}
	// still writable after the checks (the rolled back transaction left no lock)
	must(t, s.DeskEditComment(ctx, local, "後", by, testNow))
}

// Migration 34 on a store at version 33: the table is made, and tokens survive a reopen.
func TestAttackMigration34CommentConfirmsUsed(t *testing.T) {
	ctx := context.Background()
	if len(migrations) < 34 {
		t.Fatalf("%d migrations", len(migrations))
	}
	if !strings.Contains(migrations[33], "comment_confirms_used") {
		t.Fatal("migration 34 is not the confirm tokens' table")
	}
	path := t.TempDir() + "/store.db"
	st, err := Open(ctx, path)
	must(t, err)
	must(t, st.UpsertTasks(ctx, []asana.Task{{GID: "t-keep", Name: "既存"}}))
	rollbackTo(t, st.db, 33)
	var n int
	if err := st.db.QueryRowContext(ctx, "SELECT count(*) FROM comment_confirms_used").Scan(&n); err == nil {
		t.Fatal("rollback left the table")
	}
	must(t, st.Close())

	st, err = Open(ctx, path)
	must(t, err)
	must(t, st.db.QueryRowContext(ctx, "SELECT count(*) FROM comment_confirms_used").Scan(&n))
	var v int
	must(t, st.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v))
	if v != len(migrations) {
		t.Errorf("user_version %d, want %d", v, len(migrations))
	}
	if _, err := st.GetTask(ctx, "t-keep"); err != nil {
		t.Errorf("the task is gone: %v", err)
	}
	_, err = st.db.ExecContext(ctx, "INSERT INTO comment_confirms_used(token) VALUES('k')")
	must(t, err)
	must(t, st.Close())
	st, err = Open(ctx, path)
	must(t, err)
	defer st.Close()
	if n := usedTokens(t, st); n != 1 {
		t.Errorf("%d tokens after reopen", n)
	}
}

// A desk comment added with a token, then deleted: the token does not add it again, on a
// thread and on a local-only task.
func TestAttackDeskAddTokenReplay(t *testing.T) {
	ctx := context.Background()
	const by = "mcp:claude-code"
	s := newTestStore(t)
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "タスク"}}))
	proj, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "調べもの"}, by, testNow)
	must(t, err)
	local, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "手元", ProjectGID: proj}, by, testNow)
	must(t, err)
	for _, task := range []string{"t1", local} {
		m := readmodel.CommentsMine{Token: "tok-" + task}
		c, err := s.DeskAddCommentExpect(ctx, task, "一", by, &m, testNow)
		must(t, err)
		_, err = s.DeskDeleteComment(ctx, c, by, testNow, nil)
		must(t, err)
		if _, err := s.DeskAddCommentExpect(ctx, task, "一", by, &m, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
			t.Errorf("%s: %v", task, err)
		}
	}
}

// A sync's replace of a task's data, and a reset of the cache, do not forget used tokens
// (the schema comment says "syncs and resets never touch it").
func TestAttackTokenSurvivesSyncUpserts(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	must(t, s.SetMeGID(ctx, "me"))
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "タスク"}}))
	me := UserRef{GID: "me", Name: "Me"}
	m := readmodel.CommentsMine{Token: "tok"}
	c, err := s.AddRichCommentLocalExpect(ctx, "t1", "x", "", me, &m, testNow)
	must(t, err)
	must(t, s.DeleteCommentLocal(ctx, c, testNow))
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "タスク2"}}))
	if _, err := s.AddRichCommentLocalExpect(ctx, "t1", "x", "", me, &m, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("after a sync's upsert: %v", err)
	}
}

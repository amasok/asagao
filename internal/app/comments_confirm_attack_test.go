package app_test

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
)

// Attacks on a comment's dry run and confirm token (Issue #191).

func planOf(t *testing.T, e *deskEnv, op app.CommentOp) app.CommentPlan {
	t.Helper()
	p, err := e.comments().Plan(e.ctx, op)
	if err != nil {
		t.Fatalf("plan %+v: %v", op, err)
	}
	return p
}

// A token made for one thing is no token for another: text, task, op and the comment now.
func TestAttackCommentTokenVariesWithEverything(t *testing.T) {
	e := newDeskEnv(t)
	r, err := e.comments().Add(e.ctx, "t1", "元")
	e.must(err)
	c := r.GID()
	seen := map[string]string{}
	for name, op := range map[string]app.CommentOp{
		"add t1 a":    {Op: app.CommentOpAdd, GID: "t1", MD: "a"},
		"add t1 b":    {Op: app.CommentOpAdd, GID: "t1", MD: "b"},
		"add a1 a":    {Op: app.CommentOpAdd, GID: "a1", MD: "a"},
		"edit c a":    {Op: app.CommentOpEdit, GID: c, MD: "a"},
		"edit c b":    {Op: app.CommentOpEdit, GID: c, MD: "b"},
		"delete c":    {Op: app.CommentOpDelete, GID: c},
		"add t1 a(2)": {Op: app.CommentOpAdd, GID: "t1", MD: "a"},
	} {
		tok := planOf(t, e, op).Confirm
		if len(tok) != 20 {
			t.Errorf("%s: token %q", name, tok)
		}
		if prev, ok := seen[tok]; ok && !(strings.HasPrefix(prev, "add t1 a") && strings.HasPrefix(name, "add t1 a")) {
			t.Errorf("%s and %s share a token", prev, name)
		}
		seen[tok] = name
	}
	// the same op planned twice: the same token
	op := app.CommentOp{Op: app.CommentOpEdit, GID: c, MD: "同じ"}
	if planOf(t, e, op).Confirm != planOf(t, e, op).Confirm {
		t.Error("a token is not stable")
	}
	// the comment's text now is in the token
	before := planOf(t, e, op).Confirm
	_, err = e.comments().Edit(e.ctx, c, "別の本文")
	e.must(err)
	if planOf(t, e, op).Confirm == before {
		t.Error("the token does not change with the comment's text now")
	}
	// the number of my comments on the task is in an add's token
	add := app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: "x"}
	before = planOf(t, e, add).Confirm
	_, err = e.comments().Add(e.ctx, "t1", "もう 1 件")
	e.must(err)
	if planOf(t, e, add).Confirm == before {
		t.Error("an add's token does not change with my comments on the task")
	}
}

// The account is in the token: after the cache is of another user, the old token fails.
func TestAttackCommentTokenChangesWithAccount(t *testing.T) {
	e := newDeskEnv(t)
	op := app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: "x"}
	p := planOf(t, e, op)
	e.must(e.st.UpsertUser(e.ctx, asana.User{GID: "u9", Name: "Other"}))
	e.must(e.st.SetMeGID(e.ctx, "u9"))
	if _, err := e.comments().Write(e.ctx, op, &p.Confirm); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("token of another account: %v", err)
	}
	if commentCount(t, e, "t1") != 0 {
		t.Error("wrote")
	}
}

// deskComments is the number of the writer's comments on a local-only task.
func deskComments(t *testing.T, e *deskEnv, task string) int {
	t.Helper()
	tg, err := e.st.DeskCommentTarget(e.ctx, task, deskBy)
	if err != nil {
		t.Fatal(err)
	}
	return tg.Mine.Count
}

// Two adds with one token at once, on a local-only task: one comment.
func TestAttackCommentDeskAddOnce(t *testing.T) {
	e := newDeskEnv(t)
	g := e.task(desk.NewTask{Name: "手元", ProjectGID: e.project("調べもの")})
	op := app.CommentOp{Op: app.CommentOpAdd, GID: g, MD: "メモ"}
	p := planOf(t, e, op)
	var wg sync.WaitGroup
	errs := make([]error, 5)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = e.comments().Write(e.ctx, op, &p.Confirm)
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if !errors.Is(err, app.ErrCommentConfirm) {
			t.Errorf("write: %v", err)
		}
	}
	if n := deskComments(t, e, g); ok != 1 || n != 1 {
		t.Errorf("%d writes went through, %d comments", ok, n)
	}
	e.noOutbox()
}

// A desk comment changed after the dry run: neither the edit nor the delete writes.
func TestAttackCommentDeskDeleteAfterChange(t *testing.T) {
	e := newDeskEnv(t)
	g := e.task(desk.NewTask{Name: "手元", ProjectGID: e.project("調べもの")})
	r, err := e.comments().Add(e.ctx, g, "最初")
	e.must(err)
	c := r.GID()
	del := app.CommentOp{Op: app.CommentOpDelete, GID: c}
	edit := app.CommentOp{Op: app.CommentOpEdit, GID: c, MD: "直す"}
	pd, pe := planOf(t, e, del), planOf(t, e, edit)
	if !pd.LocalOnly || pd.BeforeText != "最初" {
		t.Errorf("delete plan %+v", pd)
	}
	_, err = e.comments().Edit(e.ctx, c, "割り込み")
	e.must(err)
	if _, err := e.comments().Write(e.ctx, del, &pd.Confirm); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("desk delete after a change: %v", err)
	}
	if _, err := e.comments().Write(e.ctx, edit, &pe.Confirm); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("desk edit after a change: %v", err)
	}
	if deskComments(t, e, g) != 1 {
		t.Error("the desk comment is gone")
	}
	// the comment is deleted meanwhile: an old token for the edit does not bring it back
	pe = planOf(t, e, edit)
	_, err = e.comments().Delete(e.ctx, c)
	e.must(err)
	if _, err := e.comments().Write(e.ctx, edit, &pe.Confirm); err == nil {
		t.Error("edit of a deleted comment with a token went through")
	}
	if deskComments(t, e, g) != 0 {
		t.Error("the deleted comment came back")
	}
	e.noOutbox()
}

// An Asana comment edited, then deleted, meanwhile: the edit's token writes nothing.
func TestAttackCommentEditAfterDelete(t *testing.T) {
	e := newDeskEnv(t)
	r, err := e.comments().Add(e.ctx, "t1", "最初")
	e.must(err)
	c := r.GID()
	edit := app.CommentOp{Op: app.CommentOpEdit, GID: c, MD: "直す"}
	pe := planOf(t, e, edit)
	n := e.unsent()
	_, err = e.comments().Delete(e.ctx, c)
	e.must(err)
	n2 := e.unsent()
	if _, err := e.comments().Write(e.ctx, edit, &pe.Confirm); err == nil {
		t.Error("edit of a deleted comment with a token went through")
	}
	if e.unsent() != n2 {
		t.Errorf("the refused write queued something (%d -> %d, before delete %d)", n2, e.unsent(), n)
	}
}

// Links that say one thing and go to another, and odd hrefs.
func TestAttackCommentLinkClassification(t *testing.T) {
	e := newDeskEnv(t)
	for _, tc := range []struct {
		md     string
		asana  bool
		unsafe bool
	}{
		{"[https://app.asana.com/0/1/2](https://evil.example/x)", false, false},
		{"[安全](javascript:alert(1))", false, true},
		{"[x](JavaScript:alert(1))", false, true},
		{"[x](data:text/html;base64,AAAA)", false, true},
		{"[x](vbscript:msgbox)", false, true},
		{"[x](file:///etc/passwd)", false, true},
		{"[x](https://APP.ASANA.COM/0/1/2)", true, false},
		{"[x](HTTPS://App.Asana.Com/0/1/2)", true, false},
		{"[x](https://app.asana.com.evil.example/0/1/2)", false, false},
		{"[x](https://evil.example/?u=app.asana.com)", false, false},
		{"[x](https://app.asana.com@evil.example/)", false, false},
		{"[mail](mailto:a@example.com)", false, false},
	} {
		p, err := e.comments().Plan(e.ctx, app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: tc.md})
		if err != nil {
			t.Errorf("%q: %v", tc.md, err)
			continue
		}
		if len(p.Links) != 1 {
			t.Errorf("%q: links %+v", tc.md, p.Links)
			continue
		}
		if l := p.Links[0]; l.Asana != tc.asana || l.UnsafeScheme != tc.unsafe {
			t.Errorf("%q: %+v, want asana=%v unsafe=%v", tc.md, l, tc.asana, tc.unsafe)
		}
	}
	// the text shown and the href are both reported, so that they can be told apart
	p := planOf(t, e, app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: "[https://app.asana.com/0/1/2](https://evil.example/x)"})
	if p.Links[0].Text != "https://app.asana.com/0/1/2" || p.Links[0].Href != "https://evil.example/x" {
		t.Errorf("link %+v", p.Links[0])
	}
}

// A control character in a href is not hidden: the link is shown as it will be sent, or
// the plan is refused; it never panics and never shows a safe link for it.
func TestAttackCommentControlCharsInHref(t *testing.T) {
	e := newDeskEnv(t)
	for _, md := range []string{
		"[x](java\tscript:alert(1))",
		"[x](java\nscript:alert(1))",
		"[x](\x01javascript:alert(1))",
		"[x](https://evil.example/\x1b[2J)",
		"[x](https://evil.example/‮)",
		"[x](https://%zz)",
		"[x](http://[::1)",
	} {
		p, err := e.comments().Plan(e.ctx, app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: md})
		if err != nil {
			continue
		}
		for _, l := range p.Links {
			if strings.HasPrefix(strings.ToLower(strings.TrimLeft(l.Href, "\x00\x01\t\n ")), "java") && !l.UnsafeScheme {
				t.Errorf("%q: a javascript link is not marked: %+v", md, l)
			}
		}
		if p.Confirm == "" {
			t.Errorf("%q: no token", md)
		}
	}
}

// A mention of someone is reported with the name the cache has, and one of nobody is
// reported too.
func TestAttackCommentMentions(t *testing.T) {
	e := newDeskEnv(t)
	p := planOf(t, e, app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: "[Me](asana:user:me) と [誰か](asana:user:999) と [偽](asana:user:me)"})
	if len(p.Mentions) < 2 {
		t.Fatalf("mentions %+v", p.Mentions)
	}
	byGID := map[string]string{}
	for _, m := range p.Mentions {
		byGID[m.GID] = m.Name
		if m.Type != "user" {
			t.Errorf("mention %+v", m)
		}
	}
	if byGID["me"] != "Me" {
		t.Errorf("name of me: %q", byGID["me"])
	}
	if _, ok := byGID["999"]; !ok {
		t.Error("an unknown user is not reported")
	}
	// an edit that adds a mention says who is newly notified; one that keeps it does not
	r, err := e.comments().Add(e.ctx, "t1", "[Me](asana:user:me) 元")
	e.must(err)
	keep := planOf(t, e, app.CommentOp{Op: app.CommentOpEdit, GID: r.GID(), MD: "[Me](asana:user:me) 直す"})
	if keep.Notify != "" {
		t.Errorf("notify for a kept mention: %q", keep.Notify)
	}
	more := planOf(t, e, app.CommentOp{Op: app.CommentOpEdit, GID: r.GID(), MD: "[Me](asana:user:me) [x](asana:user:999)"})
	if more.Notify != app.NotifyCommentEdit {
		t.Errorf("notify for a new mention: %q", more.Notify)
	}
}

// Bodies at the limit: desk.MaxTextLen is allowed, one more is refused, for add and edit,
// and the refusal wrote nothing.
func TestAttackCommentBodyLimit(t *testing.T) {
	e := newDeskEnv(t)
	r, err := e.comments().Add(e.ctx, "t1", "元")
	e.must(err)
	for _, op := range []string{app.CommentOpAdd, app.CommentOpEdit} {
		gid := "t1"
		if op == app.CommentOpEdit {
			gid = r.GID()
		}
		if _, err := e.comments().Plan(e.ctx, app.CommentOp{Op: op, GID: gid, MD: strings.Repeat("a", desk.MaxTextLen)}); err != nil {
			t.Errorf("%s at the limit: %v", op, err)
		}
		if _, err := e.comments().Plan(e.ctx, app.CommentOp{Op: op, GID: gid, MD: strings.Repeat("a", desk.MaxTextLen+1)}); err == nil {
			t.Errorf("%s over the limit planned", op)
		}
		tok := "0123456789abcdef0123"
		if _, err := e.comments().Write(e.ctx, app.CommentOp{Op: op, GID: gid, MD: strings.Repeat("a", desk.MaxTextLen+1)}, &tok); err == nil {
			t.Errorf("%s over the limit written with a token", op)
		}
	}
	if commentCount(t, e, "t1") != 1 {
		t.Error("count changed")
	}
}

// What is refused: GitHub items, unknown ops, tasks and comments that are not there, and
// the comment of someone else (edit and delete, dry run included).
func TestAttackCommentPlanRefusals(t *testing.T) {
	e := newDeskEnv(t)
	other := app.CommentOp{Op: app.CommentOpEdit, GID: "c-other", MD: "x"}
	e.must(e.st.ReplaceStories(e.ctx, "t1", []asana.Story{
		{GID: "c-other", Type: "comment", Text: "人の", CreatedBy: &asana.Ref{GID: "u2"}},
		{GID: "c-me", Type: "comment", Text: "自分の", CreatedBy: &asana.Ref{GID: "me"}},
	}, e.now))
	tok := "0123456789abcdef0123"
	for _, op := range []app.CommentOp{
		{Op: app.CommentOpAdd, GID: "gh:PVTI_x", MD: "x"},
		{Op: app.CommentOpEdit, GID: "gh:PVTI_x", MD: "x"},
		{Op: app.CommentOpDelete, GID: "gh:PVTI_x"},
		{Op: "bogus", GID: "t1", MD: "x"},
		{Op: "", GID: "t1", MD: "x"},
		{Op: app.CommentOpAdd, GID: "nonexistent", MD: "x"},
		{Op: app.CommentOpAdd, GID: "desk:nonexistent", MD: "x"},
		{Op: app.CommentOpEdit, GID: "nonexistent", MD: "x"},
		{Op: app.CommentOpDelete, GID: "nonexistent"},
		other,
		{Op: app.CommentOpDelete, GID: "c-other"},
		{Op: app.CommentOpEdit, GID: "c-me", MD: " \n\t"},
	} {
		if _, err := e.comments().Plan(e.ctx, op); err == nil {
			t.Errorf("plan of %+v went through", op)
		}
		if _, err := e.comments().Write(e.ctx, op, &tok); err == nil {
			t.Errorf("write of %+v with a token went through", op)
		}
	}
	if e.unsent() != 0 {
		t.Errorf("a refusal queued %d", e.unsent())
	}
	// a delete's plan has no text to send
	if p := planOf(t, e, app.CommentOp{Op: app.CommentOpDelete, GID: "c-me"}); p.HTMLText != "" || p.Text != "" || p.BeforeText == "" {
		t.Errorf("delete plan %+v", p)
	}
}

// The confirm itself is attacked: padded, upper case, a prefix, control characters, huge.
func TestAttackCommentConfirmShapes(t *testing.T) {
	e := newDeskEnv(t)
	op := app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: "x"}
	p := planOf(t, e, op)
	for name, tok := range map[string]string{
		"prefix":   p.Confirm[:10],
		"upper":    strings.ToUpper(p.Confirm),
		"longer":   p.Confirm + "0",
		"nul":      p.Confirm[:19] + "\x00",
		"newlines": "\n\n\n",
		"huge":     strings.Repeat("a", 1<<20),
		"escape":   "\x1b]0;x\x07",
		"utf8":     "あいうえお",
	} {
		if _, err := e.comments().Write(e.ctx, op, &tok); !errors.Is(err, app.ErrCommentConfirm) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if commentCount(t, e, "t1") != 0 {
		t.Fatal("wrote")
	}
	// surrounding white space is trimmed: the token is still the token
	padded := "  " + p.Confirm + "\n"
	if _, err := e.comments().Write(e.ctx, op, &padded); err != nil {
		t.Errorf("padded token: %v", err)
	}
	if commentCount(t, e, "t1") != 1 {
		t.Error("padded token did not write")
	}
}

// Without a token, Write is Add/Edit/Delete as before, and a dry run never queues.
func TestAttackCommentPlanQueuesNothing(t *testing.T) {
	e := newDeskEnv(t)
	g := e.task(desk.NewTask{Name: "手元", ProjectGID: e.project("調べもの")})
	r, err := e.comments().Add(e.ctx, "t1", "元")
	e.must(err)
	n := e.unsent()
	for _, op := range []app.CommentOp{
		{Op: app.CommentOpAdd, GID: "t1", MD: "a"},
		{Op: app.CommentOpEdit, GID: r.GID(), MD: "b"},
		{Op: app.CommentOpDelete, GID: r.GID()},
		{Op: app.CommentOpAdd, GID: g, MD: "c"},
	} {
		planOf(t, e, op)
	}
	if e.unsent() != n || commentCount(t, e, "t1") != 1 || deskComments(t, e, g) != 0 {
		t.Errorf("a dry run wrote: %d unsent, %d, %d comments", e.unsent(), commentCount(t, e, "t1"), deskComments(t, e, g))
	}
}

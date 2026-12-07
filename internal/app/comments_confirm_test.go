package app_test

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
)

// A comment's dry run and its write with a confirm token (Issue #191).

func commentCount(t *testing.T, e *deskEnv, task string) int {
	t.Helper()
	d, err := e.st.GetTask(e.ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, s := range d.Stories {
		if s.Type == "comment" {
			n++
		}
	}
	return n
}

func TestCommentPlanLinksAndMentions(t *testing.T) {
	e := newDeskEnv(t)
	md := "見て: [公式](https://evil.example) [x](javascript:alert(1)) [t](https://APP.asana.com/0/1/2) [Me](asana:user:me)"
	p, err := e.comments().Plan(e.ctx, app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: md})
	if err != nil {
		t.Fatal(err)
	}
	if p.TaskName != "ソファを買う" || len(p.Projects) != 1 || p.Projects[0] != "新居" {
		t.Errorf("task %q projects %v", p.TaskName, p.Projects)
	}
	if len(p.Links) != 3 {
		t.Fatalf("links %+v", p.Links)
	}
	if l := p.Links[0]; l.Text != "公式" || l.Href != "https://evil.example" || l.Asana || l.UnsafeScheme {
		t.Errorf("link 0 %+v", l)
	}
	if l := p.Links[1]; !l.UnsafeScheme || !strings.HasPrefix(l.Href, "javascript:") {
		t.Errorf("link 1 %+v", l)
	}
	if l := p.Links[2]; !l.Asana || l.UnsafeScheme {
		t.Errorf("link 2 %+v", l)
	}
	if !p.UnsafeLinks() {
		t.Error("UnsafeLinks false")
	}
	if len(p.Mentions) != 1 || p.Mentions[0].GID != "me" || p.Mentions[0].Name != "Me" || p.Mentions[0].Type != "user" {
		t.Errorf("mentions %+v", p.Mentions)
	}
	if p.Notify != app.NotifyCommentAdd || p.Confirm == "" || p.LocalOnly {
		t.Errorf("notify %q confirm %q local %v", p.Notify, p.Confirm, p.LocalOnly)
	}
	if commentCount(t, e, "t1") != 0 {
		t.Error("the dry run wrote")
	}
}

// A link in a link (an image that is not Asana's, in a link) lists both: the inner href
// is not hidden behind the outer one.
func TestCommentPlanNestedLinks(t *testing.T) {
	e := newDeskEnv(t)
	for _, tc := range []struct {
		md, inner string
		unsafe    bool
	}{
		{"[![ok](javascript:alert(1))](https://ok.example)", "javascript:alert(1)", true},
		{"[![公式](https://evil.example)](https://ok.example)", "https://evil.example", false},
	} {
		p, err := e.comments().Plan(e.ctx, app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: tc.md})
		e.must(err)
		if len(p.Links) != 2 || p.Links[0].Href != "https://ok.example" || p.Links[1].Href != tc.inner {
			t.Errorf("%s: links %+v (html %s)", tc.md, p.Links, p.HTMLText)
			continue
		}
		if p.Links[1].UnsafeScheme != tc.unsafe || p.UnsafeLinks() != tc.unsafe {
			t.Errorf("%s: unsafe %+v", tc.md, p.Links)
		}
	}
}

func TestCommentAddConfirmOnce(t *testing.T) {
	e := newDeskEnv(t)
	op := app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: "直しました"}
	p, err := e.comments().Plan(e.ctx, op)
	e.must(err)
	other := op
	other.MD = "直しました!"
	if q, _ := e.comments().Plan(e.ctx, other); q.Confirm == p.Confirm {
		t.Error("the token does not change with the text")
	}
	if _, err := e.comments().Write(e.ctx, other, &p.Confirm); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("other text: %v", err)
	}
	empty := " "
	if _, err := e.comments().Write(e.ctx, op, &empty); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("empty confirm: %v", err)
	}
	long := strings.Repeat("\x1b[2J", 10000)
	if _, err := e.comments().Write(e.ctx, op, &long); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("long confirm: %v", err)
	}
	if commentCount(t, e, "t1") != 0 {
		t.Fatal("a refused write wrote")
	}
	// Two at once with the same token: one comment.
	var wg sync.WaitGroup
	errs := make([]error, 3)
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
	if ok != 1 || commentCount(t, e, "t1") != 1 {
		t.Errorf("%d writes went through, %d comments; want 1", ok, commentCount(t, e, "t1"))
	}
	if _, err := e.comments().Write(e.ctx, op, &p.Confirm); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("the same token again: %v", err)
	}
}

func TestCommentEditConfirmChangedMeanwhile(t *testing.T) {
	e := newDeskEnv(t)
	r, err := e.comments().Add(e.ctx, "t1", "最初")
	e.must(err)
	c := r.GID()
	op := app.CommentOp{Op: app.CommentOpEdit, GID: c, MD: "直した"}
	p, err := e.comments().Plan(e.ctx, op)
	e.must(err)
	if p.CommentGID != c || !strings.Contains(p.BeforeText, "最初") || p.TaskGID != "t1" {
		t.Errorf("plan %+v", p)
	}
	del := app.CommentOp{Op: app.CommentOpDelete, GID: c}
	pd, err := e.comments().Plan(e.ctx, del)
	e.must(err)
	if pd.HTMLText != "" || pd.Confirm == p.Confirm {
		t.Errorf("delete plan %+v", pd)
	}
	// Someone (a sync) changes the comment after the dry run.
	e.must(e.comments().Edit(e.ctx, c, "誰かが変えた"))
	if _, err := e.comments().Write(e.ctx, op, &p.Confirm); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("edit: %v", err)
	}
	if _, err := e.comments().Write(e.ctx, del, &pd.Confirm); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("delete: %v", err)
	}
	if commentCount(t, e, "t1") != 1 {
		t.Error("deleted")
	}
	p, err = e.comments().Plan(e.ctx, op)
	e.must(err)
	_, err = e.comments().Write(e.ctx, op, &p.Confirm)
	e.must(err)
	pd, err = e.comments().Plan(e.ctx, del)
	e.must(err)
	_, err = e.comments().Write(e.ctx, del, &pd.Confirm)
	e.must(err)
	if commentCount(t, e, "t1") != 0 {
		t.Error("not deleted")
	}
}

func TestCommentConfirmDesk(t *testing.T) {
	e := newDeskEnv(t)
	g := e.task(desk.NewTask{Name: "手元", ProjectGID: e.project("調べもの")})
	op := app.CommentOp{Op: app.CommentOpAdd, GID: g, MD: "メモ"}
	p, err := e.comments().Plan(e.ctx, op)
	e.must(err)
	if !p.LocalOnly || p.Notify != "" || p.TaskName != "手元" {
		t.Errorf("plan %+v", p)
	}
	r, err := e.comments().Write(e.ctx, op, &p.Confirm)
	e.must(err)
	if !r.LocalOnly() {
		t.Error("not local only")
	}
	if _, err := e.comments().Write(e.ctx, op, &p.Confirm); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("again: %v", err)
	}
	c := r.GID()
	edit := app.CommentOp{Op: app.CommentOpEdit, GID: c, MD: "メモ 2"}
	pe, err := e.comments().Plan(e.ctx, edit)
	e.must(err)
	e.must(e.comments().Edit(e.ctx, c, "割り込み"))
	if _, err := e.comments().Write(e.ctx, edit, &pe.Confirm); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("edit after a change: %v", err)
	}
	e.noOutbox()
}

func TestCommentPlanRefusesGitHubAndEmpty(t *testing.T) {
	e := newDeskEnv(t)
	if _, err := e.comments().Plan(e.ctx, app.CommentOp{Op: app.CommentOpAdd, GID: "gh:PVTI_x", MD: "x"}); err == nil {
		t.Error("GitHub item planned")
	}
	if _, err := e.comments().Plan(e.ctx, app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: "  "}); err == nil {
		t.Error("empty comment planned")
	}
	if _, err := e.comments().Plan(e.ctx, app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: strings.Repeat("あ", desk.MaxTextLen+1)}); err == nil {
		t.Error("too long a comment planned")
	}
}

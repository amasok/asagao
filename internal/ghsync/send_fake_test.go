package ghsync

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
)

// fakeSend is the fake GitHub's side of sending desk tasks: the drafts and issues made (in
// the order made), the repositories, and failures put in.
type fakeSend struct {
	clock  func() time.Time // GitHub's clock (its Date, createdAt)
	drafts map[string][]fakeMade
	issues map[string][]fakeMade
	repos  map[string]ghmodel.Repo
	added  map[string]string // an issue → its item
	// comments are those on an issue, in the order they were updated.
	comments map[string][]fakeMade
	n        int
	// lose: the next requests of an operation ("draft", "issue", "add") do it and lose the
	// answer; fail: they fail without doing it (the error given).
	lose map[string]int
	fail map[string][]error
}

type fakeMade struct {
	id, body, creator string
	number            int
	at                time.Time
}

// lostErr is an answer lost (a transport's error: it may have been done).
var lostErr = errors.New("connection reset by peer")

// refusedErr is GitHub's refusal (as *github.APIError with Refused).
type refusedErr struct{ typ, msg string }

func (e refusedErr) Error() string          { return e.msg }
func (e refusedErr) GraphQLType() string    { return e.typ }
func (e refusedErr) GraphQLMessage() string { return e.msg }
func (e refusedErr) Answered() bool         { return true }

func (f *fakeClient) sends() *fakeSend {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.send == nil {
		f.send = &fakeSend{clock: func() time.Time { return t0 }, drafts: map[string][]fakeMade{}, issues: map[string][]fakeMade{},
			repos: map[string]ghmodel.Repo{"amasok/asagao": {ID: "R_asagao", IssuesEnabled: true}}, added: map[string]string{},
			comments: map[string][]fakeMade{}, lose: map[string]int{}, fail: map[string][]error{}}
	}
	return f.send
}

// outcome is what the fake does with a request of op: an error put in (not done), or
// lost (done, its answer lost).
func (f *fakeClient) outcome(op string) (failed error, lost bool) {
	s := f.sends()
	f.mu.Lock()
	defer f.mu.Unlock()
	if errs := s.fail[op]; len(errs) > 0 {
		s.fail[op] = errs[1:]
		return errs[0], false
	}
	if s.lose[op] > 0 {
		s.lose[op]--
		return nil, true
	}
	return nil, false
}

func (f *fakeClient) ViewerAt(ctx context.Context) (ghmodel.Viewer, time.Time, error) {
	if err := f.next("viewer"); err != nil {
		return ghmodel.Viewer{}, time.Time{}, err
	}
	s := f.sends()
	return f.viewer, s.clock(), nil
}

func (f *fakeClient) CreateDraft(ctx context.Context, project, title, body string) (ghmodel.Made, error) {
	if err := f.next("draft"); err != nil {
		return ghmodel.Made{}, err
	}
	failed, lost := f.outcome("draft")
	if failed != nil {
		return ghmodel.Made{}, failed
	}
	s := f.sends()
	f.mu.Lock()
	s.n++
	id := fmt.Sprintf("PVTI_D%d", s.n)
	s.drafts[project] = append(s.drafts[project], fakeMade{id: id, body: body, creator: f.viewer.ID, at: s.clock()})
	f.items[project] = append(f.items[project], ghmodel.ProjectItem{ID: id, Type: ghmodel.ItemDraft, Title: title,
		Values: map[string]ghmodel.FieldValue{}})
	f.mu.Unlock()
	if lost {
		return ghmodel.Made{}, lostErr
	}
	return ghmodel.Made{ID: id, Date: s.clock()}, nil
}

func (f *fakeClient) CreateIssue(ctx context.Context, repo, title, body string) (ghmodel.Made, error) {
	if err := f.next("issue"); err != nil {
		return ghmodel.Made{}, err
	}
	failed, lost := f.outcome("issue")
	if failed != nil {
		return ghmodel.Made{}, failed
	}
	s := f.sends()
	f.mu.Lock()
	name := ""
	for n, r := range s.repos {
		if r.ID == repo {
			name = n
		}
	}
	s.n++
	m := fakeMade{id: fmt.Sprintf("I_%d", s.n), body: body, creator: f.viewer.ID, number: 100 + len(s.issues[name]), at: s.clock()}
	s.issues[name] = append(s.issues[name], m)
	f.mu.Unlock()
	if lost {
		return ghmodel.Made{}, lostErr
	}
	return ghmodel.Made{ID: m.id, Number: m.number, Date: s.clock()}, nil
}

func (f *fakeClient) AddComment(ctx context.Context, subject, body string) (ghmodel.Made, error) {
	if err := f.next("comment " + subject); err != nil {
		return ghmodel.Made{}, err
	}
	failed, lost := f.outcome("comment")
	if failed != nil {
		return ghmodel.Made{}, failed
	}
	s := f.sends()
	f.mu.Lock()
	s.n++
	m := fakeMade{id: fmt.Sprintf("IC_%d", s.n), body: body, creator: f.viewer.ID, at: s.clock()}
	s.comments[subject] = append(s.comments[subject], m)
	f.mu.Unlock()
	if lost {
		return ghmodel.Made{}, lostErr
	}
	return ghmodel.Made{ID: m.id, Date: s.clock()}, nil
}

func (f *fakeClient) FindComments(ctx context.Context, subject, marker, after string) (ghmodel.FoundPage, error) {
	if err := f.next("find comments " + subject + " " + after); err != nil {
		return ghmodel.FoundPage{}, err
	}
	if failed, _ := f.outcome("find comments"); failed != nil {
		return ghmodel.FoundPage{}, failed
	}
	s := f.sends()
	f.mu.Lock()
	defer f.mu.Unlock()
	p := page(s.comments[subject], after, 50, func(m fakeMade) bool {
		return m.creator == f.viewer.ID && strings.HasSuffix(strings.TrimSpace(m.body), marker)
	})
	p.Date = s.clock()
	return p, nil
}

func (f *fakeClient) AddToProject(ctx context.Context, project, content string) (ghmodel.Made, error) {
	if err := f.next("add"); err != nil {
		return ghmodel.Made{}, err
	}
	failed, lost := f.outcome("add")
	if failed != nil {
		return ghmodel.Made{}, failed
	}
	s := f.sends()
	f.mu.Lock()
	id, ok := s.added[content]
	if !ok {
		id = "PVTI_" + content
		s.added[content] = id
		f.items[project] = append(f.items[project], ghmodel.ProjectItem{ID: id, Type: ghmodel.ItemIssue, ContentID: content,
			Values: map[string]ghmodel.FieldValue{}})
	}
	f.mu.Unlock()
	if lost {
		return ghmodel.Made{}, lostErr
	}
	return ghmodel.Made{ID: id, Date: s.clock()}, nil
}

func (f *fakeClient) RepoForIssues(ctx context.Context, repo string) (ghmodel.Repo, error) {
	if err := f.next("repo " + repo); err != nil {
		return ghmodel.Repo{}, err
	}
	s := f.sends()
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := s.repos[repo]
	if !ok {
		return ghmodel.Repo{}, refusedErr{"NOT_FOUND", "Could not resolve to a Repository"}
	}
	return r, nil
}

// page is one page of made, newest first, from cursor (an index; "" the newest).
func page(made []fakeMade, cursor string, size int, match func(fakeMade) bool) ghmodel.FoundPage {
	start := 0
	if cursor != "" {
		start, _ = strconv.Atoi(cursor)
	}
	var out ghmodel.FoundPage
	for i := start; i < len(made) && i < start+size; i++ {
		m := made[len(made)-1-i]
		out.Seen++
		if out.Oldest.IsZero() || m.at.Before(out.Oldest) {
			out.Oldest = m.at
		}
		if match(m) {
			out.Found = append(out.Found, ghmodel.Found{ID: m.id, Number: m.number, CreatedAt: m.at})
		}
	}
	if start+size < len(made) {
		out.More, out.Cursor = true, strconv.Itoa(start+size)
	}
	return out
}

func (f *fakeClient) FindDrafts(ctx context.Context, project, viewer, marker, before string) (ghmodel.FoundPage, error) {
	if err := f.next("find drafts"); err != nil {
		return ghmodel.FoundPage{}, err
	}
	s := f.sends()
	f.mu.Lock()
	defer f.mu.Unlock()
	p := page(s.drafts[project], before, 100, func(m fakeMade) bool {
		return m.creator == viewer && strings.HasSuffix(strings.TrimSpace(m.body), marker)
	})
	p.Date = s.clock()
	return p, nil
}

func (f *fakeClient) FindIssues(ctx context.Context, repo, login, marker, after string) (ghmodel.FoundPage, error) {
	if err := f.next("find issues"); err != nil {
		return ghmodel.FoundPage{}, err
	}
	s := f.sends()
	f.mu.Lock()
	defer f.mu.Unlock()
	p := page(s.issues[repo], after, 50, func(m fakeMade) bool { return strings.HasSuffix(strings.TrimSpace(m.body), marker) })
	p.Date = s.clock()
	return p, nil
}

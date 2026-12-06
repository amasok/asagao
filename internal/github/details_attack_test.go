package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
)

func fetchDetails(t *testing.T, threads, reviews string) model.Details {
	t.Helper()
	f := fakegithub.New(t)
	f.Answer("PullDetails", `{`+head0+`,"node":`+detailsNode(threads, reviews)+`}`)
	c := newClient(t, f.URL+"/graphql", f.Client())
	got, err := c.PullDetails(context.Background(), "PR_1")
	if err != nil {
		t.Fatal(err)
	}
	return got.Details
}

func oneComment(path, body string) string {
	return fmt.Sprintf(`{"isResolved":false,"path":%q,"line":1,"comments":{"nodes":[{"author":{"login":"bob"},"body":%q}]}}`, path, body)
}

// The comment bound: 16 KiB exactly is kept whole, one byte over is cut with the mark, and
// a cut never lands inside a character (2-, 3- and 4-byte ones).
func TestDetailsCommentBoundEdges(t *testing.T) {
	for _, unit := range []string{"a", "é", "あ", "😀"} {
		for _, extra := range []int{-1, 0, 1, 2, 3, 4} {
			n := (maxCommentBody + extra) / len(unit)
			body := strings.Repeat(unit, n)
			if extra == 0 && maxCommentBody%len(unit) != 0 {
				continue
			}
			d := fetchDetails(t, oneComment("a.go", body), "")
			got := d.Threads[0].Comments[0].Body
			if len(body) <= maxCommentBody {
				if got != body {
					t.Errorf("unit %q len %d: a body within the bound was changed (%d bytes)", unit, len(body), len(got))
				}
				continue
			}
			if len(got) > maxCommentBody || !strings.HasSuffix(got, cutMark()) || !utf8.ValidString(got) {
				t.Errorf("unit %q len %d: got %d bytes, mark %v, valid %v", unit, len(body), len(got), strings.HasSuffix(got, cutMark()), utf8.ValidString(got))
			}
			if strings.ContainsRune(got, utf8.RuneError) {
				t.Errorf("unit %q: a half character left", unit)
			}
		}
	}
	// A review's text has the same bound.
	long := strings.Repeat("あ", 6000)
	d := fetchDetails(t, "", fmt.Sprintf(`{"author":{"login":"bob"},"state":"COMMENTED","body":%q}`, long))
	if b := d.Reviews[0].Body; len(b) > maxCommentBody || !strings.HasSuffix(b, cutMark()) || !utf8.ValidString(b) {
		t.Errorf("review text %d bytes", len(b))
	}
}

// A path is cut at 1 KiB, on a character boundary.
func TestDetailsPathBoundEdges(t *testing.T) {
	for _, p := range []string{strings.Repeat("a", maxPath), strings.Repeat("a", maxPath+1), strings.Repeat("あ", 400), strings.Repeat("😀", 300)} {
		d := fetchDetails(t, oneComment(p, "x"), "")
		got := d.Threads[0].Path
		if len(got) > maxPath || !utf8.ValidString(got) || !strings.HasPrefix(p, got) {
			t.Errorf("path of %d bytes became %d bytes (valid %v)", len(p), len(got), utf8.ValidString(got))
		}
		if len(p) <= maxPath && got != p {
			t.Errorf("a path within the bound was changed")
		}
	}
}

// Twenty reviews of 16 KiB together exceed 256 KiB: the whole stays within the bound.
func TestDetailsReviewsOnlyBound(t *testing.T) {
	var rs []string
	for i := range 25 {
		rs = append(rs, fmt.Sprintf(`{"author":{"login":"u%d"},"state":"COMMENTED","body":%q}`, i, strings.Repeat("x", 20<<10)))
	}
	d := fetchDetails(t, "", strings.Join(rs, ","))
	j, _ := json.Marshal(d)
	if len(d.Reviews) > maxReviews || len(j) > maxDetails+8<<10 {
		t.Errorf("%d reviews, %d bytes", len(d.Reviews), len(j))
	}
}

// One thread (20 comments of 16 KiB) can alone exceed 256 KiB, with reviews on top: the
// details still stay within the bound (the thread is left out, not kept whole).
func TestDetailsOneHugeThread(t *testing.T) {
	var cs []string
	for range 20 {
		cs = append(cs, fmt.Sprintf(`{"author":{"login":"bob"},"body":%q}`, strings.Repeat("y", 20<<10)))
	}
	th := `{"isResolved":false,"path":"a.go","line":1,"comments":{"nodes":[` + strings.Join(cs, ",") + `]}}`
	var rs []string
	for i := range 20 {
		rs = append(rs, fmt.Sprintf(`{"author":{"login":"u%d"},"state":"COMMENTED","body":%q}`, i, strings.Repeat("x", 20<<10)))
	}
	d := fetchDetails(t, th, strings.Join(rs, ","))
	j, _ := json.Marshal(d)
	if len(j) > maxDetails+8<<10 {
		t.Errorf("%d bytes kept (threads %d, omitted %d)", len(j), len(d.Threads), d.Omitted)
	}
}

// More threads than the bound count: the count is capped, and what is kept is valid.
func TestDetailsThreadCountCap(t *testing.T) {
	var ts []string
	for i := range 150 {
		ts = append(ts, oneComment(fmt.Sprintf("f%d.go", i), "c"))
	}
	d := fetchDetails(t, strings.Join(ts, ","), "")
	if len(d.Threads) > maxThreads {
		t.Errorf("%d threads", len(d.Threads))
	}
}

// A node of another id than asked for (GitHub answering another PR) is not taken.
func TestDetailsOtherNode(t *testing.T) {
	f := fakegithub.New(t)
	f.Answer("PullDetails", `{`+head0+`,"node":`+detailsNode("", "")+`}`)
	c := newClient(t, f.URL+"/graphql", f.Client())
	if _, err := c.PullDetails(context.Background(), "PR_2"); !errors.Is(err, model.ErrPullNotFound) {
		t.Errorf("err %v", err)
	}
}

// GitHub's own url never reaches the details (the model has none to carry it).
func TestDetailsIgnoreForeignURL(t *testing.T) {
	f := fakegithub.New(t)
	node := strings.Replace(detailsNode("", ""), `"id":"PR_1"`, `"id":"PR_1","url":"https://evil.example/x"`, 1)
	f.Answer("PullDetails", `{`+head0+`,"node":`+node+`}`)
	c := newClient(t, f.URL+"/graphql", f.Client())
	got, err := c.PullDetails(context.Background(), "PR_1")
	if err != nil {
		t.Fatal(err)
	}
	j, _ := json.Marshal(got)
	if strings.Contains(string(j), "evil.example") {
		t.Errorf("a foreign url kept: %s", j)
	}
}

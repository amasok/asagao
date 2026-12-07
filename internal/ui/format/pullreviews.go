package format

import (
	"fmt"
	"strings"

	"github.com/amasok/asagao/internal/domain/pullreq"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// PullReviewLines are a pull request's reviews and comments as `pr show` and the TUI's
// "レビューを読む" show them (design 7 章 CLI): its head, each person's review with its
// text, and the unresolved threads with every comment (all of them with all). names are
// the names of the tasks it is linked to. The texts are GitHub's, as kept (without control
// characters); a text of several lines goes on below its line.
func PullReviewLines(l i18n.Lang, d readmodel.PullDetail, names map[string]string, all bool) []string {
	var out []string
	add := func(s string) { out = append(out, s) }
	head := fmt.Sprintf("%s#%d %s  [%s]", d.Repo, d.Number, Line(d.Title), pullreq.StateLabel(l, d.State))
	if d.External {
		head += tPROutsider.F(l, Line(OrGhost(d.Author)))
	}
	add(head)
	meta := []string{tPRAuthor.F(l, Line(OrGhost(d.Author)))}
	if d.Branch != "" {
		meta = append(meta, tPRBranch.F(l, Line(d.Branch)))
	}
	if ci := pullreq.CILabel(l, d.CI); ci != "" {
		meta = append(meta, ci)
	}
	add("  " + strings.Join(meta, " · "))
	if d.URL != "" {
		add("  " + d.URL)
	}
	for _, t := range d.Tasks {
		add(strings.TrimRight(tPRTask.F(l, t, names[t]), " "))
	}
	bodies := map[string]ghmodel.ReviewBody{}
	for _, rv := range d.ReviewBodies {
		bodies["@"+strings.ToLower(rv.Author)] = rv
	}
	who := d.PullSummary
	if d.ReviewBodies != nil { // the details' reviews are as new as the summary's, with their text
		who.Reviews = make([]ghmodel.Review, 0, len(d.ReviewBodies))
		for _, rv := range d.ReviewBodies {
			who.Reviews = append(who.Reviews, ghmodel.Review{Author: rv.Author, State: rv.State, External: rv.External})
		}
	}
	outsiders := map[string]bool{}
	for _, rv := range who.Reviews {
		if rv.External {
			outsiders["@"+strings.ToLower(rv.Author)] = true
		}
	}
	if rs := Reviewers(l, who); len(rs) > 0 {
		add(tPRReviews.In(l))
		for _, rv := range rs {
			name := Line(rv.Who)
			if outsiders[strings.ToLower(rv.Who)] && rv.State != pullreq.Requested {
				name = OutsiderMark(l) + name
			}
			line := fmt.Sprintf("  %-8s %s", name, rv.Label)
			b, ok := bodies[strings.ToLower(rv.Who)]
			if !ok || rv.State == pullreq.Requested {
				add(line)
				continue
			}
			if !b.SubmittedAt.IsZero() {
				line += "  " + b.SubmittedAt.Local().Format("01/02 15:04")
			}
			first, rest := FirstLine(b.Body)
			if first != "" {
				line += tReviewQuote.F(l, first)
			}
			add(line)
			out = append(out, indented(rest, "      ")...)
		}
	}
	threads := 0
	for _, t := range d.Threads {
		if all || !t.Resolved {
			threads++
		}
	}
	what := tPRUnresolved
	if all {
		what = tPRAllComments
	}
	switch {
	case d.DetailsFetchedAt != "" && threads > 0:
		add(what.F(l, threads))
		for _, t := range d.Threads {
			if !all && t.Resolved {
				continue
			}
			where := Line(t.Path)
			if t.Line > 0 {
				where = fmt.Sprintf("%s:%d", where, t.Line)
			}
			if t.Resolved {
				where += tPRResolved.In(l)
			} else if t.Outdated {
				where += tPROutdated.In(l)
			}
			add("  " + where)
			for _, c := range t.Comments {
				first, rest := FirstLine(c.Body)
				who := "@" + Line(OrGhost(c.Author))
				if c.External {
					who = OutsiderMark(l) + who
				}
				add(fmt.Sprintf("    %-8s %s  %s", who, c.CreatedAt.Local().Format("01/02 15:04"), first))
				out = append(out, indented(rest, "      ")...)
			}
		}
		if d.Omitted > 0 {
			add(tPROmitted.F(l, d.Omitted))
		}
	case d.DetailsFetchedAt == "" && d.UnresolvedThreads > 0:
		add(tPRNotFetched.F(l, pullreq.Count(d.UnresolvedThreads)))
	}
	return out
}

// Reviewers are p's reviews and the reviews asked of it, in words.
func Reviewers(l i18n.Lang, p readmodel.PullSummary) []pullreq.Reviewer {
	reviews := make([]pullreq.ReviewInput, 0, len(p.Reviews))
	for _, r := range p.Reviews {
		reviews = append(reviews, pullreq.ReviewInput{Author: r.Author, State: r.State})
	}
	requests := make([]pullreq.RequestInput, 0, len(p.Requested))
	for _, q := range p.Requested {
		requests = append(requests, pullreq.RequestInput{Login: q.Login, Team: q.Team})
	}
	return pullreq.Reviewers(l, reviews, requests)
}

// OutsiderMark begins a review or a comment by an outsider (design 3 章「外の人の PR」):
// one on an insider's pull request too.
func OutsiderMark(l i18n.Lang) string { return tOutsiderMark.In(l) }

// Line is a text of GitHub's (a title, a path, a branch, a login) on one line: its line
// breaks and tabs made spaces, so that it cannot make a line of its own.
func Line(s string) string {
	return strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(s)
}

// OrGhost is a login, or "ghost" for a deleted account.
func OrGhost(login string) string {
	if login == "" {
		return "ghost"
	}
	return login
}

// FirstLine is a text's first line and the rest.
func FirstLine(s string) (string, string) {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	first, rest, _ := strings.Cut(s, "\n")
	return first, rest
}

func indented(rest, indent string) []string {
	if rest == "" {
		return nil
	}
	var out []string
	for _, l := range strings.Split(rest, "\n") {
		out = append(out, indent+l)
	}
	return out
}

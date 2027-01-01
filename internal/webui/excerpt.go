package webui

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/textdiff"
)

// What a dialog shows of a long value, in one line: a value before and after where they
// differ (excerpts), and how a text starts (head). In characters as they are seen
// (textdiff.Graphemes), but excerptWhole and headLen (runes).
const (
	// excerptWhole: two values of at most this many are shown whole.
	excerptWhole = 120
	// excerptAround is how much is shown of what is the same, on each side of a difference.
	excerptAround = 20
	// excerptStart and excerptEnd are how much is shown of one long difference.
	excerptStart, excerptEnd = 100, 20
	// excerptMost: no more differences are shown once either value takes this many.
	excerptMost = 400
	// headLen is how much of an entry's values headsOf shows, shared by them; each has at
	// least headPart, and all of them at most headMost.
	headLen, headPart, headMost = 80, 24, 200
)

// excerpts are a and b (each on one line already) as the dialog shows them next to each
// other: whole when both are short, else the parts where they differ with what is around
// them, "…" for what is left out. all is false when some of the differences are left out.
func excerpts(a, b string) (before, after string, all bool) {
	if utf8.RuneCountInString(a) <= excerptWhole && utf8.RuneCountInString(b) <= excerptWhole {
		return a, b, true
	}
	var was, is strings.Builder
	nwas, nis := 0, 0
	all = true
	spans := differences(a, b)
	for i, sp := range spans {
		gs := textdiff.Graphemes(sp.Text)
		if sp.Op == textdiff.Equal {
			start, end := excerptAround, excerptAround
			if i == 0 {
				start = 0
			}
			if i == len(spans)-1 {
				end = 0
			}
			s, n := cutMiddle(gs, start, end)
			was.WriteString(s)
			is.WriteString(s)
			nwas, nis = nwas+n, nis+n
			continue
		}
		if nwas >= excerptMost || nis >= excerptMost {
			return was.String() + "…", is.String() + "…", false
		}
		s, n := cutMiddle(gs, excerptStart, excerptEnd)
		all = all && n == len(gs)
		if sp.Op == textdiff.Delete {
			was.WriteString(s)
			nwas += n
		} else {
			is.WriteString(s)
			nis += n
		}
	}
	return was.String(), is.String(), all
}

// cutMiddle is gs with only its first start and last end left ("…" between), and how many
// are left; whole when no more than one would be left out.
func cutMiddle(gs []string, start, end int) (string, int) {
	if len(gs) <= start+end+1 {
		return strings.Join(gs, ""), len(gs)
	}
	return strings.Join(gs[:start], "") + "…" + strings.Join(gs[len(gs)-end:], ""), start + end
}

// differences are the parts of a and b that are the same and that are not. What both start
// and end with is set apart first, so that a small change of a very long text is found too;
// the rest is one difference when textdiff does not compare it.
func differences(a, b string) []textdiff.Span {
	ga, gb := textdiff.Graphemes(a), textdiff.Graphemes(b)
	start := 0
	for start < min(len(ga), len(gb)) && ga[start] == gb[start] {
		start++
	}
	end := 0
	for end < min(len(ga), len(gb))-start && ga[len(ga)-1-end] == gb[len(gb)-1-end] {
		end++
	}
	var out []textdiff.Span
	add := func(op textdiff.Op, text string) {
		switch {
		case text == "":
		case len(out) > 0 && out[len(out)-1].Op == op:
			out[len(out)-1].Text += text
		default:
			out = append(out, textdiff.Span{Op: op, Text: text})
		}
	}
	add(textdiff.Equal, strings.Join(ga[:start], ""))
	ma, mb := strings.Join(ga[start:len(ga)-end], ""), strings.Join(gb[start:len(gb)-end], "")
	if spans, ok := textdiff.Chars(ma, mb); ok {
		for _, sp := range spans {
			add(sp.Op, sp.Text)
		}
	} else {
		add(textdiff.Delete, ma)
		add(textdiff.Insert, mb)
	}
	add(textdiff.Equal, strings.Join(ga[len(ga)-end:], ""))
	return out
}

// shorten is v cut to n characters (…).
func shorten(v string, n int) string {
	if utf8.RuneCountInString(v) <= n {
		return v
	}
	return string([]rune(v)[:n]) + "…"
}

// maxHeads is how many of an approval's entries the dialog says the start of.
const maxHeads = 5

var tMoreHeads = i18n.New("ほか %d 件の変更", "and %d more writes")

// headsOf is how each entry of the content sc starts, one line each (at most maxHeads, then
// how many more there are): its text, else the values of its fields, else its items. The
// summary names the fields and the task only, and is the same for two comments on a task.
func headsOf(l i18n.Lang, sc webScreen) []string {
	out := []string{}
	for i, e := range sc.Entries {
		if i == maxHeads {
			return append(out, tMoreHeads.F(l, len(sc.Entries)-maxHeads))
		}
		var parts []string
		switch {
		case e.Body != nil:
			if e.Title != "" {
				parts = append(parts, e.Title)
			}
			parts = append(parts, *e.Body)
		case e.sent != "":
			parts = append(parts, e.sent)
		case len(e.Fields) > 0:
			for _, f := range e.Fields {
				parts = append(parts, f.Label+": "+f.After)
			}
		default:
			for _, it := range e.Items {
				parts = append(parts, it.Value)
			}
		}
		// each has its share, so that a long one does not hide those after it
		for i, p := range parts {
			parts[i] = head(p, max(headPart, headLen/len(parts)))
		}
		h := shorten(strings.Join(parts, " / "), headMost)
		if h == "" {
			h = tNone.In(l)
		}
		if len(sc.Entries) > 1 {
			h = "[" + strconv.Itoa(e.Seq) + "] " + h
		}
		out = append(out, h)
	}
	return out
}

// head is how the text v (as format.Visible makes it) starts, on one line of n characters:
// each run of spaces and line breaks is one space.
func head(v string, n int) string { return shorten(strings.Join(strings.Fields(v), " "), n) }

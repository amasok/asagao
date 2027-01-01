package approval

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
)

// How many characters a summary keeps: all of it, the part that names the fields, and one
// field's name (Issue #338, openspec agent-info design.md 4 章).
const (
	SummaryLen       = 60
	summaryFieldsLen = 36
	summaryFieldLen  = 20
)

var tSummaryOthers = i18n.New("%s ほか %d 件", "%s and %d more")

// SummaryOf is the one line of an approval in a list: what it changes (fields: the words of
// its entries, SummaryWords, in their order; one given twice is said once), then the name
// of the first thing it changes and how many others there are:
// "<field>, <field>: <name> ほか N 件". It is on one line (oneline.String: no control
// characters, breaks and tabs made spaces) of at most SummaryLen characters: the fields
// leave room for the name, and the name is what is cut, never the count. It is only shown,
// never part of the fingerprint.
func SummaryOf(name string, others int, fields []string) string {
	var parts []string
	for _, f := range fields {
		if f = cutRunes(oneline.String(f), summaryFieldLen); f != "" && !slices.Contains(parts, f) {
			parts = append(parts, f)
		}
	}
	head := cutRunes(strings.Join(parts, ", "), summaryFieldsLen)
	name = oneline.String(name)
	if head != "" && name != "" {
		head += ": "
	}
	more := ""
	if others > 0 {
		more = tSummaryOthers.F(i18n.Default(), "", others)
	}
	return strings.TrimSpace(head + cutRunes(name, SummaryLen-utf8.RuneCountInString(head+more)) + more)
}

// summaryMoreRe is how many others there are at the end of a summary, in either language.
var summaryMoreRe = func() *regexp.Regexp {
	var ends []string
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		end := regexp.QuoteMeta(strings.Replace(tSummaryOthers.In(l), "%s", "", 1))
		ends = append(ends, strings.Replace(end, "%d", `\d+`, 1))
	}
	return regexp.MustCompile(`(?:` + strings.Join(ends, "|") + `)$`)
}()

// SplitSummary takes a summary SummaryOf made apart: the words it starts with (one may be
// cut: "…") and the rest as it is, so that s is the words joined with ", " and rest.
func SplitSummary(s string) (words []string, rest string) {
	at := len(s)
	if i := strings.Index(s, ": "); i >= 0 {
		at = i
	} else if m := summaryMoreRe.FindStringIndex(s); m != nil { // (no name)
		at = m[0]
	}
	return strings.Split(s[:at], ", "), s[at:]
}

// cutRunes is s cut to n characters, the last one "…" when it is cut.
func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:max(0, n-1)]) + "…"
}

// SummaryWords are what entry op changes, as a summary says it: the name of a custom field
// or of a GitHub item's field (its gid when it has none), the fields of a task's or a
// project's update (a description once), else its kind.
func SummaryWords(op outbox.Op) []string {
	var name, gid string
	switch op.Kind {
	case outbox.KindSetCustomField:
		p, _ := outbox.BestEffortPayload[outbox.SetCustomField](op)
		name, gid = p.FieldName, p.Field
	case outbox.KindGitHubSetField:
		p, _ := outbox.BestEffortPayload[outbox.GitHubSetField](op)
		name, gid = p.FieldName, p.Field
	case outbox.KindUpdateTask, outbox.KindUpdateProject:
		fields := outbox.PayloadFields(op)
		if _, ok := fields["notes"]; ok {
			delete(fields, "html_notes")
		}
		if len(fields) > 0 {
			return slices.Sorted(maps.Keys(fields))
		}
	}
	for _, s := range []string{name, gid} {
		if oneline.String(s) != "" {
			return []string{s}
		}
	}
	return []string{string(op.Kind)}
}

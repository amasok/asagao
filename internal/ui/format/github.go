package format

import (
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/pullreq"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// GitHubLoginHelp is what to do about a GitHub login problem.
const GitHubLoginHelp = "asagao auth login --provider github"

// GitHubFreshness says how fresh the pull requests shown are (design 7 章「見出しの右」):
// "GitHub · 3 分前", or why they may not be, with how old they are. latest is the newest
// fetch of the pull requests shown (a details' fetch may be newer than the last sync).
// ok is false when it is not fresh (the TUI shows it in the error color).
func GitHubFreshness(v readmodel.GitHubView, latest, now time.Time) (text string, ok bool) {
	at := v.SyncedAt
	if latest.After(at) {
		at = latest
	}
	ago := ""
	if !at.IsZero() {
		ago = pullreq.Ago(i18n.Ja, at, now) + "の情報"
	}
	with := func(s string) string {
		if ago == "" {
			return s
		}
		return s + " · " + ago
	}
	switch {
	case v.LoginProblem:
		return "GitHub にログインしてください (" + GitHubLoginHelp + ")", false
	case now.Before(v.PausedUntil):
		return with("GitHub の上限のため " + v.PausedUntil.Local().Format("15:04") + " まで休みます"), false
	case at.IsZero() && v.Error == "":
		return "GitHub からまだ取っていません", false
	case v.Error != "" && !v.AskedAt.Before(at):
		return with("GitHub につながりません"), false
	}
	return "GitHub · " + pullreq.Ago(i18n.Ja, at, now), true
}

// PRFieldMismatch is the line of a task's linked pull requests that its PR field does not
// name and the other way round (Issue #167): "! PR 欄と食い違い: 結び付きだけ o/r#12 /
// PR 欄だけ o/r#13". Empty when there is none. Each pull request is shown in its short
// form, read again from its URL (the URLs are asagao's, but are checked all the same).
func PRFieldMismatch(m *readmodel.PRFieldMismatch) string {
	if m == nil || (len(m.OnlyLinked) == 0 && len(m.OnlyInField) == 0) {
		return ""
	}
	var parts []string
	if len(m.OnlyLinked) > 0 {
		s := "結び付きだけ " + shortPulls(m.OnlyLinked)
		if m.MoreLinked > 0 {
			s += " ほか " + strconv.Itoa(m.MoreLinked) + " 件"
		}
		parts = append(parts, s)
	}
	if len(m.OnlyInField) > 0 {
		parts = append(parts, "PR 欄だけ "+shortPulls(m.OnlyInField))
	}
	return "! PR 欄と食い違い: " + strings.Join(parts, " / ")
}

// shortPulls are pull requests' URLs as "owner/repo#12" joined by spaces (a URL that is not
// one of a pull request is shown on one line, without control characters).
func shortPulls(urls []string) string {
	out := make([]string, 0, len(urls))
	for _, u := range urls {
		if keys, _ := pullreq.ParseField(u); len(keys) == 1 {
			out = append(out, keys[0].Repo+"#"+strconv.Itoa(keys[0].Number))
			continue
		}
		out = append(out, Line(termsafe.String(u)))
	}
	return strings.Join(out, " ")
}

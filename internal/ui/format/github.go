package format

import (
	"time"

	"github.com/amasok/asagao/internal/domain/pullreq"
	"github.com/amasok/asagao/internal/readmodel"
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
		ago = pullreq.Ago(at, now) + "の情報"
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
	return "GitHub · " + pullreq.Ago(at, now), true
}

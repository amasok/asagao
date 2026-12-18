package app

import (
	"strings"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/termsafe"
)

// The checks of where the TUI starts or is asked to open (Issue #281 design.md 1.3, #297
// design-socket.md 2.4, design.md 4 章): asagao --project, --view and --task, asagao open,
// MCP's open_in_tui and the TUI that receives them check the same form here. The value
// given is never put in the error, only which argument it is.
var (
	tStartEmpty   = i18n.New("--%s が空です", "--%s is empty")
	tStartLong    = i18n.New("--%s が長すぎます (%d バイトまで)", "--%s is too long (%d bytes at most)")
	tStartChars   = i18n.New("--%s に使えない文字があります", "--%s has characters that cannot be used")
	tStartTaskArg = i18n.New("--task には gid か desk:… か gh:PVTI_… か Asana のタスクの URL を書いてください (名前で探すには、開いてから / で検索します)",
		"--task takes a gid, desk:…, gh:PVTI_… or the URL of an Asana task (to find one by its name, search with / once it is open)")
	tStartTaskLocal = i18n.New("--task の local:…・gh:new:… は送ると変わる仮の gid です。送ったあとの gid を書いてください",
		"--task's local:… or gh:new:… is a temporary gid that changes once it is sent: give the gid it has after it was sent")
	tStartViewAlone = i18n.New("--view には --project か --task を付けてください (ビューはプロジェクトごとにあります)",
		"--view needs --project or --task (views belong to a project)")
)

// StartArgMax is the most bytes a project, a view and a task to start at take.
const StartArgMax = 256

// CheckStartAt checks the form of where to start (or open): what it names is looked for
// in the TUI. A value of only spaces is empty; each is at most StartArgMax bytes, with no
// control characters, line breaks nor tabs; the task is a gid, desk:… or gh:PVTI_… (an
// Asana URL is made a gid by the caller), not a temporary local:… or gh:new:…; a view
// needs a project or a task. Values are checked as they are, not trimmed: the caller
// trims them.
func CheckStartAt(project, view, task string) error {
	for _, f := range []struct{ name, v string }{{"project", project}, {"view", view}, {"task", task}} {
		switch {
		case f.v == "":
		case strings.TrimSpace(f.v) == "":
			return i18n.Errorf(tStartEmpty, f.name)
		case len(f.v) > StartArgMax:
			return i18n.Errorf(tStartLong, f.name, StartArgMax)
		case !termsafe.Safe(f.v) || strings.ContainsAny(f.v, "\n\r\t"):
			return i18n.Errorf(tStartChars, f.name)
		}
	}
	t := strings.TrimSpace(task)
	switch {
	case t == "":
	case gid.IsLocal(t) || gid.IsGitHubNew(t):
		return i18n.Errorf(tStartTaskLocal)
	case !gid.IsServer(t) && !LocalOnly(t) && !IsGitHubItemID(t):
		return i18n.Errorf(tStartTaskArg)
	}
	if strings.TrimSpace(view) != "" && strings.TrimSpace(project) == "" && t == "" {
		return i18n.Errorf(tStartViewAlone)
	}
	return nil
}

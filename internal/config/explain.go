package config

import (
	"strings"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// The most [explain] command may hold: words, and bytes of one word.
const (
	maxExplainWords    = 32
	maxExplainWordSize = 1024
)

// explainGID is what [explain] command has replaced by the task's gid.
const explainGID = "{gid}"

// validateExplain checks [explain] (Issue #445, explain-command design.md 3 章): a command
// that is argv (not empty, not too long, no NUL, the first word a bare name, an absolute
// path or ~/…), with {gid} somewhere in its arguments and not in its first word. A command
// left out (nil) is fine: there is none.
func validateExplain(e settings.ExplainConfig) error {
	argv := e.Command
	if argv == nil {
		return nil
	}
	if len(argv) > maxExplainWords {
		return i18n.Errorf(tExplainTooLong, maxExplainWords, maxExplainWordSize)
	}
	for _, a := range argv {
		if len(a) > maxExplainWordSize {
			return i18n.Errorf(tExplainTooLong, maxExplainWords, maxExplainWordSize)
		}
	}
	if err := validateArgv("explain.command", argv); err != nil {
		return err
	}
	if strings.Contains(argv[0], explainGID) {
		return i18n.Errorf(tExplainGIDFirst)
	}
	for _, a := range argv[1:] {
		if strings.Contains(a, explainGID) {
			return nil
		}
	}
	return i18n.Errorf(tExplainNoGID)
}

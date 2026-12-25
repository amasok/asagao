package wire

import (
	"github.com/amasok/asagao/internal/explain"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// Explainer is the command of [explain] in cfg (Issue #445): nil, without an error, when
// there is none. It refuses a command set in a config.toml someone else can write
// (cfg.ExplainRefused), saying why. The command is decided by the settings only, read once
// when asagao starts.
func Explainer(cfg settings.Config) (*explain.Runner, error) {
	if cfg.ExplainRefused != "" {
		// the one reason config sets, said in the language of whoever shows it
		return nil, i18n.Errorf(tExplainRefused)
	}
	if len(cfg.Explain.Command) == 0 {
		return nil, nil
	}
	argv := cfg.Explain.ExpandedCommand()
	if len(argv) == 0 {
		return nil, i18n.Errorf(tExplainNoHome)
	}
	return explain.New(argv), nil
}

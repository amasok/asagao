package wire

import (
	"github.com/amasok/asagao/internal/agentask"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/xdg"
)

// ErrNoAgent is a question asked without [agent] in the settings.
var ErrNoAgent = i18n.Errorf(tNoAgent)

// Asker is the agent of [agent] in cfg (Issue #173): its command, run for each question,
// or its shared folder (exchange_dir), checked as asagao mcp --out-dir for each question.
// It refuses when there is none, and when a command is set in a config.toml someone else
// can write (cfg.AgentRefused). With requireApproval, the command is run with
// ASAGAO_REQUIRE_APPROVAL=1 (Issue #250); the shared folder runs nothing, so it cannot be
// handed there.
func Asker(cfg settings.Config, requireApproval bool) (agentask.Asker, error) {
	if cfg.AgentRefused != "" {
		// the one reason config sets, said in the language of whoever shows it
		return nil, i18n.Errorf(tAgentRefused)
	}
	a := cfg.Agent
	if len(a.Command) > 0 {
		argv := a.ExpandedCommand()
		if len(argv) == 0 {
			return nil, i18n.Errorf(tCommandNoHome)
		}
		return agentask.NewCommand(argv, a.TimeoutDuration(), requireApproval), nil
	}
	if a.ExchangeDir != "" {
		dir := a.ExpandedExchangeDir()
		if dir == "" {
			return nil, i18n.Errorf(tExchangeNoHome)
		}
		// checked for each question: the folder may be changed while asagao runs
		open := func() (*privfile.Dir, error) { return privfile.OpenDirAs(dir, xdg.OwnDirs(), exchangeDir) }
		return agentask.NewFolder(open, a.TimeoutDuration()), nil
	}
	return nil, ErrNoAgent
}

// exchangeDir is how the errors of the folder's checks call [agent] exchange_dir.
var exchangeDir = privfile.Called{
	Name:   tExchangeDirName,
	Advice: tExchangeDirAdvice,
}

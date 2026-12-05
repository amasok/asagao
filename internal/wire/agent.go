package wire

import (
	"errors"

	"github.com/amasok/asagao/internal/agentask"
	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/xdg"
)

// ErrNoAgent is a question asked without [agent] in the settings.
var ErrNoAgent = errors.New("[agent] がありません。設定ファイルに command を書いてください (docs/agents.md)")

// Asker is the agent of [agent] in cfg (Issue #173): its command, run for each question,
// or its shared folder (exchange_dir), checked as asagao mcp --out-dir for each question.
// It refuses when there is none, and when a command is set in a config.toml someone else
// can write (cfg.AgentRefused).
func Asker(cfg settings.Config) (agentask.Asker, error) {
	if cfg.AgentRefused != "" {
		return nil, errors.New(cfg.AgentRefused)
	}
	a := cfg.Agent
	if len(a.Command) > 0 {
		argv := a.ExpandedCommand()
		if len(argv) == 0 {
			return nil, errors.New("[agent] command の ~/ を展開できません (ホームフォルダが分かりません)")
		}
		return agentask.NewCommand(argv, a.TimeoutDuration()), nil
	}
	if a.ExchangeDir != "" {
		dir := a.ExpandedExchangeDir()
		if dir == "" {
			return nil, errors.New("[agent] exchange_dir の ~/ を展開できません (ホームフォルダが分かりません)")
		}
		// checked for each question: the folder may be changed while asagao runs
		open := func() (*privfile.Dir, error) { return privfile.OpenDirAs(dir, xdg.OwnDirs(), exchangeDir) }
		return agentask.NewFolder(open, a.TimeoutDuration()), nil
	}
	return nil, ErrNoAgent
}

// exchangeDir is how the errors of the folder's checks call [agent] exchange_dir.
var exchangeDir = privfile.Called{
	Name:   "[agent] exchange_dir のフォルダ",
	Advice: "受け渡し専用のフォルダを作って exchange_dir に書いてください",
}

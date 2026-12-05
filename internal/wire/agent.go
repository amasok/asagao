package wire

import (
	"errors"

	"github.com/amasok/asagao/internal/agentask"
	"github.com/amasok/asagao/internal/settings"
)

// ErrNoAgent is a question asked without [agent] in the settings.
var ErrNoAgent = errors.New("[agent] がありません。設定ファイルに command を書いてください (docs/agents.md)")

// Asker is the agent of [agent] in cfg (Issue #173): its command, run for each question.
// It refuses when there is none, when config.toml can be written by someone else
// (cfg.AgentRefused), and, for now, for the shared folder (exchange_dir, 段 2).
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
		return nil, errors.New("[agent] exchange_dir (共有フォルダでの受け渡し) は、まだ使えません")
	}
	return nil, ErrNoAgent
}

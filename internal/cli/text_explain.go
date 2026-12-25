package cli

import "github.com/amasok/asagao/internal/i18n"

// The texts of asagao explain (explain.go; Issue #445, explain-command design.md 1.3 章).
var (
	tExplainAgentEnv = i18n.New("asagao explain は、エージェントからは動かせません (%s が入っています)", "asagao explain cannot be run by an agent (%s is set)")
	tExplainAgent    = i18n.New("asagao explain は、エージェントからは動かせません", "asagao explain cannot be run by an agent")
	tExplainNone     = i18n.New("config.toml に [explain] command がありません", "there is no [explain] command in config.toml")
	tExplainFailed   = i18n.New("説明を開けません: %w", "the explanation cannot be opened: %w")
	tExplainStill    = i18n.New("説明のコマンドがまだ動いています (止めません)", "the explain command is still running (it is not stopped)")
)

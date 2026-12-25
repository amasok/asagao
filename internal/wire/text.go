package wire

import "github.com/amasok/asagao/internal/i18n"

// The errors of putting [agent] together and the notice of opening the store, in both
// languages (Issue #184).
var (
	tNoAgent           = i18n.New("[agent] がありません。設定ファイルに command を書いてください (docs/agents.md)", "there is no [agent]: write its command in the settings file (docs/agents.md)")
	tAgentRefused      = i18n.New("設定ファイル (またはその置き場所) をほかの人が書けるので [agent] command を使いません", "others can write the settings file (or where it is), so [agent] command is not used")
	tCommandNoHome     = i18n.New("[agent] command の ~/ を展開できません (ホームフォルダが分かりません)", "the ~/ of [agent] command cannot be expanded (the home folder is not known)")
	tExchangeNoHome    = i18n.New("[agent] exchange_dir の ~/ を展開できません (ホームフォルダが分かりません)", "the ~/ of [agent] exchange_dir cannot be expanded (the home folder is not known)")
	tExchangeDirName   = i18n.New("[agent] exchange_dir のフォルダ", "the [agent] exchange_dir folder")
	tExchangeDirAdvice = i18n.New("受け渡し専用のフォルダを作って exchange_dir に書いてください", "make a folder only for the exchange and write it in exchange_dir")

	// [explain] (Issue #445)
	tExplainRefused = i18n.New("設定ファイル (またはその置き場所) をほかの人が書けるので [explain] command を使いません", "others can write the settings file (or where it is), so [explain] command is not used")
	tExplainNoHome  = i18n.New("[explain] command の ~/ を展開できません (ホームフォルダが分かりません)", "the ~/ of [explain] command cannot be expanded (the home folder is not known)")

	tNotice = i18n.New("注意: %s", "Note: %s")
)

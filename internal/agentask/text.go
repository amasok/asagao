package agentask

import (
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// The errors of asking the agent, in both languages (Issue #184).
var (
	tMinutes = i18n.NewN("%d 分", "%d minute", "%d minutes")
	tSeconds = i18n.NewN("%d 秒", "%d second", "%d seconds")

	tStopped        = i18n.New("質問を止めました: %w", "the question was stopped: %w")
	tNotRegular     = i18n.New("答えのファイルがふつうのファイルではありません (シンボリックリンクなどは読みません)", "the answer file is not a regular file (symbolic links and the like are not read)")
	tEmpty          = i18n.New("答えが空でした", "the answer was empty")
	tFolderRead     = i18n.New("共有フォルダを読めません: %w", "the shared folder cannot be read: %w")
	tFolderFull     = i18n.New("共有フォルダに質問と答えのファイルが %d 個あるため、質問を書きません。受け手が動いているか確かめてください (1 時間より古いものは、次に質問するときに消えます)", "the shared folder has %d question and answer files, so no question is written; check that the receiver is running (those older than an hour are removed at the next question)")
	tFolderWrite    = i18n.New("共有フォルダに質問を書けません: %w", "the question cannot be written to the shared folder: %w")
	tFolderTimeout  = i18n.New("%s で答えが返りませんでした (共有フォルダの受け手が動いているか確かめてください)", "no answer came in %s (check that the receiver of the shared folder is running)")
	tAnswerRead     = i18n.New("答えのファイルを読めません: %w", "the answer file cannot be read: %w")
	tCommandEmpty   = i18n.New("[agent] command が空です", "[agent] command is empty")
	tCommandMissing = i18n.New("%s が見つかりません", "%s is not found")
	tCommandStart   = i18n.New("%s を動かせません: %w", "%s cannot be run: %w")
	tCommandTimeout = i18n.New("%s で答えが返りませんでした", "no answer came in %s")
	tFailed         = i18n.New("%s が失敗しました: %w", "%s failed: %w")
	tFailedSignal   = i18n.New("%s がシグナルで止まりました", "%s was stopped by a signal")
	tFailedCode     = i18n.New("%s が失敗しました (終わりの状態 %d)", "%s failed (exit status %d)")
	tFailedSbx125   = i18n.New("%s が失敗しました (終わりの状態 %d)。sbx が動かせませんでした (sandbox がない、など)", "%s failed (exit status %d): sbx could not run it (no sandbox, or the like)")
	tFailedSbx127   = i18n.New("%s が失敗しました (終わりの状態 %d)。sandbox の中にそのコマンドがありません", "%s failed (exit status %d): the command is not in the sandbox")
	tUnsupportedOS  = i18n.New("この OS では [agent] command は使えません", "[agent] command is not available on this OS")
)

// span is a duration as the errors say it ("5 分", "5 minutes"): an error only so that it
// is written in the language of the error it is put in.
type span time.Duration

func (d span) Error() string { return d.Localize(i18n.Default()) }

func (d span) Localize(l i18n.Lang) string {
	t := time.Duration(d)
	switch {
	case t >= time.Minute && t%time.Minute == 0:
		n := int(t / time.Minute)
		return tMinutes.N(l, n, n)
	case t%time.Second == 0:
		n := int(t / time.Second)
		return tSeconds.N(l, n, n)
	}
	return t.String()
}

// failedError is a command that ended other than with 0: what happened (head), and the
// last lines of its standard error (data, as they are).
type failedError struct {
	head   error
	stderr string
}

func (e *failedError) Error() string { return e.Localize(i18n.Default()) }

func (e *failedError) Localize(l i18n.Lang) string {
	s := i18n.Message(l, e.head)
	if e.stderr != "" {
		s += "\n" + e.stderr
	}
	return s
}

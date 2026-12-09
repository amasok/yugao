package agentask

import (
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// The errors of asking the agent in both languages (Issue #46). What the agent's command
// prints (its standard error) is not translated.
var (
	tStopped     = i18n.New("質問を止めました: %w", "the question was stopped: %w")
	tNoAnswerIn  = i18n.New("%s で答えが返りませんでした", "no answer came in %s")
	tEmpty       = i18n.New("答えが空でした", "the answer was empty")
	tMinutes     = i18n.NewN("%d 分", "%d minute", "%d minutes")
	tSeconds     = i18n.NewN("%d 秒", "%d second", "%d seconds")
	tUnsupported = i18n.New("この OS では [agent] command は使えません", "[agent] command cannot be used on this OS")

	// folder.go
	tNotRegular     = i18n.New("答えのファイルがふつうのファイルではありません (シンボリックリンクなどは読みません)", "the answer file is not a regular file (symbolic links and such are not read)")
	tDirUnreadable  = i18n.New("共有フォルダを読めません: %w", "cannot read the shared folder: %w")
	tTooManyFiles   = i18n.New("共有フォルダに質問と答えのファイルが %d 個あるため、質問を書きません。受け手が動いているか確かめてください (1 時間より古いものは、次に質問するときに消えます)", "the shared folder has %d question and answer files, so the question is not written; check that the receiver is running (those older than an hour are removed at the next question)")
	tNotWritten     = i18n.New("共有フォルダに質問を書けません: %w", "cannot write the question in the shared folder: %w")
	tNoAnswerFolder = i18n.New("%s で答えが返りませんでした (共有フォルダの受け手が動いているか確かめてください)", "no answer came in %s (check that the receiver of the shared folder is running)")
	tAnswerUnread   = i18n.New("答えのファイルを読めません: %w", "cannot read the answer file: %w")

	// command_unix.go
	tEmptyCommand = i18n.New("[agent] command が空です", "[agent] command is empty")
	tNotFound     = i18n.New("%s が見つかりません", "%s is not found")
	tNotStarted   = i18n.New("%s を動かせません: %s", "cannot run %s: %s")
	tFailedErr    = i18n.New("%s が失敗しました: %s", "%s failed: %s")
	tSignaled     = i18n.New("%s がシグナルで止まりました", "%s was stopped by a signal")
	tFailedCode   = i18n.New("%s が失敗しました (終わりの状態 %d)", "%s failed (exit status %d)")
	tSbxNoRun     = i18n.New("%s。sbx が動かせませんでした (sandbox がない、など)", "%s; sbx could not run (no sandbox, for one)")
	tSbxNoCommand = i18n.New("%s。sandbox の中にそのコマンドがありません", "%s; the command is not in the sandbox")
	tWithStderr   = i18n.New("%s\n%s", "%s\n%s")
)

// duration is a time as an error says it ("5 分", "30 秒"): an error so that an error of a
// pair writes it in the language of whoever shows it.
type duration time.Duration

func (d duration) Error() string { return d.Localize(i18n.Default()) }

// Localize writes d in l (i18n.Localizer).
func (d duration) Localize(l i18n.Lang) string {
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

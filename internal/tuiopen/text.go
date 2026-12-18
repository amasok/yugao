package tuiopen

import "github.com/amasok/yugao/internal/i18n"

// The texts of `yugao tui --name` and `yugao tui open` (cmd/yugao, design.md 5 章 and
// design-tui.md 7 章), kept here so that their pairs are checked (archtest/texts_test.go).
var (
	TextBadName = i18n.New("--name の形が違います: %s ([A-Za-z0-9._-] を 1〜64 字)",
		"--name is not of the form: %s ([A-Za-z0-9._-], 1 to 64 of them)")
	TextNameTaken      = i18n.New("名前 %s の yugao tui はもう動いています (pid %d)", "a yugao tui named %s runs already (pid %d)")
	TextNameTakenNoPID = i18n.New("名前 %s の yugao tui はもう動いています", "a yugao tui named %s runs already")
	TextNoSocket       = i18n.New("名前 %s の yugao tui の、外から開く口を作れません: %s",
		"cannot make the socket of the yugao tui named %s: %s")
	TextNameOneRepo = i18n.New("この場所では TUI が 1 つのリポジトリの画面で開くので、--name は使えません",
		"the TUI opens on one repository's screen here, which takes no --name")

	TextOpened    = i18n.New("yugao tui (%s) に開きました", "opened in yugao tui (%s)")
	TextDelivered = i18n.New("yugao tui (%s) に届けました。TUI で移るかを聞きます",
		"given to yugao tui (%s): the TUI asks whether to go there")
	TextRefused      = i18n.New("yugao tui (%s) が断りました: %s", "yugao tui (%s) refused: %s")
	TextNotAnswering = i18n.New("名前 %s の yugao tui が答えません", "the yugao tui named %s does not answer")
	TextNoNamed      = i18n.New("名前 %s の yugao tui は動いていません", "no yugao tui named %s runs")
	TextNone         = i18n.New("動いている yugao tui がありません", "no yugao tui runs")
	TextOff          = i18n.New("動いている yugao tui は外から開くのを断っています ([ui] remote_open = false)",
		"the running yugao tui take no places from outside ([ui] remote_open = false)")
	TextNameAndTo = i18n.New("--name と --to は一緒に使えません", "--name and --to cannot be used together")
	TextListArgs  = i18n.New("--list は開く先・--name・--to・--approval と一緒に使えません",
		"--list cannot be used with a place, --name, --to or --approval")
	TextNoTarget = i18n.New("開く先を 1 つ渡してください (<owner/name>:<変更>・<owner/name>#<番号>)",
		"give one place to open (<owner/name>:<change>, <owner/name>#<number>)")
	TextBadTo    = i18n.New("--to は pid (正の数) です", "--to is a pid (a positive number)")
	TextFailed   = i18n.New("yugao tui とやりとりできませんでした: %s", "could not talk with yugao tui: %s")
	TextListHead = i18n.New("名前\tpid\t範囲\tフォルダ\t最後の操作", "NAME\tPID\tSCOPE\tFOLDER\tLAST USED")
)

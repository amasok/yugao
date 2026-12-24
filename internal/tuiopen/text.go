package tuiopen

import "github.com/amasok/yugao/internal/i18n"

// The texts of `yugao tui --lane` and `yugao tui open` (cmd/yugao, design.md 5 章 and
// design-tui.md 7 章, approval-lane design-rename.md), kept here so that their pairs are
// checked (archtest/texts_test.go).
var (
	TextLaneTaken      = i18n.New("レーン %s の yugao tui はもう動いています (pid %d)", "a yugao tui of the lane %s runs already (pid %d)")
	TextLaneTakenNoPID = i18n.New("レーン %s の yugao tui はもう動いています", "a yugao tui of the lane %s runs already")
	TextNoSocket       = i18n.New("レーン %s の yugao tui の、外から開く口を作れません: %s",
		"cannot make the socket of the yugao tui of the lane %s: %s")
	TextLaneOneRepo = i18n.New("この場所では TUI が 1 つのリポジトリの画面で開くので、--lane は使えません",
		"the TUI opens on one repository's screen here, which takes no --lane")

	TextOpened    = i18n.New("yugao tui (%s) に開きました", "opened in yugao tui (%s)")
	TextDelivered = i18n.New("yugao tui (%s) に届けました。TUI で移るかを聞きます",
		"given to yugao tui (%s): the TUI asks whether to go there")
	TextOpenedApprovals = i18n.New("yugao tui (%s) の承認待ちを開きました", "opened the approvals in yugao tui (%s)")
	TextRefused         = i18n.New("yugao tui (%s) が断りました: %s", "yugao tui (%s) refused: %s")
	TextNotAnswering    = i18n.New("レーン %s の yugao tui が答えません", "the yugao tui of the lane %s does not answer")
	TextNoLane          = i18n.New("レーン %s の yugao tui は動いていません", "no yugao tui of the lane %s runs")
	TextNone            = i18n.New("動いている yugao tui がありません", "no yugao tui runs")
	TextOff             = i18n.New("動いている yugao tui は外から開くのを断っています ([ui] remote_open = false)",
		"the running yugao tui take no places from outside ([ui] remote_open = false)")
	TextLaneAndTo = i18n.New("--lane と --to は一緒に使えません", "--lane and --to cannot be used together")
	TextListArgs  = i18n.New("--list は開く先・--lane・--to・--approval・--approvals・--tab と一緒に使えません",
		"--list cannot be used with a place, --lane, --to, --approval, --approvals or --tab")
	// --tab (agent-watch design-status.md 12 章).
	TextBadTab  = i18n.New("--tab は agent だけです", "--tab takes agent only")
	TextTabWith = i18n.New("--tab は開く先とだけ使えます (--approval・--approvals・--approvals-lane とは使えません)",
		"--tab goes with a place to open only (not with --approval, --approvals or --approvals-lane)")
	TextOldTUI = i18n.New("yugao tui (%s) は --tab を知りません (古い版)。yugao tui を始め直してください",
		"yugao tui (%s) does not know --tab (an older version): start yugao tui again")
	TextNoTarget = i18n.New("開く先を 1 つ渡してください (<owner/name>:<変更>・<owner/name>#<番号>・--approvals)",
		"give one place to open (<owner/name>:<change>, <owner/name>#<number>, --approvals)")
	TextApprovalsAndTarget = i18n.New("--approvals・--approvals-lane は開く先・--approval と一緒に使えません",
		"--approvals and --approvals-lane cannot be used with a place to open or --approval")
	TextBadApprovalsLane = i18n.New("--approvals-lane の形が違います: %s (英数字で始まり、英数字と - _ . の 64 字まで)",
		"--approvals-lane is not of the form: %s (a letter or digit first, then letters, digits and - _ . up to 64 characters)")
	TextBadTo  = i18n.New("--to は pid (正の数) です", "--to is a pid (a positive number)")
	TextFailed = i18n.New("yugao tui とやりとりできませんでした: %s", "could not talk with yugao tui: %s")
	// `yugao tui quit` (openspec/changes/archive/2026-12-24-tui-quit design.md 1.3).
	TextQuitClosed  = i18n.New("yugao tui (%s) を閉じました", "closed yugao tui (%s)")
	TextQuitWriting = i18n.New("yugao tui (%s) は、書きかけか確認の途中のものがあるので閉じませんでした",
		"did not close yugao tui (%s): something is being written or confirmed in it")
	TextQuitBusy = i18n.New("yugao tui (%s) は、送信・取り込み・書き込みなどの途中なので閉じませんでした",
		"did not close yugao tui (%s): it is sending, syncing or writing")
	TextQuitRecentInput = i18n.New("yugao tui (%s) は、2 秒以内に操作されたので閉じませんでした",
		"did not close yugao tui (%s): it was used within the last 2 seconds")
	TextQuitOff = i18n.New("yugao tui (%s) は、外からの頼みを断っています ([ui] remote_open = false)",
		"yugao tui (%s) takes nothing from outside ([ui] remote_open = false)")
	TextQuitNotAnswering = i18n.New("yugao tui (%s) が答えません。閉じたか分かりません",
		"yugao tui (%s) does not answer: whether it closed is not known")
	TextQuitOldTUI = i18n.New("yugao tui (%s) は古い版で、外から閉じられません。その画面で q を押して閉じてください",
		"yugao tui (%s) is an older version that cannot be closed from outside: press q in it")
	TextQuitAmbiguous = i18n.New("yugao tui が %d 個動いています。--lane か --to で選んでください",
		"%d yugao tui are running: choose one with --lane or --to")
	TextQuitKept    = i18n.New("yugao tui (%s) は閉じませんでした", "did not close yugao tui (%s)")
	TextQuitClosing = i18n.New("yugao tui (%s) は終わる途中ですが、まだ残っています",
		"yugao tui (%s) is closing but has not ended yet")
	TextQuitArgs = i18n.New("yugao tui quit は引数を取りません (--lane か --to で選びます)",
		"yugao tui quit takes no argument (choose with --lane or --to)")
	TextListHead = i18n.New("レーン\tpid\t範囲\tフォルダ\t最後の操作", "LANE\tPID\tSCOPE\tFOLDER\tLAST USED")
)

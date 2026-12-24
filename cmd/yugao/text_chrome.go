package main

import "github.com/amasok/yugao/internal/i18n"

// The words of `yugao chrome` (chrome.go) and its help.
var (
	tChromeNoTerminal = i18n.New("端末で動かしてください (Chrome に動かさせるものを、利用者が端末で確かめてからだけ変えます)",
		"run it on a terminal (what Chrome is made to run is changed only after you confirm it there)")
	tChromeRuns  = i18n.New("Chrome から、次の yugao と git を動かせるようにします:", "Chrome will be able to run this yugao and git:")
	tChromeGroup = i18n.New("   (グループが書き込める場所にあります)", "   (in a place the group may write)")
	tChromeGoOn  = i18n.New("続けますか (y/N) ", "Go on? (y/N) ")

	tChromeCancelled = i18n.New("やめました。何も変えていません", "cancelled; nothing was changed")
	tChromeChanged   = i18n.New("確かめている間に、動かすものか置く場所が変わりました。何も変えていません。もう一度動かしてください",
		"what would be run, or where it is put, changed while you were asked; nothing was changed. Run it again")
	tChromeInstalled = i18n.New(`置きました:
  拡張    %[1]s
  つなぎ  %[2]s
あと 1 回だけ、Chrome で:
  1. chrome://extensions を開き、「デベロッパー モード」を入れる
  2. 「パッケージ化されていない拡張機能を読み込む」で、上の拡張のフォルダを選ぶ
     (前に読み込んであれば、拡張の「再読み込み」を押す)
  3. 開いている GitHub のページを読み込み直す
`, `Put in place:
  extension  %[1]s
  host       %[2]s
Once, in Chrome:
  1. Open chrome://extensions and turn on "Developer mode"
  2. Choose the extension's folder above with "Load unpacked"
     (when it is loaded already, press the extension's "Reload")
  3. Reload the GitHub pages that are open
`)
	tChromeRemoves = i18n.New("yugao chrome install が置いたものを消します:", "To remove, what yugao chrome install put:")
	tChromeNone    = i18n.New("   ありません", "   not there")
	tChromeRemoved = i18n.New("消しました。質問と答えは yugao に残っています", "Removed. The questions and answers stay in yugao")
	tChromeTakeOut = i18n.New("Chrome の chrome://extensions の一覧からも、yugao の拡張を削除してください", "Remove the yugao extension from chrome://extensions in Chrome too")
)

var (
	hChrome          = help{hChromeShort, hChromeLong}
	hChromeInstall   = help{hChromeInstallShort, hChromeInstallLong}
	hChromeUninstall = help{hChromeUninstallShort, hChromeUninstallLong}
	hChromeHost      = help{hChromeHostShort, hChromeHostLong}
)

var (
	hChromeShort = i18n.New("Chrome の拡張とのつなぎを置く・外す", "Connect the Chrome extension, or take it away")
	hChromeLong  = i18n.New(`GitHub の PR のページから手元の agent に聞くための Chrome の拡張と、yugao とのつなぎを
置く (install)・外す (uninstall)。

Chrome は、拡張のために yugao を子プロセスとして動かします。ポートは開けません。拡張が
できるのは、登録したリポジトリの PR について、手元の agent と話すことだけです。承認も
GitHub への送り出しもできません。`,
		`Put in place (install) or take away (uninstall) the Chrome extension that asks your local
agent from GitHub's pull request pages, and its connection to yugao.

Chrome runs yugao as a child process for the extension; no port is opened. All the
extension can do is talk with your local agents about the pull requests of the
repositories you registered: it can neither approve nor send anything to GitHub.`)

	hChromeInstallShort = i18n.New("拡張とつなぎを置く (端末で確かめてから)", "Put the extension and its connection in place (after you confirm on a terminal)")
	hChromeInstallLong  = i18n.New(`Chrome の拡張のフォルダと、Chrome が yugao を動かすためのつなぎを置きます。もう一度
動かすと入れ替えます (yugao を新しくしたときも)。macOS と Linux の Google Chrome だけです。

Chrome に動かさせる yugao と git、今の端末で決まっている XDG_* を見せて、y を打ったとき
だけ書きます。ほかの人が書ける場所や、登録したリポジトリの中にあるものは断ります。

終了コード: 0 置いた・やめた、2 端末ではない、1 断った・失敗した。`,
		`Put the extension's folder, and what Chrome needs to run yugao, in place. Run it again to
replace them (after updating yugao too). Google Chrome on macOS and Linux only.

It shows the yugao and git Chrome will run and the XDG_* set in this terminal, and
writes only after you type y. Programs or places others may write, or inside a
registered repository, are refused.

Exit codes: 0 put in place or cancelled, 2 not a terminal, 1 refused or failed.`)

	hChromeUninstallShort = i18n.New("install が置いたものを消す (端末で確かめてから)", "Remove what install put in place (after you confirm on a terminal)")
	hChromeUninstallLong  = i18n.New(`yugao chrome install が置いた 3 つ (拡張のフォルダ、つなぎの 2 つのファイル) を消します。
yugao が置いた形ではないものがあれば、何も消しません。質問と答えは残ります。

終了コード: 0 消した・やめた、2 端末ではない、1 失敗した。`,
		`Remove the three things yugao chrome install put in place (the extension's folder and
the two files of the connection). When one is not of the form yugao puts, nothing is
removed. The questions and answers are kept.

Exit codes: 0 removed or cancelled, 2 not a terminal, 1 failed.`)

	hChromeHostShort = i18n.New("Chrome が拡張のために動かす (人は打たない)", "Run by Chrome for the extension (not typed by a person)")
	hChromeHostLong  = i18n.New("Chrome の Native Messaging の相手です。標準入出力で、決まった拡張とだけ話します。",
		"The host of Chrome's native messaging: it talks over the standard input and output with the one extension only.")
)

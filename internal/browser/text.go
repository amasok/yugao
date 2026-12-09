package browser

import "github.com/amasok/yugao/internal/i18n"

// The errors of opening the browser in both languages (Issue #46).
var (
	tNotHTTPS    = i18n.New("https 以外の URL は開きません: %q", "only https URLs are opened: %q")
	tNotLoopback = i18n.New("手元の yugao のページ (http://localhost:<port>/) 以外は開きません", "only the page of yugao on this machine (http://localhost:<port>/) is opened")
	tNoDisplay   = i18n.New("ブラウザを開ける環境ではありません（DISPLAY が未設定）", "no browser can be opened here (DISPLAY is not set)")
)

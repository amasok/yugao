package webui

import "github.com/amasok/yugao/internal/i18n"

// The texts of the guards (guard.go) and of the TUI's registration of a passkey
// (register.go): why a request was refused (the log, and what calls a registration
// off), and the registration's refusals and errors, in the language of the server (the
// TUI's for a registration).

// Why the guards refused a request.
var (
	tGuardHost         = i18n.New("Host が localhost:<port> ではありません", "the Host is not localhost:<port>")
	tGuardNoCookie     = i18n.New("cookie がありません", "no cookie")
	tGuardTokenForm    = i18n.New("トークンの形が違います", "not a token of the form")
	tGuardTokenExpired = i18n.New("トークンの期限が切れています", "the token has expired")
	tGuardTokenPath    = i18n.New("トークンのパスが違います", "the token is of another path")
	tGuardTokenWrong   = i18n.New("トークンが合いません", "the token does not match")
	tGuardTokenTwice   = i18n.New("トークンの 2 回目です", "the token is used a second time")
	tGuardCSRF         = i18n.New("CSRF のトークンが合いません", "the CSRF token does not match")
	tGuardOrigin       = i18n.New("Origin が合いません", "the Origin does not match")
	tGuardContentType  = i18n.New("Content-Type が application/json ではありません", "the Content-Type is not application/json")
	tGuardFetchSite    = i18n.New("Sec-Fetch-Site が same-origin ではありません", "Sec-Fetch-Site is not same-origin")
	tLogRefused        = i18n.New("%s: 断った要求 %s %s: %s", "%s: refused a request %s %s: %s")
	tJSONTrailing      = i18n.New("JSON のあとに続きがあります", "something follows the JSON")
)

// The registration (register.go).
var (
	// msgOver is what the page shows once the registration is over.
	msgOver          = i18n.New("この登録は終わっています。TUI に戻ってください", "this registration is over; go back to the TUI")
	tRegName         = i18n.New("yugao の登録", "yugao's registration")
	tRegPageClosed   = i18n.New("登録の画面を閉じました。登録しませんでした", "the registration's page was closed; nothing was registered")
	tLogRegInterrupt = i18n.New("yugao の登録: 割り込み: %s", "yugao's registration: broken in: %s")
	tRegOutOfOrder   = i18n.New("2 つ目の登録か、順番の違う要求です", "a second registration, or a request out of order")
	tRegBadBegin     = i18n.New("登録の要求の形が違います。登録しませんでした", "the registration's request is not of the form; nothing was registered")
	tRegBadCreate    = i18n.New("登録の応答の形が違います。登録しませんでした", "the registration's answer is not of the form; nothing was registered")
	tRegKnownKey     = i18n.New("この鍵は登録してあります。登録しませんでした", "this key is registered already; nothing was registered")
	tRegKnownKeyPage = i18n.New("この鍵は登録してあります", "this key is registered already")
	tRegNoSession    = i18n.New("session は使いません", "no session is used")
	tLogRegVerify    = i18n.New("yugao の登録: 鍵を確かめられません: %v", "yugao's registration: cannot check the key: %v")
	tRegVerify       = i18n.New("鍵を確かめられません (%w)。登録しませんでした", "cannot check the key (%w); nothing was registered")
	tRegVerifyPage   = i18n.New("鍵を確かめられませんでした。TUI に戻ってください", "could not check the key; go back to the TUI")
)

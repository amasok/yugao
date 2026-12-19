package webui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/localsock"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// The socket's exchange (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 2.3): one line of
// JSON asked, one line of JSON answered, then closed. Two operations only: url (a token
// of the path, its URL returned) and open (the web's process opens the URL itself; the
// caller gets whether it opened, never the URL).

const (
	// SocketOpURL asks for the URL of a path, with a one-time token (`--print-url`).
	SocketOpURL = "url"
	// SocketOpOpen asks the web's process to open a path in the user's browser.
	SocketOpOpen = "open"

	// maxSocketRequest is the most bytes of a request's line.
	maxSocketRequest = 1 << 10
	// maxSocketAnswer is the most bytes of an answer's line.
	maxSocketAnswer = 4 << 10
	// socketReadWait is how long the server waits for the request's line.
	socketReadWait = 2 * time.Second
	// socketCallsPerMinute is how many requests the server takes in a minute (all callers
	// together: callers of the same uid cannot be told apart).
	socketCallsPerMinute = 10
)

// The codes of a refusal: the sections' states (readmodel.Cross*・Web*) and these. They
// do not change with the language (a dashboard tells them apart).
const (
	CodeBadPath       = "bad_path"
	CodeBadRequest    = "bad_request"
	CodeNoChange      = "no_change"
	CodeBusy          = "busy"
	CodeNotRegistered = "not_registered"
	CodeNoBrowser     = "no_browser"
	CodeNotRunning    = "not_running"     // the opener's: no web answers on any socket
	CodeUnsafeSocket  = "unsafe_socket"   // the opener's: a folder or a socket did not check
	CodeUnsupported   = "unsupported"     // the opener's: no socket on this system
	CodeNoSocket      = "no_socket"       // the server's start: no socket could be made
	CodeBadAnswer     = "bad_answer"      // the opener's: the answer was not of the form
	CodeUnopened      = "cannot_open"     // a section that does not open, for no state known
	CodeSocketTooLong = "socket_too_long" // the server's: the socket's path is too long
	CodeOtherHome     = "other_home"      // the server's: the opener's HomeMark is not the web's
	CodeOldOpener     = "old_opener"      // the server's: the opener sent no HomeMark (an older yugao)
)

type socketRequest struct {
	V    int    `json:"v"`
	Op   string `json:"op"`
	Path string `json:"path"`
	// Home is the opener's HomeMark: the web answers only an opener of its own folders.
	Home string `json:"home,omitempty"`
}

// HomeMark is a mark of the folders of the tool's own files in e (xdg.OwnDirs: the
// settings, which list the registered repositories, the data and the cache), not the
// paths themselves: an opener asks only a web that runs with the same folders. A relative
// folder is made absolute from the working folder first (the started web runs elsewhere).
func HomeMark(e env.Env) string { return localsock.HomeMark(e) }

type socketAnswer struct {
	V       int    `json:"v"`
	URL     string `json:"url,omitempty"`
	Opened  bool   `json:"opened,omitempty"`
	Error   string `json:"error,omitempty"`
	Message string `json:"message,omitempty"`
}

// TextOpenLaneWithArg refuses web open's --lane beside a place to open (#221
// design-ui.md 3.2). It lives here, not in cmd/yugao, so archtest checks the pair.
var TextOpenLaneWithArg = i18n.New("--lane は開く先の引数と一緒に使えません",
	"--lane cannot be given with a place to open")

// The words of the codes: fixed ones only, no path.
var (
	tSockBadPath       = i18n.New("画面のパスの形が違います", "not the path of a screen")
	tSockBadRequest    = i18n.New("要求の形が違います", "not a request of the form")
	tSockNoChange      = i18n.New("その変更は承認を待っていません", "that change is not waiting for an approval")
	tSockBusy          = i18n.New("要求が多すぎます。1 分ほど待ってください", "too many requests; wait a minute")
	tSockNotRegistered = i18n.New("登録にないリポジトリです", "the repository is not registered")
	tSockNoBrowser     = i18n.New("ブラウザを開けません。yugao web open --print-url で URL を出して開いてください", "cannot open the browser; print the URL with yugao web open --print-url and open it")
	tSockNotRunning    = i18n.New("yugao web が動いていません", "yugao web is not running")
	tSockUnsafe        = i18n.New("yugao web のソケットを使えません (シンボリックリンク・ほかの利用者のもの・0700 でない)", "cannot use yugao web's socket (a symbolic link, another user's, or not 0700)")
	tSockUnsupported   = i18n.New("このシステムでは使えません。yugao web --print-url を使ってください", "not available on this system; use yugao web --print-url")
	tSockNoSocket      = i18n.New("yugao web のソケットを作れません", "cannot make yugao web's socket")
	tSockBadAnswer     = i18n.New("yugao web の答えの形が違います", "yugao web's answer is not of the form")
	tSockUnopened      = i18n.New("そのリポジトリを開けません", "cannot open that repository")
	tSockTooLong       = i18n.New("ソケットのパスが長すぎます", "the socket's path is too long")
	tSockHeld          = i18n.New("そのリポジトリは、ほかの yugao web が開いています。その yugao web の画面で開いてください", "another yugao web has that repository open; open it in that yugao web's page")
	tSockLimit         = i18n.New("同時に開けるのは 20 リポジトリまでです", "at most 20 repositories may be open at once")
	tSockOlder         = i18n.New("store の版が古いです。TUI で開いて移してください", "the store is of an older version; open it in the TUI to migrate it")
	tSockNewer         = i18n.New("この yugao より新しい store です", "the store is newer than this yugao")
	tSockNoMeta        = i18n.New("GitHub の名前がまだありません。TUI で開いてください", "no GitHub name yet; open it in the TUI")
	tSockBare          = i18n.New("bare の形は、まだ web で開けません。TUI で開いてください", "a bare form cannot be opened in the web yet; open it in the TUI")
	tSockOtherHome     = i18n.New("動いている yugao web は、ほかの設定フォルダ (XDG_CONFIG_HOME など) で起動されたものなので使いません。その yugao web を止めてから (前で動かしたものは ctrl+c、裏で起こされた yugao web --serve はそのプロセスを止める。15 分なにもしなければ止まります)、もう一度試してください", "the running yugao web was started with other settings folders (XDG_CONFIG_HOME and the like), so it is not used; stop that yugao web (ctrl+c where it runs, or stop the process of yugao web --serve started in the background; it stops after 15 minutes unused) and try again")
	tSockOldOpener     = i18n.New("呼び手の yugao (yugao mcp など) が古いです。起動し直してください", "the calling yugao (yugao mcp or the like) is older; start it again")
	tSockState         = i18n.New("そのリポジトリを開けません (%s)", "cannot open that repository (%s)")
)

var codeTexts = map[string]i18n.Text{
	CodeBadPath: tSockBadPath, CodeBadRequest: tSockBadRequest, CodeNoChange: tSockNoChange, CodeBusy: tSockBusy,
	CodeNotRegistered: tSockNotRegistered, CodeNoBrowser: tSockNoBrowser, CodeNotRunning: tSockNotRunning,
	CodeUnsafeSocket: tSockUnsafe, CodeUnsupported: tSockUnsupported, CodeNoSocket: tSockNoSocket,
	CodeBadAnswer: tSockBadAnswer, CodeUnopened: tSockUnopened, CodeSocketTooLong: tSockTooLong, CodeOtherHome: tSockOtherHome,
	CodeOldOpener:     tSockOldOpener,
	readmodel.WebHeld: tSockHeld, readmodel.WebLimit: tSockLimit, readmodel.CrossOlder: tSockOlder,
	readmodel.CrossNewer: tSockNewer, readmodel.WebNoMeta: tSockNoMeta, readmodel.WebBare: tSockBare,
}

// codeMessage is the fixed words of a code in l.
func codeMessage(l i18n.Lang, code string) string {
	if t, ok := codeTexts[code]; ok {
		return t.In(l)
	}
	return tSockState.F(l, code)
}

// SocketError is a refusal of the socket's exchange: its code and its words.
type SocketError struct {
	Code    string
	Message string
}

func (e *SocketError) Error() string { return e.Code + ": " + e.Message }

// socketError is the error of code with its fixed words in l.
func socketError(l i18n.Lang, code string) *SocketError {
	return &SocketError{Code: code, Message: codeMessage(l, code)}
}

// ErrorCode is err's code: a SocketError's, else "".
func ErrorCode(err error) string {
	var se *SocketError
	if errors.As(err, &se) {
		return se.Code
	}
	return ""
}

// answerError is an answer's refusal as the caller gets it: the code a word of [a-z_]
// and the words made safe and cut (the server is the user's own, but it is another
// process).
func answerError(code, msg string) *SocketError {
	ok := code != "" && len(code) <= 32 && !strings.ContainsFunc(code, func(r rune) bool { return (r < 'a' || r > 'z') && r != '_' })
	if !ok {
		code = CodeBadAnswer
	}
	return &SocketError{Code: code, Message: textfit.Clip(textfit.OneLine(termsafe.String(msg)), 200)}
}

// allowSocket counts a request of the socket: false past socketCallsPerMinute in the
// last minute.
func (s *Server) allowSocket() bool {
	s.sockMu.Lock()
	defer s.sockMu.Unlock()
	now := s.opt.Now()
	s.sockCalls = slices.DeleteFunc(s.sockCalls, func(t time.Time) bool { d := now.Sub(t); return d >= time.Minute || d < 0 })
	if len(s.sockCalls) >= socketCallsPerMinute {
		return false
	}
	s.sockCalls = append(s.sockCalls, now)
	return true
}

// SocketRequest does one request of the socket (design-open.md 2.3): the path checked as
// every reader checks it, its section opened, its change looked for among the approvals
// waiting, then a token made. url gets the URL; open has the web's process open it and
// gets "". A refusal is a *SocketError.
func (s *Server) SocketRequest(ctx context.Context, op, path string) (string, error) {
	l := s.opt.Lang
	if op != SocketOpURL && op != SocketOpOpen {
		return "", socketError(l, CodeBadRequest)
	}
	if !s.allowSocket() {
		return "", socketError(l, CodeBusy)
	}
	if !tokenPath(path) {
		return "", socketError(l, CodeBadPath)
	}
	switch {
	case lanePath(path):
		// The list narrowed to a lane (#221 design-ui.md 3.2): no section to open, only
		// the token. The web of one repository refuses it (its list is that one).
		if !s.cross {
			return "", socketError(l, CodeNotRegistered)
		}
	case path != "/":
		if code := s.openFor(ctx, path); code != "" {
			return "", socketError(l, code)
		}
	}
	tok, err := s.IssueToken(path)
	if err != nil {
		return "", socketError(l, CodeBadPath)
	}
	u := s.origin + path + "?t=" + tok
	if op == SocketOpURL {
		return u, nil
	}
	if s.opt.OpenURL == nil {
		return "", socketError(l, CodeNoBrowser)
	}
	if err := s.opt.OpenURL(u); err != nil {
		s.logf("yugao web: ブラウザを開けません: %v", err)
		return "", socketError(l, CodeNoBrowser)
	}
	return "", nil
}

// openFor opens the section of a screen's path and looks for its change among the
// approvals waiting: "" when it is there, else the code of why not.
func (s *Server) openFor(ctx context.Context, path string) string {
	scope, change, err := readmodel.ParseWebPath(path)
	if err != nil {
		return CodeBadPath
	}
	if !s.cross {
		return CodeNotRegistered // the `yugao web` of one repository has no socket
	}
	if err := s.readSections(ctx); err != nil {
		s.logf("yugao web: 一覧を読めません: %v", err)
		return CodeUnopened
	}
	s.mu.Lock()
	sec := s.sectionOf(scope)
	var regScope, status string
	opened := false
	if sec != nil {
		regScope, status, opened = sec.scope, sec.status, sec.open()
	}
	s.mu.Unlock()
	if sec == nil {
		return CodeNotRegistered
	}
	if !opened {
		if status != readmodel.CrossOK && !keepsStatus(status) {
			return status
		}
		if err := s.openSection(ctx, regScope); err != nil {
			s.mu.Lock()
			defer s.mu.Unlock()
			if sec := s.sectionOf(regScope); sec != nil && sec.status != readmodel.CrossOK {
				return sec.status
			}
			return CodeUnopened
		}
	}
	if _, err := s.build(ctx, false); err != nil {
		s.logf("yugao web: 画面を作れません: %v", err)
		return CodeUnopened
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sec = s.sectionOf(regScope)
	if sec == nil || !sec.open() || sec.set == nil {
		if sec != nil && sec.status != readmodel.CrossOK {
			return sec.status
		}
		return CodeUnopened
	}
	if sec.set.more > 0 || slices.Contains(sec.set.notYourTurn, change) {
		return ""
	}
	for _, b := range sec.set.order {
		if b.in.Change == change {
			return ""
		}
	}
	return CodeNoChange
}

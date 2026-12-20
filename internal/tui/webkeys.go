package tui

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/webauthn"
)

// The key screen of the browser's approvals (W, openspec/changes/archive/2026-12-07-web-approval
// design-web.md 4 章, design.md 3.1): the passkeys registered, a to add one through a
// registration's server in the browser, x to remove one. A key received is saved only when
// the user says y to the question whether the OS's Touch ID asked for a finger (a virtual
// authenticator a driven browser adds asks for none), and only when no request broke into
// the registration meanwhile.

// WebKeys are what the key screen runs on.
type WebKeys struct {
	// Enabled is [web_approval] enabled; Refused is why it is false despite the file
	// saying true ("" none).
	Enabled bool
	Refused string
	// Credentials is the passkeys' file; Registrar starts a registration's server (nil:
	// W says it cannot).
	Credentials app.WebCredentials
	Registrar   app.WebRegistrar
	// OpenURL opens the registration's page (cmd/yugao gives browser.OpenLoopback; nil:
	// nothing is opened, and the registration fails).
	OpenURL func(url string) error
	// Settle is how long after the browser was opened y is not taken (0: webSettle).
	Settle time.Duration
}

// webSettle is how long after the browser was opened y is not taken: the one-time token
// is in the command that opens the browser (ps shows it), so another program may use it
// before a browser slow to start does. The browser coming later then breaks in (the
// token's second use), which is seen only if y waits for it (issue #83).
const webSettle = 10 * time.Second

// webKeys is the key screen's state.
type webKeys struct {
	lang   i18n.Lang
	opt    WebKeys
	ctx    context.Context
	now    func() time.Time
	list   []webauthn.Credential
	loaded bool
	cursor int
	off    int // the first line shown of the list (#206)
	status string
	isErr  bool
	ask    string         // a y/n question ("" none)
	yes    func() tea.Cmd // what y does
	reg    *webReg        // the registration running
	busy   bool           // saving or removing
}

// webReg is one registration.
type webReg struct {
	ctx    context.Context
	cancel context.CancelFunc
	r      app.WebRegistration // nil while it starts
	cred   *webauthn.Credential
	at     time.Time
	opened time.Time // when the browser was opened
}

// stop stops the registration's server (Close waits for it).
func (g *webReg) stop() {
	g.cancel()
	if g.r != nil {
		g.r.Close()
	}
}

// The key screen's messages: each names its screen, so that one of a screen closed is
// dropped.
type (
	wkMsg interface{ owner() *webKeys }

	wkLoadedMsg struct {
		w    *webKeys
		list []webauthn.Credential
		err  error
	}
	wkStartedMsg struct {
		w   *webKeys
		reg *webReg
		r   app.WebRegistration
		err error
	}
	wkReceivedMsg struct {
		w    *webKeys
		reg  *webReg
		cred webauthn.Credential
		err  error
	}
	wkInterruptedMsg struct {
		w   *webKeys
		reg *webReg
	}
	wkDoneMsg struct {
		w      *webKeys
		status string
		err    error
	}
)

func (m wkLoadedMsg) owner() *webKeys      { return m.w }
func (m wkStartedMsg) owner() *webKeys     { return m.w }
func (m wkReceivedMsg) owner() *webKeys    { return m.w }
func (m wkInterruptedMsg) owner() *webKeys { return m.w }
func (m wkDoneMsg) owner() *webKeys        { return m.w }

// openWebKeys opens the key screen, or says why it does not open (it then is nil).
func openWebKeys(ctx context.Context, l i18n.Lang, opt WebKeys, now func() time.Time) (*webKeys, tea.Cmd, string) {
	switch {
	case !opt.Enabled:
		if opt.Refused != "" {
			return nil, nil, tWebDisabledWhy.F(l, termsafe.String(opt.Refused))
		}
		return nil, nil, tWebDisabled.In(l)
	case opt.Credentials == nil || opt.Registrar == nil:
		return nil, nil, tWebNoKeysHere.In(l)
	}
	if opt.OpenURL == nil {
		opt.OpenURL = noBrowser
	}
	if now == nil {
		now = time.Now
	}
	w := &webKeys{lang: l, opt: opt, ctx: ctx, now: now}
	return w, w.load(), ""
}

func (w *webKeys) load() tea.Cmd {
	return func() tea.Msg {
		list, err := w.opt.Credentials.Load()
		return wkLoadedMsg{w: w, list: list, err: err}
	}
}

func (w *webKeys) setStatus(s string) { w.status, w.isErr = s, false }
func (w *webKeys) setErr(err error)   { w.status, w.isErr = termsafe.ErrorText(err).String(), true }

// close stops a registration still running (nothing is saved).
func (w *webKeys) close() {
	if w.reg != nil {
		w.reg.stop()
		w.reg = nil
	}
}

// update handles one of the screen's messages.
func (w *webKeys) update(msg wkMsg) tea.Cmd {
	switch msg := msg.(type) {
	case wkLoadedMsg:
		if msg.err != nil {
			w.setErr(msg.err)
			return nil
		}
		w.list, w.loaded = msg.list, true
		w.cursor = max(min(w.cursor, len(w.list)-1), 0)
	case wkStartedMsg:
		if msg.reg != w.reg {
			if msg.r != nil {
				return func() tea.Msg { msg.r.Close(); return nil }
			}
			return nil
		}
		if msg.err != nil {
			w.reg = nil
			w.setErr(msg.err)
			return nil
		}
		msg.reg.r, msg.reg.opened = msg.r, w.now()
		reg := msg.reg
		return func() tea.Msg {
			cred, err := reg.r.Received(reg.ctx)
			return wkReceivedMsg{w: w, reg: reg, cred: cred, err: err}
		}
	case wkReceivedMsg:
		if msg.reg != w.reg {
			return nil
		}
		if msg.err != nil {
			w.reg = nil
			reg := msg.reg
			if errors.Is(msg.err, app.ErrWebRegistrationInterrupted) || errors.Is(msg.err, app.ErrWebRegistrationTimeout) {
				w.setErr(msg.err)
			} else {
				w.status, w.isErr = tWebNotAdded.F(w.lang, termsafe.ErrorText(msg.err).String()), true
			}
			return func() tea.Msg { reg.stop(); return nil }
		}
		cred := msg.cred
		msg.reg.cred, msg.reg.at = &cred, w.now()
		reg := msg.reg
		// Something breaking in while the user is asked calls it off.
		return func() tea.Msg {
			select {
			case <-reg.r.Interrupted():
				return wkInterruptedMsg{w: w, reg: reg}
			case <-reg.ctx.Done():
				return nil
			}
		}
	case wkInterruptedMsg:
		if msg.reg != w.reg {
			return nil
		}
		w.reg = nil
		w.setErr(app.ErrWebRegistrationInterrupted)
		reg := msg.reg
		return func() tea.Msg { reg.stop(); return nil }
	case wkDoneMsg:
		w.busy = false
		if msg.err != nil {
			w.setErr(msg.err)
		} else {
			w.setStatus(msg.status)
		}
		return w.load()
	}
	return nil
}

// key handles a key on the screen: closed when it goes back.
func (w *webKeys) key(s string) (cmd tea.Cmd, closed bool) {
	if w.ask != "" {
		yes := w.yes
		w.ask, w.yes = "", nil
		if s == "y" || s == "Y" {
			return yes(), false
		}
		w.setStatus(tCancelled.In(w.lang))
		return nil, false
	}
	if w.reg != nil {
		return w.regKey(s), false
	}
	w.status = ""
	switch s {
	case "esc", "q":
		if w.busy {
			// Its outcome (an error saving or removing) is shown here: not dropped.
			w.setStatus(tWebWriting.In(w.lang))
			return nil, false
		}
		w.close()
		return nil, true
	case "j", "down":
		w.cursor = min(w.cursor+1, max(len(w.list)-1, 0))
	case "k", "up":
		w.cursor = max(w.cursor-1, 0)
	case "a":
		if w.busy {
			return nil, false
		}
		w.ask = tWebAskOpen.In(w.lang)
		w.yes = w.start
	case "x":
		if w.busy || w.cursor >= len(w.list) {
			return nil, false
		}
		c := w.list[w.cursor]
		label := webauthn.KeyLabel(c.ID)
		w.ask = tWebAskRemove.F(w.lang, label)
		if len(w.list) == 1 {
			w.ask = tWebAskLast.F(w.lang, label)
		}
		id := c.ID
		w.yes = func() tea.Cmd {
			w.busy = true
			done := tWebRemoved.F(w.lang, label)
			return func() tea.Msg {
				err := w.opt.Credentials.Remove(id)
				return wkDoneMsg{w: w, status: done, err: err}
			}
		}
	}
	return nil, false
}

// start starts a registration's server and opens its page in the browser.
func (w *webKeys) start() tea.Cmd {
	ctx, cancel := context.WithCancel(w.ctx)
	reg := &webReg{ctx: ctx, cancel: cancel}
	w.reg = reg
	w.setStatus("")
	registered := append([]webauthn.Credential(nil), w.list...)
	return func() tea.Msg {
		r, err := w.opt.Registrar.Register(ctx, registered)
		if err != nil {
			cancel()
			return wkStartedMsg{w: w, reg: reg, err: err}
		}
		if err := w.opt.OpenURL(r.URL()); err != nil {
			cancel()
			r.Close()
			return wkStartedMsg{w: w, reg: reg, err: i18n.Errorf(tWebNoBrowser, err)}
		}
		return wkStartedMsg{w: w, reg: reg, r: r}
	}
}

// regKey handles a key while registering: y saves the key received (when nothing broke
// in), n and esc call it off.
func (w *webKeys) regKey(s string) tea.Cmd {
	reg := w.reg
	switch s {
	case "n", "N", "esc", "q":
		w.reg = nil
		w.setStatus(tWebNotAddedS.In(w.lang))
		return func() tea.Msg { reg.stop(); return nil }
	case "y", "Y":
		if reg.cred == nil || reg.r == nil {
			return nil
		}
		settle := w.opt.Settle
		if settle <= 0 {
			settle = webSettle
		}
		if left := settle - w.now().Sub(reg.opened); left > 0 {
			secs := int((left + time.Second - 1) / time.Second)
			w.setStatus(tWebSettle.F(w.lang, secs))
			return nil
		}
		w.reg = nil
		w.busy = true
		cred := *reg.cred
		done := tWebAdded.F(w.lang, webauthn.KeyLabel(cred.ID))
		return func() tea.Msg {
			// The server is stopped first: no request comes after the look below.
			reg.stop()
			select {
			case <-reg.r.Interrupted():
				return wkDoneMsg{w: w, err: app.ErrWebRegistrationInterrupted}
			default:
			}
			err := w.opt.Credentials.Add(cred)
			return wkDoneMsg{w: w, status: done, err: err}
		}
	}
	return nil
}

// authenticator is what an AAGUID says the key's authenticator is.
func authenticator(l i18n.Lang, aaguid []byte) string {
	if n := webauthn.AuthenticatorName(aaguid); n != "" {
		return tWebDeclared.F(l, n)
	}
	return tWebUnknownAuth.In(l)
}

// view is the screen's heading, lines and keys; status is the line under them.
// width is the screen's, room gives the lines of body that fit with keys.
func (w *webKeys) view(width int, room func(keys string) int) (header string, body []string, keys string, status string, isErr bool) {
	status, isErr = w.status, w.isErr
	if w.ask != "" {
		status, isErr = w.ask, false
	}
	l := w.lang
	if g := w.reg; g != nil {
		header = tWebAddTitle.In(l)
		body = []string{tWebTouch.In(l), " " + tWebNoDriving.In(l), ""}
		keys = tWebKeysCancel.In(l)
		if g.cred != nil {
			body = append(body,
				tWebReceived.In(l),
				tWebKeyID.F(l, webauthn.KeyLabel(g.cred.ID), authenticator(l, g.cred.AAGUID)),
				tWebAt.F(l, g.at.Format("15:04:05")),
				"",
				tWebTouchAsk1.In(l),
				tWebTouchAsk2.In(l),
				tWebTouchAsk3.In(l))
			keys = tWebKeysAdd.In(l)
		} else if g.r == nil {
			body = append(body, tWebOpening.In(l))
		} else {
			body = append(body, tWebWaiting.In(l))
		}
		return header, body, keys, status, isErr
	}
	header = tWebTitle.In(l)
	keys = tWebKeys.In(l)
	body = []string{tWebRegistered.In(l)}
	switch {
	case !w.loaded:
		body = append(body, tWebReading.In(l))
	case len(w.list) == 0:
		body = append(body, tWebNone.In(l))
	}
	// With room, a key takes 2 lines (#206): its id, then dim its authenticator and when it
	// was added; the one under the cursor is marked as in the other lists, and the list
	// scrolls to keep it in sight.
	listRoom := max(room(keys)-len(body), 1)
	tall := tallRows(listRoom)
	var items itemLines
	for _, c := range w.list {
		var when string
		if !c.CreatedAt.IsZero() {
			when = c.CreatedAt.Local().Format("2006-01-02 15:04")
		}
		if tall {
			items.add("   "+webauthn.KeyLabel(c.ID), metaLine("     ", width, authenticator(l, c.AAGUID), when))
			continue
		}
		items.add(cut("   "+webauthn.KeyLabel(c.ID)+"  "+authenticator(l, c.AAGUID)+"  "+when, width))
	}
	body = append(body, items.view(&w.off, w.cursor, listRoom, width)...)
	return header, body, keys, status, isErr
}

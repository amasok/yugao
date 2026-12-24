package webui

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/webauthn"
)

// The TUI's registration of a passkey (openspec/changes/archive/2026-12-07-web-approval design.md 3.1,
// design-web.md 4 章): a server with `yugao web`'s guards (gate) and the registration's API
// only. The page asks the browser to create a key (begin, create), then to sign with it
// once (proof); the key is checked with webauthn.VerifyRegistration and handed to the TUI,
// which saves it only when the user says y. One key a registration: a second registration,
// the token's second use, a request without the cookie and a POST whose CSRF token, Origin,
// Content-Type or Sec-Fetch-Site does not pass call it off (Interrupted).

// RegisterTimeout is how long a registration waits for its key.
const RegisterTimeout = 2 * time.Minute

// Registrar is the app.WebRegistrar of the TUI.
type Registrar struct {
	// Lang is the TUI's display language: the registration's page is written in it
	// (openspec/changes/archive/2026-12-20-i18n/design.md 4.5). The zero value is Japanese.
	Lang i18n.Lang
	// Log gets why a request was refused (nil: nowhere; the TUI holds the terminal).
	Log io.Writer
	// Timeout is RegisterTimeout unless set (the tests).
	Timeout time.Duration
}

// Register starts a registration's server.
func (g Registrar) Register(ctx context.Context, registered []webauthn.Credential) (app.WebRegistration, error) {
	r, err := StartRegistration(ctx, RegisterOptions{Lang: g.Lang, Registered: registered, Log: g.Log, Timeout: g.Timeout})
	if err != nil {
		return nil, err
	}
	return r, nil
}

// RegisterOptions are what a registration runs on.
type RegisterOptions struct {
	// Lang is the language of the registration's page (the TUI's). The zero value is
	// Japanese.
	Lang i18n.Lang
	// Registered are the keys already registered: the browser is told not to make them
	// again (excludeCredentials).
	Registered []webauthn.Credential
	Log        io.Writer
	Timeout    time.Duration

	// afterFunc makes the timeout's timer: time.AfterFunc unless a test sets its own
	// (Options.afterFunc).
	afterFunc afterFuncHook
}

// regStep is how far a registration went.
type regStep int

const (
	regFresh    regStep = iota
	regBegun            // the create's challenge was given
	regCreated          // the key was created; the proof's challenge was given
	regProving          // the proof is being checked
	regReceived         // the key is checked: handed to the TUI
	regFailed           // over without a key
)

// Registration is a running registration's server.
type Registration struct {
	*gate
	opt RegisterOptions

	ctx    context.Context
	cancel context.CancelFunc
	http   *http.Server
	lns    []net.Listener
	done   chan struct{}
	timer  stopTimer

	mu        sync.Mutex
	step      regStep
	createCh  []byte
	proofCh   []byte
	userID    []byte
	created   webauthn.RegistrationInput
	cred      webauthn.Credential
	err       error
	finished  chan struct{} // closed once step is regReceived or regFailed
	broken    chan struct{} // closed once interrupted
	breakOnce sync.Once
}

// StartRegistration listens on 127.0.0.1 and ::1 for one registration.
func StartRegistration(ctx context.Context, opt RegisterOptions) (*Registration, error) {
	if opt.Log == nil {
		opt.Log = io.Discard
	}
	if opt.Timeout <= 0 {
		opt.Timeout = RegisterTimeout
	}
	lns, port, err := listenLoopback()
	if err != nil {
		return nil, err
	}
	g := &Registration{opt: opt, lns: lns, done: make(chan struct{}), finished: make(chan struct{}),
		broken: make(chan struct{}), userID: []byte(random(16))}
	g.gate = newGate(port, opt.Lang, g.logf)
	g.gate.refused = g.interrupt
	g.ctx, g.cancel = context.WithCancel(ctx)
	g.http = &http.Server{Handler: g.handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: time.Minute,
		IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10,
		BaseContext: func(net.Listener) context.Context { return g.ctx }}
	g.timer = afterFunc(opt.afterFunc, opt.Timeout, func() {
		if g.finish(webauthn.Credential{}, app.ErrWebRegistrationTimeout) {
			g.cancel()
		}
	})
	var wg sync.WaitGroup
	for _, ln := range lns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = g.http.Serve(ln)
		}()
	}
	go func() {
		<-g.ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := g.http.Shutdown(sctx); err != nil {
			// A connection still being read is cut: no request is handled after Done.
			_ = g.http.Close()
		}
		cancel()
		wg.Wait()
		g.timer.Stop()
		g.finish(webauthn.Credential{}, i18n.Errorf(tRegPageClosed))
		close(g.done)
	}()
	return g, nil
}

// URL is where the browser opens the registration: the token goes in the query, once.
func (g *Registration) URL() string { return g.origin + "/?t=" + g.token }

// Origin is http://localhost:<port>.
func (g *Registration) Origin() string { return g.origin }

// Received waits for the checked key, or why there is none.
func (g *Registration) Received(ctx context.Context) (webauthn.Credential, error) {
	select {
	case <-g.finished:
	case <-ctx.Done():
		return webauthn.Credential{}, ctx.Err()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.err != nil {
		return webauthn.Credential{}, g.err
	}
	return cloneCredential(g.cred), nil
}

// Interrupted is closed once a request broke in.
func (g *Registration) Interrupted() <-chan struct{} { return g.broken }

// Done is closed when the server has stopped.
func (g *Registration) Done() <-chan struct{} { return g.done }

// Close stops the server and waits for it.
func (g *Registration) Close() {
	g.cancel()
	<-g.done
}

func (g *Registration) logf(format string, args ...any) {
	fmt.Fprintln(g.opt.Log, termsafe.String(fmt.Sprintf(format, args...)))
}

// interrupt calls the registration off: what was received must not be saved.
func (g *Registration) interrupt(why string) {
	g.logf("%s", tLogRegInterrupt.F(g.opt.Lang, why))
	g.breakOnce.Do(func() { close(g.broken) })
	g.finish(webauthn.Credential{}, app.ErrWebRegistrationInterrupted)
}

// finish ends the registration with cred or err, once: false when it was over already.
func (g *Registration) finish(cred webauthn.Credential, err error) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.step == regReceived || g.step == regFailed {
		return false
	}
	if err != nil {
		g.step, g.err = regFailed, err
	} else {
		g.step, g.cred = regReceived, cred
	}
	g.createCh, g.proofCh = nil, nil
	close(g.finished)
	return true
}

func (g *Registration) handler() http.Handler {
	routes := g.routes()
	use := routeUse{name: tRegName.In(g.opt.Lang)}
	return g.serve(func(w http.ResponseWriter, r *http.Request) { g.serveRoute(w, r, routes, use) })
}

// routes are the paths of a registration: a path not here is not found.
func (g *Registration) routes() []route {
	const get, post = http.MethodGet, http.MethodPost
	return []route{
		{path: "/", method: get, handler: g.getAsset("register.html")},
		{path: "/register.js", method: get, handler: g.getAsset("register.js")},
		{path: "/app.css", method: get, handler: g.getAsset("app.css")},
		{path: "/api/register/begin", method: post, handler: g.postBegin},
		{path: "/api/register/create", method: post, handler: g.postCreate},
		{path: "/api/register/proof", method: post, handler: g.postProof},
	}
}

// step moves from want to next; any other step is a second registration (or one out of
// order): the registration is called off.
func (g *Registration) advance(w http.ResponseWriter, want, next regStep) bool {
	g.mu.Lock()
	cur := g.step
	ok := cur == want
	if ok {
		g.step = next
	}
	g.mu.Unlock()
	if ok {
		return true
	}
	if cur != regFailed {
		g.interrupt(tRegOutOfOrder.In(g.opt.Lang))
	}
	fail(w, http.StatusConflict, msgOver.In(g.opt.Lang))
	return false
}

type regBeginResponse struct {
	// Lang is the registration's language ("ja" or "en"): the page picks its words by it
	// (openspec/changes/archive/2026-12-20-i18n/design.md 4.5).
	Lang      string   `json:"lang"`
	Challenge string   `json:"challenge"`
	RPID      string   `json:"rp_id"`
	UserID    string   `json:"user_id"`
	Exclude   []string `json:"exclude"`
	TimeoutMS int64    `json:"timeout_ms"`
}

func (g *Registration) postBegin(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	derr := decode(w, r, &req)
	if !g.advance(w, regFresh, regBegun) {
		return
	}
	if derr != nil {
		g.finish(webauthn.Credential{}, i18n.Errorf(tRegBadBegin))
		fail(w, http.StatusBadRequest, tSockBadRequest.In(g.opt.Lang))
		return
	}
	ch := []byte(random(32))
	g.mu.Lock()
	g.createCh = ch
	g.mu.Unlock()
	enc := base64.RawURLEncoding.EncodeToString
	resp := regBeginResponse{Lang: g.opt.Lang.String(), Challenge: enc(ch), RPID: "localhost", UserID: enc(g.userID),
		Exclude: []string{}, TimeoutMS: g.opt.Timeout.Milliseconds()}
	for _, c := range g.opt.Registered {
		resp.Exclude = append(resp.Exclude, enc(c.ID))
	}
	writeJSON(w, http.StatusOK, resp)
}

type regCreateRequest struct {
	CredentialID      string `json:"credential_id"`
	ClientDataJSON    string `json:"client_data_json"`
	AuthenticatorData string `json:"authenticator_data"`
	PublicKey         string `json:"public_key"`
	Alg               int    `json:"alg"`
}

type regCreateResponse struct {
	Challenge string   `json:"challenge"`
	Allow     []string `json:"allow"`
}

func (g *Registration) postCreate(w http.ResponseWriter, r *http.Request) {
	var req regCreateRequest
	derr := decode(w, r, &req)
	if !g.advance(w, regBegun, regCreated) {
		return
	}
	dec := base64.RawURLEncoding.DecodeString
	in := webauthn.RegistrationInput{Alg: req.Alg}
	var err error
	if derr == nil {
		in.CredentialID, err = dec(req.CredentialID)
	}
	if derr == nil && err == nil {
		in.ClientDataJSON, err = dec(req.ClientDataJSON)
	}
	if derr == nil && err == nil {
		in.AuthenticatorData, err = dec(req.AuthenticatorData)
	}
	if derr == nil && err == nil {
		in.PublicKey, err = dec(req.PublicKey)
	}
	if derr != nil || err != nil || len(in.CredentialID) == 0 || len(in.CredentialID) > webauthn.MaxCredentialID {
		g.finish(webauthn.Credential{}, i18n.Errorf(tRegBadCreate))
		fail(w, http.StatusBadRequest, tSockBadRequest.In(g.opt.Lang))
		return
	}
	for _, c := range g.opt.Registered {
		if bytes.Equal(c.ID, in.CredentialID) {
			g.finish(webauthn.Credential{}, i18n.Errorf(tRegKnownKey))
			fail(w, http.StatusConflict, tRegKnownKeyPage.In(g.opt.Lang))
			return
		}
	}
	ch := []byte(random(32))
	g.mu.Lock()
	in.Challenge = g.createCh
	g.created = in
	g.proofCh = ch
	g.mu.Unlock()
	enc := base64.RawURLEncoding.EncodeToString
	writeJSON(w, http.StatusOK, regCreateResponse{Challenge: enc(ch), Allow: []string{enc(in.CredentialID)}})
}

type regProofResponse struct {
	Key string `json:"key"` // the key id's first 8 hex digits
}

func (g *Registration) postProof(w http.ResponseWriter, r *http.Request) {
	var req finishRequest
	derr := decode(w, r, &req)
	if !g.advance(w, regCreated, regProving) {
		return
	}
	g.mu.Lock()
	in, proofCh := g.created, g.proofCh
	g.mu.Unlock()
	var cred webauthn.Credential
	err := derr
	if err == nil && req.Session != "" {
		err = i18n.Errorf(tRegNoSession)
	}
	if err == nil {
		in.Proof, err = assertion(req, proofCh)
	}
	if err == nil {
		cred, err = webauthn.VerifyRegistration(webauthn.Config{RPID: "localhost", Origin: g.origin}, in)
	}
	if err != nil {
		g.logf("%s", tLogRegVerify.F(g.opt.Lang, errWords(g.opt.Lang, err)))
		g.finish(webauthn.Credential{}, i18n.Errorf(tRegVerify, err))
		fail(w, http.StatusBadRequest, tRegVerifyPage.In(g.opt.Lang))
		return
	}
	if !g.finish(cred, nil) {
		fail(w, http.StatusConflict, msgOver.In(g.opt.Lang))
		return
	}
	writeJSON(w, http.StatusOK, regProofResponse{Key: webauthn.KeyLabel(cred.ID)})
}

func cloneCredential(c webauthn.Credential) webauthn.Credential {
	c.ID = bytes.Clone(c.ID)
	c.PublicKey = bytes.Clone(c.PublicKey)
	c.AAGUID = bytes.Clone(c.AAGUID)
	return c
}

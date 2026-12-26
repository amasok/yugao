// Package webui is `yugao web` (openspec/changes/archive/2026-12-07-web-approval design.md, design-web.md): a
// Web server on this computer's loopback only, where the user approves, with a passkey's
// check (WebAuthn), the confirmation screens the TUI would open. It writes as user:web,
// only through app.Publish's ApproveVerified.
//
// The server's guards (design-web.md 5 章): it listens on 127.0.0.1 and ::1 only; the
// Host must be exactly localhost:<port> (DNS rebinding); a random token of the start moves
// once into an HttpOnly, SameSite=Strict cookie named after the port; a POST needs the
// cookie, the page's CSRF token in X-Yugao-CSRF, the exact Origin, Content-Type
// application/json and, when sent, Sec-Fetch-Site same-origin; no CORS header is sent; the
// page is embedded (go:embed), draws with textContent only, under a CSP of its own files.
// The TUI's registration of a passkey (register.go, app.WebRegistrar) has the same guards.
//
// What is approved is the outbox's operations, and link_pr: an agent's proposal to link a
// change to the user's own pull request, synced right after (Publisher.SyncLinked, #169).
// The choices on a screen are the server's memory only, bound to the screen's rev (picks.go,
// ADR 0116). The server stops, or lets go of the section, when the store's version changes.
//
// Started outside a repository it is the cross-repo web (repos.go, ADR 0114), a section for
// each registered repository, reached through the ports RepoSource and Repo: the package
// imports neither internal/workspace nor internal/store (archtest/webcross_test.go).
// `yugao web open` asks it over a UNIX socket (socket.go, sockdir.go, sockproto.go, dial.go)
// for a one-time token of one path, good for 60 seconds (guard.go).
package webui

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/ratewindow"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/webauthn"
)

const (
	// IdleTimeout is how long the server waits for a POST, or a GET of the screens or a
	// result, before it stops.
	IdleTimeout = 15 * time.Minute
	// ChallengeTTL is how long a passkey's challenge may be answered.
	ChallengeTTL = 2 * time.Minute
	// RefreshGap is the least time between two refreshes of the screens, and between two
	// begins of an approval.
	RefreshGap = 5 * time.Second
	// MaxBody is the most bytes of a request's body.
	MaxBody = 64 << 10
	// maxResults is how many sessions' results are kept.
	maxResults = 16
)

// Options are what the server runs on.
type Options struct {
	// Lang is the display language of `yugao web`'s process, decided once by cmd/yugao's
	// decideLang (openspec/changes/archive/2026-12-20-i18n/design.md 4.5). The zero value is Japanese.
	Lang i18n.Lang
	// Publish makes, binds and approves the screens of the `yugao web` of one repository.
	// Give it only a non-nil *app.Publish: a nil one put in it is not nil (#147). Unset
	// when Repos is.
	Publish Publisher
	// Repos are the sections of the cross-repo `yugao web` (openspec/changes/archive/2026-12-15-web-anywhere
	// design.md 2・3 章): a section a registered repository, opened when the user opens it.
	// Unset, the server is Publish's one repository.
	Repos RepoSource
	// Groups are the agents' groups of approvals of Publish's one repository (#213): nil,
	// no group is shown (and a screen waiting in one is refused by its approval). Unset
	// when Repos is (each Repo has its own).
	Groups GroupKeeper
	// Cleanup does what is cleaned up after the merges of Publish's one repository (#258):
	// nil, nothing is. Unset when Repos is (each Repo has its own). CleanupPoll is how often
	// what was left is looked at again: CleanupPoll unless set (the tests).
	Cleanup     Cleaner
	CleanupPoll time.Duration
	// Prover makes the passkey's challenges and proofs, one for every section
	// (app.NewWebProver of Credentials unless set).
	Prover Prover
	// Credentials are the registered passkeys, read again at every check.
	Credentials app.WebCredentials
	// Log gets the details the browser is not told (why a passkey's check failed).
	Log io.Writer
	// Idle is IdleTimeout unless set (the tests).
	Idle time.Duration
	// Now is time.Now unless set (the tests).
	Now func() time.Time
	// VersionChanged reports whether the store's version is no longer this build's
	// (another yugao migrated it): the server of one repository then stops (design.md 1
	// 章). nil: never. The cross-repo one asks each open section's Repo instead.
	VersionChanged func(ctx context.Context) bool
	// VersionPoll is how often VersionChanged is asked: VersionPoll unless set (the tests).
	VersionPoll time.Duration

	// NoStartToken makes no start's token (`yugao web --serve`, design-open.md 4 章): the
	// browser comes in with a token of a path only (IssueToken, through the socket).
	NoStartToken bool
	// OpenURL opens a URL of the server in the user's browser, for the socket's open
	// (design-open.md 2.3): the web's process opens it, with its own environment. nil:
	// open is refused (no_browser).
	OpenURL func(url string) error
	// HomeMark is HomeMark of the environment the web runs with: a request of the socket
	// whose mark differs (an opener with other folders of the tool's own files) is
	// refused (other_home). ServeSockets refuses a server without it; one that serves no
	// socket needs none.
	HomeMark string

	// afterFunc makes the idle stop's timer: time.AfterFunc unless a test sets its own,
	// which it fires itself (so a loaded machine does not stop the server early, #149).
	afterFunc afterFuncHook
	// mergeWait waits between two looks at a stack's merge: waitFor unless a test sets its own.
	// mergeFollowed tells a test that the looks behind ended.
	mergeWait     func(ctx context.Context, d time.Duration) error
	mergeFollowed func()
	// peerUID reads the uid of a socket's peer: the system's unless a test sets its own.
	peerUID func(*net.UnixConn) (int, error)
}

// stopTimer is the part of *time.Timer that the idle stop and the registration's timeout
// use.
type stopTimer interface {
	Reset(d time.Duration) bool
	Stop() bool
}

// afterFuncHook is a time.AfterFunc of the tests.
type afterFuncHook func(d time.Duration, f func()) stopTimer

// afterFunc is hook(d, f), or time.AfterFunc(d, f) when hook is nil (outside the tests).
func afterFunc(hook afterFuncHook, d time.Duration, f func()) stopTimer {
	if hook != nil {
		return hook(d, f)
	}
	return time.AfterFunc(d, f)
}

// Publisher is what the server runs on of *app.Publish (#147): the screens, their binding
// to a passkey's check, the approval and the send.
type Publisher interface {
	WebScreens(ctx context.Context, by actor.Actor) (app.WebScreenSet, error)
	WebScreenAgain(ctx context.Context, by actor.Actor, change, kind string, picks app.WebPicks) (app.WebScreenIn, error)
	// WebScreenPicked is base with the browser's picks put on it, GitHub not read (#168).
	WebScreenPicked(ctx context.Context, by actor.Actor, base app.WebScreenIn, picks app.WebPicks) (app.WebScreenIn, error)
	ApprovalDigests(ctx context.Context, by actor.Actor, preview readmodel.Screen) (app.ChallengeItem, error)
	ApproveVerified(ctx context.Context, by actor.Actor, preview readmodel.Screen, proof *app.WebProof) ([]outbox.Op, error)
	// ApproveVerifiedGroup approves an agent's group at rev with the screens of the items
	// its approval takes, all or none, in one transaction (#213).
	ApproveVerifiedGroup(ctx context.Context, by actor.Actor, groupID string, rev int, previews []readmodel.Screen,
		proof *app.WebProof) ([]outbox.Op, error)
	Send(ctx context.Context) (readmodel.SendResult, error)
	// SyncLinked syncs a change right after its link_pr was approved (#169).
	SyncLinked(ctx context.Context, by actor.Actor, change string) (readmodel.SyncResult, error)
	// SyncAbove syncs the pull requests on the branches of those a stack's merge merged.
	SyncAbove(ctx context.Context, by actor.Actor) error
	// MergesLeft reports whether a stack's merge approved earlier is to be gone on with.
	MergesLeft(ctx context.Context) (bool, error)
}

var _ Publisher = (*app.Publish)(nil)

// VersionPoll is how often the store's version is looked at.
const VersionPoll = 2 * time.Second

// Server is a running `yugao web`.
type Server struct {
	*gate
	opt Options

	ctx    context.Context // the server's: approvals and sends run on it
	cancel context.CancelFunc
	http   *http.Server
	lns    []net.Listener
	done   chan struct{}
	idle   stopTimer
	idleMu sync.Mutex
	idleAt time.Time // when the idle stop fires
	usedAt time.Time // the last use (the start, a POST, a read, a token used)

	// sockCalls are the socket's requests of the last minute (design-open.md 2.3).
	sockCalls ratewindow.Window
	// pickCalls are the picks of the last second (PickRate).
	pickCalls ratewindow.Window

	// cross: the cross-repo `yugao web` (Options.Repos given).
	cross bool

	mu           sync.Mutex
	sections     []*section // in the scopes' order (one, of scope "", for one repository)
	sectionsRead bool
	unscoped     int
	note         string
	stopped      bool
	set          *screenSet // the open sections' screens together
	lastRefresh  time.Time
	lastBegin    time.Time // the last begin that got past the choices' checks
	lastFreed    time.Time // the last cancel that let the begin's gap go
	session      *session
	pages        []*page // the pages served, the one used last at the end (opened.go)
	busy         bool
	results      map[string]*outcome
	resultOrder  []string

	// buildMu: one making of the screens at a time; a pick, begin (until its session is
	// set) and finish (until it is busy) hold it too. Always taken before mu.
	buildMu sync.Mutex
	work    sync.WaitGroup // the approvals and sends running on ctx

	// cleanMu: one cleanup after a merge at a time, an approval's from its send on (never
	// taken with mu held).
	cleanMu sync.Mutex
	// following are the merges of stacks looked at behind, by repository (follow), and looks
	// the repositories the look of each minute sends in too (tidyStack). Both under mu.
	following map[Repo]int
	looks     map[Repo]bool
}

// Start listens on 127.0.0.1 and ::1, on a port the system picks, and serves until ctx is
// done, Close is called, or no POST came for Idle.
func Start(ctx context.Context, opt Options) (*Server, error) {
	if (opt.Publish == nil && opt.Repos == nil) || opt.Credentials == nil {
		return nil, errors.New("webui: Publish or Repos, and Credentials are needed")
	}
	cross := opt.Repos != nil
	if !cross {
		opt.Repos = oneRepo{pub: opt.Publish, groups: opt.Groups, clean: opt.Cleanup}
	}
	if opt.Prover == nil {
		opt.Prover = app.NewWebProver(opt.Credentials, rand.Reader)
	}
	if opt.Log == nil {
		opt.Log = io.Discard
	}
	if opt.Idle <= 0 {
		opt.Idle = IdleTimeout
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	lns, port, err := listenLoopback()
	if err != nil {
		return nil, err
	}
	s := &Server{opt: opt, cross: cross, lns: lns, done: make(chan struct{}), results: map[string]*outcome{}}
	if !cross {
		// The one repository is the one section, open from the start.
		s.sections = []*section{{status: readmodel.CrossOK, repo: oneRepo{pub: opt.Publish, groups: opt.Groups, clean: opt.Cleanup}}}
		s.sectionsRead = true
	}
	s.mergeLocked()
	s.gate = newGate(port, opt.Lang, s.logf)
	s.gate.now, s.gate.used, s.gate.newPage = opt.Now, s.touch, s.newPage
	if opt.NoStartToken {
		s.gate.token = ""
	}
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.http = &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: time.Minute,
		IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10,
		BaseContext: func(net.Listener) context.Context { return s.ctx }}
	s.usedAt = opt.Now()
	s.idleAt = s.usedAt.Add(opt.Idle)
	s.idle = afterFunc(opt.afterFunc, opt.Idle, s.stop)
	switch {
	case cross:
		go s.watchVersions()
	case opt.VersionChanged != nil:
		go s.watchVersion()
	}
	go s.cleanAgain()
	var wg sync.WaitGroup
	for _, ln := range lns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = s.http.Serve(ln)
		}()
	}
	go func() {
		<-s.ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = s.http.Shutdown(sctx)
		cancel()
		wg.Wait()
		s.idle.Stop()
		s.mu.Lock()
		if s.session != nil {
			s.session.unpin()
		}
		s.set, s.session, s.results, s.stopped = nil, nil, nil, true
		var open []Repo
		for _, sec := range s.sections {
			if sec.repo != nil {
				open = append(open, sec.repo)
			}
			sec.repo, sec.set = nil, nil
		}
		s.mu.Unlock()
		// The store is closed after Done: an approval or a send running (ctx done, it
		// stops soon) ends first. No new one starts once results is nil.
		s.work.Wait()
		// The cross-repo web's repositories are let go (their web.lock) before Done.
		if s.cross {
			for _, r := range open {
				r.Release("")
			}
		}
		close(s.done)
	}()
	return s, nil
}

// listenLoopback listens on 127.0.0.1:0 and on ::1 at the same port. When ::1's port is
// taken by another program, it tries another port: a browser that resolves localhost to ::1
// must not reach someone else's server. A system without IPv6 listens on 127.0.0.1 only.
func listenLoopback() ([]net.Listener, int, error) {
	for range 10 {
		v4, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return nil, 0, err
		}
		port := v4.Addr().(*net.TCPAddr).Port
		v6, err := net.Listen("tcp6", net.JoinHostPort("::1", strconv.Itoa(port)))
		switch {
		case err == nil:
			return []net.Listener{v4, v6}, port, nil
		case errors.Is(err, syscall.EADDRINUSE):
			v4.Close()
			continue
		}
		return []net.Listener{v4}, port, nil
	}
	return nil, 0, i18n.Errorf(tNoPort)
}

// URL is where the browser opens the server: the token goes in the query, once.
func (s *Server) URL() string { return s.origin + "/?t=" + s.token }

// Origin is http://localhost:<port>.
func (s *Server) Origin() string { return s.origin }

// Port is the port it listens on.
func (s *Server) Port() int { return s.port }

// Done is closed when the server has stopped and dropped what it held.
func (s *Server) Done() <-chan struct{} { return s.done }

// Close stops the server and waits for it.
func (s *Server) Close() {
	s.stop()
	<-s.done
}

func (s *Server) stop() { s.cancel() }

// tooSoon reports whether now is within RefreshGap after last (zero: never). A clock that
// went back does not count as soon: it would refuse until the clock caught up again.
func tooSoon(last, now time.Time) bool {
	d := now.Sub(last)
	return !last.IsZero() && d >= 0 && d < RefreshGap
}

// touch puts off the idle stop: a POST came, the page read the screens or a result, or a
// token was used.
func (s *Server) touch() {
	s.idleMu.Lock()
	defer s.idleMu.Unlock()
	s.usedAt = s.opt.Now()
	s.idleAt = s.usedAt.Add(s.opt.Idle)
	s.idle.Reset(s.opt.Idle)
}

// TokenKeep is the least time the server runs on after it made a token: making one is
// not using the server (design.md 5 章), but the token must be usable.
const TokenKeep = 90 * time.Second

// keepFor makes the idle stop come no sooner than d from now (it is never brought
// forward), but never later than the last use + Idle + TokenKeep: making tokens again and
// again does not keep an unused server running.
func (s *Server) keepFor(d time.Duration) {
	s.idleMu.Lock()
	defer s.idleMu.Unlock()
	now := s.opt.Now()
	at := now.Add(d)
	if limit := s.usedAt.Add(s.opt.Idle + TokenKeep); at.After(limit) {
		at = limit
	}
	if !at.After(s.idleAt) {
		return
	}
	s.idleAt = at
	s.idle.Reset(at.Sub(now))
}

// IssueToken makes a one-time token of path (/ or a screen's /c/<scope>/<change>,
// escaped): good for TokenTTL, once, on that path only (openspec/changes/archive/2026-12-15-web-anywhere
// design-open.md 3 章). Making it is not using the server, but the server runs on for
// TokenKeep at least.
func (s *Server) IssueToken(path string) (string, error) {
	tok, err := s.issueToken(path)
	if err != nil {
		return "", err
	}
	s.keepFor(TokenKeep)
	return tok, nil
}

// watchVersion stops the server once the store's version changed: its screens and
// approvals would be read and written with another version's schema.
func (s *Server) watchVersion() {
	poll := s.opt.VersionPoll
	if poll <= 0 {
		poll = VersionPoll
	}
	t := time.NewTicker(poll)
	defer t.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-t.C:
			if s.opt.VersionChanged(s.ctx) {
				s.logT(tLogVersion)
				s.stop()
				return
			}
		}
	}
}

// webauthnConfig is what the assertions must come from.
func (s *Server) webauthnConfig() webauthn.Config {
	return webauthn.Config{RPID: "localhost", Origin: s.origin}
}

func (s *Server) logf(format string, args ...any) {
	fmt.Fprintln(s.opt.Log, termsafe.String(fmt.Sprintf(format, args...)))
}

// random is n random bytes, base64url.
func random(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

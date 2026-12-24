//go:build linux || darwin

package tuiopen

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/filelock"
	"github.com/amasok/yugao/internal/localsock"
	"github.com/amasok/yugao/internal/readmodel"
)

// Supported reports whether this system has the TUI's socket.
const Supported = true

// timing is how often the server looks again (the tests make it short).
type timing struct {
	watch     time.Duration // the lane's socket's dev and ino looked at
	remakeGap time.Duration // between the tries to make it again
	lockGap   time.Duration // between the tries of the lane's lock
	now       func() time.Time
	peer      func(*net.UnixConn) (int, error) // nil: localsock.PeerUID
	hold      func(*net.UnixConn)              // nil: holdOpen
}

// held are the connections answered closing (tui-quit design.md 4.1): kept from the garbage
// collector, which would close them, and closed by nothing but the process's end. The
// caller knows by it that the process is gone.
var held struct {
	sync.Mutex
	conns []*net.UnixConn
}

func holdOpen(conn *net.UnixConn) {
	held.Lock()
	held.conns = append(held.conns, conn)
	held.Unlock()
}

var defaultTiming = timing{watch: 30 * time.Second, remakeGap: time.Second, lockGap: 50 * time.Millisecond}

// remakeTries and lockTries are how many times the socket is made again and the lane's
// lock tried (design.md 2.2 の 1・6).
const (
	remakeTries = 3
	lockTries   = 3
)

// errBusy is the lane's lock held by another.
var errBusy = errors.New("the lane's lock is held")

// Server is a TUI's socket (design.md 2.2).
type Server struct {
	dir, path string
	self      Self
	desk      Desk
	t         timing
	ctx       context.Context
	unlock    func() // the lane's lock (nil: none, or let go)

	mu    sync.Mutex
	socks *localsock.Sockets
	ln    *localsock.Listener
	rate  map[string][]time.Time
	// folder is where the TUI runs now ("": self.Folder; SetFolder).
	folder string

	wake chan struct{}
	done chan struct{}
	wg   sync.WaitGroup
	once sync.Once
}

// Serve makes the TUI's socket in dir, ensured private (EnsureDir), and answers on it till
// Close (or ctx's end): a TUI of a lane holds the lane's lock first, and refuses to start
// (*LaneTakenError) when another holds it.
func Serve(ctx context.Context, dir string, self Self, desk Desk) (*Server, error) {
	return serve(ctx, dir, self, desk, defaultTiming)
}

func serve(ctx context.Context, dir string, self Self, desk Desk, t timing) (*Server, error) {
	if t.now == nil {
		t.now = time.Now
	}
	if t.hold == nil {
		t.hold = holdOpen
	}
	if err := EnsureDir(dir); err != nil {
		return nil, err
	}
	s := &Server{dir: dir, self: self, desk: desk, t: t, ctx: ctx, rate: map[string][]time.Time{},
		wake: make(chan struct{}, 1), done: make(chan struct{})}
	s.path = pidSock(dir, self.PID)
	if self.Lane != "" {
		s.path = laneSock(dir, self.Lane)
	}
	if !localsock.PathOK(s.path) {
		return nil, ErrPathLong
	}
	if self.Lane != "" {
		unlock, err := s.lockLane()
		if err != nil {
			return nil, err
		}
		s.unlock = unlock
	}
	ln, err := s.listen()
	if err != nil {
		s.letGo()
		return nil, err
	}
	s.ln, s.socks = ln, localsock.Serve(ctx, []*localsock.Listener{ln}, maxConns, s.handle)
	if self.Lane != "" {
		s.wg.Add(1)
		go s.watch()
	}
	return s, nil
}

// lockLane holds the lane's lock (design.md 2.2 の 1): tried lockTries times, lockGap
// apart, so that a caller's look at it (ByLane) does not stop the start.
func (s *Server) lockLane() (func(), error) {
	path := laneLock(s.dir, s.self.Lane)
	for i := range lockTries {
		if i > 0 {
			time.Sleep(s.t.lockGap)
		}
		unlock, err := filelock.LockOr(path, 0, errBusy)
		if err == nil {
			return unlock, nil
		}
		if !errors.Is(err, errBusy) {
			return nil, err
		}
	}
	taken := &LaneTakenError{Lane: s.self.Lane}
	if r, err := askLane(context.Background(), s.dir, s.self.Lane, s.self.Home); err == nil {
		taken.PID = r.PID
	}
	return nil, taken
}

// listen makes the socket at its path: a socket of the user's own there is the one of a
// TUI gone (the lane's lock is held; a pid is this process's), removed first.
func (s *Server) listen() (*localsock.Listener, error) {
	if fi, err := os.Lstat(s.path); err == nil {
		if !localsock.OwnSocket(fi) {
			return nil, ErrInTheWay
		}
		if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	return localsock.Listen(s.dir, s.path)
}

// watch makes the lane's socket again when another file was put at its path (design.md 2.2
// の 6): every t.watch and on every request.
func (s *Server) watch() {
	defer s.wg.Done()
	tick := time.NewTicker(s.t.watch)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-s.ctx.Done():
			return
		case <-tick.C:
		case <-s.wake:
		}
		s.mu.Lock()
		ln := s.ln
		s.mu.Unlock()
		if ln == nil {
			return
		}
		if ln.Same() {
			continue
		}
		if !s.remake() {
			return
		}
	}
}

// remake closes the socket and makes it again, remakeTries times remakeGap apart; when it
// cannot, the lane is let go (GaveUp). It reports whether the socket is there again.
func (s *Server) remake() bool {
	s.mu.Lock()
	old := s.socks
	s.socks, s.ln = nil, nil
	s.mu.Unlock()
	old.Close() // (the path is not removed: it is another file now)
	for i := range remakeTries {
		if i > 0 {
			select {
			case <-s.done:
				return false
			case <-time.After(s.t.remakeGap):
			}
		}
		if _, err := os.Lstat(s.path); err == nil {
			// The folder is the user's own (0700): what was put there is removed.
			if err := os.Remove(s.path); err != nil {
				continue
			}
		}
		ln, err := localsock.Listen(s.dir, s.path)
		if err != nil {
			continue
		}
		s.mu.Lock()
		select {
		case <-s.done:
			s.mu.Unlock()
			_ = ln.Close()
			return false
		default:
		}
		s.ln, s.socks = ln, localsock.Serve(s.ctx, []*localsock.Listener{ln}, maxConns, s.handle)
		s.mu.Unlock()
		s.desk.Remade(s.self.Lane)
		return true
	}
	s.mu.Lock()
	s.letGo()
	s.mu.Unlock()
	s.desk.GaveUp(s.self.Lane)
	return false
}

// letGo lets the lane's lock go.
func (s *Server) letGo() {
	if s.unlock != nil {
		s.unlock()
		s.unlock = nil
	}
}

// Close stops answering: the socket is removed while it is the one made, and the lane's
// lock let go (design.md 2.2 の 7).
func (s *Server) Close() {
	s.once.Do(func() {
		close(s.done)
		s.wg.Wait()
		s.mu.Lock()
		socks := s.socks
		s.socks, s.ln = nil, nil
		s.mu.Unlock()
		if socks != nil {
			socks.Close()
		}
		s.mu.Lock()
		s.letGo()
		s.mu.Unlock()
	})
}

// poke asks watch to look at the socket now.
func (s *Server) poke() {
	if s.self.Lane == "" {
		return
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// handle answers one connection (design.md 3.1): the peer's uid, one line, its form, the
// home, the count, the setting, the place; each refusal ends it. The connection is closed
// after the answer, but for closing, whose connection lasts as long as the process.
func (s *Server) handle(conn *net.UnixConn) {
	keep := false
	defer func() {
		if !keep {
			conn.Close()
		}
	}()
	line, err := localsock.ReadLine(conn, maxRequest, readWait, s.t.peer)
	if errors.Is(err, localsock.ErrOtherUser) {
		return
	}
	s.poke()
	if err != nil {
		s.reply(conn, answer{Error: RefBadRequest})
		return
	}
	req, ok := decodeRequest(line)
	if !ok {
		s.reply(conn, answer{Error: RefBadRequest})
		return
	}
	if req.Home != s.self.Home {
		s.reply(conn, answer{Error: RefOtherHome})
		return
	}
	if req.Op == "info" {
		s.reply(conn, answer{Info: s.info()})
		return
	}
	if req.Op == "where" {
		s.reply(conn, s.where())
		return
	}
	if req.Op == "status" { // (read only, as info: not counted, answered with remote_open off)
		s.reply(conn, answer{Status: &status{Version: s.self.Version, Activity: knownActivity(s.desk.Activity())}})
		return
	}
	if req.Op == "quit" { // (not counted: asked again while the TUI stays, and it changes nothing)
		a := s.quit(req)
		if a.State == QuitClosing {
			// Before the answer, and handed over: Close waits for handle, not for it.
			keep = true
			s.t.hold(conn)
		}
		s.reply(conn, a)
		return
	}
	now := s.t.now()
	if !s.count(fromKind(req.From), now) {
		s.reply(conn, answer{Error: RefTooMany})
		return
	}
	if !s.self.Accepts {
		s.reply(conn, answer{Error: RefOff})
		return
	}
	p, refusal := placeOf(req)
	if refusal != "" {
		s.reply(conn, answer{Error: refusal})
		return
	}
	state, why, refusal := s.desk.Deliver(p, req.From, now)
	if refusal != "" {
		s.reply(conn, answer{Error: refusal})
		return
	}
	a := answer{State: state}
	if state == StateHeld && req.Why && fromKind(req.From) == "cli" {
		a.Why = knownWhy(why)
	}
	s.reply(conn, a)
}

// quit is the answer to a quit (tui-quit design.md 2・3.3 章): its until not too far ahead,
// the setting, then the TUI's own decision.
func (s *Server) quit(req request) answer {
	if *req.Until > s.t.now().Add(quitUntilMax).UnixMilli() {
		return answer{Error: RefBadRequest}
	}
	if !s.self.Accepts {
		return answer{Error: RefOff}
	}
	closing, why := s.desk.Quit(time.UnixMilli(*req.Until))
	if closing {
		return answer{State: QuitClosing}
	}
	return answer{State: QuitKept, Why: knownQuitWhy(why)}
}

// placeOf is the place an open asks for, its forms checked (approval-lane design-ui.md
// 2.1): a target (bad target when not of its form), or section 4 (approvals) with no
// target nor approval, and its lane, when given, a lane (bad target). Both or neither of
// target and approvals, or a lane with no approvals, is a bad request.
//
// A tab (agent-watch design-status.md 12.3) goes with a target only, not with approval nor
// approvals (bad request); its value is agent only (bad tab).
func placeOf(req request) (Place, string) {
	switch {
	case req.Tab != "" && (req.Approvals || req.Approval || req.Target == ""):
		return Place{}, RefBadRequest
	case req.Tab != "" && req.Tab != TabAgent:
		return Place{}, RefBadTab
	case req.Approvals && (req.Target != "" || req.Approval):
		return Place{}, RefBadRequest
	case req.Approvals:
		if req.ApprovalsLane != "" && !review.ValidLane(req.ApprovalsLane) {
			return Place{}, RefBadTarget
		}
		return Place{Approvals: true, ApprovalsLane: req.ApprovalsLane}, ""
	case req.ApprovalsLane != "":
		return Place{}, RefBadRequest
	case req.Target == "":
		return Place{}, RefBadRequest
	}
	if _, err := readmodel.ParseRemoteTarget(req.Target); err != nil {
		return Place{}, RefBadTarget
	}
	return Place{Target: req.Target, Approval: req.Approval, Tab: req.Tab}, ""
}

// decodeRequest reads one request: no key not known, nothing after it, v 1, op info, where,
// status (with home alone), quit (with home and until alone) or open, and open's from cli or
// mcp:<name>; until goes with quit only.
func decodeRequest(line []byte) (request, bool) {
	var req request
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return request{}, false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return request{}, false
	}
	switch {
	case req.V != 1:
		return request{}, false
	case req.Op == "quit":
		return req, req.Until != nil && *req.Until > 0 && req == request{V: 1, Op: "quit", Home: req.Home, Until: req.Until}
	case req.Until != nil:
		return request{}, false
	case req.Op == "info", req.Op == "where":
		return req, true
	case req == request{V: 1, Op: "status", Home: req.Home}:
		return req, true
	case req.Op == "open" && fromKind(req.From) != "":
		return req, true
	}
	return request{}, false
}

// count counts an open of the kind at now, and reports whether it is within openRate a
// minute.
func (s *Server) count(kind string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.rate[kind][:0]
	for _, t := range s.rate[kind] {
		if now.Sub(t) < openWindow {
			kept = append(kept, t)
		}
	}
	if len(kept) >= openRate {
		s.rate[kind] = kept
		return false
	}
	s.rate[kind] = append(kept, now)
	return true
}

// SetFolder is the folder the TUI runs in from now on (its real path): it left the one it
// started in, which a merge's cleanup removes (#258).
func (s *Server) SetFolder(folder string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.folder = folder
}

// info is the TUI's answer to info (design.md 3.2).
func (s *Server) info() *Info {
	inside, scope, last := s.desk.Info()
	s.mu.Lock()
	folder := s.folder
	s.mu.Unlock()
	if folder == "" {
		folder = s.self.Folder
	}
	if last.IsZero() || last.Before(s.self.Started) {
		last = s.self.Started
	}
	return &Info{PID: s.self.PID, PPID: s.self.PPID, Lane: s.self.Lane, Accepts: s.self.Accepts, Home: s.self.Home,
		Inside: inside, Scope: scope, StartedAt: s.self.Started.Format(time.RFC3339), Folder: folder,
		LastInputAt: last.Format(time.RFC3339)}
}

// where is the TUI's answer to where. With more work trees than maxMarks it refuses, which
// the caller takes as one that may be open.
func (s *Server) where() answer {
	tops := s.desk.Where()
	if len(tops) > maxMarks {
		return answer{Error: RefTooMany}
	}
	marks := make([]string, len(tops))
	for i, top := range tops {
		marks[i] = WorktreeMark(s.self.Home, top)
	}
	return answer{Where: &where{Marks: marks}}
}

// reply writes the answer's one line.
func (s *Server) reply(conn *net.UnixConn, a answer) {
	b, ok := encodeLine(a)
	if !ok || len(b) > maxAnswer {
		return
	}
	_ = conn.SetWriteDeadline(time.Now().Add(readWait))
	_, _ = conn.Write(b)
}

// encodeLine is v as one line of JSON, HTML's characters as they are.
func encodeLine(v any) ([]byte, bool) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}

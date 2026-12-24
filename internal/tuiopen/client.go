//go:build linux || darwin

package tuiopen

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/amasok/yugao/internal/localsock"
)

// The caller's side (design.md 2.3・3.3・4 章).

// errBadAnswer: the TUI's answer is not of the form (exit code 1).
var errBadAnswer = errors.New("the TUI's answer is not of a known form")

// errCut: the connection ended before anything was answered. It is an errBadAnswer, said as
// one, but for those that ask again (quit.go).
var errCut error = cutError{}

type cutError struct{}

func (cutError) Error() string        { return errBadAnswer.Error() }
func (cutError) Is(target error) bool { return target == errBadAnswer }

// List reads the TUIs running with the sockets of dir, home's (design.md 2.3): at most
// listRead sockets, listAtOnce at a time, for listWait in all; at most listKeep that
// answered. A socket of a TUI with no lane whose process is gone is removed.
func List(ctx context.Context, dir, home string) []Running {
	if localsock.CheckDir(dir) != nil {
		return nil
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range ents {
		if pidSockRE.MatchString(e.Name()) || laneSockRE.MatchString(e.Name()) {
			names = append(names, e.Name())
			if len(names) == listRead {
				break
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, listWait)
	defer cancel()
	var (
		mu  sync.Mutex
		out []Running
		wg  sync.WaitGroup
	)
	sem := make(chan struct{}, listAtOnce)
	for _, n := range names {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			r, ok := probe(ctx, dir, n, home)
			if !ok {
				return
			}
			mu.Lock()
			if len(out) < listKeep {
				out = append(out, r)
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

// probe asks the socket name of dir for its TUI's info; a socket with no lane that
// refuses, whose pid has no process, is removed.
func probe(ctx context.Context, dir, name, home string) (Running, bool) {
	path := filepath.Join(dir, name)
	pid, key := 0, ""
	if p, ok := strings.CutSuffix(name, ".sock"); ok && pidSockRE.MatchString(name) {
		pid, _ = strconv.Atoi(p)
	} else {
		key = strings.TrimSuffix(strings.TrimPrefix(name, "l-"), ".sock")
	}
	conn, err := localsock.Dial(ctx, dir, path, dialWait)
	if err != nil {
		if pid > 0 && errors.Is(err, syscall.ECONNREFUSED) && !alive(pid) {
			_ = localsock.RemoveStale(path)
		}
		return Running{}, false
	}
	defer conn.Close()
	r, ok := askInfo(ctx, conn, home, pid, key)
	if !ok {
		return Running{}, false
	}
	r.dir, r.path, r.home = dir, path, home
	return r, true
}

// alive reports whether a process of pid is there (kill 0 not ESRCH).
func alive(pid int) bool {
	return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

// askInfo sends info and checks the answer (design.md 3.3).
func askInfo(ctx context.Context, conn *net.UnixConn, home string, pid int, key string) (Running, bool) {
	peer := peerOf(conn)
	if peer <= 0 {
		return Running{}, false
	}
	a, err := exchange(ctx, conn, request{V: 1, Op: "info", Home: home}, dialWait*3)
	if err != nil {
		return Running{}, false
	}
	return checkInfo(a.Info, home, pid, key, peer, time.Now())
}

// peerOf is conn's peer's pid, read while it is connected (macOS does not give it once
// the peer has closed); 0 when not known, which the callers refuse.
func peerOf(conn *net.UnixConn) int {
	p, err := localsock.PeerPID(conn)
	if err != nil {
		return 0
	}
	return p
}

// Statuses asks each TUI of list for its version and what it is doing (#309,
// openspec/changes/archive/2026-12-24-tui-quit design.md 1.2・2 章), and puts them in list: listAtOnce at a
// time, for listWait in all. A TUI too old to know status, one that does not answer in time
// and a value not of its form leave the field "": not known.
func Statuses(ctx context.Context, list []Running) {
	ctx, cancel := context.WithTimeout(ctx, listWait)
	defer cancel()
	var wg sync.WaitGroup
	defer wg.Wait()
	sem := make(chan struct{}, listAtOnce)
	for i := range list {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			list[i].Version, list[i].Activity = askStatus(ctx, list[i])
		}()
	}
}

// askStatus asks r for its status, on a connection of its own; nothing of an answer by
// another process than r's.
func askStatus(ctx context.Context, r Running) (version, activity string) {
	conn, err := localsock.Dial(ctx, r.dir, r.path, dialWait)
	if err != nil {
		return "", ""
	}
	defer conn.Close()
	if peerOf(conn) != r.PID {
		return "", ""
	}
	a, err := exchange(ctx, conn, request{V: 1, Op: "status", Home: r.home}, dialWait*3)
	if err != nil || a.Error != "" || a.Status == nil {
		return "", ""
	}
	return knownVersion(a.Status.Version), knownActivity(a.Status.Activity)
}

// exchange writes req's line and reads the one line answered, within wait.
func exchange(ctx context.Context, conn *net.UnixConn, req request, wait time.Duration) (answer, error) {
	deadline := time.Now().Add(wait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	b, ok := encodeLine(req)
	if !ok {
		return answer{}, errBadAnswer
	}
	if _, err := conn.Write(b); err != nil {
		return answer{}, err
	}
	line, err := bufio.NewReaderSize(io.LimitReader(conn, maxAnswer+1), maxAnswer+1).ReadSlice('\n')
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return answer{}, fmt.Errorf("%w: %w", errTimeout, err)
		}
		if len(line) == 0 {
			return answer{}, errCut
		}
		return answer{}, errBadAnswer
	}
	if len(line) > maxAnswer {
		return answer{}, errBadAnswer
	}
	var a answer
	dec := json.NewDecoder(bytes.NewReader(line))
	if !req.newerOK() {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(&a); err != nil {
		return answer{}, errBadAnswer
	}
	return a, nil
}

// OpenAt reports whether a TUI running with the sockets of dir may have the work tree of
// mark (WorktreeMark) open (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 3.8), the
// caller's own TUI among them. The answer keeps a worktree from being removed, so what
// cannot be told is yes: a TUI that does not answer, one too old to know the question, one
// of another home, and sockets more than are read. No is only when every socket with a TUI
// behind it said which it has open.
func OpenAt(ctx context.Context, dir, home, mark string) bool {
	if err := localsock.CheckDir(dir); err != nil {
		return !errors.Is(err, fs.ErrNotExist) // (no folder: no TUI ever made a socket)
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, openAtWait)
	defer cancel()
	n := 0
	for _, e := range ents {
		name := e.Name()
		if !pidSockRE.MatchString(name) && !laneSockRE.MatchString(name) {
			continue
		}
		if n++; n > listRead || openAt(ctx, dir, name, home, mark) {
			return true
		}
	}
	return ctx.Err() != nil
}

// openAtWait bounds the whole of OpenAt.
const openAtWait = 5 * time.Second

// openAt asks the TUI of socket name for the work trees it has open.
func openAt(ctx context.Context, dir, name, home, mark string) bool {
	conn, err := localsock.Dial(ctx, dir, filepath.Join(dir, name), dialWait)
	if err != nil {
		// Nobody behind it: refused, or the socket went meanwhile. A lane's TUI that is
		// making its socket again holds its lock.
		if _, serr := os.Lstat(filepath.Join(dir, name)); errors.Is(serr, fs.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
			return laneSockRE.MatchString(name) && lockHeld(filepath.Join(dir, strings.TrimSuffix(name, ".sock")+".lock"))
		}
		return true
	}
	defer conn.Close()
	a, err := exchange(ctx, conn, request{V: 1, Op: "where", Home: home}, dialWait*3)
	if err != nil || a.Where == nil || a.Error != "" {
		return true
	}
	return slices.Contains(a.Where.Marks, mark)
}

// errTimeout: the TUI did not answer in time (exit code 1).
var errTimeout = errors.New("the TUI did not answer in time")

// lockTryGap and lockLooks are the waits of ByLane on a lane whose lock is held and whose
// socket does not answer (design.md 4.2 の 2).
const (
	lockTryGap = 100 * time.Millisecond
	lockLooks  = 2
)

// ByLane finds the TUI of lane (design.md 4.2): its socket only. Not there, with its lock
// not held → not_running (3); held but not answering → not_answering (2); another lane or
// home answering → lane_mismatch / other_home (3).
func ByLane(ctx context.Context, dir, lane, home string) (Running, error) {
	for i := 0; ; i++ {
		r, err := askLane(ctx, dir, lane, home)
		if err == nil {
			return r, nil
		}
		var f *Failure
		if errors.Is(err, errTimeout) && lockHeld(laneLock(dir, lane)) {
			// It listens and holds its lane, but says nothing (design.md 4.2 の 2).
			return Running{}, &Failure{Code: 2, Reason: ReasonNotAnswering}
		}
		if errors.As(err, &f) || !errors.Is(err, localsock.ErrNotThere) && !errors.Is(err, localsock.ErrUnsafe) {
			return Running{}, err
		}
		if !lockHeld(laneLock(dir, lane)) {
			return Running{}, &Failure{Code: 3, Reason: ReasonNotRunning}
		}
		if i >= lockLooks {
			return Running{}, &Failure{Code: 2, Reason: ReasonNotAnswering}
		}
		select {
		case <-ctx.Done():
			return Running{}, ctx.Err()
		case <-time.After(lockTryGap):
		}
	}
}

// askLane asks the socket of lane for its info: the dial's error as it is, a Failure for
// another lane or home, errBadAnswer for an answer not of the form.
func askLane(ctx context.Context, dir, lane, home string) (Running, error) {
	path := laneSock(dir, lane)
	conn, err := localsock.Dial(ctx, dir, path, dialWait)
	if err != nil {
		return Running{}, err
	}
	defer conn.Close()
	peer := peerOf(conn)
	if peer <= 0 {
		return Running{}, errCut
	}
	a, err := exchange(ctx, conn, request{V: 1, Op: "info", Home: home}, dialWait*3)
	if err != nil {
		return Running{}, err
	}
	if a.Info != nil && a.Info.Lane != lane {
		return Running{}, &Failure{Code: 3, Reason: ReasonLaneMismatch}
	}
	if a.Error == RefOtherHome || a.Info != nil && a.Info.Home != home {
		return Running{}, &Failure{Code: 3, Reason: ReasonOtherHome}
	}
	r, ok := checkInfo(a.Info, home, 0, LaneKey(lane), peer, time.Now())
	if !ok {
		return Running{}, errBadAnswer
	}
	r.dir, r.path, r.home = dir, path, home
	return r, nil
}

// lockHeld reports whether another process holds the lock at path (LOCK_SH|LOCK_NB is
// tried, and let go at once when it is taken).
func lockHeld(path string) bool {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return false
	}
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if err == nil {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		return false
	}
	return errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN)
}

// Send gives r the place p (design.md 3 章) and waits sendWait for what it did: its
// state, or a Failure (refused, exit code 2) with the refusal in snake_case. from is cli
// or mcp:<client>. why is why the TUI only kept it (one of the Why words; "" when it is
// not held, and of a TUI that does not say): asked from cli only, since an agent's place is
// always held and what the user is doing is not the agent's to know (open-approval-move
// design.md 4.4).
func Send(ctx context.Context, r Running, p Place, from string) (state, why string, err error) {
	req := request{V: 1, Op: "open", Home: r.home, From: from, Target: p.Target,
		Approval: p.Approval, Approvals: p.Approvals, ApprovalsLane: p.ApprovalsLane, Tab: p.Tab, Why: from == "cli"}
	a, err := sendOpen(ctx, r, req)
	if err == nil && req.Why && a.Error == RefBadRequest && a.State == "" {
		// A TUI too old to know why refused the request's form and took nothing: once more
		// without it (open-approval-move design.md 4.3).
		req.Why = false
		a, err = sendOpen(ctx, r, req)
	}
	if err != nil {
		return "", "", err
	}
	state, err = openState(a, r, p)
	if state == StateHeld && req.Why {
		why = knownWhy(a.Why)
	}
	return state, why, err
}

// sendOpen gives r one request on a connection of its own.
func sendOpen(ctx context.Context, r Running, req request) (answer, error) {
	conn, err := localsock.Dial(ctx, r.dir, r.path, dialWait)
	if err != nil {
		return answer{}, err
	}
	defer conn.Close()
	return exchange(ctx, conn, req, sendWait)
}

// openState is the state r answered of the place p, or why it did not take it.
func openState(a answer, r Running, p Place) (string, error) {
	switch {
	case a.Info != nil:
		return "", errBadAnswer
	case a.Error != "" && a.State == "":
		switch a.Error {
		case RefBadRequest, RefOtherHome, RefTooMany, RefOff, RefBadTarget, RefOtherRepo, RefNotRegistered, RefBadTab:
			rr := r
			detail := Detail(a.Error)
			if a.Error == RefBadRequest && p.Tab != "" && p.Target != "" && !p.Approval && !p.Approvals && p.ApprovalsLane == "" {
				// A TUI too old to know tab refuses its key (design-status.md 12.3): said
				// as such, and not sent again without it.
				detail = DetailOldTUI
			}
			return "", &Failure{Code: 2, Reason: ReasonRefused, Detail: detail, Running: &rr}
		}
		return "", errBadAnswer
	}
	switch a.State {
	case StateOpened, StateHeld, StateQueued:
		return a.State, nil
	}
	return "", errBadAnswer
}

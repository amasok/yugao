//go:build linux || darwin

package tuiopen

import (
	"context"
	"errors"
	"io"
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
	"github.com/amasok/yugao/internal/readmodel"
)

// The caller's side of quit (`yugao tui quit`, Issue #308, openspec/changes/archive/2026-12-24-tui-quit
// design.md 4・5 章).

// quitWaits are the waits of Quit (design.md 4.3; the tests make them short).
type quitWaits struct {
	until  time.Duration // the TUI may decide to close till this from the asking
	answer time.Duration // its answer (more than until)
	end    time.Duration // its process's end, once it answered closing
	lane   time.Duration // its lane's lock let go, once it ended
	gap    time.Duration // before asking again
}

var defaultQuitWaits = quitWaits{until: 1500 * time.Millisecond, answer: 3500 * time.Millisecond,
	end: 10 * time.Second, lane: time.Second, gap: lockTryGap}

// laneLookGap is between the looks at the lane's lock after the TUI ended.
const laneLookGap = 20 * time.Millisecond

// Quit asks r to end when nothing would be lost, and waits till its process ended and its
// lane is free (closed), or says why it stays. err is an answer not of the form.
func Quit(ctx context.Context, r Running) (readmodel.TUIQuit, error) {
	return quitWith(ctx, r, defaultQuitWaits)
}

func quitWith(ctx context.Context, r Running, w quitWaits) (readmodel.TUIQuit, error) {
	is := func(state, reason string) (readmodel.TUIQuit, error) {
		out := readmodel.TUIQuit{V: 1, State: state, Reason: reason, PID: r.PID, Lane: r.Lane}
		if state == QuitNotRunning {
			out.PID = 0
		}
		return out, nil
	}
	for looks, cuts := 0, 0; ; {
		conn, err := localsock.Dial(ctx, r.dir, r.path, dialWait)
		switch {
		case err == nil:
		case ctx.Err() != nil:
			return readmodel.TUIQuit{}, ctx.Err()
		case !nobody(err):
			return is(QuitKept, QuitNotAnswering)
		case !r.there():
			return is(QuitNotRunning, "")
		case looks == lockLooks:
			return is(QuitKept, QuitNotAnswering)
		default: // (its socket is being made again, or it is ending by itself)
			looks++
			if err := sleep(ctx, w.gap); err != nil {
				return readmodel.TUIQuit{}, err
			}
			continue
		}
		stop := context.AfterFunc(ctx, func() { _ = conn.Close() }) // (ends every wait on it)
		out, err := r.quitOn(ctx, conn, w)
		stop()
		_ = conn.Close()
		if ctx.Err() != nil {
			return readmodel.TUIQuit{}, ctx.Err()
		}
		if !isCut(err) {
			if err != nil {
				return readmodel.TUIQuit{}, err
			}
			return is(out.State, out.Reason)
		}
		// Ended before it answered: the user closed it just then, or it answers too many at
		// once. Once more; it is gone, or it does not answer.
		if cuts++; cuts > 1 {
			return is(QuitKept, QuitNotAnswering)
		}
		if err := sleep(ctx, w.gap); err != nil {
			return readmodel.TUIQuit{}, err
		}
	}
}

// quitOn asks r on conn: errCut when it ended with no answer.
func (r Running) quitOn(ctx context.Context, conn *net.UnixConn, w quitWaits) (readmodel.TUIQuit, error) {
	is := func(state, reason string) (readmodel.TUIQuit, error) {
		return readmodel.TUIQuit{State: state, Reason: reason}, nil
	}
	switch peer := peerOf(conn); {
	case peer <= 0:
		return readmodel.TUIQuit{}, errCut // (closed already: macOS gives no pid then)
	case peer != r.PID:
		return is(QuitNotRunning, "") // another TUI took its place: nothing is sent to it
	}
	until := time.Now().Add(w.until).UnixMilli()
	a, err := exchange(ctx, conn, request{V: 1, Op: "quit", Home: r.home, Until: &until}, w.answer)
	switch {
	case errors.Is(err, errTimeout):
		return is(QuitKept, QuitNotAnswering)
	case err != nil:
		return readmodel.TUIQuit{}, err
	case a.Error != "" && a.State != "":
		return readmodel.TUIQuit{}, errBadAnswer
	case a.Error == RefBadRequest:
		return is(QuitKept, QuitOldTUI) // (too old to know quit: it took nothing)
	case a.Error == RefOff:
		return is(QuitKept, QuitOff)
	case a.Error == RefOtherHome:
		return is(QuitNotRunning, ReasonOtherHome)
	case a.State == QuitKept:
		return is(QuitKept, knownQuitWhy(a.Why))
	case a.State != QuitClosing:
		return readmodel.TUIQuit{}, errBadAnswer
	}
	if !ended(conn, w.end) {
		return is(QuitClosing, "")
	}
	// The TUI lets its lane go before it ends: one still held is another TUI's, started
	// meanwhile.
	for end := time.Now().Add(w.lane); r.laneHeld() && time.Now().Before(end); {
		if err := sleep(ctx, laneLookGap); err != nil {
			return readmodel.TUIQuit{}, err
		}
	}
	return is(QuitClosed, "")
}

// ended waits for the end of the process at conn's other end, which closes it (design.md
// 4.1): not by its pid, which another process may get.
func ended(conn *net.UnixConn, wait time.Duration) bool {
	_ = conn.SetReadDeadline(time.Now().Add(wait))
	_, err := io.Copy(io.Discard, conn)
	return err == nil || errors.Is(err, syscall.ECONNRESET)
}

// laneHeld reports whether the lock of r's lane is held.
func (r Running) laneHeld() bool { return r.Lane != "" && lockHeld(laneLock(r.dir, r.Lane)) }

// there reports whether r may still be there though nobody was met at its socket: its lane is
// held, or its socket and its process are there (a connection closed at once has no peer to
// check on macOS, and looks unsafe).
func (r Running) there() bool { return r.laneHeld() || ownSocketAt(r.path) && alive(r.PID) }

// ownSocketAt reports whether a socket of the user's own is at path.
func ownSocketAt(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && localsock.OwnSocket(fi)
}

// nobody reports whether err of a dial says that nobody is at the socket, not that who is
// there does not answer (stopped, or its queue full).
func nobody(err error) bool {
	var ne net.Error
	return !(errors.As(err, &ne) && ne.Timeout()) && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, syscall.EAGAIN)
}

// isCut reports whether err is a connection that ended before it was answered.
func isCut(err error) bool {
	return errors.Is(err, errCut) || errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ENOTCONN)
}

// sleep waits d, or till ctx ends (its error).
func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// QuitLane finds the TUI of lane to close, as ByLane does; ok is false when it cannot be
// asked, and out says why.
func QuitLane(ctx context.Context, dir, lane, home string) (r Running, out readmodel.TUIQuit, ok bool, err error) {
	is := func(state, reason string) (Running, readmodel.TUIQuit, bool, error) {
		return Running{}, readmodel.TUIQuit{V: 1, State: state, Reason: reason, Lane: lane}, false, nil
	}
	r, err = ByLane(ctx, dir, lane, home)
	if isCut(err) {
		if err := sleep(ctx, lockTryGap); err != nil {
			return Running{}, out, false, err
		}
		r, err = ByLane(ctx, dir, lane, home)
	}
	var f *Failure
	switch {
	case err == nil:
		return r, out, true, nil
	case errors.As(err, &f) && f.Reason == ReasonNotRunning:
		return is(QuitNotRunning, "")
	case errors.As(err, &f) && f.Reason != ReasonNotAnswering:
		return is(QuitNotRunning, f.Reason)
	case f != nil, isCut(err), errors.Is(err, errTimeout):
		return is(QuitKept, QuitNotAnswering)
	}
	return Running{}, out, false, err
}

// Silent are the pids of the TUIs with no lane that are there and not in list, which List
// leaves out: a socket somebody listens on, of a process running, that does not answer info
// (or not in time, or not in its form). One that answers for another home is another's. What
// cannot be asked (more than listRead sockets, no time left) is taken as there.
func Silent(ctx context.Context, dir, home string, list []Running) []int {
	if localsock.CheckDir(dir) != nil {
		return nil
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, listWait)
	defer cancel()
	var (
		mu  sync.Mutex
		out []int
		wg  sync.WaitGroup
	)
	add := func(pid int) { mu.Lock(); out = append(out, pid); mu.Unlock() }
	sem := make(chan struct{}, listAtOnce)
	asked := 0
	for _, e := range ents {
		if !pidSockRE.MatchString(e.Name()) {
			continue
		}
		pid, _ := strconv.Atoi(strings.TrimSuffix(e.Name(), ".sock"))
		if slices.ContainsFunc(list, func(r Running) bool { return r.PID == pid }) || !alive(pid) {
			continue
		}
		if asked++; asked > listRead {
			add(pid)
			continue
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			add(pid)
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if silent(ctx, dir, filepath.Join(dir, e.Name()), home) {
				add(pid)
			}
		}()
	}
	wg.Wait()
	slices.Sort(out)
	return out
}

// silent asks the TUI at path for its info.
func silent(ctx context.Context, dir, path, home string) bool {
	conn, err := localsock.Dial(ctx, dir, path, dialWait)
	if err != nil {
		// (unsafe: see there)
		return ctx.Err() != nil || !nobody(err) || errors.Is(err, localsock.ErrUnsafe) && ownSocketAt(path)
	}
	defer conn.Close()
	a, err := exchange(ctx, conn, request{V: 1, Op: "info", Home: home}, dialWait*3)
	return err != nil || a.Error != RefOtherHome && (a.Info == nil || a.Info.Home == home)
}

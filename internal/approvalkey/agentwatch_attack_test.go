package approvalkey

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Attacks on the record of the agents' waits (openspec/changes/archive/2026-12-22-agent-watch design-status.md
// 10.2, 10.6): swapped, linked and oversized files, thinning at its edge, ends of a key
// another took, and many writers.

func watchStateDir(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestAgentWatchAttackThinEdge(t *testing.T) {
	t.Parallel()
	a, _ := newWatches(t)
	w := aWatch("agent:mcp:x", "", watchT0)
	if ok, err := a.Mark(w, watchT0); !ok || err != nil {
		t.Fatal(ok, err)
	}
	next := func(d time.Duration) WatchRecord { return aWatch("agent:mcp:x", "", watchT0.Add(d)) }
	if ok, _ := a.Mark(next(10*time.Second-time.Nanosecond), watchT0.Add(10*time.Second-time.Nanosecond)); ok {
		t.Error("a start 9.999999999 s after was written")
	}
	if ok, err := a.Mark(next(10*time.Second), watchT0.Add(10*time.Second)); !ok || err != nil {
		t.Errorf("a start 10 s after was thinned: %v %v", ok, err)
	}
}

func TestAgentWatchAttackExpiredStartNotThinned(t *testing.T) {
	t.Parallel()
	a, _ := newWatches(t)
	w := aWatch("agent:mcp:x", "", watchT0)
	w.Until = watchT0.Add(2 * time.Second) // a wait of 2 s, gone after
	if ok, _ := a.Mark(w, watchT0); !ok {
		t.Fatal("first")
	}
	// 3 s later (inside 10 s) the first wait is over: the next start is written.
	n := aWatch("agent:mcp:x", "", watchT0.Add(3*time.Second))
	if ok, _ := a.Mark(n, n.Since); !ok {
		t.Error("a start after the earlier wait's until was thinned")
	}
}

func TestAgentWatchAttackThinKeysAreSeparate(t *testing.T) {
	t.Parallel()
	a, _ := newWatches(t)
	for i, w := range []WatchRecord{
		aWatch("agent:mcp:x", "", watchT0),
		aWatch("agent:mcp:y", "", watchT0),      // another writer
		aWatch("agent:mcp:x", "prj-a", watchT0), // another lane
		{Scope: "acme/web", Writer: "agent:mcp:x", Via: WatchViaRequest, Since: watchT0, Until: watchT0.Add(time.Minute)}, // another repository
		{Scope: "acme/api", Writer: "agent:mcp:x", Via: WatchViaReview, Change: "chg_01HZZZZZZZZZZZZZZZZZZZZZZZ", Since: watchT0, Until: watchT0.Add(time.Minute)},
	} {
		if ok, err := a.Mark(w, watchT0); !ok || err != nil {
			t.Errorf("%d: %v %v", i, ok, err)
		}
	}
	if got := a.Read(); len(got) != 5 {
		t.Errorf("%d records, want 5", len(got))
	}
}

// An end of a wait whose key another wait took is not written over the other; and an end
// with no start is not written at all.
func TestAgentWatchAttackLateEndOfTakenKey(t *testing.T) {
	t.Parallel()
	a, _ := newWatches(t)
	first := aWatch("agent:mcp:x", "", watchT0)
	if ok, _ := a.Mark(first, watchT0); !ok {
		t.Fatal("first")
	}
	second := aWatch("agent:mcp:x", "", watchT0.Add(20*time.Second))
	if ok, _ := a.Mark(second, second.Since); !ok {
		t.Fatal("second")
	}
	late := first
	late.Ended = watchT0.Add(30 * time.Second)
	if ok, err := a.Mark(late, late.Ended); ok || err != nil {
		t.Errorf("late end written: %v %v", ok, err)
	}
	got := a.Read()
	if len(got) != 1 || !got[0].Since.Equal(second.Since) || !got[0].Ended.IsZero() {
		t.Errorf("second was overwritten: %+v", got)
	}
	orphan := aWatch("agent:mcp:z", "", watchT0)
	orphan.Ended = watchT0.Add(time.Second)
	if ok, err := a.Mark(orphan, orphan.Ended); ok || err != nil {
		t.Errorf("an end with no start: %v %v", ok, err)
	}
	if got := a.Read(); len(got) != 1 {
		t.Errorf("an orphan end was recorded: %+v", got)
	}
}

func TestAgentWatchAttackInvalidMarkWritesNothing(t *testing.T) {
	t.Parallel()
	a, p := newWatches(t)
	for name, w := range map[string]WatchRecord{
		"user":         aWatch("user:tui", "", watchT0),
		"only prefix":  aWatch("agent:", "", watchT0),
		"bad utf8":     aWatch("agent:mcp:\xff\xfe", "", watchT0),
		"no scope":     {Writer: "agent:cli", Via: WatchViaRequest, Since: watchT0, Until: watchT0.Add(time.Minute)},
		"long wait":    {Scope: "a/b", Writer: "agent:cli", Via: WatchViaRequest, Since: watchT0, Until: watchT0.Add(31 * time.Minute)},
		"ended before": {Scope: "a/b", Writer: "agent:cli", Via: WatchViaRequest, Since: watchT0, Until: watchT0.Add(time.Minute), Ended: watchT0.Add(-time.Second)},
		"scope dots":   {Scope: "a/b c", Writer: "agent:cli", Via: WatchViaRequest, Since: watchT0, Until: watchT0.Add(time.Minute)},
		"scope slash":  {Scope: "/b", Writer: "agent:cli", Via: WatchViaRequest, Since: watchT0, Until: watchT0.Add(time.Minute)},
		"zero since":   {Scope: "a/b", Writer: "agent:cli", Via: WatchViaRequest},
	} {
		if ok, err := a.Mark(w, watchT0); ok || err != nil {
			t.Errorf("%s: wrote %v %v", name, ok, err)
		}
	}
	if _, err := os.Lstat(p); err == nil {
		t.Error("a file was made by records not of their form")
	}
}

func TestAgentWatchAttackWriterClip(t *testing.T) {
	t.Parallel()
	for _, n := range []int{126, 127, 128, 129, 130} {
		s := "agent:mcp:" + strings.Repeat("あ", 60)
		s = s[:10] + strings.Repeat("a", n-10-3) + strings.Repeat("あ", 5)
		got := ClipWatchWriter(s)
		if len(got) > MaxWatchWriter || !strings.HasPrefix(s, got) {
			t.Errorf("n=%d: clip = %d bytes %q", n, len(got), got)
		}
		if !validWatchWriter(got) {
			t.Errorf("n=%d: clipped writer is not valid: %q", n, got)
		}
	}
	// A client's name that is all control characters is kept (the screens clean it).
	if got := ClipWatchWriter("agent:mcp:" + strings.Repeat("\x1b", 300)); len(got) != MaxWatchWriter {
		t.Errorf("len = %d", len(got))
	}
}

func TestAgentWatchAttackDuplicatesAndOver64InFile(t *testing.T) {
	t.Parallel()
	a, p := newWatches(t)
	watchStateDir(t, p)
	var lines []watchLine
	for i := range 100 {
		lines = append(lines, lineOf(aWatch(fmt.Sprintf("agent:mcp:c%d", i), "", watchT0.Add(time.Duration(i)*time.Second))))
	}
	// A key twice: the first is kept.
	dup := lineOf(aWatch("agent:mcp:c0", "", watchT0.Add(time.Hour)))
	lines = append([]watchLine{dup}, lines...)
	b, _ := json.Marshal(watchDoc{V: 1, Watches: lines})
	mustWrite(t, p, b, 0o600)
	got := a.Read()
	if len(got) != MaxAgentWatches {
		t.Fatalf("%d records", len(got))
	}
	n := 0
	for _, r := range got {
		if r.Writer == "agent:mcp:c0" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("c0 appears %d times", n)
	}
}

// Records that are as large as they may be: the file never passes 64 KiB, and a Read of what
// was written is never none.
func TestAgentWatchAttackSizeBound(t *testing.T) {
	t.Parallel()
	a, p := newWatches(t)
	big := "agent:mcp:" + strings.Repeat("\x1b", MaxWatchWriter-10) // 6 bytes each when escaped
	for i := range 80 {
		w := aWatch(big+fmt.Sprintf("%03d", i%10), "", watchT0.Add(time.Duration(i)*time.Minute))
		w.Writer = ClipWatchWriter(w.Writer)
		w.Scope = "o" + strings.Repeat("w", 100) + "/" + strings.Repeat("n", 100)
		w.Writer = fmt.Sprintf("agent:mcp:%02d", i) + strings.Repeat("\x1b", MaxWatchWriter-12)
		w.Until = w.Since.Add(time.Minute)
		if _, err := a.Mark(w, w.Since); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Size() > maxAgentWatchDoc {
			t.Fatalf("%d: file is %d bytes", i, fi.Size())
		}
		if got := a.Read(); len(got) == 0 {
			t.Fatalf("%d: the file written reads as none (%d bytes)", i, fi.Size())
		}
	}
	got := a.Read()
	if len(got) == 0 || !strings.HasPrefix(got[0].Writer, "agent:mcp:79") {
		t.Errorf("newest is not first: %d records", len(got))
	}
}

func TestAgentWatchAttackFIFOInPlace(t *testing.T) {
	t.Parallel()
	a, p := newWatches(t)
	watchStateDir(t, p)
	if err := mkfifo(p); err != nil {
		t.Skip(err)
	}
	done := make(chan []WatchRecord, 1)
	go func() { done <- a.Read() }()
	select {
	case got := <-done:
		if len(got) != 0 {
			t.Errorf("read = %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Read blocked on a FIFO")
	}
	mdone := make(chan error, 1)
	go func() {
		_, err := a.Mark(aWatch("agent:mcp:x", "", watchT0), watchT0)
		mdone <- err
	}()
	select {
	case err := <-mdone:
		if err != nil {
			t.Fatalf("mark over a FIFO: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Mark blocked on a FIFO")
	}
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		t.Errorf("not replaced: %v %v", fi, err)
	}
}

func TestAgentWatchAttackDirectoryIsALink(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(watchDoc{V: 1, Watches: []watchLine{lineOf(aWatch("agent:mcp:x", "", watchT0))}})
	mustWrite(t, filepath.Join(real, AgentWatchFile), b, 0o600)
	link := filepath.Join(base, "state")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	a := NewAgentWatches(filepath.Join(link, AgentWatchFile), NoRepo())
	if got := a.Read(); len(got) != 0 {
		t.Errorf("read through a linked folder: %+v", got)
	}
	if ok, err := a.Mark(aWatch("agent:mcp:y", "", watchT0), watchT0); ok || err == nil {
		t.Errorf("mark through a linked folder: %v %v", ok, err)
	}
	if got, _ := os.ReadFile(filepath.Join(real, AgentWatchFile)); strings.Contains(string(got), "agent:mcp:y") {
		t.Error("written through the link")
	}
}

func TestAgentWatchAttackFolderOthersCanWrite(t *testing.T) {
	t.Parallel()
	a, p := newWatches(t)
	watchStateDir(t, p)
	if err := os.Chmod(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(watchDoc{V: 1, Watches: []watchLine{lineOf(aWatch("agent:mcp:x", "", watchT0))}})
	mustWrite(t, p, b, 0o600)
	if got := a.Read(); len(got) != 0 && checkPerms {
		t.Errorf("read from a folder others write: %+v", got)
	}
	if ok, err := a.Mark(aWatch("agent:mcp:y", "", watchT0), watchT0); ok && checkPerms {
		t.Errorf("wrote into a folder others write: %v %v", ok, err)
	}
}

func TestAgentWatchAttackLockIsALink(t *testing.T) {
	t.Parallel()
	a, p := newWatches(t)
	watchStateDir(t, p)
	victim := filepath.Join(t.TempDir(), "victim")
	mustWrite(t, victim, []byte("keep me"), 0o600)
	if err := os.Symlink(victim, p+".lock"); err != nil {
		t.Skip(err)
	}
	_, _ = a.Mark(aWatch("agent:mcp:x", "", watchT0), watchT0)
	if b, _ := os.ReadFile(victim); string(b) != "keep me" {
		t.Errorf("victim = %q", b)
	}
}

// A file swapped for another of the same size and time is read again (the cache is of the
// file's identity, not only of its size and time).
func TestAgentWatchAttackReadCacheSwapped(t *testing.T) {
	t.Parallel()
	a, p := newWatches(t)
	watchStateDir(t, p)
	mk := func(writer string) []byte {
		b, _ := json.Marshal(watchDoc{V: 1, Watches: []watchLine{lineOf(aWatch(writer, "", watchT0))}})
		return b
	}
	mustWrite(t, p, mk("agent:mcp:aaa"), 0o600)
	mt := time.Now().Add(-time.Hour).Truncate(time.Second)
	_ = os.Chtimes(p, mt, mt)
	if got := a.Read(); len(got) != 1 || got[0].Writer != "agent:mcp:aaa" {
		t.Fatalf("first = %+v", got)
	}
	tmp := p + ".swap"
	mustWrite(t, tmp, mk("agent:mcp:bbb"), 0o600)
	_ = os.Chtimes(tmp, mt, mt)
	if err := os.Rename(tmp, p); err != nil {
		t.Fatal(err)
	}
	if got := a.Read(); len(got) != 1 || got[0].Writer != "agent:mcp:bbb" {
		t.Errorf("stale after a swap: %+v", got)
	}
	// Removed: none. A link put in its place: none (not the cached).
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if got := a.Read(); len(got) != 0 {
		t.Errorf("after removal: %+v", got)
	}
}

func TestAgentWatchAttackReadReturnsACopy(t *testing.T) {
	t.Parallel()
	a, _ := newWatches(t)
	if ok, _ := a.Mark(aWatch("agent:mcp:x", "", watchT0), watchT0); !ok {
		t.Fatal("mark")
	}
	got := a.Read()
	got[0].Writer = "agent:mcp:tampered"
	if again := a.Read(); again[0].Writer != "agent:mcp:x" {
		t.Errorf("the cache was changed through a result: %+v", again)
	}
}

func TestAgentWatchAttackNoLeftovers(t *testing.T) {
	t.Parallel()
	a, p := newWatches(t)
	for i := range 20 {
		w := aWatch(fmt.Sprintf("agent:mcp:c%d", i), "", watchT0)
		if _, err := a.Mark(w, watchT0); err != nil {
			t.Fatal(err)
		}
	}
	es, _ := os.ReadDir(filepath.Dir(p))
	for _, e := range es {
		if strings.HasPrefix(e.Name(), ".agent-watch-") {
			t.Errorf("a temporary file is left: %s", e.Name())
		}
	}
}

// Many processes' worth of starts, ends and reads of the same keys at once: the record is
// always of its form, and the same key's start within 10 s is written exactly once.
func TestAgentWatchAttackConcurrentSameKey(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "state")
	p := filepath.Join(dir, AgentWatchFile)
	var wrote atomic.Int32
	var wg sync.WaitGroup
	for range 24 {
		wg.Go(func() {
			a := NewAgentWatches(p, NoRepo())
			w := aWatch("agent:mcp:same", "prj-a", watchT0.Add(time.Second))
			ok, err := a.Mark(w, w.Since)
			if err != nil {
				t.Error(err)
			}
			if ok {
				wrote.Add(1)
			}
			_ = a.Read()
		})
	}
	wg.Wait()
	if n := wrote.Load(); n != 1 {
		t.Errorf("%d starts of the same key written, want 1", n)
	}
	if got := NewAgentWatches(p, NoRepo()).Read(); len(got) != 1 {
		t.Errorf("%d records", len(got))
	}
}

func TestAgentWatchAttackConcurrentStartsEndsAndReads(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "state")
	p := filepath.Join(dir, AgentWatchFile)
	shared := NewAgentWatches(p, NoRepo())
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				for _, r := range shared.Read() {
					if !r.valid() {
						t.Errorf("a record not of its form was read: %+v", r)
						return
					}
				}
			}
		})
	}
	var writers sync.WaitGroup
	for i := range 12 {
		writers.Go(func() {
			a := NewAgentWatches(p, NoRepo())
			w := aWatch(fmt.Sprintf("agent:mcp:c%d", i), "", watchT0)
			if _, err := a.Mark(w, w.Since); err != nil {
				t.Error(err)
				return
			}
			e := w
			e.Ended = w.Since.Add(time.Second)
			if ok, err := a.Mark(e, e.Ended); !ok || err != nil {
				t.Errorf("end of %d: %v %v", i, ok, err)
			}
		})
	}
	writers.Wait()
	close(stop)
	wg.Wait()
	got := NewAgentWatches(p, NoRepo()).Read()
	if len(got) != 12 {
		t.Fatalf("%d records, want 12", len(got))
	}
	for _, r := range got {
		if r.Ended.IsZero() {
			t.Errorf("an end was lost: %+v", r)
		}
	}
}

// The clock goes back (a set clock, a sleep): a start is not hidden by an earlier record of
// the same key whose time is in the future.
func TestAgentWatchAttackClockGoesBack(t *testing.T) {
	t.Parallel()
	a, _ := newWatches(t)
	future := aWatch("agent:mcp:x", "", watchT0.Add(time.Hour))
	if ok, _ := a.Mark(future, future.Since); !ok {
		t.Fatal("first")
	}
	now := watchT0 // an hour back
	w := aWatch("agent:mcp:x", "", now)
	if ok, err := a.Mark(w, now); !ok || err != nil {
		t.Errorf("a start after the clock went back was thinned for the old record's whole length: %v %v", ok, err)
	}
}

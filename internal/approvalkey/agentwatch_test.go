package approvalkey

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// The record of the agents' waits (openspec/changes/archive/2026-12-22-agent-watch design-status.md 10.2).

func newWatches(t *testing.T) (*AgentWatches, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "state")
	p := filepath.Join(dir, AgentWatchFile)
	return NewAgentWatches(p, NoRepo()), p
}

var watchT0 = time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)

func aWatch(writer, lane string, since time.Time) WatchRecord {
	return WatchRecord{Scope: "acme/api", Writer: writer, Via: WatchViaRequest, Lane: lane, Since: since, Until: since.Add(5 * time.Minute)}
}

func TestAgentWatchStartEndAndThin(t *testing.T) {
	t.Parallel()
	a, p := newWatches(t)
	w := aWatch("agent:mcp:claude-code", "prj-a", watchT0)
	if ok, err := a.Mark(w, watchT0); !ok || err != nil {
		t.Fatalf("start: %v %v", ok, err)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("file mode: %v %v", fi, err)
		}
	}
	// A second start of the same key within 10 seconds is thinned.
	w2 := aWatch("agent:mcp:claude-code", "prj-a", watchT0.Add(9*time.Second))
	if ok, err := a.Mark(w2, w2.Since); ok || err != nil {
		t.Errorf("start within 10 s: %v %v", ok, err)
	}
	// The end of the first is written over it.
	end := w
	end.Ended, end.Idle = watchT0.Add(time.Minute), true
	if ok, err := a.Mark(end, end.Ended); !ok || err != nil {
		t.Errorf("end: %v %v", ok, err)
	}
	got := a.Read()
	if len(got) != 1 || !got[0].Idle || !got[0].Ended.Equal(end.Ended) || got[0].Via != WatchViaRequest || got[0].Lane != "prj-a" {
		t.Fatalf("read = %+v", got)
	}
	// After an end, a start is written at once.
	w3 := aWatch("agent:mcp:claude-code", "prj-a", end.Ended.Add(time.Second))
	if ok, _ := a.Mark(w3, w3.Since); !ok {
		t.Error("a start after an end was thinned")
	}
	// The end of a start another wait took over is not written.
	if ok, _ := a.Mark(end, end.Ended.Add(2*time.Second)); ok {
		t.Error("an old end was written over a newer start")
	}
	if got := a.Read(); len(got) != 1 || !got[0].Ended.IsZero() || !got[0].Since.Equal(w3.Since) {
		t.Errorf("read = %+v", got)
	}
	// After 10 seconds, the same key is written again.
	w4 := aWatch("agent:mcp:claude-code", "prj-a", w3.Since.Add(11*time.Second))
	if ok, _ := a.Mark(w4, w4.Since); !ok {
		t.Error("a start after 10 seconds was thinned")
	}
}

func TestAgentWatchKeepsNewest64(t *testing.T) {
	t.Parallel()
	a, _ := newWatches(t)
	for i := range 70 {
		w := aWatch(fmt.Sprintf("agent:mcp:c%d", i), "", watchT0.Add(time.Duration(i)*time.Second))
		if ok, err := a.Mark(w, w.Since); !ok || err != nil {
			t.Fatalf("%d: %v %v", i, ok, err)
		}
	}
	got := a.Read()
	if len(got) != MaxAgentWatches {
		t.Fatalf("%d records", len(got))
	}
	for _, r := range got {
		if r.Writer == "agent:mcp:c0" || r.Writer == "agent:mcp:c5" {
			t.Errorf("an oldest one was kept: %s", r.Writer)
		}
	}
}

func TestAgentWatchBadFiles(t *testing.T) {
	t.Parallel()
	for name, write := range map[string]func(t *testing.T, p string){
		"not JSON":  func(t *testing.T, p string) { mustWrite(t, p, []byte("{nope"), 0o600) },
		"version 2": func(t *testing.T, p string) { mustWrite(t, p, []byte(`{"v":2,"watches":[]}`), 0o600) },
		"too large": func(t *testing.T, p string) {
			mustWrite(t, p, []byte(`{"v":1,"watches":[],"pad":"`+strings.Repeat("x", 1<<20)+`"}`), 0o600)
		},
		"a symbolic link": func(t *testing.T, p string) {
			target := filepath.Join(filepath.Dir(filepath.Dir(p)), "target.json")
			b, _ := json.Marshal(watchDoc{V: 1, Watches: []watchLine{lineOf(aWatch("agent:mcp:x", "", watchT0))}})
			mustWrite(t, target, b, 0o600)
			if err := os.Symlink(target, p); err != nil {
				t.Skip(err)
			}
		},
		"others may read it": func(t *testing.T, p string) {
			b, _ := json.Marshal(watchDoc{V: 1, Watches: []watchLine{lineOf(aWatch("agent:mcp:x", "", watchT0))}})
			mustWrite(t, p, b, 0o644)
		},
	} {
		t.Run(name, func(t *testing.T) {
			if name == "others may read it" && runtime.GOOS == "windows" {
				t.Skip("no mode bits")
			}
			a, p := newWatches(t)
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			write(t, p)
			if got := a.Read(); len(got) != 0 {
				t.Errorf("read = %+v, want none", got)
			}
			// Written anew: a link is replaced, never followed.
			w := aWatch("agent:mcp:y", "", watchT0)
			if ok, err := a.Mark(w, watchT0); !ok || err != nil {
				t.Fatalf("mark: %v %v", ok, err)
			}
			fi, err := os.Lstat(p)
			if err != nil || !fi.Mode().IsRegular() {
				t.Fatalf("not a regular file now: %v %v", fi, err)
			}
			if got := a.Read(); len(got) != 1 || got[0].Writer != "agent:mcp:y" {
				t.Errorf("read after = %+v", got)
			}
			if name == "a symbolic link" {
				b, _ := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(p)), "target.json"))
				if strings.Contains(string(b), "agent:mcp:y") {
					t.Error("the link's target was written")
				}
			}
		})
	}
}

func TestAgentWatchDropsRecordsNotOfTheirForm(t *testing.T) {
	t.Parallel()
	a, p := newWatches(t)
	ok := lineOf(aWatch("agent:mcp:ok", "prj-a", watchT0))
	bad := func(f func(l *watchLine)) watchLine { l := ok; f(&l); return l }
	lines := []watchLine{
		ok,
		bad(func(l *watchLine) { l.Writer = "user:tui" }),
		bad(func(l *watchLine) { l.Writer = "agent:mcp:" + strings.Repeat("x", 200) }),
		bad(func(l *watchLine) { l.Scope = "acme" }),
		bad(func(l *watchLine) { l.Scope = "acme/api/x" }),
		bad(func(l *watchLine) { l.Via = "rm -rf" }),
		bad(func(l *watchLine) { l.Lane = "-bad" }),
		bad(func(l *watchLine) { l.ServerLane = "a b" }),
		bad(func(l *watchLine) { l.Change = "pr:1" }),
		bad(func(l *watchLine) { l.Since = "yesterday" }),
		bad(func(l *watchLine) { l.Until = watchT0.Add(-time.Second).Format(time.RFC3339) }),
		bad(func(l *watchLine) { l.Until = watchT0.Add(31 * time.Minute).Format(time.RFC3339) }),
		bad(func(l *watchLine) { l.Ended = watchT0.Add(-time.Second).Format(time.RFC3339) }),
	}
	b, _ := json.Marshal(watchDoc{V: 1, Watches: lines})
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, p, b, 0o600)
	got := a.Read()
	if len(got) != 1 || got[0].Writer != "agent:mcp:ok" {
		t.Errorf("read = %+v", got)
	}
	// A writer with control characters is kept as written (the screens clean it), and a
	// long one is cut to 128 bytes on writing.
	long := aWatch("agent:mcp:\x1b[2J"+strings.Repeat("あ", 100), "", watchT0)
	if ok, err := a.Mark(long, watchT0); !ok || err != nil {
		t.Fatalf("mark: %v %v", ok, err)
	}
	for _, r := range a.Read() {
		if strings.HasPrefix(r.Writer, "agent:mcp:\x1b") && len(r.Writer) > MaxWatchWriter {
			t.Errorf("writer of %d bytes", len(r.Writer))
		}
	}
}

func TestAgentWatchConcurrentMarks(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "state")
	p := filepath.Join(dir, AgentWatchFile)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			a := NewAgentWatches(p, NoRepo()) // as separate processes would
			w := aWatch(fmt.Sprintf("agent:mcp:c%d", i), "", watchT0)
			if _, err := a.Mark(w, watchT0); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := NewAgentWatches(p, NoRepo()).Read(); len(got) != 16 {
		t.Errorf("%d records, want 16 (a write lost)", len(got))
	}
}

func mustWrite(t *testing.T, p string, b []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(p, b, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
}

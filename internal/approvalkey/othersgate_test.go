package approvalkey

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// The gap's file of the status's reviews (openspec/changes/archive/2026-12-08-status-reviews design.md 3.1).

func TestOthersGateRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	g := NewOthersGate(filepath.Join(dir, OthersReadFile), NoRepo())
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	err := g.Update(func(r *OthersRecord) bool {
		if len(r.Reads) != 0 {
			t.Fatalf("new file: %+v", r)
		}
		r.Reads["k"] = at
		r.Until, r.BackoffSec = at.Add(time.Minute), 60
		r.Rate = OthersRate{Remaining: 4200, Limit: 5000, ResetAt: at}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, OthersReadFile))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("file %v %v", fi, err)
	}
	if di, _ := os.Stat(dir); di.Mode().Perm() != 0o700 {
		t.Fatalf("folder %v", di.Mode())
	}
	b, _ := os.ReadFile(filepath.Join(dir, OthersReadFile))
	var d map[string]any
	if json.Unmarshal(b, &d) != nil || d["version"] != float64(1) {
		t.Fatalf("%s", b)
	}
	var got OthersRecord
	if err := g.Update(func(r *OthersRecord) bool { got = *r; return false }); err != nil {
		t.Fatal(err)
	}
	if !got.Reads["k"].Equal(at) || got.BackoffSec != 60 || got.Rate.Limit != 5000 || !got.Until.Equal(at.Add(time.Minute)) {
		t.Fatalf("%+v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, OthersReadFile+".lock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lock left: %v", err)
	}
}

func TestOthersGateKeepsTheNewest(t *testing.T) {
	g := NewOthersGate(filepath.Join(t.TempDir(), OthersReadFile), NoRepo())
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	err := g.Update(func(r *OthersRecord) bool {
		for i := range 100 {
			r.Reads[fmt.Sprint(i)] = at.Add(time.Duration(i) * time.Second)
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	var got OthersRecord
	_ = g.Update(func(r *OthersRecord) bool { got = *r; return false })
	if len(got.Reads) != MaxOthersReads {
		t.Fatalf("%d reads", len(got.Reads))
	}
	if _, ok := got.Reads["99"]; !ok {
		t.Fatal("the newest was dropped")
	}
	if _, ok := got.Reads["0"]; ok {
		t.Fatal("the oldest was kept")
	}
}

func TestOthersGateReplacesABrokenFile(t *testing.T) {
	for name, body := range map[string][]byte{
		"not json":  []byte("{"),
		"too large": []byte(`{"version":1,"reads":{"` + strings.Repeat("a", 70<<10) + `":"2026-12-08T10:00:00Z"}}`),
		"version":   []byte(`{"version":2,"reads":{}}`),
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), OthersReadFile)
			if err := os.WriteFile(p, body, 0o600); err != nil {
				t.Fatal(err)
			}
			g := NewOthersGate(p, NoRepo())
			called := false
			err := g.Update(func(*OthersRecord) bool { called = true; return true })
			if !errors.Is(err, ErrOthersReadBroken) || called {
				t.Fatalf("err %v called %v", err, called)
			}
			if err := g.Update(func(*OthersRecord) bool { called = true; return false }); err != nil || !called {
				t.Fatalf("next: %v", err)
			}
		})
	}
}

func TestOthersGateRefusesUnsafePlaces(t *testing.T) {
	t.Run("link", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "elsewhere.json")
		if err := os.WriteFile(target, []byte(`{"version":1,"reads":{}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, OthersReadFile)
		if err := os.Symlink(target, p); err != nil {
			t.Fatal(err)
		}
		err := NewOthersGate(p, NoRepo()).Update(func(*OthersRecord) bool { return true })
		if err == nil {
			t.Fatal("a link was used")
		}
		if !strings.Contains(err.Error(), "読んだ時刻のファイル") || strings.Contains(err.Error(), "承認の鍵") {
			t.Fatalf("message %q", err)
		}
	})
	t.Run("inside the repository", func(t *testing.T) {
		repo := t.TempDir()
		p := filepath.Join(repo, ".git", "state", OthersReadFile)
		called := false
		err := NewOthersGate(p, []Inside{{Common: repo}}).Update(func(*OthersRecord) bool { called = true; return true })
		if err == nil || called {
			t.Fatal("a file inside the repository was used")
		}
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("made inside the repository")
		}
	})
	t.Run("others may read", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), OthersReadFile)
		if err := os.WriteFile(p, []byte(`{"version":1,"reads":{}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := NewOthersGate(p, NoRepo()).Update(func(*OthersRecord) bool { return true }); err == nil {
			t.Fatal("a file others may read was used")
		}
	})
}

func TestOthersGateLocksAcrossCallers(t *testing.T) {
	p := filepath.Join(t.TempDir(), OthersReadFile)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Each its own gate, as processes are.
			err := NewOthersGate(p, NoRepo()).Update(func(r *OthersRecord) bool {
				r.Reads[fmt.Sprint(i)] = time.Now()
				return true
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	var got OthersRecord
	_ = NewOthersGate(p, NoRepo()).Update(func(r *OthersRecord) bool { got = *r; return false })
	if len(got.Reads) != 8 {
		t.Fatalf("%d of 8 kept: a write was lost", len(got.Reads))
	}
}

func TestOthersGateOrgRefusedRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), OthersReadFile)
	g := NewOthersGate(p, NoRepo())
	at := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

	// Without org_refused, the key is omitted.
	if err := g.Update(func(r *OthersRecord) bool {
		r.Reads["k"] = at
		return true
	}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), "org_refused") {
		t.Errorf("empty org_refused in %s", b)
	}

	// Recording per entry point keeps them independent and trims beyond MaxOthersReads.
	if err := g.Update(func(r *OthersRecord) bool {
		r.OrgRefused["cli"] = at
		r.OrgRefused["mcp"] = at.Add(time.Minute)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	var got OthersRecord
	if err := g.Update(func(r *OthersRecord) bool { got = *r; return false }); err != nil {
		t.Fatal(err)
	}
	if !got.OrgRefused["cli"].Equal(at) || !got.OrgRefused["mcp"].Equal(at.Add(time.Minute)) {
		t.Fatalf("got = %+v", got)
	}
	if err := g.Update(func(r *OthersRecord) bool {
		for i := range 100 {
			r.OrgRefused[fmt.Sprintf("e%d", i)] = at.Add(time.Duration(i) * time.Second)
		}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if err := g.Update(func(r *OthersRecord) bool { got = *r; return false }); err != nil {
		t.Fatal(err)
	}
	if len(got.OrgRefused) != MaxOthersReads {
		t.Fatalf("len = %d, want %d", len(got.OrgRefused), MaxOthersReads)
	}
	if _, ok := got.OrgRefused["e99"]; !ok {
		t.Errorf("newest org_refused dropped")
	}
}

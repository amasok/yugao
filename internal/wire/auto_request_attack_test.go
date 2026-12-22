package wire

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/xdg"
)

// Several processes (each with its own connection of the store) sync at once the sync that
// brings a comment: one request, one record of it in the conversation (#257).
func TestAutoRequestAttackSyncsAtOnce(t *testing.T) {
	t.Parallel()
	f := published(t)
	writeAutoRequest(t, "reply")
	f.reviewed(t)
	var all []*Services
	for range 6 {
		all = append(all, f.open(t))
	}
	var wg sync.WaitGroup
	for _, s := range all {
		wg.Go(func() {
			res, err := s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{Force: true})
			if err != nil || len(res.Warnings) != 0 {
				t.Errorf("sync = %q, %v", res.Warnings, err)
			}
		})
	}
	wg.Wait()
	rs := autoAsked(t, f, all[0])
	if len(rs) != 1 || rs[0].Origin != readmodel.OriginAuto || len(rs[0].Threads) != 1 {
		t.Fatalf("requests = %+v", rs)
	}
	ms, err := all[0].Query.Messages(ctx, user, f.change, "")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, m := range ms.Messages {
		if m.Kind == "request" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d records of the request", n)
	}
}

// A config.toml others can write, or one that does not read, asks nothing.
func TestAutoRequestAttackSettingsNotTrusted(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(path string) error{
		"writable by others": func(p string) error { return os.Chmod(p, 0o666) },
		"broken":             func(p string) error { return os.WriteFile(p, []byte("[agent]\nauto_request = \"reply\"\n["), 0o600) },
		"a folder": func(p string) error {
			if err := os.Remove(p); err != nil {
				return err
			}
			return os.Mkdir(p, 0o700)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := published(t)
			writeAutoRequest(t, "reply")
			path := xdg.ConfigFile(tenv(t))
			t.Cleanup(func() { os.RemoveAll(path) })
			if err := spoil(path); err != nil {
				t.Fatal(err)
			}
			s := f.open(t)
			f.reviewed(t)
			res, err := s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{})
			if err != nil || res.NewThreads == 0 {
				t.Fatalf("sync = %+v, %v", res, err)
			}
			if rs := autoAsked(t, f, s); len(rs) != 0 {
				t.Errorf("asked %+v", rs)
			}
		})
	}
}

// A time kept that is after now (the clock was set back) is replaced, and the comments this
// sync brings are asked about.
func TestAutoRequestAttackClockSetBack(t *testing.T) {
	t.Parallel()
	f := published(t)
	writeAutoRequest(t, "reply")
	path := filepath.Join(xdg.StateDir(tenv(t)), approvalkey.AutoRequestFile)
	t.Cleanup(func() { os.Remove(path) })
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"version":1,"reads":{"reply":"2099-01-01T00:00:00Z"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	f.reviewed(t)
	s := f.open(t)
	if _, err := s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if rs := autoAsked(t, f, s); len(rs) != 1 {
		t.Errorf("requests = %+v", rs)
	}
}

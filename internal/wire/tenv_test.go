package wire

import (
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// The environment of a test (openspec/changes/archive/2026-12-14-test-env design.md 7 章): every test has its
// own home and XDG folders (testenv.Vars), which all it opens reads (WithEnv(tenv(t))), so
// that the tests run in parallel without sharing folders.toml, approval.key or the state's
// files. A test changes its own variables with setVar, as it did the process's with
// t.Setenv.

// testVars are the variables of the tests running, by the test's full name.
var testVars sync.Map // string → *vars

type vars struct {
	mu sync.Mutex
	m  map[string]string
}

// varsOf are the variables of tb, made when it first asks until it ends: a copy of its
// nearest parent test's, when that one has some (the same folders, and a setVar of the
// subtest stays the subtest's), or else a new testenv.Vars.
func varsOf(tb testing.TB) *vars {
	tb.Helper()
	name := tb.Name()
	if v, ok := testVars.Load(name); ok {
		return v.(*vars)
	}
	var m map[string]string
	for p := name; m == nil; {
		i := strings.LastIndex(p, "/")
		if i < 0 {
			m = testenv.Vars(tb)
			break
		}
		p = p[:i]
		if pv, ok := testVars.Load(p); ok {
			parent := pv.(*vars)
			parent.mu.Lock()
			m = make(map[string]string, len(parent.m))
			for k, val := range parent.m {
				m[k] = val
			}
			parent.mu.Unlock()
		}
	}
	v := &vars{m: m}
	if got, loaded := testVars.LoadOrStore(name, v); loaded {
		return got.(*vars)
	}
	tb.Cleanup(func() { testVars.Delete(name) })
	return v
}

// tenv is the environment of tb's test as it is now (a copy: a later setVar does not
// change it).
func tenv(tb testing.TB) env.Env {
	tb.Helper()
	v := varsOf(tb)
	v.mu.Lock()
	defer v.mu.Unlock()
	return env.Map(v.m)
}

// tget is the variable k of tb's test.
func tget(tb testing.TB, k string) string {
	tb.Helper()
	return env.Get(tenv(tb), k)
}

// setVar sets k to val in tb's test's variables until tb ends (t.Setenv for the test's own
// environment).
func setVar(tb testing.TB, k, val string) {
	tb.Helper()
	v := varsOf(tb)
	v.mu.Lock()
	old, had := v.m[k]
	v.m[k] = val
	v.mu.Unlock()
	tb.Cleanup(func() {
		v.mu.Lock()
		defer v.mu.Unlock()
		if had {
			v.m[k] = old
		} else {
			delete(v.m, k)
		}
	})
}

// The hook is the services' own: a sync of services opened without it (another test's,
// running at once) does not run it, and one of the services opened with it does.
func TestBeforeApplyIsTheServicesOwn(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	plain := f.open(t)
	ran := 0
	f.opts = append(f.opts, withBeforeApply(func() { ran++ }))
	hooked := f.open(t)
	if _, err := plain.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if ran != 0 {
		t.Fatalf("a sync without the hook ran it %d times", ran)
	}
	if _, err := hooked.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if ran != 1 {
		t.Errorf("the hooked sync ran it %d times, want 1", ran)
	}
}

// withBeforeApply makes every sync built run f after GitHub was read and before its
// write transaction (app.Sync.WithBeforeApplyForTests): for a test to change the store from
// a sandbox meanwhile.
func withBeforeApply(f func()) Option {
	return func(o *options) { o.beforeApply = f }
}

package wire

import (
	"bytes"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/webauthn"
)

// Attacks on the cross-repo `yugao web` (openspec/changes/archive/2026-12-15-web-anywhere design.md 2〜7 章):
// a store whose repo_meta is not the registration's, a scope outside the registration, a
// second cross-repo web, a part of one repository used for another's.

// A registration that names a repository the store is not of is not opened, nothing of the
// store's path is told, and nothing is kept (web.lock, the place it counted).
func TestCrossWebAttackMismatchedMetaIsNotOpened(t *testing.T) {
	t.Parallel()
	lf := newListFixture(t, "acme/other") // the store at lf.f.repo.Dir is octo/hello's
	webKeyReady(t)
	cw := openCrossWeb(t)
	cw.limit = 1
	for range 3 { // a refusal does not keep the one place the limit has
		_, err := cw.Open(ctx, "acme/other")
		var se *app.StoreStateError
		if !errors.As(err, &se) || se.Status != readmodel.CrossMismatch {
			t.Fatalf("open = %v, want %s", err, readmodel.CrossMismatch)
		}
		if strings.Contains(err.Error(), lf.f.repo.Dir) || strings.Contains(se.Reason.String(), lf.f.repo.Dir) {
			t.Errorf("the path is in the reason: %v", err)
		}
	}
	cw.mu.Lock()
	n, pending := len(cw.repos), cw.pending
	cw.mu.Unlock()
	if n != 0 || pending != 0 {
		t.Errorf("kept %d repositories, %d pending", n, pending)
	}
	// Its web.lock was let go: the repository's own `yugao web` starts.
	ws, err := OpenWeb(ctx, lf.f.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatalf("the lock was kept: %v", err)
	}
	ws.Close()
}

// No refusal tells where the repository is (the page and the errors are shown to the
// browser).
func TestCrossWebAttackNoPathInAnySectionReason(t *testing.T) {
	t.Parallel()
	lf := newListFixture(t, "acme/other")
	webKeyReady(t)
	cw := openCrossWeb(t)
	paths := append([]string{lf.f.repo.Dir, lf.outside}, lf.others...)
	check := func(what, s string) {
		for _, p := range paths {
			if strings.Contains(s, p) {
				t.Errorf("%s has the path %s: %q", what, p, s)
			}
		}
	}
	list, err := cw.Repos(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range list.Repos {
		check("the list's "+r.Scope, r.Reason.String())
	}
	for _, scope := range []string{"acme/other", "acme/empty", "acme/dup", "acme/none", "../x", "", "a/b/c", "acme/other\x00", "ACME/OTHER "} {
		_, err := cw.Open(ctx, scope)
		if err == nil {
			t.Errorf("%q opened", scope)
			continue
		}
		check("open "+scope, err.Error())
		var se *app.StoreStateError
		if errors.As(err, &se) {
			check("reason of "+scope, se.Reason.String())
		}
	}
}

// Many opens of one scope at once (and spelt differently) open it once.
func TestCrossWebAttackConcurrentOpenOfOneScope(t *testing.T) {
	t.Parallel()
	newListFixture(t, "octo/hello")
	webKeyReady(t)
	cw := openCrossWeb(t)
	names := []string{"octo/hello", "OCTO/hello", "octo/HELLO", "Octo/Hello"}
	got := make([]*WebRepo, 8)
	errs := make([]error, 8)
	var wg sync.WaitGroup
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i], errs[i] = cw.Open(ctx, names[i%len(names)])
		}()
	}
	wg.Wait()
	for i := range got {
		if errs[i] != nil {
			t.Fatalf("open %d: %v", i, errs[i])
		}
		if got[i] != got[0] {
			t.Errorf("open %d is another repository", i)
		}
	}
	cw.mu.Lock()
	n := len(cw.repos)
	cw.mu.Unlock()
	if n != 1 {
		t.Errorf("%d repositories kept", n)
	}
	got[0].Release("")
	// And it opens again after it was let go.
	if _, err := cw.Open(ctx, "octo/hello"); err != nil {
		t.Errorf("after release: %v", err)
	}
}

// Only one cross-repo web starts of many at once, and one starts again once it is closed.
func TestCrossWebAttackOnlyOneStarts(t *testing.T) {
	t.Parallel()
	newListFixture(t, "octo/hello")
	webKeyReady(t)
	var ok atomic.Int32
	var wg sync.WaitGroup
	var mu sync.Mutex
	var started []*CrossWeb
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cw, err := OpenCrossWeb(ctx, WithEnv(tenv(t)))
			switch {
			case err == nil:
				ok.Add(1)
				mu.Lock()
				started = append(started, cw)
				mu.Unlock()
			case !errors.Is(err, ErrCrossWebRunning):
				t.Errorf("open = %v", err)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 1 {
		t.Fatalf("%d started", ok.Load())
	}
	started[0].Close()
	cw, err := OpenCrossWeb(ctx, WithEnv(tenv(t)))
	if err != nil {
		t.Fatalf("after close: %v", err)
	}
	cw.Close()
}

// Opening is refused once the cross-repo web is closed, and a repository it had open is
// let go (its lock taken again by the repository's own web).
func TestCrossWebAttackOpenAfterClose(t *testing.T) {
	t.Parallel()
	lf := newListFixture(t, "octo/hello")
	webKeyReady(t)
	cw, err := OpenCrossWeb(ctx, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	r, err := cw.Open(ctx, "octo/hello")
	if err != nil {
		t.Fatal(err)
	}
	cw.Close()
	cw.Close() // twice
	if !r.Closed() {
		t.Error("the repository was not let go")
	}
	if _, err := cw.Open(ctx, "octo/hello"); err == nil {
		t.Error("opened after close")
	}
	ws, err := OpenWeb(ctx, lf.f.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatalf("its lock was kept: %v", err)
	}
	ws.Close()
}

// ---- the challenge's parts (design.md 7) ----

// countCreds counts the sign count's raises.
type countCreds struct {
	*memCreds
	raised atomic.Int32
}

func (c *countCreds) RaiseSignCount(id []byte, n uint32) error {
	c.raised.Add(1)
	return c.memCreds.RaiseSignCount(id, n)
}

// screenFor is the approvable publish screen of f's change and its challenge item.
func screenFor(t *testing.T, f *pubFixture) (readmodel.Screen, app.ChallengeItem) {
	t.Helper()
	pv, err := f.s.Publish.Prepare(ctx, web, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	it, err := f.s.Publish.ApprovalDigests(ctx, web, pv)
	if err != nil {
		t.Fatal(err)
	}
	return pv, it
}

func opsOf(t *testing.T, f *pubFixture) int {
	t.Helper()
	ov, err := f.s.Query.Overview(ctx, agent, f.change)
	if err != nil {
		t.Fatal(err)
	}
	return len(ov.Outbox)
}

// otherPart is a part of another repository the browser also approves in the same check.
func otherPart(scope string) []app.ChallengeItem {
	return []app.ChallengeItem{{Change: "01HZZZZZZZZZZZZZZZZZZZZZZZ", Kind: readmodel.ScreenPublish, Fingerprint: strings.Repeat("ab", 32)}}
}

// A part of another scope that holds this change's item does not approve it here.
func TestWebAttackPartOfAnotherScopeApprovesNothing(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	pv, item := screenFor(t, f)
	p := prover(f.s.Publish)
	in, err := p.NewChallengeInput(map[string][]app.ChallengeItem{"acme/other": {item}})
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := in.Challenge()
	proof, err := p.NewWebProof(newSoftKey(t).get(ch), in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); !errors.Is(err, app.ErrNotInChallenge) {
		t.Errorf("approve = %v, want ErrNotInChallenge", err)
	}
	if n := opsOf(t, f); n != 0 {
		t.Errorf("%d operations queued", n)
	}
}

// The cross-repo scope is the registration's: a store of another repository, given a part
// that names this change under the registration's name, does not approve (repo_meta).
func TestWebAttackScopeNotTheStoresMeta(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	f.s.Publish.WithScope("acme/other") // the registration says acme/other, repo_meta octo/hello
	pv, item := screenFor(t, f)
	p := prover(f.s.Publish)
	in, err := p.NewChallengeInput(map[string][]app.ChallengeItem{"acme/other": {item}})
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := in.Challenge()
	proof, err := p.NewWebProof(newSoftKey(t).get(ch), in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); !errors.Is(err, app.ErrChangedSinceProof) {
		t.Errorf("approve = %v, want ErrChangedSinceProof", err)
	}
	if n := opsOf(t, f); n != 0 {
		t.Errorf("%d operations queued", n)
	}
}

// One check over two repositories: this one's record holds its own part only, and the
// whole names nothing of the other.
func TestWebAttackRecordHoldsOnlyItsOwnPart(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	creds := &countCreds{memCreds: &memCreds{counts: map[string]uint32{}}}
	webCreds(f.s.Publish, creds)
	pv, item := screenFor(t, f)
	p := prover(f.s.Publish)
	other := otherPart("acme/other")
	in, err := p.NewChallengeInput(map[string][]app.ChallengeItem{"octo/hello": {item}, "acme/other": other})
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := in.Challenge()
	key := newSoftKey(t)
	res := key.get(ch)
	proof, err := p.NewWebProof(res, in)
	if err != nil {
		t.Fatal(err)
	}
	if n := creds.raised.Load(); n != 1 {
		t.Errorf("the sign count was raised %d times", n)
	}
	// The same check made a proof twice raises nothing more.
	if _, err := p.NewWebProof(res, in); !errors.Is(err, app.ErrWebProof) {
		t.Errorf("second proof = %v", err)
	}
	if n := creds.raised.Load(); n != 1 {
		t.Errorf("after the second proof: raised %d times", n)
	}
	ops, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof)
	if err != nil {
		t.Fatal(err)
	}
	w, ok := webApprovalRow(t, f, ops[0].ApprovalID)
	if !ok {
		t.Fatal("no web_approvals row")
	}
	whole, part := webRecord(t, w.ChallengeInput)
	for what, b := range map[string][]byte{"whole": whole, "part": part} {
		for _, secret := range []string{"acme/other", other[0].Change, other[0].Fingerprint} {
			if bytes.Contains(b, []byte(secret)) {
				t.Errorf("the %s holds %q: %s", what, secret, b)
			}
		}
	}
	if !bytes.Contains(part, []byte(`"octo/hello"`)) || !bytes.Contains(part, []byte(f.change)) {
		t.Errorf("the part is not this repository's: %s", part)
	}
	// The same proof does not approve the same change again.
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); !errors.Is(err, app.ErrNotInChallenge) {
		t.Errorf("second approve = %v, want ErrNotInChallenge", err)
	}
}

// A part's item of this change with another kind or another fingerprint does not approve
// (the browser signed something else).
func TestWebAttackPartOfAnotherFingerprintOrKind(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	pv, item := screenFor(t, f)
	p := prover(f.s.Publish)
	key := newSoftKey(t)
	wrongFP := item
	wrongFP.Fingerprint = strings.Repeat("0", 64)
	wrongKind := item
	wrongKind.Kind = readmodel.ScreenMerge
	for name, it := range map[string]app.ChallengeItem{"fingerprint": wrongFP, "kind": wrongKind} {
		in, err := p.NewChallengeInput(map[string][]app.ChallengeItem{"octo/hello": {it}})
		if err != nil {
			t.Fatal(err)
		}
		ch, _ := in.Challenge()
		proof, err := p.NewWebProof(key.get(ch), in)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); err == nil {
			t.Errorf("approved with another %s", name)
		}
		if n := opsOf(t, f); n != 0 {
			t.Errorf("%s: %d operations queued", name, n)
		}
	}
}

// A proof of a challenge that is not the one signed (a part swapped after the signing) is
// refused before anything is approved.
func TestWebAttackProofOfAnotherChallenge(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	_, item := screenFor(t, f)
	p := prover(f.s.Publish)
	signed, err := p.NewChallengeInput(map[string][]app.ChallengeItem{"octo/hello": {item}})
	if err != nil {
		t.Fatal(err)
	}
	swapped, err := p.NewChallengeInput(map[string][]app.ChallengeItem{"octo/hello": {item}, "acme/other": otherPart("acme/other")})
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := signed.Challenge()
	res := newSoftKey(t).get(ch)
	if _, err := p.NewWebProof(res, swapped); !errors.Is(err, app.ErrWebProof) {
		t.Errorf("proof of a swapped input = %v", err)
	}
	var zero webauthn.Result
	if _, err := p.NewWebProof(zero, signed); !errors.Is(err, app.ErrWebProof) {
		t.Errorf("proof of no result = %v", err)
	}
}

// The challenge's input refuses what cannot be one: no part, an empty part, scopes that
// are one without case, past 20 screens.
func TestWebAttackChallengeInputShapes(t *testing.T) {
	t.Parallel()
	p := app.NewWebProver(nil, strings.NewReader(strings.Repeat("x", 1<<16)))
	it := func(n int) app.ChallengeItem {
		return app.ChallengeItem{Change: "C" + strings.Repeat("0", 3) + string(rune('A'+n%26)) + string(rune('a'+n/26)), Kind: readmodel.ScreenPublish,
			Fingerprint: strings.Repeat("cd", 32)}
	}
	var many []app.ChallengeItem
	for i := range 21 {
		many = append(many, it(i))
	}
	for name, parts := range map[string]map[string][]app.ChallengeItem{
		"none":            {},
		"empty part":      {"a/b": {}},
		"no scope":        {"": {it(0)}},
		"same scope":      {"acme/api": {it(0)}, "ACME/Api": {it(1)}},
		"21 screens":      {"a/b": many[:11], "c/d": many[11:]},
		"same change":     {"a/b": {it(0), it(0)}},
		"bad fingerprint": {"a/b": {{Change: "C1", Kind: readmodel.ScreenPublish, Fingerprint: "xyz"}}},
		"unknown kind":    {"a/b": {{Change: "C1", Kind: "nope", Fingerprint: strings.Repeat("cd", 32)}}},
	} {
		if _, err := p.NewChallengeInput(parts); err == nil {
			t.Errorf("%s: made", name)
		}
	}
	// 20 across two repositories is the most.
	if _, err := p.NewChallengeInput(map[string][]app.ChallengeItem{"a/b": many[:10], "c/d": many[10:20]}); err != nil {
		t.Errorf("20 screens: %v", err)
	}
}

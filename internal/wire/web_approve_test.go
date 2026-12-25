package wire

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/webauthn"
)

// Approving in the browser through the real wiring (openspec/changes/archive/2026-12-07-web-approval design.md
// 4.2・4.3, design-web.md 8 章「承認」の app のもの): ApprovalDigests binds a screen,
// the passkey signs the ChallengeInput, NewWebProof saves the sign count, and
// ApproveVerified approves as user:web with the approval key's HMAC, keeping the
// passkey's result in web_approvals.

var webCfg = webauthn.Config{RPID: "localhost", Origin: "http://localhost:43123"}

// softKey is a software passkey: it answers navigator.credentials.get as a browser and an
// authenticator would.
type softKey struct {
	t     *testing.T
	id    []byte
	priv  *ecdsa.PrivateKey
	count uint32
}

func newSoftKey(t *testing.T) *softKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		t.Fatal(err)
	}
	return &softKey{t: t, id: id, priv: k}
}

func (k *softKey) cred() webauthn.Credential {
	spki, err := x509.MarshalPKIXPublicKey(k.priv.Public())
	if err != nil {
		k.t.Fatal(err)
	}
	return webauthn.Credential{ID: k.id, PublicKey: spki, Alg: webauthn.AlgES256}
}

// get signs challenge ch with the next sign count, and has it checked as `yugao web` will.
func (k *softKey) get(ch []byte) webauthn.Result {
	k.t.Helper()
	k.count++
	cd, _ := json.Marshal(map[string]any{"type": "webauthn.get", "challenge": base64.RawURLEncoding.EncodeToString(ch),
		"origin": webCfg.Origin, "crossOrigin": false})
	h := sha256.Sum256([]byte("localhost"))
	ad := append(append([]byte{}, h[:]...), 0x05) // UP and UV
	ad = binary.BigEndian.AppendUint32(ad, k.count)
	cdh := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, ad...), cdh[:]...))
	sig, err := k.priv.Sign(rand.Reader, digest[:], crypto.SHA256)
	if err != nil {
		k.t.Fatal(err)
	}
	c := k.cred()
	r, err := webauthn.VerifyAssertion(webCfg, []webauthn.Credential{c}, webauthn.AssertionInput{Challenge: ch,
		CredentialID: k.id, ClientDataJSON: cd, AuthenticatorData: ad, Signature: sig})
	if err != nil {
		k.t.Fatal(err)
	}
	return r
}

// memCreds are the registered passkeys in memory (app.WebCredentials).
type memCreds struct {
	mu     sync.Mutex
	counts map[string]uint32
	fail   error
}

func (m *memCreds) Load() ([]webauthn.Credential, error) { return nil, nil }
func (m *memCreds) Add(webauthn.Credential) error        { return nil }
func (m *memCreds) Remove([]byte) error                  { return nil }
func (m *memCreds) RaiseSignCount(id []byte, count uint32) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
	}
	if old, ok := m.counts[string(id)]; ok && count <= old && !(count == 0 && old == 0) {
		return webauthn.ErrSignCount
	}
	m.counts[string(id)] = count
	return nil
}

// webApprove binds the screens, signs their challenge and makes the proof.
func webApprove[R ~string](t *testing.T, f *pubFixture, key *softKey, repo R, previews ...readmodel.Screen) (*app.WebProof, []app.ChallengeItem) {
	t.Helper()
	var items []app.ChallengeItem
	for _, pv := range previews {
		it, err := f.s.Publish.ApprovalDigests(ctx, web, pv)
		if err != nil {
			t.Fatalf("approval digests: %v", err)
		}
		items = append(items, it)
	}
	in, err := challengeOf(f.s.Publish, string(repo), items)
	if err != nil {
		t.Fatal(err)
	}
	ch, err := in.Challenge()
	if err != nil {
		t.Fatal(err)
	}
	proof, err := prover(f.s.Publish).NewWebProof(key.get(ch), in)
	if err != nil {
		t.Fatalf("proof: %v", err)
	}
	return proof, items
}

func webApprovalRow(t *testing.T, f *pubFixture, approvalID string) (outbox.WebApproval, bool) {
	t.Helper()
	var w outbox.WebApproval
	var ok bool
	err := f.s.store.View(ctx, func(tx *store.Tx) error {
		var err error
		w, ok, err = tx.WebApproval(approvalID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return w, ok
}

func TestWebApprovesPublishWithThePasskey(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	pv, err := f.s.Publish.Prepare(ctx, web, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	key := newSoftKey(t)
	proof, items := webApprove(t, f, key, pv.Repo, pv)
	ops, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof)
	if err != nil {
		t.Fatalf("approve verified: %v", err)
	}
	if len(ops) == 0 || readmodel.ApprovalFingerprint(ops) != items[0].Fingerprint {
		t.Fatalf("ops = %+v, items %+v", ops, items)
	}
	for _, o := range ops {
		if o.ApprovedBy != actor.UserWeb || o.Signature == "" {
			t.Errorf("op %s by %q, signature %q", o.Kind, o.ApprovedBy, o.Signature)
		}
	}
	w, ok := webApprovalRow(t, f, ops[0].ApprovalID)
	if !ok || w.CredentialID != base64.RawURLEncoding.EncodeToString(key.id) || w.Signature == "" || w.ClientDataJSON == "" ||
		w.AuthenticatorData == "" {
		t.Fatalf("web_approvals = %+v, %v", w, ok)
	}
	// The challenge kept is the one signed: the SHA-256 of T is clientDataJSON's challenge,
	// and the part kept is in T (openspec/changes/archive/2026-12-15-web-anywhere design.md 7.3).
	raw, part := webRecord(t, w.ChallengeInput)
	if psum := sha256.Sum256(part); !strings.Contains(string(raw), hex.EncodeToString(psum[:])) {
		t.Errorf("the part %s is not in the whole %s", part, raw)
	}
	cdRaw, _ := base64.RawURLEncoding.DecodeString(w.ClientDataJSON)
	var cd struct{ Challenge string }
	if err := json.Unmarshal(cdRaw, &cd); err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(raw); base64.RawURLEncoding.EncodeToString(sum[:]) != cd.Challenge {
		t.Errorf("challenge input %s is not what was signed", raw)
	}
	// The approval key's HMAC checks: it is sent.
	if r := f.send(t); r.PRNumber != 1 {
		t.Errorf("send = %+v", r)
	}
	// approval show (and get_approval, the same reading) says it was the browser's, and
	// the overview marks it.
	a := showApproval(t, f.repo.Dir, "feat/x")
	if a.Recorded == nil || a.Recorded.ApprovedBy != "user:web" || a.Recorded.Fingerprint != items[0].Fingerprint {
		t.Errorf("recorded = %+v", a.Recorded)
	}
	ov, err := f.s.Query.Overview(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if !ov.OutboxByWeb {
		t.Error("the overview does not mark the browser's approval")
	}
}

// The TUI's approval is the TUI's in the record.
func TestTUIApprovalIsNotMarkedWeb(t *testing.T) {
	t.Parallel()
	f := approved(t)
	a := showApproval(t, f.repo.Dir, "feat/x")
	if a.Recorded == nil || a.Recorded.ApprovedBy != "user:tui" {
		t.Errorf("recorded = %+v", a.Recorded)
	}
	ov, err := f.s.Query.Overview(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if ov.OutboxByWeb {
		t.Error("marked as the browser's")
	}
}

// What changed between the challenge and the approval is not approved.
func TestWebApproveRefusesWhatChangedAfterTheProof(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	pv, err := f.s.Publish.Prepare(ctx, web, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	proof, _ := webApprove(t, f, newSoftKey(t), pv.Repo, pv)
	// The agent edits the title after the passkey's check; the screen comes again with it.
	title := "別の題"
	if _, err := f.s.Review.UpdateDescription(ctx, actor.AgentCLI, "", f.change, &title, nil); err != nil {
		t.Fatal(err)
	}
	pv2, err := f.s.Publish.Prepare(ctx, web, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv2, proof); !errors.Is(err, app.ErrChangedSinceProof) {
		t.Fatalf("approve = %v, want ErrChangedSinceProof", err)
	}
	if len(f.ops(t)) != 0 {
		t.Errorf("approved: %s", f.states(t))
	}
}

// ApproveVerified is the browser's only, a screen is approved once with a proof, and a
// proof of another challenge does not approve.
func TestApproveVerifiedRefuses(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	pv, err := f.s.Publish.Prepare(ctx, web, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	key := newSoftKey(t)
	proof, items := webApprove(t, f, key, pv.Repo, pv)
	for _, by := range []actor.Actor{user, actor.AgentCLI, actor.AgentMCP("x")} {
		if _, err := f.s.Publish.ApproveVerified(ctx, by, pv, proof); err == nil {
			t.Errorf("%s approved", by)
		}
	}
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, nil); !errors.Is(err, app.ErrWebProof) {
		t.Errorf("no proof = %v", err)
	}
	// A proof whose challenge is not its input's: the passkey signed another one.
	in2, err := challengeOf(f.s.Publish, string(pv.Repo), items)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := challengeOf(f.s.Publish, string(pv.Repo), items)
	ch, _ := other.Challenge()
	if _, err := prover(f.s.Publish).NewWebProof(key.get(ch), in2); !errors.Is(err, app.ErrWebProof) {
		t.Errorf("proof of another challenge = %v", err)
	}
	if _, err := prover(f.s.Publish).NewWebProof(webauthn.Result{}, in2); !errors.Is(err, app.ErrWebProof) {
		t.Errorf("proof of no check = %v", err)
	}
	if len(f.ops(t)) != 0 {
		t.Fatalf("approved: %s", f.states(t))
	}
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); !errors.Is(err, app.ErrNotInChallenge) {
		t.Errorf("second approve with the proof = %v", err)
	}
}

// A screen the challenge does not name is not approved with it.
func TestApproveVerifiedRefusesAScreenNotInTheChallenge(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	mv, err := f.s.Publish.PrepareMerge(ctx, web, f.change)
	if err != nil {
		t.Fatal(err)
	}
	item, err := f.s.Publish.ApprovalDigests(ctx, web, mv)
	if err != nil {
		t.Fatal(err)
	}
	// The challenge names the merge of another change only.
	in, err := challengeOf(f.s.Publish, mv.Repo.String(), []app.ChallengeItem{{Change: "c_other", Kind: item.Kind, Fingerprint: item.Fingerprint}})
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := in.Challenge()
	proof, err := prover(f.s.Publish).NewWebProof(newSoftKey(t).get(ch), in)
	if err != nil {
		t.Fatal(err)
	}
	n := len(f.ops(t))
	if _, err := f.s.Publish.ApproveVerified(ctx, web, mv, proof); !errors.Is(err, app.ErrNotInChallenge) {
		t.Errorf("approve = %v", err)
	}
	if len(f.ops(t)) != n {
		t.Errorf("approved: %s", f.states(t))
	}
}

// When the sign count cannot be saved (the key removed meanwhile, or a copied key) there
// is no proof.
func TestNewWebProofNeedsTheSignCountSaved(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	pv, err := f.s.Publish.Prepare(ctx, web, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	item, err := f.s.Publish.ApprovalDigests(ctx, web, pv)
	if err != nil {
		t.Fatal(err)
	}
	key := newSoftKey(t)
	// Each try is a new challenge (a challenge makes one proof).
	prove := func() error {
		in, err := challengeOf(f.s.Publish, string(pv.Repo), []app.ChallengeItem{item})
		if err != nil {
			t.Fatal(err)
		}
		ch, _ := in.Challenge()
		_, err = prover(f.s.Publish).NewWebProof(key.get(ch), in)
		return err
	}
	if err := prove(); !errors.Is(err, app.ErrNoWebCredentials) {
		t.Errorf("without the keys' file = %v", err)
	}
	gone := errors.New("消された鍵")
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}, fail: gone})
	if err := prove(); !errors.Is(err, gone) {
		t.Errorf("key gone = %v", err)
	}
	creds := &memCreds{counts: map[string]uint32{string(key.id): 100}}
	webCreds(f.s.Publish, creds)
	if err := prove(); !errors.Is(err, webauthn.ErrSignCount) {
		t.Errorf("count gone back = %v", err)
	}
}

// One passkey's check makes one proof, even with a key whose sign count stays 0 (Apple's
// passkeys): a second NewWebProof of the same result is refused before the sign count.
func TestNewWebProofOncePerChallenge(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	pv, err := f.s.Publish.Prepare(ctx, web, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	item, err := f.s.Publish.ApprovalDigests(ctx, web, pv)
	if err != nil {
		t.Fatal(err)
	}
	in, err := challengeOf(f.s.Publish, string(pv.Repo), []app.ChallengeItem{item})
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := in.Challenge()
	key := newSoftKey(t)
	key.count = ^uint32(0) // get counts up to 0: a key that stays at 0
	res := key.get(ch)
	if res.SignCount() != 0 {
		t.Fatalf("count %d", res.SignCount())
	}
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{string(key.id): 0}})
	if _, err := prover(f.s.Publish).NewWebProof(res, in); err != nil {
		t.Fatalf("first proof: %v", err)
	}
	if _, err := prover(f.s.Publish).NewWebProof(res, in); !errors.Is(err, app.ErrWebProof) {
		t.Errorf("second proof of one check = %v", err)
	}
}

// ApprovalDigests is the fingerprint the TUI's approval of the same screen records.
func TestApprovalDigestsIsTheApprovalsFingerprint(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	mv := f.prepareMerge(t)
	item, err := f.s.Publish.ApprovalDigests(ctx, web, mv)
	if err != nil {
		t.Fatal(err)
	}
	ops, err := f.s.Publish.ApproveMerge(ctx, user, mv)
	if err != nil {
		t.Fatal(err)
	}
	if item.Kind != readmodel.ScreenMerge || item.Fingerprint != readmodel.ApprovalFingerprint(ops) {
		t.Errorf("item %+v, approved %s", item, readmodel.ApprovalFingerprint(ops))
	}
}

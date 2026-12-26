package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/amasok/yugao/internal/webauthn"
)

// WebProver makes the passkey's challenges and their proofs for one `yugao web`
// (openspec/changes/archive/2026-12-15-web-anywhere design.md 7.2): the passkeys' file, the source of
// randomness and the challenges proved already. There is one a server: the cross-repo
// `yugao web` shares it among every repository's Publish, so that one check raises the
// sign count once and makes one proof.
type WebProver struct {
	creds WebCredentials
	rand  io.Reader

	mu     sync.Mutex
	proved map[string]bool // the challenges a proof was made of (memory only)
}

// NewWebProver is the prover of the passkeys creds, its random values read from rand.
func NewWebProver(creds WebCredentials, rand io.Reader) *WebProver {
	return &WebProver{creds: creds, rand: rand, proved: map[string]bool{}}
}

// NewChallengeInput is the challenge's input of parts (scope → its screens), with new
// random values for the whole and for each part. It fails on no part or no item, more than
// MaxWebScreens items in all, two parts of one scope without case, two of one change in a
// part, an unknown kind or a fingerprint that is not one.
func (w *WebProver) NewChallengeInput(parts map[string][]ChallengeItem) (ChallengeInput, error) {
	nonce := func() (string, error) {
		var b [32]byte
		if _, err := io.ReadFull(w.rand, b[:]); err != nil {
			return "", err
		}
		return base64.RawURLEncoding.EncodeToString(b[:]), nil
	}
	var in ChallengeInput
	var err error
	if in.nonce, err = nonce(); err != nil {
		return ChallengeInput{}, err
	}
	scopes := make([]string, 0, len(parts))
	for s := range parts {
		scopes = append(scopes, s)
	}
	slices.SortFunc(scopes, func(a, b string) int {
		if c := strings.Compare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	for _, s := range scopes {
		pt := challengePart{scope: s, items: slices.Clone(parts[s])}
		if pt.nonce, err = nonce(); err != nil {
			return ChallengeInput{}, err
		}
		slices.SortFunc(pt.items, func(a, b ChallengeItem) int { return strings.Compare(a.Change, b.Change) })
		in.parts = append(in.parts, pt)
	}
	if err := in.check(); err != nil {
		return ChallengeInput{}, err
	}
	return in, nil
}

// NewWebProof binds result, an assertion webauthn.VerifyAssertion checked, to input, the
// challenge's input it was made for: the challenge signed must be input's. The key's sign
// count is saved first, once for the whole challenge (WebCredentials.RaiseSignCount, under
// the file's lock): when that fails (the key was removed meanwhile, or another approval
// with the same count went first) there is no proof and nothing is approved. A challenge
// makes one proof. seen are the screens the page that approves was given whole: the proof
// approves no other (ErrNotSeen).
func (w *WebProver) NewWebProof(result webauthn.Result, input ChallengeInput, seen WebSeen) (*WebProof, error) {
	if !result.OK() {
		return nil, ErrWebProof
	}
	b, err := input.JSON()
	if err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(b); !bytes.Equal(sum[:], result.Challenge()) {
		return nil, ErrWebProof
	}
	if w.creds == nil {
		return nil, ErrNoWebCredentials
	}
	// One proof a challenge: taken before the sign count, whatever comes of it.
	w.mu.Lock()
	ch := string(result.Challenge())
	again := w.proved[ch]
	w.proved[ch] = true
	w.mu.Unlock()
	if again {
		return nil, ErrWebProof
	}
	if err := w.creds.RaiseSignCount(result.CredentialID(), result.SignCount()); err != nil {
		return nil, err
	}
	return &WebProof{input: input, result: result, json: b, seen: seen, used: map[[2]string]bool{}}, nil
}

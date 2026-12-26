package wire

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/webauthn"
)

// The tests' prover of a Publish (openspec/changes/archive/2026-12-15-web-anywhere design.md 7.2): the
// server's one app.WebProver, given the passkeys a test sets with webCreds.

var provers sync.Map // *app.Publish → *pageProver

// webCreds gives p's tests a new prover of the passkeys c.
func webCreds(p *app.Publish, c app.WebCredentials) {
	provers.Store(p, &pageProver{WebProver: app.NewWebProver(c, rand.Reader)})
}

// prover is p's prover (one without passkeys when none was set).
func prover(p *app.Publish) *pageProver {
	v, _ := provers.LoadOrStore(p, &pageProver{WebProver: app.NewWebProver(nil, rand.Reader)})
	return v.(*pageProver)
}

// pageProver is the prover of a page that was given whole every screen it makes a challenge
// of (webui's opened.go gives them; its tests have those that were not).
type pageProver struct {
	*app.WebProver
	given sync.Map // the challenge → app.WebSeen
}

func (p *pageProver) NewChallengeInput(parts map[string][]app.ChallengeItem) (app.ChallengeInput, error) {
	in, err := p.WebProver.NewChallengeInput(parts)
	if err != nil {
		return in, err
	}
	ch, err := in.Challenge()
	p.given.Store(string(ch), app.WebSeen(parts))
	return in, err
}

func (p *pageProver) NewWebProof(res webauthn.Result, in app.ChallengeInput) (*app.WebProof, error) {
	ch, _ := in.Challenge()
	seen, _ := p.given.Load(string(ch))
	parts, _ := seen.(app.WebSeen)
	return p.WebProver.NewWebProof(res, in, parts)
}

// challengeOf is the challenge's input of repo's items alone (one part).
func challengeOf(p *app.Publish, repo string, items []app.ChallengeItem) (app.ChallengeInput, error) {
	return prover(p).NewChallengeInput(map[string][]app.ChallengeItem{repo: items})
}

// webRecord is web_approvals.challenge_input decoded (design.md 7.3): the whole T and
// the repository's part P_s.
func webRecord(t *testing.T, stored string) (whole, part []byte) {
	t.Helper()
	dec := base64.RawURLEncoding.DecodeString
	raw, err := dec(stored)
	if err != nil {
		t.Fatal(err)
	}
	var rec []string
	if err := json.Unmarshal(raw, &rec); err != nil || len(rec) != 3 || rec[0] != "yugao-web-approval-record/v2" {
		t.Fatalf("record %s: %v", raw, err)
	}
	if whole, err = dec(rec[1]); err != nil {
		t.Fatal(err)
	}
	if part, err = dec(rec[2]); err != nil {
		t.Fatal(err)
	}
	return whole, part
}

package wire

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
)

// The tests' prover of a Publish (openspec/changes/archive/2026-12-15-web-anywhere design.md 7.2): the
// server's one app.WebProver, given the passkeys a test sets with webCreds.

var provers sync.Map // *app.Publish → *app.WebProver

// webCreds gives p's tests a new prover of the passkeys c.
func webCreds(p *app.Publish, c app.WebCredentials) {
	provers.Store(p, app.NewWebProver(c, rand.Reader))
}

// prover is p's prover (one without passkeys when none was set).
func prover(p *app.Publish) *app.WebProver {
	v, _ := provers.LoadOrStore(p, app.NewWebProver(nil, rand.Reader))
	return v.(*app.WebProver)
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

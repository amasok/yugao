package app

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// A challenge of two repositories (openspec/changes/archive/2026-12-15-web-anywhere design.md 7.1): a part
// each, the whole listing their SHA-256 in the hex's order and naming neither, each part
// naming its own scope and items only.
func TestChallengeInputOfTwoRepositories(t *testing.T) {
	t.Parallel()
	w := NewWebProver(nil, rand.Reader)
	in, err := w.NewChallengeInput(map[string][]ChallengeItem{
		"acme/web": {{"c_web", readmodel.ScreenReview, fp("2")}},
		"acme/api": {{"c_api2", readmodel.ScreenPublish, fp("3")}, {"c_api1", readmodel.ScreenMerge, fp("1")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := in.Scopes(); !slices.Equal(got, []string{"acme/api", "acme/web"}) {
		t.Errorf("scopes = %v", got)
	}
	whole, _ := in.JSON()
	for _, s := range []string{"acme", "c_web", "c_api"} {
		if strings.Contains(string(whole), s) {
			t.Errorf("the whole names %q: %s", s, whole)
		}
	}
	var sums []string
	for _, s := range []string{"acme/api", "acme/web"} {
		p, ok := in.Part(s)
		if !ok {
			t.Fatalf("no part of %s", s)
		}
		if !partIn(whole, p) {
			t.Errorf("the part of %s is not in the whole", s)
		}
		other := "acme/web"
		if s == other {
			other = "acme/api"
		}
		if strings.Contains(string(p), other) {
			t.Errorf("the part of %s names %s: %s", s, other, p)
		}
		sum := sha256.Sum256(p)
		sums = append(sums, hex.EncodeToString(sum[:]))
	}
	slices.Sort(sums)
	var v []json.RawMessage
	if err := json.Unmarshal(whole, &v); err != nil || len(v) != 3 {
		t.Fatalf("whole %s: %v", whole, err)
	}
	var got []string
	json.Unmarshal(v[2], &got)
	if !slices.Equal(got, sums) {
		t.Errorf("the whole's hashes = %v, want %v", got, sums)
	}
	// Each part with its own random value: one part's hash does not tell another's.
	pa, _ := in.Part("acme/api")
	pw, _ := in.Part("acme/web")
	var va, vw []json.RawMessage
	json.Unmarshal(pa, &va)
	json.Unmarshal(pw, &vw)
	if string(va[1]) == string(vw[1]) || string(va[1]) == string(v[1]) {
		t.Error("the parts share a random value")
	}
	// The items of a part by the change's order; a part looked up without case.
	if its := in.Items("ACME/API"); len(its) != 2 || its[0].Change != "c_api1" {
		t.Errorf("items of acme/api = %+v", its)
	}
}

// Two parts of one scope without case, MaxWebScreens over all the parts, or an empty part
// make no challenge; one change of two repositories does.
func TestAttackChallengeInputParts(t *testing.T) {
	t.Parallel()
	w := NewWebProver(nil, rand.Reader)
	one := func(c string) []ChallengeItem { return []ChallengeItem{{c, readmodel.ScreenMerge, fp("1")}} }
	if _, err := w.NewChallengeInput(map[string][]ChallengeItem{"acme/api": one("c1"), "ACME/Api": one("c2")}); err == nil {
		t.Error("two parts of acme/api by case made a challenge")
	}
	if _, err := w.NewChallengeInput(map[string][]ChallengeItem{"acme/api": one("c1"), "acme/web": nil}); err == nil {
		t.Error("an empty part made a challenge")
	}
	if _, err := w.NewChallengeInput(nil); err == nil {
		t.Error("no part made a challenge")
	}
	if _, err := w.NewChallengeInput(map[string][]ChallengeItem{"acme/api": one("c1"), "acme/web": one("c1")}); err != nil {
		t.Errorf("one change id of two repositories: %v", err)
	}
	parts := map[string][]ChallengeItem{}
	for i := range MaxWebScreens + 1 {
		parts[fmt.Sprintf("acme/r%02d", i)] = one("c1")
	}
	if _, err := w.NewChallengeInput(parts); err == nil {
		t.Errorf("%d screens of %d repositories made a challenge", MaxWebScreens+1, len(parts))
	}
	delete(parts, "acme/r00")
	if _, err := w.NewChallengeInput(parts); err != nil {
		t.Errorf("%d screens: %v", MaxWebScreens, err)
	}
}

// A proof's item is taken once by (scope, change), the scope without case, and only from
// its own part.
func TestWebProofTakesByScope(t *testing.T) {
	t.Parallel()
	parts := map[string][]ChallengeItem{
		"acme/api": {{"c1", readmodel.ScreenMerge, fp("1")}},
		"acme/web": {{"c1", readmodel.ScreenMerge, fp("2")}},
	}
	in, err := NewWebProver(nil, rand.Reader).NewChallengeInput(parts)
	if err != nil {
		t.Fatal(err)
	}
	pr := &WebProof{input: in, seen: parts, used: map[[2]string]bool{}}
	it, part, err := pr.take("ACME/web", "c1", readmodel.ScreenMerge)
	if err != nil || it.Fingerprint != fp("2") || !strings.Contains(string(part), `"acme/web"`) {
		t.Fatalf("take = %+v %s %v", it, part, err)
	}
	if _, _, err := pr.take("acme/web", "c1", readmodel.ScreenMerge); err == nil {
		t.Error("the same (scope, change) taken twice")
	}
	if _, _, err := pr.take("acme/api", "c1", readmodel.ScreenPublish); err == nil {
		t.Error("taken with another kind")
	}
	if _, _, err := pr.take("acme/cli", "c1", readmodel.ScreenMerge); err == nil {
		t.Error("taken from a repository not in the challenge")
	}
	if it, _, err := pr.take("acme/api", "c1", readmodel.ScreenMerge); err != nil || it.Fingerprint != fp("1") {
		t.Errorf("acme/api's = %+v %v", it, err)
	}
}

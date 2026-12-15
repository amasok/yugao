package app

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

func fp(c string) string { return strings.Repeat(c, 64) }

// challengeInput is NewChallengeInput of one part (repo's), with the system's randomness.
func challengeInput(repo string, items []ChallengeItem) (ChallengeInput, error) {
	return NewWebProver(nil, rand.Reader).NewChallengeInput(map[string][]ChallengeItem{repo: items})
}

// The challenge's random values (the whole's and each part's) come from the prover's
// source of randomness, and a source that fails makes no challenge.
func TestNewChallengeInputReadsTheProversRand(t *testing.T) {
	t.Parallel()
	items := []ChallengeItem{{"c1", readmodel.ScreenMerge, fp("1")}}
	seed := append(bytes.Repeat([]byte{7}, 32), bytes.Repeat([]byte{8}, 32)...)
	in, err := NewWebProver(nil, bytes.NewReader(seed)).NewChallengeInput(map[string][]ChallengeItem{"o/n": items})
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	if in.nonce != enc(seed[:32]) || in.parts[0].nonce != enc(seed[32:]) {
		t.Errorf("nonces = %q %q, want them from the prover's rand", in.nonce, in.parts[0].nonce)
	}
	short := NewWebProver(nil, bytes.NewReader(seed[:63]))
	if _, err := short.NewChallengeInput(map[string][]ChallengeItem{"o/n": items}); err == nil {
		t.Error("a source of 63 bytes made a challenge of a part")
	}
}

// NewChallengeInput's checks (design.md 7.1): 1 to 20 screens in all, one of a change in a
// part, a known kind, a fingerprint of 64 lower-case hex digits, a scope.
func TestAttackNewChallengeInputChecks(t *testing.T) {
	t.Parallel()
	item := func(change, kind, f string) ChallengeItem {
		return ChallengeItem{Change: change, Kind: kind, Fingerprint: f}
	}
	many := func(n int) []ChallengeItem {
		var out []ChallengeItem
		for i := range n {
			out = append(out, item("c"+string(rune('a'+i)), readmodel.ScreenMerge, fp("1")))
		}
		return out
	}
	for name, tc := range map[string]struct {
		repo  string
		items []ChallengeItem
		ok    bool
	}{
		"none":            {"o/n", nil, false},
		"one":             {"o/n", many(1), true},
		"twenty":          {"o/n", many(20), true},
		"twenty-one":      {"o/n", many(21), false},
		"same change":     {"o/n", []ChallengeItem{item("c1", readmodel.ScreenMerge, fp("1")), item("c1", readmodel.ScreenPublish, fp("2"))}, false},
		"unknown kind":    {"o/n", []ChallengeItem{item("c1", "delete_repo", fp("1"))}, false},
		"empty kind":      {"o/n", []ChallengeItem{item("c1", "", fp("1"))}, false},
		"short digest":    {"o/n", []ChallengeItem{item("c1", readmodel.ScreenMerge, strings.Repeat("1", 63))}, false},
		"long digest":     {"o/n", []ChallengeItem{item("c1", readmodel.ScreenMerge, strings.Repeat("1", 65))}, false},
		"upper digest":    {"o/n", []ChallengeItem{item("c1", readmodel.ScreenMerge, strings.Repeat("A", 64))}, false},
		"non-hex digest":  {"o/n", []ChallengeItem{item("c1", readmodel.ScreenMerge, strings.Repeat("g", 64))}, false},
		"newline digest":  {"o/n", []ChallengeItem{item("c1", readmodel.ScreenMerge, strings.Repeat("1", 63)+"\n")}, false},
		"empty change":    {"o/n", []ChallengeItem{item("", readmodel.ScreenMerge, fp("1"))}, false},
		"empty repo":      {"", many(1), false},
		"respond, review": {"o/n", []ChallengeItem{item("c1", readmodel.ScreenRespond, fp("1")), item("c2", readmodel.ScreenReview, fp("2"))}, true},
	} {
		in, err := challengeInput(tc.repo, tc.items)
		if (err == nil) != tc.ok {
			t.Errorf("%s: err = %v", name, err)
			continue
		}
		if err == nil {
			if _, err := in.Challenge(); err != nil {
				t.Errorf("%s: challenge: %v", name, err)
			}
		}
	}
}

// The items are in the order of the change's id whatever order they were given in, the
// part's JSON is the design's array, the whole lists the part's SHA-256 only, and two
// inputs differ by their random values.
func TestAttackChallengeInputJSON(t *testing.T) {
	t.Parallel()
	items := []ChallengeItem{{"c2", readmodel.ScreenReview, fp("2")}, {"c1", readmodel.ScreenMerge, fp("1")}}
	a, err := challengeInput("o/n", items)
	if err != nil {
		t.Fatal(err)
	}
	if items[0].Change != "c2" {
		t.Error("the caller's slice was reordered")
	}
	part, ok := a.Part("o/n")
	if !ok {
		t.Fatal("no part of o/n")
	}
	var v []json.RawMessage
	if err := json.Unmarshal(part, &v); err != nil || len(v) != 4 {
		t.Fatalf("part %s: %v", part, err)
	}
	var ver, repo string
	var rows [][]string
	json.Unmarshal(v[0], &ver)
	json.Unmarshal(v[2], &repo)
	json.Unmarshal(v[3], &rows)
	if ver != "yugao-web-approval-part/v2" || repo != "o/n" || len(rows) != 2 || rows[0][0] != "c1" || rows[1][0] != "c2" ||
		rows[0][1] != readmodel.ScreenMerge || rows[0][2] != fp("1") {
		t.Errorf("part = %s", part)
	}
	whole, _ := a.JSON()
	sum := sha256.Sum256(part)
	if want := `["yugao-web-approval/v2","` + a.nonce + `",["` + hex.EncodeToString(sum[:]) + `"]]`; string(whole) != want {
		t.Errorf("whole = %s, want %s", whole, want)
	}
	// As JSON strings: the digest's hex may have "c1" in it by chance.
	if strings.Contains(string(whole), `"o/n"`) || strings.Contains(string(whole), `"c1"`) {
		t.Errorf("the whole names the repository or a change: %s", whole)
	}
	c, _ := challengeInput("o/n", items)
	ja, _ := a.JSON()
	jc, _ := c.JSON()
	pc, _ := c.Part("o/n")
	if string(ja) == string(jc) || string(part) == string(pc) {
		t.Error("two inputs of the same screens are the same: no random value")
	}
	// Items is a copy.
	got := a.Items("o/n")
	got[0].Fingerprint = fp("9")
	if a.Items("o/n")[0].Fingerprint != fp("1") {
		t.Error("Items shares the input's slice")
	}
	if _, ok := a.Part("x/y"); ok || a.Items("x/y") != nil {
		t.Error("a part of a repository not in the input")
	}
	// The zero input is not well formed.
	if _, err := (ChallengeInput{}).Challenge(); err == nil {
		t.Error("the zero input has a challenge")
	}
}

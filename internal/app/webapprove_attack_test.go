package app

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

func fp(c string) string { return strings.Repeat(c, 64) }

// challengeInput is NewChallengeInput of use cases whose randomness is the system's.
func challengeInput(repo string, items []ChallengeItem) (ChallengeInput, error) {
	return (&Publish{deps: deps{rand: rand.Reader}}).NewChallengeInput(repo, items)
}

// The challenge's random value comes from the use cases' source of randomness (deps.rand),
// as the ids do, and a source that fails makes no challenge.
func TestNewChallengeInputReadsDepsRand(t *testing.T) {
	t.Parallel()
	items := []ChallengeItem{{"c1", readmodel.ScreenMerge, fp("1")}}
	seed := bytes.Repeat([]byte{7}, 32)
	in, err := (&Publish{deps: deps{rand: bytes.NewReader(seed)}}).NewChallengeInput("o/n", items)
	if err != nil {
		t.Fatal(err)
	}
	if want := base64.RawURLEncoding.EncodeToString(seed); in.nonce != want {
		t.Errorf("nonce = %q, want %q (from deps.rand)", in.nonce, want)
	}
	short := &Publish{deps: deps{rand: bytes.NewReader(seed[:31])}}
	if _, err := short.NewChallengeInput("o/n", items); err == nil {
		t.Error("a source of 31 bytes made a challenge")
	}
}

// NewChallengeInput's checks (design.md 4.2): 1 to 20 screens, one of a change, a known
// kind, a fingerprint of 64 lower-case hex digits.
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
// JSON is the design's array, and two inputs differ by their random value.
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
	b, _ := a.JSON()
	var v []json.RawMessage
	if err := json.Unmarshal(b, &v); err != nil || len(v) != 4 {
		t.Fatalf("json %s: %v", b, err)
	}
	var ver, repo string
	var rows [][]string
	json.Unmarshal(v[0], &ver)
	json.Unmarshal(v[2], &repo)
	json.Unmarshal(v[3], &rows)
	if ver != "yugao-web-approval/v1" || repo != "o/n" || len(rows) != 2 || rows[0][0] != "c1" || rows[1][0] != "c2" ||
		rows[0][1] != readmodel.ScreenMerge || rows[0][2] != fp("1") {
		t.Errorf("json = %s", b)
	}
	c, _ := challengeInput("o/n", items)
	ja, _ := a.JSON()
	jc, _ := c.JSON()
	if string(ja) == string(jc) {
		t.Error("two inputs of the same screens are the same: no random value")
	}
	// Items() is a copy.
	got := a.Items()
	got[0].Fingerprint = fp("9")
	if a.Items()[0].Fingerprint != fp("1") {
		t.Error("Items shares the input's slice")
	}
	// The zero input is not well formed.
	if _, err := (ChallengeInput{}).Challenge(); err == nil {
		t.Error("the zero input has a challenge")
	}
}

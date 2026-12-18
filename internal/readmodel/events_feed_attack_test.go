package readmodel

import (
	"strings"
	"testing"
)

// The agent's cursor is untrusted input (#215, hub-feed design.md 2.2 and 4): the GitHub
// part is 12 lowercase hexadecimal digits, once, last of all; the 8 KiB is the store's part.

func TestAttackParseFeedCursorCharacters(t *testing.T) {
	t.Parallel()
	const id = "9c0d1e2f3a4b"
	store := "e1_a1b2c3d4.3f9a0c1b2d4e.124"
	for name, s := range map[string]string{
		"nul in id":        store + "_gh.9c0d1e2f3a\x00b",
		"nul after":        store + "_gh." + id + "\x00",
		"tab":              store + "_gh." + id + "\t",
		"cr":               store + "_gh." + id + "\r",
		"del":              store + "_gh." + id + "\x7f",
		"escape":           store + "_gh.\x1b[31m" + id[:6],
		"space":            store + "_gh. " + id[:11],
		"space before":     store + " _gh." + id,
		"fullwidth digits": store + "_gh.９c0d1e2f3a4b",
		"multi byte":       store + "_gh.9c0d1e2f3aé",
		"newline inside":   store + "_gh.9c0d1e\n2f3a4b",
		"nul in store":     "e1_a1b2c3d4\x00.3f9a0c1b2d4e.124_gh." + id,
		"dots":             store + "_gh..." + id[:9],
		"gh in key":        "e1_gh.9c0d1e2f.3f9a0c1b2d4e.1_gh." + id,
		"plus":             store + "_gh.+" + id[:11],
		"minus":            store + "_gh.-" + id[:11],
		"0x":               store + "_gh.0x" + id[:10],
		"upper prefix":     "E1_gh." + id,
		"gh only":          "e1_gh",
		"gh dot":           "e1_gh.",
		"only underscore":  "e1__",
		"two joints":       store + "__gh." + id,
		"empty":            "",
		"prefix only no _": "e1",
	} {
		if _, gh, err := ParseFeedCursor(s); err == nil {
			t.Errorf("%s: took %q (gh %q)", name, s, gh)
		}
		if _, err := ParseCursor(s); err == nil {
			t.Errorf("%s: ParseCursor took %q", name, s)
		}
	}
}

// What a server gives, a server takes: WithGitHub then ParseFeedCursor returns the same.
func TestAttackWithGitHubRoundTrip(t *testing.T) {
	t.Parallel()
	const id = "0123456789ab"
	for _, store := range []string{"", "e1_", "e1_a1b2c3d4.3f9a0c1b2d4e.0", "e1_a1b2c3d4.3f9a0c1b2d4e.9223372036854775807_b1b2c3d4.3f9a0c1b2d4e.5", storeCursorOf(t, MaxCursorBytes)} {
		s := WithGitHub(store, id)
		c, gh, err := ParseFeedCursor(s)
		if err != nil || gh != id {
			t.Errorf("round trip of %d bytes: %v %q", len(store), err, gh)
			continue
		}
		want := store
		if want == "" {
			want = "e1_"
		}
		if got := c.String(); got != want && !(want == "e1_" && got == "") {
			t.Errorf("store's part changed: %q -> %q", want, got)
		}
		// Without the GitHub part, the same store's cursor.
		c2, gh2, err := ParseFeedCursor(want)
		if err != nil || gh2 != "" || len(c2) != len(c) {
			t.Errorf("without: %v %q", err, gh2)
		}
	}
}

// 8 KiB is for the store's part, 16 bytes more for the GitHub part only: the edge on both
// sides, and a name one byte longer or shorter at the 8 KiB + 16 length.
func TestAttackParseFeedCursorEdges(t *testing.T) {
	t.Parallel()
	const id = "9c0d1e2f3a4b"
	for n, want := range map[int]bool{MaxCursorBytes - 1: true, MaxCursorBytes: true, MaxCursorBytes + 1: false} {
		s := WithGitHub(storeCursorOf(t, n), id)
		if _, gh, err := ParseFeedCursor(s); (err == nil) != want || (want && gh != id) {
			t.Errorf("store's part %d + gh: err %v", n, err)
		}
		// The store's part alone: the same edge.
		if _, _, err := ParseFeedCursor(storeCursorOf(t, n)); (err == nil) != want {
			t.Errorf("store's part %d alone: err %v", n, err)
		}
	}
	full := storeCursorOf(t, MaxCursorBytes)
	for name, s := range map[string]string{
		"13 digits at the edge":                full + "_gh." + id + "0",
		"11 digits at the edge":                full + "_gh." + id[:11],
		"two parts at 8 KiB":                   full + "_gh." + id + "_gh." + id,
		"the store's last key kept as a joint": full + "_gh.",
	} {
		if _, _, err := ParseFeedCursor(s); err == nil {
			t.Errorf("%s: took (%d bytes)", name, len(s))
		}
	}
	// A cursor that is only long: refused by its length, at once.
	for _, n := range []int{MaxCursorBytes + 17, MaxCursorBytes + 100, 1 << 20} {
		if _, _, err := ParseFeedCursor("e1_gh." + strings.Repeat("a", n)); err == nil {
			t.Errorf("%d bytes taken", n)
		}
	}
}

// The GitHub part never makes a store key: the cursor it returns lists store keys only.
func TestAttackParseFeedCursorKeepsNoGitHubInStore(t *testing.T) {
	t.Parallel()
	c, gh, err := ParseFeedCursor("e1_gh.9c0d1e2f3a4b")
	if err != nil || gh != "9c0d1e2f3a4b" || len(c) != 0 {
		t.Fatalf("= %v %q %v", c, gh, err)
	}
	if s := c.String(); strings.Contains(s, "gh") || strings.Contains(s, "9c0d") {
		t.Errorf("String = %q", s)
	}
}

func TestAttackValidFeedID(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]bool{
		"0123456789ab": true, "ffffffffffff": true, "000000000000": true,
		"": false, "0123456789a": false, "0123456789abc": false, "0123456789AB": false,
		"0123456789a\n": false, "0123456789ag": false, " 123456789ab": false, "../../../etc": false,
	} {
		if got := ValidFeedID(s); got != want {
			t.Errorf("ValidFeedID(%q) = %v", s, got)
		}
	}
}

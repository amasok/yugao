package review

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

func TestAttackParseReviewerName(t *testing.T) {
	ok := map[string]ReviewerName{
		"octocat":                         {Name: "octocat"},
		"@Octocat":                        {Name: "octocat"},
		"  octocat\t":                     {Name: "octocat"},
		strings.Repeat("a", 39):           {Name: strings.Repeat("a", 39)},
		"a-b":                             {Name: "a-b"},
		"Org/Core":                        {Team: true, Name: "org/core"},
		"@org/core_team-1":                {Team: true, Name: "org/core_team-1"},
		"org/" + strings.Repeat("s", 100): {Team: true, Name: "org/" + strings.Repeat("s", 100)},
	}
	for in, want := range ok {
		got, err := ParseReviewerName(in)
		if err != nil || got != want {
			t.Errorf("%q: %+v, %v", in, got, err)
		}
	}
	bad := []string{
		"", " ", "@", "@@octocat", "@@a/b", strings.Repeat("a", 40), "-a", "a_b", "a b", "a\tb", "a\x00", "a\x1b[31m", "ａｂ", "日本語",
		"a/b/c", "org/", "/core", "org/-s", "org/_s", "org/" + strings.Repeat("s", 101), "org/co re", "org/co\nre", "@ org/core",
		"org /core", "org/core/", "a‮bc", "a[bot]", "-org/core", strings.Repeat("o", 40) + "/core", "org/ｃ",
	}
	for _, in := range bad {
		if n, err := ParseReviewerName(in); !errors.Is(err, ErrReviewerForm) {
			t.Errorf("%q accepted: %+v, %v", in, n, err)
		}
	}
	n, _ := ParseReviewerName("Org/Core")
	if n.Org() != "org" || n.Slug() != "core" || n.String() != "org/core" {
		t.Errorf("%+v", n)
	}
	u, _ := ParseReviewerName("Bob")
	if u.Org() != "" || u.Slug() != "" {
		t.Errorf("%+v", u)
	}
}

func names(n int) []string {
	var out []string
	for i := 0; i < n; i++ {
		out = append(out, fmt.Sprintf("user%d", i))
	}
	return out
}

func TestAttackParseReviewers(t *testing.T) {
	if got, err := ParseReviewers(names(15), "octo", MaxReviewers); err != nil || len(got) != 15 {
		t.Errorf("15: %d, %v", len(got), err)
	}
	if _, err := ParseReviewers(names(16), "octo", MaxReviewers); !errors.Is(err, ErrTooManyReviewers) {
		t.Errorf("16: %v", err)
	}
	// Names that are the same in lower case count once, so 16 given with a repeat is fine.
	in := append(names(15), "USER0", "@user1", " user2 ")
	if got, err := ParseReviewers(in, "octo", MaxReviewers); err != nil || len(got) != 15 {
		t.Errorf("repeats: %d, %v", len(got), err)
	}
	// The user and the team of one text are two names.
	if got, err := ParseReviewers([]string{"a", "octo/a"}, "octo", 15); err != nil || len(got) != 2 {
		t.Errorf("%v %v", got, err)
	}
	// The order given is kept.
	got, _ := ParseReviewers([]string{"zed", "Alpha", "mid"}, "", 15)
	if len(got) != 3 || got[0].Name != "zed" || got[1].Name != "alpha" {
		t.Errorf("%v", got)
	}
	// Another organization's team; the owner's case does not matter; "" is any.
	_, err := ParseReviewers([]string{"a", "other/core"}, "octo", 15)
	var re *ReviewerError
	if !errors.As(err, &re) || re.Index != 1 || !errors.Is(err, ErrReviewerOrg) {
		t.Errorf("org: %v", err)
	}
	if _, err := ParseReviewers([]string{"OCTO/core"}, "Octo", 15); err != nil {
		t.Errorf("owner case: %v", err)
	}
	if _, err := ParseReviewers([]string{"other/core"}, "", 15); err != nil {
		t.Errorf("any org: %v", err)
	}
	// The first bad one: which and how it is shown.
	evil := "a\x1b[2J\x07‮" + strings.Repeat("z", 200)
	_, err = ParseReviewers([]string{"ok", evil}, "octo", 15)
	if !errors.As(err, &re) || re.Index != 1 {
		t.Fatalf("%v", err)
	}
	msg := err.Error()
	if strings.ContainsAny(msg, "\x1b\x07‮") || len(msg) > 200 || !strings.Contains(msg, "2 件目") {
		t.Errorf("message = %q (%d bytes)", msg, len(msg))
	}
	if got, err := ParseReviewers(nil, "octo", 15); err != nil || len(got) != 0 {
		t.Errorf("none: %v %v", got, err)
	}
}

func TestAttackShowName(t *testing.T) {
	long := strings.Repeat("あ", 100)
	s := ShowName(long)
	if strings.Contains(s, "あ") || len(s) > 64*4+10 {
		t.Errorf("not ASCII or not cut: %d %q", len(s), s)
	}
	// Cut mid-character: no broken UTF-8 reaches the output (it is all escapes).
	for n := 60; n < 70; n++ {
		out := ShowName(strings.Repeat("x", n-1) + "あ" + "い")
		if strings.ContainsRune(out, 0xFFFD) || strings.ContainsAny(out, "\n\r\x00") {
			t.Errorf("%d: %q", n, out)
		}
	}
	if got := ShowName("a\nb"); got != `"a\nb"` {
		t.Errorf("%q", got)
	}
	// Exactly 64 is not cut.
	if got := ShowName(strings.Repeat("a", 64)); strings.Contains(got, "…") {
		t.Errorf("cut at 64: %q", got)
	}
	if got := ShowName(strings.Repeat("a", 65)); !strings.Contains(got, "\\u2026") {
		t.Errorf("not cut at 65: %q", got)
	}
}

func TestAttackFilterReviewers(t *testing.T) {
	in := []string{"alice", "bad name", "Alice", "other/core", "octo/Core", "", "bob"}
	kept, dropped := FilterReviewers(in, "octo", 15)
	if len(kept) != 3 || dropped != 3 || kept[0].Name != "alice" || kept[1].Name != "octo/core" || kept[2].Name != "bob" {
		t.Errorf("kept = %v dropped = %d", kept, dropped)
	}
	kept, dropped = FilterReviewers(names(20), "octo", 15)
	if len(kept) != 15 || dropped != 5 {
		t.Errorf("%d %d", len(kept), dropped)
	}
	// Repeats past the limit are not counted as dropped for the limit.
	kept, _ = FilterReviewers(append(names(15), "user0"), "octo", 15)
	if len(kept) != 15 {
		t.Errorf("%d", len(kept))
	}
	kept, dropped = FilterReviewers(nil, "octo", 15)
	if len(kept) != 0 || dropped != 0 {
		t.Error("nil")
	}
}

func TestAttackValidNodeIDAndSlug(t *testing.T) {
	for id, want := range map[string]bool{"U_kgDOA": true, "MDQ6VXNlcjE=": true, "": false, "a b": false, "a\n": false,
		strings.Repeat("a", 100): true, strings.Repeat("a", 101): false, "é": false} {
		if ValidNodeID(id) != want {
			t.Errorf("ValidNodeID(%q) != %v", id, want)
		}
	}
	for s, want := range map[string]bool{"a": true, "a_-b": true, "": false, "-a": false, "_a": false, "a b": false, strings.Repeat("a", 101): false} {
		if ValidTeamSlug(s) != want {
			t.Errorf("ValidTeamSlug(%q) != %v", s, want)
		}
	}
	for s, want := range map[string]bool{"o/c": true, "o/": false, "/c": false, "oc": false, "o/c/d": false, "@o/c": false, "o/c c": false} {
		if ValidTeamName(s) != want {
			t.Errorf("ValidTeamName(%q) != %v", s, want)
		}
	}
	if (FoundReviewer{ID: "U_1", Why: WhyNoUser.In(i18n.Ja)}).OK() || (FoundReviewer{}).OK() || !(FoundReviewer{ID: "U_1"}).OK() {
		t.Error("OK")
	}
}

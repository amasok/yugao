package review

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// Hostile names and bodies of the proposals of artifacts (design-write.md 3.2).

func TestAttackArtifactDraftName(t *testing.T) {
	t.Parallel()
	check := func(s string) error { return ValidArtifactDraftName(s, termsafe.Safe, textfit.Fold) }
	for name, s := range map[string]string{
		"NUL":                  "a\x00b",
		"newline":              "a\nb",
		"tab":                  "a\tb",
		"DEL":                  "a\x7fb",
		"C1":                   "a\u009bb",
		"zero width space":     "a\u200bb",
		"zero width joiner":    "a\u200db",
		"bidi override":        "a\u202eb",
		"bidi isolate":         "a\u2066b",
		"BOM":                  "\ufeffab",
		"combining mark":       "e\u0301",
		"variation selector":   "a\ufe0fb",
		"invalid UTF-8":        "a\xffb",
		"a surrogate's bytes":  "a\xed\xa0\x80b",
		"no-break space":       "a\u00a0b",
		"ideographic space":    "a\u3000b",
		"line separator":       "a\u2028b",
		"full width slash":     "a\uff0fb",
		"full width stop":      "\uff0eab",
		"backslash":            `a\b`,
		"leading dot":          ".ab",
		"trailing dot":         "ab.",
		"leading underscore":   "_ab",
		"trailing hyphen":      "ab-",
		"leading space":        " ab",
		"trailing space":       "ab ",
		"parent":               "..",
		"superscript":          "a\u00b2",
		"hangul filler":        "report\u3164",
		"only fillers":         "\u3164\u3164",
		"choseong filler":      "a\u115fb",
		"jungseong filler":     "a\u1160b",
		"half width filler":    "a\uffa0b",
		"over 200 bytes, wide": strings.Repeat("\u3042", 67),
	} {
		if err := check(s); err == nil {
			t.Errorf("%s: %q taken", name, s)
		}
	}
	for _, s := range []string{"123", "\uff11\uff12\uff13", "\u0663\u0664", "1\uff12"} {
		if err := check(s); !errors.Is(err, ErrArtifactDraftDigits) {
			t.Errorf("digits %q: %v", s, err)
		}
	}
	for _, s := range []string{
		strings.Repeat("a", 200), strings.Repeat("\u3042", 66) + "ab", "a..b", "a-_.b", "1.0", "\u5831\u544a \u66f8",
	} {
		if err := check(s); err != nil {
			t.Errorf("%q refused: %v", s, err)
		}
	}
}

func TestAttackArtifactDraftBodyBounds(t *testing.T) {
	t.Parallel()
	check := func(s string) (string, error) { return CheckArtifactDraftBody(s, termsafe.Safe) }
	max := MaxArtifactDraftBody
	// The bound is of the text after CRLF is made LF: every line of it may be CRLF.
	if got, err := check(strings.Repeat("a\r\n", max/2)); err != nil || len(got) != max {
		t.Errorf("max bytes of CRLF lines: %d, %v", len(got), err)
	}
	if _, err := check(strings.Repeat("a\r\n", max/2) + "a"); !errors.Is(err, ErrArtifactDraftLong) {
		t.Errorf("one byte over once LF: %v", err)
	}
	if _, err := check(strings.Repeat("a", max)); err != nil {
		t.Errorf("max bytes: %v", err)
	}
	// Bytes, not characters.
	if _, err := check(strings.Repeat("\u3042", max/3+1)); !errors.Is(err, ErrArtifactDraftLong) {
		t.Errorf("wide over the bytes: %v", err)
	}
	if _, err := check(strings.Repeat("\x00", 64<<20)); !errors.Is(err, ErrArtifactDraftLong) {
		t.Errorf("a huge body: %v", err)
	}
	for name, s := range map[string]string{
		"lone CR": "a\rb", "CR CR LF": "a\r\r\nb", "NUL": "a\x00b", "escape": "a\x1b[2Jb",
		"bidi": "a\u202eb", "invalid UTF-8": "a\xffb", "C1": "a\u009bb",
	} {
		if _, err := check(s); !errors.Is(err, ErrArtifactDraftUnsafe) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, s := range []string{"", " ", "\n\n", "\t\r\n ", "\u3000"} {
		if _, err := check(s); !errors.Is(err, ErrArtifactDraftEmpty) {
			t.Errorf("%q: %v", s, err)
		}
	}
	// Tabs stay: what is kept is what was written.
	if got, err := check("\ta\t\n"); err != nil || got != "\ta\t\n" {
		t.Errorf("tabs: %q %v", got, err)
	}
}

// An agent gets nothing of the user's by another name, by a full width one, or by filling
// the list.
func TestAttackArtifactDraftWriter(t *testing.T) {
	t.Parallel()
	now := time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC)
	agent := actor.AgentMCP("x")
	write := func(cur []ArtifactDraft, name string, by actor.Actor) (ArtifactDraft, error) {
		return WriteArtifactDraft(cur, "c_1", name, "body", by, nil, 0, now, termsafe.Safe, textfit.Fold)
	}
	cur := []ArtifactDraft{{ChangeID: "c_1", Name: "Report", Body: "the user's", ProposedBy: actor.UserTUI, CreatedAt: now}}
	for _, name := range []string{"report", "REPORT", "\uff32\uff45\uff50\uff4f\uff52\uff54"} {
		for _, by := range []actor.Actor{agent, actor.UserTUI} {
			if _, err := write(cur, name, by); !errors.Is(err, ErrArtifactDraftClash) {
				t.Errorf("%s as %q: %v", by, name, err)
			}
		}
		if err := WithdrawArtifactDraft(cur, name, agent); !errors.Is(err, ErrNoArtifactDraft) {
			t.Errorf("withdraw %q: %v", name, err)
		}
	}
	if _, err := write(cur, "Report", agent); !errors.Is(err, ErrArtifactDraftByUser) {
		t.Errorf("the agent over the user's: %v", err)
	}
	full := cur
	for i := len(full); i < MaxArtifactDrafts; i++ {
		full = append(full, ArtifactDraft{Name: "n" + string(rune('a'+i)), ProposedBy: agent})
	}
	if _, err := write(full, "one more", agent); !errors.Is(err, ErrArtifactDraftMany) {
		t.Errorf("an eleventh: %v", err)
	}
	// One of the ten is still replaced.
	if _, err := write(full, "nb", agent); err != nil {
		t.Errorf("replacing at the bound: %v", err)
	}
}

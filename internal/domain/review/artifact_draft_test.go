package review

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/amasok/yugao/internal/domain/actor"
)

// The rules of a proposal of an artifact (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md
// 3 章, 9 章の「案」).

// noEscape stands for termsafe.Safe: a control character other than a line break or a tab
// would be changed.
func noEscape(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) < 0
}

// lowerFold stands for textfit.Fold: the case folded, the spaces made one.
func lowerFold(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

func TestValidArtifactDraftName(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		want error
	}{
		{"test-report", nil},
		{"Test Report v1.2_final", nil},
		{"設計メモ", nil},
		{"a", nil},
		{"v2", nil},
		{strings.Repeat("a", MaxArtifactDraftName), nil},
		{"", ErrArtifactDraftName},
		{strings.Repeat("a", MaxArtifactDraftName+1), ErrArtifactDraftName},
		{strings.Repeat("あ", MaxArtifactDraftName/3+1), ErrArtifactDraftName}, // bytes, not characters
		{"12345", ErrArtifactDraftDigits},                                     // GitHub reads a number
		{"１２３", ErrArtifactDraftDigits},
		{"-report", ErrArtifactDraftName},
		{"report.", ErrArtifactDraftName},
		{" report", ErrArtifactDraftName},
		{"report ", ErrArtifactDraftName},
		{"a  b", ErrArtifactDraftName}, // spaces in a row
		{"a/b", ErrArtifactDraftName},
		{"..", ErrArtifactDraftName},
		{"a\tb", ErrArtifactDraftName},
		{"a\nb", ErrArtifactDraftName},
		{"a\x1b[2Jb", ErrArtifactDraftName},
		{"a\u200bb", ErrArtifactDraftName},   // zero width space
		{"a\u202eb", ErrArtifactDraftName},   // right-to-left override
		{"cafe\u0301", ErrArtifactDraftName}, // a combining mark
		{"a\u3000b", ErrArtifactDraftName},   // a space of another kind
		{"a\xffb", ErrArtifactDraftName},
		{"a?b", ErrArtifactDraftName},
		{"a%2Fb", ErrArtifactDraftName},
	} {
		if err := ValidArtifactDraftName(tc.name, noEscape, lowerFold); !errors.Is(err, tc.want) || (tc.want == nil) != (err == nil) {
			t.Errorf("%q: %v, want %v", tc.name, err, tc.want)
		}
	}
	// What the safety check would change is refused, whatever the letters.
	if err := ValidArtifactDraftName("fine", func(string) bool { return false }, lowerFold); !errors.Is(err, ErrArtifactDraftName) {
		t.Errorf("an unsafe name: %v", err)
	}
}

func TestCheckArtifactDraftBody(t *testing.T) {
	t.Parallel()
	if got, err := CheckArtifactDraftBody("# A\r\nb\r\n", noEscape); err != nil || got != "# A\nb\n" {
		t.Errorf("CRLF: %q, %v", got, err)
	}
	if _, err := CheckArtifactDraftBody(strings.Repeat("a", MaxArtifactDraftBody), noEscape); err != nil {
		t.Errorf("at the limit: %v", err)
	}
	for body, want := range map[string]error{
		"":          ErrArtifactDraftEmpty,
		" \n\t ":    ErrArtifactDraftEmpty,
		"a\xffb":    ErrArtifactDraftUnsafe,
		"a\x1b[2Jb": ErrArtifactDraftUnsafe,
		strings.Repeat("a", MaxArtifactDraftBody+1):   ErrArtifactDraftLong,
		strings.Repeat("a", 2*MaxArtifactDraftBody+1): ErrArtifactDraftLong,
		strings.Repeat("あ", MaxArtifactDraftBody/3+1): ErrArtifactDraftLong,
	} {
		if _, err := CheckArtifactDraftBody(body, noEscape); !errors.Is(err, want) {
			t.Errorf("%.12q (%d bytes): %v, want %v", body, len(body), err, want)
		}
	}
}

func TestWriteArtifactDraft(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC)
	agent, user := actor.AgentMCP("claude-code"), actor.UserTUI
	write := func(cur []ArtifactDraft, name string, by actor.Actor, copies []Artifact, at time.Time) (ArtifactDraft, error) {
		return WriteArtifactDraft(cur, "c1", name, "body of "+name, by, copies, 1001, at, noEscape, lowerFold)
	}
	// A new one: no artifact of that name by the viewer, so nothing was seen.
	copies := []Artifact{
		{Number: 3, Name: "report", CreatorID: 7, BodySHA: "theirs"},     // another's of the same name: not replaced
		{Number: 5, Name: "notes", CreatorID: 1001, BodySHA: "old"},      // the viewer's
		{Number: 9, Name: "notes", CreatorID: 1001, BodySHA: "newest"},   // the viewer's, newer
		{Number: 12, Name: "Notes", CreatorID: 1001, BodySHA: "another"}, // another name
	}
	d, err := write(nil, "report", agent, copies, t0)
	if err != nil || d.SeenNumber != 0 || d.SeenSHA != "" || d.ProposedBy != agent || d.ChangeID != "c1" || !d.CreatedAt.Equal(t0) || !d.UpdatedAt.Equal(t0) {
		t.Fatalf("a new one: %+v, %v", d, err)
	}
	// One that replaces: what was seen is the viewer's newest of that very name.
	n, err := write([]ArtifactDraft{d}, "notes", agent, copies, t0)
	if err != nil || n.SeenNumber != 9 || n.SeenSHA != "newest" {
		t.Fatalf("a replacing one: %+v, %v", n, err)
	}
	cur := []ArtifactDraft{n, d}
	// Written again by the same agent, and by the user: the time it was first put stays.
	t1 := t0.Add(time.Hour)
	again, err := write(cur, "report", user, copies, t1)
	if err != nil || again.ProposedBy != user || !again.CreatedAt.Equal(t0) || !again.UpdatedAt.Equal(t1) {
		t.Fatalf("written again: %+v, %v", again, err)
	}
	// The user's: an agent neither replaces nor withdraws it; the user does.
	cur = []ArtifactDraft{n, again}
	if _, err := write(cur, "report", agent, copies, t1); !errors.Is(err, ErrArtifactDraftByUser) {
		t.Errorf("an agent over the user's: %v", err)
	}
	if err := WithdrawArtifactDraft(cur, "report", agent); !errors.Is(err, ErrArtifactDraftByUser) {
		t.Errorf("an agent withdrawing the user's: %v", err)
	}
	if err := WithdrawArtifactDraft(cur, "report", user); err != nil {
		t.Errorf("the user withdrawing: %v", err)
	}
	if err := WithdrawArtifactDraft(cur, "notes", user); err != nil {
		t.Errorf("the user withdrawing an agent's: %v", err)
	}
	if err := WithdrawArtifactDraft(cur, "Report", user); !errors.Is(err, ErrNoArtifactDraft) {
		t.Errorf("withdrawing what is not there: %v", err)
	}
	// A name that folds to another proposal's is refused; the very name replaces.
	for _, name := range []string{"Report", "REPORT", "NOTES"} {
		if _, err := write(cur, name, user, copies, t1); !errors.Is(err, ErrArtifactDraftClash) {
			t.Errorf("%q beside report and notes: %v", name, err)
		}
	}
	// Ten at most; the eleventh is refused, an eleventh writing of one there is not.
	var ten []ArtifactDraft
	for i := range MaxArtifactDrafts {
		d, err := write(ten, "n"+string(rune('a'+i)), agent, nil, t0)
		if err != nil {
			t.Fatal(err)
		}
		ten = append(ten, d)
	}
	if _, err := write(ten, "one-more", agent, nil, t0); !errors.Is(err, ErrArtifactDraftMany) {
		t.Errorf("the eleventh: %v", err)
	}
	if _, err := write(ten, "na", agent, nil, t0); err != nil {
		t.Errorf("one of the ten written again: %v", err)
	}
	// A viewer not known (never read) replaces nothing.
	if d, err := WriteArtifactDraft(nil, "c1", "notes", "b", agent, copies, 0, t0, noEscape, lowerFold); err != nil || d.SeenNumber != 0 {
		t.Errorf("with no viewer: %+v, %v", d, err)
	}
}

// Any other version of a proposal has another mark, whatever of it changed.
func TestArtifactDraftMark(t *testing.T) {
	t.Parallel()
	d := ArtifactDraft{Name: "n", Body: "b", ProposedBy: actor.UserTUI, UpdatedAt: time.Unix(5, 6)}
	if again := d; again.Mark() != d.Mark() {
		t.Error("the same version has two marks")
	}
	seen := map[string]string{d.Mark(): "itself"}
	for what, edit := range map[string]func(d *ArtifactDraft){
		"the name":  func(d *ArtifactDraft) { d.Name = "m" },
		"the body":  func(d *ArtifactDraft) { d.Body = "c" },
		"its agent": func(d *ArtifactDraft) { d.ProposedBy = actor.AgentCLI },
		"the time":  func(d *ArtifactDraft) { d.UpdatedAt = time.Unix(5, 7) },
	} {
		e := d
		edit(&e)
		if other, ok := seen[e.Mark()]; ok {
			t.Errorf("%s changed: the mark is that of %s", what, other)
		}
		seen[e.Mark()] = what
	}
}

// A proposal starts only from the viewer's own Markdown whose copy is the whole of it.
func TestArtifactRedraftFrom(t *testing.T) {
	t.Parallel()
	own := Artifact{Number: 2, Name: "notes", Type: ArtifactMarkdown, CreatorID: 1001, UpdaterID: 1001, Body: "b", BodyBytes: 1, BodyExact: true}
	if err := own.RedraftFrom(1001); err != nil {
		t.Fatalf("one's own: %v", err)
	}
	for name, tc := range map[string]struct {
		fn   func(a *Artifact)
		want error
	}{
		"cut copy":            {func(a *Artifact) { a.BodyBytes = 70000 }, ErrArtifactRedraftInexact},
		"copy that lost some": {func(a *Artifact) { a.BodyExact = false }, ErrArtifactRedraftInexact},
		"another changed it":  {func(a *Artifact) { a.UpdaterID = 7 }, ErrArtifactRedraftOthers},
		"another's":           {func(a *Artifact) { a.CreatorID, a.UpdaterID = 7, 7 }, ErrArtifactRedraftOthers},
		"HTML":                {func(a *Artifact) { a.Type = ArtifactHTML }, ErrArtifactRedraftOthers},
	} {
		a := own
		tc.fn(&a)
		if err := a.RedraftFrom(1001); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	if err := own.RedraftFrom(0); !errors.Is(err, ErrArtifactRedraftOthers) {
		t.Errorf("with no viewer: %v", err)
	}
}

// Where a proposal may be put: one's own change whose pull request is open.
func TestCheckArtifactTarget(t *testing.T) {
	t.Parallel()
	open := PRSnapshot{Number: 1, State: PROpen}
	mine := Change{ID: "c1", State: StatePublished, PRNumber: 1}
	if err := CheckArtifactTarget(&mine, open, true); err != nil {
		t.Fatalf("one's own open pull request: %v", err)
	}
	if err := CheckArtifactTarget(&mine, open, false); !errors.Is(err, ErrEditNotRead) {
		t.Errorf("never read: %v", err)
	}
	for _, st := range []string{PRClosed, PRMerged} {
		s := open
		s.State = st
		if err := CheckArtifactTarget(&mine, s, true); !errors.Is(err, ErrArtifactPRNotOpen) {
			t.Errorf("%s: %v", st, err)
		}
	}
	theirs := open
	theirs.Author = &PRAuthor{Login: "hanako"}
	if err := CheckArtifactTarget(&mine, theirs, true); !errors.Is(err, ErrTheirs) {
		t.Errorf("another's pull request: %v", err)
	}
	fork := mine
	fork.HeadRepo = "hanako/api"
	if err := CheckArtifactTarget(&fork, open, true); !errors.Is(err, ErrTheirs) {
		t.Errorf("a fork's: %v", err)
	}
	noPR := Change{ID: "c1", State: StateOpen}
	if err := CheckArtifactTarget(&noPR, PRSnapshot{}, false); !errors.Is(err, ErrNotPublished) {
		t.Errorf("a change with no pull request: %v", err)
	}
}

package review

import (
	"strings"
	"testing"
	"time"
)

// An artifact's name is GitHub's form: letters, digits, marks, spaces, '.', '-', '_', the
// first a letter or a digit, up to 231 characters; case is kept apart.
func TestValidArtifactName(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"a", "test-report", "Test Report", "報告", "1", "2026.12_v1", "e\u0301tude", "a b", strings.Repeat("あ", 231)} {
		if !ValidArtifactName(ok) {
			t.Errorf("%q: not a name", ok)
		}
	}
	for _, bad := range []string{"", " a", "-a", ".a", "_a", "a\nb", "a\tb", "a\x1b[31m", "a/b", "a\\b", "a\x00", "a\u202eb", "a\u200bb",
		"a\u00a0b", "\u0301a", "a:b", "<a>", "a\xff", strings.Repeat("a", 232)} {
		if ValidArtifactName(bad) {
			t.Errorf("%q: a name", bad)
		}
	}
}

// Whose an artifact is: the viewer made it and changed it last, or nobody changed it.
func TestArtifactMine(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		a      Artifact
		viewer int64
		want   bool
	}{
		"made and never changed":           {Artifact{CreatorID: 5, CreatedAt: at, UpdatedAt: at}, 5, true},
		"made and changed by the viewer":   {Artifact{CreatorID: 5, Updater: "me", UpdaterID: 5, CreatedAt: at, UpdatedAt: at.Add(time.Hour)}, 5, true},
		"made, changed by someone else":    {Artifact{CreatorID: 5, Updater: "x", UpdaterID: 6, CreatedAt: at, UpdatedAt: at.Add(time.Hour)}, 5, false},
		"made, changed by nobody known":    {Artifact{CreatorID: 5, CreatedAt: at, UpdatedAt: at.Add(time.Second)}, 5, false},
		"made, an updater without an id":   {Artifact{CreatorID: 5, Updater: "ghost", CreatedAt: at, UpdatedAt: at}, 5, false},
		"another's, changed by the viewer": {Artifact{CreatorID: 6, Updater: "me", UpdaterID: 5, CreatedAt: at, UpdatedAt: at}, 5, false},
		"another's":                        {Artifact{CreatorID: 6, CreatedAt: at, UpdatedAt: at}, 5, false},
		"the viewer is not known":          {Artifact{CreatorID: 5, CreatedAt: at, UpdatedAt: at}, 0, false},
		"ids of zero are nobody's":         {Artifact{CreatedAt: at, UpdatedAt: at}, 0, false},
		"a negative viewer":                {Artifact{CreatorID: -1, CreatedAt: at, UpdatedAt: at}, -1, false},
		"no times":                         {Artifact{CreatorID: 5}, 5, false},
	} {
		if got := c.a.Mine(c.viewer); got != c.want {
			t.Errorf("%s: Mine = %v", name, got)
		}
	}
}

// Handing is of the name, type and body as they are: a change in any of them makes the
// handing stale, and the agent sees neither.
func TestArtifactHanded(t *testing.T) {
	t.Parallel()
	a := Artifact{Name: "report", Type: ArtifactMarkdown, BodySHA: ArtifactBodySHA("one"), CreatorID: 6}
	if a.Handed() || a.HandedStale() || a.AgentSees(5) {
		t.Fatalf("not handed: %v %v", a.Handed(), a.HandedStale())
	}
	a.HandedMark = a.HandMark()
	if len(a.HandedMark) != 64 || !a.Handed() || a.HandedStale() || !a.AgentSees(5) {
		t.Fatalf("handed: %q %v %v", a.HandedMark, a.Handed(), a.HandedStale())
	}
	for name, change := range map[string]func(*Artifact){
		"the name": func(a *Artifact) { a.Name = "Report" },
		"the type": func(a *Artifact) { a.Type = ArtifactHTML },
		"the body": func(a *Artifact) { a.BodySHA = ArtifactBodySHA("two") },
	} {
		b := a
		change(&b)
		if b.Handed() || !b.HandedStale() || b.AgentSees(5) {
			t.Errorf("%s changed: handed %v, stale %v", name, b.Handed(), b.HandedStale())
		}
	}
	// What is not of the three leaves the handing: the commit, the times, who changed it.
	b := a
	b.CommitOID, b.Updater, b.UpdaterID = strings.Repeat("a", 40), "x", 9
	if !b.Handed() {
		t.Error("the commit changed the handing")
	}
	// The parts are told apart: a name's end is not the type's start.
	x := Artifact{Name: "a", Type: "bc", BodySHA: "d"}
	y := Artifact{Name: "ab", Type: "c", BodySHA: "d"}
	if x.HandMark() == y.HandMark() {
		t.Error("the mark runs the parts together")
	}
}

func TestArtifactBodyAndCommit(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("あ", MaxArtifactBody/3+10) // 3 bytes each: the cut falls inside one
	got, cut := CutArtifactBody(long)
	if !cut || len(got) > MaxArtifactBody || len(got) < MaxArtifactBody-3 || strings.ContainsRune(got, '\uFFFD') || !strings.HasPrefix(long, got) {
		t.Errorf("cut = %v, %d bytes", cut, len(got))
	}
	if got, cut := CutArtifactBody(strings.Repeat("a", MaxArtifactBody)); cut || len(got) != MaxArtifactBody {
		t.Errorf("a body of the bound is cut")
	}
	if !(Artifact{BodyBytes: MaxArtifactBody + 1}).BodyTruncated() || (Artifact{BodyBytes: MaxArtifactBody}).BodyTruncated() {
		t.Error("BodyTruncated")
	}
	oid := strings.Repeat("a", 40)
	if !(Artifact{CommitOID: oid}).OnHead(oid) || (Artifact{}).OnHead("") || (Artifact{CommitOID: oid}).OnHead(strings.Repeat("b", 40)) {
		t.Error("OnHead")
	}
	for s, want := range map[string]bool{oid: true, strings.Repeat("a", 64): true, "": false, "abc": false, strings.Repeat("A", 40): false, strings.Repeat("g", 40): false} {
		if ValidArtifactCommit(s) != want {
			t.Errorf("ValidArtifactCommit(%q) = %v", s, !want)
		}
	}
	for typ, want := range map[string]string{"generic": "generic", "embedded_html": "embedded_html", "video": "other", "": "other", "other": "other"} {
		if got := ArtifactTypeOf(typ); got != want {
			t.Errorf("ArtifactTypeOf(%q) = %q", typ, got)
		}
	}
	if !(ArtifactsRead{Outcome: ArtifactsOK}).Complete() || (ArtifactsRead{Outcome: ArtifactsOK, More: true}).Complete() ||
		(ArtifactsRead{Outcome: ArtifactsFailed}).Complete() || (ArtifactsRead{}).Complete() {
		t.Error("Complete")
	}
}

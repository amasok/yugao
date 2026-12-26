package wire

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/readmodel"
)

// The files marked seen (openspec/changes/archive/2026-12-26-diff-reading design-seen.md 2・3 章) through the
// real git and store.

// wholeDiff is the diff of the whole change c after its head is read again.
func wholeDiff(t *testing.T, s *Services, c review.ChangeID) readmodel.Diff {
	t.Helper()
	if _, err := s.Review.Refresh(ctx, agent, string(c)); err != nil {
		t.Fatal(err)
	}
	d, err := s.Query.Diff(ctx, string(c), "")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// markFiles marks the files of d at paths seen, as the TUI does.
func markFiles(t *testing.T, s *Services, c review.ChangeID, d readmodel.Diff, paths ...string) {
	t.Helper()
	for _, p := range paths {
		found := false
		for _, f := range d.Files {
			if string(f.Path) != p {
				continue
			}
			found = true
			if err := s.Review.MarkFileSeen(ctx, user, app.FileSeenInput{Change: string(c), Base: d.BaseOID, Head: d.HeadOID,
				PathKey: f.PathKey, Digest: f.Digest, Seen: true}); err != nil {
				t.Fatal(err)
			}
		}
		if !found {
			t.Fatalf("no %s in the diff", p)
		}
	}
}

// seenOf is Seen of each file of d by its path.
func seenOf(d readmodel.Diff) map[string]string {
	out := map[string]string{}
	for _, f := range d.Files {
		out[string(f.Path)] = f.Seen
	}
	return out
}

func wantSeen(t *testing.T, what string, d readmodel.Diff, want map[string]string) {
	t.Helper()
	if got := seenOf(d); !maps.Equal(got, want) {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

// A mark stays over a rebase that leaves the file's diff, is "changed" once a commit changes
// it, and is seen again when that is taken back; a renamed file has none.
func TestFileSeenOverCommits(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	r.Write("b.go", "b\n")
	r.Write("c.go", "c\n")
	r.Commit("more")
	c := start(t, s)
	d := wholeDiff(t, s, c.ID)
	wantSeen(t, "none marked", d, map[string]string{"a.go": "", "b.go": "", "c.go": ""})
	markFiles(t, s, c.ID, d, "a.go", "b.go", "c.go")
	all := map[string]string{"a.go": "seen", "b.go": "seen", "c.go": "seen"}
	wantSeen(t, "marked", wholeDiff(t, s, c.ID), all)

	r.Write("b.go", "b\nfixed\n")
	r.Commit("fix")
	wantSeen(t, "b.go fixed", wholeDiff(t, s, c.ID), map[string]string{"a.go": "seen", "b.go": "changed", "c.go": "seen"})
	r.Write("b.go", "b\n")
	r.Commit("take the fix back")
	wantSeen(t, "taken back", wholeDiff(t, s, c.ID), all)

	// main puts lines above a.go's hunk: only its line numbers move.
	r.Switch("main")
	r.Write("a.go", "top 1\ntop 2\n"+lines(30, nil))
	r.Commit("on main")
	r.Switch("feat/x")
	r.Git("rebase", "main")
	after := wholeDiff(t, s, c.ID)
	if after.BaseOID == d.BaseOID || after.Files[0].Hunks[0].OldStart == d.Files[0].Hunks[0].OldStart {
		t.Fatalf("the rebase moved nothing: %+v", after.Files[0].Hunks[0])
	}
	wantSeen(t, "rebased", after, all)

	r.Git("mv", "c.go", "renamed.go")
	r.Commit("rename")
	wantSeen(t, "renamed", wholeDiff(t, s, c.ID), map[string]string{"a.go": "seen", "b.go": "seen", "renamed.go": ""})
}

// The two files git gives of a path whose type changed are marked as one, and a binary file
// is told by what it holds.
func TestFileSeenTypeAndBinary(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	r.Write("bin", "a\x00b")
	if err := os.Remove(filepath.Join(r.Dir, "a.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("bin", filepath.Join(r.Dir, "a.go")); err != nil {
		t.Fatal(err)
	}
	r.Commit("a link")
	c := start(t, s)
	d := wholeDiff(t, s, c.ID)
	if len(d.Files) != 3 || d.Files[0].PathKey != d.Files[1].PathKey || d.Files[0].Digest != d.Files[1].Digest {
		t.Fatalf("files = %+v", d.Files)
	}
	markFiles(t, s, c.ID, d, "a.go", "bin")
	for _, f := range wholeDiff(t, s, c.ID).Files {
		if f.Seen != readmodel.FileSeen {
			t.Errorf("%s %s: %q", f.Path, f.Status, f.Seen)
		}
	}
	r.Write("bin", "a\x00c")
	r.Commit("another binary")
	wantSeen(t, "binary changed", wholeDiff(t, s, c.ID), map[string]string{"a.go": "seen", "bin": "changed"})
}

// The layers of a stack have marks of their own.
func TestFileSeenPerLayer(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	low := start(t, s)
	r.Branch("feat/y")
	r.Write("a.go", lines(30, map[int]string{10: "changed 10", 20: "changed 20"}))
	r.Commit("upper")
	high, err := s.Review.StartReview(ctx, agent, app.StartInput{Title: "上", Base: "feat/x"})
	if err != nil {
		t.Fatal(err)
	}
	markFiles(t, s, low.ID, wholeDiff(t, s, low.ID), "a.go")
	wantSeen(t, "the lower layer", wholeDiff(t, s, low.ID), map[string]string{"a.go": "seen"})
	wantSeen(t, "the upper layer", wholeDiff(t, s, high.ID), map[string]string{"a.go": ""})
}

// An agent reads seen with get_diff of the whole change, a part of the files too, and of no
// other range; the keys and the digests are not given.
func TestGetDiffSeen(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	r.Write("b.go", "b\n")
	r.Commit("more")
	c := start(t, s)
	markFiles(t, s, c.ID, wholeDiff(t, s, c.ID), "a.go", "b.go")
	r.Write("b.go", "b\nfixed\n")
	r.Commit("fix")
	wholeDiff(t, s, c.ID)
	cs := connectMCP(t, &mcpserver.Server{Agent: s.Agent(), Version: "test"})
	for _, tc := range []struct {
		name string
		args map[string]any
		want map[string]string
	}{
		{"all", map[string]any{"change": c.ID}, map[string]string{"a.go": "seen", "b.go": "changed"}},
		{"a path", map[string]any{"change": c.ID, "path": "b.go"}, map[string]string{"b.go": "changed"}},
		{"since_review", map[string]any{"change": c.ID, "range": "since_review"}, map[string]string{"a.go": "", "b.go": ""}},
	} {
		d, msg := getDiffPage(t, cs, tc.args)
		if msg != "" {
			t.Fatalf("%s: %s", tc.name, msg)
		}
		wantSeen(t, tc.name, d, tc.want)
		if d.Files[0].PathKey != ([32]byte{}) || d.Files[0].Digest != ([32]byte{}) {
			t.Errorf("%s: the key or the digest is given", tc.name)
		}
	}
}

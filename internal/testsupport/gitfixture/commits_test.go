package gitfixture_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// commitsCases are commits Commits makes, and the same made with Write and Commit: a file
// added and changed, an executable one, one removed, an empty commit, trailers.
var commitsCases = []gitfixture.Change{
	{Msg: "first", Files: []gitfixture.File{{Path: "a.txt", Content: "a\n"}, {Path: "d/b c.txt", Content: "b"}}},
	{Msg: "second\n\nbody line\n\nYugao-Thread: th_1\nCo: x", Files: []gitfixture.File{{Path: "a.txt", Content: "aa\n"}, {Path: "run.sh", Content: "echo\n", Exec: true}}},
	{Msg: "third", Files: []gitfixture.File{{Path: "d/b c.txt", Delete: true}, {Path: "q\"uo te", Content: ""}}},
	{Msg: "empty\n"},
}

func commitByHand(t *testing.T, r *gitfixture.Repo, c gitfixture.Change) string {
	t.Helper()
	for _, f := range c.Files {
		p := filepath.Join(r.Dir, filepath.FromSlash(f.Path))
		switch {
		case f.Delete:
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
		default:
			r.Write(f.Path, f.Content)
			if f.Exec {
				if err := os.Chmod(p, 0o755); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	return r.Commit(c.Msg)
}

// Commits makes the commits Write and Commit make, to the oid (with the environment's date
// and with the repository's own), and leaves the index and working tree at the last one.
func TestCommitsAreCommits(t *testing.T) {
	t.Parallel()
	for _, date := range []string{"", "2027-03-04T05:06:07+09:00"} {
		t.Run("date="+date, func(t *testing.T) {
			t.Parallel()
			want, got := gitfixture.New(t), gitfixture.New(t)
			want.Date, got.Date = date, date
			want.Branch("feat/x")
			got.Branch("feat/x")
			var wantOIDs []string
			for _, c := range commitsCases {
				wantOIDs = append(wantOIDs, commitByHand(t, want, c))
			}
			oids := got.Commits(commitsCases...)
			if !slices.Equal(oids, wantOIDs) {
				t.Fatalf("oids = %q, want %q", oids, wantOIDs)
			}
			if got.Head() != want.Head() || got.OID("main") != want.OID("main") {
				t.Error("other heads")
			}
			if out, err := got.TryGit("diff-files", "--quiet"); err != nil {
				t.Errorf("working tree not clean to plumbing: %v %s", err, out)
			}
			if s := strings.TrimSpace(got.Git("status", "--porcelain")); s != "" {
				t.Errorf("status = %q", s)
			}
			fi, err := os.Stat(filepath.Join(got.Dir, "run.sh"))
			if err != nil || fi.Mode().Perm()&0o100 == 0 {
				t.Errorf("run.sh = %v, %v", fi, err)
			}
			if _, err := os.Lstat(filepath.Join(got.Dir, "d", "b c.txt")); !os.IsNotExist(err) {
				t.Errorf("removed file still there: %v", err)
			}
			// More commits on top, as a test goes on with Commit.
			got.Write("a.txt", "next\n")
			want.Write("a.txt", "next\n")
			if got.Commit("next") != want.Commit("next") {
				t.Error("a commit after Commits differs")
			}
		})
	}
}

// A message that Commit would change is refused, not made into another commit.
func TestCommitsRefusesUncleanMessages(t *testing.T) {
	t.Parallel()
	for _, msg := range []string{"", "\nlead", "trail\n\n", "a  \nb", "a\n\n\nb", "a\r\nb", "a\x00b"} {
		r := gitfixture.New(t)
		ft := &fatalRec{TB: t}
		func() {
			defer func() { recover() }()
			gitfixture.At(ft, r.Dir).Commits(gitfixture.Change{Msg: msg})
		}()
		if !ft.failed {
			t.Errorf("message %q accepted", msg)
		}
	}
}

// fatalRec records a Fatalf about the message (another failure is the test's) and stops
// there.
type fatalRec struct {
	testing.TB
	failed bool
}

func (f *fatalRec) Helper() {}
func (f *fatalRec) Fatalf(format string, args ...any) {
	if !strings.Contains(format, "message") {
		f.TB.Errorf("another failure: "+format, args...)
	} else {
		f.failed = true
	}
	panic(f)
}

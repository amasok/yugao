package gitrepo

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// nameStatus is what git itself says changed (git diff --name-status -z -M), the oracle of
// the parser: "R:old>new", "A:path", "M:path", "D:path".
func nameStatus(t *testing.T, r *gitfixture.Repo, base, head string) []string {
	t.Helper()
	out := r.Git("-c", "core.quotepath=off", "diff", "--name-status", "-z", "-M", base, head, "--")
	parts := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	var got []string
	for i := 0; i < len(parts); {
		st := parts[i]
		switch st[0] {
		case 'R', 'C':
			got = append(got, string(st[0])+":"+parts[i+1]+">"+parts[i+2])
			i += 3
		default:
			got = append(got, string(st[0])+":"+parts[i+1])
			i += 2
		}
	}
	sort.Strings(got)
	return got
}

func parsedStatus(files []anchor.File) []string {
	var got []string
	for _, f := range files {
		switch f.Status {
		case anchor.Renamed:
			got = append(got, "R:"+f.OldPath+">"+f.Path)
		case anchor.Copied:
			got = append(got, "C:"+f.OldPath+">"+f.Path)
		case anchor.Added:
			got = append(got, "A:"+f.Path)
		case anchor.Deleted:
			got = append(got, "D:"+f.Path)
		default:
			got = append(got, "M:"+f.Path)
		}
	}
	sort.Strings(got)
	return got
}

func sameList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A rename whose old and new names differ in length (and so in parity) is still read.
func TestAttackRenameDifferentLengths(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ from, to string }{
		{"a.txt", "bb.txt"},
		{"a.txt", "bbb.txt"},
		{"dir/old.txt", "x.txt"},
		{"o ld.txt", "n.txt"},
		{"old.txt", "new name.txt"},
	} {
		t.Run(tc.from+">"+tc.to, func(t *testing.T) {
			r := gitfixture.New(t)
			r.Write(tc.from, "same\ncontent\nhere\nfor\nrename\nplease\n")
			base := r.Commit("base")
			r.Branch("feat/x")
			r.Git("mv", tc.from, tc.to)
			head := r.Commit("mv")
			repo, _ := Open(ctx, osEnv, r.Dir)
			files, err := repo.Diff(ctx, base, head)
			if err != nil {
				t.Fatalf("Diff: %v", err)
			}
			if want, got := nameStatus(t, r, base, head), parsedStatus(files); !sameList(want, got) {
				t.Errorf("git says %v, parsed %v", want, got)
			}
		})
	}
}

// Whatever the file names are, the parser agrees with git on what changed.
func TestAttackOddPathsMatchGit(t *testing.T) {
	t.Parallel()
	names := []string{
		"plain.txt",
		"sp ace.txt",
		"x b/y",
		" b/lead",
		"dir with b/ in it/f",
		"tab\there",
		"new\nline",
		`quo"te`,
		`back\slash`,
		"\"startquote",
		"日本語.txt",
		"rlo‮fdp.txt",
		"a b",
		"b/a",
		"ctl\x01x",
		"del\x7fx",
		"esc\x1b[2Jx",
		"-dash",
		"--git",
	}
	for _, n := range names {
		t.Run(strings.NewReplacer("\n", `\n`, "\t", `\t`, "\x1b", `\e`).Replace(n), func(t *testing.T) {
			r := gitfixture.New(t)
			r.Write("keep", "1\n2\n3\n")
			r.Write("m-"+n, "1\n2\n3\n4\n5\n")
			r.Write("d-"+n, "1\n2\n3\n4\n5\n")
			r.Write("r-"+n, "alpha\nbeta\ngamma\ndelta\nepsilon\nzeta\n")
			base := r.Commit("base")
			r.Branch("feat/x")
			r.Write("a-"+n, "added\n")
			r.Write("m-"+n, "1\n2\nthree\n4\n5\n")
			r.Git("rm", "-q", "--", "d-"+n)
			// git mv does not make the new name's directory: "R-x b/" is a new one on a
			// case-sensitive file system (Linux), the existing "r-x b/" on macOS.
			if err := os.MkdirAll(filepath.Join(r.Dir, filepath.Dir("R-"+n+"-new")), 0o755); err != nil {
				t.Fatal(err)
			}
			r.Git("mv", "--", "r-"+n, "R-"+n+"-new")
			head := r.Commit("change")
			repo, _ := Open(ctx, osEnv, r.Dir)
			files, err := repo.Diff(ctx, base, head)
			if err != nil {
				t.Fatalf("Diff: %v", err)
			}
			if want, got := nameStatus(t, r, base, head), parsedStatus(files); !sameList(want, got) {
				t.Errorf("git says %q, parsed %q", want, got)
			}
		})
	}
	// The paths of wire's TestAttackThreadsDiffSpecialPaths (#156 段 a), as they are (no
	// prefix: a leading dash, a magic ":", a glob), in its shape: a thread's file p made on
	// the first head, then a push adding c.go and changing p. What the diff since a thread
	// asks git (app's sinceThread): HasCommit(first), then Diff(first, head), whose p is p
	// to the byte. app compares it as a string (app's TestAttackThreadsDiffSpecialPaths);
	// wire keeps ":x.go" through all the layers.
	//
	// wire's case → here: path p; diff.BaseOID == first → HasCommit(first) and Diff from
	// first; len(diff.Files) == 1 && Files[0].Path == p → Diff has M:p (Path p, its added
	// line 3) and A:c.go only, as git's --name-status says.
	for i, p := range []string{"sp ace.go", "a*b.go", "-n.go", ":x.go", "日本語.go", "q\"uote.go", "dir/sub dir/x.go", "[a].go"} {
		t.Run(fmt.Sprintf("since/%d", i), func(t *testing.T) {
			r := gitfixture.New(t)
			r.Write("keep", "1\n")
			r.Commit("base")
			r.Branch("pr2")
			r.Write(p, "one\ntwo\n")
			first := r.Commit("Add p")
			r.Write("c.go", "other\n")
			r.Commit("Add c")
			r.Write(p, "one\ntwo\nthree\n")
			head := r.Commit("edit")
			repo, err := Open(ctx, osEnv, r.Dir)
			if err != nil {
				t.Fatal(err)
			}
			if ok, err := repo.HasCommit(ctx, first); !ok || err != nil {
				t.Fatalf("HasCommit(first) = %v, %v", ok, err)
			}
			files, err := repo.Diff(ctx, first, head)
			if err != nil {
				t.Fatalf("Diff: %v", err)
			}
			want := []string{"A:c.go", "M:" + p}
			sort.Strings(want)
			if git, got := nameStatus(t, r, first, head), parsedStatus(files); !sameList(git, got) || !sameList(want, got) {
				t.Fatalf("path %q: git says %q, parsed %q, want %q", p, git, got, want)
			}
			for _, f := range files {
				if f.Path != p {
					continue
				}
				if f.Status != anchor.Modified || f.OldPath != "" && f.OldPath != p || f.Additions != 1 || f.Deletions != 0 {
					t.Errorf("path %q: %+v", p, f)
				}
			}
		})
	}
}

// A rename between a name with a space and a name that git quotes (or the other way).
func TestAttackRenameMixedQuoting(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ from, to string }{
		{"o ld.txt", "n\tew.txt"},
		{"o\told.txt", "n ew.txt"},
		{"old.txt", "n\tew.txt"},
		{"o\told.txt", "new.txt"},
		{"o ld.txt", `n"ew.txt`},
		{`o"ld.txt`, "n ew.txt"},
	} {
		t.Run(tc.from+">"+tc.to, func(t *testing.T) {
			r := gitfixture.New(t)
			r.Write(tc.from, "same\ncontent\nhere\nfor\nrename\nplease\n")
			base := r.Commit("base")
			r.Branch("feat/x")
			r.Git("mv", "--", tc.from, tc.to)
			head := r.Commit("mv")
			repo, _ := Open(ctx, osEnv, r.Dir)
			files, err := repo.Diff(ctx, base, head)
			if err != nil {
				t.Fatalf("Diff: %v", err)
			}
			if want, got := nameStatus(t, r, base, head), parsedStatus(files); !sameList(want, got) {
				t.Errorf("git says %q, parsed %q", want, got)
			}
		})
	}
}

// Shapes of change that have no hunk, or a strange one.
func TestAttackSpecialChanges(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("mode.sh", "echo\n")
	r.Write("big.txt", "x\n")
	r.Write("bin.dat", "a\x00b\n")
	r.Write("attr.txt", "a\nb\n")
	r.Write(".gitattributes", "attr.txt -diff\n")
	base := r.Commit("base")
	r.Branch("feat/x")
	if err := os.Chmod(filepath.Join(r.Dir, "mode.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.Write("empty-new", "")
	r.Write("bin.dat", "a\x00c\n")
	r.Write("attr.txt", "a\nc\n")
	r.Write("nonl", "no newline")
	r.Write("big.txt", "x\ny\n")
	r.Write("lookalike", "+++ b/evil\n--- a/evil\n@@ -1 +1 @@\ndiff --git a/evil b/evil\n-gone\n")
	head := r.Commit("change")
	repo, _ := Open(ctx, osEnv, r.Dir)
	files, err := repo.Diff(ctx, base, head)
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	by := map[string]anchor.File{}
	for _, f := range files {
		by[f.Path] = f
	}
	if want, got := nameStatus(t, r, base, head), parsedStatus(files); !sameList(want, got) {
		t.Errorf("git says %q, parsed %q", want, got)
	}
	if f := by["mode.sh"]; len(f.Hunks) != 0 || f.Status != anchor.Modified {
		t.Errorf("mode only = %+v", f)
	}
	if f := by["empty-new"]; len(f.Hunks) != 0 || f.Status != anchor.Added {
		t.Errorf("empty new = %+v", f)
	}
	if f := by["bin.dat"]; !f.Binary || len(f.Hunks) != 0 {
		t.Errorf("binary = %+v", f)
	}
	if f := by["lookalike"]; len(f.Hunks) != 1 || f.Additions != 5 || len(files) != 7 {
		t.Errorf("lookalike = %+v (files %d)", f, len(files))
	}
}

// The user's own settings (and the repository's) do not change what is parsed.
func TestAttackUserDiffSettings(t *testing.T) {
	t.Parallel()
	configs := [][]string{
		{"diff.noprefix=true"},
		{"diff.mnemonicPrefix=true"},
		{"diff.suppressBlankEmpty=true"},
		{"diff.submodule=log"},
		{"diff.submodule=diff"},
		{"diff.renames=false"},
		{"diff.renames=copies"},
		{"diff.context=0"},
		{"diff.relative=true"},
		{"diff.ignoreSubmodules=all"},
		{"diff.algorithm=patience"},
		{"diff.colorMoved=zebra", "color.ui=always", "color.diff=always"},
		{"diff.wsErrorHighlight=all", "color.ui=always"},
		{"core.quotepath=true"},
		{"diff.external=/nonexistent"},
		{"diff.noprefix=true", "diff.mnemonicPrefix=true", "diff.suppressBlankEmpty=true", "color.ui=always"},
		{"status.relativePaths=true", "diff.statGraphWidth=3"},
		{"diff.indentHeuristic=false"},
	}
	for _, cfg := range configs {
		t.Run(strings.Join(cfg, ","), func(t *testing.T) {
			r := gitfixture.New(t)
			r.Write("sub/x.txt", "1\n\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n")
			r.Write("日本/y z.txt", "1\n2\n3\n")
			base := r.Commit("base")
			r.Branch("feat/x")
			r.Write("sub/x.txt", "1\n\nthree\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n14\n")
			r.Git("mv", "日本/y z.txt", "日本/y_z.txt")
			r.Write("sub/new.txt", "n\n")
			head := r.Commit("change")
			for _, kv := range cfg {
				k, v, _ := strings.Cut(kv, "=")
				r.Git("config", k, v)
			}
			repo, err := Open(ctx, osEnv, r.Dir)
			if err != nil {
				t.Fatal(err)
			}
			files, err := repo.Diff(ctx, base, head)
			if err != nil {
				t.Fatalf("Diff: %v", err)
			}
			by := map[string]anchor.File{}
			for _, f := range files {
				by[f.Path] = f
			}
			x := by["sub/x.txt"]
			if len(files) != 3 || x.Additions != 2 || x.Deletions != 1 || len(x.Hunks) != 2 {
				t.Fatalf("files = %+v", files)
			}
			if h := x.Hunks[0]; h.Lines[1].Kind != anchor.Context || h.Lines[1].Text != "" || h.Lines[2].Kind != anchor.Del || h.Lines[2].Text != "3" || h.Lines[3].Text != "three" || h.Lines[3].New != 3 {
				t.Errorf("hunk = %+v", h)
			}
			if f := by["日本/y_z.txt"]; f.Status != anchor.Renamed || f.OldPath != "日本/y z.txt" {
				t.Errorf("rename = %+v", f)
			}
		})
	}
}

// A submodule that changed is a diff of one line ("Subproject commit"), not a log.
func TestAttackSubmoduleChange(t *testing.T) {
	t.Parallel()
	sub := gitfixture.New(t)
	sub.Write("s.txt", "1\n")
	sub.Commit("s1")
	parent := gitfixture.New(t)
	parent.Git("-c", "protocol.file.allow=always", "submodule", "add", "-q", sub.Dir, "mod")
	base := parent.Commit("add submodule")
	parent.Branch("feat/x")
	sub.Write("s.txt", "2\n")
	sub.Commit("s2")
	m := gitfixture.At(t, filepath.Join(parent.Dir, "mod"))
	m.Git("fetch", "-q")
	m.Git("checkout", "-q", "origin/main")
	parent.Git("config", "diff.submodule", "log")
	head := parent.Commit("bump")
	repo, err := Open(ctx, osEnv, parent.Dir)
	if err != nil {
		t.Fatal(err)
	}
	files, err := repo.Diff(ctx, base, head)
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	if len(files) != 1 || files[0].Path != "mod" || files[0].Additions != 1 || files[0].Deletions != 1 {
		t.Errorf("files = %+v", files)
	}
}

// Names git itself accepts but yugao must not take.
func TestAttackCheckBranchNames(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Branch("other")
	r.Switch("main")
	r.Switch("other")
	repo, _ := Open(ctx, osEnv, r.Dir)
	for _, n := range []string{
		"", "-", "-x", "--help", "--upload-pack=x", "@{-1}", "@{-2}", "HEAD", "a..b", "a b", "a\tb", "a\nb", "a\rb",
		"feat/‮x", "feat/⁦x", "feat/\u0085x", "a\x01b", "a\x7fb", "a\x1b[2Jb", "a~1", "a^", "a:b",
		"a?b", "a*b", "a[b", `a\b`, "a//b", "/a", "a/", "a.lock", "a/.b", "feat/\U000E0041x",
		"main@{upstream}", "main\x00", "@{u}", "a@{0}",
	} {
		if err := repo.CheckBranch(ctx, n); err == nil {
			t.Errorf("CheckBranch(%q) = nil", n)
		}
	}
	for _, n := range []string{"main", "feat/x", "fix-12", "release/1.0", "日本語"} {
		if err := repo.CheckBranch(ctx, n); err != nil {
			t.Errorf("CheckBranch(%q) = %v", n, err)
		}
	}
}

// diff.interHunkContext of the user's changes where the hunks join, so yugao would take a
// line as inside the diff that GitHub (default settings) does not have in any hunk.
func TestAttackInterHunkContextSetting(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("x.txt", lines(40))
	base := r.Commit("base")
	r.Branch("feat/x")
	r.Write("x.txt", strings.Replace(strings.Replace(lines(40), "line 5\n", "five\n", 1), "line 30\n", "thirty\n", 1))
	head := r.Commit("change")
	r.Git("config", "diff.interHunkContext", "40")
	repo, _ := Open(ctx, osEnv, r.Dir)
	files, err := repo.Diff(ctx, base, head)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || len(files[0].Hunks) != 2 {
		t.Errorf("hunks = %d, want the 2 that git makes by default", len(files[0].Hunks))
	}
}

func lines(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		b.WriteString("line " + strconv.Itoa(i) + "\n")
	}
	return b.String()
}

// Every pair of odd names, as a pure rename (no ---/+++ lines), a rename with an edit, and
// beside them a mode-only change, an empty file added and one deleted, agree with git.
func TestAttackOddNamePairs(t *testing.T) {
	t.Parallel()
	names := []string{"p.txt", "sp ace.txt", "x b/y", " lead", "trail ", "tab\there", `quo"te`, "日本 語", "a b/c d", "rlo‮x", "b/a a/b", "q\"uo te"}
	for i, from := range names {
		for j, to := range names {
			if i == j {
				continue
			}
			from, to := from, to
			t.Run(fmt.Sprintf("%d>%d", i, j), func(t *testing.T) {
				body := "alpha\nbeta\ngamma\ndelta\nepsilon\nzeta\neta\ntheta\n"
				// The base of every pair from the same name is the same: built once and
				// copied (Issue #149).
				r := gitfixture.Prepared(t, fmt.Sprintf("odd-name-base-%d", i), func(r *gitfixture.Repo) {
					r.Write("pure/"+from, body)
					r.Write("edit/"+from, body)
					r.Write("mode/"+from, "echo\n")
					r.Write("del/"+from, "x\n")
					r.Commit("base")
					r.Branch("feat/x")
				})
				base := r.OID("main")
				for _, d := range []string{"pure2", "edit2"} {
					if err := os.MkdirAll(filepath.Join(r.Dir, d, filepath.Dir(to)), 0o755); err != nil {
						t.Fatal(err)
					}
				}
				// The moves and the removal git mv and git rm make, in the working tree:
				// the commit of everything (git add -A) is the same.
				for _, mv := range [][2]string{{"pure/" + from, "pure2/" + to}, {"edit/" + from, "edit2/" + to}} {
					if err := os.Rename(filepath.Join(r.Dir, mv[0]), filepath.Join(r.Dir, mv[1])); err != nil {
						t.Fatal(err)
					}
				}
				r.Write("edit2/"+to, body+"more\n")
				if err := os.Chmod(filepath.Join(r.Dir, "mode", from), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(filepath.Join(r.Dir, "del", from)); err != nil {
					t.Fatal(err)
				}
				r.Write("new/"+to, "")
				head := r.Commit("c")
				repo, _ := Open(ctx, osEnv, r.Dir)
				files, err := repo.Diff(ctx, base, head)
				if err != nil {
					t.Fatalf("Diff: %v", err)
				}
				if want, got := nameStatus(t, r, base, head), parsedStatus(files); !sameList(want, got) {
					t.Errorf("git says %q, parsed %q", want, got)
				}
			})
		}
	}
}

// A user's diff.orderFile that is missing does not stop a review from showing its diff.
func TestAttackOrderFileSetting(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("a.txt", "a\n")
	base := r.Commit("base")
	r.Branch("feat/x")
	r.Write("a.txt", "b\n")
	head := r.Commit("head")
	r.Git("config", "diff.orderFile", "/nonexistent/order")
	repo, _ := Open(ctx, osEnv, r.Dir)
	if _, err := repo.Diff(ctx, base, head); err != nil {
		t.Fatalf("Diff: %v", err)
	}
}

// A deleted empty file and an added empty file are a rename for git; they are read.
func TestAttackEmptyFilesPairedAsRename(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("gone-empty", "")
	base := r.Commit("base")
	r.Branch("feat/x")
	r.Git("rm", "-q", "gone-empty")
	r.Write("empty-new", "")
	head := r.Commit("change")
	repo, _ := Open(ctx, osEnv, r.Dir)
	files, err := repo.Diff(ctx, base, head)
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	if want, got := nameStatus(t, r, base, head), parsedStatus(files); !sameList(want, got) {
		t.Errorf("git says %q, parsed %q", want, got)
	}
}

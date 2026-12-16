package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// specRepo is a repository with openspec changes on main, a branch feature that changes
// one of them, and main moved on after the review started.
type specRepo struct {
	r      *gitfixture.Repo
	st     *store.Store
	rev    *Review
	q      *Query
	change review.Change
	mainV2 string // main after the review started
}

func newSpecRepo(t *testing.T, base string, body string) *specRepo {
	t.Helper()
	ctx := context.Background()
	r := gitfixture.New(t)
	x := "openspec/changes/add-x/"
	r.Write("README.md", "readme\n")
	r.Write(x+"proposal.md", "# proposal\n")
	r.Write(x+"design.md", "design v1\n")
	r.Write(x+"tasks.md", "# Tasks\n- [ ] 1.1 a\n- [ ] 1.2 b\n- [x] 1.3 c\n")
	r.Write(x+"old.md", "old\n")
	r.Write(x+"notes.txt", "not markdown\n")
	r.Write(x+"specs/auth/spec.md", "spec\n")
	r.Write(x+"big.md", strings.Repeat("a", MaxSpecFile+1))
	r.Write("openspec/changes/add-y/proposal.md", "y\n")
	r.Write("openspec/changes/add-h/proposal.md", "h\n")
	r.Write("openspec/changes/archive/2026-01-01-old/proposal.md", "archived\n")
	if err := os.Symlink("../../../README.md", filepath.Join(r.Dir, x+"link.md")); err != nil {
		t.Fatal(err)
	}
	first := r.Commit("base")
	if base != "main" {
		r.Git("branch", "-m", "main", base)
	}
	r.Git("switch", "-q", "-c", "feature")
	r.Write(x+"tasks.md", "# Tasks\n- [x] 1.1 a\n- [ ] 1.2 b\n- [x] 1.3 c\n")
	r.Git("rm", "-q", x+"old.md")
	r.Write(x+"new.md", "new\n")
	r.Commit("work")
	g, err := gitrepo.Open(ctx, testenv.New(t), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	st := openStore(t)
	rev, q := New(testStore{st}, g, newClock(time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)), fakeLinks{})
	c, err := rev.StartReview(ctx, actor.UserTUI, StartInput{Head: "feature", Base: base, Title: "t", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	r.Git("switch", "-q", base)
	r.Write(x+"design.md", "design v2\n")
	r.Commit("main moves on")
	// A submodule's commit, committed without the fixture's add -A (which would take the
	// entry away, as no folder is there).
	r.Git("update-index", "--add", "--cacheinfo", "160000,"+first+","+x+"sub.md")
	r.Git("commit", "-q", "-m", "submodule")
	v2 := r.Head()
	r.Git("switch", "-q", "feature")
	return &specRepo{r: r, st: st, rev: rev, q: q, change: c, mainV2: v2}
}

// comment adds a GitHub comment by login with body, handed to the agent or not.
func (s *specRepo) comment(t *testing.T, n int, login, body string, handed bool, at time.Time) {
	t.Helper()
	tid := review.ThreadID("th_" + strings.Repeat("0", 25) + string(rune('A'+n)))
	cid := review.CommentID("cm_" + strings.Repeat("0", 25) + string(rune('A'+n)))
	err := s.st.Update(context.Background(), func(tx *store.Tx) error {
		th := review.Thread{ID: tid, ChangeID: s.change.ID, State: review.ThreadOpen, CreatedBy: actor.Actor("github:" + login),
			CreatedAt: at, UpdatedAt: at, Origin: review.OriginGitHub, GH: review.GHThread{NodeID: "PRRT_" + string(rune('a'+n)), Subject: review.SubjectFile}}
		if err := tx.InsertGHThread(th); err != nil {
			return err
		}
		return tx.InsertGHComment(review.Comment{ID: cid, ThreadID: tid, Author: actor.Actor("github:" + login), Body: body,
			CreatedAt: at, UpdatedAt: at, Origin: review.OriginGitHub, AgentVisible: handed})
	})
	if err != nil {
		t.Fatal(err)
	}
}

func specEntry(t *testing.T, o readmodel.Openspec, name string) readmodel.OpenspecEntry {
	t.Helper()
	for _, e := range o.Changes {
		if e.Name == name {
			return e
		}
	}
	t.Fatalf("no change %s in %+v", name, o.Changes)
	return readmodel.OpenspecEntry{}
}

func specFile(t *testing.T, e readmodel.OpenspecEntry, path string) readmodel.OpenspecFile {
	t.Helper()
	for _, f := range e.Files {
		if f.Path == path {
			return f
		}
	}
	t.Fatalf("no file %s in %s: %+v", path, e.Name, e.Files)
	return readmodel.OpenspecFile{}
}

const specBody = "Implements openspec/changes/add-x/ (see `add-y`, `nothing-here`, `Add-Y`).\n" +
	"Not these: openspec/changes/../../etc/ openspec/changes/Bad/ openspec/changes/a..b/ openspec/changes/archive/\n" +
	"Done before: openspec/changes/archive/2026-01-01-old/\n"

// The changes are found by their paths and the words in backquotes a tree has, in that
// order; the files of the diff are read from the head (a deleted one from the merge-base),
// the others from the default branch as it is now; links and submodules are listed, not
// read.
func TestFindOpenspec(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newSpecRepo(t, "main", specBody)
	t0 := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	s.comment(t, 0, "bob", "old: openspec/changes/add-x/", true, t0)
	s.comment(t, 1, "eve", "hidden: see\nopenspec/changes/add-h/", false, t0.Add(time.Hour))

	o, err := s.q.FindOpenspec(ctx, actor.UserTUI, string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range o.Changes {
		names = append(names, e.Name)
	}
	if want := []string{"add-x", "2026-01-01-old", "add-h", "add-y"}; !slices.Equal(names, want) {
		t.Fatalf("changes = %v; want %v", names, want)
	}
	if o.DefaultBranch != "main" || o.DefaultOID != s.mainV2 || o.NoDefault {
		t.Errorf("default = %s %s %v; want main %s", o.DefaultBranch, o.DefaultOID, o.NoDefault, s.mainV2)
	}
	x := specEntry(t, o, "add-x")
	if !x.Found || x.Dir != "openspec/changes/add-x" || x.Archived {
		t.Errorf("add-x = %+v", x)
	}
	if !specEntry(t, o, "2026-01-01-old").Archived || specEntry(t, o, "2026-01-01-old").Dir != "openspec/changes/archive/2026-01-01-old" {
		t.Errorf("the archived change = %+v", specEntry(t, o, "2026-01-01-old"))
	}
	for _, c := range []struct{ path, from, oid, diff, kind string }{
		{"proposal.md", readmodel.SpecFromDefault, s.mainV2, "", readmodel.SpecFile},
		{"design.md", readmodel.SpecFromDefault, s.mainV2, "", readmodel.SpecFile},
		{"tasks.md", readmodel.SpecFromHead, s.change.HeadOID, "modified", readmodel.SpecFile},
		{"new.md", readmodel.SpecFromHead, s.change.HeadOID, "added", readmodel.SpecFile},
		{"old.md", readmodel.SpecFromBase, s.change.BaseOID, "deleted", readmodel.SpecFile},
		{"specs/auth/spec.md", readmodel.SpecFromDefault, s.mainV2, "", readmodel.SpecFile},
		{"link.md", readmodel.SpecFromDefault, s.mainV2, "", readmodel.SpecSymlink},
		{"sub.md", readmodel.SpecFromDefault, s.mainV2, "", readmodel.SpecSubmodule},
	} {
		f := specFile(t, x, c.path)
		if f.From != c.from || f.OID != c.oid || f.Diff != c.diff || f.Kind != c.kind {
			t.Errorf("%s = %+v; want %+v", c.path, f, c)
		}
	}
	for _, f := range x.Files {
		if f.Path == "notes.txt" {
			t.Error("a file that is not Markdown was listed")
		}
	}
	if f := specFile(t, x, "tasks.md"); f.Tasks == nil || f.Tasks.Done != 2 || f.Tasks.Total != 3 {
		t.Errorf("tasks.md's boxes = %+v", f.Tasks)
	}
	// Where: the description's line 1, and bob's comment; the user sees eve's too.
	if len(x.Places) != 2 || x.Places[0].Kind != readmodel.SpecPlaceDescription || x.Places[0].Line != 1 ||
		x.Places[1].Author.String() != "bob" {
		t.Errorf("add-x's places = %+v", x.Places)
	}
	if h := specEntry(t, o, "add-h"); len(h.Places) != 1 || h.Places[0].Line != 2 || h.Hidden != 0 {
		t.Errorf("add-h's places for the user = %+v, hidden %d", h.Places, h.Hidden)
	}

	// An agent is told the name of what a comment not handed to it names, not where.
	ao, err := s.q.FindOpenspec(ctx, actor.AgentCLI, string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	if h := specEntry(t, ao, "add-h"); len(h.Places) != 0 || h.Hidden != 1 {
		t.Errorf("add-h for an agent = places %+v, hidden %d", h.Places, h.Hidden)
	}

	// The files read.
	c, err := s.q.OpenspecFile(ctx, actor.UserTUI, string(s.change.ID), "add-x", "tasks.md")
	if err != nil || c.Tasks == nil || !slices.Equal(termsText(c.Tasks.Ticked), []string{"1.1 a"}) || c.From != readmodel.SpecFromHead {
		t.Errorf("tasks.md = %+v, %v", c, err)
	}
	if c, err := s.q.OpenspecFile(ctx, actor.UserTUI, string(s.change.ID), "add-x", "design.md"); err != nil || c.Text.String() != "design v2\n" {
		t.Errorf("design.md = %q, %v; want main's now", c.Text, err)
	}
	if c, err := s.q.OpenspecFile(ctx, actor.UserTUI, string(s.change.ID), "add-x", "old.md"); err != nil || c.Text.String() != "old\n" {
		t.Errorf("old.md = %q, %v; want the merge-base's", c.Text, err)
	}
	for _, f := range []string{"link.md", "sub.md"} {
		if _, err := s.q.OpenspecFile(ctx, actor.UserTUI, string(s.change.ID), "add-x", f); !errors.Is(err, errSpecKind) {
			t.Errorf("%s read: %v", f, err)
		}
	}
	if _, err := s.q.OpenspecFile(ctx, actor.UserTUI, string(s.change.ID), "add-x", "big.md"); !errors.Is(err, gitrepo.ErrFileTooLarge) {
		t.Errorf("a file over 256 KiB: %v", err)
	}
	for _, c := range []struct{ name, file string }{
		{"add-x", "../../../README.md"}, {"add-x", "notes.txt"}, {"add-x", "none.md"},
		{"nothing-here", "proposal.md"}, {"../x", "a.md"}, {"Add-Y", "proposal.md"}, {strings.Repeat("a", 101), "a.md"},
	} {
		if _, err := s.q.OpenspecFile(ctx, actor.UserTUI, string(s.change.ID), c.name, c.file); err == nil {
			t.Errorf("OpenspecFile(%q, %q) read", c.name, c.file)
		}
	}
}

func termsText[T interface{ String() string }](ts []T) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.String()
	}
	return out
}

// With no default branch here, only the diff's files are listed (read from the head, or
// the merge-base for a deleted one).
func TestFindOpenspecWithoutDefaultBranch(t *testing.T) {
	t.Parallel()
	s := newSpecRepo(t, "dev", "openspec/changes/add-x/")
	o, err := s.q.FindOpenspec(context.Background(), actor.UserTUI, string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !o.NoDefault || o.DefaultOID != "" {
		t.Errorf("default = %q, no default %v", o.DefaultOID, o.NoDefault)
	}
	x := specEntry(t, o, "add-x")
	var paths []string
	for _, f := range x.Files {
		paths = append(paths, f.Path)
	}
	if want := []string{"new.md", "old.md", "tasks.md"}; !slices.Equal(paths, want) {
		t.Errorf("files = %v; want %v", paths, want)
	}
}

// With the head's commit not here (the branch deleted and its objects pruned), the tab says
// so (HeadMissing) and every file is read from the default branch as it is now: no diff is
// read, so no file is from the head or the merge-base, and the head's own file is not listed.
func TestFindOpenspecHeadMissing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newSpecRepo(t, "main", "openspec/changes/add-x/\n")
	s.r.Git("switch", "-q", "main")
	s.r.Git("branch", "-q", "-D", "feature")
	s.r.Git("reflog", "expire", "--expire=now", "--all")
	s.r.Git("gc", "-q", "--prune=now")
	if out, err := s.r.TryGit("cat-file", "-e", s.change.HeadOID+"^{commit}"); err == nil {
		t.Fatalf("the head is still here: %s", out)
	}

	o, err := s.q.FindOpenspec(ctx, actor.UserTUI, string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !o.HeadMissing || o.NoDefault || o.DefaultOID != s.mainV2 {
		t.Fatalf("head missing %v, no default %v, default %s; want true, false, %s", o.HeadMissing, o.NoDefault, o.DefaultOID, s.mainV2)
	}
	x := specEntry(t, o, "add-x")
	if !x.Found {
		t.Errorf("add-x = %+v", x)
	}
	var paths []string
	for _, f := range x.Files {
		paths = append(paths, f.Path)
		if f.From != readmodel.SpecFromDefault || f.OID != s.mainV2 || f.Diff != "" {
			t.Errorf("%s = %+v; want main's now, not in a diff", f.Path, f)
		}
	}
	if slices.Contains(paths, "new.md") {
		t.Errorf("the head's own file was listed: %v", paths)
	}
	if !slices.Contains(paths, "old.md") || !slices.Contains(paths, "tasks.md") {
		t.Errorf("files = %v; want main's", paths)
	}
	c, err := s.q.OpenspecFile(ctx, actor.UserTUI, string(s.change.ID), "add-x", "tasks.md")
	if err != nil || c.From != readmodel.SpecFromDefault || c.Text.String() != "# Tasks\n- [ ] 1.1 a\n- [ ] 1.2 b\n- [x] 1.3 c\n" {
		t.Errorf("tasks.md = %+v, %v; want main's", c, err)
	}
}

// The default branch is read from its remote-tracking ref before the local branch: with
// origin/main and main on different commits, the files are origin/main's.
func TestFindOpenspecDefaultFromRemote(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := atkRepo(t, "openspec/changes/add-x/\n", func(r *gitfixture.Repo) {
		r.Git("remote", "add", "origin", "https://github.com/octo/web.git")
		r.Write("openspec/changes/add-x/design.md", "design v1\n")
	}, nil)
	var meta review.RepoMeta
	if err := s.st.View(ctx, func(tx *store.Tx) error {
		var err error
		meta, _, err = tx.RepoMeta()
		return err
	}); err != nil || meta.Remote != "origin" {
		t.Fatalf("the remote = %+v, %v", meta, err)
	}
	s.r.Git("switch", "-q", "main")
	s.r.Write("openspec/changes/add-x/design.md", "design origin\n")
	origin := s.r.Commit("origin's main")
	s.r.Git("update-ref", "refs/remotes/origin/main", origin)
	s.r.Git("reset", "-q", "--hard", "HEAD~1")
	s.r.Write("openspec/changes/add-x/design.md", "design local\n")
	local := s.r.Commit("local main")
	s.r.Git("switch", "-q", "feature")

	o, err := s.q.FindOpenspec(ctx, actor.UserTUI, string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	if o.DefaultBranch != "main" || o.DefaultOID != origin {
		t.Errorf("default = %s %s; want main %s (origin/main), not %s (main)", o.DefaultBranch, o.DefaultOID, origin, local)
	}
	c, err := s.q.OpenspecFile(ctx, actor.UserTUI, string(s.change.ID), "add-x", "design.md")
	if err != nil || c.Text.String() != "design origin\n" || c.OID != origin {
		t.Errorf("design.md = %q from %s, %v; want origin/main's", c.Text, c.OID, err)
	}
}

// A name not in any tree is named, not found; nothing else is looked for.
func TestFindOpenspecNameNotInTree(t *testing.T) {
	t.Parallel()
	s := newSpecRepo(t, "main", "see openspec/changes/add-gone/\n")
	o, err := s.q.FindOpenspec(context.Background(), actor.UserTUI, string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Changes) != 1 || o.Changes[0].Found || len(o.Changes[0].Files) != 0 {
		t.Errorf("changes = %+v", o.Changes)
	}
}

// At most 8 changes; the rest are counted.
func TestFindOpenspecLimit(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	for i := range 10 {
		b.WriteString("openspec/changes/c" + string(rune('0'+i)) + "/\n")
	}
	s := newSpecRepo(t, "main", b.String())
	o, err := s.q.FindOpenspec(context.Background(), actor.UserTUI, string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Changes) != 8 || o.More != 2 {
		t.Errorf("%d changes, more %d", len(o.Changes), o.More)
	}
}

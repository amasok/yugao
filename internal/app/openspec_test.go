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
	// Where: the description's line 1, bob's comment and the diff; the user sees eve's too.
	if len(x.Places) != 3 || x.Places[0].Kind != readmodel.SpecPlaceDescription || x.Places[0].Line != 1 ||
		x.Places[1].Author.String() != "bob" || x.Places[2] != (readmodel.OpenspecPlace{Kind: readmodel.SpecPlaceDiff}) {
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

// A name not in any tree is named, not found; besides it only the diff's change is there.
func TestFindOpenspecNameNotInTree(t *testing.T) {
	t.Parallel()
	s := newSpecRepo(t, "main", "see openspec/changes/add-gone/\n")
	o, err := s.q.FindOpenspec(context.Background(), actor.UserTUI, string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(specDirs(o), []string{"add-gone", "add-x"}) || o.Changes[0].Found || len(o.Changes[0].Files) != 0 {
		t.Errorf("changes = %+v", o.Changes)
	}
}

// At most 8 changes, the texts' before the diff's; the rest are counted.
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
	if len(o.Changes) != 8 || o.More != 3 || slices.Contains(specDirs(o), "add-x") {
		t.Errorf("%v, more %d", specDirs(o), o.More)
	}
}

// specDirs are the changes found, under openspec/changes/.
func specDirs(o readmodel.Openspec) []string {
	out := []string{}
	for _, e := range o.Changes {
		out = append(out, strings.TrimPrefix(e.Dir, "openspec/changes/"))
	}
	return out
}

// A path names its change with or without a / after it (#300).
func TestSpecPaths(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		line string
		want []string
	}{
		{"see openspec/changes/add-x", []string{"add-x"}},
		{"openspec/changes/add-x の実装", []string{"add-x"}},
		{"openspec/changes/add-x\u3000の実装", []string{"add-x"}},
		{"openspec/changes/add-x\r", []string{"add-x"}},
		{"`openspec/changes/add-x`", []string{"add-x"}},
		{"(openspec/changes/add-x) [openspec/changes/add-y](u)", []string{"add-x", "add-y"}},
		{"「openspec/changes/add-x」（openspec/changes/add-y）", []string{"add-x", "add-y"}},
		{"openspec/changes/add-x. openspec/changes/v1.2.", []string{"add-x", "v1.2"}},
		{"openspec/changes/add-x...", []string{"add-x"}},
		{"openspec/changes/a, openspec/changes/b: openspec/changes/c; openspec/changes/d!", []string{"a", "b", "c", "d"}},
		{"openspec/changes/a、openspec/changes/b。openspec/changes/c/", []string{"a", "b", "c"}},
		{"**openspec/changes/add-x** openspec/changes/add-y<br>", []string{"add-x", "add-y"}},
		{"openspec/changes/archive/2026-01-01-old.", []string{"archive/2026-01-01-old"}},
		// As before: with a /, whatever the name ends in.
		{"openspec/changes/a-/ openspec/changes/b./x openspec/changes/c.md/", []string{"a-", "b.", "c.md"}},
		// Not names.
		{"openspec/changes openspec/changes/ openspec/changes/<name> openspec/changes/...", nil},
		{"openspec/changes/archive openspec/changes/archive. openspec/changes/archive/ `openspec/changes/archive`", nil},
		{"openspec/changes/add-X openspec/changes/addあ openspec/changes/add\x1b[31m openspec/changes/add%2f openspec/changes/a\\b", nil},
		{"openspec/changes/add-* openspec/changes/add-{a,b} openspec/changes/notes.md", nil},
		{"openspec/changes/add* openspec/changes/a{b,c}", nil},
		{"openspec/changes/a..b openspec/changes/.. openspec/changes/../x openspec/changes/" + strings.Repeat("a", 101), nil},
	} {
		var got []string
		for _, k := range specPaths(c.line) {
			got = append(got, strings.TrimPrefix(k.dir(), "openspec/changes/"))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q: %q; want %q", c.line, got, c.want)
		}
	}
}

// The changes the diff has files of are found with nothing written (#300), after the
// texts' paths and before the words in backquotes; one named too is there once.
func TestFindOpenspecFromDiff(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	setup := func(r *gitfixture.Repo) {
		for _, n := range []string{"in-text", "in-tick", "both", "untouched"} {
			r.Write("openspec/changes/"+n+"/proposal.md", n+"\n")
		}
		r.Write("openspec/changes/archive/2026-01-01-old/tasks.md", "- [ ] a\n")
	}
	work := func(r *gitfixture.Repo) {
		r.Write("openspec/changes/new-one/design.md", "design\n")
		r.Write("openspec/changes/both/proposal.md", "both v2\n")
		r.Write("openspec/changes/archive/2026-01-01-old/tasks.md", "- [x] a\n")
		// Not changes: files of no change's folder, and names a change may not have.
		r.Write("openspec/changes/README.md", "x\n")
		r.Write("openspec/changes/archive/notes.md", "x\n")
		r.Write("openspec/changes/Bad/a.md", "x\n")
		r.Write("openspec/changes/a..b/a.md", "x\n")
		r.Write("openspec/changes/e\x1b[31m/a.md", "x\n")
		r.Write("docs/openspec/changes/nested/a.md", "x\n")
	}
	s := atkRepo(t, "", setup, work)
	o, err := s.q.FindOpenspec(ctx, actor.AgentCLI, string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"archive/2026-01-01-old", "both", "new-one"}; !slices.Equal(specDirs(o), want) {
		t.Fatalf("changes = %v; want %v", specDirs(o), want)
	}
	for _, e := range o.Changes {
		if !e.Found || len(e.Files) != 1 || !slices.Equal(e.Places, []readmodel.OpenspecPlace{{Kind: readmodel.SpecPlaceDiff}}) {
			t.Errorf("%s = %+v", e.Name, e)
		}
	}
	if c, err := s.q.OpenspecFile(ctx, actor.AgentCLI, string(s.change.ID), "new-one", "design.md"); err != nil || c.Text.String() != "design\n" {
		t.Errorf("design.md = %q, %v", c.Text, err)
	}

	s = atkRepo(t, "`in-tick` `both` then `openspec/changes/in-text`.\n", setup, work)
	s.comment(t, 0, "eve", "openspec/changes/new-one", false, time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	if o, err = s.q.FindOpenspec(ctx, actor.AgentCLI, string(s.change.ID)); err != nil {
		t.Fatal(err)
	}
	if want := []string{"in-text", "new-one", "both", "archive/2026-01-01-old", "in-tick"}; !slices.Equal(specDirs(o), want) {
		t.Fatalf("changes = %v; want %v", specDirs(o), want)
	}
	if e := specEntry(t, o, "both"); len(e.Places) != 2 || e.Places[0].Kind != readmodel.SpecPlaceDescription || e.Places[1].Kind != readmodel.SpecPlaceDiff {
		t.Errorf("both's places = %+v", e.Places)
	}
	// The comment not handed over is only counted, also for a change the diff has.
	if e := specEntry(t, o, "new-one"); e.Hidden != 1 || !slices.Equal(e.Places, []readmodel.OpenspecPlace{{Kind: readmodel.SpecPlaceDiff}}) {
		t.Errorf("new-one = %+v", e)
	}
}

// Changes deleted or moved by the diff: one all deleted is read from the merge-base, one
// with nothing to list is not there, and one moved to archive/ is only the archived one,
// also when a file of it was deleted on the way.
func TestFindOpenspecDiffDeletedAndMoved(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a line of the proposal\n", 20)
	s := atkRepo(t, "", func(r *gitfixture.Repo) {
		r.Write("openspec/changes/moved/proposal.md", long)
		r.Write("openspec/changes/moved/scratch.md", "scratch\n")
		r.Write("openspec/changes/same/proposal.md", "same "+long)
		r.Write("openspec/changes/same/scratch.md", "other scratch\n")
		r.Write("openspec/changes/gone/proposal.md", "gone\n")
		r.Write("openspec/changes/only-txt/notes.txt", "txt\n")
	}, func(r *gitfixture.Repo) {
		r.Git("rm", "-q", "-r", "openspec/changes/gone", "openspec/changes/only-txt",
			"openspec/changes/moved/scratch.md", "openspec/changes/same/scratch.md")
		r.Write("openspec/changes/archive/README.md", "x\n")
		r.Git("mv", "openspec/changes/moved", "openspec/changes/archive/2026-12-20-moved")
		r.Git("mv", "openspec/changes/same", "openspec/changes/archive/same")
	})
	o, err := s.q.FindOpenspec(context.Background(), actor.UserTUI, string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"archive/2026-12-20-moved", "archive/same", "gone"}
	if got := specDirs(o); !slices.Equal(slices.Sorted(slices.Values(got)), want) {
		t.Fatalf("changes = %v; want %v", got, want)
	}
	if f := specFile(t, specEntry(t, o, "gone"), "proposal.md"); f.From != readmodel.SpecFromBase || f.Diff != "deleted" {
		t.Errorf("gone's proposal.md = %+v", f)
	}
	for _, e := range o.Changes {
		if !e.Found || len(e.Files) == 0 {
			t.Errorf("%s = %+v", e.Name, e)
		}
	}
}

// The diff is told as a place besides the 3 of the texts.
func TestFindOpenspecDiffPlaceBesidesTexts(t *testing.T) {
	t.Parallel()
	s := atkRepo(t, strings.Repeat("openspec/changes/n/design.md\n", 4), nil, func(r *gitfixture.Repo) {
		r.Write("openspec/changes/n/design.md", "d\n")
	})
	o, err := s.q.FindOpenspec(context.Background(), actor.UserTUI, string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	if p := specEntry(t, o, "n").Places; len(p) != 4 || p[2].Line != 3 || p[3].Kind != readmodel.SpecPlaceDiff {
		t.Errorf("places = %+v", p)
	}
}

// A change all deleted is found also when the diff edits an old archived one of its name.
func TestFindOpenspecDeletedWithOldArchive(t *testing.T) {
	t.Parallel()
	s := atkRepo(t, "", func(r *gitfixture.Repo) {
		r.Write("openspec/changes/foo/proposal.md", "foo\n")
		r.Write("openspec/changes/archive/2025-01-01-foo/proposal.md", "old\n")
	}, func(r *gitfixture.Repo) {
		r.Git("rm", "-q", "-r", "openspec/changes/foo")
		r.Write("openspec/changes/archive/2025-01-01-foo/proposal.md", "old, a typo mended\n")
	})
	o, err := s.q.FindOpenspec(context.Background(), actor.UserTUI, string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"archive/2025-01-01-foo", "foo"}; !slices.Equal(specDirs(o), want) {
		t.Errorf("changes = %v; want %v", specDirs(o), want)
	}
}

// A diff that cannot be read (over 16 MiB) is said so, never taken for one without a change.
func TestFindOpenspecDiffUnread(t *testing.T) {
	t.Parallel()
	s := atkRepo(t, "", nil, func(r *gitfixture.Repo) {
		r.Write("openspec/changes/n/design.md", "d\n")
		r.Write("big.txt", strings.Repeat(strings.Repeat("x", 1023)+"\n", 17<<10))
	})
	o, err := s.q.FindOpenspec(context.Background(), actor.UserTUI, string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !o.DiffUnread || o.HeadMissing || len(o.Changes) != 0 {
		t.Errorf("diff unread %v, head missing %v, changes %v", o.DiffUnread, o.HeadMissing, specDirs(o))
	}
}

// With nothing in the texts, the trees or the diff there is no change, and at most 8 of
// the diff's are shown.
func TestFindOpenspecDiffNoneAndLimit(t *testing.T) {
	t.Parallel()
	for _, n := range []int{0, 10} {
		s := atkRepo(t, "nothing", nil, func(r *gitfixture.Repo) {
			for i := range n {
				r.Write("openspec/changes/c"+string(rune('0'+i))+"/a.md", "x\n")
			}
		})
		o, err := s.q.FindOpenspec(context.Background(), actor.UserTUI, string(s.change.ID))
		if err != nil {
			t.Fatal(err)
		}
		if len(o.Changes) != min(n, 8) || o.More != max(n-8, 0) {
			t.Errorf("%d in the diff: %v, more %d", n, specDirs(o), o.More)
		}
	}
}

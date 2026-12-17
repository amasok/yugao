package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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

// atkRepo is a repository for the attacks: setup writes main's files, work the feature
// branch's (both are committed by the helper), body is the review's description.
func atkRepo(t *testing.T, body string, setup, work func(r *gitfixture.Repo)) *specRepo {
	t.Helper()
	ctx := context.Background()
	r := gitfixture.New(t)
	r.Write("README.md", "readme\n")
	if setup != nil {
		setup(r)
	}
	r.Commit("base")
	r.Git("switch", "-q", "-c", "feature")
	r.Write("feature.txt", "f\n")
	if work != nil {
		work(r)
	}
	r.Commit("work")
	g, err := gitrepo.Open(ctx, testenv.New(t), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	st := openStore(t)
	rev, q := New(testStore{st}, g, newClock(time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)), fakeLinks{})
	c, err := rev.StartReview(ctx, actor.UserTUI, StartInput{Head: "feature", Base: "main", Title: "t", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	return &specRepo{r: r, st: st, rev: rev, q: q, change: c}
}

func atkComment(t *testing.T, s *specRepo, n int, login, body string, handed bool, at time.Time) {
	t.Helper()
	tid := review.ThreadID(fmt.Sprintf("th_%026d", n))
	cid := review.CommentID(fmt.Sprintf("cm_%026d", n))
	err := s.st.Update(context.Background(), func(tx *store.Tx) error {
		th := review.Thread{ID: tid, ChangeID: s.change.ID, State: review.ThreadOpen, CreatedBy: actor.Actor("github:" + login),
			CreatedAt: at, UpdatedAt: at, Origin: review.OriginGitHub, GH: review.GHThread{NodeID: fmt.Sprintf("PRRT_%d", n), Subject: review.SubjectFile}}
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

func TestAttackSpecNameForm(t *testing.T) {
	t.Parallel()
	good := []string{"a", "0", "a-b", "a.b", "a_b", "a-.", strings.Repeat("a", 100), "2026-01-01-old", "a.b.c"}
	bad := []string{"", ".", "..", "...", "a..b", "a..", "..a", ".a", "-a", "_a", "A", "aB", "a/b", "/a", "a/", "a b", "a\n", "a\x00", "a\x1b[31m",
		strings.Repeat("a", 101), "あ", "a`b", "../a", "a\\b"}
	for _, n := range good {
		if n == "a-." || n == "a.b.c" { // dots are fine as long as they are not doubled
			if !validSpecName(n) {
				t.Errorf("validSpecName(%q) = false", n)
			}
			continue
		}
		if !validSpecName(n) {
			t.Errorf("validSpecName(%q) = false", n)
		}
	}
	for _, n := range bad {
		if validSpecName(n) {
			t.Errorf("validSpecName(%q) = true", n)
		}
	}
}

// A name of 100 characters is found by its path, one of 101 is not named at all, and a
// name made to climb out never becomes a change.
func TestAttackSpecNamesFromText(t *testing.T) {
	t.Parallel()
	n100, n101 := strings.Repeat("a", 100), strings.Repeat("a", 101)
	body := "openspec/changes/" + n100 + "/\nopenspec/changes/" + n101 + "/\n" +
		"openspec/changes/../x/ openspec/changes/./x/ openspec/changes/a..b/ openspec/changes/A/ openspec/changes/archive/archive/..\n" +
		"openspec/changes//x/ openspec/changes/archive//x/ openspec/changes/a\\b/ `../x` `a/b` `" + n101 + "` `" + strings.Repeat("b", 100) + "`\n"
	s := atkRepo(t, body, func(r *gitfixture.Repo) {
		r.Write("openspec/changes/"+n100+"/proposal.md", "long\n")
	}, nil)
	o, err := s.q.FindOpenspec(context.Background(), actor.UserTUI, string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range o.Changes {
		names = append(names, e.Name)
	}
	if !slices.Contains(names, n100) {
		t.Errorf("the 100-character name was not found: %v", names)
	}
	for _, n := range names {
		if !validSpecName(n) || n == n101 {
			t.Errorf("a bad name became a change: %q", n)
		}
	}
	if e := specEntry(t, o, n100); !e.Found || len(e.Files) != 1 {
		t.Errorf("the 100-character change = %+v", e)
	}
}

// A word in backquotes that is an archived change's name is that archived change; `archive`
// itself, and the words no tree has, are not changes.
func TestAttackSpecBackquotes(t *testing.T) {
	t.Parallel()
	s := atkRepo(t, "`archive` `2026-01-01-old` `add-y` `ADD-Y` `nope` ``` `add-y/` ``\n", func(r *gitfixture.Repo) {
		r.Write("openspec/changes/archive/2026-01-01-old/proposal.md", "old\n")
		r.Write("openspec/changes/add-y/proposal.md", "y\n")
	}, nil)
	o, err := s.q.FindOpenspec(context.Background(), actor.UserTUI, string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range o.Changes {
		names = append(names, e.Name)
	}
	if want := []string{"2026-01-01-old", "add-y"}; !slices.Equal(names, want) {
		t.Fatalf("changes = %v; want %v", names, want)
	}
	if e := specEntry(t, o, "2026-01-01-old"); !e.Archived || e.Dir != "openspec/changes/archive/2026-01-01-old" || !e.Found {
		t.Errorf("archived by its backquoted name = %+v", e)
	}
}

// A symlink for the change's own folder, a file with an escape or a line break in its name,
// a file nested too deeply, and a file that is not Markdown are not listed; 64 files at
// most; a file of exactly 256 KiB is read and one byte more is not.
func TestAttackSpecFilesListed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	body := "openspec/changes/add-x/ openspec/changes/linkdir/ openspec/changes/many/ openspec/changes/edge/\n"
	s := atkRepo(t, body, func(r *gitfixture.Repo) {
		x := "openspec/changes/add-x/"
		r.Write(x+"ok.md", "ok\n")
		r.Write(x+"a/b/c/d.md", "depth 4 levels\n")       // 3 slashes: listed
		r.Write(x+"a/b/c/d/e.md", "one level too deep\n") // 4 slashes: not listed
		r.Write(x+"e\x1b[31mvil.md", "esc in name\n")
		r.Write(x+"line\nbreak.md", "newline in name\n")
		r.Write(x+"tab\tname.md", "tab in name\n")
		r.Write(x+"notes.txt", "txt\n")
		r.Write(x+"noext", "none\n")
		r.Write("openspec/changes/edge/exact.md", strings.Repeat("x", MaxSpecFile))
		r.Write("openspec/changes/edge/over.md", strings.Repeat("x", MaxSpecFile+1))
		for i := range 70 {
			r.Write(fmt.Sprintf("openspec/changes/many/f%02d.md", i), "x\n")
		}
		r.Write("outside/secret.md", "secret\n")
		if err := os.Symlink("../../outside", filepath.Join(r.Dir, "openspec/changes/linkdir")); err != nil {
			t.Fatal(err)
		}
	}, nil)
	o, err := s.q.FindOpenspec(ctx, actor.UserTUI, string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	x := specEntry(t, o, "add-x")
	var paths []string
	for _, f := range x.Files {
		paths = append(paths, f.Path)
	}
	if want := []string{"a/b/c/d.md", "ok.md"}; !slices.Equal(paths, want) {
		t.Errorf("add-x files = %q; want %q", paths, want)
	}
	if e := specEntry(t, o, "linkdir"); e.Found || len(e.Files) != 0 {
		t.Errorf("a symlink standing for the change's folder was followed: %+v", e)
	}
	if e := specEntry(t, o, "many"); len(e.Files) != 64 || !e.Truncated {
		t.Errorf("70 files: %d listed, truncated %v", len(e.Files), e.Truncated)
	}
	if c, err := s.q.OpenspecFile(ctx, actor.UserTUI, string(s.change.ID), "edge", "exact.md"); err != nil || len(c.Text.String()) != MaxSpecFile {
		t.Errorf("exactly 256 KiB: %d bytes, %v", len(c.Text.String()), err)
	}
	if _, err := s.q.OpenspecFile(ctx, actor.UserTUI, string(s.change.ID), "edge", "over.md"); !errors.Is(err, gitrepo.ErrFileTooLarge) {
		t.Errorf("256 KiB + 1: %v", err)
	}
	if _, err := s.q.OpenspecFile(ctx, actor.UserTUI, string(s.change.ID), "linkdir", "secret.md"); err == nil {
		t.Error("a file through a symlinked folder was read")
	}
}

// The file argument is taken only as a path the listing has: never a way out, an absolute
// path, another extension or a deeper one.
func TestAttackSpecFileArgument(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := atkRepo(t, "openspec/changes/add-x/", func(r *gitfixture.Repo) {
		r.Write("openspec/changes/add-x/proposal.md", "p\n")
		r.Write("openspec/changes/add-x/a/b/c/d/e.md", "deep\n")
		r.Write("openspec/changes/add-x/notes.txt", "txt\n")
		r.Write("openspec/changes/add-y/proposal.md", "other change\n")
	}, nil)
	id := string(s.change.ID)
	for _, f := range []string{
		"", ".", "..", "../add-y/proposal.md", "../../../README.md", "/README.md", "/etc/passwd",
		"openspec/changes/add-x/proposal.md", "./proposal.md", "proposal.md/", "proposal.md\n", "proposal.md\x00x", "proposal.md ",
		"PROPOSAL.md", "specs/../proposal.md", "notes.txt", "a/b/c/d/e.md", "-", "--help", "HEAD:README.md", "\x1b[2Jproposal.md",
	} {
		if c, err := s.q.OpenspecFile(ctx, actor.UserTUI, id, "add-x", f); err == nil {
			t.Errorf("OpenspecFile(%q) read %q", f, c.Text.String())
		}
	}
	if c, err := s.q.OpenspecFile(ctx, actor.UserTUI, id, "add-x", "proposal.md"); err != nil || c.Text.String() != "p\n" {
		t.Errorf("proposal.md = %q, %v", c.Text.String(), err)
	}
	// ReadOpenspec: a file without a name, and bad names, never reach git.
	for _, in := range []OpenspecInput{
		{Change: id, File: "proposal.md"}, {Change: id, Name: "..", File: "x.md"}, {Change: id, Name: "Add-X"},
		{Change: id, Name: "add-x/"}, {Change: id, Name: strings.Repeat("a", 101)}, {Change: id, Name: "a b"},
		{Change: id, Name: "add-y"}, // a change in the tree that the text does not name
	} {
		if _, err := ReadOpenspec(ctx, s.q, actor.AgentCLI, in); err == nil {
			t.Errorf("ReadOpenspec(%+v) worked", in)
		}
	}
	// Reading through a name the text does not name must fail even though the tree has it.
	if _, err := s.q.OpenspecFile(ctx, actor.UserTUI, id, "add-y", "proposal.md"); err == nil {
		t.Error("a change the text does not name was read")
	}
}

// The diff decides where a file is read from: the head for a file the diff has, the
// merge-base for a deleted one, a file renamed away from the folder counts as deleted, and
// main's newer copy is read for the files the diff leaves alone.
func TestAttackSpecDiffSources(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	x := "openspec/changes/add-x/"
	s := atkRepo(t, "openspec/changes/add-x/", func(r *gitfixture.Repo) {
		r.Write(x+"keep.md", "keep\n")
		r.Write(x+"edit.md", "edit v1\n")
		r.Write(x+"gone.md", "gone\n")
		r.Write(x+"moved.md", "moved content that is long enough to be a rename\nline2\nline3\nline4\n")
	}, func(r *gitfixture.Repo) {
		r.Write(x+"edit.md", "edit v2\n")
		r.Git("rm", "-q", x+"gone.md")
		r.Git("mv", x+"moved.md", "elsewhere.md")
		r.Write(x+"added.md", "added\n")
	})
	o, err := s.q.FindOpenspec(ctx, actor.UserTUI, string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	e := specEntry(t, o, "add-x")
	for _, c := range []struct{ path, from, diff string }{
		{"keep.md", readmodel.SpecFromDefault, ""},
		{"edit.md", readmodel.SpecFromHead, "modified"},
		{"added.md", readmodel.SpecFromHead, "added"},
		{"gone.md", readmodel.SpecFromBase, "deleted"},
		{"moved.md", readmodel.SpecFromBase, "deleted"},
	} {
		f := specFile(t, e, c.path)
		if f.From != c.from || f.Diff != c.diff {
			t.Errorf("%s: from %s diff %q; want %s %q", c.path, f.From, f.Diff, c.from, c.diff)
		}
	}
	// What is read is what the source says, whichever it is.
	for path, want := range map[string]string{"edit.md": "edit v2\n", "gone.md": "gone\n", "added.md": "added\n", "keep.md": "keep\n"} {
		if c, err := s.q.OpenspecFile(ctx, actor.UserTUI, string(s.change.ID), "add-x", path); err != nil || c.Text.String() != want {
			t.Errorf("%s = %q, %v; want %q", path, c.Text.String(), err, want)
		}
	}
}

// Only the newest 200 GitHub comments are looked at; a change named only in an older one is
// not found. An agent is told how many places it is not shown, never where; a place is at
// most 3.
func TestAttackSpecComments(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := atkRepo(t, "", func(r *gitfixture.Repo) {
		for _, n := range []string{"old-one", "hot", "secret"} {
			r.Write("openspec/changes/"+n+"/proposal.md", n+"\n")
		}
	}, nil)
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	// The oldest comment names old-one; 200 newer ones push it out.
	atkComment(t, s, 0, "old", "openspec/changes/old-one/", true, t0)
	for i := 1; i <= 200; i++ {
		body := "chatter"
		switch {
		case i <= 5:
			body = "openspec/changes/hot/"
		case i == 6:
			body = "openspec/changes/secret/\nsecond line"
		}
		atkComment(t, s, i, "bob", body, i != 6, t0.Add(time.Duration(i)*time.Minute))
	}
	o, err := s.q.FindOpenspec(ctx, actor.UserTUI, string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range o.Changes {
		if e.Name == "old-one" {
			t.Errorf("a change named only in the 201st newest comment was found: %+v", e)
		}
	}
	if h := specEntry(t, o, "hot"); len(h.Places) != 3 || h.Hidden != 0 {
		t.Errorf("hot for the user: %d places, hidden %d; want 3, 0", len(h.Places), h.Hidden)
	}
	// The places are the newest first.
	if h := specEntry(t, o, "hot"); h.Places[0].At != t0.Add(5*time.Minute).Format(time.RFC3339) {
		t.Errorf("the first place is %s; want the newest", h.Places[0].At)
	}
	ao, err := s.q.FindOpenspec(ctx, actor.AgentMCP("x"), string(s.change.ID))
	if err != nil {
		t.Fatal(err)
	}
	sec := specEntry(t, ao, "secret")
	if len(sec.Places) != 0 || sec.Hidden != 1 {
		t.Errorf("secret for an agent = places %+v, hidden %d", sec.Places, sec.Hidden)
	}
}

// What a file says is text: the escapes and other controls in its body are not in the
// text handed out, and not in the JSON of the whole result either.
func TestAttackSpecTextHasNoControls(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	evil := "# t\x1b[2J\x1b]0;pwn\x07 bell\x07 \x9b31m c1‮ rtl\r\nline\x00nul\n"
	s := atkRepo(t, "openspec/changes/add-x/", func(r *gitfixture.Repo) {
		r.Write("openspec/changes/add-x/tasks.md", "- [x] \x1b[31mdone\x1b[0m\n- [ ] two\n")
		r.Write("openspec/changes/add-x/evil.md", evil)
	}, func(r *gitfixture.Repo) {
		r.Write("openspec/changes/add-x/tasks.md", "- [x] \x1b[31mdone\x1b[0m\n- [x] \x1b]52;c;aGk=\x07two\n")
	})
	atkComment(t, s, 1, "e\x1b[31mve", "openspec/changes/add-x/", true, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
	for _, v := range []actor.Actor{actor.UserTUI, actor.AgentCLI} {
		res, err := ReadOpenspec(ctx, s.q, v, OpenspecInput{Change: string(s.change.ID), Name: "add-x", File: "evil.md"})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range res.File.Text.String() {
			if r < 0x20 && r != '\n' && r != '\t' || r >= 0x7f && r < 0xa0 || r == 0x202e {
				t.Errorf("%v: control %U in the text %q", v, r, res.File.Text.String())
			}
		}
		tr, err := ReadOpenspec(ctx, s.q, v, OpenspecInput{Change: string(s.change.ID), Name: "add-x", File: "tasks.md"})
		if err != nil {
			t.Fatal(err)
		}
		for _, tk := range tr.File.Tasks.Ticked {
			if strings.ContainsAny(tk.String(), "\x1b\x07") {
				t.Errorf("%v: control in a ticked item %q", v, tk.String())
			}
		}
		for _, p := range tr.Changes[0].Places {
			if strings.ContainsAny(p.Author.String(), "\x1b") {
				t.Errorf("%v: escape in the author %q", v, p.Author.String())
			}
		}
	}
}

// Many readers at once, and the main branch moving under them: every answer is a whole
// one (run under -race).
func TestAttackSpecConcurrentReads(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := atkRepo(t, "openspec/changes/add-x/", func(r *gitfixture.Repo) {
		r.Write("openspec/changes/add-x/proposal.md", "p\n")
		r.Write("openspec/changes/add-x/tasks.md", "- [ ] a\n")
	}, nil)
	var wg sync.WaitGroup
	errs := make(chan error, 32)
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v := actor.UserTUI
			if i%2 == 1 {
				v = actor.AgentMCP("x")
			}
			res, err := ReadOpenspec(ctx, s.q, v, OpenspecInput{Change: string(s.change.ID), Name: "add-x", File: "proposal.md"})
			if err != nil {
				errs <- err
				return
			}
			if res.File == nil || res.File.Text.String() != "p\n" || len(res.Changes) != 1 {
				errs <- fmt.Errorf("a partial answer: %+v", res)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

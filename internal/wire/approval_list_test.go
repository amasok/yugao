package wire

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// The list of approvals, only read (openspec/changes/archive/2026-12-14-approval-list design.md,
// design-output.md 5 章).

// listFixture is the published fixture registered as gh, with other registrations: a
// repository without a store (acme/empty), two of the same owner/name (acme/dup), and one
// without owner/name. outside is a folder that is no repository.
type listFixture struct {
	f       *pubFixture
	outside string
	others  []string // the other registrations' paths
}

func newListFixture(t *testing.T, gh string) listFixture {
	t.Helper()
	f := published(t)
	f.quiesce(t)
	base := t.TempDir()
	lf := listFixture{f: f, outside: filepath.Join(base, "outside")}
	if err := os.MkdirAll(lf.outside, 0o755); err != nil {
		t.Fatal(err)
	}
	empty, dup1, dup2, plain := filepath.Join(base, "empty"), filepath.Join(base, "dup1"), filepath.Join(base, "dup2"), filepath.Join(base, "plain")
	for _, d := range []string{empty, dup1, dup2, plain} {
		mkRepo(t, d)
	}
	lf.others = []string{empty, dup1, dup2, plain}
	reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
	for _, e := range []workspace.Entry{
		{GitHub: gh, Path: f.repo.Dir},
		{GitHub: "acme/empty", Path: empty},
		{GitHub: "acme/dup", Path: dup1},
		{GitHub: "ACME/Dup", Path: dup2},
		{Path: plain},
	} {
		if err := reg.Add(e, false); err != nil {
			t.Fatal(err)
		}
	}
	return lf
}

func listAt(t *testing.T, dir, repo string) (readmodel.ApprovalList, error) {
	t.Helper()
	l, err := OpenApprovalList(ctx, dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	return l.List(ctx, repo)
}

func repoRow(l readmodel.ApprovalList, scope string) (readmodel.ApprovalListRepo, bool) {
	for _, r := range l.Repos {
		if r.Scope == scope {
			return r, true
		}
	}
	return readmodel.ApprovalListRepo{}, false
}

func TestApprovalListFolder(t *testing.T) {
	t.Parallel()
	lf := newListFixture(t, "octo/hello")
	git := filepath.Join(lf.f.repo.Dir, ".git")
	before := fileSums(t, git)
	l, err := listAt(t, lf.outside, "")
	if err != nil {
		t.Fatal(err)
	}
	if l.SchemaVersion != 1 || l.Mode != readmodel.StatusFolder || l.Unscoped != 1 || len(l.Repos) != 3 {
		t.Fatalf("list = %+v", l)
	}
	if r, _ := repoRow(l, "octo/hello"); r.Status != readmodel.CrossOK || r.Bare {
		t.Errorf("octo/hello = %+v", r)
	}
	if r, _ := repoRow(l, "acme/empty"); r.Status != readmodel.CrossNoData {
		t.Errorf("acme/empty = %+v", r)
	}
	dup, ok := repoRow(l, "acme/dup")
	if !ok {
		dup, _ = repoRow(l, "ACME/Dup")
	}
	if dup.Status != readmodel.CrossDuplicate || dup.Reason == "" {
		t.Errorf("acme/dup = %+v", dup)
	}
	// Nothing written, no store made, no path shown.
	if fileSums(t, git) != before {
		t.Error(".git changed")
	}
	if _, err := os.Lstat(filepath.Join(lf.others[0], ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf(".git/yugao made: %v", err)
	}
	b, _ := json.Marshal(l)
	for _, p := range append([]string{lf.f.repo.Dir, lf.outside, tget(t, "HOME"), "dup1", "dup2", "plain"}, lf.others...) {
		if p != "" && strings.Contains(string(b), p) {
			t.Errorf("the list shows %q: %s", p, b)
		}
	}
	// The changes listed as one's own are those status counts in needs_you.
	st, err := OpenStatus(ctx, lf.outside, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	s, err := st.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, it := range l.Approvals {
		if it.Scope == "octo/hello" {
			ids[it.ChangeID] = true
			if it.WebPath != readmodel.WebPath("octo/hello", it.ChangeID) || it.CheckedGit || it.Tool != "yugao" {
				t.Errorf("item = %+v", it)
			}
		}
	}
	if len(ids) == 0 || len(ids) != s.Totals.NeedsYou {
		t.Errorf("%d changes listed, status needs_you %d", len(ids), s.Totals.NeedsYou)
	}
	// A screen the list says does not open does not open in approval show, for the same
	// first reason.
	show, err := OpenApproval(ctx, lf.f.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range l.Approvals {
		a, err := show.Show(ctx, it.ChangeID)
		if err != nil {
			t.Fatal(err)
		}
		for _, sc := range a.Screens {
			if sc.Kind != it.Kind || it.Opens {
				continue
			}
			if sc.Opens || len(sc.WhyNot) == 0 || sc.WhyNot[0] != it.WhyNot[0] {
				t.Errorf("%s: list %q, show %+v", it.ID, it.WhyNot, sc)
			}
		}
	}
}

func TestApprovalListRepoFilter(t *testing.T) {
	t.Parallel()
	lf := newListFixture(t, "octo/hello")
	l, err := listAt(t, lf.outside, "OCTO/hello")
	if err != nil || len(l.Repos) != 1 || l.Repos[0].Scope != "octo/hello" {
		t.Fatalf("by scope = %+v, %v", l, err)
	}
	if l, err := listAt(t, lf.outside, lf.f.repo.Dir); err != nil || len(l.Repos) != 1 {
		t.Errorf("by key = %+v, %v", l, err)
	}
	for repo, want := range map[string]error{
		"acme/dup":  app.ErrScopeDuplicated,
		"dup1":      app.ErrStatusRepoUnknown, // its name is "dup": none is dup1
		"nope/nope": app.ErrStatusRepoUnknown,
		"dup":       app.ErrScopeDuplicated,
	} {
		if _, err := listAt(t, lf.outside, repo); !errors.Is(err, want) {
			t.Errorf("--repo %s: %v, want %v", repo, err, want)
		}
	}
	if _, err := listAt(t, lf.f.repo.Dir, "octo/hello"); !errors.Is(err, app.ErrStatusRepoInRepo) {
		t.Errorf("--repo in a repository: %v", err)
	}
}

// Inside the repository: its registration's scope; not registered, none.
func TestApprovalListRepo(t *testing.T) {
	t.Parallel()
	lf := newListFixture(t, "octo/hello")
	l, err := listAt(t, lf.f.repo.Dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if l.Mode != readmodel.StatusRepo || len(l.Repos) != 1 || l.Repos[0].Scope != "octo/hello" || l.Note != "" {
		t.Fatalf("list = %+v", l)
	}
	f := published(t)
	f.quiesce(t)
	l, err = listAt(t, f.repo.Dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Repos) != 1 || l.Repos[0].Scope != "" || l.Note == "" {
		t.Fatalf("unregistered = %+v", l)
	}
	for _, it := range l.Approvals {
		if it.WebPath != "" || it.Scope != "" {
			t.Errorf("item = %+v", it)
		}
	}
}

// A store whose repo_meta sends elsewhere than the registration is not listed.
func TestApprovalListMismatch(t *testing.T) {
	t.Parallel()
	lf := newListFixture(t, "acme/api")
	l, err := listAt(t, lf.outside, "")
	if err != nil {
		t.Fatal(err)
	}
	r, _ := repoRow(l, "acme/api")
	if r.Status != readmodel.CrossMismatch || r.Approvals != 0 {
		t.Errorf("acme/api = %+v", r)
	}
	for _, it := range l.Approvals {
		if it.Scope == "acme/api" {
			t.Errorf("listed: %+v", it)
		}
	}
}

// A broken store is a row unreadable in fixed words; the others are read.
func TestApprovalListBrokenStore(t *testing.T) {
	t.Parallel()
	lf := newListFixture(t, "octo/hello")
	db := lf.f.rawDB(t)
	if _, err := db.Exec(`UPDATE changes SET id = '/tmp/secret' || char(27)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	l, err := listAt(t, lf.outside, "")
	if err != nil {
		t.Fatal(err)
	}
	r, _ := repoRow(l, "octo/hello")
	if r.Status != readmodel.CrossUnreadable || r.Reason == "" || strings.Contains(string(r.Reason), "/") {
		t.Errorf("octo/hello = %+v", r)
	}
	if e, _ := repoRow(l, "acme/empty"); e.Status != readmodel.CrossNoData {
		t.Errorf("acme/empty = %+v", e)
	}
}

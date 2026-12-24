package wire

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// The status, only read (openspec/changes/archive/2026-12-05-status-jsondesign.md 2・3・8 章).

// fixedClock is a clock that stands still.
type fixedClock time.Time

func (c fixedClock) Now() time.Time { return time.Time(c) }

// The row of the one repository's status was read at its clock's time, as the registered
// repositories' rows are (#128).
func TestStatusOneRepoReadsItsClock(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	r, err := oneRepo{name: "hello", common: foundCommon(t.TempDir()), clock: fixedClock(at)}.Peek(ctx, "")
	if err != nil || r.Status != readmodel.CrossNoData || !r.ReadAt.Equal(at) {
		t.Errorf("status %q read at %v (%v), want %v", r.Status, r.ReadAt, err, at)
	}
}

func readStatus(t *testing.T, dir string) readmodel.Status {
	t.Helper()
	s, err := OpenStatus(ctx, dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	st, err := s.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// A repository without a store: nodata, and no .git/yugao is made.
func TestStatusMakesNoStore(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	st := readStatus(t, r.Dir)
	if st.Mode != readmodel.StatusRepo || len(st.Repos) != 1 || st.Repos[0].Status != readmodel.CrossNoData || st.SchemaVersion != 1 {
		t.Fatalf("status = %+v", st)
	}
	if st.Repos[0].Name != filepath.Base(r.Dir) {
		t.Errorf("name = %q", st.Repos[0].Name)
	}
	if _, err := os.Lstat(filepath.Join(r.Dir, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf(".git/yugao was made: %v", err)
	}
}

// The repository's changes, counted; the published pull request's operations are done.
func TestStatusReadsTheRepository(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.quiesce(t)
	git := filepath.Join(f.repo.Dir, ".git")
	before := fileSums(t, git)
	from := len(f.fake.Queries())
	st := readStatus(t, f.repo.Dir)
	if len(st.Repos) != 1 || st.Repos[0].Status != readmodel.CrossOK || len(st.Repos[0].Rows) != 1 {
		t.Fatalf("status = %+v", st)
	}
	row := st.Repos[0].Rows[0]
	if row.State != "published" || row.PRNumber != 1 || st.Totals.Changes != 1 {
		t.Errorf("row = %+v, totals = %+v", row, st.Totals)
	}
	if fileSums(t, git) != before {
		t.Error(".git changed")
	}
	if ops, _ := queriesOf(f, from); len(ops) != 0 {
		t.Errorf("GitHub was asked: %v", ops)
	}
}

// A store of an older yugao is not migrated: no copy, its version kept.
func TestStatusMigratesNothing(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.quiesce(t)
	db := f.rawDB(t)
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", store.Version()-1)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	git := filepath.Join(f.repo.Dir, ".git")
	before := fileSums(t, git)
	st := readStatus(t, f.repo.Dir)
	r := st.Repos[0]
	if r.Status != readmodel.CrossOlder || r.Version != store.Version()-1 || r.Reason != "版が違います (古い yugao のデータ)。yugao で開くと移せます" {
		t.Errorf("repo = %+v", r)
	}
	if st.Totals.ReposUnread != 1 {
		t.Errorf("totals = %+v", st.Totals)
	}
	if fileSums(t, git) != before {
		t.Error(".git changed")
	}
}

// Global registration: its registered repositories, in their order, missing/nodata/ok;
// the registration is not written.
func TestStatusReadsTheRegisteredRepositories(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.quiesce(t)
	folder := filepath.Dir(f.repo.Dir)
	web := filepath.Join(folder, "web")
	mkRepo(t, web)
	removeReposTOML(t)
	t.Cleanup(func() { removeReposTOML(t) })
	reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
	for _, e := range []workspace.Entry{
		{GitHub: "acme/web", Path: web},
		{GitHub: "octo/hello", Path: f.repo.Dir},
		{GitHub: "acme/gone"},
	} {
		if err := reg.Add(e, false); err != nil {
			t.Fatal(err)
		}
	}
	regBefore, err := reg.Load()
	if err != nil {
		t.Fatal(err)
	}
	st := readStatus(t, folder)
	if st.Mode != readmodel.StatusFolder || len(st.Repos) != 3 {
		t.Fatalf("status = %+v", st)
	}
	want := []struct{ name, status string }{{"web", readmodel.CrossNoData}, {"hello", readmodel.CrossOK}, {"gone", readmodel.CrossMissing}}
	for i, w := range want {
		if st.Repos[i].Name != w.name || st.Repos[i].Status != w.status {
			t.Errorf("repos[%d] = %+v, want %s %s", i, st.Repos[i], w.name, w.status)
		}
	}
	if st.Totals.Changes != 1 || st.Totals.ReposUnread != 2 {
		t.Errorf("totals = %+v", st.Totals)
	}
	if _, err := os.Lstat(filepath.Join(folder, "web", ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("web/.git/yugao was made: %v", err)
	}
	if regAfter, err := reg.Load(); err != nil || fmt.Sprintf("%+v", regAfter) != fmt.Sprintf("%+v", regBefore) {
		t.Errorf("the registration changed: %+v -> %+v (%v)", regBefore, regAfter, err)
	}
}

// No registration: no repository, a note, no error.
func TestStatusOfAFolderWithoutRegistration(t *testing.T) {
	t.Parallel()
	setVar(t, "XDG_CONFIG_HOME", t.TempDir())
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	mkRepo(t, filepath.Join(dir, "api"))
	st := readStatus(t, dir)
	if st.Mode != readmodel.StatusFolder || len(st.Repos) != 0 || st.Note == "" || st.Repos == nil {
		t.Errorf("status = %+v", st)
	}
}

// The MCP server's status is its repository's only, as `yugao status` reads it, even
// when its folder has others registered.
func TestMCPStatusIsTheRepositorysOnly(t *testing.T) {
	t.Parallel()
	f := published(t)
	folder := filepath.Dir(f.repo.Dir)
	mkRepo(t, filepath.Join(folder, "web"))
	f.crossRegistered(t, "web", "repo")
	s := f.openMCP(t)
	got, err := s.Status.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != readmodel.StatusRepo || len(got.Repos) != 1 || got.Repos[0].Name != filepath.Base(f.repo.Dir) {
		t.Fatalf("status = %+v", got)
	}
	cli := readStatus(t, f.repo.Dir)
	got.ReadAt = cli.ReadAt
	got.Repos[0].ReadAt = cli.Repos[0].ReadAt
	// The summaries are pointers: compared by their values, then left out.
	if g, c := got.Repos[0].Summary, cli.Repos[0].Summary; g == nil || c == nil || !reflect.DeepEqual(*g, *c) {
		t.Errorf("mcp summary = %+v\ncli summary = %+v", g, c)
	}
	got.Repos[0].Summary, cli.Repos[0].Summary = nil, nil
	if g, c := got.Repos[0].Threads, cli.Repos[0].Threads; g == nil || c == nil || *g != *c {
		t.Errorf("mcp threads = %+v\ncli threads = %+v", g, c)
	}
	got.Repos[0].Threads, cli.Repos[0].Threads = nil, nil
	if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", cli) {
		t.Errorf("mcp = %+v\ncli = %+v", got, cli)
	}
}

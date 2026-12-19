package wire

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/workspace"
)

// The TUI opened in a repository (openspec/changes/archive/2026-12-15-cross-repo-first design-inrepo.md): the
// cross-repo view on that repository's screen 2, the repository's own screen (opened in
// the folder the TUI started in, as before) run behind it. A repository not registered is
// read by a temporary entry, found as the bare repository the TUI started in is
// (StartBare) and checked as the registration checks its entries (Lstat, the owner, the
// same common directory registered already), and written nowhere.

var (
	errHereUnknown = i18n.Errorf(tHereUnknown)
	errHereChanged = i18n.Errorf(tHereChanged)
)

// OpenCrossHere builds the cross-repo view (launched from folder) of the TUI opened in the
// repository s was opened in (wire.Open): CrossServices.Here is its view, keyed by the
// registration's entry of the repository or, when it has none, by its temporary entry.
// The repository's own folder that cannot be used as an entry (a link, another user's,
// not of a known form) is the error, when it is not registered.
func OpenCrossHere(ctx context.Context, folder string, s *Services, opts ...Option) (*CrossServices, error) {
	if s == nil || s.common.IsZero() {
		return nil, errHereUnknown
	}
	return openCross(folder, newOptions(opts), s)
}

// hereEntry is the repository the TUI started in.
type hereEntry struct {
	// key is its registration's key when it was registered on opening, else path.
	key string
	// path is its folder as workspace finds a repository, checked on opening ("": it may
	// not be read by a temporary entry).
	path string
	// github is the owner/name of its temporary entry: the registration's when it was
	// registered on opening, else what its git config names.
	github string
	// common is its common directory, as git answered it.
	common string
}

// entry is the temporary entry.
func (h *hereEntry) entry() workspace.Entry { return workspace.Entry{GitHub: h.github, Path: h.path} }

// lookup is the temporary entry of key (none when h is nil, key is another's, or the
// folder may not be read by it).
func (h *hereEntry) lookup(key string) (workspace.Entry, bool) {
	if h == nil || key != h.key || h.path == "" {
		return workspace.Entry{}, false
	}
	return h.entry(), true
}

// in reports whether r registers it (by its key).
func (h *hereEntry) in(r app.Registration) bool {
	for _, x := range r.Repos {
		if x.RepoKey() == h.key {
			return true
		}
	}
	return false
}

// check checks the folder again as it was on opening: a repository of a known form, the
// user's, not a link, with the same common directory.
func (h *hereEntry) check() error {
	if h.path == "" {
		return errHereUnknown
	}
	f, err := workspace.FindRepo(h.path)
	if err != nil {
		return err
	}
	if !sameDir(f.Common.String(), h.common) {
		return errHereChanged
	}
	return nil
}

// hereFolder is the folder P of the repository whose common directory git answered common:
// P/.git and P/.bare give P, name.git itself.
func hereFolder(common string) (string, error) {
	switch base := filepath.Base(common); {
	case base == ".git", base == ".bare":
		return filepath.Dir(common), nil
	case strings.HasSuffix(strings.ToLower(base), ".git") && len(base) > len(".git"):
		return common, nil
	}
	return "", errHereUnknown
}

// findHere is the repository whose common directory is common in book: its registered
// entry's key (the same folder, or the same common directory), else its temporary entry.
func findHere(book workspace.Book, common repopath.Common) (*hereEntry, error) {
	gs := common.String()
	h := &hereEntry{common: gs}
	p, perr := hereFolder(gs)
	if es, err := book.Load(); err == nil && es.Refused == "" {
		for _, e := range es.Repos {
			if e.Duplicate || e.Path == "" {
				continue
			}
			same := perr == nil && sameDir(e.Path, p)
			if !same {
				if f, ferr := workspace.FindRepo(e.Path); ferr == nil && sameDir(f.Common.String(), gs) {
					same = true
				}
			}
			if same {
				h.key, h.github = e.Key(), e.GitHub
				break
			}
		}
	}
	if perr != nil {
		if h.key != "" {
			return h, nil // registered: read by its entry only
		}
		return nil, perr
	}
	f, err := workspace.FindRepo(p)
	if err == nil && !sameDir(f.Common.String(), gs) {
		err = errHereChanged
	}
	if err != nil {
		if h.key != "" {
			return h, nil
		}
		return nil, err
	}
	h.path = p
	if h.key == "" {
		h.key, h.github = p, workspace.RepoGitHub(f)
	}
	return h, nil
}

// HereRegistered reports whether the repository the TUI started in is registered now
// (false when the view was not opened in one).
func (c *CrossServices) HereRegistered() bool {
	if c.here == nil || c.book == nil {
		return false
	}
	_, ok := c.book.Lookup(c.here.key)
	return ok
}

// HereKey is the key of the repository the TUI started in ("" when the view was not
// opened in one).
func (c *CrossServices) HereKey() string {
	if c.here == nil {
		return ""
	}
	return c.here.key
}

// HereCross is the cross-repo view of the TUI opened in a repository (design-inrepo.md 2・3
// 章): the view's use cases, but the other people's pull requests are read of this
// repository alone, through the gap's file (entry tui-repo), and the syncs of the user's
// own pull requests leave this repository to its own screen.
//
// The view's use cases come from hereView (one level deeper), the syncs from hereSyncs
// (the view's Cross on the registration without this repository): the syncs are its, by
// Go's promotion, and only the TUI runs them.
type HereCross struct {
	hereView
	hereSyncs
	key string
	// reviews reads the others' pull requests of one repository through the gap's file.
	reviews func(app.RegisteredRepo) app.StatusReviewsReader
}

// hereView is the view's Cross, its methods promoted below hereSyncs'.
type hereView struct{ *app.Cross }

// hereSyncs are the syncs of the user's own pull requests of the view (an *app.Cross on
// the registration without the repository started in).
type hereSyncs interface {
	SyncOwn(ctx context.Context, by actor.Actor, force bool) (readmodel.CrossSync, error)
	SyncNotes() []readmodel.CrossSyncNote
	SyncProgress() (done, total int)
}

// Others reads the other people's open pull requests of this repository: its owner/name
// as the registration (or the temporary entry) has it, at most once a minute across
// processes.
func (h *HereCross) Others(ctx context.Context) (readmodel.Others, error) {
	reg, err := h.hereView.Registration(ctx)
	if err != nil {
		return readmodel.Others{}, err
	}
	for _, r := range reg.Repos {
		if r.RepoKey() != h.key || r.Duplicate || r.GitHub == "" {
			continue
		}
		return h.reviews(app.RegisteredRepo{Key: h.key, Name: r.Name, GitHub: r.GitHub}).Read(ctx)
	}
	return readmodel.Others{}, app.ErrNoReviewRepo
}

// OthersTryOrg is Others (the gap's file decides whether the organization teams are asked).
func (h *HereCross) OthersTryOrg(ctx context.Context) (readmodel.Others, error) {
	return h.Others(ctx)
}

// withoutHere is the registration without the repository the TUI started in: what the
// view's syncs of the user's own pull requests read.
type withoutHere struct{ registryAdapter }

func (w withoutHere) Load(ctx context.Context) (app.Registration, error) {
	r, err := w.registryAdapter.Load(ctx)
	if err != nil || w.here == nil {
		return r, err
	}
	var kept []app.RegisteredRepo
	for _, x := range r.Repos {
		if x.RepoKey() != w.here.key {
			kept = append(kept, x)
		}
	}
	r.Repos = kept
	return r, nil
}

// hereGate is the gap's file of the TUI opened in a repository: it may be inside none of
// the registered repositories nor this one, read at every use.
type hereGate struct {
	o    options
	book workspace.Book
	here *hereEntry
}

func (g hereGate) Update(ctx context.Context, fn func(r *app.OthersRecord) bool) error {
	inside, err := registryInside(g.book)
	if err != nil {
		return err
	}
	inside = append(inside, approvalkey.Inside{Top: g.here.path, Common: g.here.common})
	return othersGateOf(g.o, inside).Update(ctx, fn)
}

var (
	_ app.Registry   = withoutHere{}
	_ app.OthersGate = hereGate{}
)

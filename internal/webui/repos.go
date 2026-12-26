package webui

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/webauthn"
)

// The sections of the cross-repo `yugao web` (openspec/changes/archive/2026-12-15-web-anywhere design.md 2・3・5
// 章): a section a registered repository, its state and count read from the stores only, its
// repository opened (git, its web.lock) only when the user opens it. The `yugao web` of one
// repository is one section, open from the start.

// RepoSource is where the sections come from (the wiring's; the package imports neither
// workspace nor store).
type RepoSource interface {
	// Sections reads the sections: their states and counts, stores only read.
	Sections(ctx context.Context) (SectionList, error)
	// Open opens scope's repository, once (a second Open of an open one returns it). A
	// section that does not open is an *app.StoreStateError of its status.
	Open(ctx context.Context, scope string) (Repo, error)
}

// SectionList is what Sections read.
type SectionList struct {
	Sections []SectionIn
	Unscoped int    // registrations with no owner/name
	Note     string // why the registration was not read ("" when it was)
}

// SectionIn is one section as read: its scope, status (readmodel.Cross*・Web*) and why it
// does not open, and how many approvals wait.
type SectionIn struct {
	Scope     string
	Status    string
	Reason    string
	Approvals int
}

// Repo is one opened repository.
type Repo interface {
	// Publisher is its use cases (scoped to the section).
	Publisher() Publisher
	// Groups are its agents' groups of approvals (#213), nil for none.
	Groups() GroupKeeper
	// Cleanup does what is cleaned up after its merges (#258), nil for nothing.
	Cleanup() Cleaner
	// Use marks an operation on it: false when it is being let go.
	Use() (release func(), ok bool)
	// Pin keeps it from being let go to make room for another while an approval needs it.
	Pin() (unpin func())
	// VersionChanged is "" while its store is of this build's version, else the section's
	// status (older, newer).
	VersionChanged(ctx context.Context) string
	// Release lets it go, waiting for the operations on it.
	Release(status string)
	// Closed reports whether it was let go.
	Closed() bool
}

// Prover makes the passkey's challenge of every section's screens and its proof: one a
// server (app.WebProver).
type Prover interface {
	NewChallengeInput(parts map[string][]app.ChallengeItem) (app.ChallengeInput, error)
	NewWebProof(result webauthn.Result, input app.ChallengeInput, seen app.WebSeen) (*app.WebProof, error)
}

var _ Prover = (*app.WebProver)(nil)

// oneRepo is the `yugao web` of one repository as a RepoSource: its one section, open.
type oneRepo struct {
	pub    Publisher
	groups GroupKeeper
	clean  Cleaner
}

func (o oneRepo) Sections(context.Context) (SectionList, error) {
	return SectionList{Sections: []SectionIn{{Status: readmodel.CrossOK}}}, nil
}
func (o oneRepo) Open(context.Context, string) (Repo, error) { return o, nil }
func (o oneRepo) Publisher() Publisher                       { return o.pub }
func (o oneRepo) Groups() GroupKeeper                        { return o.groups }
func (o oneRepo) Cleanup() Cleaner                           { return o.clean }
func (o oneRepo) Use() (func(), bool)                        { return func() {}, true }
func (o oneRepo) Pin() func()                                { return func() {} }

// VersionChanged is never a section's: the server of one repository watches
// Options.VersionChanged and stops.
func (o oneRepo) VersionChanged(context.Context) string { return "" }
func (o oneRepo) Release(string)                        {}
func (o oneRepo) Closed() bool                          { return false }

// section is one section the server shows.
type section struct {
	scope     string // the registration's owner/name ("" for the one repository's)
	status    string
	reason    string
	approvals int
	repo      Repo       // nil while closed
	set       *screenSet // its screens (nil: to be made)
}

func (sec *section) open() bool { return sec.repo != nil && !sec.repo.Closed() }

// sectionJSON is one section in GET /api/screens.
type sectionJSON struct {
	Scope     string `json:"scope"`
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
	Approvals int    `json:"approvals"`
	Open      bool   `json:"open"`
}

// readSections reads the sections again: the open ones stay open (their counts read
// again), a section no longer listed is let go.
func (s *Server) readSections(ctx context.Context) error {
	l, err := s.opt.Repos.Sections(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	old := map[string]*section{}
	for _, sec := range s.sections {
		old[strings.ToLower(sec.scope)] = sec
	}
	var out []*section
	for _, in := range l.Sections {
		sec := &section{scope: in.Scope, status: in.Status, reason: termsafe.String(in.Reason), approvals: in.Approvals}
		if o := old[strings.ToLower(in.Scope)]; o != nil {
			delete(old, strings.ToLower(in.Scope))
			if o.open() {
				// The same section, its counts read again: its screens' bounds point at it
				// (b.sec), and a pick puts its new bound in its set (#168 d).
				o.status, o.reason, o.approvals = readmodel.CrossOK, "", in.Approvals
				out = append(out, o)
				continue
			} else if o.status != readmodel.CrossOK && in.Status == readmodel.CrossOK && keepsStatus(o.status) {
				// A state only opening finds (held, no_meta, ...) stays until it opens.
				sec.status, sec.reason = o.status, o.reason
			}
		}
		out = append(out, sec)
	}
	var gone []Repo
	for _, o := range old {
		if o.open() {
			gone = append(gone, o.repo)
		}
	}
	s.sections, s.unscoped, s.note = out, l.Unscoped, termsafe.String(l.Note)
	s.sectionsRead = true
	s.mergeLocked()
	s.mu.Unlock()
	for _, r := range gone {
		r.Release("")
	}
	return nil
}

// keepsStatus reports whether a section's status, found when it was opened, is kept while
// the list says ok: the list cannot see it.
func keepsStatus(status string) bool {
	switch status {
	case readmodel.WebHeld, readmodel.WebNoMeta, readmodel.WebLimit, readmodel.CrossMismatch, readmodel.CrossUnreadable:
		return true
	}
	return false
}

// sectionOf is the section of scope (compared without case), nil for none.
func (s *Server) sectionOf(scope string) *section {
	for _, sec := range s.sections {
		if strings.EqualFold(sec.scope, scope) {
			return sec
		}
	}
	return nil
}

type openRequest struct {
	Scope string `json:"scope"`
}

// postOpen opens a section (design.md 3 章): its repository opened, its screens made.
// Opening one open already does nothing more. The scope is only looked up among the
// sections read: what the browser sends is never made a path.
func (s *Server) postOpen(w http.ResponseWriter, r *http.Request) {
	l := s.opt.Lang
	var req openRequest
	if err := decode(w, r, &req); err != nil || req.Scope == "" || len(req.Scope) > 256 {
		fail(w, http.StatusBadRequest, tSockBadRequest.In(l))
		return
	}
	if err := s.ensureSections(r.Context()); err != nil {
		s.logT(tLogList, err)
		fail(w, http.StatusInternalServerError, tListUnread.In(l))
		return
	}
	s.mu.Lock()
	sec := s.sectionOf(req.Scope)
	var scope string
	opened := false
	if sec != nil {
		scope, opened = sec.scope, sec.open()
	}
	s.mu.Unlock()
	if sec == nil {
		fail(w, http.StatusNotFound, tRepoNotFound.In(l))
		return
	}
	if !opened {
		if err := s.openSection(r.Context(), scope); err != nil {
			if r.Context().Err() != nil {
				return
			}
			s.logT(tLogOpen, err)
		}
	}
	set, err := s.build(r.Context(), false)
	if err != nil {
		s.logT(tLogMake, err)
		fail(w, http.StatusInternalServerError, tCannotMakeWhy.F(l, errWords(l, err)))
		return
	}
	writeJSON(w, http.StatusOK, s.screensJSON(set))
}

// openSection opens scope's repository: a section that does not open takes the status
// and the reason (no path: the wiring's words of a fixed set).
func (s *Server) openSection(ctx context.Context, scope string) error {
	repo, err := s.opt.Repos.Open(ctx, scope)
	s.mu.Lock()
	defer s.mu.Unlock()
	sec := s.sectionOf(scope)
	if err != nil {
		var se *app.StoreStateError
		if sec != nil {
			sec.status, sec.reason = readmodel.CrossUnreadable, tCannotOpen.In(s.opt.Lang)
			if errors.As(err, &se) {
				sec.status, sec.reason = se.Status, se.Reason.String()
			}
		}
		s.dropClosedLocked()
		return err
	}
	if sec == nil || s.stopped { // listed no more, or the server stopped meanwhile
		go repo.Release("")
		return nil
	}
	sec.repo, sec.set, sec.status, sec.reason = repo, nil, readmodel.CrossOK, ""
	// Opening may have let another go to make room (design.md 3 章).
	s.dropClosedLocked()
	return nil
}

// dropClosedLocked forgets the screens of the sections whose repository was let go (by
// the wiring, to make room): they are closed again. s.mu is held.
func (s *Server) dropClosedLocked() {
	for _, sec := range s.sections {
		if sec.repo != nil && sec.repo.Closed() {
			sec.repo, sec.set = nil, nil
		}
	}
	s.mergeLocked()
}

// ensureSections reads the sections when they have not been read.
func (s *Server) ensureSections(ctx context.Context) error {
	s.mu.Lock()
	read := s.sectionsRead
	s.mu.Unlock()
	if read {
		return nil
	}
	return s.readSections(ctx)
}

// watchVersions lets go of an open section whose store's version changed (design.md 5
// 章): that section only, the server goes on.
func (s *Server) watchVersions() {
	poll := s.opt.VersionPoll
	if poll <= 0 {
		poll = VersionPoll
	}
	t := time.NewTicker(poll)
	defer t.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-t.C:
		}
		type opened struct {
			sec  *section
			repo Repo
		}
		s.mu.Lock()
		var open []opened
		for _, sec := range s.sections {
			if sec.open() {
				open = append(open, opened{sec, sec.repo})
			}
		}
		s.mu.Unlock()
		for _, o := range open {
			sec, repo := o.sec, o.repo
			st := repo.VersionChanged(s.ctx)
			if st == "" {
				continue
			}
			s.logT(tLogSectionMoved, sec.scope)
			repo.Release(st)
			s.mu.Lock()
			if sec.repo == repo {
				sec.repo, sec.set, sec.status = nil, nil, st
				sec.reason = msgOlder.In(s.opt.Lang)
				if st == readmodel.CrossNewer {
					sec.reason = msgNewer.In(s.opt.Lang)
				}
			}
			s.mergeLocked()
			s.mu.Unlock()
		}
	}
}

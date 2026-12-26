package webui

import (
	"net/http"
	"slices"
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// What each page was given (openspec/changes/archive/2026-12-26-send-all design-approve.md 4.3): a page
// approves only the screens the server gave it whole (POST /api/screens/open), as they were
// given. The connection is one load of the page: every index.html served carries a new id,
// which its POSTs send back, so a page loaded again, another tab and another browser start
// with nothing opened. Kept in the server's memory only, never in the store: what is opened
// here is not seen for the TUI.

const (
	// pagePlaceholder is where index.html takes its page's id.
	pagePlaceholder = "{{PAGE}}"
	// pageHeader is the header a page's POST carries its id in.
	pageHeader = "X-Yugao-Page"
	// maxPages is how many pages are remembered: past it, the one used longest ago goes, and
	// it has to be loaded again to approve.
	maxPages = 16
)

// page is one load of index.html: the screens it was given whole, by their id.
type page struct {
	id     string
	opened map[string]given
}

// given is a screen as a page was given it.
type given struct {
	rev         int
	fingerprint string
	shown       [32]byte
}

// givenOf is b as a page is given it.
func givenOf(b *bound) given { return given{rev: b.rev, fingerprint: b.fingerprint, shown: b.shown} }

// newPage remembers a page just served, and gives its id.
func (s *Server) newPage() string {
	p := &page{id: random(32), opened: map[string]given{}}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pages = append(s.pages, p)
	if over := len(s.pages) - maxPages; over > 0 {
		s.pages = slices.Delete(s.pages, 0, over)
	}
	return p.id
}

// pageLocked is the page r comes from, now the one used last (nil: none remembered). s.mu
// is held.
func (s *Server) pageLocked(r *http.Request) *page {
	ids := r.Header.Values(pageHeader)
	if len(ids) != 1 {
		return nil
	}
	i := slices.IndexFunc(s.pages, func(p *page) bool { return equal(ids[0], p.id) })
	if i < 0 {
		return nil
	}
	p := s.pages[i]
	s.pages = append(slices.Delete(s.pages, i, i+1), p)
	return p
}

// giveLocked records that p was given b whole. s.mu is held.
func (s *Server) giveLocked(p *page, b *bound) {
	for id := range p.opened {
		if s.set == nil || s.set.byID[id] == nil {
			delete(p.opened, id) // (of a list made again since)
		}
	}
	p.opened[b.id] = givenOf(b)
}

// has reports whether p was given b as it is.
func (p *page) has(b *bound) bool {
	g, ok := p.opened[b.id]
	return ok && g == givenOf(b)
}

type openScreenRequest struct {
	ScreenID string `json:"screen_id"`
}

type openScreenResponse struct {
	Screen screenJSON `json:"screen"`
}

// postOpenScreen gives the page one screen of the list whole, and records that it did.
func (s *Server) postOpenScreen(w http.ResponseWriter, r *http.Request) {
	l := s.opt.Lang
	var req openScreenRequest
	if err := decode(w, r, &req); err != nil {
		fail(w, http.StatusBadRequest, tSockBadRequest.In(l))
		return
	}
	s.mu.Lock()
	p := s.pageLocked(r)
	var b *bound
	if s.set != nil {
		b = s.set.byID[req.ScreenID]
	}
	if p == nil || b == nil {
		s.mu.Unlock()
		if p == nil {
			fail(w, http.StatusConflict, msgPageGone.In(l))
			return
		}
		fail(w, http.StatusConflict, tScreenNotFound.In(l))
		return
	}
	s.giveLocked(p, b)
	out := openScreenResponse{Screen: screenJSONOf(b, s.set)}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

// notOpened is the refusal of an approval of screens the page was not given as they are.
type notOpened struct {
	Error string `json:"error"`
	// NotOpened are the screens' ids: the page takes their choice off.
	NotOpened []string `json:"not_opened"`
}

// maxHeadsChars bounds the names of the screens in the refusal.
const maxHeadsChars = 200

// failNotOpened refuses an approval, naming the screens (their ids and branches).
func (s *Server) failNotOpened(w http.ResponseWriter, ids, heads []string) {
	safe := make([]string, len(heads))
	for i, h := range heads {
		safe[i] = textfit.OneLine(termsafe.String(h))
	}
	writeJSON(w, http.StatusConflict, notOpened{NotOpened: ids,
		Error: msgNotOpened.F(s.opt.Lang, textfit.Clip(strings.Join(safe, ", "), maxHeadsChars))})
}

// checkOpened answers r, and is false, unless r comes from a page that was given every
// screen of chosen as it is. page is its id.
func (s *Server) checkOpened(w http.ResponseWriter, r *http.Request, chosen []*bound) (pageID string, ok bool) {
	s.mu.Lock()
	p := s.pageLocked(r)
	var ids, heads []string
	if p != nil {
		for _, b := range chosen {
			if !p.has(b) {
				ids, heads = append(ids, b.id), append(heads, b.in.Head)
			}
		}
	}
	s.mu.Unlock()
	switch {
	case p == nil:
		fail(w, http.StatusConflict, msgPageGone.In(s.opt.Lang))
		return "", false
	case len(ids) > 0:
		s.failNotOpened(w, ids, heads)
		return "", false
	}
	return p.id, true
}

// seenLocked is what the page of r was given of sess's screens, to approve them with; ids
// and heads are those it was not given as begin made them again. All of them are when r is
// not from the page sess was begun on. s.mu is held.
func (s *Server) seenLocked(r *http.Request, sess *session) (seen app.WebSeen, ids, heads []string) {
	p := s.pageLocked(r)
	seen = app.WebSeen{}
	for _, it := range sess.items {
		if p == nil || p.id != sess.page || p.opened[it.id] != it.given || it.given == (given{}) {
			ids, heads = append(ids, it.id), append(heads, it.head)
			continue
		}
		seen[it.part] = append(seen[it.part], app.ChallengeItem{Change: it.change, Kind: it.kind, Fingerprint: it.given.fingerprint})
	}
	return seen, ids, heads
}

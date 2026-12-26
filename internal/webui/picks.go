package webui

import (
	"errors"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/ratewindow"
)

// The browser's picks (#168, openspec/changes/archive/2026-12-15-review-proposal-web-picks design-web.md 3・5
// 章): POST /api/screens/pick changes one pick of one screen. The picks are kept in the
// server's memory only (never in the store); GitHub is not read for them.

const (
	// PickRate is how many picks a second are taken (ApprovalDigests reads the store and git).
	PickRate = 5
)

type pickRequest struct {
	ScreenID string   `json:"screen_id"`
	Rev      int      `json:"rev"`
	Pick     pickJSON `json:"pick"`
}

type pickJSON struct {
	What  string `json:"what"`
	Key   string `json:"key"`
	Value string `json:"value"`
	On    bool   `json:"on"`
	Layer string `json:"layer"` // app.WebPick.Layer
}

type pickResponse struct {
	Screen screenJSON `json:"screen"`
}

// pickTooOften reports whether a pick now is past PickRate in the last second, and counts
// it when not.
func (s *Server) pickTooOften() bool {
	_, ok := s.pickCalls.Take(s.opt.Now(), ratewindow.Limit{N: PickRate, Per: time.Second})
	return !ok
}

func (s *Server) postPick(w http.ResponseWriter, r *http.Request) {
	l := s.opt.Lang
	var req pickRequest
	if err := decode(w, r, &req); err != nil {
		fail(w, http.StatusBadRequest, tSockBadRequest.In(l))
		return
	}
	if s.pickTooOften() {
		fail(w, http.StatusTooManyRequests, tPickTooOften.In(l))
		return
	}
	// buildMu before mu (design-web.md 3 章の 4): no making of the screens, begin or
	// finish's taking of the session runs meanwhile.
	s.buildMu.Lock()
	defer s.buildMu.Unlock()
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		fail(w, http.StatusConflict, msgBusy.In(l))
		return
	}
	var b *bound
	if s.set != nil {
		b = s.set.byID[req.ScreenID]
	}
	s.mu.Unlock()
	switch {
	case b == nil:
		fail(w, http.StatusConflict, tScreenNotFound.In(l))
		return
	case b.rev != req.Rev:
		fail(w, http.StatusConflict, msgPicked.In(l))
		return
	case b.base.Base == nil || b.in.Screen.Choices == nil:
		fail(w, http.StatusBadRequest, tNoChoices.In(l))
		return
	}
	pick := app.WebPick{What: req.Pick.What, Key: req.Pick.Key, Value: req.Pick.Value, On: req.Pick.On, Layer: req.Pick.Layer}
	// Against the screen as it is now (the picks so far put on it): what may not be sent,
	// stacked or asked, or is not on the screen, is refused (the TUI's space refuses it).
	if err := app.CheckWebPick(b.in.Screen.Choices, pick); err != nil {
		fail(w, http.StatusBadRequest, errWords(l, err))
		return
	}
	picks, err := b.picks.With(pick)
	if err != nil {
		fail(w, http.StatusBadRequest, errWords(l, err))
		return
	}
	nb, err := s.picked(r, b, picks)
	if r.Context().Err() != nil {
		return
	}
	switch {
	case errors.Is(err, errClosed):
		fail(w, http.StatusConflict, msgClosed.In(l))
		return
	case errors.Is(err, app.ErrBadPick):
		fail(w, http.StatusBadRequest, errWords(l, err))
		return
	case err != nil:
		s.logT(tLogPick, scopeOf(b), b.in.Head, err)
		fail(w, http.StatusConflict, msgChanged.In(l))
		return
	}
	// The set is copied with nb in b's place, and put in place of the one before: a reader
	// (getScreens, begin) keeps the set it took whole.
	s.mu.Lock()
	sec := b.sec
	switch {
	case s.busy:
		s.mu.Unlock()
		fail(w, http.StatusConflict, msgBusy.In(l))
		return
	case s.set == nil || s.set.byID[b.id] != b || sec == nil || sec.repo != b.repo || sec.set == nil || sec.set.byID[b.id] != b:
		s.mu.Unlock()
		fail(w, http.StatusConflict, msgChanged.In(l))
		return
	}
	sec.set = sec.set.with(nb)
	secSet := sec.set
	s.mergeLocked()
	// A challenge made before is of the picks before: whatever screens it is of, it is
	// dropped (design-web.md 3 章の 1).
	s.setSessionLocked(nil)
	// The page is given the screen whole again: one it had open stays open, with the pick.
	if p := s.pageLocked(r); p != nil && p.has(b) {
		s.giveLocked(p, nb)
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, pickResponse{Screen: screenJSONOf(nb, secSet)})
}

// picked is b's screen with picks put on its base, bound: a new bound (rev+1) of the same
// id, section and repository.
func (s *Server) picked(r *http.Request, b *bound, picks app.WebPicks) (*bound, error) {
	s.mu.Lock()
	live := b.repo != nil && (b.sec == nil || b.sec.repo == b.repo)
	s.mu.Unlock()
	if !live {
		return nil, errClosed
	}
	release, ok := b.repo.Use()
	if !ok {
		return nil, errClosed
	}
	defer release()
	pub := b.repo.Publisher()
	in, err := pub.WebScreenPicked(r.Context(), web, b.base, picks)
	if err != nil {
		return nil, err
	}
	nb, err := s.bind(r.Context(), pub, in)
	if err != nil {
		return nil, err
	}
	nb.id, nb.sec, nb.repo = b.id, b.sec, b.repo
	nb.base, nb.picks, nb.rev = b.base, picks, b.rev+1
	return nb, nil
}

// with is a copy of set with nb in place of the bound of its id.
func (set *screenSet) with(nb *bound) *screenSet {
	out := *set
	out.order = slices.Clone(set.order)
	for i, b := range out.order {
		if b.id == nb.id {
			out.order[i] = nb
		}
	}
	out.byID = maps.Clone(set.byID)
	out.byID[nb.id] = nb
	return &out
}

package webui

import (
	"errors"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/termsafe"
)

// The browser's picks (#168, openspec/changes/archive/2026-12-15-review-proposal-web-picks design-web.md 3・5
// 章): POST /api/screens/pick changes one pick of one screen. The picks are kept in the
// server's memory only (never in the store); GitHub is not read for them.

const (
	// msgPicked: the screen's picks changed since the page drew it (another tab, another
	// process with the page's cookie).
	msgPicked = "選びが変わりました。見直してください"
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
}

type pickResponse struct {
	Screen screenJSON `json:"screen"`
}

// pickTooOftenLocked reports whether a pick now is past PickRate in the last second, and counts
// it. s.mu is held.
func (s *Server) pickTooOftenLocked(now time.Time) bool {
	keep := s.pickCalls[:0]
	for _, t := range s.pickCalls {
		if d := now.Sub(t); d >= 0 && d < time.Second {
			keep = append(keep, t)
		}
	}
	s.pickCalls = keep
	if len(s.pickCalls) >= PickRate {
		return true
	}
	s.pickCalls = append(s.pickCalls, now)
	return false
}

func (s *Server) postPick(w http.ResponseWriter, r *http.Request) {
	var req pickRequest
	if err := decode(w, r, &req); err != nil {
		fail(w, http.StatusBadRequest, "要求の形が違います")
		return
	}
	s.mu.Lock()
	tooOften := s.pickTooOftenLocked(s.opt.Now())
	s.mu.Unlock()
	if tooOften {
		fail(w, http.StatusTooManyRequests, "選びを変えるのは 1 秒に 5 回までです")
		return
	}
	// buildMu before mu (design-web.md 3 章の 4): no making of the screens, begin or
	// finish's taking of the session runs meanwhile.
	s.buildMu.Lock()
	defer s.buildMu.Unlock()
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		fail(w, http.StatusConflict, msgBusy)
		return
	}
	var b *bound
	if s.set != nil {
		b = s.set.byID[req.ScreenID]
	}
	s.mu.Unlock()
	switch {
	case b == nil:
		fail(w, http.StatusConflict, "一覧にない画面です。一覧を読み直してください")
		return
	case b.rev != req.Rev:
		fail(w, http.StatusConflict, msgPicked)
		return
	case b.base.Base == nil || b.in.Screen.Choices == nil:
		fail(w, http.StatusBadRequest, "この画面には選べるものがありません")
		return
	}
	pick := app.WebPick{What: req.Pick.What, Key: req.Pick.Key, Value: req.Pick.Value, On: req.Pick.On}
	// Against the screen as it is now (the picks so far put on it): what may not be sent,
	// stacked or asked, or is not on the screen, is refused (the TUI's space refuses it).
	if err := app.CheckWebPick(b.in.Screen.Choices, pick); err != nil {
		fail(w, http.StatusBadRequest, termsafe.ErrorText(err).String())
		return
	}
	picks, err := b.picks.With(pick)
	if err != nil {
		fail(w, http.StatusBadRequest, termsafe.ErrorText(err).String())
		return
	}
	nb, err := s.picked(r, b, picks)
	if r.Context().Err() != nil {
		return
	}
	switch {
	case errors.Is(err, errClosed):
		fail(w, http.StatusConflict, msgClosed)
		return
	case errors.Is(err, app.ErrBadPick):
		fail(w, http.StatusBadRequest, termsafe.ErrorText(err).String())
		return
	case err != nil:
		s.logf("yugao web: 選びを当てられません (%s %s): %v", scopeOf(b), b.in.Head, err)
		fail(w, http.StatusConflict, msgChanged)
		return
	}
	// The set is copied with nb in b's place, and put in place of the one before: a reader
	// (getScreens, begin) keeps the set it took whole.
	s.mu.Lock()
	sec := b.sec
	switch {
	case s.busy:
		s.mu.Unlock()
		fail(w, http.StatusConflict, msgBusy)
		return
	case s.set == nil || s.set.byID[b.id] != b || sec == nil || sec.repo != b.repo || sec.set == nil || sec.set.byID[b.id] != b:
		s.mu.Unlock()
		fail(w, http.StatusConflict, msgChanged)
		return
	}
	sec.set = sec.set.with(nb)
	inGroup := sec.set.inGroup[nb.id]
	s.mergeLocked()
	// A challenge made before is of the picks before: whatever screens it is of, it is
	// dropped (design-web.md 3 章の 1).
	s.setSessionLocked(nil)
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, pickResponse{Screen: screenJSONOf(nb, inGroup)})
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

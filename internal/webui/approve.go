package webui

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
	"github.com/amasok/yugao/internal/webauthn"
)

// The approval (design.md 4.2・4.3, design-web.md 2・3 章, and openspec/changes/archive/2026-12-15-web-anywhere
// design.md 7 章): begin makes the chosen screens again, of every section they are in,
// compares them with what their ids are bound to, and makes the passkey's challenge, a
// part for each repository; finish checks the passkey's answer once, within ChallengeTTL,
// and approves each screen with its own repository's ApproveVerified on the server's
// context, then sends each repository approved. The words the page shows are
// text_approve.go's, in the server's language.

// session is one passkey's challenge: the screens it approves, and the repositories it
// keeps from being let go to make room (unpins).
type session struct {
	id      string
	input   app.ChallengeInput
	ch      []byte
	created time.Time
	items   []sessionItem
	unpins  []func()
	// group is the agent's group the session approves at groupRev, all its items or none
	// (#213), "" for screens each alone.
	group    string
	groupRev int
	// page is the page's id the session was begun on: only it finishes it (opened.go).
	page string
}

// unpin lets go of the session's repositories.
func (sess *session) unpin() {
	for _, u := range sess.unpins {
		u()
	}
}

type sessionItem struct {
	id      string // the screen's id
	scope   string // its section's ("" for the one repository's)
	repo    Repo   // the repository it is approved in
	change  string
	head    string
	kind    string
	preview readmodel.Screen
	// rev is the screen's picks' rev begin made it of: finish approves it only while the
	// screen in the list is still of it (design-web.md 3 章の 3).
	rev int
	// part is the challenge's part it is in, and given what the page was given of it: what
	// begin made again was the same.
	part  string
	given given
	// stale: finish found the screen gone from the list, or its picks changed.
	stale bool
}

type beginRequest struct {
	// Screens are the screens chosen, each with the rev of its picks the page drew.
	Screens []beginScreen `json:"screens"`
	// Group is the agent's group the screens are the approval of (#213, design-approve.md
	// 2.3), at the group's Rev the page drew: the screens are then exactly the items the
	// group's approval takes, none more and none less, else nothing is begun. "" for
	// screens each alone (none of which may wait in a group).
	Group string `json:"group,omitempty"`
	Rev   int    `json:"rev,omitempty"`
}

type beginScreen struct {
	ID  string `json:"id"`
	Rev int    `json:"rev"`
}

type beginItem struct {
	ID         string `json:"id"`
	Scope      string `json:"scope,omitempty"`
	Change     string `json:"change"`
	Head       string `json:"head"`
	Kind       string `json:"kind"`
	ApprovalFP string `json:"approval_fp"`
	// The review's kind and way of sending as the screen made again has them (review_pr
	// only; #168, openspec/changes/archive/2026-12-15-review-proposal-web-picks design.md 5.2): the dialog
	// before the check draws them from here, not from the page. Event is left out when it
	// is stacked on the pending review (the kind is picked on GitHub). Proposed names those
	// that are an agent's proposal ("event", "send_mode").
	Event    string   `json:"event,omitempty"`
	SendMode string   `json:"send_mode,omitempty"`
	Proposed []string `json:"proposed,omitempty"`
	// AsProposed is set when an APPROVE is sent as an agent proposed it, not picked by the
	// user (#303, openspec/changes/archive/2026-12-23-approve-proposal design.md 4 章); Reason is then the
	// agent's reason, on one line and cut, and ReasonBy its writer.
	AsProposed bool   `json:"as_proposed,omitempty"`
	Reason     string `json:"reason,omitempty"`
	ReasonBy   string `json:"reason_by,omitempty"`
	// What the screen made again with the picks sends (#168 design-web.md 3 章の 2・6 章):
	// the dialog draws these, never the page's own state. Method is merge_pr's; Draft and
	// Task (the Asana task's link at the body's end, nil without a link) publish_pr's;
	// Sends how many of the screen's rows are sent; Reviewers those asked.
	Rev       int      `json:"rev"`
	Method    string   `json:"method,omitempty"`
	Draft     *bool    `json:"draft,omitempty"`
	Task      *bool    `json:"task,omitempty"`
	Sends     int      `json:"sends"`
	Reviewers []string `json:"reviewers"`
	// Points are the screen's gist as the group's dialog lists it (#213 design-approve.md
	// 2.3): what each row sent says (a title, a reply's first line, a rewrite's title
	// before and after), safe and cut.
	Points []string `json:"points,omitempty"`
	// Cleanup are the steps of the cleanup after the merge chosen (merge_pr): what the
	// approval signs.
	Cleanup []readmodel.WebChoiceCleanup `json:"cleanup,omitempty"`
	// Stack is the merge of a GitHub stack's layers: those that go in, and those left.
	Stack *readmodel.WebStack `json:"stack,omitempty"`
	// Publish are the several layers published by one approval: Sends is then of all of them,
	// and Draft, Task and Reviewers are each layer's own.
	Publish *readmodel.WebPublishStack `json:"publish_stack,omitempty"`
}

// maxPoints and maxPointChars bound a screen's gist.
const (
	maxPoints     = 6
	maxPointChars = 120
)

// withPoints is it with the gist of the screen sc (made again, the picks put on it).
func (it beginItem) withPoints(lang i18n.Lang, sc readmodel.WebScreen) beginItem {
	add := func(s string) bool {
		if len(it.Points) == maxPoints {
			return false
		}
		it.Points = append(it.Points, textfit.Clip(textfit.OneLine(s), maxPointChars))
		return true
	}
	if l := sc.Link; l != nil {
		add(tPointPRTitle.F(lang, l.Title.String()))
	}
	if a := sc.Align; a != nil {
		add(tPointAlign.F(lang, a.From.String(), a.To.String()))
	}
	sends := sc.Sends
	if sc.Choices != nil && sc.Choices.Publish != nil {
		sends = nil // (the dialog lists its layers)
	}
	for _, sd := range sends {
		if sd.Selected != nil && !*sd.Selected {
			continue
		}
		p := sd.Label.String()
		switch {
		case sd.Edit != nil:
			e := sd.Edit
			if e.SetTitle && e.Before != nil && e.After != nil {
				p = tPointEditTitle.F(lang, p, e.Before.Title.String(), e.After.Title.String())
			}
			if e.SetBody {
				p = tPointEditBody.F(lang, p)
			}
		case sd.Text != nil && sd.Text.Title != "":
			p += ": " + sd.Text.Title.String()
		case sd.Text != nil:
			first, _, _ := strings.Cut(strings.TrimSpace(sd.Text.Body.String()), "\n")
			p += ": " + first
		}
		if !add(p) {
			break
		}
	}
	return it
}

// withReview is it with the review's kind and way of sending when preview is a review's.
func (it beginItem) withReview(preview readmodel.Screen) beginItem {
	pv, ok := preview.(readmodel.ReviewPreview)
	if !ok {
		return it
	}
	it.SendMode = pv.SendMode
	if !pv.IsPending() {
		it.Event = pv.Event
	}
	if v := pv.Proposal; v.Used() {
		if it.Event != "" && v.Event == it.Event && (it.Event != readmodel.ReviewApprove || pv.FromProposal) {
			it.Proposed = append(it.Proposed, "event")
		}
		if pv.AsProposed() {
			it.AsProposed, it.Reason, it.ReasonBy = true, textfit.Clip(v.ReasonToQuote(), maxPointChars), textfit.OneLine(v.By.String())
		}
		if v.SendMode != "" && v.SendMode == it.SendMode {
			it.Proposed = append(it.Proposed, "send_mode")
		}
	}
	return it
}

// unmarkPicked is it without the agent's marks on the values the user picked: a value
// the user picked is theirs, even when the same as the proposal's.
func (it beginItem) unmarkPicked(picks app.WebPicks) beginItem {
	picked := pickedOf(picks)
	it.Proposed = slices.DeleteFunc(slices.Clone(it.Proposed), func(p string) bool { return slices.Contains(picked, p) })
	if len(it.Proposed) == 0 {
		it.Proposed = nil
	}
	return it
}

// withSends is it with what the screen sc (made again, the picks put on it) sends.
func (it beginItem) withSends(sc readmodel.WebScreen) beginItem {
	it.Reviewers = []string{}
	if sc.Choices != nil && sc.Choices.Publish != nil {
		it.Publish = sc.Choices.Publish
		for _, part := range sc.Parts() {
			it.Sends += beginItem{}.withSends(part).Sends
		}
		return it
	}
	for _, sd := range sc.Sends {
		if sd.Selected == nil || *sd.Selected {
			it.Sends++
		}
		if sd.Method != "" && it.Method == "" {
			it.Method = sd.Method
		}
		if sd.Draft != nil && it.Draft == nil {
			it.Draft = new(*sd.Draft)
		}
		if sd.SendMode != "" && it.SendMode == "" {
			it.SendMode = sd.SendMode // respond_pr's (review_pr's is withReview's)
		}
		for _, r := range sd.Reviewers {
			if r.Selected {
				it.Reviewers = append(it.Reviewers, r.Name.String())
			}
		}
	}
	if c := sc.Choices; c != nil && c.Task != nil {
		it.Task = new(*c.Task)
	}
	if c := sc.Choices; c != nil {
		it.Stack = c.Stack
		for _, step := range c.Cleanup {
			if step.Selected {
				it.Cleanup = append(it.Cleanup, step)
			}
		}
	}
	return it
}

type excluded struct {
	ID      string `json:"id"`
	Message string `json:"message"`
}

type beginResponse struct {
	Session          string      `json:"session,omitempty"`
	Challenge        string      `json:"challenge,omitempty"`
	RPID             string      `json:"rp_id,omitempty"`
	AllowCredentials []string    `json:"allow_credentials,omitempty"`
	Items            []beginItem `json:"items"`
	Repos            int         `json:"repos,omitempty"` // how many repositories the items are of
	Merge            bool        `json:"merge,omitempty"`
	Excluded         []excluded  `json:"excluded"`
	Group            string      `json:"group,omitempty"` // the group approved, all or none
}

// setSession makes sess the one session (nil: none), letting go of the one before.
// s.mu is held.
func (s *Server) setSessionLocked(sess *session) {
	if s.session != nil && s.session != sess {
		s.session.unpin()
	}
	s.session = sess
}

func (s *Server) postBegin(w http.ResponseWriter, r *http.Request) {
	l := s.opt.Lang
	var req beginRequest
	if err := decode(w, r, &req); err != nil {
		fail(w, http.StatusBadRequest, tSockBadRequest.In(l))
		return
	}
	if len(req.Screens) == 0 || len(req.Screens) > app.MaxWebScreens {
		fail(w, http.StatusBadRequest, tScreensRange.F(l, app.MaxWebScreens))
		return
	}
	if req.Group != "" && (!review.ValidGroupID(req.Group) || req.Rev < 0 || len(req.Screens) > review.MaxGroupItems) {
		fail(w, http.StatusBadRequest, tSockBadRequest.In(l))
		return
	}
	// buildMu until the session is set (design-web.md 3 章の 4): no pick changes the
	// screens chosen meanwhile.
	s.buildMu.Lock()
	defer s.buildMu.Unlock()
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		fail(w, http.StatusConflict, msgBusy.In(l))
		return
	}
	set := s.set
	s.mu.Unlock()
	if set == nil {
		fail(w, http.StatusConflict, msgChanged.In(l))
		return
	}
	var chosen []*bound
	resp := beginResponse{Items: []beginItem{}, Excluded: []excluded{}}
	seenID, seenChange := map[string]bool{}, map[string]bool{}
	for _, sr := range req.Screens {
		id := sr.ID
		b, ok := set.byID[id]
		var change string
		if ok {
			change = strings.ToLower(scopeOf(b)) + "\x00" + b.in.Change
		}
		switch {
		case !ok:
			fail(w, http.StatusConflict, tScreenNotFound.In(l))
			return
		case req.Group != "" && set.inGroup[id] != req.Group:
			// A group's approval is of its items only (design-approve.md 2.3).
			fail(w, http.StatusBadRequest, msgGroupMixed.In(l))
			return
		case req.Group == "" && set.inGroup[id] != "":
			// A screen that waits in a group is approved with its group only (its
			// approval alone is refused: ErrInGroup).
			fail(w, http.StatusBadRequest, msgInGroup.In(l))
			return
		case seenID[id]:
			fail(w, http.StatusBadRequest, tSameTwice.In(l))
			return
		case seenChange[change]:
			fail(w, http.StatusBadRequest, tOnePerChange.In(l))
			return
		case b.rev != sr.Rev:
			// Its picks changed since the page drew it (another tab or process): the page
			// draws it again and the user looks it over (design-web.md 3 章の 2).
			seenID[id], seenChange[change] = true, true
			resp.Excluded = append(resp.Excluded, excluded{ID: id, Message: msgPicked.In(l)})
			continue
		case !b.approvable:
			fail(w, http.StatusBadRequest, msgNotWebable.In(l))
			return
		}
		seenID[id], seenChange[change] = true, true
		chosen = append(chosen, b)
	}
	var gv *groupView
	if req.Group != "" {
		resp.Group = req.Group
		if len(resp.Excluded) > 0 {
			// All or none: an item whose picks changed elsewhere stops the group's approval.
			writeJSON(w, http.StatusOK, resp)
			return
		}
		s.mu.Lock()
		gv = s.groupOfLocked(scopeOf(chosen[0]), req.Group)
		s.mu.Unlock()
		if gv == nil {
			fail(w, http.StatusConflict, msgGroupGone.In(l))
			return
		}
		for _, b := range chosen {
			if b.sec != gv.sec || b.repo != gv.repo {
				fail(w, http.StatusBadRequest, msgGroupMixed.In(l))
				return
			}
		}
	}
	if len(chosen) == 0 {
		writeJSON(w, http.StatusOK, resp) // nothing made again: the gap is not used
		return
	}
	// Only what this page was given whole, as it is now: one that was not stops them all.
	pageID, ok := s.checkOpened(w, r, chosen)
	if !ok {
		return
	}
	// Each begin makes its screens again and a challenge: once in RefreshGap, as the
	// refresh (a choice refused above is not counted, so that it can be fixed at once).
	s.mu.Lock()
	now := s.opt.Now()
	if tooSoon(s.lastBegin, now) {
		s.mu.Unlock()
		fail(w, http.StatusTooManyRequests, tBeginTooSoon.In(l))
		return
	}
	s.lastBegin = now
	s.mu.Unlock()
	if gv != nil {
		if status, msg := s.groupChosen(r.Context(), gv, req.Rev, chosen); status != 0 {
			if r.Context().Err() != nil {
				return
			}
			fail(w, status, msg)
			return
		}
	}
	// 1: each screen made again in its own repository and compared with what its id is
	// bound to.
	parts := map[string][]app.ChallengeItem{}
	var sitems []sessionItem
	repos := map[Repo]bool{}
	for _, b := range chosen {
		if gv != nil && b.in.Screen.Choices != nil && b.in.Screen.Choices.Stack != nil {
			// Its approval would refuse it, after the passkey's check.
			resp.Excluded = append(resp.Excluded, excluded{ID: b.id, Message: errWords(l, app.ErrStackAlone)})
			continue
		}
		if gv != nil && b.in.Screen.Choices != nil && b.in.Screen.Choices.Publish != nil && len(b.in.Screen.Choices.Publish.Layers) != 1 {
			resp.Excluded = append(resp.Excluded, excluded{ID: b.id, Message: errWords(l, app.ErrLayersAlone)})
			continue
		}
		again, nb, err := s.again(r.Context(), b)
		if r.Context().Err() != nil {
			return
		}
		if errors.Is(err, errClosed) {
			resp.Excluded = append(resp.Excluded, excluded{ID: b.id, Message: msgClosed.In(l)})
			continue
		}
		if err != nil {
			s.logT(tLogRemake, scopeOf(b), b.in.Head, err)
			resp.Excluded = append(resp.Excluded, excluded{ID: b.id, Message: msgChanged.In(l)})
			continue
		}
		if !nb.approvable || nb.fingerprint != b.fingerprint || nb.shown != b.shown || again.LastApproval != b.in.LastApproval {
			resp.Excluded = append(resp.Excluded, excluded{ID: b.id, Message: msgChanged.In(l)})
			continue
		}
		// The part is the section's scope (the registration's owner/name); the one
		// repository's is its store's. The screen's own repository must be it. (Preview is a
		// screen here: nb is approvable only when ApprovalDigests took it.)
		pr := again.Preview.ScreenRepo()
		part := scopeOf(b)
		if part == "" {
			part = pr
		}
		if pr == "" || !strings.EqualFold(part, pr) {
			resp.Excluded = append(resp.Excluded, excluded{ID: b.id, Message: msgChanged.In(l)})
			continue
		}
		parts[part] = append(parts[part], app.ChallengeItem{Change: again.Change, Kind: again.Kind, Fingerprint: nb.fingerprint})
		sitems = append(sitems, sessionItem{id: b.id, scope: scopeOf(b), repo: b.repo, change: again.Change, head: again.Head,
			kind: again.Kind, preview: again.Preview, rev: b.rev, part: part, given: givenOf(b)})
		resp.Items = append(resp.Items, beginItem{ID: b.id, Scope: scopeOf(b), Change: again.Change, Head: again.Head, Kind: again.Kind,
			ApprovalFP: nb.fingerprint[:fpLen], Rev: b.rev}.withReview(again.Preview).unmarkPicked(b.picks).withSends(again.Screen).
			withPoints(l, again.Screen))
		repos[b.repo] = true
		if again.Kind == readmodel.ScreenMerge {
			resp.Merge = true
		}
	}
	if gv != nil && len(resp.Excluded) > 0 {
		// All or none: an item that changed stops the group's approval.
		resp.Items, sitems = []beginItem{}, nil
	}
	if len(sitems) == 0 {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	resp.Repos = len(parts)
	creds, err := s.opt.Credentials.Load()
	if err != nil {
		s.logT(tLogCreds, err)
		fail(w, http.StatusInternalServerError, errWords(l, err))
		return
	}
	if len(creds) == 0 {
		fail(w, http.StatusConflict, errWords(l, app.ErrNoWebCredentials))
		return
	}
	in, err := s.opt.Prover.NewChallengeInput(parts)
	if err != nil {
		fail(w, http.StatusBadRequest, errWords(l, err))
		return
	}
	ch, err := in.Challenge()
	if err != nil {
		fail(w, http.StatusInternalServerError, errWords(l, err))
		return
	}
	sess := &session{id: random(32), input: in, ch: ch, created: s.opt.Now(), items: sitems, group: req.Group, groupRev: req.Rev,
		page: pageID}
	for repo := range repos {
		sess.unpins = append(sess.unpins, repo.Pin())
	}
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		sess.unpin()
		fail(w, http.StatusConflict, msgBusy.In(l))
		return
	}
	s.setSessionLocked(sess) // one at a time: an earlier challenge is dropped
	s.mu.Unlock()
	enc := base64.RawURLEncoding.EncodeToString
	resp.Session, resp.Challenge, resp.RPID = sess.id, enc(ch), "localhost"
	for _, c := range creds {
		resp.AllowCredentials = append(resp.AllowCredentials, enc(c.ID))
	}
	writeJSON(w, http.StatusOK, resp)
}

// errClosed is a screen whose section's repository was let go.
var errClosed = errors.New("webui: the section was closed")

// again makes b's screen again in its repository, and binds it.
func (s *Server) again(ctx context.Context, b *bound) (app.WebScreenIn, *bound, error) {
	s.mu.Lock()
	live := b.repo != nil && (b.sec == nil || b.sec.repo == b.repo)
	s.mu.Unlock()
	if !live {
		return app.WebScreenIn{}, nil, errClosed
	}
	release, ok := b.repo.Use()
	if !ok {
		return app.WebScreenIn{}, nil, errClosed
	}
	defer release()
	pub := b.repo.Publisher()
	// The screen as Prepare* makes it now, with the user's picks put on it again
	// (design-web.md 3 章の 2): it is the same as b only while neither moved.
	again, err := pub.WebScreenAgain(ctx, web, b.in.Change, b.in.Kind, b.picks)
	if err != nil {
		return again, nil, err
	}
	s.logUnread(again)
	nb, err := s.bind(ctx, pub, again)
	return again, nb, err
}

// scopeOf is the scope of b's section ("" for the one repository's).
func scopeOf(b *bound) string {
	if b.sec == nil {
		return ""
	}
	return b.sec.scope
}

type cancelRequest struct {
	Session string `json:"session"`
}

// postCancel drops the session the page gave up (its confirmation or Touch ID cancelled)
// and lets the begin's gap go, so that pressing again at once is not refused (issue #83).
// The gap is let go at most once in RefreshGap: begins stay at most two in it. The answer
// is the same whatever the session was.
func (s *Server) postCancel(w http.ResponseWriter, r *http.Request) {
	var req cancelRequest
	if err := decode(w, r, &req); err != nil {
		fail(w, http.StatusBadRequest, tSockBadRequest.In(s.opt.Lang))
		return
	}
	s.mu.Lock()
	if sess := s.session; sess != nil && !s.busy && equal(req.Session, sess.id) {
		s.setSessionLocked(nil)
		if now := s.opt.Now(); !tooSoon(s.lastFreed, now) {
			s.lastBegin, s.lastFreed = time.Time{}, now
		}
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, struct{}{})
}

type finishRequest struct {
	Session           string `json:"session"`
	CredentialID      string `json:"credential_id"`
	ClientDataJSON    string `json:"client_data_json"`
	AuthenticatorData string `json:"authenticator_data"`
	Signature         string `json:"signature"`
}

// result is one screen's outcome.
type result struct {
	ID        string `json:"id"`
	Scope     string `json:"scope,omitempty"`
	Head      string `json:"head"`
	Kind      string `json:"kind"`
	Approved  bool   `json:"approved"`
	SentState string `json:"sent_state,omitempty"` // sent, queued, stopped
	Message   string `json:"message"`
	// Cleanup is how the cleanup after a merge went (merge_pr, "" for none).
	Cleanup string `json:"cleanup,omitempty"`
	// Waiting: GitHub is at the merge of a stack still; the page reads the results again
	// until it ended (follow).
	Waiting bool `json:"waiting,omitempty"`
}

// outcome is a session's results, filled on the server's context. Once done is closed,
// results is under the server's mu: a merge followed changes it (tell).
type outcome struct {
	done    chan struct{}
	results []result
}

type resultsResponse struct {
	Done    bool     `json:"done"`
	Results []result `json:"results"`
}

func (s *Server) postFinish(w http.ResponseWriter, r *http.Request) {
	l := s.opt.Lang
	var req finishRequest
	if err := decode(w, r, &req); err != nil {
		fail(w, http.StatusBadRequest, tSockBadRequest.In(l))
		return
	}
	// buildMu until busy (design-web.md 3 章の 4): no pick runs between the check of the
	// screens' revs below and the approval being busy.
	s.buildMu.Lock()
	buildHeld := true
	defer func() {
		if buildHeld {
			s.buildMu.Unlock()
		}
	}()
	// The challenge is used once, whatever comes of it.
	s.mu.Lock()
	sess := s.session
	if sess == nil || !equal(req.Session, sess.id) {
		s.mu.Unlock()
		fail(w, http.StatusBadRequest, msgNoSession.In(l))
		return
	}
	s.session = nil // its pins are let go below, or when its approval ends
	if s.busy {
		s.mu.Unlock()
		sess.unpin()
		fail(w, http.StatusConflict, msgBusy.In(l))
		return
	}
	if age := s.opt.Now().Sub(sess.created); age < 0 || age > ChallengeTTL {
		s.mu.Unlock()
		sess.unpin()
		fail(w, http.StatusBadRequest, msgNoSession.In(l))
		return
	}
	// Only the page that began it finishes it, with what it was given (opened.go).
	seen, ids, heads := s.seenLocked(r, sess)
	if len(ids) > 0 {
		s.mu.Unlock()
		sess.unpin()
		s.failNotOpened(w, ids, heads)
		return
	}
	// Each screen is approved only while the list still has it with the picks begin made it
	// of (design-web.md 3 章の 3): not after a refresh, an approval or a pick.
	for i := range sess.items {
		it := &sess.items[i]
		cur := (*bound)(nil)
		if s.set != nil {
			cur = s.set.byID[it.id]
		}
		switch {
		case cur == nil && (it.repo == nil || it.repo.Closed()):
			// Its section was closed: approveOne says so (msgClosed), approving nothing.
		case cur == nil, cur.rev != it.rev, cur.repo != it.repo:
			it.stale = true
		}
	}
	s.busy = true
	s.mu.Unlock()
	s.buildMu.Unlock()
	buildHeld = false
	release := func() {
		sess.unpin()
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
	}
	in, err := assertion(req, sess.ch)
	if err != nil {
		release()
		s.logT(tLogAssertion, err)
		fail(w, http.StatusBadRequest, msgBadProof.In(l))
		return
	}
	creds, err := s.opt.Credentials.Load()
	if err != nil {
		release()
		s.logT(tLogCreds, err)
		fail(w, http.StatusBadRequest, msgBadProof.In(l))
		return
	}
	res, err := webauthn.VerifyAssertion(s.webauthnConfig(), creds, in)
	if err != nil {
		release()
		s.logT(tLogBadProof, err)
		if errors.Is(err, webauthn.ErrSignCount) {
			fail(w, http.StatusBadRequest, msgCopiedKey.In(l))
			return
		}
		fail(w, http.StatusBadRequest, msgBadProof.In(l))
		return
	}
	proof, err := s.opt.Prover.NewWebProof(res, sess.input, seen)
	if err != nil {
		release()
		s.logT(tLogProof, err)
		if errors.Is(err, webauthn.ErrSignCount) {
			fail(w, http.StatusBadRequest, msgCopiedKey.In(l))
			return
		}
		fail(w, http.StatusBadRequest, msgBadProof.In(l))
		return
	}
	out := &outcome{done: make(chan struct{})}
	s.mu.Lock()
	if s.results == nil { // stopped meanwhile
		s.mu.Unlock()
		release()
		fail(w, http.StatusServiceUnavailable, tStopped.In(l))
		return
	}
	s.results[sess.id] = out
	s.resultOrder = append(s.resultOrder, sess.id)
	if len(s.resultOrder) > maxResults {
		delete(s.results, s.resultOrder[0])
		s.resultOrder = s.resultOrder[1:]
	}
	s.work.Add(1) // under mu: the stop waits for it once it has dropped results
	s.mu.Unlock()
	// The server's context: closing the browser does not stop an approval or a send.
	// The answer (out.done) comes after release (#405): whoever has it finds the
	// repositories let go and the server no longer busy.
	go func() {
		defer s.work.Done()
		defer close(out.done)
		defer release()
		s.approve(s.ctx, sess, proof, out)
	}()
	select {
	case <-out.done:
		writeJSON(w, http.StatusOK, resultsResponse{Done: true, Results: s.resultsOf(out)})
	case <-r.Context().Done():
	}
}

// assertion is the request's answer, decoded, for the challenge ch.
func assertion(req finishRequest, ch []byte) (webauthn.AssertionInput, error) {
	dec := base64.RawURLEncoding.DecodeString
	in := webauthn.AssertionInput{Challenge: ch}
	var err error
	if in.CredentialID, err = dec(req.CredentialID); err != nil {
		return in, err
	}
	if in.ClientDataJSON, err = dec(req.ClientDataJSON); err != nil {
		return in, err
	}
	if in.AuthenticatorData, err = dec(req.AuthenticatorData); err != nil {
		return in, err
	}
	if in.Signature, err = dec(req.Signature); err != nil {
		return in, err
	}
	return in, nil
}

// approve approves each screen of sess with proof in its own repository, one transaction
// each (one refused, the others go on: design.md 8 章の 5; a screen whose repository was
// let go meanwhile is "closed"), then sends each repository approved. The results go to
// out; the caller closes out.done.
func (s *Server) approve(ctx context.Context, sess *session, proof *app.WebProof, out *outcome) {
	if sess.group != "" {
		out.results = s.approveGroup(ctx, sess, proof)
		return
	}
	var results []result
	var sendOrder []Repo
	approved := map[Repo][]int{}
	linked := map[int]sessionItem{} // link_pr's approved: synced, not sent
	l := s.opt.Lang
	for _, it := range sess.items {
		rs := result{ID: it.id, Scope: it.scope, Head: it.head, Kind: it.kind}
		if it.stale {
			rs.Message = tNotApproved.F(l, msgChanged.In(l))
		} else if err := s.approveOne(ctx, it, proof); err != nil {
			s.logT(tLogNotApproved, it.scope, it.head, err)
			rs.Message = tNotApproved.F(l, approveWords(l, err))
			if errors.Is(err, errClosed) {
				rs.Message = msgClosed.In(l)
			}
		} else if it.kind == readmodel.ScreenLink {
			rs.Approved = true
			linked[len(results)] = it
		} else if it.kind == readmodel.ScreenAlignBase {
			// Nothing was queued (#367): the base was taken, and the TUI syncs.
			rs.Approved, rs.Message = true, tAligned.In(l)
		} else {
			rs.Approved = true
			if approved[it.repo] == nil {
				sendOrder = append(sendOrder, it.repo)
			}
			approved[it.repo] = append(approved[it.repo], len(results))
		}
		results = append(results, rs)
	}
	// What the browser showed is stale now.
	s.stale()
	for i, it := range linked {
		results[i].Message = s.syncLinked(ctx, it)
	}
	waits := map[Repo][]int{}
	for _, repo := range sendOrder {
		waits[repo] = s.sendAndClean(ctx, repo, sess.items, approved[repo], results)
	}
	out.results = results
	for _, repo := range sendOrder {
		if len(waits[repo]) > 0 {
			s.follow(ctx, repo, sess.items, waits[repo], out)
		}
	}
}

// approveOne approves it in its repository, unless the repository is being let go.
func (s *Server) approveOne(ctx context.Context, it sessionItem, proof *app.WebProof) error {
	if it.repo == nil {
		return errClosed
	}
	release, ok := it.repo.Use()
	if !ok {
		return errClosed
	}
	defer release()
	_, err := it.repo.Publisher().ApproveVerified(ctx, web, it.preview, proof)
	return err
}

// syncLinked syncs the change of link_pr it right after it was linked (design.md 5.4): how
// it went, in words. The link stays whatever comes of the sync.
func (s *Server) syncLinked(ctx context.Context, it sessionItem) string {
	l := s.opt.Lang
	if it.repo == nil {
		return tLinkedClosed.In(l)
	}
	release, ok := it.repo.Use()
	if !ok {
		return tLinkedClosed.In(l)
	}
	defer release()
	if _, err := it.repo.Publisher().SyncLinked(ctx, web, it.change); err != nil {
		s.logT(tLogLinkedSync, it.scope, it.head, err)
		var ls *app.LinkedSyncError
		if errors.As(err, &ls) {
			return tLinkedSyncFailed.F(l, errWords(l, ls.Err))
		}
		return tLinkedNotSynced.F(l, errWords(l, err))
	}
	return tLinkedSynced.In(l)
}

// sentWords is how a send went for a change ("": none in particular), in words.
type sentWords func(change string) (state, msg string)

// send sends what is queued in repo: what it did, and how it went.
func (s *Server) send(ctx context.Context, repo Repo) (res readmodel.SendResult, of sentWords) {
	l := s.opt.Lang
	queued := func(msg string) sentWords { return func(string) (string, string) { return "queued", msg } }
	release, ok := repo.Use()
	if !ok {
		return res, queued(tQueuedClosed.In(l))
	}
	defer release()
	var err error
	res, err = repo.Publisher().Send(ctx)
	if res.RevokeFailed > 0 {
		s.logf("%s", tLogRevoke.N(s.opt.Lang, res.RevokeFailed, res.RevokeFailed))
	}
	if res.RevokesNearFull {
		s.logf("%s", tLogRevokesFull.In(s.opt.Lang))
	}
	switch {
	case errors.Is(err, app.ErrSendBusy) || (err == nil && res.Busy):
		return res, queued(tSendBusy.In(l))
	case err != nil:
		s.logT(tLogSend, err)
		return res, queued(tQueuedFailed.F(l, errWords(l, err)))
	}
	return res, func(change string) (string, string) { return wentWords(l, res, change) }
}

// wentWords is how the send res went for change, in words: of a layer of a publishing that
// stopped, why, and, with only its stack left, that it is decided in the TUI, unless the next
// send goes on with it; of another, what came of the rest.
func wentWords(l i18n.Lang, res readmodel.SendResult, change string) (state, msg string) {
	rest := res
	rest.Published = slices.Clone(res.Published)
	for _, left := range res.StackLeft {
		of := func(x readmodel.PublishMade) bool { return slices.Contains(left.Changes, x.ChangeID) }
		if slices.Contains(left.Changes, change) {
			mine := res
			mine.Published = slices.DeleteFunc(slices.Clone(res.Published), func(x readmodel.PublishMade) bool { return !of(x) })
			switch {
			case len(mine.Published) == 0:
				return "stopped", tSendStopped.F(l, termsafe.String(left.Why))
			case left.Pending, left.Making:
				return "stopped", tSentSomePRs.F(l, madeNumbers(mine), termsafe.String(left.Why))
			case left.Unasked:
				return "stopped", tSentStackLeftAsk.F(l, madeNumbers(mine), termsafe.String(left.Why))
			}
			return "stopped", tSentStackLeft.F(l, madeNumbers(mine), termsafe.String(left.Why))
		}
		for _, x := range res.Published {
			if of(x) && x.Number == res.PRNumber {
				rest.PRNumber = 0 // (not this change's)
			}
		}
		rest.Published = slices.DeleteFunc(rest.Published, of)
	}
	if len(res.StackLeft) > 0 {
		rest.Stopped = res.StoppedElse
	}
	switch res := rest; {
	case res.Stopped != "" && len(res.Published) > 0:
		return "stopped", tSentSomePRs.F(l, madeNumbers(res), termsafe.String(res.Stopped))
	case res.Stopped != "":
		return "stopped", tSendStopped.F(l, termsafe.String(res.Stopped))
	case len(res.Published) > 0 && res.InStack > 0:
		return "sent", tSentPRsStacked.F(l, madeNumbers(res))
	case len(res.Published) > 0:
		return "sent", tSentPRs.F(l, madeNumbers(res))
	case res.PRNumber > 0:
		return "sent", tSentPR.F(l, res.PRNumber)
	}
	return "sent", tSent.In(l)
}

// madeNumbers are the pull requests a send of several layers made, from the bottom.
func madeNumbers(res readmodel.SendResult) string {
	var out []string
	for _, x := range res.Published {
		out = append(out, "#"+strconv.Itoa(x.Number))
	}
	return strings.Join(out, ", ")
}

// approveWords is why a screen was not approved, in the page's words in l.
func approveWords(l i18n.Lang, err error) string {
	switch {
	case errors.Is(err, app.ErrChanged):
		return msgChanged.In(l)
	case errors.Is(err, app.ErrNotSeen):
		return msgNotGiven.In(l)
	case errors.Is(err, app.ErrNotInChallenge), errors.Is(err, app.ErrWebProof):
		return msgBadProof.In(l)
	case errors.Is(err, review.ErrInGroup):
		// Its group named: the screen waits in it (#213 design-approve.md 4 章).
		return msgInGroup.In(l) + " (" + errWords(l, err) + ")"
	case errors.Is(err, review.ErrGroupChanged):
		return msgGroupChanged.In(l)
	}
	return errWords(l, err)
}

func (s *Server) getResults(w http.ResponseWriter, id string) {
	s.mu.Lock()
	out := s.results[id]
	s.mu.Unlock()
	if out == nil || id == "" {
		fail(w, http.StatusNotFound, tNoResult.In(s.opt.Lang))
		return
	}
	select {
	case <-out.done:
		writeJSON(w, http.StatusOK, resultsResponse{Done: true, Results: s.resultsOf(out)})
	default:
		writeJSON(w, http.StatusOK, resultsResponse{Done: false, Results: []result{}})
	}
}

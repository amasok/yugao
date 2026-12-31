package webui

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// web is the browser's user: the only writer this package uses.
var web = actor.UserWeb

// screenSet is the list the browser was shown, kept in memory: one section's, or every
// open section's together (Server.set, what begin looks the screens' ids up in).
type screenSet struct {
	readAt      time.Time
	repo        string
	order       []*bound
	byID        map[string]*bound
	notYourTurn []string
	more        int
	// groups are the agents' groups of approvals of the set's sections (#213), and
	// inGroup the screens (their ids) that wait in one: their group's id. A screen that
	// waits is approved only with its group.
	groups  []*groupView
	inGroup map[string]string
}

// bound is one screen as shown, with what its id is bound to (design.md 4.1): the whole
// fingerprint of its approval, the SHA-256 of the JSON shown, and the change's latest
// approval; and the section and repository it was made of.
type bound struct {
	id          string
	sec         *section
	repo        Repo
	in          app.WebScreenIn
	fingerprint string
	shown       [32]byte
	approvable  bool
	whyNotWeb   []string
	// The browser's picks (#168, openspec/changes/archive/2026-12-15-review-proposal-web-picks design-web.md 3
	// 章): base is the screen as it was made (before any pick), picks what the user picked
	// on it, rev how many times they were changed. in, fingerprint and shown are of base
	// with picks put on it. A bound is never changed: a pick makes a new one (rev+1).
	base  app.WebScreenIn
	picks app.WebPicks
	rev   int
}

// screenJSON is one screen in GET /api/screens.
type screenJSON struct {
	ID            string   `json:"id"`
	Scope         string   `json:"scope,omitempty"`
	Change        string   `json:"change"`
	Head          string   `json:"head"`
	Rev           int      `json:"rev"`
	ApprovalFP    string   `json:"approval_fp,omitempty"`
	WebApprovable bool     `json:"web_approvable"`
	WhyNotWeb     []string `json:"why_not_web,omitempty"`
	// Picked names the values the user picked (not the screen's first ones): "event",
	// "send_mode". An agent's proposal is not marked on them.
	Picked []string `json:"picked,omitempty"`
	// AsProposed is beginItem's: an APPROVE as an agent proposed it. SettingUnused is why the
	// user's setting approve_proposal is not used though it is set ("" otherwise). Neither is
	// in Screen, which an agent reads too.
	AsProposed    bool   `json:"as_proposed,omitempty"`
	SettingUnused string `json:"setting_unused,omitempty"`
	// GroupID is the agent's group the screen waits in (#213): it is approved only with
	// the group, not chosen alone.
	GroupID string `json:"group_id,omitempty"`
	// Lane is the lane the screen shows (#221, review.ItemLane): its group's when it waits
	// in one, else its change's ("" for none). The page narrows by it.
	Lane   string              `json:"lane"`
	Screen readmodel.WebScreen `json:"screen"`
}

type screensJSON struct {
	// Lang is the server's language ("ja" or "en"): the page picks its words by it
	// (openspec/changes/archive/2026-12-20-i18n/design.md 4.5).
	Lang        string        `json:"lang"`
	ReadAt      time.Time     `json:"read_at"`
	Repo        string        `json:"repo"`
	Cross       bool          `json:"cross"`
	Screens     []screenJSON  `json:"screens"`
	Groups      []groupJSON   `json:"groups"`
	NotYourTurn []string      `json:"not_your_turn"`
	More        int           `json:"more,omitempty"`
	Sections    []sectionJSON `json:"sections"`
	Unscoped    int           `json:"unscoped,omitempty"`
	Note        string        `json:"note,omitempty"`
}

// fpLen is how much of a fingerprint the browser is shown.
const fpLen = 12

func (s *Server) getScreens(w http.ResponseWriter, r *http.Request) {
	l := s.opt.Lang
	if err := s.ensureSections(r.Context()); err != nil {
		s.logT(tLogList, err)
		fail(w, http.StatusInternalServerError, tListUnread.In(l))
		return
	}
	// The groups are read again at every read of the list (the store and git only, never
	// GitHub): the TUI or an approval may have changed them since the screens were made.
	s.regroupOpen(r.Context())
	set, err := s.build(r.Context(), false)
	if err != nil {
		s.logT(tLogMake, err)
		fail(w, http.StatusInternalServerError, tCannotMakeWhy.F(l, errWords(l, err)))
		return
	}
	writeJSON(w, http.StatusOK, s.screensJSON(set))
}

func (s *Server) postRefresh(w http.ResponseWriter, r *http.Request) {
	l := s.opt.Lang
	var body struct{}
	if err := decode(w, r, &body); err != nil {
		fail(w, http.StatusBadRequest, tSockBadRequest.In(l))
		return
	}
	s.mu.Lock()
	now := s.opt.Now()
	if tooSoon(s.lastRefresh, now) {
		s.mu.Unlock()
		fail(w, http.StatusTooManyRequests, tRefreshTooSoon.In(l))
		return
	}
	s.lastRefresh = now
	// The screens are made again (new ids, the picks back to the first values): a
	// challenge of the screens before is dropped (design-web.md 3 章).
	s.setSessionLocked(nil)
	s.mu.Unlock()
	if s.cross {
		// The closed sections' counts read again (design.md 6.1).
		if err := s.readSections(r.Context()); err != nil {
			s.logT(tLogList, err)
			fail(w, http.StatusInternalServerError, tListUnread.In(l))
			return
		}
	}
	set, err := s.build(r.Context(), true)
	if err != nil {
		s.logT(tLogMake, err)
		fail(w, http.StatusInternalServerError, tCannotMakeWhy.F(l, errWords(l, err)))
		return
	}
	writeJSON(w, http.StatusOK, s.screensJSON(set))
}

// build makes the screens of the open sections (the TUI's Prepare*, as user:web) and binds
// each: all of them again, or only those not made yet. It is the open sections' screens
// together.
func (s *Server) build(ctx context.Context, all bool) (*screenSet, error) {
	s.buildMu.Lock()
	defer s.buildMu.Unlock()
	type todo struct {
		sec  *section
		repo Repo
	}
	s.mu.Lock()
	var work []todo
	for _, sec := range s.sections {
		if sec.open() && (all || sec.set == nil) {
			work = append(work, todo{sec, sec.repo})
		}
	}
	s.mu.Unlock()
	wait := app.ShareWebWait(ctx) // (GitHub is the same for all of them)
	for _, t := range work {
		set, err := s.buildSection(wait, t.repo, t.sec)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if !s.cross {
				return nil, err
			}
			// One section that does not make its screens does not stop the others.
			s.logT(tLogMakeSection, t.sec.scope, err)
			s.mu.Lock()
			if t.sec.repo == t.repo {
				t.sec.status, t.sec.reason = readmodel.CrossUnreadable, tCannotMake.In(s.opt.Lang)
				t.sec.repo, t.sec.set = nil, nil
			}
			s.mu.Unlock()
			t.repo.Release("")
			continue
		}
		s.mu.Lock()
		if t.sec.repo == t.repo && set != nil {
			t.sec.set = set
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropClosedLocked()
	return s.set, nil
}

// logUnread logs what kept the stack of in, a screen just read, from being read, whether it
// opens without it (one layer) or not (several).
func (s *Server) logUnread(in app.WebScreenIn) {
	why := in.StackUnread
	if pv, ok := in.Preview.(readmodel.PublishPreview); ok && pv.Stack != nil && pv.Stack.Unread != "" {
		why = pv.Stack.Unread
	}
	if why != "" {
		s.logT(tLogStackUnread, why)
	}
}

// buildSection makes one section's screens (nil when its repository is being let go).
func (s *Server) buildSection(ctx context.Context, repo Repo, sec *section) (*screenSet, error) {
	release, ok := repo.Use()
	if !ok {
		return nil, nil
	}
	defer release()
	pub := repo.Publisher()
	all, err := pub.WebScreens(ctx, web)
	if err != nil {
		return nil, err
	}
	set := &screenSet{readAt: s.opt.Now().UTC(), byID: map[string]*bound{}, notYourTurn: all.NotYourTurn, more: all.More}
	if set.notYourTurn == nil {
		set.notYourTurn = []string{}
	}
	late := map[termsafe.Text]bool{} // the causes logged: those after the first late one often share its
	for _, in := range all.Screens {
		s.logUnread(in)
		if why := app.ForLog(s.opt.Lang, in.Late); why != "" && in.StackUnread == "" && !late[why] {
			late[why] = true
			s.logT(tLogLate, sec.scope, in.Head, why)
		}
		b, err := s.bind(ctx, pub, in)
		if err != nil {
			return nil, err
		}
		b.id, b.sec, b.repo, b.base = random(16), sec, repo, in
		set.order = append(set.order, b)
		set.byID[b.id] = b
		if set.repo == "" && b.in.Screen.Repo != "" {
			set.repo = b.in.Screen.Repo.String()
		}
	}
	if err := s.groupsOf(ctx, repo, sec, set); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// The screens stand without their groups: one that waits in a group is still
		// refused alone by its approval (ErrInGroup).
		s.logT(tLogGroups, err)
	}
	return set, nil
}

// mergeLocked makes Server.set of the open sections' screens, in the sections' order. s.mu
// is held.
func (s *Server) mergeLocked() {
	m := &screenSet{byID: map[string]*bound{}, notYourTurn: []string{}, inGroup: map[string]string{}}
	for _, sec := range s.sections {
		if !sec.open() || sec.set == nil {
			continue
		}
		if sec.set.readAt.After(m.readAt) {
			m.readAt = sec.set.readAt
		}
		if m.repo == "" {
			m.repo = sec.set.repo
		}
		m.order = append(m.order, sec.set.order...)
		for id, b := range sec.set.byID {
			m.byID[id] = b
		}
		m.notYourTurn = append(m.notYourTurn, sec.set.notYourTurn...)
		m.more += sec.set.more
		m.groups = append(m.groups, sec.set.groups...)
		for id, g := range sec.set.inGroup {
			m.inGroup[id] = g
		}
	}
	if m.readAt.IsZero() {
		m.readAt = s.opt.Now().UTC()
	}
	if s.cross {
		m.repo = ""
	}
	s.set = m
}

// stale drops every section's screens: they are made again at the next read.
func (s *Server) stale() {
	s.mu.Lock()
	for _, sec := range s.sections {
		sec.set = nil
	}
	s.mergeLocked()
	s.mu.Unlock()
}

// bind is in with what it is bound to, and whether the browser may approve it.
func (s *Server) bind(ctx context.Context, pub Publisher, in app.WebScreenIn) (*bound, error) {
	b := &bound{in: in}
	sc := in.Screen
	if in.Kind == readmodel.ScreenEdit && sc.GitHub != nil {
		// A rewrite's screen reads GitHub each time it is made: when it was read is another
		// each time, with nothing changed (#357). All the rest is compared.
		gh := *sc.GitHub
		gh.ReadAt = nil
		sc.GitHub = &gh
	}
	shown, err := json.Marshal(sc)
	if err != nil {
		return nil, err
	}
	b.shown = sha256.Sum256(shown)
	b.whyNotWeb = whyNotWeb(s.opt.Lang, in)
	if in.Preview != nil && len(b.whyNotWeb) == 0 {
		item, err := pub.ApprovalDigests(ctx, web, in.Preview)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			b.whyNotWeb = []string{tWhyNoDigest.F(s.opt.Lang, errWords(s.opt.Lang, err))}
		} else {
			b.fingerprint = item.Fingerprint
		}
	}
	b.approvable = in.Preview != nil && len(b.whyNotWeb) == 0 && b.fingerprint != ""
	return b, nil
}

// whyNotWeb is why the browser may not approve a screen that opens (design.md 6.2): what
// it would sign is not all shown. The TUI approves those. The words are in l.
func whyNotWeb(l i18n.Lang, in app.WebScreenIn) []string {
	sc := in.Screen
	if !sc.Opens {
		return nil // why_not says it
	}
	var why []string
	add := func(t i18n.Text) {
		if s := t.In(l); !slices.Contains(why, s) {
			why = append(why, s)
		}
	}
	for _, part := range sc.Parts() {
		partNotWeb(part, add)
	}
	layers := sc.Choices != nil && (sc.Choices.Stack != nil || sc.Choices.Publish != nil) // (whichever layer it is of)
	if in.SignatureHeld && (layers || sc.Reapprove != nil && *sc.Reapprove) {
		add(tWhyReapprove)
	}
	if len(why) > 0 {
		add(tWhyUseTUI)
	}
	return why
}

// partNotWeb adds why the content of sc, the screen or one of its layers, is not all shown.
func partNotWeb(sc readmodel.WebScreen, add func(i18n.Text)) {
	if sc.HiddenItems != nil && *sc.HiddenItems > 0 {
		add(tWhyHidden)
	}
	cut, omitted := false, false
	for _, sd := range sc.Sends {
		if sd.Text != nil && sd.Text.Truncated {
			cut = true
		}
		if e := sd.Edit; e != nil {
			if (e.Before != nil && e.Before.Truncated) || (e.After != nil && e.After.Truncated) {
				cut = true
			}
		}
	}
	if g := sc.GitHub; g != nil && g.BodyDiffCut {
		add(tWhyDiffCut)
	}
	for _, sd := range sc.Sends {
		if sd.Text != nil && sd.Text.BodyOmitted {
			omitted = true
		}
	}
	if cut {
		add(tWhyTruncated)
	}
	if omitted {
		add(tWhyOmitted)
	}
	if sc.MoreItems > 0 {
		add(tWhyMoreItems)
	}
	if p := sc.Push; p != nil {
		if p.MoreCommits > 0 {
			add(tWhyMoreCommits)
		}
		if p.MorePushRuns > 0 {
			add(tWhyMorePushRuns)
		}
		// The TUI's mark (⚠ リポジトリの中): in the repository, and not one of the usual
		// settings every repository has. Its value is not shown to check.
		for _, pr := range p.PushRuns {
			if pr.InRepo && !pr.Usual {
				add(tWhyInRepoRuns)
				break
			}
		}
	}
}

// screensJSON is GET /api/screens's answer: set's screens and the sections.
func (s *Server) screensJSON(set *screenSet) screensJSON {
	s.mu.Lock()
	defer s.mu.Unlock()
	if set == nil {
		set = s.set
	}
	out := screensJSON{Lang: s.opt.Lang.String(), ReadAt: set.readAt, Repo: set.repo, Cross: s.cross, Screens: []screenJSON{},
		Groups: []groupJSON{}, NotYourTurn: set.notYourTurn, More: set.more, Sections: []sectionJSON{}, Unscoped: s.unscoped,
		Note: s.note}
	for _, b := range set.order {
		out.Screens = append(out.Screens, screenJSONOf(b, set))
	}
	for _, g := range set.groups {
		out.Groups = append(out.Groups, groupJSONOf(s.opt.Lang, g, set))
	}
	if s.cross {
		for _, sec := range s.sections {
			out.Sections = append(out.Sections, sectionJSON{Scope: sec.scope, Status: sec.status, Reason: sec.reason,
				Approvals: sec.approvals, Open: sec.open()})
		}
	}
	return out
}

// screenJSONOf is b as the browser is shown it. b is never changed (a pick makes a new
// bound), and its section's scope is set once.
// set is the set b is in: the group it waits in ("" for none) and that group's lane.
func screenJSONOf(b *bound, set *screenSet) screenJSON {
	groupID := set.inGroup[b.id]
	sj := screenJSON{ID: b.id, Change: b.in.Change, Head: b.in.Head, Rev: b.rev, WebApprovable: b.approvable,
		WhyNotWeb: b.whyNotWeb, Screen: b.in.Screen, Picked: pickedOf(b.picks), GroupID: groupID,
		Lane: string(review.ItemLane(set.groupLane(groupID), groupID != "", b.in.Lane))}
	if pv, ok := b.in.Preview.(readmodel.ReviewPreview); ok {
		sj.AsProposed, sj.SettingUnused = pv.AsProposed(), pv.ApproveProposalRefused
	}
	if b.sec != nil {
		sj.Scope = b.sec.scope
	}
	if len(b.fingerprint) >= fpLen {
		sj.ApprovalFP = b.fingerprint[:fpLen]
	}
	return sj
}

// groupLane is the lane of the set's group id ("" for none or no such group).
func (set *screenSet) groupLane(id string) review.Lane {
	if id == "" {
		return ""
	}
	for _, g := range set.groups {
		if g.g.ID == id {
			return review.LaneOf(g.g.Lane)
		}
	}
	return ""
}

// pickedOf names the values of picks an agent's proposal may have made: those the user
// picked win over it, and are not marked as the agent's.
func pickedOf(picks app.WebPicks) []string {
	var out []string
	if picks.Event != "" {
		out = append(out, "event")
	}
	if picks.SendMode != "" {
		out = append(out, "send_mode")
	}
	return out
}

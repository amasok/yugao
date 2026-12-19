package webui

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// An agent's groups of approvals in the browser (#213, openspec/changes/archive/2026-12-19-approval-groups
// design-ui.md 2 章, design-approve.md 2.3・3 章): each section shows its groups first,
// their items' screens out of the list of screens to choose (a screen that waits in a
// group is approved with its group only). POST /api/groups/exclude excludes or restores an
// item (and those of its label) and POST /api/groups/discard discards a group: both pass
// the server's guards (gate), ask for no passkey (they send nothing, only narrow what is
// approved), compare the group's rev, and drop the challenge in progress. Approving a
// group is the approval's begin with group and rev (approve.go).

// GroupKeeper is what the server runs on of *app.Groups: the groups read, an item
// excluded or restored, a group discarded, as user:web.
type GroupKeeper interface {
	Listed(ctx context.Context) ([]readmodel.GroupScreen, error)
	Screen(ctx context.Context, id string) (readmodel.GroupScreen, error)
	Exclude(ctx context.Context, by actor.Actor, id string, rev, n int) error
	Restore(ctx context.Context, by actor.Actor, id string, rev, n int) error
	Discard(ctx context.Context, by actor.Actor, id string, rev int) error
}

var _ GroupKeeper = (*app.Groups)(nil)

// The words the page shows of the groups.
const (
	msgGroupChanged  = "組が変わりました。見直してください"
	msgGroupGone     = "その組は一覧にありません。一覧を読み直してください"
	msgGroupMixed    = "組の承認には、その組の承認に入る件だけを選びます (組とほかの画面は一緒に承認できません)"
	msgInGroup       = "この画面はエージェントの組で承認を待っています。組から承認するか、組から外してから承認してください"
	msgGroupApproved = "承認した件は外せません"
	msgGroupNotWeb   = "ブラウザで承認できない画面があります。TUI で承認してください"
)

// groupView is one group as a section shows it: the group as its screen judges it, and
// the ids of its items' screens in the section (by item number).
type groupView struct {
	sec     *section
	repo    Repo
	g       readmodel.GroupScreen
	screens map[int]string
}

type groupItemJSON struct {
	N        int    `json:"n"`
	Change   string `json:"change"`
	Kind     string `json:"kind"`
	Group    string `json:"group,omitempty"` // the label
	State    string `json:"state"`
	ScreenID string `json:"screen_id,omitempty"`
	Head     string `json:"head,omitempty"`
}

// groupJSON is one group in GET /api/screens. Rationale is the agent's text, not checked:
// the page draws it by textContent only, in a frame naming its writer.
type groupJSON struct {
	Scope         string          `json:"scope,omitempty"`
	ID            string          `json:"id"`
	Rev           int             `json:"rev"`
	CreatedBy     termsafe.Text   `json:"created_by"`
	CreatedAt     time.Time       `json:"created_at"`
	Rationale     termsafe.Text   `json:"rationale,omitempty"`
	Items         []groupItemJSON `json:"items"`
	Approvable    []int           `json:"approvable"`
	Notes         []termsafe.Text `json:"notes,omitempty"`
	WebApprovable bool            `json:"web_approvable"`
	WhyNotWeb     string          `json:"why_not_web,omitempty"`
	// Lane is the group's lane (#221; "" for none): the page narrows the groups by it.
	Lane string `json:"lane"`
}

// groupsOf reads repo's groups into set (its screens made): nothing when the repository
// has none to read.
func (s *Server) groupsOf(ctx context.Context, repo Repo, sec *section, set *screenSet) error {
	set.groups, set.inGroup = nil, map[string]string{}
	gk := repo.Groups()
	if gk == nil {
		return nil
	}
	listed, err := gk.Listed(ctx)
	if err != nil {
		return err
	}
	fillGroups(set, sec, repo, listed)
	return nil
}

// fillGroups puts listed in set: each item bound to its screen in set (the same change and
// kind), and the screens that wait marked.
func fillGroups(set *screenSet, sec *section, repo Repo, listed []readmodel.GroupScreen) {
	set.groups, set.inGroup = nil, map[string]string{}
	for _, g := range listed {
		gv := &groupView{sec: sec, repo: repo, g: g, screens: map[int]string{}}
		for _, it := range g.Items {
			for _, b := range set.order {
				if b.in.Change == it.ChangeID && b.in.Kind == it.Kind {
					gv.screens[it.N] = b.id
					if it.State == string(review.GroupWaiting) {
						if _, taken := set.inGroup[b.id]; !taken { // the newest group first
							set.inGroup[b.id] = g.ID
						}
					}
					break
				}
			}
		}
		set.groups = append(set.groups, gv)
	}
}

// groupJSONOf is g as the page is shown it, its screens looked up in set (the bounds now:
// a pick may have changed one).
func groupJSONOf(gv *groupView, set *screenSet) groupJSON {
	g := gv.g
	out := groupJSON{ID: g.ID, Rev: g.Rev, CreatedBy: g.CreatedBy, CreatedAt: g.CreatedAt, Rationale: g.Rationale,
		Items: []groupItemJSON{}, Approvable: slices.Clone(g.Approvable), Notes: g.Notes,
		Lane: string(review.LaneOf(g.Lane))}
	if out.Approvable == nil {
		out.Approvable = []int{}
	}
	if gv.sec != nil {
		out.Scope = gv.sec.scope
	}
	for _, it := range g.Items {
		ij := groupItemJSON{N: it.N, Change: it.ChangeID, Kind: it.Kind, Group: it.Group, State: it.State,
			ScreenID: gv.screens[it.N]}
		if b := set.byID[ij.ScreenID]; b != nil {
			ij.Head = b.in.Head
		}
		out.Items = append(out.Items, ij)
	}
	out.WebApprovable = len(out.Approvable) > 0
	for _, n := range out.Approvable {
		if b := set.byID[gv.screens[n]]; b == nil || !b.approvable {
			out.WebApprovable = false
			out.WhyNotWeb = msgGroupNotWeb
			break
		}
	}
	return out
}

// groupOfLocked is group id of set and the section of scope ("" for the one repository's),
// nil when the page's list does not have it. s.mu is held.
func (s *Server) groupOfLocked(scope, id string) *groupView {
	if s.set == nil {
		return nil
	}
	for _, gv := range s.set.groups {
		if gv.g.ID != id || gv.sec == nil || gv.sec.repo != gv.repo || gv.sec.set == nil {
			continue
		}
		if s.cross && (scope == "" || !strings.EqualFold(gv.sec.scope, scope)) || !s.cross && scope != "" {
			continue
		}
		return gv
	}
	return nil
}

type groupExcludeRequest struct {
	Scope string `json:"scope"`
	Group string `json:"group"`
	N     int    `json:"n"`
	On    bool   `json:"on"` // true: exclude; false: restore
	Rev   int    `json:"rev"`
}

type groupDiscardRequest struct {
	Scope string `json:"scope"`
	Group string `json:"group"`
	Rev   int    `json:"rev"`
}

// okGroupRef reports whether a request's scope, group and rev are of their form.
func okGroupRef(scope, group string, rev int) bool {
	return len(scope) <= 256 && review.ValidGroupID(group) && rev >= 0
}

func (s *Server) postGroupExclude(w http.ResponseWriter, r *http.Request) {
	var req groupExcludeRequest
	if err := decode(w, r, &req); err != nil || !okGroupRef(req.Scope, req.Group, req.Rev) ||
		req.N < 1 || req.N > review.MaxGroupItems {
		fail(w, http.StatusBadRequest, "要求の形が違います")
		return
	}
	s.groupChange(w, r, req.Scope, req.Group, false, func(ctx context.Context, gk GroupKeeper) error {
		if req.On {
			return gk.Exclude(ctx, web, req.Group, req.Rev, req.N)
		}
		return gk.Restore(ctx, web, req.Group, req.Rev, req.N)
	})
}

func (s *Server) postGroupDiscard(w http.ResponseWriter, r *http.Request) {
	var req groupDiscardRequest
	if err := decode(w, r, &req); err != nil || !okGroupRef(req.Scope, req.Group, req.Rev) {
		fail(w, http.StatusBadRequest, "要求の形が違います")
		return
	}
	s.groupChange(w, r, req.Scope, req.Group, true, func(ctx context.Context, gk GroupKeeper) error {
		return gk.Discard(ctx, web, req.Group, req.Rev)
	})
}

// groupChange runs change on the group of scope the page's list has, then drops the
// challenge in progress and answers the screens again: the groups read again, and, when
// remake (a discard: the agent's proposals thrown away), the section's screens made again.
func (s *Server) groupChange(w http.ResponseWriter, r *http.Request, scope, id string, remake bool,
	change func(context.Context, GroupKeeper) error) {
	s.mu.Lock()
	tooOften := s.pickTooOftenLocked(s.opt.Now())
	s.mu.Unlock()
	if tooOften {
		fail(w, http.StatusTooManyRequests, "組を変えるのは 1 秒に 5 回までです")
		return
	}
	// buildMu before mu: no begin runs between the change and the challenge dropped.
	s.buildMu.Lock()
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		s.buildMu.Unlock()
		fail(w, http.StatusConflict, msgBusy)
		return
	}
	gv := s.groupOfLocked(scope, id)
	s.mu.Unlock()
	if gv == nil {
		s.buildMu.Unlock()
		fail(w, http.StatusConflict, msgGroupGone)
		return
	}
	gk := gv.repo.Groups()
	release, ok := gv.repo.Use()
	if !ok || gk == nil {
		s.buildMu.Unlock()
		fail(w, http.StatusConflict, msgClosed)
		return
	}
	err := change(r.Context(), gk)
	release()
	if err == nil {
		s.mu.Lock()
		s.setSessionLocked(nil) // the challenge is of the group before
		if remake && gv.sec.repo == gv.repo {
			gv.sec.set = nil
			s.mergeLocked()
		}
		s.mu.Unlock()
	}
	s.buildMu.Unlock()
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		status, msg := groupWords(err)
		if status == http.StatusInternalServerError {
			s.logf("yugao web: 組を変えられません: %v", err)
		}
		fail(w, status, msg)
		return
	}
	if !remake {
		s.regroup(r.Context(), gv.sec, gv.repo)
	}
	set, err := s.build(r.Context(), false)
	if err != nil {
		s.logf("yugao web: 画面を作れません: %v", err)
		fail(w, http.StatusInternalServerError, "画面を作れません: "+termsafe.ErrorText(err).String())
		return
	}
	writeJSON(w, http.StatusOK, s.screensJSON(set))
}

// regroupOpen reads again the groups of every open section whose screens are made.
func (s *Server) regroupOpen(ctx context.Context) {
	type open struct {
		sec  *section
		repo Repo
	}
	s.mu.Lock()
	var work []open
	for _, sec := range s.sections {
		if sec.open() && sec.set != nil {
			work = append(work, open{sec, sec.repo})
		}
	}
	s.mu.Unlock()
	for _, o := range work {
		if ctx.Err() != nil {
			return
		}
		s.regroup(ctx, o.sec, o.repo)
	}
}

// regroup reads the groups of sec's repository again into its screens (kept, with their
// picks).
func (s *Server) regroup(ctx context.Context, sec *section, repo Repo) {
	s.buildMu.Lock()
	defer s.buildMu.Unlock()
	gk := repo.Groups()
	release, ok := repo.Use()
	if !ok || gk == nil {
		return
	}
	listed, err := gk.Listed(ctx)
	release()
	if err != nil {
		s.logf("yugao web: 承認の組を読めません: %v", err)
		// Made again at the next read: the screens of a group not known are not shown to
		// be chosen as they were.
		s.mu.Lock()
		if sec.repo == repo {
			sec.set = nil
			s.mergeLocked()
		}
		s.mu.Unlock()
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if sec.repo != repo || sec.set == nil {
		return
	}
	ns := *sec.set
	fillGroups(&ns, sec, repo, listed)
	sec.set = &ns
	s.mergeLocked()
}

// groupChosen checks, on the store now, that group gv is still at rev and that chosen are
// exactly the screens of the items its approval takes (design-approve.md 2.3: none more,
// none less). 0 when they are; else the status and the page's words.
func (s *Server) groupChosen(ctx context.Context, gv *groupView, rev int, chosen []*bound) (int, string) {
	gk := gv.repo.Groups()
	release, ok := gv.repo.Use()
	if !ok || gk == nil {
		return http.StatusConflict, msgClosed
	}
	g, err := gk.Screen(ctx, gv.g.ID)
	release()
	if err != nil {
		if ctx.Err() == nil {
			s.logf("yugao web: 承認の組を読めません: %v", err)
		}
		return http.StatusConflict, msgGroupChanged
	}
	if g.Rev != rev || len(g.Approvable) != len(chosen) {
		return http.StatusConflict, msgGroupChanged
	}
	want := map[string]bool{}
	for _, it := range g.Items {
		if slices.Contains(g.Approvable, it.N) {
			want[it.ChangeID+"\x00"+it.Kind] = true
		}
	}
	for _, b := range chosen {
		k := b.in.Change + "\x00" + b.in.Kind
		if !want[k] {
			return http.StatusConflict, msgGroupChanged
		}
		delete(want, k)
	}
	if len(want) > 0 {
		return http.StatusConflict, msgGroupChanged
	}
	return 0, ""
}

// approveGroup approves sess's group with proof, all its items in one transaction or
// none (design-approve.md 2.3), then sends the repository: an item stale (its screen
// gone from the list, or its picks changed) approves nothing.
func (s *Server) approveGroup(ctx context.Context, sess *session, proof *app.WebProof) []result {
	results := make([]result, len(sess.items))
	for i, it := range sess.items {
		results[i] = result{ID: it.id, Scope: it.scope, Head: it.head, Kind: it.kind}
	}
	refuse := func(msg string) []result {
		for i := range results {
			results[i].Message = "承認していません: " + msg
		}
		return results
	}
	if len(sess.items) == 0 {
		return results
	}
	repo := sess.items[0].repo
	previews := make([]any, len(sess.items))
	for i, it := range sess.items {
		if it.stale {
			return refuse(msgChanged)
		}
		if it.repo != repo {
			return refuse(msgGroupMixed)
		}
		previews[i] = it.preview
	}
	if repo == nil {
		for i := range results {
			results[i].Message = msgClosed
		}
		return results
	}
	release, ok := repo.Use()
	if !ok {
		for i := range results {
			results[i].Message = msgClosed
		}
		return results
	}
	_, err := repo.Publisher().ApproveVerifiedGroup(ctx, web, sess.group, sess.groupRev, previews, proof)
	release()
	var ls *app.LinkedSyncError
	if err != nil && !errors.As(err, &ls) {
		s.logf("yugao web: 組を承認していません (%s %s): %v", sess.items[0].scope, sess.group, err)
		return refuse(approveWords(err))
	}
	// What the browser showed is stale now.
	s.stale()
	sent := false
	for i, it := range sess.items {
		results[i].Approved = true
		if it.kind == readmodel.ScreenLink {
			results[i].Message = "結びました → 取り込みました"
			if ls != nil {
				results[i].Message = "結びました。取り込みに失敗しました (TUI で取り込みます): " + termsafe.ErrorText(ls.Err).String()
			}
			continue
		}
		sent = true
	}
	if sent {
		state, msg := s.send(ctx, repo)
		for i, it := range sess.items {
			if it.kind != readmodel.ScreenLink {
				results[i].SentState = state
				results[i].Message = "承認しました → " + msg
			}
		}
	}
	return results
}

// groupWords is why a group's change was refused: the status and the page's words.
func groupWords(err error) (int, string) {
	switch {
	case errors.Is(err, review.ErrGroupChanged), errors.Is(err, app.ErrGroupNotFound):
		return http.StatusConflict, msgGroupChanged
	case errors.Is(err, review.ErrGroupApproved):
		return http.StatusConflict, msgGroupApproved
	case errors.Is(err, review.ErrInGroup), errors.Is(err, review.ErrGroupFull):
		return http.StatusConflict, termsafe.ErrorText(err).String()
	case errors.Is(err, actor.ErrUserOnly), errors.Is(err, actor.ErrTUIOnly):
		return http.StatusForbidden, termsafe.ErrorText(err).String()
	}
	var ie *app.InputError
	if errors.As(err, &ie) {
		return http.StatusBadRequest, termsafe.ErrorText(err).String()
	}
	return http.StatusInternalServerError, "組を変えられません"
}

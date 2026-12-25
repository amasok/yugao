package app

import (
	"context"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The reviewers the confirmation screens offer (openspec/changes/archive/2026-12-05-request-reviewers design.md
// 2.2・3・4.4): the agent's proposals, the settings' names, the request of an approval being
// approved again and the names typed on the screen, looked up on GitHub when the screen
// opens. What the lookup gave is kept in this process's memory, by change: an approval asks
// only a (id, name) the screen showed, whatever the values handed back say.

// ReviewerRemote turns reviewers' names into GitHub's node ids, reading only (ghsync.Sender).
type ReviewerRemote interface {
	LookupReviewers(ctx context.Context, owner string, names []review.ReviewerName) []review.FoundReviewer
}

var (
	// ErrLookupTooSoon is a name typed on the screen less than a second after the last.
	ErrLookupTooSoon = i18n.Errorf(tLookupTooSoon)
	// ErrPickedUnknown is a reviewer approved that the screen did not show.
	ErrPickedUnknown = i18n.Errorf(tPickedUnknown)
)

// lookupGap is how far apart the names typed on the screen are looked up (design.md 3 章).
const lookupGap = time.Second

// WithReviewers makes the confirmation screens offer names (the settings' [review]
// reviewers), not picked to begin with.
func (p *Publish) WithReviewers(names []string) *Publish {
	p.settings = append([]string(nil), names...)
	return p
}

// candidate is a name a confirmation screen offers, before it is looked up.
type candidate struct {
	name     review.ReviewerName
	source   string
	selected bool
}

// proposals are change id's stored proposals that are of their form: the teams of the
// repository's owner only, at most review.MaxReviewers. dropped counts those left out;
// unread, a stored value that was not read at all.
func proposals(tx ReadTx, id review.ChangeID) (kept []review.ReviewerName, dropped int, err error) {
	names, unread, err := tx.ProposedReviewers(id)
	if err != nil {
		return nil, 0, err
	}
	if unread {
		return nil, -1, nil
	}
	m, _, err := tx.RepoMeta()
	if err != nil {
		return nil, 0, err
	}
	all, dropped := review.FilterReviewers(names, m.Owner, review.MaxReviewers)
	for _, n := range all {
		if n.Team && m.Owner == "" {
			dropped++
			continue
		}
		kept = append(kept, n)
	}
	return kept, dropped, nil
}

// proposalWarning says how many proposals are not used ("" when all are).
func proposalWarning(dropped int) string {
	switch {
	case dropped < 0:
		return tProposalsUnread.In(i18n.Default())
	case dropped > 0:
		return tProposalsDropped.N(i18n.Default(), dropped, dropped)
	}
	return ""
}

// candidates are the names change c's screen offers, in order and once each (design.md
// 2.2): the agent's proposals (picked), earlier (the request of the approval approved
// again, picked), then the settings' names of the repository's owner (not picked).
// Approving again (again), a proposal is picked only when the earlier request asked it:
// one the user left out then stays out (9.1).
func (p approvalLocal) candidates(ctx context.Context, c review.Change, m review.RepoMeta, again bool, earlier []string) ([]candidate, []string, error) {
	asked := map[string]bool{}
	if again {
		ea, _ := review.FilterReviewers(earlier, m.Owner, outbox.MaxRequestReviewers)
		for _, n := range ea {
			asked[n.Name] = true
		}
	}
	var out []candidate
	var warnings []string
	at := map[string]int{}
	add := func(n review.ReviewerName, source string, selected bool) {
		if i, ok := at[n.Name]; ok {
			out[i].selected = out[i].selected || selected
			return
		}
		at[n.Name] = len(out)
		out = append(out, candidate{name: n, source: source, selected: selected})
	}
	if err := p.store.View(ctx, func(tx ReadTx) error {
		kept, dropped, err := proposals(tx, c.ID)
		if err != nil {
			return err
		}
		for _, n := range kept {
			add(n, readmodel.SourceAgent, !again || asked[n.Name])
		}
		if w := proposalWarning(dropped); w != "" {
			warnings = append(warnings, w)
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}
	ea, _ := review.FilterReviewers(earlier, m.Owner, outbox.MaxRequestReviewers)
	for _, n := range ea {
		add(n, readmodel.SourceEarlier, true)
	}
	// The settings are one list for every repository: a team of another organization is
	// not offered here at all.
	set, _ := review.FilterReviewers(p.settings, m.Owner, review.MaxReviewerSettings)
	for _, n := range set {
		if n.Team && m.Owner == "" {
			continue
		}
		add(n, readmodel.SourceSettings, false)
	}
	return out, warnings, nil
}

// lookup turns the candidates into GitHub's ids (reading only). A screen with none asks
// nothing.
func (p *Publish) lookup(ctx context.Context, owner string, cs []candidate) []review.FoundReviewer {
	if len(cs) == 0 {
		return nil
	}
	names := make([]review.ReviewerName, len(cs))
	for i, c := range cs {
		names[i] = c.name
	}
	found := p.remote.LookupReviewers(ctx, owner, names)
	if len(found) != len(cs) {
		// Not the rows asked for: none of them is used.
		found = make([]review.FoundReviewer, len(cs))
		for i := range found {
			found[i] = review.FoundReviewer{Name: cs[i].name, Why: review.WhyUnconfirmed.In(i18n.Default()), Kind: review.FoundUnconfirmed}
		}
	}
	for i := range found {
		f := &found[i]
		// The row is the name asked, whatever came back; and an id only with GitHub's name
		// for it of its form and the same in lower case.
		ok := f.Name == cs[i].name && f.Why == "" && review.ValidNodeID(f.ID) && strings.EqualFold(f.Display, cs[i].name.Name)
		f.Name = cs[i].name
		if !ok {
			f.ID, f.Display = "", ""
			if f.Why == "" {
				f.Why, f.Kind = review.WhyUnconfirmed.In(i18n.Default()), review.FoundUnconfirmed
			}
		}
		f.Why = termsafe.String(f.Why)
	}
	return found
}

// shownName is the name a row shows: GitHub's when it was found, else the one asked.
func shownName(f review.FoundReviewer) termsafe.Text {
	if f.Display != "" {
		return termsafe.TextOf(f.Display)
	}
	return termsafe.TextOf(f.Name.Name)
}

// reviewerKey is what the memory of the screens keeps of a reviewer that may be asked.
func reviewerKey(team bool, id, name string) string {
	kind := "u"
	if team {
		kind = "t"
	}
	return kind + "\x00" + id + "\x00" + strings.ToLower(name)
}

// keepCandidates replaces what change id's screen may ask with keys, and keeps the viewer
// (login) the screen was opened as: a name typed on it is never the viewer.
func (p *Publish) keepCandidates(cid review.ChangeID, viewer string, keys []string) {
	id := string(cid) // by the id as text: the operations' change ids are text
	set := make(map[string]bool, len(keys))
	for _, k := range keys {
		set[k] = true
	}
	p.mineMu.Lock()
	defer p.mineMu.Unlock()
	if p.cands == nil {
		p.cands = map[string]map[string]bool{}
		p.viewers = map[string]string{}
	}
	p.cands[id], p.viewers[id] = set, viewer
}

// notViewer leaves out of cs the users that are viewer (design.md 2.2: GitHub refuses to
// ask the pull request's author, who is the viewer when yugao made it, and the whole
// request would fail).
func notViewer(cs []candidate, viewer string) []candidate {
	out := cs[:0:0]
	for _, c := range cs {
		if !c.name.Team && strings.EqualFold(c.name.Name, viewer) {
			continue
		}
		out = append(out, c)
	}
	return out
}

// ErrAskSelf is the viewer typed on a confirmation screen.
var ErrAskSelf = i18n.Errorf(tAskSelf)

// addCandidate adds a key to what change id's screen may ask.
func (p *Publish) addCandidate(cid review.ChangeID, key string) {
	id := string(cid)
	p.mineMu.Lock()
	defer p.mineMu.Unlock()
	if p.cands == nil {
		p.cands = map[string]map[string]bool{}
	}
	if p.cands[id] == nil {
		p.cands[id] = map[string]bool{}
	}
	p.cands[id][key] = true
}

// isCandidate reports whether change id's screen showed the reviewer as one that may be
// asked.
func (p *Publish) isCandidate(id string, team bool, nodeID, name string) bool {
	p.mineMu.Lock()
	defer p.mineMu.Unlock()
	return p.cands[id][reviewerKey(team, nodeID, name)]
}

// checkPicked checks a reviewer an approval asks (design.md 4.4): one the screen of change
// id showed as one that may be asked, with exactly its id and name, and a team of the
// repository's owner.
func (p *Publish) checkPicked(id, owner string, team bool, nodeID, name string) error {
	if !review.ValidNodeID(nodeID) || !p.isCandidate(id, team, nodeID, name) {
		return ErrPickedUnknown
	}
	if team {
		n, err := review.ParseReviewerName(name)
		if err != nil || !n.Team || owner == "" || !strings.EqualFold(n.Org(), owner) {
			return ErrPickedUnknown
		}
	}
	return nil
}

// publishRows are the rows of the screen to publish, and the keys of those that may be
// asked.
func publishRows(cs []candidate, found []review.FoundReviewer) ([]readmodel.PublishReviewer, []string) {
	out := make([]readmodel.PublishReviewer, 0, len(cs))
	var keys []string
	for i, c := range cs {
		f := found[i]
		r := readmodel.PublishReviewer{ID: f.ID, Name: shownName(f), Team: c.name.Team, Source: c.source, Why: termsafe.TextOf(f.Why)}
		if r.CanPick() {
			r.Selected = c.selected
			keys = append(keys, reviewerKey(r.Team, r.ID, string(r.Name)))
		}
		out = append(out, r)
	}
	return out, keys
}

// respondCandidates adds the candidates to the reviewers of the screen to respond
// (design.md 2.2), and returns the keys of every row that may be asked. The viewer is left
// out; one who reviewed already is one row, whose choice stands (5.4 of review-response:
// chosen only without threads left), but for the request approved again (picked);
// whoever GitHub asks now is shown as asked, not picked.
func respondCandidates(cs []candidate, found []review.FoundReviewer, read review.PRRead, out *readmodel.RespondPreview) []string {
	asked := func(n review.ReviewerName, id string) bool {
		if n.Team {
			for _, t := range read.RequestedTeams {
				if (id != "" && t.ID == id) || strings.EqualFold(t.Slug, n.Name) {
					return true
				}
			}
			return false
		}
		for _, r := range read.Snapshot.Reviewers {
			if r.Requested && ((id != "" && r.ID == id) || strings.EqualFold(r.Login, n.Name)) {
				return true
			}
		}
		return false
	}
next:
	for i, cd := range cs {
		f := found[i]
		if !cd.name.Team && strings.EqualFold(cd.name.Name, read.Snapshot.ViewerLogin) {
			continue
		}
		if !cd.name.Team {
			for j := range out.Reviewers {
				r := &out.Reviewers[j]
				if r.Team || !strings.EqualFold(r.Login.String(), cd.name.Name) {
					continue
				}
				if r.Source == "" {
					r.Source = cd.source
				}
				if cd.source == readmodel.SourceEarlier && r.CanPick() {
					r.Selected = true
				}
				continue next
			}
		}
		row := readmodel.RespondReviewer{ID: f.ID, Login: shownName(f), Team: cd.name.Team, Source: cd.source, Why: termsafe.TextOf(f.Why)}
		if asked(cd.name, f.ID) {
			row.Requested, row.Why = true, ""
		}
		if row.CanPick() {
			row.Selected = cd.selected
		}
		out.Reviewers = append(out.Reviewers, row)
	}
	var keys []string
	for _, r := range out.Reviewers {
		if r.CanPick() {
			keys = append(keys, reviewerKey(r.Team, r.ID, r.Login.String()))
		}
	}
	return keys
}

// earlierNames are the names the review requests of ops ask of change id (the request of an
// approval being approved again; of one of several layers, its own layer's).
func earlierNames(ops []outbox.Op, id review.ChangeID) []string {
	var out []string
	for _, o := range ops {
		if i := layerOf(o, id); i >= 0 {
			if o, ok := o.PublishLayer(i, outbox.KindRequest); ok {
				out = append(out, outbox.RequestNames(o)...)
			}
			continue
		}
		out = append(out, outbox.RequestNames(o)...)
	}
	return out
}

// LookupReviewer looks up a name typed on a confirmation screen of a change (design.md 3
// 章, the screen's +), reading only and once a second at most: its row, picked when it may
// be asked, which the approval may then ask. A name GitHub could not be asked about is not
// a row: its error says why.
func (p *Publish) LookupReviewer(ctx context.Context, by actor.Actor, changeRef, name string) (readmodel.PublishReviewer, error) {
	var out readmodel.PublishReviewer
	if err := actor.Check(by, actor.OpLookupReviewer); err != nil {
		return out, err
	}
	n, err := review.ParseReviewerName(name)
	if err != nil {
		return out, inputErr("reviewer", &review.ReviewerError{Name: review.ShowName(name), Err: err})
	}
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return out, err
	}
	var m review.RepoMeta
	if err := p.store.View(ctx, func(tx ReadTx) error {
		m, _, err = tx.RepoMeta()
		return err
	}); err != nil {
		return out, err
	}
	if n.Team && (m.Owner == "" || !strings.EqualFold(n.Org(), m.Owner)) {
		return out, inputErr("reviewer", &review.ReviewerError{Name: review.ShowName(n.Name), Err: review.ErrReviewerOrg})
	}
	p.mineMu.Lock()
	viewer, opened := p.viewers[string(id)]
	if !opened {
		// Typed only on a screen that was opened: it is not the viewer then.
		p.mineMu.Unlock()
		return out, ErrPickedUnknown
	}
	if !n.Team && strings.EqualFold(n.Name, viewer) {
		p.mineMu.Unlock()
		return out, ErrAskSelf
	}
	now := p.clock.Now()
	if d := now.Sub(p.lastLookup); !p.lastLookup.IsZero() && d < lookupGap && d > -lookupGap {
		p.mineMu.Unlock()
		return out, ErrLookupTooSoon
	}
	p.lastLookup = now
	p.mineMu.Unlock()
	cs := []candidate{{name: n, source: readmodel.SourceTyped, selected: true}}
	found := p.lookup(ctx, m.Owner, cs)
	if found[0].Kind == review.FoundUnconfirmed {
		return out, i18n.Errorf(tUnconfirmedName, review.WhyUnconfirmed, n.Name)
	}
	rows, keys := publishRows(cs, found)
	for _, k := range keys {
		p.addCandidate(id, k)
	}
	return rows[0], nil
}

// revokeID is what is revoked of operation seq of approval id alone (design.md 5.2):
// "<approval>#<seq>" (outbox.RevokeID, which outbox.Verify checks).
func revokeID(approvalID string, seq int) string { return outbox.RevokeID(approvalID, seq) }

// approvalHasRequest reports whether approval id has a review request.
func approvalHasRequest(tx ReadTx, id string) (bool, error) {
	ops, err := tx.OpsOfApproval(id)
	if err != nil {
		return false, err
	}
	for _, x := range ops {
		if x.Kind == outbox.KindRequest {
			return true, nil
		}
	}
	return false, nil
}

// sendPublishRequest sends v, the review request of an approval to publish (design.md
// 5.2), verified by sendOne: its fingerprint made again from its payload and the
// repository, to the pull request of the change's signed link, which must be the one the
// same approval's create made.
func (p *sender) sendPublishRequest(ctx context.Context, j sendJob) (bool, string, error) {
	approval, c, m, res := j.approval, j.c, j.m, j.res
	o := j.v.Op()
	rq := o.Request
	if rq == nil || len(rq.Users)+len(rq.Teams) == 0 {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: tNoRequestPayload.In(i18n.Default())}, res)
	}
	if outbox.RequestDigest(*rq, o.Viewer.ID) != o.Digest || !strings.EqualFold(rq.Owner, m.Owner) || !strings.EqualFold(rq.Name, m.Name) {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: changedAfter(tRequestWhom.In(i18n.Default()))}, res)
	}
	var create *outbox.Op
	for i := range approval {
		if approval[i].Kind == outbox.KindCreatePR {
			create = &approval[i]
		}
	}
	link := review.LinkOf(c, m)
	switch {
	case create == nil || create.State != outbox.Done:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: tNoCreateYet.In(i18n.Default())}, res)
	case !linkVerified(p.linker, c, m):
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: tLinkChanged.In(i18n.Default())}, res)
	case !strings.EqualFold(link.Owner, rq.Owner) || !strings.EqualFold(link.Name, rq.Name) ||
		link.Number != create.Result.Number || !review.ValidNodeID(link.NodeID):
		// The create's result is not signed: it only has to agree with the signed link.
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: tOtherPR.In(i18n.Default())}, res)
	}
	// Not to a pull request whose base GitHub changed since it was made (#367,
	// openspec/changes/archive/2026-12-25-stacked-prs design-base.md 3 章): the signed link's pull request is
	// read, and one not read has no base to compare.
	var lr linkedLooker = p.remote
	seen := lr.LookLinked(ctx, j.v, link.NodeID)
	switch {
	case seen.Failed != nil:
		return p.finish(ctx, o, *seen.Failed, res)
	case !seen.Found || seen.PullRequestID != link.NodeID:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: tPRNotRead.In(i18n.Default())}, res)
	}
	if r, moved := outbox.BaseCheck(c.BaseBranch, seen.BaseBranch); moved {
		return p.finish(ctx, o, r, res)
	}
	if stop, done, msg, err := p.checkViewer(ctx, o, res); stop {
		return done, msg, err
	}
	// To the pull request of the signed link (publishRequestWrite).
	return p.sendNow(ctx, j, o)
}

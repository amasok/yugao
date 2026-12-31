package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The screens `yugao web` shows (openspec/changes/archive/2026-12-07-web-approval design.md 4.1・6 章): the
// confirmation screens the TUI may open now on the repository's changes, made by the
// same two stages (Prepare*) as the browser's user, with what the screen is bound to
// besides its fingerprint (the change's latest approval) and the threads every agent may
// read (approval show's: the browser shows no more than the agents may read).

// MaxWebChanges is how many changes the browser's list makes screens of.
const MaxWebChanges = 50

// WebScreenSet is the browser's list: the screens, and the changes left out because it is
// the agent's turn (their heads).
type WebScreenSet struct {
	Screens     []WebScreenIn
	NotYourTurn []string
	// More counts the changes past MaxWebChanges.
	More int
}

// WebScreenIn is one confirmation screen made for the browser.
type WebScreenIn struct {
	Change string
	Head   string // the change's branch (or pr:<number> of another person's)
	Kind   string // readmodel.Screen*
	// Preview is the screen's data when it opens, nil when it does not (never a screen of
	// zero values): Base with the user's picks put on it (ApplyWebPicks).
	Preview readmodel.Screen
	// Base is Preview before the picks: the screen as Prepare* made it. The picks are
	// always put on it again, never on Preview (#168 design-web.md 2.3).
	Base   readmodel.Screen
	Screen readmodel.WebScreen
	// LastApproval is the id of the change's latest approval ("" for none).
	LastApproval string
	// SignatureHeld: the latest approval has an operation held because its signature does
	// not check (a row the TUI did not approve). Approving it again is the TUI's only
	// (design.md 6.2).
	SignatureHeld bool
	// Lane is the change's lane (#221; "" for none). The web shows a screen's lane as
	// review.ItemLane: its group's when it waits in one.
	Lane review.Lane
	// StackUnread is PublishStack.Unread of a screen of several layers that does not open for
	// it: for the server's log only.
	StackUnread termsafe.Text
	// Late is why it does not open when what it reads was not read in time, while the caller
	// still waited (webScreen): for the server's log only, through ForLog.
	Late error
	// away is what it does not open for when that is so, or when GitHub or the remote was not
	// reached (which may have taken as long).
	away reach
}

// webRest is how long, in all, the screens of WebScreens after one GitHub did not answer
// (away) may take: each would wait for it as long as that one did.
const webRest = 20 * time.Second

// webWait is until when the screens of several repositories may be read, once GitHub did not
// answer one of them (zero: it did so far). It is used by one WebScreens at a time.
type webWait struct{ until time.Time }

type webWaitKey struct{}

// ShareWebWait is ctx with which the WebScreens of several repositories, one after another,
// have one webRest together after GitHub did not answer: not each its own. The git remote of
// one not reached is that repository's alone.
func ShareWebWait(ctx context.Context) context.Context {
	return context.WithValue(ctx, webWaitKey{}, &webWait{})
}

// awayFor is WebScreenIn.away of a screen that did not open for err, late or not. cut: its
// reading was ended by webRest, which says nothing more of GitHub.
func awayFor(err error, late, cut bool) reach {
	var u *unread
	offline := errors.Is(err, outbox.ErrOffline)
	switch {
	case !late && !offline:
		return reachedAll
	case cut, offline && errors.As(err, &u) && u.remote:
		return remoteAway
	}
	return gitHubAway
}

// WebScreens makes the screens the TUI may open now on every live change of the
// repository (up to MaxWebChanges), for by (user:web). A screen that does not open says
// why, one GitHub did not answer in time too; only the store failing, or ctx, is the error.
// Of several repositories, ctx is ShareWebWait's.
func (p *Publish) WebScreens(ctx context.Context, by actor.Actor) (WebScreenSet, error) {
	var out WebScreenSet
	if err := actor.Check(by, actor.OpPrepare); err != nil {
		return out, err
	}
	var cs []review.Change
	edits := map[review.ChangeID]bool{} // the changes a rewrite's screen is made for
	links := map[review.ChangeID]bool{} // the changes with a live link proposal
	moved := map[review.ChangeID]bool{} // the changes whose base GitHub changed (#367)
	err := p.store.View(ctx, func(tx ReadTx) error {
		all, err := tx.Changes()
		if err != nil {
			return err
		}
		for _, c := range all {
			if c.State == review.StateClosed {
				continue
			}
			cs = append(cs, c)
			if edits[c.ID], err = editScreenFor(tx, c); err != nil {
				return err
			}
			if links[c.ID], err = linkAwaiting(tx, c.ID); err != nil {
				return err
			}
			snap, ok, err := tx.PRSnapshot(c.ID)
			if err != nil {
				return err
			}
			_, moved[c.ID] = review.RemoteBase(c, snap, ok)
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	read := ctx // what the screens are read with
	shared, _ := ctx.Value(webWaitKey{}).(*webWait)
	if shared != nil && !shared.until.IsZero() {
		var cancel context.CancelFunc
		read, cancel = context.WithDeadline(ctx, shared.until)
		defer cancel()
	}
	for _, c := range cs {
		// The agent's turn opens no screen but the merge of a published change, and
		// link_pr whoever's turn it is (openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 2 章:
		// nothing is sent, no code is touched).
		// Nor does the turn keep align_base closed: nothing is sent by it either.
		if c.Turn != review.TurnUser && (c.State == review.StateOpen || c.IsTheirs()) && !links[c.ID] && !moved[c.ID] {
			out.NotYourTurn = append(out.NotYourTurn, headOf(c))
			continue
		}
		if len(out.Screens) >= MaxWebChanges*2 || countChanges(out.Screens) >= MaxWebChanges {
			out.More++
			continue
		}
		kinds := kindsOf(c, edits[c.ID], links[c.ID])
		if moved[c.ID] {
			// The base GitHub changed: no other screen opens until it is aligned (prOpen), so
			// align_base is the one shown.
			kinds = []string{readmodel.ScreenAlignBase}
		}
		for _, kind := range kinds {
			s, err := p.webScreen(ctx, read, by, c.ID, kind)
			if err != nil {
				return out, err
			}
			if s.away != reachedAll {
				until := time.Now().Add(p.webRest)
				if read == ctx {
					var cancel context.CancelFunc
					read, cancel = context.WithDeadline(ctx, until)
					defer cancel()
				}
				if s.away == gitHubAway && shared != nil && shared.until.IsZero() {
					shared.until = until
				}
			}
			out.Screens = append(out.Screens, s)
		}
	}
	return out, nil
}

// WebScreenPicked is base (the screen as it opened) with picks put on its Base, for by
// (user:web): the screen and its preview made again without reading GitHub (#168
// design-web.md 2.3). A pick the screen does not show, or that may not be picked, is
// ErrBadPick.
func (p *Publish) WebScreenPicked(ctx context.Context, by actor.Actor, base WebScreenIn, picks WebPicks) (WebScreenIn, error) {
	if err := actor.Check(by, actor.OpPrepare); err != nil {
		return WebScreenIn{}, err
	}
	if base.Base == nil || !base.Screen.Opens {
		return WebScreenIn{}, badPick(base.Kind)
	}
	id, err := storedChange(base.Change)
	if err != nil {
		return WebScreenIn{}, err
	}
	pv, err := ApplyWebPicks(base.Base, picks)
	if err != nil {
		return WebScreenIn{}, err
	}
	in, ok := screenInOf(base.Kind, pv)
	if !ok {
		return WebScreenIn{}, badPick(base.Kind)
	}
	out := base
	out.Preview = pv
	if out.Screen, err = p.webScreenOf(ctx, id, in); err != nil {
		return WebScreenIn{}, err
	}
	// Only what the screen shows may be picked: not a thread no agent may read, nor a row
	// past the screen's sends.
	if err := shownPicks(out.Screen.Choices, picks); err != nil {
		return WebScreenIn{}, err
	}
	if !out.Screen.Opens {
		out.Preview, out.Base = nil, nil
	}
	return out, nil
}

// shownPicks checks that every key of picks is among the screen's choices.
func shownPicks(c *readmodel.WebChoices, picks WebPicks) error {
	for id, of := range picks.Publish {
		var shown *readmodel.WebChoices // (nil: no such layer on the screen)
		if c != nil && c.Publish != nil {
			for _, l := range c.Publish.Layers {
				if l.Change == id {
					shown = l.Screen.Choices
				}
			}
		}
		if shown == nil {
			return badPick(id)
		}
		if err := shownPicks(shown, of); err != nil {
			return err
		}
	}
	items, reviewers := map[string]bool{}, map[string]bool{}
	resolves, steps := map[string]bool{}, map[string]bool{}
	if c != nil {
		for _, s := range c.Cleanup {
			// (of a stack a step has a row a layer, and one put out stays so whichever go in)
			steps[s.Key] = steps[s.Key] || !s.None || c.Stack != nil
		}
		for _, it := range c.Items {
			items[it.Key] = true
			if strings.HasPrefix(it.Key, KeyReply) {
				resolves[it.Key] = true
			}
		}
		for _, r := range c.Reviewers {
			reviewers[r.Key] = true
		}
	}
	for _, set := range []struct {
		picks map[string]bool
		shown map[string]bool
	}{{picks.Items, items}, {picks.Resolve, resolves}, {picks.Reviewers, reviewers}, {picks.Cleanup, steps}} {
		for k := range set.picks {
			if !set.shown[k] {
				return badPick(k)
			}
		}
	}
	return nil
}

// screenInOf is the screen of kind with preview pv.
func screenInOf(kind string, pv readmodel.Screen) (readmodel.ApprovalScreenIn, bool) {
	in := readmodel.ApprovalScreenIn{Kind: kind}
	k, ok := kindNamed(kind)
	if !ok || k.put(&in, pv) != nil {
		return readmodel.ApprovalScreenIn{}, false
	}
	return in, true
}

// WebScreenAgain makes the screen of kind on change again, for by (user:web), with picks
// put on it: what the browser's choice is compared with before its passkey's check
// (design.md 4.2 の 1). Picks that cannot be put now make a screen that does not open.
func (p *Publish) WebScreenAgain(ctx context.Context, by actor.Actor, change, kind string, picks WebPicks) (WebScreenIn, error) {
	if err := actor.Check(by, actor.OpPrepare); err != nil {
		return WebScreenIn{}, err
	}
	if !webKind(kind) {
		return WebScreenIn{}, i18n.Errorf(tBadScreenQ, kind)
	}
	// The change the browser names: one not of an id's form names none (the store has no
	// such row).
	id, err := storedChange(change)
	if err != nil {
		return WebScreenIn{}, err
	}
	s, err := p.webScreen(ctx, ctx, by, id, kind)
	if err == nil {
		err = s.Late // (one screen: there are no others to show, and the caller logs it)
	}
	if err != nil || picks.Empty() || !s.Screen.Opens {
		return s, err
	}
	picked, err := p.WebScreenPicked(ctx, by, s, picks)
	if errors.Is(err, ErrBadPick) {
		// What was picked is not on the screen now: it is not approved (the page reads the
		// list again).
		s.Preview, s.Base = nil, nil
		s.Screen = readmodel.WebScreenOf(readmodel.ApprovalScreenIn{Kind: kind,
			WhyNot: []string{i18n.Message(i18n.Default(), err)}}, nil)
		return s, nil
	}
	return picked, err
}

// signedHere reports whether every operation of an approval carries this host's signature
// (the check before a send, design.md 7.5): false when one does not, or the key does not
// read.
func (p *Publish) signedHere(ops []outbox.Op) bool {
	for _, x := range ops {
		ok, err := p.signer.Verify(outbox.SignedMessage(x), x.Signature)
		if err != nil || !ok {
			return false
		}
	}
	return true
}

func countChanges(ss []WebScreenIn) int {
	n := 0
	for i, s := range ss {
		if i == 0 || ss[i-1].Change != s.Change {
			n++
		}
	}
	return n
}

func headOf(c review.Change) string {
	if c.IsTheirs() {
		return fmt.Sprintf("pr:%d", c.PRNumber)
	}
	return c.HeadBranch
}

// kindsOf are the screens the TUI may open on c (approval show's, design.md 3.3), and the
// rewrite's (edit_pr) when edit (editScreenFor). An open change with a live link proposal
// (link) has link_pr only: publish_pr does not open until it is approved
// (openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 2 章).
func kindsOf(c review.Change, edit, link bool) []string {
	switch {
	case c.State == review.StateClosed:
		return nil
	case c.IsTheirs():
		return []string{readmodel.ScreenReview}
	case c.State == review.StateOpen && link:
		return []string{readmodel.ScreenLink}
	case c.State == review.StateOpen:
		return []string{readmodel.ScreenPublish}
	}
	if edit {
		return []string{readmodel.ScreenRespond, readmodel.ScreenMerge, readmodel.ScreenEdit}
	}
	return []string{readmodel.ScreenRespond, readmodel.ScreenMerge}
}

// editScreenFor reports whether a rewrite's screen is made for c: its own published
// change with a proposal, or a rewrite held or failed (openspec/changes/archive/2026-12-15-pr-edit
// design-ui.md 2・3 章). Without either, PrepareEdit is not called.
func editScreenFor(tx ReadTx, c review.Change) (bool, error) {
	if c.State != review.StatePublished || c.IsTheirs() {
		return false, nil
	}
	if _, ok, err := tx.PREdit(c.ID); err != nil || ok {
		return ok, err
	}
	s, err := readOps(tx, c.ID)
	if err != nil {
		return false, err
	}
	again, _, _ := editOps(s)
	return again, nil
}

// latestOf are the operations of the latest approval a screen of kind would discard: the
// rewrites' for edit_pr, every other approval's for the others (againOf); never one that
// puts an artifact (not in s.all), nor what is left of a stack (stackLeft).
func latestOf(s opsState, kind string) []outbox.Op {
	edit := kind == readmodel.ScreenEdit
	var latest string
	for _, o := range s.all {
		if (o.ApprovalKind == outbox.ApprovalEdit) == edit && !stackLeft(o) {
			latest = o.ApprovalID
		}
	}
	if latest == "" {
		return nil
	}
	return s.byApprov[latest]
}

// webScreen makes one screen of change as the TUI would open it now: approving again
// when the latest approval has a held or a failed operation. It is prepared with read, ctx or
// one of it that ends sooner: not read in time while ctx goes on, it does not open (late).
func (p *Publish) webScreen(ctx, read context.Context, by actor.Actor, id review.ChangeID, kind string) (WebScreenIn, error) {
	change := string(id) // the ref the screens' use cases take
	out := WebScreenIn{Change: change, Kind: kind}
	flow, ok := p.screenFlow(kind)
	if !ok || !webKind(kind) {
		return out, i18n.Errorf(tBadScreenQ, kind)
	}
	var again bool
	err := p.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		out.Head = headOf(c)
		out.Lane = review.LaneOf(string(c.Lane))
		s, err := readOps(tx, c.ID)
		if err != nil {
			return err
		}
		held := false
		latest := latestOf(s, kind)
		for _, o := range latest {
			out.LastApproval = o.ApprovalID
			if o.State == outbox.Held || o.State == outbox.Failed {
				again = true
			}
			if o.State == outbox.Held {
				held = true
			}
		}
		// Checked as the send checks it, not by the held message's words (older stores
		// hold the older words, and a key that does not read holds its error's).
		if held {
			out.SignatureHeld = !p.signedHere(latest)
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	in := readmodel.ApprovalScreenIn{Kind: kind}
	pv, perr := flow.prepare(read, by, change, again)
	if perr == nil {
		if in, ok = screenInOf(kind, pv); !ok {
			return out, i18n.Errorf(tBadScreen, pv)
		}
		out.Preview = pv
		var layers []string // approved with it, by one approval
		switch v := pv.(type) {
		case readmodel.MergePreview:
			if v.Stack != nil {
				for _, l := range v.Stack.Layers[:min(v.Stack.Max, len(v.Stack.Layers))] {
					layers = append(layers, l.ChangeID)
				}
			}
		case readmodel.PublishPreview:
			if v.Stack != nil {
				for _, l := range v.Stack.Layers {
					layers = append(layers, l.ChangeID)
				}
			}
		}
		if len(layers) > 0 {
			if out.SignatureHeld, err = p.layersHeld(ctx, layers, kind); err != nil {
				return out, err
			}
		}
	} else {
		if errors.Is(perr, actor.ErrTUIOnly) || errors.Is(perr, actor.ErrAgentOnly) {
			return out, perr
		}
		// (read ended: what it cut short may say so in other words)
		if ctx.Err() == nil && (read.Err() != nil || errors.Is(perr, context.DeadlineExceeded)) {
			out.Late = perr
			in.WhyNot = []string{tListTimedOut.In(i18n.Default())}
		} else if in.WhyNot, err = whyNot(perr); err != nil {
			return out, err
		}
		out.away = awayFor(perr, out.Late != nil, read != ctx && read.Err() != nil)
		var unread *stackUnreadError
		if errors.As(perr, &unread) {
			out.StackUnread = causeForLog(i18n.Default(), unread.err)
		}
	}
	if out.Screen, err = p.webScreenOf(ctx, id, in); err != nil {
		return out, err
	}
	out.Base = out.Preview
	if !out.Screen.Opens {
		out.Preview, out.Base = nil, nil
	}
	return out, nil
}

// layersHeld is WebScreenIn.SignatureHeld of layers approved by one screen of kind: of any of
// them (the approval throws away the latest approval of each).
func (p *Publish) layersHeld(ctx context.Context, changes []string, kind string) (held bool, err error) {
	err = p.store.View(ctx, func(tx ReadTx) error {
		held = false
		for _, change := range changes {
			id, err := storedChange(change)
			if err != nil {
				return err
			}
			ops, err := readOps(tx, id)
			if err != nil {
				return err
			}
			latest := latestOf(ops, kind)
			if slices.ContainsFunc(latest, func(o outbox.Op) bool { return o.State == outbox.Held }) && !p.signedHere(latest) {
				held = true
			}
		}
		return nil
	})
	return held, err
}

// CleanupPlans makes the part of the screen to merge that chooses the cleanup (Cleanup).
type CleanupPlans interface {
	Prepare(ctx context.Context, by actor.Actor, pv readmodel.MergePreview) (*readmodel.CleanupPlan, error)
}

// WithCleanup has the browser's screen to merge offer the cleanup c plans (#258,
// openspec/changes/archive/2026-12-23-pr-followup design-merge.md 2 章). The TUI asks for it itself.
func (p *Publish) WithCleanup(c CleanupPlans) *Publish {
	p.tidy = c
	return p
}

var tWebBaseSettings = i18n.New("リポジトリの中の git の設定を使うので、TUI で選んでください",
	"it uses git settings set inside the repository; choose it in the TUI")

// webCleanup is what may be cleaned up after the merge pv, on the browser's screen: nil
// where nothing cleans up. One that does not read says so and offers nothing: the merge
// itself may be approved.
func (p *Publish) webCleanup(ctx context.Context, by actor.Actor, pv readmodel.MergePreview) *readmodel.CleanupPlan {
	if p.tidy == nil {
		return nil
	}
	plan, err := p.tidy.Prepare(ctx, by, pv)
	if err != nil {
		return &readmodel.CleanupPlan{Unread: termsafe.ErrorText(err)}
	}
	for i := range plan.Items {
		it := &plan.Items[i]
		// As a push (whyNotWeb): what runs by a setting made inside the repository, which an
		// agent in a sandbox may write, is approved in the TUI only.
		if it.Can && it.ByRepoSettings() {
			it.Can, it.On, it.Why = false, false, termsafe.TextOf(tWebBaseSettings.In(i18n.Default()))
		}
	}
	return plan
}

// webScreenOf writes screen in of change id for the browser, showing the threads every
// agent may read (approval show's).
func (p *Publish) webScreenOf(ctx context.Context, id review.ChangeID, in readmodel.ApprovalScreenIn) (readmodel.WebScreen, error) {
	var visible map[string]bool
	err := p.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		v, err := loadView(tx, c)
		if err != nil {
			return err
		}
		visible = v.visibleToAnyAgent()
		return nil
	})
	if err != nil {
		return readmodel.WebScreen{}, err
	}
	return readmodel.WebScreenOf(in, visible), nil
}

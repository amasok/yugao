package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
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
	// Preview is the screen's data (readmodel.PublishPreview, ... as a value) when it
	// opens, nil when it does not.
	Preview any
	Screen  readmodel.WebScreen
	// LastApproval is the id of the change's latest approval ("" for none).
	LastApproval string
	// SignatureHeld: the latest approval has an operation held because its signature does
	// not check (a row the TUI did not approve). Approving it again is the TUI's only
	// (design.md 6.2).
	SignatureHeld bool
}

// WebScreens makes the screens the TUI may open now on every live change of the
// repository (up to MaxWebChanges), for by (user:web). A screen that does not open says
// why; only the store failing, or ctx, is the error.
func (p *Publish) WebScreens(ctx context.Context, by actor.Actor) (WebScreenSet, error) {
	var out WebScreenSet
	if err := actor.Check(by, actor.OpApprove); err != nil {
		return out, err
	}
	var cs []review.Change
	edits := map[review.ChangeID]bool{} // the changes a rewrite's screen is made for
	links := map[review.ChangeID]bool{} // the changes with a live link proposal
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
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	for _, c := range cs {
		// The agent's turn opens no screen but the merge of a published change, and
		// link_pr whoever's turn it is (openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 2 章:
		// nothing is sent, no code is touched).
		if c.Turn != review.TurnUser && (c.State == review.StateOpen || c.IsTheirs()) && !links[c.ID] {
			out.NotYourTurn = append(out.NotYourTurn, headOf(c))
			continue
		}
		if len(out.Screens) >= MaxWebChanges*2 || countChanges(out.Screens) >= MaxWebChanges {
			out.More++
			continue
		}
		for _, kind := range kindsOf(c, edits[c.ID], links[c.ID]) {
			s, err := p.webScreen(ctx, by, c.ID, kind)
			if err != nil {
				return out, err
			}
			out.Screens = append(out.Screens, s)
		}
	}
	return out, nil
}

// WebScreenAgain makes the screen of kind on change again, for by (user:web): what the
// browser's choice is compared with before its passkey's check (design.md 4.2 の 1).
func (p *Publish) WebScreenAgain(ctx context.Context, by actor.Actor, change, kind string) (WebScreenIn, error) {
	if err := actor.Check(by, actor.OpApprove); err != nil {
		return WebScreenIn{}, err
	}
	switch kind {
	case readmodel.ScreenPublish, readmodel.ScreenRespond, readmodel.ScreenMerge, readmodel.ScreenReview, readmodel.ScreenEdit,
		readmodel.ScreenLink:
	default:
		return WebScreenIn{}, i18n.Errorf(tBadScreenQ, kind)
	}
	// The change the browser names: one not of an id's form names none (the store has no
	// such row).
	id, err := storedChange(change)
	if err != nil {
		return WebScreenIn{}, err
	}
	return p.webScreen(ctx, by, id, kind)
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
// rewrites' for edit_pr, every other approval's for the others (againOf).
func latestOf(s opsState, kind string) []outbox.Op {
	edit := kind == readmodel.ScreenEdit
	var latest string
	for _, o := range s.all {
		if (o.ApprovalKind == outbox.ApprovalEdit) == edit {
			latest = o.ApprovalID
		}
	}
	if latest == "" {
		return nil
	}
	return s.byApprov[latest]
}

// webScreen makes one screen of change as the TUI would open it now: approving again
// when the latest approval has a held or a failed operation.
func (p *Publish) webScreen(ctx context.Context, by actor.Actor, id review.ChangeID, kind string) (WebScreenIn, error) {
	change := string(id) // the ref the screens' use cases take
	out := WebScreenIn{Change: change, Kind: kind}
	var again bool
	err := p.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		out.Head = headOf(c)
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
	var perr error
	switch kind {
	case readmodel.ScreenPublish:
		var pv readmodel.PublishPreview
		if pv, perr = p.Prepare(ctx, by, change, again); perr == nil {
			in.Publish, out.Preview = &pv, pv
		}
	case readmodel.ScreenRespond:
		var pv readmodel.RespondPreview
		if pv, perr = p.PrepareRespond(ctx, by, change, again); perr == nil {
			in.Respond, out.Preview = &pv, pv
		}
	case readmodel.ScreenMerge:
		var pv readmodel.MergePreview
		if pv, perr = p.PrepareMerge(ctx, by, change); perr == nil {
			in.Merge, out.Preview = &pv, pv
		}
	case readmodel.ScreenReview:
		var pv readmodel.ReviewPreview
		if pv, perr = p.PrepareReview(ctx, by, change, again); perr == nil {
			in.Review, out.Preview = &pv, pv
		}
	case readmodel.ScreenEdit:
		var pv readmodel.EditPreview
		if pv, perr = p.PrepareEdit(ctx, by, change); perr == nil {
			in.Edit, out.Preview = &pv, pv
		}
	case readmodel.ScreenLink:
		// GitHub read again as the TUI's L reads it (design.md 4.2): of the scope, else the
		// registered repository, never repo_meta alone.
		var pv readmodel.LinkPreview
		if p.sync == nil {
			perr = ErrLinkNoReader
		} else if pv, perr = p.sync.PrepareLink(ctx, by, change); perr == nil {
			in.LinkRead, out.Preview = &pv, pv
		}
	}
	if perr != nil {
		if errors.Is(perr, actor.ErrTUIOnly) || errors.Is(perr, actor.ErrAgentOnly) {
			return out, perr
		}
		why, err := whyNot(perr)
		if err != nil {
			return out, err
		}
		in.WhyNot = why
	}
	var visible map[string]bool
	err = p.store.View(ctx, func(tx ReadTx) error {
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
		return out, err
	}
	out.Screen = readmodel.WebScreenOf(in, visible)
	if !out.Screen.Opens {
		out.Preview = nil
	}
	return out, nil
}

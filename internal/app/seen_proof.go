package app

import (
	"context"
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
)

// seenProof shows, in an approval's transaction, that the user saw what its operations send
// (openspec/changes/archive/2026-12-26-send-all design-approve.md 2.2・4.3): ErrNotSeen when something was not.
// ops[i] are plans' i's. approvalCore.queueAll takes no approval without one, and there are
// three (archtest/send_seen_test.go):
//
//   - Publish.recorded: the TUI's signed records of each thing sent (ApproveAll).
//   - WebProof.given: what the browser's page that approves was given whole.
//   - onOwnScreen: a merge, and layers (two and more) published together, which the TUI shows
//     whole on a screen of their own.
type seenProof func(ctx context.Context, tx ReadTx, plans []groupPlan, ops [][]outbox.Op) error

// recorded is the proof by the TUI's records of what the user saw, of screens (sel's, of kinds).
func (p *Publish) recorded(screens []readmodel.Screen, kinds []screenKind) seenProof {
	return func(ctx context.Context, tx ReadTx, plans []groupPlan, ops [][]outbox.Op) error {
		return p.allSeen(ctx, tx, screens, kinds, plans, ops)
	}
}

// WebSeen are the screens the server gave whole to the page that approves, by their scope:
// each one's change, kind and fingerprint, as a challenge names them.
type WebSeen map[string][]ChallengeItem

// has reports whether it, of scope (compared without case), is among the screens given.
func (w WebSeen) has(scope string, it ChallengeItem) bool {
	for s, items := range w {
		if !strings.EqualFold(s, scope) {
			continue
		}
		for _, x := range items {
			if x == it && it.Fingerprint != "" {
				return true
			}
		}
	}
	return false
}

// given is the proof by what the browser's page was given: the operations made in the
// transaction have the fingerprint of a screen among it. link_pr makes none: its
// fingerprint is the one the core compared with GitHub.
func (w *WebProof) given(scope string) seenProof {
	return func(_ context.Context, _ ReadTx, plans []groupPlan, ops [][]outbox.Op) error {
		for i, gp := range plans {
			it := ChallengeItem{Change: string(gp.change), Kind: gp.kind, Fingerprint: gp.proven}
			if gp.linkAp == nil {
				it.Change, it.Kind = provenScreen(gp.plan)
				it.Fingerprint = readmodel.ApprovalFingerprint(ops[i])
			}
			if !w.seen.has(scope, it) {
				return ErrNotSeen
			}
		}
		return nil
	}
}

// shownAlone is a plan of what the TUI approves on a screen of its own only, which shows all
// it sends: ApproveAll takes none of it.
type shownAlone interface{ alone() bool }

// onOwnScreen is the proof by the TUI's own screens: of nothing but plans of shownAlone.
func onOwnScreen(by actor.Actor) seenProof {
	return func(_ context.Context, _ ReadTx, plans []groupPlan, _ [][]outbox.Op) error {
		for _, gp := range plans {
			if s, ok := gp.plan.(shownAlone); !ok || !s.alone() || by != actor.UserTUI {
				return ErrNotSeen
			}
		}
		return nil
	}
}

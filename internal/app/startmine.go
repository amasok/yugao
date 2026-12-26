package app

import (
	"context"
	"errors"
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Starting from the viewer's own pull request that yugao does not have yet, from the
// cross-repo view's 「自分の PR」 (openspec/changes/archive/2026-12-10-cross-organize design.md 4.2,
// design-read.md 8 章).

// MineReason is why StartMine did not start.
type MineReason int

const (
	MineNotOpen   MineReason = iota // GitHub has no open pull request of that number there
	MineChanged                     // another pull request stands on that head and base now, or it is not the viewer's
	MineLinked                      // a change of yugao is linked to it (MineStartError.ID)
	MineNoBranch                    // the head branch is not here
	MineOtherRepo                   // the repository is not the registered owner/name
)

// StartMineInput is the pull request read by the cross-repo view, to be read again.
type StartMineInput struct {
	Number     int
	Head, Base string
	// Expect is the registered owner/name the pull request was read of: the repository
	// must be that one ("" none).
	Expect string
	// Auto: the user only opened it, and was not asked: it is started only when every
	// condition of linking without asking holds (*AutoLinkMissError when not;
	// openspec/changes/archive/2026-12-26-send-all design-link.md 1 章).
	Auto bool
}

// MineStartError is why a review was not started from a pull request of the viewer.
type MineStartError struct {
	Reason MineReason
	Number int
	Head   string
	Repo   string // MineOtherRepo: the registered owner/name
	ID     string // MineLinked: the change
}

func (e *MineStartError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *MineStartError) Localize(l i18n.Lang) string {
	head := termsafe.Visible(e.Head)
	switch e.Reason {
	case MineNotOpen:
		return tMineNotOpen.F(l, e.Number)
	case MineLinked:
		return tMineLinked.F(l, e.Number)
	case MineNoBranch:
		return tMineNoBranch.F(l, head, head)
	case MineOtherRepo:
		return tMineOtherRepo.F(l, termsafe.Visible(e.Repo))
	}
	return tMineChanged.F(l, e.Number)
}

var (
	tMineNotOpen   = i18n.New("PR #%d は開いていません", "PR #%d is not open")
	tMineChanged   = i18n.New("PR #%d が変わりました。N で選び直してください", "PR #%d changed; choose again with N")
	tMineLinked    = i18n.New("PR #%d はもう yugao の変更とつながっています", "PR #%d is already connected to a yugao change")
	tMineNoBranch  = i18n.New("手元に %s のブランチがありません (git fetch と git switch %s のあとで始めてください)", "there is no local branch %s (run git fetch and git switch %s, then start)")
	tMineOtherRepo = i18n.New("このリポジトリは登録の %s と違うので始めません", "this repository is not the registered %s: not starting")
)

// StartMine starts a review of the viewer's pull request in.Number, read again from
// GitHub by its head and base (N reads only the newest 50, and so could not start from
// an old one), and links it, as StartFromPR does. Nothing is started when it is not open,
// is not the viewer's, was linked meanwhile, has no branch here, or the repository is not
// the registered one. GitHub is only read.
func (s *Sync) StartMine(ctx context.Context, by actor.Actor, in StartMineInput) (review.Change, readmodel.SyncResult, error) {
	fail := func(err error) (review.Change, readmodel.SyncResult, error) {
		return review.Change{}, readmodel.SyncResult{}, err
	}
	if err := actor.Check(by, actor.OpLinkPR); err != nil {
		return fail(err)
	}
	if s.signer == nil {
		return fail(ErrNoSigner)
	}
	owner, name, err := s.identity(ctx)
	if err != nil {
		return fail(err)
	}
	if in.Expect != "" && !strings.EqualFold(owner+"/"+name, in.Expect) {
		return fail(&MineStartError{Reason: MineOtherRepo, Number: in.Number, Head: in.Head, Repo: in.Expect})
	}
	if in.Auto {
		if err := actor.Check(by, actor.OpAutoLink); err != nil {
			return fail(err)
		}
		return s.startMineAuto(ctx, by, in, owner, name)
	}
	expect := in.Expect
	if expect == "" {
		expect = owner + "/" + name
	}
	prs, err := s.reader.FindOpenPRs(ctx, owner, name, in.Head, in.Base)
	if err != nil {
		return fail(err)
	}
	var pr *review.OpenPR
	for i := range prs {
		if prs[i].Number == in.Number {
			pr = &prs[i]
		}
	}
	switch {
	case pr == nil && len(prs) == 0:
		return fail(&MineStartError{Reason: MineNotOpen, Number: in.Number, Head: in.Head})
	case pr == nil, !pr.ByViewer, pr.Head != in.Head, pr.Base != in.Base, pr.Head == pr.Base:
		return fail(&MineStartError{Reason: MineChanged, Number: in.Number, Head: in.Head})
	}
	linked := ""
	if err := s.store.View(ctx, func(tx ReadTx) error {
		cs, err := tx.Changes()
		if err != nil {
			return err
		}
		for _, c := range cs {
			if c.State != review.StateClosed && c.PRNumber == pr.Number {
				linked = string(c.ID)
			}
		}
		return nil
	}); err != nil {
		return fail(err)
	}
	if linked != "" {
		return fail(&MineStartError{Reason: MineLinked, Number: pr.Number, Head: pr.Head, ID: linked})
	}
	if err := s.git.CheckBranch(ctx, pr.Head); err == nil {
		_, err := s.git.BranchOID(ctx, pr.Head)
		var gone *review.NoBranchError
		if errors.As(err, &gone) {
			return fail(&MineStartError{Reason: MineNoBranch, Number: pr.Number, Head: pr.Head})
		}
		if err != nil {
			return fail(err) // a git that failed does not say the branch is not here
		}
	}
	// A live change of the head that is not linked to this pull request is an ExistsError
	// (the caller opens it).
	return s.startFromPR(ctx, by, *pr, onlyRepo(expect), nil)
}

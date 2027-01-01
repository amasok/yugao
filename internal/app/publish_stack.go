package app

import (
	"bytes"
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

// Publishing the layers of a stack that have no pull request yet, from the bottom up to the
// one the user looks at, approved once (openspec/changes/archive/2026-12-25-stacked-prs design-github.md 4 章).
// What each layer sends is what publishing it alone would (localPublish, asShown and
// outbox.Op.PublishLayer); here is what binds them: a layer's base is the branch of the one
// below at the head approved of it, GitHub gets the one below first, and at the end they
// are put in a stack of GitHub's.

// What a layer that is not ready to go over the one below it is refused as; the screen names
// the two branches (notOnBelow, nothingOnBelow).
var (
	errNotOnBelow     = i18n.Errorf(tALayerNotOnBelow)
	errNothingOnBelow = i18n.Errorf(tALayerNothingOnBelow)
)

func notOnBelow(head, below termsafe.Text) error {
	return &keyedError{errNotOnBelow, i18n.Errorf(tNotOnBelow, head, below)}
}

func nothingOnBelow(head, below termsafe.Text) error {
	return &keyedError{errNothingOnBelow, i18n.Errorf(tNothingOnBelow, head, below)}
}

// layerError is err, which stopped the layer whose branch is head, named before err's words.
// A server's log has err's alone (ForLog).
type layerError struct {
	head string // as it is shown
	err  error
}

func (e *layerError) Error() string { return e.Localize(i18n.Default()) }
func (e *layerError) Unwrap() error { return e.err }
func (e *layerError) Localize(l i18n.Lang) string {
	return i18n.Message(l, i18n.Errorf(tOfLayer, e.head, e.err))
}

// The texts of publishing several layers.
var (
	tALayerNotOnBelow     = i18n.New("下の段の今の先頭の上にない段があります", "a layer is not on top of the head of the one below")
	tALayerNothingOnBelow = i18n.New("下の段より先のコミットがない段があります", "a layer has no commit over the one below")
	tNotOnBelow           = i18n.New("%s が、下の %s の今の先頭の上にありません。先に積み直してください (b)",
		"%s is not on top of the head of %s below; stack it again first (b)")
	tTooManyLayers = i18n.New("一度に出せるのは %d 枚までです。下の段から先に出してください",
		"at most %d pull requests can be published at once; publish the lower layers first")
	tNothingOnBelow = i18n.New("%s に、下の %s より先のコミットがありません。コミットしてから出してください",
		"%s has no commit over %s below; commit first")
	tBelowClosed = i18n.New("下の PR #%d が閉じられています。開き直すか、base を変えてから承認し直してください", "the pull request #%d below is closed: open it again, or change the base, then approve again")
	tBelowMerged = i18n.New("下の PR #%d は merge 済みです。base を変えてから承認し直してください", "the pull request #%d below is merged: change the base, then approve again")
	tBelowUnread = i18n.New("下の PR #%d を確かめられません", "the pull request #%d below could not be checked")
	tStackUnseen = i18n.New("GitHub は受け付けましたが、stack になったことを確かめられません", "GitHub took it, but the stack could not be seen there")
	tOfLayer     = i18n.New("%s: %w", "%s: %w")
	tLayerWhy    = i18n.New("%s: %s", "%s: %s")
	tLayersAlone = i18n.New("下の段もいっしょに出す PR は、まとめての承認には入れられません。その画面で承認します (TUI は P)",
		"pull requests published with their lower layers cannot be approved in a group; approve them on their own screen (P in the TUI)")
	tBelowMoved = i18n.New("GitHub の下のブランチ %s が、承認したコミットではありません", "the branch %s below is not at the approved commit on GitHub")

	tNoStackOthers     = i18n.New("下の #%d がほかの人の PR なので、GitHub の stack にはしません", "not put in a GitHub stack: #%d below is another person's pull request")
	tNoStackMiddle     = i18n.New("下の #%d が GitHub の stack のいちばん上ではないので、stack には足しません", "not added to the GitHub stack: #%d below is not its top")
	tNoStackUnverified = i18n.New("下の #%d を確かめられないので、GitHub の stack にはしません", "not put in a GitHub stack: #%d below could not be checked")
	tNoStackUnread     = i18n.New("下の #%[1]d の stack を GitHub から読めません: %[2]s", "the stack of #%[1]d below could not be read from GitHub: %[2]s")
	// (the browser's: the screen made again for the approval is compared with the one shown,
	// and GitHub's error may be in other words each time)
	tNoStackUnreadWeb = i18n.New("下の #%d の stack を GitHub から読めません", "the stack of #%d below could not be read from GitHub")
	tNoStackOff       = i18n.New("このコミットが下の #%d の今の先頭の上に載っていません。stack に足すには、先に積み直してください (TUI の b)",
		"these commits are not on the head of #%d below; to put them in its stack, stack them again first (b in the TUI)")

	tWhyStackLeft = i18n.New("%s の GitHub の stack に入れる所が残っています。TUI のその変更の S で stack の行を送るか、x でやめてください",
		"putting %s in its GitHub stack is left; send the row stack on that change's S in the TUI, or give it up with x, first")

	tStackLeft  = i18n.New("PR は出しました。GitHub の stack にする所だけ残っています: %s", "the pull requests are published; only putting them in a GitHub stack is left: %s")
	tStackBusy  = i18n.New("GitHub が、ほかの依頼でこの stack を書き換えています", "GitHub is changing this stack for another request")
	tAlsoLayers = i18n.NewN("下の %[2]s (%[1]d 枚) に PR がありません。この画面で承認すると、先に出します",
		"%[1]d layer below has no pull request (%[2]s): approving here publishes it first", "%[1]d layers below have no pull request (%[2]s): approving here publishes them first")
)

// ErrLayersAlone is the publishing of several layers asked for in a group: each layer is to
// be looked at on its own screen first.
var ErrLayersAlone = i18n.Errorf(tLayersAlone)

// LayerRemote is what the publishing of several layers asks of GitHub, one step each
// (ghsync/publish_stack.go). i is the layer, from the bottom.
type LayerRemote interface {
	PushLayer(ctx context.Context, v outbox.Verified, i int) outbox.Report
	CreateLayer(ctx context.Context, v outbox.Verified, i int, tokens []string) outbox.Report
	FindLayer(ctx context.Context, v outbox.Verified, i int, tokens []string, firstSent time.Time) outbox.Lookup
	LookLayer(ctx context.Context, v outbox.Verified, i int, prID string) outbox.Seen
	RequestLayer(ctx context.Context, v outbox.Verified, i int, prID string) outbox.Report
	// LookLayers reads the pull requests ids, and the stack the first is in.
	LookLayers(ctx context.Context, v outbox.Verified, ids []string) outbox.StackState
	// MakeStack puts the pull requests made, one a layer, in the stack approved. busy:
	// GitHub is changing the stack, and did nothing.
	MakeStack(ctx context.Context, v outbox.Verified, made []int) (r outbox.Report, busy bool)
}

// layerOf is the layer of change id in o, a publishing of several (-1: none).
func layerOf(o outbox.Op, id review.ChangeID) int {
	if o.PublishStack == nil {
		return -1
	}
	return slices.IndexFunc(o.PublishStack.Layers, func(l outbox.PublishLayer) bool { return l.ChangeID == string(id) })
}

// The screen (Prepare).

// layersUnder is what is under a change that has no pull request.
type layersUnder struct {
	// ids are the layers under it without one, from the bottom, and heads their branches.
	ids   []review.ChangeID
	heads []string
	// stale is why the change, or one of ids over the bottom, is not on the one below it.
	stale error
	// off: with no ids, the change is not on the head this repository knows of the layer right
	// below it, one with a pull request (what a sync or a commit here moved it to).
	off bool
	// under are the layers under those, from the one right below; trunk is under them all.
	under []readmodel.StackLayer
	trunk termsafe.Text
}

// layersUnder reads what is under change id, one's own without a pull request, from the
// store as it is.
func (p approvalLocal) layersUnder(ctx context.Context, id review.ChangeID, now time.Time) (layersUnder, error) {
	var out layersUnder
	var entries []readmodel.StackEntry
	if err := p.store.View(ctx, func(tx ReadTx) error {
		var err error
		entries, err = stackEntries(tx, now, nil)
		return err
	}); err != nil {
		return out, err
	}
	layers, trunk := downFrom(entries, string(id))
	if len(layers) == 0 {
		return out, nil
	}
	heads := map[string]string{} // (whole: a layer's Head is cut for the screen)
	for _, e := range entries {
		heads[e.Node.ChangeID] = e.Node.Head
	}
	out.trunk = trunk
	upper := layers[0]
	for i, l := range layers[1:] { // from the top down
		lid, err := review.ParseChangeID(l.ChangeID)
		if err != nil || l.Section != readmodel.StackSectionLocal || l.State != readmodel.StackBeforePR {
			out.under = layers[1+i:]
			out.off = i == 0 && upper.Stale != ""
			break
		}
		if upper.Stale != "" {
			out.stale = notOnBelow(upper.Head, l.Head)
		}
		out.ids, out.heads = append(out.ids, lid), append(out.heads, heads[l.ChangeID])
		upper = l
	}
	slices.Reverse(out.ids)
	slices.Reverse(out.heads)
	return out, nil
}

// downFrom is change id and what is under it down to the trunk, each layer as its own stack
// has it: a stack as shown ends at the layer it branches off, or where the one under it
// was cut, and that layer's own goes on from there.
func downFrom(entries []readmodel.StackEntry, id string) (layers []readmodel.StackLayer, trunk termsafe.Text) {
	stacks := readmodel.StacksOf(entries)
	seen := map[string]bool{}
	for {
		st := stacks[id]
		if st == nil {
			// Alone over a stack cut: in none itself.
			below := cutUnder(entries, stacks, id)
			if below == "" || seen[id] {
				return layers, trunk
			}
			seen[id] = true
			layers = append(layers, readmodel.StackLayer{ChangeID: id})
			id = below
			continue
		}
		at := slices.IndexFunc(st.Layers, func(l readmodel.StackLayer) bool { return l.ChangeID == id })
		if at < 0 {
			return layers, trunk
		}
		seen[id], trunk = true, st.Trunk
		layers = append(layers, st.Layers[at])
		under := st.Layers[at+1:]
		if len(under) == 0 {
			if id = cutUnder(entries, stacks, id); id == "" || seen[id] {
				return layers, trunk
			}
			continue
		}
		if id = under[0].ChangeID; stacks[id] == nil || seen[id] {
			return append(layers, under...), trunk
		}
	}
}

// cutUnder is the change that id, the bottom of its stack as shown, sits on: the top of a
// stack cut there for its length ("" when there is none).
func cutUnder(entries []readmodel.StackEntry, stacks map[string]*readmodel.Stack, id string) string {
	i := slices.IndexFunc(entries, func(e readmodel.StackEntry) bool { return e.Node.ChangeID == id })
	if i < 0 {
		return ""
	}
	for _, e := range entries {
		st := stacks[e.Node.ChangeID]
		if e.Node.Head == entries[i].Node.Base && !e.Node.Fork && st != nil && st.Cut && st.Position == st.Size {
			return e.Node.ChangeID
		}
	}
	return ""
}

// keepsStack reports whether what stopped of s was to put change id in a stack of GitHub's:
// approved again it still is, also when id alone is left of it.
func keepsStack(s opsState, id review.ChangeID) bool {
	return slices.ContainsFunc(s.stuck, func(o outbox.Op) bool { return o.PublishStack != nil && o.PublishStack.Stack && layerOf(o, id) >= 0 })
}

// stackedAll reports whether o, a publishing with a stack, has the pull requests of all its
// layers made: only putting them in the stack is left of it, or it is done.
func stackedAll(o outbox.Op) bool {
	return o.PublishStack != nil && o.PublishStack.Stack && o.Result.Made >= len(o.PublishStack.Layers)
}

// stackLeft reports whether o stopped (held or failed) with only the stack left. An approval
// to respond neither waits for it nor throws it away: only the user does
// (openspec/changes/archive/2026-12-26-stack-add-one design.md 5.3).
func stackLeft(o outbox.Op) bool {
	return stackedAll(o) && (o.State == outbox.Held || o.State == outbox.Failed)
}

// forRespond is s as an approval to respond looks at it: without what is left of a stack.
func (s opsState) forRespond() opsState {
	if !slices.ContainsFunc(s.all, stackLeft) {
		return s
	}
	out := opsStateOf(slices.DeleteFunc(slices.Clone(s.all), stackLeft))
	out.blocking, out.artifacts, out.newest, out.byApprov = s.blocking, s.artifacts, s.newest, s.byApprov
	out.counted, out.linkAwaiting = s.counted, s.linkAwaiting
	out.left = slices.DeleteFunc(slices.Clone(s.all), func(o outbox.Op) bool { return !stackLeft(o) })
	return out
}

// whyStackLeft is other, why something is kept waiting by ops, in words that say where to go
// when only what is left of a stack does: it is on the list of its topmost layer alone.
func whyStackLeft(ops []outbox.Op, other error) error {
	head := ""
	for _, o := range ops {
		switch {
		case o.State.Finished(), artifactSetAside(o):
		case stackLeft(o):
			head = o.PublishStack.Layers[len(o.PublishStack.Layers)-1].Head
		default:
			return other
		}
	}
	if head == "" {
		return other
	}
	return &keyedError{other, i18n.Errorf(tWhyStackLeft, termsafe.TextOf(head))}
}

// stackOne puts in out, the screen of change id published alone, whether it may go in a
// stack with the pull request right below it (design.md 2.3): no Stack when there is nothing
// of the user's own to stack on, and Why when it cannot be. Nothing here keeps the pull
// request from being made: what GitHub did not tell is a Why too.
func (p *Publish) stackOne(ctx context.Context, by actor.Actor, out readmodel.PublishPreview, st *readmodel.PublishStack, id review.ChangeID, under layersUnder,
	stuck []outbox.Op) (readmodel.PublishPreview, error) {
	lo, l := under.under[0], i18n.Default()
	ask, err := p.local().stackAsk(ctx, id, p.now())
	if err != nil {
		return out, err
	}
	if lo.Section != readmodel.StackSectionMine || lo.Number <= 0 {
		return ask.noStack(out, *st, ""), nil
	}
	switch {
	case lo.State == readmodel.StackMerged:
		why := termsafe.TextOf(tBelowMerged.F(l, lo.Number))
		out.Warnings = append(slices.Clone(out.Warnings), why)
		return ask.noStack(out, *st, why), nil
	case lo.State == readmodel.StackClosed:
		why := termsafe.TextOf(tBelowClosed.F(l, lo.Number))
		out.Warnings = append(slices.Clone(out.Warnings), why)
		return ask.noStack(out, *st, why), nil
	case under.off:
		st.Why = termsafe.TextOf(tNoStackOff.F(l, lo.Number))
	default:
		if err := p.stackWith(ctx, st, under.under); ctx.Err() != nil {
			return out, ctx.Err()
		} else if err != nil {
			st.CanStack, st.Why = false, termsafe.TextOf(tNoStackUnread.F(l, lo.Number, termsafe.ErrorText(err)))
			if by == actor.UserWeb {
				st.Why, st.Unread = termsafe.TextOf(tNoStackUnreadWeb.F(l, lo.Number)), causeForLog(l, err)
			}
		}
	}
	st.Advice = ask.on(*st)
	first, chosen := stackFirst(*st, id, stuck)
	st.Advice.Kept = chosen && st.Advice.Used()
	st.Stack = st.CanStack && first
	out.Stack = st
	return out, nil
}

// stackUnreadError is err, in its words, which kept the stack under several layers from being
// read: their screen does not open (WebScreenIn.StackUnread).
type stackUnreadError struct{ err error }

func (e *stackUnreadError) Error() string               { return e.err.Error() }
func (e *stackUnreadError) Unwrap() error               { return e.err }
func (e *stackUnreadError) Localize(l i18n.Lang) string { return i18n.Message(l, e.err) }

// causeForLog is what of err, of a read of GitHub, a log may keep: which of the known errors
// it is, what its kind says of itself (LogCause: a status) or the error a keyedError stands
// for, else its type alone. Its own words may name a repository, a login or a proxy with its
// password.
func causeForLog(l i18n.Lang, err error) termsafe.Text {
	for _, known := range append([]error{context.DeadlineExceeded}, knownCauses...) {
		if errors.Is(err, known) {
			return termsafe.TextOf(i18n.Message(l, known))
		}
	}
	var c interface{ LogCause() string }
	if errors.As(err, &c) {
		return termsafe.TextOf(c.LogCause())
	}
	var k *keyedError
	if errors.As(err, &k) && k.err != nil {
		return ForLog(l, k.err)
	}
	return termsafe.TextOf(fmt.Sprintf("%T", err))
}

// alone is out, the screen of change id with nothing of a stack under it, as the list of what
// to send and the browser show it (stackAsk.noStack).
func (p *Publish) alone(ctx context.Context, out readmodel.PublishPreview, id review.ChangeID) (readmodel.PublishPreview, error) {
	ask, err := p.local().stackAsk(ctx, id, p.now())
	if err != nil {
		return out, err
	}
	return ask.noStack(out, readmodel.PublishStack{Layers: []readmodel.PublishPreview{out}, Trunk: out.Base, Size: 1}, ""), nil
}

// stackFirst is whether change id, published alone, goes in the stack st when the user chose
// nothing on the screen: as the approval that stopped had it (chosen), else as the agent's
// proposal that fits has it (st.Advice), else on top of the stack the pull request right
// below is in, and not to make a new one.
func stackFirst(st readmodel.PublishStack, id review.ChangeID, stuck []outbox.Op) (first, chosen bool) {
	for i := len(stuck) - 1; i >= 0; i-- {
		switch o := stuck[i]; {
		case o.PublishStack != nil && layerOf(o, id) >= 0:
			return o.PublishStack.Stack, true
		case o.ApprovalKind == outbox.ApprovalPublish:
			return false, true
		}
	}
	if st.Advice.Used() {
		return st.Advice.Choice != review.StackNone, false
	}
	return st.AddTo > 0 && len(st.With) == 1, false
}

// prepareLayers is the screen to publish change id with the layers under it; one: with whether
// it goes in a stack when it is alone too (stackOne).
func (p *Publish) prepareLayers(ctx context.Context, by actor.Actor, id review.ChangeID, under layersUnder, again, one bool) (readmodel.PublishPreview, error) {
	var none readmodel.PublishPreview
	if len(under.ids)+1 > outbox.MaxPublishLayers {
		return none, i18n.Errorf(tTooManyLayers, outbox.MaxPublishLayers)
	}
	for i, x := range under.ids {
		if _, err := p.refresh(ctx, by, x); err != nil {
			return none, &layerError{under.heads[i], err}
		}
	}
	// The heads read, whether each sits on the one below is asked again.
	was := under.ids
	under, err := p.local().layersUnder(ctx, id, p.now())
	switch {
	case err != nil:
		return none, err
	case !slices.Equal(was, under.ids):
		return none, ErrChanged
	case under.stale != nil:
		return none, under.stale
	}
	var viewer outbox.Viewer
	var repoID string
	var below *layerBelow
	st := &readmodel.PublishStack{Trunk: under.trunk}
	stack, chosen := true, false
	var stuck []outbox.Op // of change id
	for i, x := range append(slices.Clone(under.ids), id) {
		pv, s, err := p.prepareOne(ctx, by, x, below, again && x == id, func(m review.RepoMeta) (outbox.Viewer, string, error) {
			if repoID != "" {
				return viewer, repoID, nil
			}
			var err error
			viewer, repoID, err = p.publishAs(ctx, m)
			return viewer, repoID, err
		})
		if err != nil {
			if x != id {
				err = &layerError{under.heads[i], err}
			}
			return none, err
		}
		st.Layers = append(st.Layers, pv)
		below = &layerBelow{branch: pv.Head.String(), oid: pv.HeadOID}
		stuck = s.stuck
		// Approved again, whether GitHub makes them a stack stays as it was chosen.
		for _, o := range s.stuck {
			if x == id && o.PublishStack != nil && layerOf(o, id) == len(o.PublishStack.Layers)-1 {
				stack, chosen = o.PublishStack.Stack, true
			}
		}
	}
	for _, l := range under.under {
		if l.Number > 0 && l.State != readmodel.StackMerged {
			st.Under = append(st.Under, readmodel.PublishUnder{Number: l.Number, Head: l.Head, Mine: l.Section == readmodel.StackSectionMine})
		}
	}
	out := st.Layers[len(st.Layers)-1]
	if one && len(st.Layers) == 1 {
		if len(under.under) == 0 {
			return p.alone(ctx, out, id) // (what was under it went meanwhile)
		}
		return p.stackOne(ctx, by, out, st, id, under, stuck)
	}
	if err := p.stackWith(ctx, st, under.under); err != nil {
		return none, &stackUnreadError{err}
	}
	if len(st.Layers) > 1 {
		// They are made a stack unless the user took it out: only a proposal of none says more.
		ask, err := p.local().stackAsk(ctx, id, p.now())
		if err != nil {
			return none, err
		}
		if ask.choice == review.StackNone {
			st.Advice = ask.on(*st)
			st.Advice.Kept = chosen && st.Advice.Used()
			stack = stack && !st.Advice.Used()
		}
	}
	st.Stack = st.CanStack && stack
	if len(st.Layers) == 1 && (!st.CanStack || len(st.With) == 0) {
		// The last of what stopped, as a pull request of its own: it says why.
		why := st.Why
		if len(under.under) > 0 {
			switch l := under.under[0]; l.State {
			case readmodel.StackMerged:
				why = termsafe.TextOf(tBelowMerged.F(i18n.Default(), l.Number))
			case readmodel.StackClosed:
				why = termsafe.TextOf(tBelowClosed.F(i18n.Default(), l.Number))
			}
		}
		if why != "" {
			out.Warnings = append(slices.Clone(out.Warnings), why)
		}
		return out, nil
	}
	out.Stack = st
	return out, nil
}

// prepareOne is the screen of one layer, on below. as gives who publishes.
func (p *Publish) prepareOne(ctx context.Context, by actor.Actor, id review.ChangeID, below *layerBelow, again bool,
	as func(review.RepoMeta) (outbox.Viewer, string, error)) (readmodel.PublishPreview, opsState, error) {
	var none readmodel.PublishPreview
	c, m, s, err := p.local().load(ctx, id)
	if err != nil {
		return none, s, err
	}
	// What stopped of a layer below is approved again with it: the screen shows it.
	l, err := p.local().on(below).localPublish(ctx, by, c, m, s, again || len(s.stuck) > 0, nil)
	if err != nil {
		return none, s, err
	}
	viewer, repoID, err := as(m)
	if err != nil {
		return none, s, err
	}
	pv, err := p.completePublish(ctx, l, viewer, repoID, below != nil)
	return pv, s, err
}

// stackWith puts in st whether GitHub may make the layers a stack, and with what of under,
// the layers under them (design-github.md 4.1): on top of the stack whose top the one
// right below is; or a new one, with the user's own pull requests under them that are in
// none. Another person's pull request below makes no stack.
func (p *Publish) stackWith(ctx context.Context, st *readmodel.PublishStack, under []readmodel.StackLayer) error {
	under = slices.Clone(under)
	if i := slices.IndexFunc(under, func(l readmodel.StackLayer) bool { return l.State == readmodel.StackMerged }); i >= 0 {
		under = under[:i]
	}
	st.Size = len(st.Layers)
	if len(under) == 0 {
		st.CanStack = true
		return nil
	}
	no := func(t i18n.Text, n int) error {
		st.Why = termsafe.TextOf(t.F(i18n.Default(), n))
		return nil
	}
	top := under[0]
	if top.Section != readmodel.StackSectionMine {
		return no(tNoStackOthers, top.Number)
	}
	with, err := p.linkedLayers(ctx, under)
	if err != nil {
		return err
	}
	if len(with) == 0 {
		return no(tNoStackUnverified, top.Number)
	}
	gh, err := p.remote.StackPulls(ctx, []string{with[0].NodeID}, with[0].NodeID)
	if err != nil {
		return err
	}
	if gh.Number > 0 {
		open := slices.DeleteFunc(slices.Clone(gh.Pulls), func(x outbox.StackPull) bool { return x.State != review.PROpen })
		switch {
		case !gh.Whole || len(open) == 0:
			return no(tNoStackUnverified, top.Number)
		case open[len(open)-1].NodeID != with[0].NodeID:
			return no(tNoStackMiddle, top.Number)
		}
		st.CanStack, st.AddTo, st.With, st.Size = true, gh.Number, with[:1], len(open)+len(st.Layers)
		return nil
	}
	// In none: every pull request down to the trunk goes in, all the user's own.
	for i, l := range under {
		switch {
		case l.Section != readmodel.StackSectionMine:
			return no(tNoStackOthers, l.Number)
		case i >= len(with):
			return no(tNoStackUnverified, l.Number)
		}
	}
	ids := make([]string, 0, len(with))
	for _, w := range with {
		ids = append(ids, w.NodeID)
	}
	if gh, err = p.remote.StackPulls(ctx, ids, ids[len(ids)-1]); err != nil {
		return err
	}
	for i, w := range with {
		j := slices.IndexFunc(gh.Asked, func(x outbox.StackPull) bool { return x.NodeID == w.NodeID })
		if j < 0 || gh.Asked[j].State != review.PROpen || !gh.Asked[j].Mine || gh.Asked[j].Branch != w.Head.String() ||
			i > 0 && !pullInto(gh.Asked, with[i-1].NodeID, w.Head.String()) {
			return no(tNoStackUnverified, w.Number)
		}
	}
	size := len(with)
	if gh.Number > 0 {
		// The lowest are in one, those over them in none (made by an approval that stopped):
		// these are added to it too.
		open := slices.DeleteFunc(slices.Clone(gh.Pulls), func(x outbox.StackPull) bool { return x.State != review.PROpen })
		top := -1
		if gh.Whole && len(open) > 0 {
			top = slices.IndexFunc(with, func(w readmodel.PublishWith) bool { return w.NodeID == open[len(open)-1].NodeID })
		}
		if top < 0 {
			return no(tNoStackMiddle, with[len(with)-1].Number)
		}
		st.AddTo, with, size = gh.Number, with[:top+1], len(open)+top
	}
	slices.Reverse(with)
	st.CanStack, st.With, st.Size = true, with, size+len(st.Layers)
	return nil
}

// pullInto reports whether the pull request node, as read, goes into branch.
func pullInto(read []outbox.StackPull, node, branch string) bool {
	return slices.ContainsFunc(read, func(x outbox.StackPull) bool { return x.NodeID == node && x.BaseBranch == branch })
}

// linkedLayers are the pull requests of layers, from the first, as far as each is of a
// change of the user's own whose signed link checks out.
func (p *Publish) linkedLayers(ctx context.Context, layers []readmodel.StackLayer) ([]readmodel.PublishWith, error) {
	var out []readmodel.PublishWith
	err := p.store.View(ctx, func(tx ReadTx) error {
		out = nil
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		for _, l := range layers {
			id, err := review.ParseChangeID(l.ChangeID)
			if err != nil {
				return nil
			}
			c, err := tx.Change(id)
			if err != nil {
				return err
			}
			if !p.ownPull(c, m) {
				return nil
			}
			link := review.LinkOf(c, m)
			out = append(out, readmodel.PublishWith{Number: link.Number, NodeID: link.NodeID, Head: termsafe.TextOf(c.HeadBranch)})
		}
		return nil
	})
	return out, err
}

// ownPull reports whether c is the user's own, published, with a link that checks out.
func (p *Publish) ownPull(c review.Change, m review.RepoMeta) bool {
	return !c.IsTheirs() && c.State == review.StatePublished && linkVerified(p.linker, c, m)
}

// The approval (layersPlan).

// layersPlan is an approval to publish several layers, checked before its transaction (as
// publishPlan).
type layersPlan struct {
	p        *Publish
	in       ApproveInput
	id       review.ChangeID
	layers   []review.ChangeID
	picked   [][]readmodel.PublishReviewer
	token    string
	apID, op string
	now      time.Time
}

func (p *Publish) planLayers(ctx context.Context, in ApproveInput, now time.Time) (approvalPlan, error) {
	id, err := p.changeID(ctx, in.Change)
	if err != nil {
		return nil, err
	}
	if in.ViewerID == "" || in.RepoID == "" || len(in.Layers) == 0 || len(in.Layers) == 1 && (!in.Stack || len(in.With) == 0) || len(in.Layers) > outbox.MaxPublishLayers {
		return nil, ErrChanged
	}
	if n := len(in.With); n > 0 && in.With[n-1].Head.String() != in.Layers[0].Base {
		return nil, ErrChanged // (the lowest layer shown is not among them)
	}
	pl := &layersPlan{p: p, in: in, id: id, now: now}
	for _, l := range in.Layers {
		lid, err := review.ParseChangeID(l.Change)
		if err != nil {
			return nil, ErrChanged
		}
		// One push and one account for all of them.
		if l.Repo != in.Repo || l.PushURL != in.PushURL || l.ViewerID != in.ViewerID || l.RepoID != in.RepoID || len(l.Layers) > 0 {
			return nil, ErrChanged
		}
		picked, err := pickedOf(l.Reviewers)
		if err != nil {
			return nil, &layerError{termsafe.Visible(l.Head), err}
		}
		pl.layers, pl.picked = append(pl.layers, lid), append(pl.picked, picked)
	}
	if pl.layers[len(pl.layers)-1] != id {
		return nil, ErrChanged
	}
	if pl.token, err = p.token(); err != nil {
		return nil, err
	}
	if pl.apID, err = p.newID(outbox.PrefixApproval); err != nil {
		return nil, err
	}
	if pl.op, err = p.newID(outbox.PrefixOp); err != nil {
		return nil, err
	}
	return pl, nil
}

func (pl *layersPlan) at() time.Time { return pl.now }

func (pl *layersPlan) screen() (review.ChangeID, string) { return pl.id, readmodel.ScreenPublish }

func (pl *layersPlan) approves() []review.ChangeID { return pl.layers }

// alone: several layers are approved on a screen of their own (shownAlone); one is a row of
// the list, whose push and texts ApproveAll asks to have been seen.
func (pl *layersPlan) alone() bool { return len(pl.layers) > 1 }

// build compares what the screen showed of each layer, from the bottom, with the changes and
// git as they are now, and makes the one operation of them all, writing nothing.
func (pl *layersPlan) build(ctx context.Context, tx ReadTx, by actor.Actor) ([]outbox.Op, opsState, error) {
	p, in := pl.p, pl.in
	m, _, err := tx.RepoMeta()
	if err != nil {
		return nil, opsState{}, err
	}
	pay := outbox.PublishStackPayload{Owner: m.Owner, Name: m.Name, RepoID: in.RepoID, Remote: m.Remote, Stack: in.Stack}
	var all []outbox.Op // of every layer, each once: what the approval throws away
	seen := map[string]bool{}
	var below *layerBelow
	for i, id := range pl.layers {
		l := in.Layers[i]
		fail := func(err error) ([]outbox.Op, opsState, error) {
			if id != pl.id {
				err = &layerError{termsafe.Visible(l.Head), err}
			}
			return nil, opsState{}, err
		}
		c, err := tx.Change(id)
		if err != nil {
			return fail(err)
		}
		if c.IsTheirs() {
			return fail(ErrChanged)
		}
		s, err := readOps(tx, id)
		if err != nil {
			return fail(err)
		}
		if err := canApprove(c, s, l.Again); err != nil {
			return fail(err)
		}
		if id != pl.id && by != actor.UserTUI { // (queue looks at pl's own, and at all of them in the TUI)
			if err := inGroup(ctx, tx, p.git, id, readmodel.ScreenPublish); err != nil {
				return fail(err)
			}
		}
		for _, o := range s.all {
			if !seen[o.ID] {
				seen[o.ID] = true
				all = append(all, o)
			}
		}
		cur, users, teams, err := p.asShown(ctx, p.local().on(below), c, m, l, pl.picked[i])
		if err != nil {
			return fail(err)
		}
		if i > 0 && (cur.PushURL != pay.PushURL || cur.PushRuns != pay.PushRuns || cur.Lang != pay.Lang) {
			return fail(ErrChanged) // git was written between two of these readings
		}
		pay.Layers = append(pay.Layers, outbox.PublishLayer{ChangeID: string(id), Users: users, Teams: teams})
		pay.SetLayer(i, cur)
		below = &layerBelow{branch: cur.HeadBranch, oid: cur.HeadOID}
	}
	if in.Stack {
		if len(in.With) == 0 {
			if err := onNoPull(tx, in.Layers[0].Base); err != nil {
				return nil, opsState{}, err
			}
		}
		pay.AddTo = in.AddTo
		for _, w := range in.With {
			if err := p.checkWith(tx, m, w); err != nil {
				return nil, opsState{}, err
			}
			pay.With = append(pay.With, outbox.StackPR{Number: w.Number, NodeID: w.NodeID, Branch: w.Head.String()})
		}
	}
	ops, err := outbox.NewPublishStackApproval(outbox.PublishStackApproval{ApprovalID: pl.apID, ID: pl.op, Token: pl.token, By: by, At: pl.now,
		Viewer: outbox.Viewer{ID: in.ViewerID, Login: in.Viewer}, Stack: pay})
	return ops, opsState{all: all}, err
}

// onNoPull is ErrChanged when base, what the lowest layer goes into, is the branch of a pull
// request not merged: a new stack begins with that one, or there is none (stackWith).
func onNoPull(tx ReadTx, base string) error {
	cs, err := tx.Changes()
	if err != nil {
		return err
	}
	for _, c := range cs {
		if c.HeadBranch != base || c.HeadRepo != "" || c.PRNumber <= 0 || c.State == review.StateClosed {
			continue
		}
		snap, ok, err := tx.PRSnapshot(c.ID)
		if err != nil {
			return err
		}
		if !ok || snap.State != review.PRMerged {
			return ErrChanged
		}
	}
	return nil
}

// checkWith is ErrChanged unless w is still the pull request of a change of the user's own.
func (p *Publish) checkWith(tx ReadTx, m review.RepoMeta, w readmodel.PublishWith) error {
	cs, err := tx.Changes()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(cs, func(c review.Change) bool {
		return c.PRNodeID == w.NodeID && c.PRNumber == w.Number && c.HeadBranch == w.Head.String() && p.ownPull(c, m)
	}) {
		return ErrChanged
	}
	return nil
}

// The sending.

// sendLayers sends j's operation, the layers of a stack from the bottom (design-github.md
// 4.3), verified by sendOne. A layer whose change is linked to its pull request (signed,
// each time one is made) is through but for its review request; one that may have been made is
// looked for first; the rest must be what was approved, with GitHub's branch below at the
// approved commit, right before each push. The first that fails stops it: nothing above it is
// sent, and the next send goes on from there.
func (p *sender) sendLayers(ctx context.Context, j sendJob) (bool, string, error) {
	o, res := j.v.Op(), j.res
	pay := o.PublishStack
	switch {
	case pay == nil || !outbox.LayersMatch(o) || outbox.PublishStackDigest(*pay, o.Viewer.ID) != o.Digest:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrBadSignature.Error()}, res)
	case !outbox.ValidBodyLang(pay.Lang):
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrBadLang.Error()}, res)
	}
	if handled, done, msg, err := p.begin(ctx, &o, false, res); handled {
		return done, msg, err
	}
	s := &layersSend{p: p, v: j.v, o: o, pay: *pay, m: j.m, res: res}
	s.note(o.Result.Warning) // what an earlier send said: the layers it was of do not say it again
	r, err := s.run(ctx)
	if err != nil {
		return false, "", err
	}
	return p.finish(ctx, s.o, r, res)
}

// layersSend is one send of the layers of an operation.
type layersSend struct {
	p   *sender
	v   outbox.Verified
	o   outbox.Op // the operation as it goes on (its row, but for what is signed)
	pay outbox.PublishStackPayload
	m   review.RepoMeta
	res *readmodel.SendResult

	checked bool // the layers not made were compared with what is there now
	made    []review.PRLink
	notes   []string // what did not stop it
}

// run sends what is left, and says what came of it.
func (s *layersSend) run(ctx context.Context) (outbox.Report, error) {
	for i, l := range s.pay.Layers {
		r, stop, err := s.layer(ctx, i)
		if err != nil {
			return r, err
		}
		if stop {
			r.Message = termsafe.String(tLayerWhy.F(i18n.Default(), l.Head, r.Message))
			return r, nil
		}
	}
	if err := s.allMade(ctx); err != nil {
		return outbox.Report{}, err
	}
	r := outbox.Report{Outcome: outbox.Sent}
	if s.pay.Stack {
		r = s.stack(ctx)
		if r.Outcome != outbox.Sent {
			r.Message = termsafe.String(tStackLeft.F(i18n.Default(), r.Message))
			return r, nil
		}
		s.res.InStack = len(s.pay.Layers) + len(s.pay.With)
		for i, x := range s.res.Published {
			s.res.Published[i].InStack = x.InStack || slices.Contains(outbox.ChangesOf(s.o), x.ChangeID)
		}
	}
	r.Result.Through, r.Result.Made = len(s.pay.Layers), len(s.pay.Layers)
	r.Result.Warning = s.warning()
	return r, nil
}

// allMade records that every layer has its pull request, one linked by another way than this
// send too: that only the stack is left is told by it (stackLeft). Only once all are there:
// what is kept to look for a pull request that may have been made is dropped with it.
func (s *layersSend) allMade(ctx context.Context) error {
	n := len(s.pay.Layers)
	if s.o.Result.Made >= n {
		return nil
	}
	now := s.p.now()
	return s.write(ctx, func(_ Tx, o *outbox.Op) error { o.LayerMade(n, now); return nil })
}

// layer sends layer i: stop, the operation ends with r.
func (s *layersSend) layer(ctx context.Context, i int) (r outbox.Report, stop bool, err error) {
	l := s.pay.Layers[i]
	c, tokens, err := s.read(ctx, l.ChangeID)
	if err != nil {
		return r, true, err
	}
	link := review.LinkOf(c, s.m)
	switch {
	case c.IsTheirs():
		return s.moved(outbox.ErrBadSignature.Error())
	case linkVerified(s.p.linker, c, s.m) && strings.EqualFold(link.Owner, s.pay.Owner) && strings.EqualFold(link.Name, s.pay.Name):
		if c.HeadBranch != l.Head || c.BaseBranch != l.Base {
			return s.moved(tLinkChanged.In(i18n.Default()))
		}
	default:
		if r, stop, err := s.make(ctx, i, c, tokens); stop || err != nil {
			return r, true, err
		}
		if c, _, err = s.read(ctx, l.ChangeID); err != nil {
			return r, true, err
		}
		link = review.LinkOf(c, s.m)
	}
	s.made = append(s.made, link)
	return s.request(ctx, i, link)
}

func (s *layersSend) moved(why string) (outbox.Report, bool, error) {
	return outbox.Report{Outcome: outbox.Moved, Message: why}, true, nil
}

// read is change id now, with the markers of every create of it.
func (s *layersSend) read(ctx context.Context, id string) (c review.Change, tokens []string, err error) {
	err = s.p.store.View(ctx, func(tx ReadTx) error {
		cid, err := storedChange(id)
		if err != nil {
			return err
		}
		if c, err = tx.Change(cid); err != nil {
			return err
		}
		ops, err := readOps(tx, cid)
		tokens = ops.tokens()
		return err
	})
	return c, tokens, err
}

// make pushes layer i, of change c, and makes its pull request, or finds the one an earlier
// send made, and links the change to it.
func (s *layersSend) make(ctx context.Context, i int, c review.Change, tokens []string) (r outbox.Report, stop bool, err error) {
	p := s.p
	var gh LayerRemote = p.remote
	say := func(t i18n.Text) string { return t.In(i18n.Default()) }
	// Linked, but not by a signature that checks out: the pull request is looked for too.
	if s.o.Verify || c.State == review.StatePublished {
		lk := gh.FindLayer(ctx, s.v, i, tokens, s.o.FirstSentAt)
		switch {
		case lk.Found != nil:
			return s.link(ctx, i, *lk.Found, true)
		case lk.Failed != nil:
			return *lk.Failed, true, nil
		case lk.Moved:
			return s.moved(say(tRepoMoved))
		case !lk.Complete:
			return outbox.Report{Outcome: outbox.Retryable, Message: say(tLookingIncomplete)}, true, nil
		case !s.o.FirstSentAt.IsZero() && p.remote.Now().Sub(s.o.FirstSentAt) < outbox.ResendAfter:
			return outbox.Report{Outcome: outbox.NotSent, Message: say(tLooking)}, true, nil
		}
	}
	if c.State != review.StateOpen {
		return s.moved(say(tLinkChanged))
	}
	if r, stop, err := s.asApproved(ctx, i); stop || err != nil {
		return r, true, err
	}
	if v := p.viewerNow(ctx, s.o); v != nil {
		return *v, true, nil
	}
	if r, stop := s.base(ctx, i); stop {
		return r, true, nil
	}
	if r = gh.PushLayer(ctx, s.v, i); r.Outcome != outbox.Sent {
		return r, true, nil
	}
	s.note(r.Result.Warning)
	if err := s.write(ctx, func(_ Tx, o *outbox.Op) error {
		o.Result.Warning = s.warning()
		o.SentFirst(p.remote.Now())
		return nil
	}); err != nil {
		return r, true, err
	}
	if r = gh.CreateLayer(ctx, s.v, i, tokens); r.Outcome != outbox.Sent {
		return r, true, nil
	}
	return s.link(ctx, i, r.Result, r.Found)
}

// base checks what GitHub has under layer i right before its push: for the bottom one the base
// approved (githubBase), for another the branch of the layer below, at the approved commit.
func (s *layersSend) base(ctx context.Context, i int) (outbox.Report, bool) {
	p, l := s.p, s.pay.Layers[i]
	notRead := func(err error) (outbox.Report, bool) {
		return outbox.Report{Outcome: outbox.NotSent, Message: termsafe.ErrorText(err).String()}, true
	}
	if i == 0 {
		refuse, err := githubBase(ctx, p.reads, p.git, s.m, s.pay.PushURL, l.Base, l.BaseOID)
		switch {
		case err != nil:
			return notRead(err)
		case refuse != nil:
			return outbox.Report{Outcome: outbox.Moved, Message: termsafe.String(i18n.Message(i18n.Default(), refuse))}, true
		}
		if n := len(s.pay.With); n > 0 {
			return s.belowOpen(ctx, review.PRLink{Number: s.pay.With[n-1].Number, NodeID: s.pay.With[n-1].NodeID})
		}
		return outbox.Report{}, false
	}
	oid, found, err := p.reads.RemoteBranch(ctx, s.pay.PushURL, l.Base)
	switch {
	case err != nil:
		return notRead(err)
	case !found || oid != l.BaseOID:
		return outbox.Report{Outcome: outbox.Moved, Message: termsafe.String(tBelowMoved.F(i18n.Default(), l.Base))}, true
	}
	return s.belowOpen(ctx, s.made[i-1])
}

// belowOpen stops the layer over pull request below unless that one is open: its branch may
// be there though it was closed or merged.
func (s *layersSend) belowOpen(ctx context.Context, below review.PRLink) (outbox.Report, bool) {
	var gh LayerRemote = s.p.remote
	l := i18n.Default()
	st := gh.LookLayers(ctx, s.v, []string{below.NodeID})
	if st.Failed != nil {
		return *st.Failed, true
	}
	i := slices.IndexFunc(st.Asked, func(x outbox.StackPull) bool { return x.NodeID == below.NodeID })
	switch {
	case i < 0:
		return outbox.Report{Outcome: outbox.Retryable, Message: tBelowUnread.F(l, below.Number)}, true
	case st.Asked[i].State == review.PRMerged:
		return outbox.Report{Outcome: outbox.Moved, Message: tBelowMerged.F(l, below.Number)}, true
	case st.Asked[i].State != review.PROpen:
		return outbox.Report{Outcome: outbox.Moved, Message: tBelowClosed.F(l, below.Number)}, true
	}
	return outbox.Report{}, false
}

// asApproved compares the layers from i, none of them made, with the changes and git as they
// are now: at the first, all of them, so that nothing is sent when one above changed;
// then each again right before it is sent.
func (s *layersSend) asApproved(ctx context.Context, i int) (outbox.Report, bool, error) {
	to := i + 1
	if !s.checked {
		s.checked, to = true, len(s.pay.Layers)
	}
	cur := s.pay
	cur.Layers = slices.Clone(s.pay.Layers)
	for ; i < to; i++ {
		l := s.pay.Layers[i]
		c, _, err := s.read(ctx, l.ChangeID)
		if err != nil {
			return outbox.Report{}, true, err
		}
		var below *layerBelow
		if i > 0 {
			below = &layerBelow{branch: s.pay.Layers[i-1].Head, oid: s.pay.Layers[i-1].HeadOID}
		}
		f, _, err := s.p.loc.on(below).current(ctx, c, s.m)
		if err != nil {
			return s.moved(termsafe.String(tLayerWhy.F(i18n.Default(), l.Head, changedAfterErr(err))))
		}
		// Chosen on the screen, and not read again.
		f.Draft, f.TaskLink, f.Lang = l.Draft, l.TaskLink, s.pay.Lang
		cur.SetLayer(i, f)
		cur.Remote = s.m.Remote
		if outbox.PublishStackDigest(cur, s.o.Viewer.ID) != s.o.Digest {
			return s.moved(changedAfter(joined(outbox.PublishStackChanges(s.pay, cur))))
		}
	}
	return outbox.Report{}, false, nil
}

// write changes the operation's row, being sent, with f, in one transaction: refused when the
// row is no longer the one verified.
func (s *layersSend) write(ctx context.Context, f func(tx Tx, o *outbox.Op) error) error {
	return s.p.store.Update(ctx, func(tx Tx) error {
		cur, err := tx.Op(s.o.ID)
		if err != nil {
			return err
		}
		if cur.State != outbox.Sending || cur.Signature != s.o.Signature || !bytes.Equal(outbox.SignedMessage(cur), outbox.SignedMessage(s.o)) {
			return outbox.ErrBadSignature
		}
		if err := f(tx, &cur); err != nil {
			return err
		}
		if err := tx.UpdateOp(cur); err != nil {
			return err
		}
		s.o.Verify, s.o.Attempts, s.o.FirstSentAt, s.o.Result, s.o.UpdatedAt = cur.Verify, cur.Attempts, cur.FirstSentAt, cur.Result, cur.UpdatedAt
		return nil
	})
}

// link links layer i's change to the pull request made of it, signed, as finishCreate does,
// and records that the next one is sent now.
func (s *layersSend) link(ctx context.Context, i int, made outbox.Result, found bool) (outbox.Report, bool, error) {
	l, now := s.pay.Layers[i], s.p.now()
	s.note(made.Warning)
	err := s.write(ctx, func(tx Tx, o *outbox.Op) error {
		id, err := storedChange(l.ChangeID)
		if err != nil {
			return err
		}
		if err := tx.SetPublished(review.PRCreated{ChangeID: id, Number: made.Number, NodeID: made.NodeID, URL: made.URL}, now); err != nil {
			return err
		}
		if err := s.p.signLink(tx, id); err != nil {
			return err
		}
		o.LayerMade(i+1, now)
		o.Result.Warning = s.warning()
		if i == len(s.pay.Layers)-1 {
			return nil // told when the operation ends (sendEvent)
		}
		return tx.AddEvent(review.Event{Kind: review.EventApprovalSent, Approval: review.EventPublishPR, By: review.EventByUser, At: now, ChangeID: id, Count: 1})
	})
	if err != nil {
		return outbox.Report{}, true, err
	}
	url := termsafe.TextOf(made.URL)
	s.res.Published = append(s.res.Published, readmodel.PublishMade{ChangeID: l.ChangeID, Number: made.Number, URL: url})
	s.res.PRNumber, s.res.PRURL, s.res.PRFound = made.Number, url, found
	return outbox.Report{}, false, nil
}

// request asks for the reviews of layer i, whose pull request is link, unless it was. One
// GitHub refuses does not keep the layers above: it is told, and may be asked with S.
func (s *layersSend) request(ctx context.Context, i int, link review.PRLink) (outbox.Report, bool, error) {
	l := s.pay.Layers[i]
	if len(l.Users)+len(l.Teams) == 0 || s.o.Result.Through > i {
		return outbox.Report{}, false, nil
	}
	var gh LayerRemote = s.p.remote
	seen := gh.LookLayer(ctx, s.v, i, link.NodeID)
	switch {
	case seen.Failed != nil:
		return *seen.Failed, true, nil
	case !seen.Found || seen.PullRequestID != link.NodeID:
		return s.moved(tPRNotRead.In(i18n.Default()))
	}
	if r, moved := outbox.BaseCheck(l.Base, seen.BaseBranch); moved {
		return s.moved(r.Message)
	}
	r := gh.RequestLayer(ctx, s.v, i, link.NodeID)
	switch r.Outcome {
	case outbox.Sent:
		s.note(r.Result.Warning)
	case outbox.Refused:
		t := tRequestRefusedS
		if r.Dropped {
			t = tRequestRefused
		}
		s.note(termsafe.String(tLayerWhy.F(i18n.Default(), l.Head, t.F(i18n.Default(), r.Message))))
	default:
		return r, true, nil
	}
	now := s.p.now()
	err := s.write(ctx, func(tx Tx, o *outbox.Op) error {
		o.LayerThrough(i+1, now)
		o.Result.Warning = s.warning()
		if r.Outcome != outbox.Sent {
			return nil
		}
		id, err := storedChange(l.ChangeID)
		if err != nil {
			return err
		}
		asked, _ := s.o.PublishLayer(i, outbox.KindRequest)
		return tx.UseProposals(id, outbox.RequestNames(asked))
	})
	return outbox.Report{}, err != nil, err
}

func (s *layersSend) note(w string) {
	if w != "" && !slices.ContainsFunc(s.notes, func(x string) bool { return strings.Contains(x, w) }) {
		s.notes = append(s.notes, w)
	}
}

// warning is what the sends so far have to say though they went on.
func (s *layersSend) warning() string { return termsafe.Clip(joined(s.notes), outbox.MaxMessage) }

// stackPause is how long after GitHub said it was changing the stack it is asked once more.
const stackPause = 2 * time.Second

// stack puts the pull requests, all made, in a stack of GitHub's, unless they are in it.
func (s *layersSend) stack(ctx context.Context) outbox.Report {
	var gh LayerRemote = s.p.remote
	var ids []string
	var numbers []int
	for _, w := range s.pay.With {
		ids = append(ids, w.NodeID)
	}
	for _, m := range s.made {
		ids, numbers = append(ids, m.NodeID), append(numbers, m.Number)
	}
	for try := 1; ; try++ {
		st := gh.LookLayers(ctx, s.v, ids)
		if st.Failed != nil {
			return *st.Failed
		}
		keepStack(ctx, s.p.store, st, ids[0])
		if r, decided := outbox.StackingCheck(s.pay, st, ids); decided {
			return r
		}
		r, busy := gh.MakeStack(ctx, s.v, numbers)
		switch {
		case busy && try == 1:
			if err := s.p.pause(ctx, stackPause); err != nil {
				return outbox.Report{Outcome: outbox.NotSent, Message: termsafe.ErrorText(err).String()}
			}
			continue
		case busy:
			return outbox.Report{Outcome: outbox.Retryable, Message: tStackBusy.In(i18n.Default())}
		case r.Outcome == outbox.Unsure || r.Outcome == outbox.Sent:
			// Whatever was answered, GitHub's stack tells whether they are in it. Not seen
			// there, it is looked for again by the next send.
			if st := gh.LookLayers(ctx, s.v, ids); st.Failed == nil {
				keepStack(ctx, s.p.store, st, ids[0])
				if outbox.StackHas(st, ids) {
					return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{At: st.At}}
				}
			}
			if r.Outcome == outbox.Sent {
				return outbox.Report{Outcome: outbox.Unsure, Message: tStackUnseen.In(i18n.Default())}
			}
		}
		return r
	}
}

// keepStack records on the changes here what GitHub answered of the stack, as a sync does of
// one pull request, so that the layers not open show how they are joined at once (#413):
// st, read of pull request of (its node id). Only what the answer says is written: each pull
// request in the stack with its own position, whichever of the layers got in; of none, and
// one the whole stack no longer has, that they are in no stack. A pull request the answer
// does not tell of stays as it is, and so does one a sync read later than st. That it could
// not be written changes nothing of what was sent: the next sync reads it.
func keepStack(ctx context.Context, store Store, st outbox.StackState, of string) {
	_ = store.Update(ctx, func(tx Tx) error {
		cs, err := tx.Changes()
		if err != nil {
			return err
		}
		for _, c := range cs {
			ref, told := stackTold(st, of, c)
			if !told || ref == c.Stack {
				continue
			}
			snap, ok, err := tx.PRSnapshot(c.ID)
			if err != nil {
				return err
			}
			if ok && newerReading(snap, review.PRRead{ReadAt: st.At}) {
				continue
			}
			if err := tx.SetChangeStack(c.ID, ref); err != nil {
				return err
			}
		}
		return nil
	})
}

// stackTold is the stack the answer st, read of pull request of, says change c's pull
// request is in (the zero value: in none); told is false when it says nothing of it.
func stackTold(st outbox.StackState, of string, c review.Change) (ref review.StackRef, told bool) {
	if c.PRNumber <= 0 || c.PRNodeID == "" {
		return ref, false
	}
	is := func(x outbox.StackPull) bool { return x.NodeID == c.PRNodeID && x.Number == c.PRNumber }
	if st.Number == 0 {
		return ref, c.PRNodeID == of && slices.ContainsFunc(st.Asked, is)
	}
	if i := slices.IndexFunc(st.Pulls, is); i >= 0 {
		return review.StackRefOf(st.Number, st.Pulls[i].Position, st.Size), true
	}
	return ref, st.Whole && c.Stack.Number == st.Number
}

// RetryStack sends again operation op of change changeRef, one the user approved before and is
// shown on the list: a failed one with only the stack left. Nothing of it changes, its
// signature neither, and no pull request is made again. ErrNothingToRetry when op is not such
// a one now.
func (p *Publish) RetryStack(ctx context.Context, by actor.Actor, changeRef, op string) error {
	if err := actor.Check(by, actor.OpRetry); err != nil {
		return err
	}
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return err
	}
	now := p.now()
	return p.store.Update(ctx, func(tx Tx) error {
		s, err := readOps(tx, id)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(s.all, func(o outbox.Op) bool { return o.ID == op })
		if i < 0 || s.all[i].ChangeID != string(id) || !stackLeft(s.all[i]) || s.all[i].State != outbox.Failed {
			return ErrNothingToRetry
		}
		o := s.all[i]
		if err := o.Retry(now); err != nil {
			return err
		}
		o.Result.Again = yNow(s, id, now)
		return tx.UpdateOp(o)
	})
}

// finishLayers: the approval is through (each layer was recorded as it was made).
func finishLayers(p *sender, _ context.Context, _ Tx, _, cur outbox.Op, _ outbox.Report, _ time.Time) (func(*readmodel.SendResult), error) {
	return func(res *readmodel.SendResult) { p.revoke(res, cur.ApprovalID) }, nil
}

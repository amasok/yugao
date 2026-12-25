package app

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The browser's picks on a confirmation screen (#168, openspec/changes/archive/2026-12-15-review-proposal-web-picks
// design-web.md 2 章): what the user changed on the screen, kept in the server's memory only
// (never in the store), and put on the screen opened (its Prepare* read) again each time.
// GitHub is not read for them; the approval reads it as it does now (begin).

// WebPicks are the user's picks put on a screen. The keys are readmodel.WebChoices'.
// Only what the user touched is held: the rest is the screen's first value (Prepare*'s).
type WebPicks struct {
	// Items: "line:<thread>"・"body:<thread>"・"reply:<thread>"・"resolve:<thread>" → send it.
	Items map[string]bool
	// Resolve: "reply:<thread>" → resolve the thread too when the reply is sent.
	Resolve map[string]bool
	// Reviewers: "rv:<GitHub's node id>" → ask them.
	Reviewers map[string]bool
	// Cleanup: a review.CleanupStep → do it after the merge (merge_pr).
	Cleanup map[string]bool
	// Layers is how many of a GitHub stack's layers go in, from the bottom (0: as the
	// screen opened).
	Layers   int
	Event    string // review_pr
	SendMode string // respond_pr・review_pr
	Method   string // merge_pr
	Draft    *bool  // publish_pr
	Task     *bool  // publish_pr: the Asana task's link at the body's end
	// Of several layers published at once (openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 6 章):
	// Publish are the picks of each, by its change, and Stack whether they are put in a
	// GitHub stack.
	Publish map[string]WebPicks
	Stack   *bool
}

// WebPick is one change of the picks (POST /api/screens/pick, design-web.md 5 章).
type WebPick struct {
	What  string // PickItem, PickResolve, ...
	Key   string // item・resolve・reviewer・cleanup
	Value string // event・send_mode・method・layers (a number)
	On    bool   // item・resolve・reviewer・cleanup・draft・task・stack
	// Layer is the change of the layer it is of, where several are published at once ("": of
	// the screen itself).
	Layer string
}

// The kinds of a WebPick.
const (
	PickItem     = "item"
	PickResolve  = "resolve"
	PickReviewer = "reviewer"
	PickEvent    = "event"
	PickSendMode = "send_mode"
	PickMethod   = "method"
	PickDraft    = "draft"
	PickTask     = "task"
	PickCleanup  = "cleanup"
	PickLayers   = "layers"
	PickStack    = "stack"
)

// The prefixes of the picks' keys: readmodel.WebChoices'.
const (
	KeyLine     = readmodel.ChoiceLine
	KeyBody     = readmodel.ChoiceBody
	KeyReply    = readmodel.ChoiceReply
	KeyResolve  = readmodel.ChoiceResolve
	KeyReviewer = readmodel.ChoiceReviewer
)

const (
	// maxPickKey bounds a key's bytes; maxPicks how many keys the picks hold (a screen
	// has at most readmodel.MaxApprovalItems sends and their reviewers).
	maxPickKey = 256
	maxPicks   = 512
)

var (
	tBadPick = i18n.New("選べないものです", "it cannot be picked")
	// ErrBadPick is a pick that cannot be put on the screen: its key is not on it, it may not
	// be picked (not sendable, not stackable, a reviewer who cannot be asked), or its value is
	// none of the screen's. Nothing of the picks is put then.
	ErrBadPick = i18n.Errorf(tBadPick)
)

// badPick is ErrBadPick saying which.
func badPick(what string) error {
	if len(what) > maxPickKey {
		what = what[:maxPickKey]
	}
	// The browser's: no terminal's control characters in the message.
	return i18n.Errorf(tWithDetail, ErrBadPick, termsafe.String(strings.ToValidUTF8(what, "?")))
}

// CheckWebPick reports whether p may be picked on the screen as it is now (c, the
// screen's choices with the picks so far put on it): one pick that would send what may
// not be (not sendable, not stackable the way of sending now, a reviewer who cannot be
// asked), or what the screen does not have, is ErrBadPick (the TUI's space refuses it
// too). Picks put earlier that the way of sending picked later cannot stack are put out
// by ApplyWebPicks, as the TUI's p puts them out.
func CheckWebPick(c *readmodel.WebChoices, p WebPick) error {
	if c == nil {
		return badPick(p.What)
	}
	if p.Layer != "" {
		if c.Publish != nil {
			for _, l := range c.Publish.Layers {
				if l.Change == p.Layer {
					p.Layer = ""
					return CheckWebPick(l.Screen.Choices, p)
				}
			}
		}
		return badPick(p.Layer)
	}
	switch p.What {
	case PickStack:
		if c.Publish == nil || p.On && !c.Publish.CanStack {
			return badPick(p.What)
		}
		return nil
	case PickItem, PickResolve:
		for _, it := range c.Items {
			if it.Key != p.Key {
				continue
			}
			switch {
			case !p.On:
				if p.What == PickResolve && !strings.HasPrefix(p.Key, KeyReply) {
					return badPick(p.Key)
				}
				return nil
			case p.What == PickItem && it.CanPick, p.What == PickResolve && it.CanResolve:
				return nil
			}
			return badPick(p.Key)
		}
		return badPick(p.Key)
	case PickReviewer:
		for _, r := range c.Reviewers {
			if r.Key == p.Key {
				if p.On && !r.CanPick {
					return badPick(p.Key)
				}
				return nil
			}
		}
		return badPick(p.Key)
	case PickCleanup:
		for _, s := range c.Cleanup {
			if s.Key == p.Key && !s.None && (s.CanPick || !p.On) {
				return nil
			}
		}
		return badPick(p.Key)
	case PickEvent:
		return oneOfPick(c.Events, p.Value)
	case PickSendMode:
		return oneOfPick(c.SendModes, p.Value)
	case PickMethod:
		return oneOfPick(c.Methods, p.Value)
	case PickLayers:
		if n, ok := layersOf(p.Value); !ok || c.Stack == nil || n > c.Stack.Max {
			return badPick(p.Value)
		}
		return nil
	case PickDraft:
		if c.Draft == nil {
			return badPick(p.What)
		}
		return nil
	case PickTask:
		if c.Task == nil {
			return badPick(p.What)
		}
		return nil
	}
	return badPick(p.What)
}

// layersOf is the number of layers v picks: "1" to outbox.MaxMergeLayers, written as Go
// writes it.
func layersOf(v string) (int, bool) {
	n, err := strconv.Atoi(v)
	return n, err == nil && n >= 1 && n <= outbox.MaxMergeLayers && strconv.Itoa(n) == v
}

func oneOfPick(values []string, v string) error {
	if !slices.Contains(values, v) {
		return badPick(v)
	}
	return nil
}

// With is a copy of w with p put on it. Only p's form is checked (its kind, its key's
// prefix and size, its value among the known): whether the screen has it is
// ApplyWebPicks'.
func (w WebPicks) With(p WebPick) (WebPicks, error) {
	out := w
	if id := p.Layer; id != "" {
		_, there := w.Publish[id]
		if len(id) > maxPickKey || !there && len(w.Publish) >= outbox.MaxPublishLayers {
			return w, badPick(id)
		}
		p.Layer = ""
		of, err := w.Publish[id].With(p)
		if err != nil {
			return w, err
		}
		if out.Publish = maps.Clone(w.Publish); out.Publish == nil {
			out.Publish = map[string]WebPicks{}
		}
		out.Publish[id] = of
		return out, nil
	}
	out.Items, out.Resolve, out.Reviewers = maps.Clone(w.Items), maps.Clone(w.Resolve), maps.Clone(w.Reviewers)
	out.Cleanup = maps.Clone(w.Cleanup)
	set := func(m *map[string]bool, prefixes ...string) error {
		if len(p.Key) > maxPickKey || p.Value != "" || !hasPrefix(p.Key, prefixes...) {
			return badPick(p.Key)
		}
		if _, ok := (*m)[p.Key]; !ok && len(out.Items)+len(out.Resolve)+len(out.Reviewers) >= maxPicks {
			return badPick(p.Key)
		}
		if *m == nil {
			*m = map[string]bool{}
		}
		(*m)[p.Key] = p.On
		return nil
	}
	value := func(dst *string, allowed ...string) error {
		if p.Key != "" || p.On || !slices.Contains(allowed, p.Value) {
			return badPick(p.Value)
		}
		*dst = p.Value
		return nil
	}
	flag := func(dst **bool) error {
		if p.Key != "" || p.Value != "" {
			return badPick(p.What)
		}
		*dst = new(p.On)
		return nil
	}
	var err error
	switch p.What {
	case PickItem:
		err = set(&out.Items, KeyLine, KeyBody, KeyReply, KeyResolve)
	case PickResolve:
		err = set(&out.Resolve, KeyReply)
	case PickReviewer:
		err = set(&out.Reviewers, KeyReviewer)
	case PickCleanup:
		if !slices.Contains(cleanupSteps, review.CleanupStep(p.Key)) || p.Value != "" {
			err = badPick(p.Key)
			break
		}
		if out.Cleanup == nil {
			out.Cleanup = map[string]bool{}
		}
		out.Cleanup[p.Key] = p.On
	case PickEvent:
		err = value(&out.Event, review.EventComment, review.EventRequestChanges, review.EventApprove)
	case PickSendMode:
		err = value(&out.SendMode, review.SendModeSubmit, review.SendModePending)
	case PickMethod:
		err = value(&out.Method, outbox.MethodMerge, outbox.MethodSquash, outbox.MethodRebase)
	case PickLayers:
		n, ok := layersOf(p.Value)
		if !ok || p.Key != "" || p.On {
			err = badPick(p.Value)
			break
		}
		out.Layers = n
		// A step chosen was chosen of the layers shown then: with others it is as the screen
		// has it, so that nothing the user did not see is removed. One put out stays out.
		maps.DeleteFunc(out.Cleanup, func(_ string, on bool) bool { return on })
	case PickDraft:
		err = flag(&out.Draft)
	case PickTask:
		err = flag(&out.Task)
	case PickStack:
		err = flag(&out.Stack)
	default:
		err = badPick(p.What)
	}
	if err != nil {
		return w, err
	}
	return out, nil
}

// cleanupSteps are the steps a pick may name.
var cleanupSteps = []review.CleanupStep{review.CleanupWorktree, review.CleanupBranch, review.CleanupGHBranch, review.CleanupBase,
	review.CleanupFix}

// Empty reports whether w picks nothing (the screen as it opened).
func (w WebPicks) Empty() bool {
	return w.Layers == 0 && len(w.Cleanup) == 0 && len(w.Items) == 0 && len(w.Resolve) == 0 && len(w.Reviewers) == 0 && w.Event == "" && w.SendMode == "" &&
		w.Method == "" && w.Draft == nil && w.Task == nil && len(w.Publish) == 0 && w.Stack == nil
}

func hasPrefix(key string, prefixes ...string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(key, p) && len(key) > len(p) {
			return true
		}
	}
	return false
}

// ApplyWebPicks is preview with w put on a copy of it (design-web.md 2.2; edit_pr and
// link_pr have nothing to pick). A pick that cannot be put makes the whole an ErrBadPick
// and gives nil, and nothing is put: preview is never changed. Picks win over the
// screen's first values (an agent's proposal among them): what the user touched is put as
// they picked it. A pick of what the way of sending cannot stack is put out, as the TUI's
// p puts it out; a new pick of it is refused before (CheckWebPick), as the TUI's space
// refuses it.
func ApplyWebPicks(preview readmodel.Screen, w WebPicks) (readmodel.Screen, error) {
	if w.Empty() {
		return preview, nil
	}
	k, err := kindOfScreen(preview)
	if err != nil || k.picks == nil {
		if err := noCleanup(w); err != nil {
			return nil, err
		}
		return nil, badPick("")
	}
	return k.picks(preview, w)
}

// noCleanup refuses the picks of a cleanup and of a stack's layers: only the screen to
// merge has them.
func noCleanup(w WebPicks) error {
	if w.Layers != 0 {
		return badPick(PickLayers)
	}
	if len(w.Cleanup) > 0 {
		return badPick(PickCleanup)
	}
	return noPublishStack(w)
}

// noPublishStack refuses the picks of several layers published at once.
func noPublishStack(w WebPicks) error {
	if w.Stack != nil || len(w.Publish) > 0 {
		return badPick(PickStack)
	}
	return nil
}

// applyPublishStack puts w on the layers of pv, published at once: each layer's own on it.
func applyPublishStack(pv readmodel.PublishPreview, w WebPicks) (readmodel.Screen, error) {
	of, on := w.Publish, w.Stack
	w.Publish, w.Stack = nil, nil
	if !w.Empty() {
		return nil, badPick("") // of no layer
	}
	s := pv.Stack.Clone()
	if on != nil {
		if *on && !s.CanStack {
			return nil, badPick(PickStack)
		}
		s.Stack = *on
	}
	for id, picks := range of {
		i := slices.IndexFunc(s.Layers, func(l readmodel.PublishPreview) bool { return l.ChangeID == id })
		if i < 0 {
			return nil, badPick(id)
		}
		got, err := applyPublish(s.Layers[i], picks)
		if err != nil {
			return nil, err
		}
		s.Layers[i] = got.(readmodel.PublishPreview)
	}
	pv.Stack = s
	return pv, nil
}

func applyPublish(pv readmodel.PublishPreview, w WebPicks) (readmodel.Screen, error) {
	if pv.Stack != nil {
		return applyPublishStack(pv, w)
	}
	if err := noCleanup(w); err != nil {
		return nil, err
	}
	if len(w.Items) > 0 || len(w.Resolve) > 0 || w.Event != "" || w.SendMode != "" || w.Method != "" {
		return nil, badPick("")
	}
	pv.Reviewers = slices.Clone(pv.Reviewers)
	if w.Draft != nil {
		pv.Draft = *w.Draft
	}
	if w.Task != nil {
		if *w.Task && pv.TaskLink == "" {
			return nil, badPick(PickTask)
		}
		pv.TaskOff = !*w.Task
	}
	for key, on := range w.Reviewers {
		found := false
		for i := range pv.Reviewers {
			r := &pv.Reviewers[i]
			if r.ID == "" || KeyReviewer+r.ID != key {
				continue
			}
			if on && !r.CanPick() {
				return nil, badPick(key)
			}
			r.Selected, found = on, true
		}
		if !found {
			return nil, badPick(key)
		}
	}
	return pv, nil
}

func applyRespond(pv readmodel.RespondPreview, w WebPicks) (readmodel.Screen, error) {
	if err := noCleanup(w); err != nil {
		return nil, err
	}
	if w.Event != "" || w.Method != "" || w.Draft != nil || w.Task != nil {
		return nil, badPick("")
	}
	pv.Replies, pv.Resolves, pv.Reviewers = slices.Clone(pv.Replies), slices.Clone(pv.Resolves), slices.Clone(pv.Reviewers)
	pv.Warnings = slices.Clone(pv.Warnings)
	if err := applyThreads(pv.Replies, pv.Resolves, w, map[string]bool{KeyReply: true, KeyResolve: true}); err != nil {
		return nil, err
	}
	if w.SendMode != "" {
		if !review.ValidSendMode(w.SendMode) {
			return nil, badPick(w.SendMode)
		}
		pv.SendMode = w.SendMode
	}
	// As the TUI's p (and its screen opening): what the way of sending cannot stack is put
	// out, a pick of it before among them.
	pv.UnpickBlocked()
	for key, on := range w.Reviewers {
		found := false
		for i := range pv.Reviewers {
			r := &pv.Reviewers[i]
			if r.ID == "" || KeyReviewer+r.ID != key {
				continue
			}
			if on && !r.CanPick() {
				return nil, badPick(key)
			}
			r.Selected, found = on, true
		}
		if !found {
			return nil, badPick(key)
		}
	}
	return pv, nil
}

func applyMerge(pv readmodel.MergePreview, w WebPicks) (readmodel.Screen, error) {
	if len(w.Items) > 0 || len(w.Resolve) > 0 || len(w.Reviewers) > 0 || w.Event != "" || w.SendMode != "" ||
		w.Draft != nil || w.Task != nil {
		return nil, badPick("")
	}
	if err := noPublishStack(w); err != nil {
		return nil, err
	}
	pv.Methods = slices.Clone(pv.Methods)
	if w.Method != "" {
		if !pv.Allows(w.Method) {
			return nil, badPick(w.Method)
		}
		pv.Method = w.Method
	}
	// (before the cleanup's: its rows are those of the layers that go in)
	if w.Layers != 0 && !pv.SetMerging(w.Layers) {
		return nil, badPick(PickLayers)
	}
	if len(w.Cleanup) == 0 {
		return pv, nil
	}
	if pv.Cleanup == nil {
		return nil, badPick(PickCleanup)
	}
	plan := *pv.Cleanup // preview's own is never changed
	plan.Items = slices.Clone(plan.Items)
	pv.Cleanup = &plan
	for key, on := range w.Cleanup {
		// The branch of a worktree put out is not chosen whatever is picked here
		// (CleanupPlan.Chosen), and comes back with it, as the TUI's space does.
		if !plan.SetStep(review.CleanupStep(key), on) {
			return nil, badPick(key)
		}
	}
	return pv, nil
}

func applyReview(pv readmodel.ReviewPreview, w WebPicks) (readmodel.Screen, error) {
	if err := noCleanup(w); err != nil {
		return nil, err
	}
	if len(w.Reviewers) > 0 || w.Method != "" || w.Draft != nil || w.Task != nil {
		return nil, badPick("")
	}
	pv.Lines, pv.Replies, pv.Resolves = slices.Clone(pv.Lines), slices.Clone(pv.Replies), slices.Clone(pv.Resolves)
	pv.Warnings = slices.Clone(pv.Warnings)
	if pv.Body != nil {
		b := *pv.Body
		pv.Body = &b
	}
	if w.Event != "" {
		if !review.ValidReviewEvent(w.Event) {
			return nil, badPick(w.Event)
		}
		// Picked by the user, also when it is the proposal's kind.
		pv.Event, pv.FromProposal = w.Event, false
	}
	// The lines and the body.
	for key, on := range w.Items {
		var it *readmodel.ReviewItem
		switch {
		case strings.HasPrefix(key, KeyLine):
			for i := range pv.Lines {
				if pv.Lines[i].ThreadID != "" && KeyLine+pv.Lines[i].ThreadID == key {
					it = &pv.Lines[i]
					break
				}
			}
		case strings.HasPrefix(key, KeyBody):
			if pv.Body != nil && pv.Body.ThreadID != "" && KeyBody+pv.Body.ThreadID == key {
				it = pv.Body
			}
		default:
			continue // the threads', below
		}
		if it == nil || (on && !it.CanSend) {
			return nil, badPick(key)
		}
		// Touched by the user: not put back as the first choice's (RestoreUnpicked).
		it.Selected, it.Unpicked = on, false
	}
	if err := applyThreads(pv.Replies, pv.Resolves, w,
		map[string]bool{KeyReply: true, KeyResolve: true, KeyLine: false, KeyBody: false}); err != nil {
		return nil, err
	}
	if w.SendMode != "" {
		if !review.ValidSendMode(w.SendMode) {
			return nil, badPick(w.SendMode)
		}
		// As the TUI's p on a screen made again: what the first choice put out comes back,
		// and the way the user picked puts out again what it cannot stack.
		pv.RestoreUnpicked()
		pv.SendMode = w.SendMode
	}
	// What the way of sending cannot stack is put out, a pick of it before among them (as
	// the TUI's p). A new pick of it is refused by CheckWebPick.
	pv.UnpickBlocked()
	return pv, nil
}

// applyThreads puts the picks of the replies and the resolves of GitHub threads on
// replies and resolves (copies). ours are the items' prefixes: true for the threads' (put
// here), false for another's (put by the caller); a key of none is refused.
func applyThreads(replies, resolves []readmodel.RespondItem, w WebPicks, ours map[string]bool) error {
	for key, on := range w.Items {
		prefix := ""
		for p := range ours {
			if strings.HasPrefix(key, p) {
				prefix = p
			}
		}
		if prefix == "" {
			return badPick(key)
		}
		if !ours[prefix] {
			continue
		}
		list := replies
		if prefix == KeyResolve {
			list = resolves
		}
		found := false
		for i := range list {
			it := &list[i]
			if it.ThreadID == "" || prefix+it.ThreadID != key {
				continue
			}
			if on && !it.CanSend {
				return badPick(key)
			}
			it.Selected, found = on, true
		}
		if !found {
			return badPick(key)
		}
	}
	for key, on := range w.Resolve {
		found := false
		for i := range replies {
			it := &replies[i]
			if it.ThreadID == "" || KeyReply+it.ThreadID != key {
				continue
			}
			if on && !canResolve(*it) {
				return badPick(key)
			}
			it.Resolve, found = on, true
		}
		if !found {
			return badPick(key)
		}
	}
	// A thread is resolved once: a reply picked to resolve it too carries the resolve, and
	// the thread's own row of a resolve is left out (the approval refuses a thread named
	// twice, #365).
	for _, r := range replies {
		if !r.Selected || !r.Resolve || r.ThreadID == "" {
			continue
		}
		for i := range resolves {
			if resolves[i].ThreadID == r.ThreadID {
				resolves[i].Selected = false
			}
		}
	}
	return nil
}

// canResolve reports whether reply r may resolve its thread too: sendable, and a thread
// GitHub said the viewer started and may resolve.
func canResolve(r readmodel.RespondItem) bool {
	return r.CanSend && r.CanResolve && r.Mine && r.Kind == string(outbox.KindReply)
}

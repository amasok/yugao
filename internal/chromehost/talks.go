package chromehost

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// What talks and read give (design-bridge.md 2 章): the talks with the agent of one pull
// request. An agent's plans and replies proposed, and GitHub's comments, are left out: Proposal
// only says there is one to look at in the TUI (design.md 2.1).

// talksResult is talks' answer.
type talksResult struct {
	Theirs   bool `json:"theirs"`    // another person's pull request
	ReadOnly bool `json:"read_only"` // closed: nothing is said on it any more
	// Base and Head are of the diff here: when they change, changed is told, and the page has
	// the lines that did not match compared again.
	Base  string `json:"base_oid"`
	Head  string `json:"head_oid"`
	Watch watch  `json:"watch"`
	Talks []talk `json:"talks"`
	Whole *talk  `json:"whole,omitempty"` // what was said on no thread
	More  bool   `json:"more,omitempty"`  // some talks were left out to fit in one message
}

// watch is who watches the change (design.md 4 章).
type watch struct {
	// State is watching (an agent waits for the user's words), replying (one waited until a
	// moment ago), other (agents wait, but not for the user's words) or none.
	State string   `json:"state"`
	Names []string `json:"names"`
}

// talk is one talk in the list.
type talk struct {
	Thread string `json:"thread,omitempty"` // "" for what was said on no thread
	// Where it is now (none on the whole change, about the title or body, and outdated).
	Hash string        `json:"hash,omitempty"`
	Side string        `json:"side,omitempty"` // L or R
	Line int           `json:"line,omitempty"`
	Path termsafe.Text `json:"path,omitempty"`
	// Outdated: it is on a line the diff has no more (Path and Line are where it was).
	Outdated bool   `json:"outdated,omitempty"`
	About    string `json:"about,omitempty"` // title or body
	State    string `json:"state"`           // resolved, awaiting_agent, plan_waiting or open
	// Waiting: the user's last word is not answered yet, since WaitingSince.
	Waiting      bool       `json:"waiting,omitempty"`
	WaitingSince *time.Time `json:"waiting_since,omitempty"`
	Items        int        `json:"items"`
	Last         string     `json:"last,omitempty"`        // the last item's id
	LastAnswer   string     `json:"last_answer,omitempty"` // the agents' last item's id
	First        string     `json:"first"`                 // the first item's first characters, on one line
	Proposal     bool       `json:"proposal,omitempty"`    // an agent's proposal waits in the TUI
	// Refuse is why nothing can be said on it from here (drafts, not_shown): the TUI can.
	Refuse Kind `json:"refuse,omitempty"`
	// Local: a thread of one's own change here or a question only one, which a new question
	// on its line goes on with. On a GitHub thread or a line draft it is another thread
	// (design.md 3.1).
	Local bool `json:"local,omitempty"`
}

// item is one word of a talk: say (said in the conversation) or comment (a local comment).
type item struct {
	ID         string        `json:"id"`
	Kind       string        `json:"kind"`
	Author     termsafe.Text `json:"author"`
	AuthorKind string        `json:"author_kind"`
	Body       termsafe.Text `json:"body"`
	At         time.Time     `json:"at"`
	// The line a word said on no thread was about, in the file as it was then (which version
	// that was is not known, so it is only to read).
	Path termsafe.Text `json:"path,omitempty"`
	Line int           `json:"line,omitempty"`
}

// maxFirst is how many characters of a talk's first item the list has.
const maxFirst = 120

// itemsByThread are the words of a change's talks in the order said, by thread ("" for what
// was said on none): the says, and the local comments sent of the threads ths.
func itemsByThread(ms []readmodel.Message, ths []readmodel.Thread) map[string][]item {
	out := map[string][]item{}
	for _, m := range ms {
		if m.Kind != string(review.MessageSay) {
			continue // a proposal's record, a request
		}
		it := item{ID: m.ID, Kind: "say", Author: m.Author, AuthorKind: m.AuthorKind, Body: m.Body, At: m.CreatedAt}
		if m.Thread == "" { // a thread's own place is the list's (talk)
			it.Path, it.Line = m.Path, m.Line
		}
		out[m.Thread] = append(out[m.Thread], it)
	}
	for _, th := range ths {
		n := len(out[th.ID])
		for _, c := range th.Comments {
			if c.Draft || c.External || c.GitHub != nil {
				continue
			}
			out[th.ID] = append(out[th.ID], item{ID: c.ID, Kind: "comment", Author: c.Author, AuthorKind: c.AuthorKind, Body: c.Body, At: c.At.UTC()})
		}
		if len(out[th.ID]) > n {
			slices.SortStableFunc(out[th.ID], func(a, b item) int { return a.At.Compare(b.At) })
		}
	}
	return out
}

// isTalk reports whether th is one of the talks: with a word said on it, or a local thread of
// talk with a comment. A GitHub thread or a line draft nothing was said on is not.
func isTalk(th readmodel.Thread, its []item) bool {
	return th.Messages > 0 && len(its) > 0 || th.Talk != nil && len(its) > 0
}

// talkOf is thread th, of the words its, in the list.
func talkOf(th readmodel.Thread, its []item) talk {
	t := listed(its)
	t.Thread, t.State, t.Local = th.ID, th.Stage, th.Talk != nil
	t.Waiting, t.WaitingSince = th.Stage == string(review.TalkAwaitingAgent), nil
	if t.Waiting {
		t.WaitingSince = lastAsked(its)
	}
	if a := th.Anchor; a != nil {
		t.Side, t.Path, t.Line = sideMark(a.Side), a.Path, a.Line
		if a.Current != nil && !a.Outdated {
			t.Path, t.Line = a.Current.Path, a.Current.Line
			t.Hash = pathHash(t.Path.String())
		} else {
			t.Outdated = true
		}
	}
	if th.About != nil {
		t.About = th.About.Part
	}
	t.Proposal = th.ReplyDraft != nil && th.ReplyDraft.Proposal == string(review.ProposalWaiting) ||
		th.Plan != nil && th.Plan.State == string(review.PlanWaiting)
	switch {
	case th.Talk != nil && slices.ContainsFunc(th.Comments, func(c readmodel.Comment) bool { return c.Draft }):
		t.Refuse = KindDrafts
	case th.Talk == nil && !th.Reached:
		t.Refuse = KindNotShown
	}
	return t
}

// listed is what the list says of the words its (at least one) themselves, waiting when the
// user spoke last.
func listed(its []item) talk {
	t := talk{State: string(review.TalkOpen), Items: len(its), Last: its[len(its)-1].ID,
		First: textfit.Clip(textfit.OneLine(its[0].Body.String()), maxFirst)}
	for _, it := range its {
		switch it.AuthorKind {
		case string(actor.KindAgent):
			t.LastAnswer, t.Waiting = it.ID, false
		case string(actor.KindUser):
			t.Waiting = true
		}
	}
	if t.Waiting {
		t.State, t.WaitingSince = string(review.TalkAwaitingAgent), lastAsked(its)
	}
	return t
}

// lastAsked is when the user last spoke in its (nil: never).
func lastAsked(its []item) *time.Time {
	for _, it := range slices.Backward(its) {
		if it.AuthorKind == string(actor.KindUser) {
			return &it.At
		}
	}
	return nil
}

// loadTalks reads the change's threads and what was said on it.
func loadTalks(ctx context.Context, r Reader, id string) ([]readmodel.Thread, map[string][]item, error) {
	ths, err := r.Threads(ctx, actor.UserChrome, id, app.ThreadFilter{State: "all"})
	if err != nil {
		return nil, nil, err
	}
	var all []readmodel.Message
	for after := ""; ; after = all[len(all)-1].ID {
		ms, err := r.Messages(ctx, actor.UserChrome, id, after)
		if err != nil {
			return nil, nil, err
		}
		all = append(all, ms.Messages...)
		if !ms.More || len(ms.Messages) == 0 { // one read gives a part of a long conversation
			return ths, itemsByThread(all, ths), nil
		}
	}
}

// talksOf is talks' answer for the change c, but for who watches it.
func talksOf(ctx context.Context, r Reader, c app.PRChange) (talksResult, error) {
	out := talksResult{Theirs: c.Theirs, ReadOnly: c.ReadOnly, Talks: []talk{}}
	s, err := r.Summary(ctx, actor.UserChrome, string(c.ID))
	if err != nil {
		return out, err
	}
	out.Base, out.Head = s.BaseOID, s.HeadOID
	ths, its, err := loadTalks(ctx, r, string(c.ID))
	if err != nil {
		return out, err
	}
	for _, th := range ths {
		if isTalk(th, its[th.ID]) {
			out.Talks = append(out.Talks, talkOf(th, its[th.ID]))
		}
	}
	if w := its[""]; len(w) > 0 {
		t := listed(w)
		out.Whole = &t
	}
	return out, nil
}

// fit leaves out the talks that do not fit in one message: the resolved ones first, then the
// oldest. The order of the others is kept.
func (t *talksResult) fit(room int) error {
	b, err := encode(t)
	if err != nil {
		return err
	}
	over := len(b) - room
	if over <= 0 {
		return nil
	}
	t.More = true
	over += len(`,"more":true`)
	order := make([]int, len(t.Talks))
	for i := range order {
		order[i] = i
	}
	resolved := func(i int) int {
		if t.Talks[i].State == string(review.TalkResolved) {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(resolved(a), resolved(b)) })
	drop := map[int]bool{}
	for _, i := range order {
		if over <= 0 {
			break
		}
		b, err := encode(t.Talks[i])
		if err != nil {
			return err
		}
		drop[i] = true
		over -= len(b) + 1
	}
	kept := []talk{}
	for i, x := range t.Talks {
		if !drop[i] {
			kept = append(kept, x)
		}
	}
	t.Talks = kept
	return nil
}

// watchOf is who watches the change id.
func watchOf(ctx context.Context, r Reader, id string) (watch, error) {
	ws, err := r.ChangeWatchers(ctx, id)
	if err != nil {
		return watch{}, err
	}
	by := map[string][]string{}
	for _, w := range ws.Watchers {
		state := "other"
		if w.Via == app.WatchViaMessages {
			switch {
			case w.State == readmodel.WatchStateWatching:
				state = "watching"
			case w.Idle:
				continue // it left with nothing to answer
			default:
				state = "replying"
			}
		} else if w.State != readmodel.WatchStateWatching {
			continue
		}
		if !slices.Contains(by[state], w.Writer) {
			by[state] = append(by[state], w.Writer)
		}
	}
	for _, s := range []string{"watching", "replying", "other"} {
		if names := by[s]; len(names) > 0 {
			slices.Sort(names)
			return watch{State: s, Names: names[:min(len(names), maxNames)]}, nil
		}
	}
	return watch{State: "none", Names: []string{}}, nil
}

// maxNames is how many watchers are named.
const maxNames = 8

// readResult is read's answer.
type readResult struct {
	Items []item `json:"items"`
	More  bool   `json:"more,omitempty"` // read on with after = the last item's id
}

// readTalk is the talk on thread ("" for what was said on none) of the change id, after the
// item after, as much as fits in room bytes (one item always does).
func readTalk(ctx context.Context, r Reader, id, thread, after string, room int) (readResult, error) {
	ths, its, err := loadTalks(ctx, r, id)
	if err != nil {
		return readResult{}, err
	}
	if thread != "" && !slices.ContainsFunc(ths, func(th readmodel.Thread) bool { return th.ID == thread }) {
		return readResult{}, refuse(KindNoThread)
	}
	all := its[thread]
	if after != "" {
		i := slices.IndexFunc(all, func(it item) bool { return it.ID == after })
		if i < 0 {
			return readResult{}, refuse(KindNoItem)
		}
		all = all[i+1:]
	}
	out := readResult{Items: []item{}}
	size := 0
	for _, it := range all {
		b, err := encode(it)
		if err != nil {
			return readResult{}, err
		}
		size += len(b) + 1
		if size > room && len(out.Items) > 0 {
			out.More = true
			break
		}
		out.Items = append(out.Items, it)
	}
	return out, nil
}

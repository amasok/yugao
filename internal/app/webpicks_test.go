package app

import (
	"errors"
	"reflect"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// The screens the picks are put on (#168 design-web.md 9 章).

func pickPublish() readmodel.PublishPreview {
	return readmodel.PublishPreview{ChangeID: "ch_1", Draft: false, TaskLink: "https://app.asana.com/0/1/2",
		Reviewers: []readmodel.PublishReviewer{
			{ID: "U_a", Name: "alice", Source: readmodel.SourceAgent, Selected: true},
			{ID: "U_b", Name: "bob", Source: readmodel.SourceSettings},
			{ID: "U_c", Name: "carol", Source: readmodel.SourceSettings, Why: "not a collaborator"},
		}}
}

func pickRespond() readmodel.RespondPreview {
	return readmodel.RespondPreview{ChangeID: "ch_1", SendMode: readmodel.SendSubmit,
		PendingReview: &readmodel.RespondPending{NodeID: "PRR_1"},
		Replies: []readmodel.RespondItem{
			{ThreadID: "th_1", Kind: "reply_thread", CanSend: true, Selected: true, CanResolve: true, Mine: true},
			{ThreadID: "th_2", Kind: "comment_pr", CanSend: true, Selected: true},
			{ThreadID: "th_3", Kind: "reply_thread", CanSend: false, Why: "gone"},
		},
		Resolves: []readmodel.RespondItem{{ThreadID: "th_4", Kind: "resolve_thread", CanSend: true}},
		Reviewers: []readmodel.RespondReviewer{
			{ID: "U_a", Login: "alice", Selected: true},
			{ID: "U_r", Login: "rita", Requested: true},
		}}
}

func pickMerge() readmodel.MergePreview {
	return readmodel.MergePreview{ChangeID: "ch_1", Methods: []string{"MERGE", "SQUASH"}, Method: "MERGE"}
}

func pickReview() readmodel.ReviewPreview {
	return readmodel.ReviewPreview{ChangeID: "ch_1", HeadOID: "h2", SendMode: readmodel.SendSubmit, Event: readmodel.ReviewComment,
		PendingReview: nil,
		Body:          &readmodel.ReviewItem{ThreadID: "th_b", CanSend: true, Selected: true},
		Lines: []readmodel.ReviewItem{
			{ThreadID: "th_l1", CanSend: true, Selected: true},
			{ThreadID: "th_l2", CanSend: false, Why: "outdated"},
		},
		Replies:  []readmodel.RespondItem{{ThreadID: "th_r", Kind: "reply_thread", CanSend: true, Selected: true, CanResolve: true, Mine: true}},
		Resolves: []readmodel.RespondItem{{ThreadID: "th_s", Kind: "resolve_thread", CanSend: true}},
	}
}

func picks(t *testing.T, ps ...WebPick) WebPicks {
	t.Helper()
	var w WebPicks
	for _, p := range ps {
		var err error
		if w, err = w.With(p); err != nil {
			t.Fatalf("With(%+v): %v", p, err)
		}
	}
	return w
}

// What cannot be put is ErrBadPick, and the screen given is not changed.
func TestApplyWebPicksRefused(t *testing.T) {
	t.Parallel()
	pending := pickRespond()
	pending.SendMode = readmodel.SendPending
	reviewPending := pickReview()
	reviewPending.SendMode = readmodel.SendPending
	reviewPending.PendingReview = &readmodel.RespondPending{NodeID: "PRR_1", CommitOID: "h1"}
	noLink := pickPublish()
	noLink.TaskLink = ""
	cases := map[string]struct {
		pv any
		w  WebPicks
	}{
		"publish: a reviewer not there":      {pickPublish(), WebPicks{Reviewers: map[string]bool{"rv:U_x": true}}},
		"publish: a reviewer who cannot":     {pickPublish(), WebPicks{Reviewers: map[string]bool{"rv:U_c": true}}},
		"publish: a link there is none of":   {noLink, WebPicks{Task: new(true)}},
		"publish: a method":                  {pickPublish(), WebPicks{Method: "SQUASH"}},
		"publish: an item":                   {pickPublish(), WebPicks{Items: map[string]bool{"reply:th_1": false}}},
		"respond: a key not there":           {pickRespond(), WebPicks{Items: map[string]bool{"reply:th_9": false}}},
		"respond: not sendable":              {pickRespond(), WebPicks{Items: map[string]bool{"reply:th_3": true}}},
		"respond: a line's key":              {pickRespond(), WebPicks{Items: map[string]bool{"line:th_1": false}}},
		"respond: resolve of the comment":    {pickRespond(), WebPicks{Resolve: map[string]bool{"reply:th_2": true}}},
		"respond: requested reviewer":        {pickRespond(), WebPicks{Reviewers: map[string]bool{"rv:U_r": true}}},
		"respond: the body stacked on one":   {pending, WebPicks{Items: map[string]bool{"reply:th_2": true}}},
		"respond: picked pending, the body":  {pickRespond(), WebPicks{SendMode: readmodel.SendPending, Items: map[string]bool{"reply:th_2": true}}},
		"respond: a send mode out of table":  {pickRespond(), WebPicks{SendMode: "later"}},
		"respond: an event":                  {pickRespond(), WebPicks{Event: readmodel.ReviewApprove}},
		"merge: a method not allowed":        {pickMerge(), WebPicks{Method: "REBASE"}},
		"merge: a method out of the table":   {pickMerge(), WebPicks{Method: "FAST"}},
		"merge: a draft":                     {pickMerge(), WebPicks{Draft: new(true)}},
		"review: a line not sendable":        {pickReview(), WebPicks{Items: map[string]bool{"line:th_l2": true}}},
		"review: a line stacked on another":  {reviewPending, WebPicks{Items: map[string]bool{"line:th_l1": true}}},
		"review: the body stacked on one":    {reviewPending, WebPicks{Items: map[string]bool{"body:th_b": true}}},
		"review: a body key of another":      {pickReview(), WebPicks{Items: map[string]bool{"body:th_l1": false}}},
		"review: an event out of the table":  {pickReview(), WebPicks{Event: "MERGE"}},
		"review: a reviewer":                 {pickReview(), WebPicks{Reviewers: map[string]bool{"rv:U_a": true}}},
		"review: a resolve of a resolve row": {pickReview(), WebPicks{Resolve: map[string]bool{"resolve:th_s": true}}},
		"edit: any pick":                     {readmodel.EditPreview{}, WebPicks{Draft: new(true)}},
		"nil: any pick":                      {nil, WebPicks{Event: readmodel.ReviewApprove}},
		"review: one good, one bad":          {pickReview(), WebPicks{Event: readmodel.ReviewApprove, Items: map[string]bool{"line:th_x": false}}},
	}
	for name, c := range cases {
		before := deepCopy(t, c.pv)
		got, err := ApplyWebPicks(c.pv, c.w)
		if !errors.Is(err, ErrBadPick) || got != nil {
			t.Errorf("%s: %v, %+v", name, err, got)
		}
		if !reflect.DeepEqual(c.pv, before) {
			t.Errorf("%s: the screen given changed", name)
		}
	}
}

// deepCopy is pv applied with nothing changed, made again from the same constructor's
// values: compared by value, a slice changed in place shows.
func deepCopy(t *testing.T, pv any) any {
	t.Helper()
	switch x := pv.(type) {
	case readmodel.PublishPreview:
		x.Reviewers = append([]readmodel.PublishReviewer(nil), x.Reviewers...)
		return x
	case readmodel.RespondPreview:
		x.Replies = append([]readmodel.RespondItem(nil), x.Replies...)
		x.Resolves = append([]readmodel.RespondItem(nil), x.Resolves...)
		x.Reviewers = append([]readmodel.RespondReviewer(nil), x.Reviewers...)
		return x
	case readmodel.ReviewPreview:
		x.Lines = append([]readmodel.ReviewItem(nil), x.Lines...)
		x.Replies = append([]readmodel.RespondItem(nil), x.Replies...)
		x.Resolves = append([]readmodel.RespondItem(nil), x.Resolves...)
		if x.Body != nil {
			b := *x.Body
			x.Body = &b
		}
		return x
	}
	return pv
}

// What is put is what the TUI would have on its screen with the same picks: the approval
// (planOf) is made of the preview only, so the fingerprints are the same. The screen
// given is not changed.
func TestApplyWebPicksAsTheTUI(t *testing.T) {
	t.Parallel()
	t.Run("publish", func(t *testing.T) {
		pv := pickPublish()
		got, err := ApplyWebPicks(pv, picks(t, WebPick{What: PickDraft, On: true}, WebPick{What: PickTask},
			WebPick{What: PickReviewer, Key: "rv:U_a"}, WebPick{What: PickReviewer, Key: "rv:U_b", On: true}))
		if err != nil {
			t.Fatal(err)
		}
		want := pickPublish()
		want.Draft, want.TaskOff = true, true
		want.Reviewers[0].Selected, want.Reviewers[1].Selected = false, true
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v\nwant %+v", got, want)
		}
		if !reflect.DeepEqual(pv, pickPublish()) {
			t.Error("the screen given changed")
		}
		in := ApproveInputOf(got.(readmodel.PublishPreview))
		if !in.Draft || in.TaskLink != "" || !in.Reviewers[1].Selected || in.Reviewers[0].Selected {
			t.Errorf("approved = %+v", in)
		}
	})
	t.Run("respond", func(t *testing.T) {
		pv := pickRespond()
		got, err := ApplyWebPicks(pv, picks(t, WebPick{What: PickSendMode, Value: readmodel.SendPending},
			WebPick{What: PickResolve, Key: "reply:th_1", On: true}, WebPick{What: PickItem, Key: "resolve:th_4", On: true},
			WebPick{What: PickReviewer, Key: "rv:U_a"}))
		if err != nil {
			t.Fatal(err)
		}
		// The TUI: p (pending, the conversation's reply put out), the resolve and the space.
		want := pickRespond()
		want.SendMode = readmodel.SendPending
		want.UnpickBlocked()
		want.Replies[0].Resolve = true
		want.Resolves[0].Selected = true
		want.Reviewers[0].Selected = false
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v\nwant %+v", got, want)
		}
		if want.Replies[1].Selected {
			t.Error("the conversation's reply is stacked on a pending review there")
		}
		if !reflect.DeepEqual(pv, pickRespond()) {
			t.Error("the screen given changed")
		}
	})
	t.Run("merge", func(t *testing.T) {
		got, err := ApplyWebPicks(pickMerge(), picks(t, WebPick{What: PickMethod, Value: "SQUASH"}))
		if err != nil || got.(readmodel.MergePreview).Method != "SQUASH" {
			t.Fatalf("%+v, %v", got, err)
		}
	})
	t.Run("review", func(t *testing.T) {
		pv := pickReview()
		got, err := ApplyWebPicks(pv, picks(t, WebPick{What: PickEvent, Value: readmodel.ReviewApprove},
			WebPick{What: PickItem, Key: "line:th_l1"}, WebPick{What: PickItem, Key: "body:th_b"},
			WebPick{What: PickResolve, Key: "reply:th_r", On: true}))
		if err != nil {
			t.Fatal(err)
		}
		want := pickReview()
		want.Event = readmodel.ReviewApprove
		want.Lines[0].Selected, want.Body.Selected = false, false
		want.Replies[0].Resolve = true
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v\nwant %+v", got, want)
		}
		if !reflect.DeepEqual(pv, pickReview()) {
			t.Error("the screen given changed")
		}
	})
	t.Run("nothing picked", func(t *testing.T) {
		got, err := ApplyWebPicks(pickReview(), WebPicks{})
		if err != nil || !reflect.DeepEqual(got, pickReview()) {
			t.Fatalf("%+v, %v", got, err)
		}
	})
}

// An agent's proposal made the screen's first values (pending, its lines put out): what
// the user picked is put as picked, whatever the first values are (design-web.md 2.1・9 章).
func TestApplyWebPicksOverTheProposal(t *testing.T) {
	t.Parallel()
	base := pickReview()
	base.PendingReview = &readmodel.RespondPending{NodeID: "PRR_1", CommitOID: "h1"}
	base.Proposal = &readmodel.ReviewProposalView{Event: readmodel.ReviewRequestChanges, SendMode: readmodel.SendPending, Current: true}
	base.SendMode, base.Event = readmodel.SendPending, readmodel.ReviewRequestChanges
	base.UnpickBlocked() // as applyProposal makes it
	w := picks(t, WebPick{What: PickSendMode, Value: readmodel.SendSubmit}, WebPick{What: PickEvent, Value: readmodel.ReviewComment})
	got, err := ApplyWebPicks(base, w)
	if err != nil {
		t.Fatal(err)
	}
	pv := got.(readmodel.ReviewPreview)
	if pv.SendMode != readmodel.SendSubmit || pv.Event != readmodel.ReviewComment {
		t.Errorf("the proposal's values won: %s %s", pv.SendMode, pv.Event)
	}
	if !pv.Lines[0].Selected || !pv.Body.Selected {
		t.Errorf("what the proposal's pending put out is not back: %+v %+v", pv.Lines[0], pv.Body)
	}
	if base.Lines[0].Selected || base.Body.Selected {
		t.Error("the screen given changed")
	}
	// The user's picked line off stays off, the way of sending put back or not.
	w, _ = w.With(WebPick{What: PickItem, Key: "line:th_l1"})
	got, err = ApplyWebPicks(base, w)
	if err != nil || got.(readmodel.ReviewPreview).Lines[0].Selected {
		t.Errorf("the user's pick off was put back: %+v, %v", got, err)
	}
}

// With checks only the form, and gives a copy.
func TestWebPicksWith(t *testing.T) {
	t.Parallel()
	bad := []WebPick{
		{What: "items", Key: "reply:th_1"},
		{What: PickItem, Key: "rv:U_a"},
		{What: PickItem, Key: "reply:"},
		{What: PickItem, Key: "reply:th_1", Value: "x"},
		{What: PickResolve, Key: "resolve:th_1"},
		{What: PickReviewer, Key: "reply:th_1"},
		{What: PickEvent, Value: "MERGE"},
		{What: PickEvent, Value: "APPROVE", Key: "x"},
		{What: PickSendMode, Value: "later"},
		{What: PickMethod, Value: "FAST"},
		{What: PickDraft, Value: "true"},
		{What: PickItem, Key: "reply:" + string(make([]byte, maxPickKey))},
	}
	for _, p := range bad {
		w := WebPicks{}
		if got, err := w.With(p); !errors.Is(err, ErrBadPick) || !got.Empty() {
			t.Errorf("%+v: %+v, %v", p, got, err)
		}
	}
	w := picks(t, WebPick{What: PickItem, Key: "reply:th_1", On: true})
	w2, err := w.With(WebPick{What: PickItem, Key: "reply:th_1"})
	if err != nil || !w.Items["reply:th_1"] || w2.Items["reply:th_1"] {
		t.Errorf("not a copy: %+v %+v %v", w, w2, err)
	}
	// Many keys are refused past the bound.
	for i := 0; i < maxPicks; i++ {
		if w, err = w.With(WebPick{What: PickItem, Key: "reply:th_" + string(rune('a'+i%26)) + string(rune('a'+i/26%26)) + string(rune('a'+i/676))}); err != nil {
			break
		}
	}
	if !errors.Is(err, ErrBadPick) {
		t.Errorf("no bound: %d keys", len(w.Items))
	}
}

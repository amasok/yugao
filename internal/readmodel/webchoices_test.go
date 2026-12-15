package readmodel

import (
	"reflect"
	"testing"
)

// What may be picked names each row by its place in sends[] and a key of the thread's id;
// a thread no agent may read is not among them (#168 design-web.md 4 章).
func TestWebChoicesOfRespond(t *testing.T) {
	t.Parallel()
	pv := RespondPreview{Push: true, SendMode: SendPending, PendingReview: &RespondPending{NodeID: "PRR_1"},
		Replies: []RespondItem{
			{ThreadID: "th_1", Kind: "reply_thread", CanSend: true, Selected: true, CanResolve: true, Mine: true},
			{ThreadID: "th_h", Kind: "reply_thread", CanSend: true},
			{ThreadID: "th_2", Kind: "comment_pr", CanSend: true},
		},
		Resolves: []RespondItem{{ThreadID: "th_3", Kind: "resolve_thread", CanSend: false}},
		Reviewers: []RespondReviewer{{ID: "U_a", Login: "alice", Selected: true}, {Login: "noid"},
			{ID: "U_r", Login: "rita", Requested: true}},
	}
	w := WebScreenOf(ApprovalScreenIn{Kind: ScreenRespond, Respond: &pv}, map[string]bool{"th_1": true, "th_2": true, "th_3": true})
	c := w.Choices
	if c == nil {
		t.Fatal("no choices")
	}
	want := []WebChoiceItem{
		{Send: 1, Key: "reply:th_1", CanPick: true, CanResolve: true},
		{Send: 2, Key: "reply:th_2", CanPick: false}, // stacked on a pending review there
		{Send: 3, Key: "resolve:th_3", CanPick: false},
	}
	if !reflect.DeepEqual(c.Items, want) {
		t.Errorf("items = %+v", c.Items)
	}
	for _, it := range c.Items {
		if op := w.Sends[it.Send].Op; op == "push_branch" || op == "request_reviews" {
			t.Errorf("%s points at %s", it.Key, op)
		}
	}
	if len(c.Reviewers) != 2 || c.Reviewers[0].Key != "rv:U_a" || !c.Reviewers[0].CanPick || c.Reviewers[1].CanPick {
		t.Errorf("reviewers = %+v", c.Reviewers)
	}
	if !reflect.DeepEqual(c.SendModes, []string{SendSubmit, SendPending}) || c.Events != nil || c.Draft != nil {
		t.Errorf("choices = %+v", c)
	}
	// approval show has none.
	a := screenOf(ApprovalScreenIn{Kind: ScreenRespond, Respond: &pv}, nil)
	if _, ok := reflect.TypeOf(a).FieldByName("Choices"); ok {
		t.Error("approval show has choices")
	}
}

func TestWebChoicesOfReviewMergePublish(t *testing.T) {
	t.Parallel()
	rv := ReviewPreview{HeadOID: "h2", SendMode: SendPending, PendingReview: &RespondPending{NodeID: "PRR_1", CommitOID: "h1"},
		Lines: []ReviewItem{{ThreadID: "th_l", CanSend: true}}, Body: &ReviewItem{ThreadID: "th_b", CanSend: true}}
	w := WebScreenOf(ApprovalScreenIn{Kind: ScreenReview, Review: &rv}, map[string]bool{"th_l": true, "th_b": true})
	want := []WebChoiceItem{{Send: 0, Key: "line:th_l"}, {Send: 1, Key: "body:th_b"}}
	if c := w.Choices; c == nil || !reflect.DeepEqual(c.Items, want) || len(c.Events) != 3 {
		t.Errorf("review = %+v", c)
	}
	mp := MergePreview{Methods: []string{"SQUASH", "OTHER"}, Method: "SQUASH"}
	w = WebScreenOf(ApprovalScreenIn{Kind: ScreenMerge, Merge: &mp}, nil)
	if c := w.Choices; c == nil || !reflect.DeepEqual(c.Methods, []string{"SQUASH"}) {
		t.Errorf("merge = %+v", c)
	}
	pp := PublishPreview{Draft: true, TaskLink: "https://app.asana.com/0/1/2", TaskOff: true,
		Reviewers: []PublishReviewer{{ID: "U_a", Name: "alice", Source: SourceAgent, Selected: true}}}
	w = WebScreenOf(ApprovalScreenIn{Kind: ScreenPublish, Publish: &pp}, nil)
	c := w.Choices
	if c == nil || c.Draft == nil || !*c.Draft || c.Task == nil || *c.Task || len(c.Reviewers) != 1 || c.Reviewers[0].Key != "rv:U_a" {
		t.Errorf("publish = %+v", c)
	}
	pp.TaskLink = ""
	if c := WebScreenOf(ApprovalScreenIn{Kind: ScreenPublish, Publish: &pp}, nil).Choices; c == nil || c.Task != nil {
		t.Errorf("publish without a link = %+v", c)
	}
	if c := WebScreenOf(ApprovalScreenIn{Kind: ScreenEdit, Edit: &EditPreview{}}, nil).Choices; c != nil {
		t.Errorf("edit = %+v", c)
	}
}

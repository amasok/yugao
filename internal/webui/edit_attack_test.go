package webui

import (
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// A rewrite (edit_pr) is approvable in the browser when it is shown whole (title only,
// body only, both), and declined when any part of it was cut (pr-edit c.7).
func TestAttackWhyNotWebEdit(t *testing.T) {
	t.Parallel()
	mk := func(e readmodel.ApprovalEdit, gh *readmodel.WebGitHub) app.WebScreenIn {
		in := app.WebScreenIn{Screen: readmodel.WebScreen{ApprovalScreen: readmodel.ApprovalScreen{Opens: true,
			Sends: []readmodel.ApprovalSend{{Op: "update_pr", Edit: &e}}}}}
		in.Screen.GitHub = gh
		return in
	}
	whole := func() readmodel.ApprovalEdit {
		return readmodel.ApprovalEdit{Before: &readmodel.ApprovalText{}, After: &readmodel.ApprovalText{}}
	}
	title := whole()
	title.SetTitle = true
	if why := whyNotWeb(mk(title, nil)); len(why) != 0 {
		t.Errorf("a title-only rewrite, no GitHub part: %v", why)
	}
	body := whole()
	body.SetBody = true
	gh := &readmodel.WebGitHub{BodyDiff: []readmodel.EditLine{{Op: "-", Text: "a"}, {Op: "+", Text: "b"}}}
	if why := whyNotWeb(mk(body, gh)); len(why) != 0 {
		t.Errorf("a body rewrite shown with its diff: %v", why)
	}
	if why := whyNotWeb(mk(body, &readmodel.WebGitHub{BodyDiffCut: true})); len(why) == 0 {
		t.Error("a body rewrite with a cut diff is approvable")
	}
	for name, e := range map[string]func(*readmodel.ApprovalEdit){
		"before cut": func(e *readmodel.ApprovalEdit) { e.Before.Truncated = true },
		"after cut":  func(e *readmodel.ApprovalEdit) { e.After.Truncated = true },
	} {
		x := whole()
		x.SetBody = true
		e(&x)
		if why := whyNotWeb(mk(x, gh)); len(why) == 0 {
			t.Errorf("%s: approvable", name)
		}
	}
}

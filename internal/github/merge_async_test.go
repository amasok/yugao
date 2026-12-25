package github

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

var (
	asyncHead1 = strings.Repeat("1a", 20)
	asyncHead2 = strings.Repeat("2b", 20)
	asyncHead3 = strings.Repeat("3c", 20)
)

func stackFake(t *testing.T) (*Client, *fakegithub.Server, *fakegithub.Pulls, *fakegithub.StackMerges) {
	t.Helper()
	f := fakegithub.New(t)
	p := f.ServePulls("octo", "hello")
	base := "main"
	for i, h := range []string{asyncHead1, asyncHead2, asyncHead3} {
		head := "feat/" + string(rune('a'+i))
		p.Add(fakegithub.PR{Head: head, Base: base, Title: "pull \x1b[31m" + head, Stack: &fakegithub.Stack{Number: 40, Size: 3, Position: i + 1, Base: "main"}})
		p.EditReview(i+1, func(r *fakegithub.ReviewData) { r.HeadOID, r.MergeCommit = h, strings.Repeat("ff", 20) })
		base = head
	}
	return newClient(t, f.URL+"/graphql", f.Client()), f, p, f.ServeStackMerges(p)
}

var ask2 = MergeAsk{Owner: "octo", Repo: "hello", Number: 2, HeadOID: asyncHead2, Method: "SQUASH"}

// The merge is asked once, with the head, the method and nothing bypassed, and its result
// read by the id GitHub gave.
func TestAskMerge(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c, _, p, m := stackFake(t)
	got, err := c.AskMerge(ctx, ask2)
	if err != nil || got.Status != MergePending || !ValidMergeUUID(got.UUID) {
		t.Fatalf("%+v, %v", got, err)
	}
	asks := m.Asks()
	if len(asks) != 1 || asks[0].Number != 2 || asks[0].SHA != asyncHead2 || asks[0].Method != "squash" || asks[0].Action != "direct_merge" || asks[0].Bypass {
		t.Errorf("asks = %+v", asks)
	}
	if h := asks[0].Header; h.Get("Authorization") != "Bearer "+secret || h.Get("X-GitHub-Api-Version") != restVersion {
		t.Errorf("headers = %v", h)
	}
	if r, err := c.AskedMerge(ctx, "octo", "hello", 2, got.UUID); err != nil || r.Status != MergePending {
		t.Errorf("pending: %+v, %v", r, err)
	}
	m.Finish()
	if r, err := c.AskedMerge(ctx, "octo", "hello", 2, got.UUID); err != nil || r.Status != MergeMerged {
		t.Errorf("merged: %+v, %v", r, err)
	}
	for i, want := range []string{"MERGED", "MERGED", "OPEN"} {
		if s := p.List()[i].State; s != want {
			t.Errorf("#%d = %s, want %s", i+1, s, want)
		}
	}
	// Asked again when it is in: GitHub says so.
	if r, err := c.AskMerge(ctx, ask2); err != nil || r.Status != MergeMerged {
		t.Errorf("again: %+v, %v", r, err)
	}
	m.Forget()
	var ae *APIError
	if _, err := c.AskedMerge(ctx, "octo", "hello", 2, got.UUID); !errors.As(err, &ae) || ae.Status != http.StatusNotFound {
		t.Errorf("forgotten: %v", err)
	}
}

// The reason of a refusal is read where GitHub puts it, washed and cut as any other.
func TestAskMergeRefusedInDetails(t *testing.T) {
	t.Parallel()
	c, _, _, m := stackFake(t)
	a := ask2
	a.HeadOID = asyncHead1
	var ae *APIError
	if _, err := c.AskMerge(context.Background(), a); !errors.As(err, &ae) || ae.Status != http.StatusBadRequest || !ae.Refused ||
		ae.Message != "Pull request head branch was modified." {
		t.Errorf("another head: %v", err)
	}
	for body, want := range map[string]string{
		`{"message":"top","details":{"message":"inner"}}`:                     "top",
		`{"message":"top","details":"words"}`:                                 "top",
		`{"status":"failed","details":{"message":"\u001b]52;c;aGk=\u0007x"}}`: "]52;c;aGk=x",
		`{"status":"failed","details":["x"]}`:                                 "",
	} {
		m.NextAsk(fakegithub.StackFault{Status: http.StatusBadRequest, Body: body})
		if _, err := c.AskMerge(context.Background(), ask2); !errors.As(err, &ae) || ae.Message != want {
			t.Errorf("%s: %v, want %q", body, err, want)
		}
	}
	m.NextAsk(fakegithub.StackFault{Status: http.StatusBadRequest, Body: `{"details":{"message":"` + strings.Repeat("a", 5000) + `"}}`})
	if _, err := c.AskMerge(context.Background(), ask2); !errors.As(err, &ae) || len(ae.Message) > maxMessage+8 {
		t.Errorf("not cut: %d bytes", len(ae.Message))
	}
}

// A merge in progress is taken over only when it is the very one asked for.
func TestAskMergeInProgress(t *testing.T) {
	t.Parallel()
	const uuid = "0a1b2c3d-0000-4000-8000-0000000000aa"
	same := func(change func(d map[string]any)) map[string]any {
		d := map[string]any{"uuid": uuid, "expected_head_sha": asyncHead2, "merge_method": "squash", "merge_action": "direct_merge", "bypass_rules": false}
		if change != nil {
			change(d)
		}
		return d
	}
	for name, tt := range map[string]struct {
		details map[string]any
		want    string
	}{
		"the same":          {same(nil), uuid},
		"bypass left out":   {same(func(d map[string]any) { delete(d, "bypass_rules") }), uuid},
		"bypassing":         {same(func(d map[string]any) { d["bypass_rules"] = true }), ""},
		"another action":    {same(func(d map[string]any) { d["merge_action"] = "merge_queue" }), ""},
		"the default":       {same(func(d map[string]any) { d["merge_action"] = "default" }), ""},
		"no action":         {same(func(d map[string]any) { delete(d, "merge_action") }), ""},
		"another method":    {same(func(d map[string]any) { d["merge_method"] = "merge" }), ""},
		"another head":      {same(func(d map[string]any) { d["expected_head_sha"] = asyncHead1 }), ""},
		"no head":           {same(func(d map[string]any) { delete(d, "expected_head_sha") }), ""},
		"an id out of form": {same(func(d map[string]any) { d["uuid"] = "../../../user" }), ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, _, _, m := stackFake(t)
			m.NextAsk(fakegithub.StackFault{Details: tt.details})
			_, err := c.AskMerge(context.Background(), ask2)
			var e *MergeInProgressError
			if !errors.As(err, &e) || e.UUID != tt.want {
				t.Errorf("err = %#v, want the id %q", err, tt.want)
			}
		})
	}
	// The details beside the status.
	details := `"uuid":"` + uuid + `","expected_head_sha":"` + asyncHead2 + `","merge_method":"squash","merge_action":"direct_merge"`
	c, _, _, m := stackFake(t)
	m.NextAsk(fakegithub.StackFault{Status: http.StatusConflict, Body: "{" + details + "}"})
	var e *MergeInProgressError
	if _, err := c.AskMerge(context.Background(), ask2); !errors.As(err, &e) || e.UUID != uuid {
		t.Errorf("err = %#v", err)
	}
	// A 409 that names no request may be of the one asked for: it is not known to be refused.
	for _, body := range []string{`{"message":"Head branch was modified"}`, `<html>`, "{" + details + `,"bypass_rules":true,"bypass_rules":false}`} {
		c, _, _, m := stackFake(t)
		m.NextAsk(fakegithub.StackFault{Status: http.StatusConflict, Body: body})
		_, err := c.AskMerge(context.Background(), ask2)
		if e = nil; errors.As(err, &e) || DeliveryOf(err) != Unknown {
			t.Errorf("%s: err = %#v", body, err)
		}
	}
}

// An answer that is not what GitHub documents is not known to have failed: the merge may
// be on its way.
func TestAskMergeAnswersNotOfTheirForm(t *testing.T) {
	t.Parallel()
	for name, f := range map[string]fakegithub.StackFault{
		"not JSON":       {Body: "<html>"},
		"another status": {Body: `{"status":"soon","details":{}}`},
		"no id":          {Body: `{"status":"pending","details":{"merge_method":"squash"}}`},
		"a server error": {Status: http.StatusBadGateway, Message: "bad"},
		"cut":            {Cut: true},
	} {
		c, _, _, m := stackFake(t)
		m.NextAsk(f)
		if _, err := c.AskMerge(context.Background(), ask2); err == nil || DeliveryOf(err) != Unknown {
			t.Errorf("%s: %v (%v)", name, err, DeliveryOf(err))
		}
	}
	for _, status := range []int{http.StatusBadRequest, http.StatusForbidden, http.StatusUnprocessableEntity} {
		c, _, _, m := stackFake(t)
		m.NextAsk(fakegithub.StackFault{Status: status, Message: "no \x1b[31mway " + secret})
		_, err := c.AskMerge(context.Background(), ask2)
		if DeliveryOf(err) != Refused || strings.Contains(err.Error(), "\x1b") || strings.Contains(err.Error(), secret) {
			t.Errorf("%d: %v", status, err)
		}
	}
}

// The token goes nowhere GitHub's answer sends it: a redirect is not followed, neither of
// what is asked nor of what is read.
func TestAskMergeRedirect(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	t.Cleanup(other.Close)
	c, f, _, m := stackFake(t)
	m.NextAsk(fakegithub.StackFault{Redirect: other.URL + "/steal"})
	if _, err := c.AskMerge(context.Background(), ask2); err == nil {
		t.Error("a redirected merge was taken")
	}
	m.NextGet(fakegithub.StackFault{Redirect: other.URL + "/steal"})
	if _, err := c.AskedMerge(context.Background(), "octo", "hello", 2, "0a1b2c3d-0000-4000-8000-000000000001"); err == nil {
		t.Error("a redirected result was taken")
	}
	if hits.Load() != 0 {
		t.Error("the other host was asked")
	}
	if n := len(f.Requests()); n != 2 {
		t.Errorf("%d requests: one was sent again", n)
	}
}

// What is not of its form is asked of nobody.
func TestAskMergeForms(t *testing.T) {
	t.Parallel()
	c, f, _, _ := stackFake(t)
	for _, change := range []func(a *MergeAsk){
		func(a *MergeAsk) { a.Owner = "../x" }, func(a *MergeAsk) { a.Repo = ".." }, func(a *MergeAsk) { a.Number = 0 },
		func(a *MergeAsk) { a.HeadOID = "HEAD" }, func(a *MergeAsk) { a.Method = "squash" }, func(a *MergeAsk) { a.Method = "" },
	} {
		a := ask2
		change(&a)
		if _, err := c.AskMerge(context.Background(), a); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", a, err)
		}
	}
	for _, id := range []string{"", "x", "../../../user", "0a1b2c3d-0000-4000-8000-000000000001/x", "0a1b2c3d-0000-4000-8000-00000000000g"} {
		if _, err := c.AskedMerge(context.Background(), "octo", "hello", 2, id); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", id, err)
		}
	}
	if n := len(f.Requests()); n != 0 {
		t.Errorf("%d requests", n)
	}
}

// A stack is read with its pull requests from the bottom, their texts safe to show, and
// the ones asked by id beside it.
func TestStackPulls(t *testing.T) {
	t.Parallel()
	c, _, p, _ := stackFake(t)
	p.EditPull(1, func(pr *fakegithub.PR) { pr.AuthorID, pr.AuthorLogin = "U_x", "octocat" })
	p.EditPull(3, func(pr *fakegithub.PR) { pr.Draft, pr.Stack.Queued = true, true })
	got, err := c.StackPulls(context.Background(), []string{"PR_1", "PR_9", "PR_2"}, "PR_2")
	if err != nil {
		t.Fatal(err)
	}
	if got.Stack != (PullStack{Number: 40, Size: 3, Base: "main"}) || !got.Whole || len(got.Pulls) != 3 || len(got.Asked) != 2 {
		t.Fatalf("%+v", got)
	}
	a, b, d := got.Pulls[0], got.Pulls[1], got.Pulls[2]
	if a.Mine || a.Author != "octocat" || a.Position != 1 || a.HeadOID != asyncHead1 || a.BaseBranch != "main" || a.HeadBranch != "feat/a" || a.State != "OPEN" {
		t.Errorf("bottom = %+v", a)
	}
	if !b.Mine || b.Title != "pull [31mfeat/b" || b.BaseRepo != "octo/hello" || b.ID != "PR_2" || b.BaseBranch != "feat/a" {
		t.Errorf("middle = %+v", b)
	}
	if !d.Draft || !d.Queued {
		t.Errorf("top = %+v", d)
	}
	if got.Asked[0].ID != "PR_1" || got.Asked[1].ID != "PR_2" {
		t.Errorf("asked = %+v", got.Asked)
	}
	p.SetStack(2, nil)
	if got, err := c.StackPulls(context.Background(), []string{"PR_2"}, "PR_2"); err != nil || got.Stack != (PullStack{}) || len(got.Asked) != 1 {
		t.Errorf("out of the stack: %+v, %v", got, err)
	}
}

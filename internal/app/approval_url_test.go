package app

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// recorded.ops[].url and pending (openspec/changes/hub-feed design.md 1 章, #214): made
// from the registration, the change's pull request and the store's mark only.

type fixedRegistry string

func (r fixedRegistry) RegisteredRepo(context.Context) (string, error) { return string(r), nil }

// showRecorded reads approval show with reg as the registration (nil: no reader).
func (f *sendFix) showRecorded(t *testing.T, reg RepoRegistry) *readmodel.ApprovalRecorded {
	t.Helper()
	show := NewApprovalShow(approvalOpenerFix{f}, f.hgit, f.clock, "/home/x", nil)
	if reg != nil {
		show = show.WithRegisteredRepo(reg)
	}
	a, err := show.Show(context.Background(), f.change)
	if err != nil {
		t.Fatal(err)
	}
	if a.Recorded == nil {
		t.Fatalf("no record: %+v", a)
	}
	return a.Recorded
}

func opsWith(r *readmodel.ApprovalRecorded, op string) []readmodel.ApprovalRecordedOp {
	var out []readmodel.ApprovalRecordedOp
	for _, o := range r.Ops {
		if o.Op == op {
			out = append(out, o)
		}
	}
	return out
}

// sentReplyAndComment sends a reply to the line thread and a comment on the conversation
// at once (respond_pr).
func sentReplyAndComment(t *testing.T) *sendFix {
	t.Helper()
	ctx := context.Background()
	f, _, _ := fixed(t)
	var conv readmodel.Thread
	for _, th := range f.ghThreads(t) {
		if th.GitHub != nil && th.GitHub.Subject == "conversation" {
			conv = th
		}
	}
	if _, err := f.review.DraftReply(ctx, pubUser, conv.ID, "全体へ"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.PickReply(ctx, pubUser, conv.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.publish.ApproveRespond(ctx, pubUser, f.prepareRespond(t)); err != nil {
		t.Fatal(err)
	}
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	return f
}

var placeRE = regexp.MustCompile(`^https://github\.com/acme/api/pull/1#(discussion_r|issuecomment-)[0-9]+$`)

func TestApprovalURLFromTheRegistration(t *testing.T) {
	t.Parallel()
	f := sentReplyAndComment(t)
	// The store's names and the payload's are rewritten: the registration's are used.
	f.exec(t, `UPDATE repo_meta SET owner = 'evil', name = 'other'`)
	f.exec(t, `UPDATE outbox SET payload = json_set(payload, '$.owner', 'evil', '$.name', 'other')`)
	r := f.showRecorded(t, fixedRegistry("acme/api"))
	reply, comment := opsWith(r, "reply_thread"), opsWith(r, "comment_pr")
	if len(reply) != 1 || !placeRE.MatchString(reply[0].URL) || !strings.Contains(reply[0].URL, "#discussion_r") || reply[0].Pending {
		t.Errorf("reply = %+v", reply)
	}
	if len(comment) != 1 || !placeRE.MatchString(comment[0].URL) || !strings.Contains(comment[0].URL, "#issuecomment-") {
		t.Errorf("comment = %+v", comment)
	}
	for _, op := range []string{"push_branch", "resolve_thread", "request_reviews"} {
		for _, o := range opsWith(r, op) {
			if o.URL != "" || o.Pending {
				t.Errorf("%s has a place: %+v", op, o)
			}
		}
	}
	// Not registered, or no reader: no url.
	for _, reg := range []RepoRegistry{nil, fixedRegistry("")} {
		for _, o := range f.showRecorded(t, reg).Ops {
			if o.URL != "" {
				t.Errorf("registration %v: url %q", reg, o.URL)
			}
		}
	}
}

func TestApprovalURLStoreRewrittenStaysOnThePage(t *testing.T) {
	t.Parallel()
	f := sentReplyAndComment(t)
	f.exec(t, `UPDATE outbox SET result = json_set(result, '$.url', 'https://evil.example/acme/api/pull/1#discussion_r5') WHERE kind = 'reply_thread'`)
	f.exec(t, `UPDATE outbox SET result = json_set(result, '$.url', 'https://github.com/evil/other/pull/9#issuecomment-77') WHERE kind = 'comment_pr'`)
	r := f.showRecorded(t, fixedRegistry("acme/api"))
	// The result's URL of another host gives no mark; the imported comment's of the same
	// node id does (design.md 1.3, 印の出どころ), on the registered page.
	if o := opsWith(r, "reply_thread"); len(o) != 1 || !placeRE.MatchString(o[0].URL) {
		t.Errorf("another host: %+v", o)
	}
	f.exec(t, `UPDATE comments SET gh_url = 'https://evil.example/x#discussion_r1' WHERE gh_url LIKE '%discussion_r%'`)
	r = f.showRecorded(t, fixedRegistry("acme/api"))
	if o := opsWith(r, "reply_thread"); len(o) != 1 || o[0].URL != "" {
		t.Errorf("another host, both: %+v", o)
	}
	if o := opsWith(r, "comment_pr"); len(o) != 1 || o[0].URL != "https://github.com/acme/api/pull/1#issuecomment-77" {
		t.Errorf("another repository: %+v", o)
	}
	// The payload's pull request is not the change's: none.
	f.exec(t, `UPDATE outbox SET payload = json_set(payload, '$.number', 9)`)
	for _, o := range f.showRecorded(t, fixedRegistry("acme/api")).Ops {
		if o.URL != "" {
			t.Errorf("another pull request: %+v", o)
		}
	}
}

func TestApprovalURLStackedThenSubmitted(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approvePending(t, false)
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v", res)
	}
	r := f.showRecorded(t, fixedRegistry("acme/api"))
	if o := opsWith(r, "reply_thread"); len(o) != 1 || !o[0].Pending || o[0].URL != "" {
		t.Fatalf("stacked = %+v", o)
	}
	f.hub.submitPending(1)
	f.syncPR(t)
	r = f.showRecorded(t, fixedRegistry("acme/api"))
	if o := opsWith(r, "reply_thread"); len(o) != 1 || o[0].Pending || !placeRE.MatchString(o[0].URL) {
		t.Errorf("submitted = %+v", o)
	}
}

func TestApprovalURLStackedThenGone(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approvePending(t, false)
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v", res)
	}
	f.hub.deletePending(1)
	f.syncPR(t)
	r := f.showRecorded(t, fixedRegistry("acme/api"))
	if o := opsWith(r, "reply_thread"); len(o) != 1 || o[0].Pending || o[0].URL != "" {
		t.Errorf("gone = %+v", o)
	}
}

package ghsync

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Putting an artifact: the reading its screen and its send make, and what GitHub's answers
// become (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4・6・7 章).

func artSender(t *testing.T) (*Sender, *fakegithub.Pulls, fakegithub.PR, review.PRLink) {
	t.Helper()
	s, p := sender(t)
	s.gap = 0
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	p.EditReview(pr.Number, func(r *fakegithub.ReviewData) { r.HeadOID = goodOID })
	return s, p, pr, review.PRLink{Owner: "octo", Name: "hello", Number: pr.Number, NodeID: pr.ID}
}

func artOp(p *fakegithub.Pulls, pr fakegithub.PR, name, body string) outbox.Op {
	return outbox.Op{ID: "op_1", ApprovalKind: outbox.ApprovalArtifact, Kind: outbox.KindPutArtifact, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
		Artifact: &outbox.ArtifactPayload{Owner: "octo", Name: "hello", Number: pr.Number, PRNodeID: pr.ID, ViewerDBID: p.ViewerDatabaseID(),
			ArtifactName: name, Type: "generic", AfterBody: body, CommitOID: goodOID, ProposedBy: "agent:cli"}}
}

func TestArtifactTargetReadsMine(t *testing.T) {
	t.Parallel()
	s, p, pr, link := artSender(t)
	p.AddArtifact(pr.Number, fakegithub.Artifact{Name: "report", Body: "one", Updater: "hanako", UpdaterID: 9})
	p.AddArtifact(pr.Number, fakegithub.Artifact{Name: "report", Body: "theirs", Creator: "rev", CreatorID: 7})
	got, err := s.ArtifactTarget(ctx, link)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Found || got.NodeID != pr.ID || got.HeadOID != goodOID || !got.AuthorIsViewer || got.ViewerID != "U_me" || got.ViewerLogin != "me" ||
		got.ViewerDBID != p.ViewerDatabaseID() || got.ReadAt.IsZero() || len(got.Mine) != 1 || got.Mine[0].Body != "one" || got.Mine[0].UpdaterID != 9 {
		t.Errorf("%+v", got)
	}
	// An account whose number is not known has nothing of its own.
	p.SetViewerDatabaseID(0)
	if got, err = s.ArtifactTarget(ctx, link); err != nil || got.ViewerDBID != 0 || len(got.Mine) != 0 {
		t.Errorf("%+v, %v", got, err)
	}
}

// Every artifact is read, over the pages and with a page too large; a list that cannot be
// read whole is an error, not a part of it.
func TestArtifactTargetReadsAllOrNothing(t *testing.T) {
	t.Parallel()
	t.Run("pages", func(t *testing.T) {
		t.Parallel()
		s, p, pr, link := artSender(t)
		for i := range 130 {
			p.AddArtifact(pr.Number, fakegithub.Artifact{Name: fmt.Sprintf("a%d", i)})
		}
		if got, err := s.ArtifactTarget(ctx, link); err != nil || len(got.Mine) != 130 {
			t.Errorf("%d, %v", len(got.Mine), err)
		}
		p.FailArtifacts(pr.Number, &fakegithub.ArtifactsFault{LargeOver: 25})
		if got, err := s.ArtifactTarget(ctx, link); err != nil || len(got.Mine) != 130 {
			t.Errorf("halved: %d, %v", len(got.Mine), err)
		}
		p.FailArtifacts(pr.Number, &fakegithub.ArtifactsFault{LargeOver: 6})
		if got, err := s.ArtifactTarget(ctx, link); !errors.Is(err, errArtifactsUnread) || got.Mine != nil {
			t.Errorf("too many pages: %d, %v", len(got.Mine), err)
		}
	})
	for name, tc := range map[string]struct {
		set  func(p *fakegithub.Pulls, n int)
		want string
	}{
		"one not of its form": {func(p *fakegithub.Pulls, n int) { p.AddArtifact(n, fakegithub.Artifact{Name: "bad\nname"}) }, "知らない形"},
		"not a list":          {func(p *fakegithub.Pulls, n int) { p.FailArtifacts(n, &fakegithub.ArtifactsFault{Body: "{}"}) }, "知らない形"},
		"404":                 {func(p *fakegithub.Pulls, n int) { p.FailArtifacts(n, &fakegithub.ArtifactsFault{Status: 404}) }, "GitHub の答え: 404"},
		"429":                 {func(p *fakegithub.Pulls, n int) { p.FailArtifacts(n, &fakegithub.ArtifactsFault{Status: 429}) }, "待つよう"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, p, pr, link := artSender(t)
			tc.set(p, pr.Number)
			if _, err := s.ArtifactTarget(ctx, link); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%v", err)
			}
			seen := s.LookArtifact(ctx, vf(t, artOp(p, pr, "report", "x")))
			if seen.Failed == nil || !strings.Contains(seen.Failed.Message, tc.want) ||
				(seen.Failed.Outcome != outbox.Retryable && seen.Failed.Outcome != outbox.NotSent) {
				t.Errorf("%+v", seen.Failed)
			}
		})
	}
}

func TestLookArtifact(t *testing.T) {
	t.Parallel()
	s, p, pr, _ := artSender(t)
	look := func(name string) outbox.ArtifactSeen {
		return s.LookArtifact(ctx, vf(t, artOp(p, pr, name, "after\n")))
	}
	p.AddArtifact(pr.Number, fakegithub.Artifact{Name: "report", Body: "theirs", Creator: "rev", CreatorID: 7})
	if got := look("report"); got.Failed != nil || !got.Found || got.Alike != 0 || got.Has || !got.AuthorIsViewer || got.HeadOID != goodOID ||
		got.ViewerDBID != p.ViewerDatabaseID() {
		t.Errorf("another person's of the name: %+v", got)
	}
	a := p.AddArtifact(pr.Number, fakegithub.Artifact{Name: "report", Body: "after\r\n\n", CommitOID: goodOID})
	if got := look("report"); !got.Has || got.Alike != 1 || !got.IsAfter || got.Number != a.Number || got.Commit != goodOID ||
		got.SHA != review.ArtifactBodySHA("after\r\n\n") || got.Item == nil || got.Item.Number != a.Number {
		t.Errorf("mine: %+v", got)
	}
	if got := look("Report"); got.Has || got.Alike != 1 || !got.OtherSpelling {
		t.Errorf("another spelling: %+v", got)
	}
	// Of another type it is not the after, nor the before of any payload.
	p.EditArtifact(pr.Number, a.Number, func(a *fakegithub.Artifact) { a.Type = "embedded_html" })
	if got := look("report"); !got.Has || got.IsAfter || got.SHA != "" {
		t.Errorf("another type: %+v", got)
	}
	p.EditReview(pr.Number, func(r *fakegithub.ReviewData) { r.HeadRepo = "fork/hello" })
	if got := look("report"); got.AuthorIsViewer {
		t.Error("a fork's is taken for the viewer's")
	}
	p.SetViewer("U_two", "two")
	if got := look("report"); got.Failed != nil || got.ViewerID != "U_two" || got.AuthorIsViewer {
		t.Errorf("another account: %+v", got)
	}
}

func TestPutArtifactReports(t *testing.T) {
	t.Parallel()
	other := map[string]any{"login": "rev", "id": 7}
	for name, tc := range map[string]struct {
		fault *fakegithub.ArtifactPutFault
		want  outbox.Outcome
		say   string
	}{
		"done":                {nil, outbox.Sent, ""},
		"404":                 {&fakegithub.ArtifactPutFault{Status: 404}, outbox.Refused, "Feature preview"},
		"403":                 {&fakegithub.ArtifactPutFault{Status: 403, Message: "Forbidden"}, outbox.Refused, "GitHub の答え: 403"},
		"409":                 {&fakegithub.ArtifactPutFault{Status: 409}, outbox.Moved, "複数あります"},
		"422":                 {&fakegithub.ArtifactPutFault{Status: 422, Message: "bad\x1b[31m name"}, outbox.Refused, "bad[31m name"},
		"429":                 {&fakegithub.ArtifactPutFault{Status: 429, Header: map[string]string{"Retry-After": "60"}}, outbox.NotSent, "待つよう"},
		"500":                 {&fakegithub.ArtifactPutFault{Status: 500}, outbox.Unsure, ""},
		"cut after":           {&fakegithub.ArtifactPutFault{CutAfter: true}, outbox.Unsure, ""},
		"another name":        {&fakegithub.ArtifactPutFault{Answer: map[string]any{"name": "Report"}}, outbox.Moved, "名前"},
		"another maker":       {&fakegithub.ArtifactPutFault{Answer: map[string]any{"creator": other}}, outbox.Moved, "作った人"},
		"another type":        {&fakegithub.ArtifactPutFault{Answer: map[string]any{"type": "embedded_html"}}, outbox.Moved, "種類"},
		"another body":        {&fakegithub.ArtifactPutFault{Answer: map[string]any{"body": "x"}}, outbox.Moved, "本文"},
		"another commit":      {&fakegithub.ArtifactPutFault{Answer: map[string]any{"commit_oid": nil}}, outbox.Moved, "コミット"},
		"replaced, not made":  {&fakegithub.ArtifactPutFault{AnswerStatus: 200}, outbox.Moved, "番号"},
		"an answer not known": {&fakegithub.ArtifactPutFault{Raw: "{}"}, outbox.Unsure, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, p, pr, _ := artSender(t)
			p.FailArtifactPut(tc.fault)
			r := s.PutArtifact(ctx, vf(t, artOp(p, pr, "report", "after\n")))
			if r.Outcome != tc.want || !strings.Contains(r.Message, tc.say) {
				t.Errorf("%+v", r)
			}
			if tc.want == outbox.Sent && (r.Result.Number != 1 || r.Artifact == nil || r.Artifact.Body != "after\n" || r.Result.At.IsZero()) {
				t.Errorf("%+v", r)
			}
			if n := len(p.ArtifactPuts()); n != 1 {
				t.Errorf("%d puts", n)
			}
		})
	}
	// Replacing: the number is the before's, and a new one made is not what was approved.
	s, p, pr, _ := artSender(t)
	p.AddArtifact(pr.Number, fakegithub.Artifact{Name: "x", Creator: "rev", CreatorID: 7})
	a := p.AddArtifact(pr.Number, fakegithub.Artifact{Name: "report", Body: "before"})
	o := artOp(p, pr, "report", "after\n")
	o.Artifact.HasBefore, o.Artifact.BeforeNumber, o.Artifact.BeforeSHA = true, a.Number, review.ArtifactBodySHA("before")
	if r := s.PutArtifact(ctx, vf(t, o)); r.Outcome != outbox.Sent || r.Result.Number != a.Number {
		t.Errorf("%+v", r)
	}
	o.Artifact.BeforeNumber = 1
	if r := s.PutArtifact(ctx, vf(t, o)); r.Outcome != outbox.Moved || !strings.Contains(r.Message, "番号") {
		t.Errorf("another number: %+v", r)
	}
	// gh's account is not the approval's: nothing is put.
	n := len(p.ArtifactPuts())
	o.Viewer = outbox.Viewer{ID: "U_two", Login: "two"}
	if r := s.PutArtifact(ctx, vf(t, o)); r.Outcome != outbox.Moved || len(p.ArtifactPuts()) != n {
		t.Errorf("another account: %+v", r)
	}
	if r := s.LookArtifact(ctx, vf(t, o)); r.Failed == nil || r.Failed.Outcome != outbox.Moved {
		t.Errorf("another account's look: %+v", r)
	}
	if r := s.PutArtifact(ctx, vf(t, editOp(pr, "a", "b"))); r.Outcome != outbox.Refused {
		t.Errorf("not an artifact's: %+v", r)
	}
}

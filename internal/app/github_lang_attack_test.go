package app

import (
	"context"
	"crypto/rand"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

type attackLangRemote struct {
	*langStubRemote
	pushed    int
	ensured   int
	ensuredOp *outbox.Op
	reviewed  int
	resolved  int
	requested int
}

func (r *attackLangRemote) Push(context.Context, outbox.PushPayload) outbox.Report {
	r.pushed++
	return outbox.Report{Outcome: outbox.Sent}
}
func (r *attackLangRemote) EnsurePending(_ context.Context, _ outbox.Op, body *outbox.Op) outbox.Report {
	r.ensured++
	r.ensuredOp = body
	r.seen.Pending = &outbox.PendingReview{ID: "PRR_1"}
	return outbox.Report{Outcome: outbox.Sent}
}
func (r *attackLangRemote) ReviewBody(context.Context, outbox.Op) outbox.Report {
	r.reviewed++
	return outbox.Report{Outcome: outbox.Sent}
}
func (r *attackLangRemote) Resolve(context.Context, outbox.Op) outbox.Report {
	r.resolved++
	return outbox.Report{Outcome: outbox.Sent}
}
func (r *attackLangRemote) RequestReviews(context.Context, outbox.Op) outbox.Report {
	r.requested++
	return outbox.Report{Outcome: outbox.Sent}
}

func (r *attackLangRemote) totalWrites() int {
	return r.created + r.replied + r.pushed + r.ensured + r.reviewed + r.resolved + r.requested
}

type attackLangGit struct {
	*langStubGit
	taskFile outbox.TaskFile
	taskErr  error
}

func (g *attackLangGit) TaskFile(context.Context, string) (outbox.TaskFile, error) {
	return g.taskFile, g.taskErr
}

type attackLangStore struct {
	mu sync.Mutex
	*langStubStore
}

func (s *attackLangStore) View(ctx context.Context, fn func(ReadTx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fn(&attackLangTx{langStubTx: &langStubTx{s: s.langStubStore}})
}

func (s *attackLangStore) Update(ctx context.Context, fn func(Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fn(&attackLangTx{langStubTx: &langStubTx{s: s.langStubStore}})
}

type attackLangTx struct {
	*langStubTx
}

func (t *attackLangTx) Threads(string) ([]review.Thread, error) {
	var out []review.Thread
	for _, th := range t.s.threads {
		out = append(out, th)
	}
	return out, nil
}

func (t *attackLangTx) RepliesOfChange(string) ([]review.GHReply, error) {
	var out []review.GHReply
	for _, r := range t.s.replies {
		out = append(out, r)
	}
	return out, nil
}

func (t *attackLangTx) SetPublished(_ string, number int, nodeID, url string, _ time.Time) error {
	t.s.change.State = review.StatePublished
	t.s.change.PRNumber = number
	t.s.change.PRNodeID = nodeID
	t.s.change.PRURL = url
	return nil
}

func (t *attackLangTx) SetPRLinkSig(_ string, sig string) error {
	t.s.change.PRLinkSig = sig
	return nil
}

type attackBusyLock struct {
	mu sync.Mutex
}

func (l *attackBusyLock) LockSend(context.Context) (func(), error) {
	if !l.mu.TryLock() {
		return nil, ErrSendBusy
	}
	return l.mu.Unlock, nil
}

// Even when the signer passes (e.g. a bug or test stub), sendOne and sendRespond hold
// every kind of operation if payload lang is tampered to any invalid value, without calling
// any remote write.
func TestAttackSendBlocksAllOpsOnTamperedLang(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	oidA := strings.Repeat("a", 40)
	oidB := strings.Repeat("b", 40)

	badLangs := []string{"en", "fr", "JA", "ja\n", " ja", "\x00", "ja\x1b[31m", strings.Repeat("ja", 5000)}

	t.Run("publish_pr KindPush blocked before push when create_pr has bad lang", func(t *testing.T) {
		for _, bad := range badLangs {
			fp := outbox.Fingerprint{
				Owner: "octo", Name: "hello", PushURL: "https://github.com/octo/hello.git",
				BaseBranch: "main", BaseOID: oidA, HeadBranch: "feat/x", HeadOID: oidB,
				Title: "t", Body: "b", ViewerID: "U_me", PushRuns: outbox.PushRunsDigest(nil), Lang: bad,
			}
			d := fp.Digest()
			st := &langStubStore{
				change: review.Change{ID: "chg_1", Role: review.RoleMine, State: review.StateOpen, HeadBranch: "feat/x", BaseBranch: "main", Title: "t", Body: "b"},
				meta:   review.RepoMeta{Owner: "octo", Name: "hello", Remote: "origin"},
				ops: map[string]outbox.Op{
					"op_1": {
						ID: "op_1", ChangeID: "chg_1", ApprovalID: "apv_1", Seq: 1, Kind: outbox.KindPush,
						State: outbox.Pending, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
						Push: &outbox.PushPayload{
							PushURL: "https://github.com/octo/hello.git", Remote: "origin", Branch: "feat/x",
							OID: oidB, PushRuns: outbox.PushRunsDigest(nil),
						},
						Digest: d,
					},
					"op_2": {
						ID: "op_2", ChangeID: "chg_1", ApprovalID: "apv_1", Seq: 2, Kind: outbox.KindCreatePR,
						State: outbox.Pending, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
						Marker: "abcdefghijABCDEFGHIJ01",
						Create: &outbox.CreatePayload{
							PushURL: "https://github.com/octo/hello.git", Owner: "octo", Name: "hello", RepoID: "R_1",
							Base: "main", BaseOID: oidA, Head: "feat/x", HeadOID: oidB, Title: "t", Body: "b",
							PushRuns: outbox.PushRunsDigest(nil), Lang: bad,
						},
						Digest: d,
					},
				},
				order: []string{"op_1", "op_2"},
			}
			rem := &attackLangRemote{langStubRemote: &langStubRemote{now: now, headOID: oidB}}
			pb := &Publish{
				deps:   deps{store: st, clock: fixedClock(now), rand: rand.Reader},
				git:    &langStubGit{headOID: oidB, baseOID: oidA, pushURL: "https://github.com/octo/hello.git"},
				remote: rem, lock: langStubLock{}, signer: langPassSigner{},
			}
			if _, err := pb.Send(ctx); err != nil {
				t.Fatal(err)
			}
			if st.ops["op_1"].State != outbox.Held || st.ops["op_1"].Result.Message != outbox.ErrBadLang.Error() {
				t.Fatalf("bad=%q: op_1 = %+v, want Held with ErrBadLang", bad, st.ops["op_1"])
			}
			if rem.totalWrites() != 0 {
				t.Fatalf("bad=%q: remote writes = %d, want 0", bad, rem.totalWrites())
			}
		}
	})

	respondKinds := []struct {
		name string
		kind outbox.Kind
		mode string
		subj review.GHSubject
	}{
		{"reply", outbox.KindReply, "", review.SubjectLine},
		{"comment", outbox.KindComment, "", review.SubjectConversation},
		{"pending_review", outbox.KindPendingReview, outbox.ModePending, review.SubjectLine},
		{"review_body", outbox.KindReviewBody, outbox.ModePending, review.SubjectConversation},
		{"resolve", outbox.KindResolve, "", review.SubjectLine},
		{"request", outbox.KindRequest, "", review.SubjectLine},
	}

	for _, rk := range respondKinds {
		for _, bad := range badLangs {
			t.Run(rk.name+"_"+bad, func(t *testing.T) {
				p := outbox.RespondPayload{
					Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1",
					PushURL: "https://github.com/octo/hello.git", Remote: "origin", Branch: "feat/x",
					HeadOID: oidB, GitHubOID: oidB, Mode: rk.mode, Lang: bad,
				}
				switch rk.kind {
				case outbox.KindReply:
					p.ThreadNodeID, p.ReplyID, p.Body = "PRRT_1", "rpl_1", "ok"
				case outbox.KindComment, outbox.KindReviewBody:
					p.ReplyID, p.Body = "rpl_1", "ok"
				case outbox.KindResolve:
					p.ThreadNodeID = "PRRT_1"
				case outbox.KindRequest:
					p.Reviewers = []outbox.Reviewer{{ID: "U_rev", Login: "rev"}}
				}
				op := outbox.Op{
					ID: "op_1", ChangeID: "chg_1", ApprovalID: "apv_1", ApprovalKind: outbox.ApprovalRespond,
					Seq: 1, Kind: rk.kind, Target: "thr_1", Marker: "abcdefghijABCDEFGHIJ01",
					State: outbox.Pending, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
					Respond: &p, Digest: outbox.RespondDigest(rk.kind, p, "U_me"),
				}
				st := &attackLangStore{
					langStubStore: &langStubStore{
						change: review.Change{ID: "chg_1", Role: review.RoleMine, State: review.StatePublished, HeadBranch: "feat/x", BaseBranch: "main", PRNumber: 1, PRNodeID: "PR_1", PRLinkSig: "sig"},
						meta:   review.RepoMeta{Owner: "octo", Name: "hello", Remote: "origin"},
						threads: map[string]review.Thread{
							"thr_1": {
								ID: "thr_1", ChangeID: "chg_1", Origin: review.OriginGitHub,
								GH: review.GHThread{NodeID: "PRRT_1", Subject: rk.subj, FirstComment: "C_1"},
							},
						},
						replies: map[string]review.GHReply{
							"rpl_1": {ID: "rpl_1", ChangeID: "chg_1", ThreadID: "thr_1", Body: "ok", State: review.ReplyDraft},
						},
						ops:   map[string]outbox.Op{"op_1": op},
						order: []string{"op_1"},
					},
				}
				seen := outbox.Seen{
					Found: true, PullRequestID: "PR_1", Open: true, CanReply: true,
					StarterID: "U_me", StarterCommentID: "C_1", At: now,
				}
				if rk.kind == outbox.KindReviewBody {
					seen.Pending = &outbox.PendingReview{ID: "PRR_1"}
				}
				rem := &attackLangRemote{langStubRemote: &langStubRemote{
					now:     now,
					headOID: oidB,
					seen:    seen,
				}}
				pb := &Publish{
					deps:   deps{store: st, clock: fixedClock(now), rand: rand.Reader},
					git:    &langStubGit{headOID: oidB, baseOID: oidA, pushURL: "https://github.com/octo/hello.git"},
					remote: rem, lock: langStubLock{}, signer: langPassSigner{}, linker: langStubLinker{},
				}
				if _, err := pb.Send(ctx); err != nil {
					t.Fatal(err)
				}
				if st.ops["op_1"].State != outbox.Held || st.ops["op_1"].Result.Message != outbox.ErrBadLang.Error() {
					t.Fatalf("op_1 = %+v, want Held with ErrBadLang", st.ops["op_1"])
				}
				if rem.totalWrites() != 0 {
					t.Fatalf("remote writes = %d, want 0", rem.totalWrites())
				}
			})
		}
	}
}

// bodyToMake skips a KindReviewBody operation whose Lang is invalid, so EnsurePending never
// creates a pending review with a tampered review body, and KindReviewBody is subsequently held.
func TestAttackBodyToMakeIgnoresInvalidReviewBodyLang(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	oidB := strings.Repeat("b", 40)

	pPending := outbox.RespondPayload{
		Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1",
		PushURL: "https://github.com/octo/hello.git", Remote: "origin", Branch: "feat/x",
		HeadOID: oidB, GitHubOID: oidB, Mode: outbox.ModePending, Lang: "",
	}
	pBody := pPending
	pBody.ReplyID, pBody.Body, pBody.Lang = "rpl_1", "overall", "fr"

	st := &langStubStore{
		change: review.Change{ID: "chg_1", Role: review.RoleMine, State: review.StatePublished, HeadBranch: "feat/x", BaseBranch: "main", PRNumber: 1, PRNodeID: "PR_1", PRLinkSig: "sig"},
		meta:   review.RepoMeta{Owner: "octo", Name: "hello", Remote: "origin"},
		threads: map[string]review.Thread{
			"thr_conv": {ID: "thr_conv", ChangeID: "chg_1", Origin: review.OriginGitHub, GH: review.GHThread{Subject: review.SubjectConversation}},
		},
		replies: map[string]review.GHReply{
			"rpl_1": {ID: "rpl_1", ChangeID: "chg_1", ThreadID: "thr_conv", Body: "overall", State: review.ReplyDraft},
		},
		ops: map[string]outbox.Op{
			"op_1": {
				ID: "op_1", ChangeID: "chg_1", ApprovalID: "apv_1", ApprovalKind: outbox.ApprovalRespond,
				Seq: 1, Kind: outbox.KindPendingReview, State: outbox.Pending, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
				Respond: &pPending, Digest: outbox.RespondDigest(outbox.KindPendingReview, pPending, "U_me"),
			},
			"op_2": {
				ID: "op_2", ChangeID: "chg_1", ApprovalID: "apv_1", ApprovalKind: outbox.ApprovalRespond,
				Seq: 2, Kind: outbox.KindReviewBody, Target: "thr_conv", Marker: "abcdefghijABCDEFGHIJ01",
				State: outbox.Pending, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
				Respond: &pBody, Digest: outbox.RespondDigest(outbox.KindReviewBody, pBody, "U_me"),
			},
		},
		order: []string{"op_1", "op_2"},
	}
	rem := &attackLangRemote{langStubRemote: &langStubRemote{
		now: now, headOID: oidB, seen: outbox.Seen{Found: true, PullRequestID: "PR_1", Open: true, At: now},
	}}
	pb := &Publish{
		deps:   deps{store: st, clock: fixedClock(now), rand: rand.Reader},
		git:    &langStubGit{headOID: oidB, baseOID: oidB, pushURL: "https://github.com/octo/hello.git"},
		remote: rem, lock: langStubLock{}, signer: langPassSigner{}, linker: langStubLinker{},
	}
	if _, err := pb.Send(ctx); err != nil {
		t.Fatal(err)
	}
	if rem.ensured != 1 || rem.ensuredOp != nil {
		t.Fatalf("ensured = %d, ensuredOp = %+v, want 1 with nil body", rem.ensured, rem.ensuredOp)
	}
	if st.ops["op_2"].State != outbox.Held || st.ops["op_2"].Result.Message != outbox.ErrBadLang.Error() {
		t.Fatalf("op_2 = %+v, want Held with ErrBadLang", st.ops["op_2"])
	}
	if rem.reviewed != 0 {
		t.Fatalf("reviewed = %d, want 0", rem.reviewed)
	}
}

// recordRespond refuses to mark a draft posted if ap.Lang is tampered (even if own=false),
// and still matches legacy English replies (Lang="") while the process runs in Japanese.
func TestAttackRecordRespondLangEdgeCases(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	fixOID := strings.Repeat("c", 40)

	for _, bad := range []string{"fr", "JA", "ja\n", "en"} {
		st := &langStubStore{
			change:  review.Change{ID: "chg_1", Role: review.RoleMine, State: review.StatePublished, PRNumber: 1, PRNodeID: "PR_1"},
			threads: map[string]review.Thread{"thr_1": {ID: "thr_1", ChangeID: "chg_1", Origin: review.OriginGitHub, GH: review.GHThread{NodeID: "PRRT_1", Subject: review.SubjectLine}}},
			replies: map[string]review.GHReply{"rpl_1": {ID: "rpl_1", ChangeID: "chg_1", ThreadID: "thr_1", Body: "ok", State: review.ReplyDraft}},
			fixes:   map[string][]review.FixLink{"thr_1": {{ThreadID: "thr_1", OID: fixOID}}},
		}
		pb := &Publish{
			deps:   deps{store: st, clock: fixedClock(now), rand: rand.Reader},
			git:    &langStubGit{},
			remote: &langStubRemote{now: now},
		}
		op := outbox.Op{
			ID: "op_1", ChangeID: "chg_1", ApprovalKind: outbox.ApprovalRespond, Kind: outbox.KindReply,
			Target: "thr_1", Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
			Result: outbox.Result{NodeID: "PRRC_1", URL: "https://github.com/octo/hello/pull/1#discussion_r1", At: now},
			Respond: &outbox.RespondPayload{
				Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1",
				HeadOID: strings.Repeat("b", 40), ThreadNodeID: "PRRT_1", ReplyID: "rpl_1",
				Body: outbox.ReplyBody(i18n.En, "ok", "octo", "hello", 1, []string{fixOID}), Lang: bad,
			},
		}
		if err := st.Update(ctx, func(tx Tx) error { return pb.recordRespond(ctx, tx, op, false, now) }); err != nil {
			t.Fatal(err)
		}
		if len(st.posted) != 0 {
			t.Fatalf("bad=%q: posted = %v, want empty", bad, st.posted)
		}
	}

	// Legacy English approval (Lang="") reconciled by a Japanese process marks the draft posted.
	i18n.SetDefaultForTests(t, i18n.Ja)
	enBody := outbox.ReplyBody(i18n.En, "fixed", "octo", "hello", 1, []string{fixOID})
	st := &langStubStore{
		change:  review.Change{ID: "chg_1", Role: review.RoleMine, State: review.StatePublished, PRNumber: 1, PRNodeID: "PR_1"},
		threads: map[string]review.Thread{"thr_1": {ID: "thr_1", ChangeID: "chg_1", Origin: review.OriginGitHub, GH: review.GHThread{NodeID: "PRRT_1", Subject: review.SubjectLine}}},
		replies: map[string]review.GHReply{"rpl_1": {ID: "rpl_1", ChangeID: "chg_1", ThreadID: "thr_1", Body: "fixed", State: review.ReplyDraft}},
		fixes:   map[string][]review.FixLink{"thr_1": {{ThreadID: "thr_1", OID: fixOID}}},
	}
	pb := &Publish{
		deps:   deps{store: st, clock: fixedClock(now), rand: rand.Reader},
		git:    &langStubGit{},
		remote: &langStubRemote{now: now},
	}
	op := outbox.Op{
		ID: "op_1", ChangeID: "chg_1", ApprovalKind: outbox.ApprovalRespond, Kind: outbox.KindReply,
		Target: "thr_1", Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
		Result: outbox.Result{NodeID: "PRRC_1", URL: "https://github.com/octo/hello/pull/1#discussion_r1", At: now},
		Respond: &outbox.RespondPayload{
			Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1",
			HeadOID: strings.Repeat("b", 40), ThreadNodeID: "PRRT_1", ReplyID: "rpl_1",
			Body: enBody, Lang: "",
		},
	}
	if err := st.Update(ctx, func(tx Tx) error { return pb.recordRespond(ctx, tx, op, false, now) }); err != nil {
		t.Fatal(err)
	}
	if len(st.posted) != 1 || st.posted[0] != "rpl_1" {
		t.Fatalf("posted = %v, want [rpl_1]", st.posted)
	}
}

// taskLink checks length limits using i18n.Default() and detects duplicate Asana URLs
// regardless of whether the body contains English or Japanese headings.
func TestAttackTaskLinkHeadingBoundaries(t *testing.T) {
	ctx := context.Background()
	link := outbox.TaskURL("12345")
	enSuffix := "\n\nAsana: " + link
	jaSuffix := "\n\nAsana のタスク: " + link
	boundaryBody := strings.Repeat("x", review.MaxDescriptionBytes-len(jaSuffix)+1)

	alEn := approvalLocal{
		git: &attackLangGit{
			langStubGit: &langStubGit{},
			taskFile:    outbox.TaskFile{Data: []byte(`{"task":"12345"}`), Where: ".asana.json"},
		},
	}
	i18n.SetDefaultForTests(t, i18n.En)
	gotLink, note, _ := alEn.taskLink(ctx, review.Change{HeadBranch: "feat/x", Body: boundaryBody})
	if gotLink != link || note != "" {
		t.Fatalf("En boundary: link=%q note=%q, want %q", gotLink, note, link)
	}
	i18n.SetDefaultForTests(t, i18n.Ja)
	gotLink, note, _ = alEn.taskLink(ctx, review.Change{HeadBranch: "feat/x", Body: boundaryBody})
	if gotLink != "" || note != outbox.TaskTooLong.In(i18n.Ja) {
		t.Fatalf("Ja boundary: link=%q note=%q, want rejected", gotLink, note)
	}
	if len(enSuffix) >= len(jaSuffix) {
		t.Fatalf("expected jaSuffix (%d) > enSuffix (%d)", len(jaSuffix), len(enSuffix))
	}

	// Duplicate detection works regardless of heading language in the body.
	for _, body := range []string{
		"summary\n\nAsana: " + link,
		"summary\n\nAsana のタスク: " + link,
	} {
		for _, l := range []i18n.Lang{i18n.En, i18n.Ja} {
			i18n.SetDefaultForTests(t, l)
			gotLink, note, _ := alEn.taskLink(ctx, review.Change{HeadBranch: "feat/x", Body: body})
			if gotLink != "" || note != outbox.TaskInBody.In(l) {
				t.Fatalf("lang=%v body=%q: link=%q note=%q", l, body, gotLink, note)
			}
		}
	}
}

// Concurrent Send calls under -race on a Japanese approval while Default() is English do not
// race or create duplicate PRs.
func TestAttackSendConcurrentRace(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	oidA := strings.Repeat("a", 40)
	oidB := strings.Repeat("b", 40)
	fp := outbox.Fingerprint{
		Owner: "octo", Name: "hello", PushURL: "https://github.com/octo/hello.git",
		BaseBranch: "main", BaseOID: oidA, HeadBranch: "feat/x", HeadOID: oidB,
		Title: "t", Body: "b", ViewerID: "U_me", PushRuns: outbox.PushRunsDigest(nil), Lang: "ja",
	}
	st := &attackLangStore{
		langStubStore: &langStubStore{
			change: review.Change{ID: "chg_1", Role: review.RoleMine, State: review.StateOpen, HeadBranch: "feat/x", BaseBranch: "main", Title: "t", Body: "b"},
			meta:   review.RepoMeta{Owner: "octo", Name: "hello", Remote: "origin"},
			ops: map[string]outbox.Op{
				"op_1": {
					ID: "op_1", ChangeID: "chg_1", ApprovalID: "apv_1", Seq: 1, Kind: outbox.KindCreatePR,
					Marker: "abcdefghijABCDEFGHIJ01", State: outbox.Pending, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
					Create: &outbox.CreatePayload{
						PushURL: "https://github.com/octo/hello.git", Owner: "octo", Name: "hello", RepoID: "R_1",
						Base: "main", BaseOID: oidA, Head: "feat/x", HeadOID: oidB, Title: "t", Body: "b",
						PushRuns: outbox.PushRunsDigest(nil), Lang: "ja",
					},
					Digest: fp.Digest(),
				},
			},
			order: []string{"op_1"},
		},
	}
	var created atomic.Int32
	rem := &attackConcurrentRemote{langStubRemote: &langStubRemote{now: now, headOID: oidB}, created: &created}
	pb := &Publish{
		deps:   deps{store: st, clock: fixedClock(now), rand: rand.Reader},
		git:    &langStubGit{headOID: oidB, baseOID: oidA, pushURL: "https://github.com/octo/hello.git"},
		remote: rem, lock: &attackBusyLock{}, signer: langPassSigner{},
	}

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := pb.Send(ctx); err != nil {
				t.Errorf("Send: %v", err)
			}
		}()
	}
	wg.Wait()
	if got := created.Load(); got != 1 {
		t.Fatalf("created = %d, want 1", got)
	}
}

type attackConcurrentRemote struct {
	*langStubRemote
	created *atomic.Int32
}

func (r *attackConcurrentRemote) Create(context.Context, outbox.Op, []string) outbox.Report {
	r.created.Add(1)
	return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{Number: 1, NodeID: "PR_1", URL: "https://github.com/octo/hello/pull/1"}}
}

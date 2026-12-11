package app

import (
	"context"
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// Stubs for testing app's own Lang handling even when the signer verifies everything (defense
// in depth when a payload's lang is broken or tampered).

type langStubStore struct {
	change  review.Change
	meta    review.RepoMeta
	threads map[string]review.Thread
	replies map[string]review.GHReply
	fixes   map[string][]review.FixLink
	ops     map[string]outbox.Op
	order   []string
	posted  []string
}

func (s *langStubStore) View(_ context.Context, fn func(ReadTx) error) error {
	return fn(&langStubTx{s: s})
}

func (s *langStubStore) Update(_ context.Context, fn func(Tx) error) error {
	return fn(&langStubTx{s: s})
}

type langStubTx struct {
	Tx
	s *langStubStore
}

func (t *langStubTx) RepoMeta() (review.RepoMeta, bool, error) { return t.s.meta, true, nil }
func (t *langStubTx) Change(string) (review.Change, error)     { return t.s.change, nil }
func (t *langStubTx) Thread(id string) (review.Thread, error) {
	if th, ok := t.s.threads[id]; ok {
		return th, nil
	}
	return review.Thread{}, review.ErrNotFound
}
func (t *langStubTx) Reply(id string) (review.GHReply, bool, error) {
	r, ok := t.s.replies[id]
	return r, ok, nil
}
func (t *langStubTx) FixLinks(threadID string) ([]review.FixLink, error) {
	return t.s.fixes[threadID], nil
}
func (t *langStubTx) Op(id string) (outbox.Op, error) {
	if o, ok := t.s.ops[id]; ok {
		return o, nil
	}
	return outbox.Op{}, review.ErrNotFound
}
func (t *langStubTx) OpsOfChange(string) ([]outbox.Op, error) {
	var out []outbox.Op
	for _, id := range t.s.order {
		out = append(out, t.s.ops[id])
	}
	return out, nil
}
func (t *langStubTx) OpsOfApproval(apv string) ([]outbox.Op, error) {
	var out []outbox.Op
	for _, id := range t.s.order {
		if t.s.ops[id].ApprovalID == apv {
			out = append(out, t.s.ops[id])
		}
	}
	return out, nil
}
func (t *langStubTx) OpsInState(states ...outbox.State) ([]outbox.Op, error) {
	want := map[outbox.State]bool{}
	for _, st := range states {
		want[st] = true
	}
	var out []outbox.Op
	for _, id := range t.s.order {
		if want[t.s.ops[id].State] {
			out = append(out, t.s.ops[id])
		}
	}
	return out, nil
}
func (t *langStubTx) UpdateOp(o outbox.Op) error { t.s.ops[o.ID] = o; return nil }
func (t *langStubTx) PostReply(id, _, _, _, _ string, _ bool, _ time.Time) (bool, error) {
	t.s.posted = append(t.s.posted, id)
	return true, nil
}
func (t *langStubTx) AddPostedComment(review.Comment) error { return nil }
func (t *langStubTx) UpdateGHThread(review.Thread) error    { return nil }
func (t *langStubTx) SetThreadChoices(review.Thread) error  { return nil }
func (t *langStubTx) InsertOp(o outbox.Op) error            { t.s.ops[o.ID] = o; return nil }
func (t *langStubTx) LastRequestedRound(string) (review.Round, bool, error) {
	return review.Round{}, false, nil
}

type langStubGit struct {
	PublishGit
	headOID string
	baseOID string
	pushURL string
}

func (g *langStubGit) PushURL(context.Context, string, string, string) (string, error) {
	return g.pushURL, nil
}
func (g *langStubGit) TrackingOID(context.Context, string, string) (string, bool, error) {
	return g.baseOID, true, nil
}
func (g *langStubGit) BranchOID(context.Context, string) (string, error) { return g.headOID, nil }
func (g *langStubGit) PushRuns(context.Context, string) ([]outbox.PushRun, error) {
	return nil, nil
}
func (g *langStubGit) IsAncestor(context.Context, string, string) (bool, error) { return true, nil }

type langStubRemote struct {
	Remote
	now     time.Time
	headOID string
	seen    outbox.Seen
	created int
	replied int
}

func (r *langStubRemote) Now() time.Time { return r.now }
func (r *langStubRemote) Viewer(context.Context) (outbox.Viewer, error) {
	return outbox.Viewer{ID: "U_me", Login: "me"}, nil
}
func (r *langStubRemote) RemoteBranch(context.Context, string, string) (string, bool, error) {
	return r.headOID, true, nil
}
func (r *langStubRemote) Look(context.Context, outbox.Op) outbox.Seen { return r.seen }
func (r *langStubRemote) Create(context.Context, outbox.Op, []string) outbox.Report {
	r.created++
	return outbox.Report{Outcome: outbox.Sent}
}
func (r *langStubRemote) Reply(context.Context, outbox.Op) outbox.Report {
	r.replied++
	return outbox.Report{Outcome: outbox.Sent}
}

type langStubLock struct{}

func (langStubLock) LockSend(context.Context) (func(), error) { return func() {}, nil }

type langPassSigner struct{}

func (langPassSigner) Sign([]byte) (string, error)         { return "sig", nil }
func (langPassSigner) Verify([]byte, string) (bool, error) { return true, nil }
func (langPassSigner) Revoke(string) error                 { return nil }
func (langPassSigner) Revoked(string) (bool, error)        { return false, nil }

type langStubLinker struct{}

func (langStubLinker) VerifyLink([]byte, string) (bool, error) { return true, nil }
func (langStubLinker) SignLink([]byte) (string, error)         { return "sig", nil }

// Even when the signer passes, sendOne and sendRespond hold an operation with an invalid
// payload lang ("fr") or a respond payload whose lang was flipped without updating its
// body/digest, and never call Remote.
func TestSendRefusesInvalidOrMismatchedBodyLang(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	oidA := strings.Repeat("a", 40)
	oidB := strings.Repeat("b", 40)
	fixOID := strings.Repeat("c", 40)

	t.Run("create_pr invalid lang", func(t *testing.T) {
		st := &langStubStore{
			change: review.Change{ID: "chg_1", Role: review.RoleMine, State: review.StateOpen, HeadBranch: "feat/x", BaseBranch: "main", Title: "t", Body: "b"},
			meta:   review.RepoMeta{Owner: "octo", Name: "hello", Remote: "origin"},
			ops: map[string]outbox.Op{
				"op_1": {
					ID: "op_1", ChangeID: "chg_1", ApprovalID: "apv_1", Seq: 1, Kind: outbox.KindCreatePR,
					State: outbox.Pending, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
					Create: &outbox.CreatePayload{
						PushURL: "https://github.com/octo/hello.git", Owner: "octo", Name: "hello", RepoID: "R_1",
						Base: "main", BaseOID: oidA, Head: "feat/x", HeadOID: oidB, Title: "t", Body: "b",
						PushRuns: outbox.PushRunsDigest(nil), Lang: "fr",
					},
					Digest: (outbox.Fingerprint{
						Owner: "octo", Name: "hello", PushURL: "https://github.com/octo/hello.git",
						BaseBranch: "main", BaseOID: oidA, HeadBranch: "feat/x", HeadOID: oidB,
						Title: "t", Body: "b", ViewerID: "U_me", PushRuns: outbox.PushRunsDigest(nil), Lang: "fr",
					}).Digest(),
				},
			},
			order: []string{"op_1"},
		}
		rem := &langStubRemote{now: now, headOID: oidB}
		pb := &Publish{
			deps:   deps{store: st, clock: fixedClock(now), rand: rand.Reader},
			git:    &langStubGit{headOID: oidB, baseOID: oidA, pushURL: "https://github.com/octo/hello.git"},
			remote: rem, lock: langStubLock{}, signer: langPassSigner{},
		}
		if _, err := pb.Send(ctx); err != nil {
			t.Fatal(err)
		}
		if st.ops["op_1"].State != outbox.Held || rem.created != 0 || st.ops["op_1"].Result.Message != outbox.ErrBadLang.Error() {
			t.Fatalf("op = %+v, created = %d", st.ops["op_1"], rem.created)
		}
	})

	t.Run("respond_pr invalid lang on push", func(t *testing.T) {
		st := &langStubStore{
			change: review.Change{ID: "chg_1", Role: review.RoleMine, State: review.StatePublished, HeadBranch: "feat/x", BaseBranch: "main", PRNumber: 1, PRNodeID: "PR_1", PRLinkSig: "sig"},
			meta:   review.RepoMeta{Owner: "octo", Name: "hello", Remote: "origin"},
			ops: map[string]outbox.Op{
				"op_1": {
					ID: "op_1", ChangeID: "chg_1", ApprovalID: "apv_1", ApprovalKind: outbox.ApprovalRespond, Seq: 1, Kind: outbox.KindPush,
					State: outbox.Pending, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
					Respond: &outbox.RespondPayload{
						Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1",
						PushURL: "https://github.com/octo/hello.git", Remote: "origin", Branch: "feat/x",
						HeadOID: oidB, GitHubOID: oidA, Push: true, PushRuns: outbox.PushRunsDigest(nil), Lang: "fr",
					},
				},
			},
			order: []string{"op_1"},
		}
		st.ops["op_1"] = func(o outbox.Op) outbox.Op {
			o.Digest = outbox.RespondDigest(o.Kind, *o.Respond, o.Viewer.ID)
			return o
		}(st.ops["op_1"])
		rem := &langStubRemote{now: now, headOID: oidA}
		pb := &Publish{
			deps:   deps{store: st, clock: fixedClock(now), rand: rand.Reader},
			git:    &langStubGit{headOID: oidB, baseOID: oidA, pushURL: "https://github.com/octo/hello.git"},
			remote: rem, lock: langStubLock{}, signer: langPassSigner{}, linker: langStubLinker{},
		}
		if _, err := pb.Send(ctx); err != nil {
			t.Fatal(err)
		}
		if st.ops["op_1"].State != outbox.Held || st.ops["op_1"].Result.Message != outbox.ErrBadLang.Error() {
			t.Fatalf("op = %+v, want held with ErrBadLang", st.ops["op_1"])
		}
	})

	t.Run("respond_pr flipped lang with fix commits", func(t *testing.T) {
		jaBody := outbox.ReplyBody(i18n.Ja, "直しました", "octo", "hello", 1, []string{fixOID})
		p := outbox.RespondPayload{
			Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1",
			PushURL: "https://github.com/octo/hello.git", Remote: "origin", Branch: "feat/x",
			HeadOID: oidB, GitHubOID: oidB, ThreadNodeID: "PRRT_1", ReplyID: "rpl_1", Body: jaBody,
			Lang: "", // flipped from "ja" to "" without recomputing Body
		}
		st := &langStubStore{
			change: review.Change{ID: "chg_1", Role: review.RoleMine, State: review.StatePublished, HeadBranch: "feat/x", BaseBranch: "main", PRNumber: 1, PRNodeID: "PR_1", PRLinkSig: "sig"},
			meta:   review.RepoMeta{Owner: "octo", Name: "hello", Remote: "origin"},
			threads: map[string]review.Thread{
				"thr_1": {ID: "thr_1", ChangeID: "chg_1", Origin: review.OriginGitHub, GH: review.GHThread{NodeID: "PRRT_1", Subject: review.SubjectLine}},
			},
			replies: map[string]review.GHReply{
				"rpl_1": {ID: "rpl_1", ChangeID: "chg_1", ThreadID: "thr_1", Body: "直しました", State: review.ReplyDraft},
			},
			fixes: map[string][]review.FixLink{
				"thr_1": {{ThreadID: "thr_1", OID: fixOID}},
			},
			ops: map[string]outbox.Op{
				"op_1": {
					ID: "op_1", ChangeID: "chg_1", ApprovalID: "apv_1", ApprovalKind: outbox.ApprovalRespond, Seq: 1, Kind: outbox.KindReply,
					Target: "thr_1", Marker: "abcdefghijABCDEFGHIJ01", State: outbox.Pending, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
					Respond: &p, Digest: outbox.RespondDigest(outbox.KindReply, p, "U_me"),
				},
			},
			order: []string{"op_1"},
		}
		rem := &langStubRemote{
			now:     now,
			headOID: oidB,
			seen:    outbox.Seen{Found: true, PullRequestID: "PR_1", Open: true, CanReply: true, At: now},
		}
		pb := &Publish{
			deps:   deps{store: st, clock: fixedClock(now), rand: rand.Reader},
			git:    &langStubGit{headOID: oidB, baseOID: oidA, pushURL: "https://github.com/octo/hello.git"},
			remote: rem, lock: langStubLock{}, signer: langPassSigner{}, linker: langStubLinker{},
		}
		if _, err := pb.Send(ctx); err != nil {
			t.Fatal(err)
		}
		if st.ops["op_1"].State != outbox.Held || rem.replied != 0 || st.ops["op_1"].Result.Message == tLinkChanged.In(i18n.Default()) {
			t.Fatalf("op = %+v, replied = %d", st.ops["op_1"], rem.replied)
		}
	})
}

// recordRespond uses the recorded approval's Lang (not i18n.Default()) when comparing the
// draft against what another operation already sent, so an English process reconciling a
// Japanese approval still marks the draft posted.
func TestRecordRespondUsesApprovalLang(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	fixOID := strings.Repeat("c", 40)
	jaBody := outbox.ReplyBody(i18n.Ja, "直しました", "octo", "hello", 1, []string{fixOID})

	st := &langStubStore{
		change: review.Change{ID: "chg_1", Role: review.RoleMine, State: review.StatePublished, HeadBranch: "feat/x", BaseBranch: "main", PRNumber: 1, PRNodeID: "PR_1"},
		meta:   review.RepoMeta{Owner: "octo", Name: "hello", Remote: "origin"},
		threads: map[string]review.Thread{
			"thr_1": {ID: "thr_1", ChangeID: "chg_1", Origin: review.OriginGitHub, GH: review.GHThread{NodeID: "PRRT_1", Subject: review.SubjectLine}},
		},
		replies: map[string]review.GHReply{
			"rpl_1": {ID: "rpl_1", ChangeID: "chg_1", ThreadID: "thr_1", Body: "直しました", State: review.ReplyDraft},
		},
		fixes: map[string][]review.FixLink{
			"thr_1": {{ThreadID: "thr_1", OID: fixOID}},
		},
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
			Body: jaBody, Lang: "ja",
		},
	}
	err := st.Update(ctx, func(tx Tx) error {
		return pb.recordRespond(ctx, tx, op, false, now)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(st.posted) != 1 || st.posted[0] != "rpl_1" {
		t.Fatalf("posted = %v, want [rpl_1]", st.posted)
	}
}

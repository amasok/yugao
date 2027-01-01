package app

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// The fakes of GitHub the tests of responding, reviewing another person's pull request,
// merging and asking reviewers use (#132 3①b): fakeHub is GitHub's pull requests, with
// their threads, conversation, reviews and the viewer's pending review, read by the sync
// (hubReader, ghsync.Importer's port) and written by the sends (fakeHub is the Remote,
// ghsync.Sender's port, over fakeRemote for the push and the create). It answers as the
// adapter would after its own checks (the reading's values are of their forms, the URLs
// GitHub's): what ghsync checks of GitHub's answers is tested in wire.
//
// The write log names the writes as GitHub's mutations (AddThreadReply, AddPRComment,
// ResolveThread, RequestReviews, AddPendingReview, SubmitReview, AddReviewThread,
// MergePullRequest), as wire's tests read them on the fake GitHub.

// hubComment is a comment of a thread or of the conversation, or a submitted review.
type hubComment struct {
	id, url, body string
	login, userID string // login "" is a deleted account (github:ghost)
	association   string
	authorType    string // "" is User
	at            time.Time
	pending       bool   // of the viewer's pending review (no one else sees it)
	state         string // a review's (APPROVED, CHANGES_REQUESTED, COMMENTED)

	// edited is when it was last edited (zero: never).
	edited time.Time
}

// hubThread is a review thread.
type hubThread struct {
	id                         string
	path                       string
	line, startLine            int
	side                       anchor.Side
	commit                     string // the commit of its first comment
	file                       bool
	resolved, outdated         bool
	cannotReply, cannotResolve bool
	comments                   []hubComment
}

// hubLatest is a reviewer's latest review.
type hubLatest struct {
	login, association, state string
}

// hubPending is the viewer's pending review.
type hubPending struct {
	id, body, commit string
}

// hubPR is a pull request of octo/hello.
type hubPR struct {
	number     int
	id         string
	head, base string // the branches
	// headOID is GitHub's head ("": the remote branch head points at).
	headOID, baseOID string
	stack            review.StackRef // GitHub's stack it is in (none: in none)
	baseRepo         string          // "" is octo/hello
	state            string
	draft, locked    bool

	decision, mergeable, mergeState string
	noMergeState                    bool
	methods                         []string
	checks                          review.Checks
	mergeRefusal                    string
	// branch is GitHub's branch when not simply there at the head; deleteRefusal refuses its
	// deletion, and mergeCommit is what the merge made.
	branch                     func(b *review.GHBranch)
	deleteRefusal, mergeCommit string

	latest    []hubLatest
	requested []string // the logins asked
	teams     []review.RequestedTeam
	threads   []*hubThread
	comments  []hubComment // the conversation's
	reviews   []hubComment // the submitted reviews
	pending   *hubPending

	// Another person's (StartTheirs).
	theirs   bool
	author   review.PRAuthor
	headRepo string
	title    string
	body     string
	onText   func() // runs as its title and body are read for a rewrite

	artifacts []review.Artifact // fakes_artifact_test.go
	notMine   bool              // the author is not the viewer, to who puts an artifact
}

// hubLine is a line comment of a submitted review or one added to the pending review.
type hubLine struct {
	path      string
	line      int
	startLine int
	side      string
	body      string
}

// hubWrite is a write GitHub was asked, done or not.
type hubWrite struct {
	op     string
	target string // the thread's, the pull request's, the pending review's node id
	body   string
	users  []string // node ids asked to review
	teams  []string
	event  string // a submitted review's
	commit string
	method string
	lines  []hubLine
}

// hubMerge is a merge GitHub was asked.
type hubMerge struct{ prID, headOID, method string }

// fakeHub is GitHub (and the remote, through fakeRemote).
type fakeHub struct {
	*fakeRemote

	hmu     sync.Mutex
	prs     []*hubPR
	seq     int
	log     []hubWrite
	merges  []hubMerge
	users   map[string]string    // login (lower case) → node id GitHub knows
	liars   map[string]hubPerson // login → what GitHub answers instead
	teamIDs map[string]string    // slug → node id of octo's teams
	// teamsErr is the error type every team of a lookup gets (INSUFFICIENT_SCOPES).
	teamsErr string
	// lookupFails makes the lookups fail as a whole (a 5xx).
	lookupFails bool
	refuse      string // RequestReviews refused with it ("" asks)
	cuts        map[string]int
	fails       map[string]outbox.Report
	readFails   map[string]outbox.Report // the reads (Look, LookReview, PullRequestState) that fail
	onViewer    func()
	onCreate    func()         // runs after a create
	onUpdate    func(p *hubPR) // runs after a rewrite is made, before it is answered
	readErr     error          // ReadPR fails with it
	reads       int            // how many times ReadPR was asked
	// incomplete makes the readings not complete, as ghsync's Importer's are when the
	// reading met its bound of queries (internal/github MaxReviewQueries).
	incomplete bool
	// viewerDB is the account's database id (0: artViewer), and artErr the error of reading
	// a pull request for the screen that puts an artifact.
	viewerDB int64
	artErr   error
}

// hubPerson is a user as GitHub answers it.
type hubPerson struct{ id, name string }

func newHub(r *fakeRemote) *fakeHub {
	return &fakeHub{fakeRemote: r, users: map[string]string{}, liars: map[string]hubPerson{}, teamIDs: map[string]string{},
		cuts: map[string]int{}, fails: map[string]outbox.Report{}, readFails: map[string]outbox.Report{}}
}

// ---- what the tests set ----

// edit changes pull request n under the hub's lock.
func (h *fakeHub) edit(n int, fn func(p *hubPR)) {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	fn(h.byNumber(n))
}

// add puts pull request p on GitHub, open, with every merge method.
func (h *fakeHub) add(p *hubPR) *hubPR {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	if p.id == "" {
		p.id = fmt.Sprintf("PR_%d", p.number)
	}
	if p.state == "" {
		p.state = review.PROpen
	}
	if p.methods == nil {
		p.methods = []string{"MERGE", "SQUASH", "REBASE"}
	}
	h.prs = append(h.prs, p)
	return p
}

// knows makes GitHub know the names (a "<org>/<slug>" is a team of octo's).
func (h *fakeHub) knows(names ...string) {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	for _, n := range names {
		if _, slug, ok := strings.Cut(n, "/"); ok {
			h.teamIDs[strings.ToLower(slug)] = "T_" + slug
			continue
		}
		n = strings.TrimPrefix(n, "@")
		h.users[strings.ToLower(n)] = "U_" + n
	}
}

// lie makes GitHub answer login with another person.
func (h *fakeHub) lie(login string, p hubPerson) {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	h.liars[strings.ToLower(login)] = p
}

func (h *fakeHub) refuseRequests(msg string) {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	h.refuse = msg
}

// cutAfter makes the next n writes op be made and their answers lost.
func (h *fakeHub) cutAfter(op string, n int) {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	h.cuts[op] = n
}

// fail makes the writes op answer r without being made (nil: as they are).
func (h *fakeHub) fail(op string, r *outbox.Report) {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	if r == nil {
		delete(h.fails, op)
		return
	}
	h.fails[op] = *r
}

// failRead makes the reads op (Look, LookReview, PullRequestState) fail with r.
func (h *fakeHub) failRead(op string, r *outbox.Report) {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	if r == nil {
		delete(h.readFails, op)
		return
	}
	h.readFails[op] = *r
}

// setIncomplete makes the readings of the pull requests not complete (on) or complete.
func (h *fakeHub) setIncomplete(on bool) {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	h.incomplete = on
}

func (h *fakeHub) setOnViewer(fn func()) {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	h.onViewer = fn
}

// ---- what the tests read ----

// writesOf are the writes asked, in order.
func (h *fakeHub) writesOf() []hubWrite {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	return append([]hubWrite(nil), h.log...)
}

// opsOf are the writes' names, in order, those of reviewing (SubmitReview,
// AddReviewThread) when only is given.
func (h *fakeHub) opsOf(only ...string) string {
	var s []string
	for _, w := range h.writesOf() {
		if len(only) == 0 || contains(only, w.op) {
			s = append(s, w.op)
		}
	}
	return strings.Join(s, ",")
}

// wrote counts the writes op.
func (h *fakeHub) wrote(op string) int {
	n := 0
	for _, w := range h.writesOf() {
		if w.op == op {
			n++
		}
	}
	return n
}

// reviewWrites are the writes of a review (SubmitReview, AddReviewThread).
func (h *fakeHub) reviewWrites() []hubWrite {
	var out []hubWrite
	for _, w := range h.writesOf() {
		if w.op == "SubmitReview" || w.op == "AddReviewThread" {
			out = append(out, w)
		}
	}
	return out
}

func (h *fakeHub) mergesOf() []hubMerge {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	return append([]hubMerge(nil), h.merges...)
}

func (h *fakeHub) pendingOf(n int) *hubPending {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	if p := h.byNumber(n).pending; p != nil {
		c := *p
		return &c
	}
	return nil
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// ---- inside (locked) ----

func (h *fakeHub) byNumber(n int) *hubPR {
	for _, p := range h.prs {
		if p.number == n {
			return p
		}
	}
	return nil
}

func (h *fakeHub) byID(id string) *hubPR {
	for _, p := range h.prs {
		if p.id == id {
			return p
		}
	}
	return nil
}

// thread is the thread of node id and its pull request.
func (h *fakeHub) thread(id string) (*hubThread, *hubPR) {
	for _, p := range h.prs {
		for _, t := range p.threads {
			if t.id == id {
				return t, p
			}
		}
	}
	return nil, nil
}

// headOf is GitHub's head of p.
func (h *fakeHub) headOf(p *hubPR) string {
	if p.headOID != "" {
		return p.headOID
	}
	oid, _ := h.remoteOID(p.head)
	return oid
}

// next is a node id of what the hub makes (the tests' own are of another form).
func (h *fakeHub) next(prefix string) string {
	h.seq++
	return fmt.Sprintf("%s_hub%d", prefix, h.seq)
}

func (h *fakeHub) urlOf(p *hubPR, frag string) string {
	h.seq++
	return fmt.Sprintf("https://github.com/octo/hello/pull/%d#%s%d", p.number, frag, h.seq)
}

func (h *fakeHub) viewerNow() outbox.Viewer {
	h.fakeRemote.mu.Lock()
	defer h.fakeRemote.mu.Unlock()
	return h.viewer
}

// write logs w and is the answer to give: a failure set (not made: made false), or a cut
// (made, the answer lost: lost true).
func (h *fakeHub) write(w hubWrite) (fail *outbox.Report, lost bool) {
	h.log = append(h.log, w)
	if r, ok := h.fails[w.op]; ok {
		return &r, false
	}
	if h.cuts[w.op] > 0 {
		h.cuts[w.op]--
		return nil, true
	}
	return nil, false
}

var hubLost = outbox.Report{Outcome: outbox.Unsure, Message: "送れたか分からないので確かめています"}

func refused(msg string) outbox.Report {
	return outbox.Report{Outcome: outbox.Refused, Message: "GitHub が断りました: " + msg}
}

// ---- Remote (ghsync.Sender) ----

// Create makes the pull request on GitHub as fakeRemote does, and puts it among the hub's
// (open, of every merge method); onCreate runs after it.
func (h *fakeHub) Create(ctx context.Context, v outbox.Verified, tokens []string) outbox.Report {
	o := v.Op()
	rep := h.fakeRemote.Create(ctx, v, tokens)
	if rep.Outcome == outbox.Sent && rep.Result.Number > 0 && o.Create != nil {
		h.hmu.Lock()
		have := h.byNumber(rep.Result.Number) != nil
		h.hmu.Unlock()
		if !have {
			h.add(&hubPR{number: rep.Result.Number, id: rep.Result.NodeID, head: o.Create.Head, base: o.Create.Base,
				title: o.Create.Title, body: outbox.WithMarker(o.Create.Body, o.Marker)})
		}
	}
	h.hmu.Lock()
	fn := h.onCreate
	h.hmu.Unlock()
	if fn != nil {
		fn()
	}
	return rep
}

// Viewer runs the test's hook first (a row written while the send asks who the viewer is).
func (h *fakeHub) Viewer(ctx context.Context) (outbox.Viewer, error) {
	h.hmu.Lock()
	fn := h.onViewer
	h.hmu.Unlock()
	if fn != nil {
		fn()
	}
	return h.fakeRemote.Viewer(ctx)
}

// hubRespond is the payload a reply, a comment or a resolve goes with (ghsync.respondOf).
func hubRespond(o outbox.Op) *outbox.RespondPayload {
	switch {
	case o.Respond != nil:
		return o.Respond
	case o.Review != nil && o.ApprovalKind == outbox.ApprovalReview && (o.Kind == outbox.KindReply || o.Kind == outbox.KindResolve):
		p := o.Review.AsRespond()
		return &p
	}
	return nil
}

// hubRef is what an operation of a pull request names it by (ghsync.refOf).
type hubRef struct {
	number           int
	prID, headOID    string
	body             string
	pending, present bool
}

func hubRefOf(o outbox.Op) hubRef {
	switch {
	case o.Respond != nil:
		p := o.Respond
		head := p.HeadOID
		if !p.Push {
			head = p.GitHubOID
		}
		return hubRef{number: p.Number, prID: p.PRNodeID, headOID: head, body: p.Body, pending: p.IsPending(), present: true}
	case o.Review != nil:
		p := o.Review
		return hubRef{number: p.Number, prID: p.PRNodeID, headOID: p.HeadOID, body: p.Body, pending: p.IsPending(), present: true}
	}
	return hubRef{}
}

func posted(c hubComment) outbox.Posted {
	return outbox.Posted{NodeID: c.id, URL: c.url, AuthorID: c.userID, Body: c.body, CreatedAt: c.at, State: c.state}
}

func (h *fakeHub) Look(_ context.Context, v outbox.Verified) outbox.Seen {
	o := v.Op()
	h.fakeRemote.mu.Lock()
	h.fakeRemote.count("Look")
	h.fakeRemote.mu.Unlock()
	h.hmu.Lock()
	defer h.hmu.Unlock()
	if r, ok := h.readFails["Look"]; ok {
		return outbox.Seen{Failed: &r}
	}
	p := hubRespond(o)
	if p == nil {
		r := outbox.Report{Outcome: outbox.Refused, Message: "no reply"}
		return outbox.Seen{Failed: &r}
	}
	now := h.Now()
	if o.Kind == outbox.KindReviewBody {
		return h.lookPending(hubRefOf(o), now)
	}
	if o.Kind == outbox.KindComment {
		pr := h.byNumber(p.Number)
		if pr == nil {
			return outbox.Seen{At: now}
		}
		out := outbox.Seen{Found: true, PullRequestID: pr.id, Open: pr.state == review.PROpen && !pr.locked, CanReply: !pr.locked, At: now,
			BaseBranch: pr.base}
		for _, c := range pr.comments {
			out.Comments = append(out.Comments, posted(c))
		}
		return out
	}
	th, pr := h.thread(p.ThreadNodeID)
	if th == nil {
		return outbox.Seen{At: now}
	}
	out := outbox.Seen{Found: true, PullRequestID: pr.id, Open: pr.state == review.PROpen && !pr.locked,
		CanReply: !th.cannotReply && !pr.locked, Resolved: th.resolved, At: now, BaseBranch: pr.base}
	if len(th.comments) > 0 && !th.comments[0].pending {
		out.StarterID, out.StarterCommentID = th.comments[0].userID, th.comments[0].id
	}
	for _, c := range th.comments {
		out.Comments = append(out.Comments, posted(c))
	}
	return out
}

// LookPR answers as ghsync's: the pull request of the payload by its node id, with its
// base's name now. Not counted with the looks (the tests count those of the targets).
func (h *fakeHub) LookPR(_ context.Context, v outbox.Verified) outbox.Seen {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	if r, ok := h.readFails["LookPR"]; ok {
		return outbox.Seen{Failed: &r}
	}
	p := hubRespond(v.Op())
	if p == nil {
		r := outbox.Report{Outcome: outbox.Refused, Message: "no reply"}
		return outbox.Seen{Failed: &r}
	}
	pr := h.byID(p.PRNodeID)
	if pr == nil {
		return outbox.Seen{At: h.Now()}
	}
	return h.seenOf(pr, h.Now())
}

// LookLinked answers as ghsync's: pull request prID, with its base's name now.
func (h *fakeHub) LookLinked(_ context.Context, _ outbox.Verified, prID string) outbox.Seen {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	if r, ok := h.readFails["LookLinked"]; ok {
		return outbox.Seen{Failed: &r}
	}
	pr := h.byID(prID)
	if pr == nil {
		return outbox.Seen{At: h.Now()}
	}
	return h.seenOf(pr, h.Now())
}

// lookPending is the pull request of ref, its head, the viewer's pending review, and the
// bodies of the viewer's submitted reviews.
func (h *fakeHub) lookPending(ref hubRef, now time.Time) outbox.Seen {
	pr := h.byNumber(ref.number)
	if pr == nil {
		return outbox.Seen{At: now, CanReply: true}
	}
	out := h.seenOf(pr, now)
	me := h.viewerNow().ID
	for _, r := range pr.reviews {
		if r.userID == me {
			out.Comments = append(out.Comments, posted(r))
		}
	}
	return out
}

func (h *fakeHub) seenOf(pr *hubPR, now time.Time) outbox.Seen {
	out := outbox.Seen{Found: true, PullRequestID: pr.id, Open: pr.state == review.PROpen && !pr.locked, CanReply: true, At: now,
		HeadOID: h.headOf(pr), BaseBranch: pr.base}
	if p := pr.pending; p != nil {
		out.Pending = &outbox.PendingReview{ID: p.id, Body: p.body, CommitID: p.commit, Comments: h.pendingComments(pr)}
	}
	return out
}

func (h *fakeHub) pendingComments(pr *hubPR) int {
	n := 0
	for _, t := range pr.threads {
		for _, c := range t.comments {
			if c.pending {
				n++
			}
		}
	}
	return n
}

func (h *fakeHub) Reply(_ context.Context, vo outbox.Verified) outbox.Report {
	o := vo.Op()
	h.hmu.Lock()
	defer h.hmu.Unlock()
	p := hubRespond(o)
	if p == nil || (o.Kind != outbox.KindReply && o.Kind != outbox.KindComment) {
		return outbox.Report{Outcome: outbox.Refused, Message: "no reply"}
	}
	body := outbox.WithMarker(p.Body, o.Marker)
	v := h.viewerNow()
	if o.Kind == outbox.KindComment {
		fail, lost := h.write(hubWrite{op: "AddPRComment", target: p.PRNodeID, body: body})
		if fail != nil {
			return *fail
		}
		pr := h.byID(p.PRNodeID)
		if pr == nil || pr.locked || pr.state != review.PROpen {
			return refused("the pull request takes no comment")
		}
		c := hubComment{id: h.next("IC"), url: h.urlOf(pr, "issuecomment-"), body: body, login: v.Login, userID: v.ID,
			association: "OWNER", at: h.Now()}
		pr.comments = append(pr.comments, c)
		if lost {
			return hubLost
		}
		return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{NodeID: c.id, URL: c.url, At: c.at}}
	}
	// A reply stacked on the pending review goes to the one GitHub has now.
	th, pr := h.thread(p.ThreadNodeID)
	if p.Pending {
		cur := h.byNumber(p.Number)
		if cur == nil || cur.id != p.PRNodeID {
			return outbox.Report{Outcome: outbox.Moved, Message: "another pull request"}
		}
		if cur.pending == nil {
			return outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrPendingGone.In(i18n.Default())}
		}
	}
	fail, lost := h.write(hubWrite{op: "AddThreadReply", target: p.ThreadNodeID, body: body})
	if fail != nil {
		return *fail
	}
	if th == nil {
		return refused("Could not resolve to a node")
	}
	if pr.locked || th.cannotReply {
		return refused("the thread takes no reply")
	}
	stacked := p.Pending || pr.pending != nil
	if stacked && pr.pending == nil {
		pr.pending = &hubPending{id: h.next("PRR"), commit: h.headOf(pr)}
	}
	c := hubComment{id: h.next("PRRC"), url: h.urlOf(pr, "discussion_r"), body: body, login: v.Login, userID: v.ID,
		association: "OWNER", at: h.Now(), pending: stacked}
	if stacked {
		c.state = "PENDING"
	}
	th.comments = append(th.comments, c)
	if lost {
		return hubLost
	}
	return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{NodeID: c.id, URL: c.url, At: c.at, Pending: stacked && !p.Pending}}
}

func (h *fakeHub) Resolve(_ context.Context, v outbox.Verified) outbox.Report {
	o := v.Op()
	h.hmu.Lock()
	defer h.hmu.Unlock()
	p := hubRespond(o)
	if p == nil || o.Kind != outbox.KindResolve {
		return outbox.Report{Outcome: outbox.Refused, Message: "no resolve"}
	}
	fail, lost := h.write(hubWrite{op: "ResolveThread", target: p.ThreadNodeID})
	if fail != nil {
		return *fail
	}
	th, _ := h.thread(p.ThreadNodeID)
	if th == nil {
		return refused("Could not resolve to a node")
	}
	th.resolved = true
	if lost {
		return hubLost
	}
	return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{At: h.Now()}}
}

func (h *fakeHub) RequestReviews(_ context.Context, v outbox.Verified) outbox.Report {
	o := v.Op()
	p := o.Respond
	if p == nil || o.Kind != outbox.KindRequest || len(p.Reviewers)+len(p.Teams) == 0 {
		return outbox.Report{Outcome: outbox.Refused, Message: "no request"}
	}
	return h.request(p.PRNodeID, p.Reviewers, p.Teams)
}

func (h *fakeHub) RequestPublished(_ context.Context, v outbox.Verified, prID string) outbox.Report {
	o := v.Op()
	p := o.Request
	if p == nil || o.Kind != outbox.KindRequest || len(p.Users)+len(p.Teams) == 0 {
		return outbox.Report{Outcome: outbox.Refused, Message: "no request"}
	}
	return h.request(prID, p.Users, p.Teams)
}

func (h *fakeHub) request(prID string, users []outbox.Reviewer, teams []outbox.TeamReviewer) outbox.Report {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	w := hubWrite{op: "RequestReviews", target: prID}
	for _, u := range users {
		w.users = append(w.users, u.ID)
	}
	for _, t := range teams {
		w.teams = append(w.teams, t.ID)
	}
	fail, lost := h.write(w)
	if fail != nil {
		return *fail
	}
	if h.refuse != "" {
		return refused(h.refuse)
	}
	if pr := h.byID(prID); pr != nil {
		for _, u := range users {
			pr.requested = append(pr.requested, u.Login)
		}
	}
	if lost {
		return hubLost
	}
	return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{At: h.Now()}}
}

func (h *fakeHub) EnsurePending(_ context.Context, v outbox.Verified, vbody *outbox.Verified) outbox.Report {
	o := v.Op()
	h.hmu.Lock()
	defer h.hmu.Unlock()
	ref := hubRefOf(o)
	if !ref.present || o.Kind != outbox.KindPendingReview || !ref.pending {
		return outbox.Report{Outcome: outbox.Refused, Message: "no pending review"}
	}
	text := ""
	if vbody != nil {
		body := vbody.Op()
		b := hubRefOf(body)
		if !b.present || body.Kind != outbox.KindReviewBody || body.ApprovalID != o.ApprovalID || !b.pending ||
			b.prID != ref.prID || b.body == "" || body.Marker == "" {
			return outbox.Report{Outcome: outbox.Refused, Message: "no review body"}
		}
		text = outbox.WithMarker(b.body, body.Marker)
	}
	pr := h.byNumber(ref.number)
	if pr == nil || pr.id != ref.prID {
		return outbox.Report{Outcome: outbox.Moved, Message: "another pull request"}
	}
	if pr.pending != nil {
		return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{NodeID: pr.pending.id, At: h.Now()}, Found: true}
	}
	// A test may pin GitHub's head (hubPR.headOID) and push after it: the branch's is GitHub's
	// too.
	if pushed, _ := h.remoteOID(pr.head); ref.headOID != h.headOf(pr) && ref.headOID != pushed {
		return refused("the review's commit " + ref.headOID + " is not GitHub's")
	}
	fail, lost := h.write(hubWrite{op: "AddPendingReview", target: ref.prID, body: text, commit: ref.headOID})
	if fail != nil {
		return *fail
	}
	pr.pending = &hubPending{id: h.next("PRR"), body: text, commit: ref.headOID}
	if lost {
		return hubLost
	}
	return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{NodeID: pr.pending.id, At: h.Now()}}
}

func (h *fakeHub) ReviewBody(_ context.Context, v outbox.Verified) outbox.Report {
	o := v.Op()
	h.hmu.Lock()
	defer h.hmu.Unlock()
	ref := hubRefOf(o)
	if !ref.present || o.Kind != outbox.KindReviewBody || !ref.pending {
		return outbox.Report{Outcome: outbox.Refused, Message: "no review body"}
	}
	pr := h.byNumber(ref.number)
	switch {
	case pr == nil || pr.id != ref.prID:
		return outbox.Report{Outcome: outbox.Moved, Message: "another pull request"}
	case pr.pending == nil:
		return outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrPendingGone.In(i18n.Default())}
	}
	if tok, ok := outbox.MarkerAtEnd(pr.pending.body); ok && tok == o.Marker {
		return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{NodeID: pr.pending.id, At: h.Now()}, Found: true}
	}
	if strings.TrimSpace(pr.pending.body) != "" {
		return outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrPendingBody.In(i18n.Default())}
	}
	return outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrPendingNoBody.In(i18n.Default())}
}

func (h *fakeHub) LookReview(_ context.Context, v outbox.Verified) outbox.Seen {
	o := v.Op()
	h.fakeRemote.mu.Lock()
	h.fakeRemote.count("LookReview")
	h.fakeRemote.mu.Unlock()
	h.hmu.Lock()
	defer h.hmu.Unlock()
	if r, ok := h.readFails["LookReview"]; ok {
		return outbox.Seen{Failed: &r}
	}
	ref := hubRefOf(o)
	if !ref.present || o.Review == nil {
		r := outbox.Report{Outcome: outbox.Refused, Message: "no review"}
		return outbox.Seen{Failed: &r}
	}
	now := h.Now()
	if o.Kind != outbox.KindReviewThread {
		return h.lookPending(ref, now)
	}
	pr := h.byNumber(ref.number)
	if pr == nil {
		return outbox.Seen{At: now, CanReply: true}
	}
	out := h.seenOf(pr, now)
	me := h.viewerNow().ID
	for _, t := range pr.threads {
		for i, c := range t.comments {
			if (i == 0 || c.pending) && c.userID == me {
				out.Comments = append(out.Comments, posted(c))
			}
		}
	}
	return out
}

func eventState(e string) string {
	switch e {
	case "APPROVE":
		return "APPROVED"
	case "REQUEST_CHANGES":
		return "CHANGES_REQUESTED"
	}
	return "COMMENTED"
}

// newThread is a line comment of the viewer's made on pr.
func (h *fakeHub) newThread(pr *hubPR, l hubLine, commit string, pending bool) *hubThread {
	v := h.viewerNow()
	c := hubComment{id: h.next("PRRC"), url: h.urlOf(pr, "discussion_r"), body: l.body, login: v.Login, userID: v.ID,
		association: "OWNER", at: h.Now(), pending: pending}
	if pending {
		c.state = "PENDING"
	}
	side := anchor.Side(l.side)
	if side == "" {
		side = anchor.Right
	}
	start := l.startLine
	if start == 0 {
		start = l.line
	}
	return &hubThread{id: h.next("PRRT"), path: l.path, line: l.line, startLine: start, side: side, commit: commit, comments: []hubComment{c}}
}

func lineOf(l outbox.ReviewLine, marker string) hubLine {
	start := l.StartLine
	if start == l.Line {
		start = 0
	}
	return hubLine{path: l.Path, line: l.Line, startLine: start, side: l.Side, body: outbox.WithMarker(l.Body, marker)}
}

func (h *fakeHub) SubmitReview(_ context.Context, vo outbox.Verified) outbox.Report {
	o := vo.Op()
	h.hmu.Lock()
	defer h.hmu.Unlock()
	p := o.Review
	if p == nil || o.Kind != outbox.KindSubmitReview || p.IsPending() || !outbox.ValidEvent(p.Event) {
		return outbox.Report{Outcome: outbox.Refused, Message: "no review"}
	}
	w := hubWrite{op: "SubmitReview", target: p.PRNodeID, commit: p.HeadOID, event: p.Event, body: outbox.WithMarker(p.Body, o.Marker)}
	for _, l := range p.Lines {
		w.lines = append(w.lines, lineOf(l, o.Marker))
	}
	fail, lost := h.write(w)
	if fail != nil {
		return *fail
	}
	pr := h.byID(p.PRNodeID)
	switch {
	case pr == nil:
		return refused("Could not resolve to a node")
	case pr.pending != nil:
		return refused("User can only have one pending review per pull request")
	case p.HeadOID != h.headOf(pr):
		return refused("commit_id is not part of the pull request")
	}
	for _, l := range w.lines {
		th := h.newThread(pr, l, p.HeadOID, false)
		th.comments[0].state = eventState(p.Event)
		pr.threads = append(pr.threads, th)
	}
	v := h.viewerNow()
	r := hubComment{id: h.next("PRR"), url: h.urlOf(pr, "pullrequestreview-"), body: w.body, login: v.Login, userID: v.ID,
		association: "OWNER", at: h.Now(), state: eventState(p.Event)}
	pr.reviews = append(pr.reviews, r)
	if lost {
		return hubLost
	}
	return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{NodeID: r.id, URL: r.url, At: r.at}}
}

func (h *fakeHub) AddReviewThread(_ context.Context, v outbox.Verified) outbox.Report {
	o := v.Op()
	h.hmu.Lock()
	defer h.hmu.Unlock()
	p := o.Review
	if p == nil || o.Kind != outbox.KindReviewThread || !p.IsPending() || p.Line == nil {
		return outbox.Report{Outcome: outbox.Refused, Message: "no line comment"}
	}
	pr := h.byNumber(p.Number)
	switch {
	case pr == nil || pr.id != p.PRNodeID:
		return outbox.Report{Outcome: outbox.Moved, Message: "another pull request"}
	case pr.pending == nil:
		return outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrPendingGone.In(i18n.Default())}
	case pr.pending.commit != p.HeadOID:
		return outbox.Report{Outcome: outbox.Moved, Message: "the pending review is of another commit"}
	}
	l := lineOf(*p.Line, o.Marker)
	fail, lost := h.write(hubWrite{op: "AddReviewThread", target: pr.pending.id, body: l.body, lines: []hubLine{l}})
	if fail != nil {
		return *fail
	}
	th := h.newThread(pr, l, pr.pending.commit, true)
	pr.threads = append(pr.threads, th)
	c := th.comments[0]
	if lost {
		return hubLost
	}
	return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{NodeID: c.id, URL: c.url, At: c.at}}
}

func (h *fakeHub) PullRequestState(_ context.Context, v outbox.Verified) outbox.PRState {
	o := v.Op()
	h.hmu.Lock()
	defer h.hmu.Unlock()
	if r, ok := h.readFails["PullRequestState"]; ok {
		return outbox.PRState{Failed: &r}
	}
	p := o.Merge
	if p == nil {
		r := outbox.Report{Outcome: outbox.Refused, Message: "no merge"}
		return outbox.PRState{Failed: &r}
	}
	pr := h.byID(p.PRNodeID)
	if pr == nil {
		return outbox.PRState{At: h.Now()}
	}
	repo := pr.baseRepo
	if repo == "" {
		repo = testOwner + "/" + testName
	}
	return outbox.PRState{Found: true, NodeID: pr.id, State: pr.state, HeadOID: h.headOf(pr), BaseBranch: pr.base, BaseRepo: repo, MergeCommit: pr.mergeCommit, At: h.Now()}
}

// ghBranch is GitHub's branch of pr (locked).
func (h *fakeHub) ghBranch(pr *hubPR) review.GHBranch {
	if pr == nil {
		return review.GHBranch{}
	}
	b := review.GHBranch{Found: true, State: pr.state, HeadOID: h.headOf(pr), Head: pr.head, Base: pr.base, Repo: testOwner + "/" + testName,
		RepoID: "R_1", Default: "main", There: true, OID: h.headOf(pr)}
	if pr.branch != nil {
		pr.branch(&b)
	}
	return b
}

// HeadBranch is BranchReader (ghsync.Importer).
func (h *fakeHub) HeadBranch(_ context.Context, prID, _ string) (review.GHBranch, error) {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	if h.readErr != nil {
		return review.GHBranch{}, h.readErr
	}
	return h.ghBranch(h.byID(prID)), nil
}

// DeleteBranch answers as ghsync's.
func (h *fakeHub) DeleteBranch(_ context.Context, v outbox.Verified) outbox.Report {
	o := v.Op()
	h.hmu.Lock()
	defer h.hmu.Unlock()
	p := o.Merge
	if p == nil || o.Kind != outbox.KindDeleteBranch {
		return outbox.Report{Outcome: outbox.Refused, Message: "no merge"}
	}
	if r, ok := h.readFails["DeleteBranch"]; ok {
		return r
	}
	pr := h.byID(p.PRNodeID)
	if r, decided := outbox.DeleteBranchCheck(*p, h.ghBranch(pr), h.Now()); decided {
		return r
	}
	fail, lost := h.write(hubWrite{op: "DeleteBranch", target: p.Branch, commit: p.HeadOID})
	switch {
	case fail != nil:
		return *fail
	case pr.deleteRefusal != "":
		r := refused(pr.deleteRefusal)
		r.Cleanup = review.KeptProtected
		return r
	}
	pr.branch = func(b *review.GHBranch) { b.There, b.OID = false, "" }
	if lost {
		return hubLost
	}
	return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{At: h.Now()}}
}

func (h *fakeHub) Merge(_ context.Context, v outbox.Verified) outbox.Report {
	o := v.Op()
	h.hmu.Lock()
	defer h.hmu.Unlock()
	p := o.Merge
	if p == nil || o.Kind != outbox.KindMerge {
		return outbox.Report{Outcome: outbox.Refused, Message: "no merge"}
	}
	fail, lost := h.write(hubWrite{op: "MergePullRequest", target: p.PRNodeID, commit: p.HeadOID, method: p.Method})
	h.merges = append(h.merges, hubMerge{prID: p.PRNodeID, headOID: p.HeadOID, method: p.Method})
	if fail != nil {
		return *fail
	}
	pr := h.byID(p.PRNodeID)
	switch {
	case pr == nil:
		return refused("Could not resolve to a node")
	case pr.state != review.PROpen:
		return refused("Pull request is not open")
	case h.headOf(pr) != p.HeadOID:
		return refused("Head branch was modified. Review and try the merge again.")
	case !contains(pr.methods, p.Method):
		return refused("Merge method is not allowed on this repository")
	case pr.mergeRefusal != "":
		return refused(pr.mergeRefusal)
	}
	pr.state = review.PRMerged
	if lost {
		return hubLost
	}
	return outbox.Report{Outcome: outbox.Sent, MergeCommit: pr.mergeCommit, Result: outbox.Result{At: h.Now()}}
}

// PullRequestText answers as ghsync's: GitHub's title and body compared with the
// rewrite's before and after ("\r\n" as "\n").
func (h *fakeHub) PullRequestText(_ context.Context, v outbox.Verified) outbox.EditSeen {
	o := v.Op()
	h.hmu.Lock()
	defer h.hmu.Unlock()
	h.log = append(h.log, hubWrite{op: "PullRequestText"})
	if pr := h.byNumber(1); pr != nil && pr.onText != nil {
		pr.onText()
	}
	if r, ok := h.readFails["PullRequestText"]; ok {
		return outbox.EditSeen{Failed: &r}
	}
	p := o.Edit
	if p == nil || o.Kind != outbox.KindUpdatePR {
		r := outbox.Report{Outcome: outbox.Refused, Message: "no rewrite"}
		return outbox.EditSeen{Failed: &r}
	}
	pr := h.byID(p.PRNodeID)
	if pr == nil {
		return outbox.EditSeen{At: h.Now()}
	}
	field := func(set bool, s, before, after string) outbox.FieldSeen {
		if !set {
			return outbox.FieldSeen{}
		}
		n := review.NormalizeNL(s)
		return outbox.FieldSeen{IsBefore: n == before, IsAfter: n == after}
	}
	return outbox.EditSeen{Found: true, NodeID: pr.id, State: pr.state, At: h.Now(), BaseBranch: pr.base,
		Title: field(p.SetTitle, pr.title, p.BeforeTitle, p.AfterTitle), Body: field(p.SetBody, pr.body, p.BeforeBody, p.AfterBody)}
}

// UpdatePullRequest rewrites the fields the rewrite sets, as ghsync's.
func (h *fakeHub) UpdatePullRequest(_ context.Context, v outbox.Verified) outbox.Report {
	o := v.Op()
	h.hmu.Lock()
	defer h.hmu.Unlock()
	p := o.Edit
	if p == nil || o.Kind != outbox.KindUpdatePR {
		return outbox.Report{Outcome: outbox.Refused, Message: "no rewrite"}
	}
	w := hubWrite{op: "UpdatePullRequest", target: p.PRNodeID}
	if p.SetBody {
		w.body = p.AfterBody
	}
	if p.SetTitle {
		w.event = p.AfterTitle // the title, kept where a write has room
	}
	fail, lost := h.write(w)
	if fail != nil {
		return *fail
	}
	pr := h.byID(p.PRNodeID)
	if pr == nil {
		return refused("Could not resolve to a node")
	}
	if p.SetTitle {
		pr.title = p.AfterTitle
	}
	if p.SetBody {
		pr.body = p.AfterBody
	}
	if h.onUpdate != nil {
		h.onUpdate(pr)
	}
	if lost {
		return hubLost
	}
	r := outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{At: h.Now()}, Edited: &outbox.EditedText{Title: pr.title, Body: pr.body}}
	if (p.SetTitle && review.NormalizeNL(pr.title) != p.AfterTitle) || (p.SetBody && review.NormalizeNL(pr.body) != p.AfterBody) {
		r.Result.Warning = "送りましたが、GitHub の今の題と本文は承認したものと違います"
	}
	return r
}

// LookupReviewers answers as ghsync's: a row a name, in order, with GitHub's id when it
// knows the name, else why not.
func (h *fakeHub) LookupReviewers(_ context.Context, owner string, names []review.ReviewerName) []review.FoundReviewer {
	h.fakeRemote.mu.Lock()
	h.fakeRemote.count("LookupReviewers")
	h.fakeRemote.mu.Unlock()
	h.hmu.Lock()
	defer h.hmu.Unlock()
	l := i18n.Default()
	out := make([]review.FoundReviewer, len(names))
	for i, n := range names {
		out[i].Name = n
		switch {
		case n.Team && !strings.EqualFold(n.Org(), owner):
			out[i].Why, out[i].Kind = review.ErrReviewerOrg.Error(), review.FoundOtherOrg
		case h.lookupFails:
			out[i].Why, out[i].Kind = review.WhyUnconfirmed.In(l), review.FoundUnconfirmed
		case n.Team && h.teamsErr != "":
			out[i].Why, out[i].Kind = review.WhyNoTeam.In(l)+" (scopes)", review.FoundNoTeam
		case n.Team:
			_, slug, _ := strings.Cut(n.Name, "/")
			if id, ok := h.teamIDs[slug]; ok {
				out[i].ID, out[i].Display = id, owner+"/"+slug
			} else {
				out[i].Why, out[i].Kind = review.WhyNoTeam.In(l), review.FoundNoTeam
			}
		default:
			if p, ok := h.liars[strings.ToLower(n.Name)]; ok {
				if strings.EqualFold(p.name, n.Name) {
					out[i].ID, out[i].Display = p.id, p.name
				} else {
					out[i].Why, out[i].Kind = review.WhyNoUser.In(l), review.FoundNoUser
				}
				continue
			}
			if id, ok := h.users[strings.ToLower(n.Name)]; ok {
				out[i].ID, out[i].Display = id, n.Name
			} else {
				out[i].Why, out[i].Kind = review.WhyNoUser.In(l), review.FoundNoUser
			}
		}
	}
	return out
}

// ---- PRReader, TheirsReader (ghsync.Importer) ----

// hubReader reads the hub's pull requests as ghsync.Importer would after its checks.
type hubReader struct {
	PRReader
	h *fakeHub
}

func (r hubReader) Now() time.Time { return r.h.Now() }

func (r hubReader) ReadPR(_ context.Context, link review.PRLink) (review.PRRead, review.GitHubRate, error) {
	h := r.h
	h.hmu.Lock()
	defer h.hmu.Unlock()
	h.reads++
	if h.readErr != nil {
		return review.PRRead{}, review.GitHubRate{}, h.readErr
	}
	pr := h.byNumber(link.Number)
	if pr == nil || pr.id != link.NodeID {
		return review.PRRead{}, review.GitHubRate{}, &review.BranchChangedError{Reason: review.ErrOtherPR}
	}
	return h.readOf(pr, link.Theirs), review.GitHubRate{}, nil
}

func (r hubReader) ReadTheirs(_ context.Context, _, _ string, number int) (review.PRRead, review.GitHubRate, error) {
	h := r.h
	h.hmu.Lock()
	defer h.hmu.Unlock()
	pr := h.byNumber(number)
	if pr == nil {
		return review.PRRead{}, review.GitHubRate{}, fmt.Errorf("no pull request %d", number)
	}
	return h.readOf(pr, true), review.GitHubRate{}, nil
}

func (r hubReader) FindOpenPRs(context.Context, string, string, string, string) ([]review.OpenPR, error) {
	return nil, nil
}

func commentRead(c hubComment, kind string) review.GHCommentRead {
	typ := c.authorType
	if typ == "" {
		typ = "User"
	}
	return review.GHCommentRead{NodeID: c.id, URL: c.url, Body: c.body, Author: review.GitHubActor(c.login), AuthorType: typ,
		Insider: review.Insider(c.association), Kind: kind, CreatedAt: c.at.UTC(), EditedAt: c.edited.UTC(),
		HiddenHTML: strings.Contains(outbox.StripOwnMarkers(c.body), "<!--")}
}

// readOf is what a reading of pr gives (locked).
func (h *fakeHub) readOf(pr *hubPR, theirs bool) review.PRRead {
	v := h.viewerNow()
	out := review.PRRead{ReadAt: h.Now(), Complete: true, RawTitle: pr.title, RawBody: pr.body, MergeCommit: pr.mergeCommit, Stack: pr.stack}
	s := &out.Snapshot
	s.Number, s.NodeID, s.State, s.IsDraft, s.HeadOID, s.BaseBranch = pr.number, pr.id, pr.state, pr.draft, h.headOf(pr), pr.base
	s.ReviewDecision = pr.decision
	s.Mergeable, s.MergeState = pr.mergeable, pr.mergeState
	if s.Mergeable == "" {
		s.Mergeable = "MERGEABLE"
	}
	if s.MergeState == "" && !pr.noMergeState {
		s.MergeState = "CLEAN"
	}
	s.MergeMethods = append([]string(nil), pr.methods...)
	s.Checks = pr.checks
	s.ViewerID, s.ViewerLogin, s.Complete = v.ID, v.Login, !h.incomplete
	out.Complete = !h.incomplete
	idx := map[string]int{}
	for _, l := range pr.latest {
		idx[l.login] = len(s.Reviewers)
		s.Reviewers = append(s.Reviewers, review.Reviewer{ID: "U_" + l.login, Login: l.login, Insider: review.Insider(l.association),
			State: l.state, SubmittedAt: h.Now()})
	}
	for _, login := range pr.requested {
		if i, ok := idx[login]; ok {
			s.Reviewers[i].Requested = true
			continue
		}
		idx[login] = len(s.Reviewers)
		s.Reviewers = append(s.Reviewers, review.Reviewer{ID: "U_" + login, Login: login, Requested: true})
	}
	out.RequestedTeams = append([]review.RequestedTeam(nil), pr.teams...)
	if theirs {
		a := pr.author
		out.Theirs = &review.TheirsRead{Author: a, BaseOID: pr.baseOID, HeadRef: pr.head, HeadRepo: pr.headRepo,
			Title: pr.title, Body: pr.body, ChangedFiles: 1, Additions: 1, Commits: 1}
		s.Author = &a
	}
	if p := pr.pending; p != nil {
		var ids []string
		for _, t := range pr.threads {
			for _, c := range t.comments {
				if c.pending {
					ids = append(ids, c.id)
				}
			}
		}
		if ids == nil {
			ids = []string{}
		}
		out.Pending = &review.PendingReview{NodeID: p.id, CommitOID: p.commit, Comments: len(ids),
			HasBody: strings.TrimSpace(p.body) != "", CommentIDs: ids}
	}
	for _, t := range pr.threads {
		th := review.GHThreadRead{NodeID: t.id, Resolved: t.resolved, Outdated: t.outdated, CanReply: !t.cannotReply && !pr.locked,
			CanResolve: !t.cannotResolve, Subject: review.SubjectLine}
		if t.file {
			th.Subject = review.SubjectFile
		}
		for i, c := range t.comments {
			if c.pending {
				continue
			}
			cm := commentRead(c, review.KindReviewComment)
			if i == 0 {
				th.Starter, th.FirstCommentID = cm.Author, cm.NodeID
			}
			th.Comments = append(th.Comments, cm)
		}
		if len(th.Comments) == 0 {
			continue
		}
		if t.file {
			th.Path = t.path
		} else {
			start := t.startLine
			if start == 0 {
				start = t.line
			}
			side := t.side
			if side == "" {
				side = anchor.Right
			}
			th.Anchor = &anchor.Anchor{Path: t.path, Side: side, StartLine: start, Line: t.line, CommitOID: t.commit}
			if !t.outdated {
				th.HeadLine, th.HeadStart = t.line, start
			}
		}
		out.Threads = append(out.Threads, th)
	}
	for _, c := range pr.comments {
		out.Conversation = append(out.Conversation, commentRead(c, review.KindPRComment))
	}
	for _, r := range pr.reviews {
		if strings.TrimSpace(outbox.StripOwnMarkers(r.body)) == "" {
			continue
		}
		cm := commentRead(r, review.KindReviewBody)
		cm.ReviewState = r.state
		out.Conversation = append(out.Conversation, cm)
	}
	return out
}

// ---- git: another person's pull request (gitrepo.Repo: TheirsGit) ----

// hubGit is fakeGit with the fetch of other people's pull requests (their commits are in
// the history already: a fetch keeps the refs), and a diff a head.
type hubGit struct {
	*fakeGit
	dmu     sync.Mutex
	diffs   map[string][]anchor.File // by head oid ("" any other)
	fetched []int
	refs    map[int][]string
	// bases are what FetchBase was asked, baseStop why it stops (nil: it fetches).
	bases    []outbox.BaseFetchRequest
	baseStop error
}

func newHubGit(g *fakeGit) *hubGit {
	return &hubGit{fakeGit: g, diffs: map[string][]anchor.File{}, refs: map[int][]string{}}
}

// setDiff makes the diff to head be files.
func (g *hubGit) setDiff(head string, files ...anchor.File) {
	g.dmu.Lock()
	defer g.dmu.Unlock()
	g.diffs[head] = files
}

func (g *hubGit) Diff(_ context.Context, _, head string) ([]anchor.File, error) {
	g.call()
	g.dmu.Lock()
	defer g.dmu.Unlock()
	if d, ok := g.diffs[head]; ok {
		return d, nil
	}
	return g.diffs[""], g.diffErr
}

func (g *hubGit) PRFetchRuns(context.Context) ([]outbox.PushRun, error) { return nil, nil }

func (g *hubGit) FetchPR(_ context.Context, req outbox.PRFetchRequest) error {
	g.dmu.Lock()
	defer g.dmu.Unlock()
	g.fetched = append(g.fetched, req.Number)
	return nil
}

// FetchBase moves the remote-tracking branch to what was asked for (the commits are in the
// history already), or stops as baseStop says.
func (g *hubGit) FetchBase(_ context.Context, req outbox.BaseFetchRequest) error {
	g.dmu.Lock()
	defer g.dmu.Unlock()
	g.bases = append(g.bases, req)
	if g.baseStop != nil {
		return g.baseStop
	}
	g.setTracking(req.Remote+"/"+req.Branch, req.OID)
	return nil
}

func (g *hubGit) KeepPRRefs(_ context.Context, number int, oids []string) error {
	g.dmu.Lock()
	defer g.dmu.Unlock()
	g.refs[number] = append([]string(nil), oids...)
	return nil
}

func (g *hubGit) DropPRRefs(_ context.Context, number int) error {
	g.dmu.Lock()
	defer g.dmu.Unlock()
	delete(g.refs, number)
	return nil
}

// PRRefOIDs: the hub's git keeps no refs of a fetch, so they are always missing.
func (g *hubGit) PRRefOIDs(_ context.Context, number int) (string, string, error) {
	return "", "", fmt.Errorf("no refs of pull request %d", number)
}

func (g *hubGit) PRRefNumbers(context.Context) ([]int, error) {
	g.dmu.Lock()
	defer g.dmu.Unlock()
	var out []int
	for n := range g.refs {
		out = append(out, n)
	}
	return out, nil
}

// MergeBaseOf is the newest commit of b's first parents that a has.
func (g *hubGit) MergeBaseOf(_ context.Context, a, b string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	in := g.ancestors(a)
	for o := b; o != ""; {
		if in[o] {
			return o, nil
		}
		c, ok := g.commits[o]
		if !ok || len(c.parents) == 0 {
			break
		}
		o = c.parents[0]
	}
	return "", &review.NoMergeBaseError{Why: fmt.Errorf("no merge base of %s and %s", a, b)}
}

// addedFile is the diff of a new file of n lines (line1, line2...).
func addedFile(path string, n int) anchor.File {
	h := anchor.Hunk{NewStart: 1, NewLines: n}
	for i := 1; i <= n; i++ {
		h.Lines = append(h.Lines, anchor.Line{Kind: anchor.Add, New: i, Text: fmt.Sprintf("line%d", i)})
	}
	return anchor.File{Path: path, Status: anchor.Added, Hunks: []anchor.Hunk{h}, Additions: n}
}

// changedLine is the diff of a file of three lines whose line 2 changed.
func changedLine(path string) anchor.File {
	h := anchor.Hunk{OldStart: 1, OldLines: 3, NewStart: 1, NewLines: 3, Lines: []anchor.Line{
		{Kind: anchor.Context, Old: 1, New: 1, Text: "1"},
		{Kind: anchor.Del, Old: 2, Text: "2"},
		{Kind: anchor.Add, New: 2, Text: "two"},
		{Kind: anchor.Context, Old: 3, New: 3, Text: "3"},
	}}
	return anchor.File{Path: path, Status: anchor.Modified, Hunks: []anchor.Hunk{h}, Additions: 1, Deletions: 1}
}

// ---- the fixture ----

// sendFix is a repository whose change feat/x is to be published to the hub, with the use
// cases as wire assembles the TUI's (Publish responding, merging and asking reviewers, the
// Sync reading the hub and other people's pull requests).
type sendFix struct {
	*pubFix
	hub       *fakeHub
	hgit      *hubGit
	sync      *Sync
	reviewers []string
	sendMode  string
}

func newSendFix(t *testing.T) *sendFix {
	t.Helper()
	f := newPubFix(t)
	s := &sendFix{pubFix: f, hub: newHub(f.remote), hgit: newHubGit(f.git)}
	s.hgit.setDiff("", changedLine("a.go"))
	s.pubServices, s.sync = s.on(f.st)
	return s
}

// on are the use cases on st.
func (s *sendFix) on(st *store.Store) (pubServices, *Sync) {
	ts := testStore{st}
	links := fakeLinks{}
	rv, q := New(ts, s.hgit, s.clock, links)
	rv.WithSendSeen(fakeSeen{}, s.hgit)
	q.WithSendMode(s.sendMode)
	sy := NewSync(ts, s.hgit, s.clock, hubReader{h: s.hub}, links).WithSigner(links).WithTheirs(s.hgit, hubReader{h: s.hub}, links, s.lock)
	rv.WithPRRefs(s.hgit, s.lock)
	p := NewPublish(ts, s.hgit, s.clock, s.hub, s.hub, s.lock, s.signer).WithLinkSigner(links).WithResponding(sy).
		WithReviewers(s.reviewers).WithSendMode(s.sendMode).WithSeenVerifier(fakeSeen{})
	return pubServices{review: rv, query: q, publish: p}, sy
}

// reopen is another process: the store opened again, the use cases' memory forgotten.
func (s *sendFix) reopen(t *testing.T) {
	t.Helper()
	st, err := store.Open(context.Background(), s.st.Path())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s.pubServices, s.sync = s.on(st)
}

// withReviewers is the settings' [review] reviewers, for the use cases made from now on.
func (s *sendFix) withReviewers(names ...string) {
	s.reviewers = names
	s.publish.WithReviewers(names)
}

// published is the change published: pull request #1 (PR_1) of feat/x into main.
func (s *sendFix) published(t *testing.T) {
	t.Helper()
	s.approve(t)
	if r := s.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
}

// creates counts the pull requests made.
func (s *sendFix) creates() int { return len(s.remote.createOps()) }

// requestState is the latest review request's state.
func (s *sendFix) requestState(t *testing.T) string {
	t.Helper()
	return s.query1(t, `SELECT state FROM outbox WHERE kind = 'request_reviews' ORDER BY created_at DESC LIMIT 1`)
}

// syncPR syncs the change as another process (no memory of the last sync).
func (s *sendFix) syncPR(t *testing.T) readmodel.SyncResult {
	t.Helper()
	s.reopen(t)
	res, err := s.sync.SyncPR(context.Background(), pubUser, s.change, SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// rows are the outbox's "seq:kind:state", in order.
func (s *sendFix) rows(t *testing.T) string {
	t.Helper()
	return s.query1(t, `SELECT coalesce(group_concat(x, ' '), '') FROM (SELECT seq || ':' || kind || ':' || state AS x FROM outbox ORDER BY created_at, seq)`)
}

// query1 is the one value q reads from the store's file.
func (s *sendFix) query1(t *testing.T, q string, args ...any) string {
	t.Helper()
	db := s.db(t)
	var v string
	if err := db.QueryRowContext(context.Background(), q, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return v
}

// db is another connection to the store's file, which writes as a sandboxed agent would.
func (s *sendFix) db(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+s.st.Path()+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// held reports the latest approval's states and messages.
func (s *sendFix) held(t *testing.T) (states, messages string) {
	t.Helper()
	var st, m []string
	for _, o := range s.ops(t) {
		st, m = append(st, o.State), append(m, string(o.Message))
	}
	return strings.Join(st, ","), strings.Join(m, " / ")
}

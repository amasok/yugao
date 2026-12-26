package tui

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// fakeQuery is the store and git as the screens read them, made in the test (#147 段 6b),
// for the tests of drawing and keys: no wire, no git, no store. The test puts the changes
// in, and changes them as another process would (write: data_version moves).
//
// It answers what the screens read on the way to a change (Board, Overview, Commits,
// Diff, File). A method it does not answer is the nil interface's: a call panics, so a
// test that reaches past what the fake holds fails instead of passing on nothing.
//
// It is kept to the real reads by TestFakeMatchesWire (fake_wire_test.go): the board, the
// overview, the commits, the diff and the file of newFixture's and mdFixture's changes
// are the same as wire's, but for the ids, the oids and the times.
//
// The keys' writes of a thread and of the turn are on fakeReview (fake_write_test.go, #147
// 段 6c), kept to wire's by TestFakeWritesMatchWire.
//
// What stays on wire (newFixture, mdFixture, openFixture): the main flow end to end
// (TestMainFlow: the keys' writes reach the store and another process reads them), the
// sync's tests (data_version of the store with another process's writes), the
// tests with GitHub but the merge screen's and the fast-forward's (those are on fakeHub,
// fake_github_test.go, #153 段 l), what git decides (a target the use
// case accepts, a file's size, a moved or deleted head, a hostile file or branch
// name), and the cross-repo view (the registration, the stores and their versions).
type fakeQuery struct {
	Reads
	// fileText is what FileText gives (nil: neither side read, of no commits).
	fileText func(context.Context, app.DiffInput) (readmodel.FileText, error)
	mu       sync.Mutex
	changes  []*fakeChange
	version  atomic.Int64
	// refsCalls counts fakeReview.SetRefs's calls.
	refsCalls int
	// restackEdit changes what Restack gives (restack_test.go), restackErr is its error,
	// restackReads its reads counted.
	restackEdit  func(*readmodel.Restack)
	restackErr   error
	restackReads int
	// bases and basesErr are what BaseChoices gives, setBases what SetBase was asked,
	// setBaseErr its error (set_base_test.go).
	bases                readmodel.BaseChoices
	basesErr, setBaseErr error
	setBases             []string
	// codes are what OriginCode and HeadCode give, codeErr their error, codeReads their
	// reads counted (fakeQuery.code).
	codes     map[string]readmodel.OriginCode
	codeErr   error
	codeReads map[string]int
	// versions are, by thread, what ProposalVersions gives.
	versions map[string][]readmodel.ProposalVersion
}

// fakeChange is one change in a fakeQuery.
type fakeChange struct {
	ov      readmodel.Overview
	commits []readmodel.Commit
	diff    readmodel.Diff
	files   map[string]string // path in the head → its content
	// The openspec changes found and their files' contents (name/path → content).
	spec      readmodel.Openspec
	specFiles map[string]readmodel.OpenspecContent
	// msgs and drafts are the conversation and the drafts (agent.go's agent tab).
	msgs   []readmodel.Message
	drafts []readmodel.DraftItem
	// reqs are the change's requests to the agents (ask_agent.go).
	reqs []readmodel.Request
	// withdrawn are the drafts an agent withdrew (withdrawn.go).
	withdrawn []readmodel.WithdrawnDraft
	// suggested are the suggestions to withdraw drafts accepted (suggested.go).
	suggested []readmodel.WithdrawSuggestion
	// arts are the pull request's artifacts with their bodies (artifacts_test.go), artsErr
	// what reading them fails with.
	arts    readmodel.Artifacts
	artsErr error

	// What fakeReview's writes made (fake_write_test.go): the domain's change (nil
	// before the first write), the threads and the rounds.
	chg    *review.Change
	dom    []*fakeThread
	rounds []review.Round

	// synced is the pull request on fakeHub as the last sync read it (nil before).
	synced *fakegithub.ReviewData

	// trunk is the diff from the trunk (DiffRange's range trunk), marks what StackMarks
	// gives by "<range>/<path>", marksReads those asked for, in order (diff_stack_test.go).
	trunk      *readmodel.Diff
	marks      map[string]readmodel.StackMarks
	marksReads []string

	// fileSeen are the files marked seen, fileSeenErr what reading them fails with
	// (file_seen_test.go).
	fileSeen    map[[32]byte][32]byte
	fileSeenErr error

	// spaceReads is how often DiffSpaces was asked, spaceErr what it fails with
	// (diff_space_test.go).
	spaceReads int
	spaceErr   error
}

func (q *fakeQuery) find(ref string) (*fakeChange, error) {
	for _, c := range q.changes {
		if c.ov.ID == ref {
			return c, nil
		}
	}
	return nil, review.ErrNotFound
}

func (q *fakeQuery) Board(_ context.Context, viewer actor.Actor) ([]readmodel.BoardItem, error) {
	if viewer != me {
		return nil, fmt.Errorf("board read as %s", viewer)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	out := []readmodel.BoardItem{}
	for _, c := range q.changes {
		out = append(out, withCounts(c.current()).BoardItem)
	}
	return out, nil
}

func (q *fakeQuery) Overview(_ context.Context, viewer actor.Actor, ref string) (readmodel.Overview, error) {
	if viewer != me {
		return readmodel.Overview{}, fmt.Errorf("overview read as %s", viewer)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(ref)
	if err != nil {
		return readmodel.Overview{}, err
	}
	ov := withCounts(c.current())
	if c.synced != nil && ov.State == string(review.StatePublished) {
		why, warn, _ := c.mergeWhy(*c.synced)
		ov.Merge = &readmodel.MergeState{Ready: len(why) == 0, State: termsafe.String(mergeState(*c.synced)), Warning: termsafe.TextOf(warn)}
		for _, w := range why {
			ov.Merge.Why = append(ov.Merge.Why, termsafe.TextOf(w))
		}
		ov.ToSend = c.toSend()
	}
	for i := range ov.Threads {
		if ov.Threads[i].Stage == "" {
			ov.Threads[i].Stage = c.stage(ov.Threads[i])
		}
		th, side := c.talkSide(ov.Threads[i])
		if ov.Threads[i].AskedAt.IsZero() {
			ov.Threads[i].AskedAt = review.GHAskedAt(th, side)
		}
		ov.Threads[i].AgentWorking = ov.Threads[i].AgentWorking || side.Talk.Taken
	}
	if ov.Role == "mine" {
		// The title and body the threads about them are on (app's bodyText): GitHub's once
		// copied, else the change's.
		ov.TextTitle, ov.TextBody = ov.Title, ov.Body
		if ov.PR != nil && ov.PR.External {
			ov.TextTitle, ov.TextBody = ov.PR.Title, ov.PR.Body
		}
		ov.TextBase = review.TextsDigest(review.BodyTexts{Title: ov.TextTitle.String(), Body: ov.TextBody.String()})
	}
	return ov, nil
}

// stage is a fake thread's state in the agent tab as app gives it (review.AgentStateOf):
// its talk from the conversation's says on it and the open requests naming it, its reply
// proposal and its plan as the proposals.
func (c *fakeChange) stage(th readmodel.Thread) string {
	th2, side := c.talkSide(th)
	return string(review.AgentStateOf(th2, nil, side))
}

// talkSide is what the talk's states are told from, of a fake thread.
func (c *fakeChange) talkSide(th readmodel.Thread) (review.Thread, review.GHSide) {
	var t review.ThreadTalk
	for _, m := range c.msgs {
		if m.Thread != th.ID || m.Kind != "say" {
			continue
		}
		if m.AuthorKind == string(actor.KindUser) {
			t.UserAt = later(t.UserAt, m.CreatedAt)
		} else {
			t.AgentAt = later(t.AgentAt, m.CreatedAt)
		}
	}
	for _, r := range c.reqs {
		if (r.State == "queued" || r.State == "taken") && slices.Contains(r.Threads, th.ID) {
			t.Requested, t.Taken = true, t.Taken || r.State == "taken"
		}
	}
	if p := th.Plan; p != nil {
		switch {
		case p.State == string(review.PlanWaiting):
			t.PlanWaitingAt = later(p.At, time.Unix(0, 1))
		case p.AcceptedAt != nil:
			t.PlanAcceptedAt = *p.AcceptedAt
		}
	}
	var side review.GHSide
	side.Talk = t
	if p := th.Plan; p != nil {
		side.Plan = &review.ThreadPlan{WrittenBy: actor.Actor(p.WrittenBy), UpdatedAt: p.At}
		if p.AcceptedAt != nil {
			side.Plan.AcceptedAt = *p.AcceptedAt
		}
	}
	if r := th.Draft(); r != nil && r.Proposal != "" {
		// The agent's proposal: waiting, or accepted (when: AcceptedAt, else its time).
		side.Reply = &review.GHReply{State: review.ReplyDraft, WrittenBy: actor.AgentCLI, UpdatedAt: r.At}
		if r.Proposal == "accepted" {
			side.Reply.AcceptedAt = later(r.AcceptedAt, later(r.At, time.Unix(0, 1)))
		}
	}
	th2 := review.Thread{State: review.ThreadState(th.State)}
	if th.GitHub != nil {
		th2.Origin = review.OriginGitHub
	}
	return th2, side
}

func (q *fakeQuery) Commits(_ context.Context, ref string) ([]readmodel.Commit, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(ref)
	if err != nil {
		return nil, err
	}
	return append([]readmodel.Commit(nil), c.commits...), nil
}

func (q *fakeQuery) Diff(_ context.Context, ref, path string) (readmodel.Diff, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(ref)
	if err != nil {
		return readmodel.Diff{}, err
	}
	d := c.diff
	d.BaseOID, d.HeadOID = c.ov.BaseOID, c.ov.HeadOID
	d.Files = nil
	for _, f := range c.diff.Files {
		if path == "" || string(f.Path) == path {
			d.Files = append(d.Files, f)
		}
	}
	if d.Files == nil {
		d.Files = []readmodel.DiffFile{}
	}
	digestFiles(d.Files)
	return d, nil
}

// digestFiles gives files the keys and the digests readmodel.FromDiff does, those that have
// none: told apart by the path and by all that is shown of the file.
func digestFiles(files []readmodel.DiffFile) {
	for i := range files {
		f := &files[i]
		if f.PathKey != ([32]byte{}) {
			continue
		}
		f.PathKey = sha256.Sum256([]byte(f.Path))
		f.Digest = sha256.Sum256(fmt.Appendf(nil, "%s\n%s\n%s\n%v", f.Path, f.OldPath, f.Status, f.Hunks))
	}
}

// FileSeen are the marks fakeSeen and the tests put (nil: none).
func (q *fakeQuery) FileSeen(_ context.Context, viewer actor.Actor, ref string) (map[[32]byte][32]byte, error) {
	if viewer != me {
		return nil, fmt.Errorf("the files seen read as %s", viewer)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(ref)
	if err != nil {
		return nil, err
	}
	if c.fileSeenErr != nil {
		return nil, c.fileSeenErr
	}
	return maps.Clone(c.fileSeen), nil
}

// markFileSeen is app's MarkFileSeen on the fake.
func (q *fakeQuery) markFileSeen(by actor.Actor, in app.FileSeenInput) error {
	if by != me {
		return fmt.Errorf("a file marked seen as %s", by)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(in.Change)
	if err != nil {
		return err
	}
	if in.Base != c.ov.BaseOID || in.Head != c.ov.HeadOID {
		return app.ErrChanged
	}
	if !in.Seen {
		delete(c.fileSeen, in.PathKey)
		return nil
	}
	if c.fileSeen == nil {
		c.fileSeen = map[[32]byte][32]byte{}
	}
	c.fileSeen[in.PathKey] = in.Digest
	return nil
}

func (q *fakeQuery) FindOpenspec(_ context.Context, viewer actor.Actor, ref string) (readmodel.Openspec, error) {
	if viewer != me {
		return readmodel.Openspec{}, fmt.Errorf("openspec read as %s", viewer)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(ref)
	if err != nil {
		return readmodel.Openspec{}, err
	}
	out := c.spec
	if out.Changes == nil {
		out.Changes = []readmodel.OpenspecEntry{}
	}
	return out, nil
}

func (q *fakeQuery) Messages(_ context.Context, viewer actor.Actor, ref, after string) (readmodel.Messages, error) {
	if viewer != me {
		return readmodel.Messages{}, fmt.Errorf("messages read as %s", viewer)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(ref)
	if err != nil {
		return readmodel.Messages{}, err
	}
	return readmodel.Messages{SchemaVersion: 1, ChangeID: ref, Messages: append([]readmodel.Message{}, c.msgs...)}, nil
}

func (q *fakeQuery) Drafts(_ context.Context, viewer actor.Actor, ref string) (readmodel.Drafts, error) {
	if viewer != me {
		return readmodel.Drafts{}, fmt.Errorf("drafts read as %s", viewer)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(ref)
	if err != nil {
		return readmodel.Drafts{}, err
	}
	return readmodel.Drafts{SchemaVersion: 1, ChangeID: ref, Drafts: append([]readmodel.DraftItem{}, c.drafts...)}, nil
}

// WithdrawnDrafts are the drafts the test put as withdrawn (fakeChange.withdrawn), the
// newest first and at most 100 as app gives them, the user's only.
func (q *fakeQuery) WithdrawnDrafts(_ context.Context, viewer actor.Actor, ref string) (readmodel.WithdrawnDrafts, error) {
	if viewer != me {
		return readmodel.WithdrawnDrafts{}, fmt.Errorf("withdrawn drafts read as %s", viewer)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(ref)
	if err != nil {
		return readmodel.WithdrawnDrafts{}, err
	}
	ws := slices.Clone(c.withdrawn)
	slices.SortStableFunc(ws, func(a, b readmodel.WithdrawnDraft) int { return b.At.Compare(a.At) })
	return readmodel.WithdrawnDrafts{Drafts: ws[:min(len(ws), review.MaxWithdrawnListed)], Total: len(ws)}, nil
}

// WithdrawSuggestions are the suggestions the test put (fakeChange.suggested), the newest
// first, the user's only.
func (q *fakeQuery) WithdrawSuggestions(_ context.Context, viewer actor.Actor, ref string) ([]readmodel.WithdrawSuggestion, error) {
	if viewer != me {
		return nil, fmt.Errorf("suggestions read as %s", viewer)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(ref)
	if err != nil {
		return nil, err
	}
	ss := slices.Clone(c.suggested)
	slices.SortStableFunc(ss, func(a, b readmodel.WithdrawSuggestion) int { return b.At.Compare(a.At) })
	return ss, nil
}

// ProposalVersions are the versions the test put (fakeQuery.versions), the user's only.
func (q *fakeQuery) ProposalVersions(_ context.Context, viewer actor.Actor, ref string) ([]readmodel.ProposalVersion, error) {
	if viewer != me {
		return nil, fmt.Errorf("versions read as %s", viewer)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]readmodel.ProposalVersion(nil), q.versions[ref]...), nil
}

// VersionDiff is the diff of the versions the test put and the thread's proposal of now
// (TestFakeVersionDiffMatchesApp keeps it to app's), the user's only.
func (q *fakeQuery) VersionDiff(_ context.Context, viewer actor.Actor, ref string, kind review.ProposalKind, version int) (readmodel.VersionDiff, error) {
	if viewer != me {
		return readmodel.VersionDiff{}, fmt.Errorf("a version's diff read as %s", viewer)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	texts := map[int]string{}
	for _, v := range q.versions[ref] {
		if v.Kind == string(kind) {
			texts[v.Version] = v.Body.String()
		}
	}
	for _, c := range q.changes {
		for _, th := range c.ov.Threads {
			if th.ID != ref {
				continue
			}
			if r := th.Draft(); r != nil && kind == review.ProposalReply {
				texts[max(r.Version, 1)] = r.Body.String()
			}
			if p := th.Plan; p != nil && kind == review.ProposalPlan {
				texts[p.Version] = p.Body.String()
			}
		}
	}
	out := readmodel.VersionDiff{Kind: string(kind), To: version}
	for v := range texts {
		if v < version {
			out.Older = out.Older || out.From > 0
			out.From = max(out.From, v)
		}
	}
	if _, ok := texts[version]; !ok || out.From == 0 {
		return readmodel.VersionDiff{}, app.ErrNoVersionBefore
	}
	if strings.Count(texts[version], "\n") >= 2000 {
		out.TooBig = true
		return out, nil
	}
	added, removed := 0, 0
	out.Lines, added, removed = app.EditDiff(texts[out.From], texts[version])
	out.Changed = added + removed
	return out, nil
}

func (q *fakeQuery) Requests(_ context.Context, viewer actor.Actor, ref string) (readmodel.Requests, error) {
	if viewer != me {
		return readmodel.Requests{}, fmt.Errorf("requests read as %s", viewer)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(ref)
	if err != nil {
		return readmodel.Requests{}, err
	}
	return readmodel.Requests{SchemaVersion: 1, Requests: append([]readmodel.Request{}, c.reqs...)}, nil
}

func (q *fakeQuery) OpenspecFile(_ context.Context, viewer actor.Actor, ref, name, file string) (readmodel.OpenspecContent, error) {
	if viewer != me {
		return readmodel.OpenspecContent{}, fmt.Errorf("openspec read as %s", viewer)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(ref)
	if err != nil {
		return readmodel.OpenspecContent{}, err
	}
	f, ok := c.specFiles[name+"/"+file]
	if !ok {
		return readmodel.OpenspecContent{}, fmt.Errorf("no %s/%s", name, file)
	}
	return f, nil
}

func (q *fakeQuery) File(_ context.Context, ref, path string, limit int) (app.FileContent, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(ref)
	if err != nil {
		return app.FileContent{}, err
	}
	data, ok := c.files[path]
	if !ok {
		return app.FileContent{}, fmt.Errorf("no %s in the head", path)
	}
	if len(data) > limit {
		return app.FileContent{}, app.ErrFileTooLarge
	}
	return app.FileContent{HeadOID: c.ov.HeadOID, Data: []byte(data)}, nil
}

// OriginCode is the lines set for the thread in codes ("origin/<id>"; none: no lines), or
// codeErr. Each read is counted in codeReads.
func (q *fakeQuery) OriginCode(_ context.Context, _ actor.Actor, id string) (readmodel.OriginCode, error) {
	return q.code("origin/" + id)
}

// FileText is what fileText gives.
func (q *fakeQuery) FileText(ctx context.Context, viewer actor.Actor, in app.DiffInput) (readmodel.FileText, error) {
	if viewer != me {
		return readmodel.FileText{}, fmt.Errorf("a file read as %s", viewer)
	}
	if q.fileText == nil {
		return readmodel.FileText{}, nil
	}
	return q.fileText(ctx, in)
}

// HeadCode is OriginCode's of the head ("head/<id>").
func (q *fakeQuery) HeadCode(_ context.Context, _ actor.Actor, id string) (readmodel.OriginCode, error) {
	return q.code("head/" + id)
}

func (q *fakeQuery) code(k string) (readmodel.OriginCode, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.codeReads == nil {
		q.codeReads = map[string]int{}
	}
	q.codeReads[k]++
	if q.codeErr != nil {
		return readmodel.OriginCode{}, q.codeErr
	}
	if c, ok := q.codes[k]; ok {
		return c, nil
	}
	return readmodel.OriginCode{Lines: []readmodel.OriginLine{}}, nil
}

// setCode sets what OriginCode or HeadCode gives (k "origin/<id>" or "head/<id>").
func (q *fakeQuery) setCode(k string, c readmodel.OriginCode) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.codes == nil {
		q.codes = map[string]readmodel.OriginCode{}
	}
	q.codes[k] = c
}

// reads is how many times k was read.
func (q *fakeQuery) reads(k string) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.codeReads[k]
}

// DataVersion is Options.DataVersion: it moves on every write.
func (q *fakeQuery) DataVersion(context.Context) (int64, error) { return q.version.Load(), nil }

// write changes the change id as another process would, and moves data_version.
func (q *fakeQuery) write(id string, fn func(c *fakeChange)) {
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(id)
	if err != nil {
		panic(err)
	}
	fn(c)
	q.version.Add(1)
}

// noWrites is a Review that is there (as wire's always is) but takes no write: a call
// panics, so a drawing test that writes fails.
type noWrites struct{ Threads }

// options are the TUI's options on the fake: it reads the fake, and writes nothing.
func (q *fakeQuery) options() Options {
	return Options{Review: noWrites{}, Query: q, DataVersion: q.DataVersion, Now: time.Now}
}

// fakeModel is realModel on the fakes: a model on the diff screen of c with what q reads
// for it.
func fakeModel(q *fakeQuery, c *fakeChange) *Model {
	ctx := context.Background()
	m := New(ctx, Options{Poll: -1, Review: noWrites{}, Query: q})
	m.width, m.height = 100, 40
	m.changeID = c.ov.ID
	ov, _ := q.Overview(ctx, me, c.ov.ID)
	m.ov = &ov
	d, _ := q.Diff(ctx, c.ov.ID, "")
	m.diff = &d
	m.pushView(m.oview)
	m.pushView(m.dview)
	m.dview.clamp(m)
	return m
}

// withCounts is ov with its board item's counts made from its threads, as app's boardItem
// makes them for the user: by state, the user's drafts, the local threads waiting for
// the agent.
func withCounts(ov readmodel.Overview) readmodel.Overview {
	ov.Threads = append([]readmodel.Thread{}, ov.Threads...)
	ov.ChangeSummary.Threads = readmodel.ThreadCounts{}
	ov.Drafts, ov.NeedsAgent = 0, 0
	for _, th := range ov.Threads {
		switch th.State {
		case string(review.ThreadOpen):
			ov.ChangeSummary.Threads.Open++
		case string(review.ThreadAddressed):
			ov.ChangeSummary.Threads.Addressed++
		case string(review.ThreadResolved):
			ov.ChangeSummary.Threads.Resolved++
		}
		for _, c := range th.Comments {
			if c.Draft && string(c.Author) == string(me) {
				ov.Drafts++
			}
		}
		if th.NeedsAgent && th.GitHub == nil {
			ov.NeedsAgent++
		}
	}
	ov.Unresolved = ov.ChangeSummary.Threads.Open + ov.ChangeSummary.Threads.Addressed
	ov.ChangeSummary.ThreadStates = readmodel.ThreadStateCounts{}
	for i, th := range ov.Threads {
		if th.Status == nil {
			th.Status, th.Role = fakeStatus(th)
			if th.GitHub == nil && ov.Role != string(review.RoleTheirs) {
				th.Status, th.Talk = fakeTalk(th, th.Status)
			}
			ov.Threads[i] = th
		}
		for _, s := range th.Status {
			switch review.StatusMark(s) {
			case review.StatusNew:
				ov.ChangeSummary.ThreadStates.New++
			case review.StatusUnreplied:
				ov.ChangeSummary.ThreadStates.Unreplied++
			case review.StatusWaiting:
				ov.ChangeSummary.ThreadStates.Waiting++
			case review.StatusFixed:
				ov.ChangeSummary.ThreadStates.Fixed++
			case review.StatusResolved:
				ov.ChangeSummary.ThreadStates.Resolved++
			case review.StatusOthers:
				ov.ChangeSummary.ThreadStates.Others++
			}
		}
	}
	return ov
}

// fakeStatus is a fake local thread's status and role as review.ThreadStatus and
// ThreadRoleOf make them with no marks: resolved; else unreplied when its last comment
// sent is an agent's, waiting when the user's. The role is its first comment's author.
func fakeStatus(th readmodel.Thread) ([]string, string) {
	status, role := []string{}, ""
	if len(th.Comments) > 0 {
		role = string(review.RoleAgent)
		if th.Comments[0].AuthorKind == string(actor.KindUser) {
			role = string(review.RoleYou)
		}
	}
	// Never opened (no marks): the agent's word after the user's last one is new
	// (review.agentAfterUser; the fake's comments are in the order they were sent).
	userAt := -1
	for i, c := range th.Comments {
		if !c.Draft && c.AuthorKind == string(actor.KindUser) {
			userAt = i
		}
	}
	for i, c := range th.Comments {
		if i > userAt && !c.Draft && c.AuthorKind == string(actor.KindAgent) {
			status = append(status, string(review.StatusNew))
			break
		}
	}
	if th.State == string(review.ThreadResolved) {
		return append(status, string(review.StatusResolved)), role
	}
	for i := len(th.Comments) - 1; i >= 0; i-- {
		if c := th.Comments[i]; !c.Draft {
			if c.AuthorKind == string(actor.KindUser) {
				return append(status, string(review.StatusWaiting)), role
			}
			return append(status, string(review.StatusUnreplied)), role
		}
	}
	return status, role
}

// fakeTalk is a fake local thread of one's own change as a talk (review.TalkStateOf, with
// no says): resolved; awaiting the agent when its last comment sent is the user's; else
// open. Its marks (status, as fakeStatus made them) lose the user's turn (!), which a talk
// has not.
func fakeTalk(th readmodel.Thread, status []string) ([]string, *readmodel.ThreadTalk) {
	talk := &readmodel.ThreadTalk{State: string(review.TalkOpen)}
	if th.State == string(review.ThreadResolved) {
		talk.State = string(review.TalkResolved)
	} else if last := lastWord(th); last != nil && last.AuthorKind == string(actor.KindUser) {
		talk.State = string(review.TalkAwaitingAgent)
	}
	out := []string{}
	for _, s := range status {
		if s != string(review.StatusUnreplied) {
			out = append(out, s)
		}
	}
	return out, talk
}

// fakeComment is a comment by by as the store gives it back (readmodel.FromComment: the
// same cleaning of the author and the body). A user's comment is a draft; an agent's is
// sent (in no round yet: written while it is the user's turn).
func fakeComment(id string, by actor.Actor, body string) readmodel.Comment {
	c := review.Comment{ID: review.CommentID(id), Author: by, Body: body, State: review.SentLocal, CreatedAt: time.Now()}
	if by.Kind() == actor.KindUser {
		c.State = review.Draft
	}
	return readmodel.FromComment(c)
}

// fakeWholeThread is an open thread on the whole change with comments.
func fakeWholeThread(id string, comments ...readmodel.Comment) readmodel.Thread {
	return readmodel.Thread{ID: id, State: string(review.ThreadOpen), Comments: comments,
		FixCommits: []readmodel.FixCommit{}, Origin: string(review.OriginLocal)}
}

// fakeLineThread is an open thread on lines start to line of path's side, made on the
// head (not outdated).
func fakeLineThread(id, path, side string, start, line int, comments ...readmodel.Comment) readmodel.Thread {
	th := fakeWholeThread(id, comments...)
	th.Anchor = &readmodel.Anchor{Path: termsafe.Text(path), Side: side, StartLine: start, Line: line, CommitOID: fakeHeadOID,
		Current: &readmodel.Position{Path: termsafe.Text(path), StartLine: start, Line: line}}
	return th
}

// fakeOIDs are the base and the head of a fake change.
const (
	fakeBaseOID = "1111111111111111111111111111111111111111"
	fakeHeadOID = "2222222222222222222222222222222222222222"
)

// newFakeChange is a change the agent started on head, the user's turn, with the commits,
// the diff and the files given.
func newFakeChange(id, head, title, body string, commits []readmodel.Commit, files []readmodel.DiffFile, contents map[string]string) *fakeChange {
	now := time.Now().UTC()
	return &fakeChange{
		ov: readmodel.Overview{
			BoardItem: readmodel.BoardItem{
				ChangeSummary: readmodel.ChangeSummary{ID: id, Repo: "local", Base: "main", Head: termsafe.Text(head),
					BaseOID: fakeBaseOID, HeadOID: fakeHeadOID, Turn: string(review.TurnUser), State: string(review.StateOpen), Title: termsafe.Text(title), Role: "mine"},
				CreatedBy: termsafe.Text(agent), CreatedByKind: string(agent.Kind()), UpdatedAt: now,
			},
			Body: termsafe.Text(body), Threads: []readmodel.Thread{},
		},
		commits: commits,
		diff:    readmodel.Diff{Range: "all", Files: files},
		files:   contents,
	}
}

// fakeCommitAt is when gitfixture's commits are made.
var fakeCommitAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// fakeFixture is newFixture's change in the fakes: the agent's review of feat/x, whose
// a.go has its lines 3 and 4 as "three" and "four" (one commit).
func fakeFixture() (*fakeQuery, *fakeChange) {
	c := newFakeChange("chg_fake0000001", "feat/x", "三と四を英語に", "a.go の 3 行と 4 行を変える",
		[]readmodel.Commit{{OID: fakeHeadOID, Subject: "change a.go", At: fakeCommitAt}},
		[]readmodel.DiffFile{{Path: "a.go", Status: "modified", Hunks: []readmodel.DiffHunk{{
			OldStart: 1, OldLines: 5, NewStart: 1, NewLines: 5,
			Lines: []readmodel.DiffLine{
				{Kind: "context", Old: 1, New: 1, Text: "1"},
				{Kind: "context", Old: 2, New: 2, Text: "2"},
				{Kind: "del", Old: 3, Text: "3"},
				{Kind: "del", Old: 4, Text: "4"},
				{Kind: "add", New: 3, Text: "three"},
				{Kind: "add", New: 4, Text: "four"},
				{Kind: "context", Old: 5, New: 5, Text: "5"},
			}}}}},
		map[string]string{"a.go": "1\n2\nthree\nfour\n5\n"})
	return &fakeQuery{changes: []*fakeChange{c}}, c
}

// fakeMD is mdFixture's change in the fakes: docs/d.md is base in main and head on feat/x.
// base's lines are none of head's (every use: base is "base\n"), so git's diff is one hunk
// that removes them all and adds head's.
func fakeMD(base, head string) (*fakeQuery, *fakeChange) {
	c := newFakeChange("chg_fake0000001", "feat/x", "三と四を英語に", "a.go の 3 行と 4 行を変える",
		[]readmodel.Commit{{OID: fakeHeadOID, Subject: "change docs/d.md", At: fakeCommitAt}},
		[]readmodel.DiffFile{replaced("docs/d.md", base, head)},
		map[string]string{"docs/d.md": head})
	return &fakeQuery{changes: []*fakeChange{c}}, c
}

// replaced is the diff of path from old to new when no line of old is in new: one hunk
// with old's lines removed and new's added (as app gives them: split at \n, without a CRLF's CR).
func replaced(path, old, new string) readmodel.DiffFile {
	ol, nl := gitLines(old), gitLines(new)
	for _, o := range ol {
		if slices.Contains(nl, o) {
			// git would keep it as context: this is not the diff git makes.
			panic(fmt.Sprintf("replaced: %q is in both", o))
		}
	}
	h := readmodel.DiffHunk{OldStart: 1, OldLines: len(ol), NewStart: 1, NewLines: len(nl)}
	if len(ol) == 0 {
		h.OldStart = 0
	}
	if len(nl) == 0 {
		h.NewStart = 0
	}
	for i, l := range ol {
		h.Lines = append(h.Lines, readmodel.DiffLine{Kind: "del", Old: i + 1, Text: termsafe.Text(l)})
	}
	for i, l := range nl {
		h.Lines = append(h.Lines, readmodel.DiffLine{Kind: "add", New: i + 1, Text: termsafe.Text(l)})
	}
	return readmodel.DiffFile{Path: termsafe.Text(path), Status: "modified", Hunks: []readmodel.DiffHunk{h}}
}

func gitLines(s string) []string {
	if s == "" {
		return nil
	}
	ls := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	for i, l := range ls {
		ls[i] = strings.TrimSuffix(l, "\r") // the diff's line drops a CRLF's CR
	}
	return ls
}

// fakeGroups is an agent's groups of approvals as the screens read and change them
// (Groups, #213): one group's screen, the band of the confirmation screens, and the
// writes recorded. A write moves the group's rev up, as app's do; one at another rev is
// refused with review.ErrGroupChanged.
type fakeGroups struct {
	mu    sync.Mutex
	scr   readmodel.GroupScreen
	band  *readmodel.ApprovalScreenGroup
	calls []string
	err   error // the next write's
}

func (g *fakeGroups) Screen(_ context.Context, id string) (readmodel.GroupScreen, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if id != g.scr.ID {
		return readmodel.GroupScreen{}, app.ErrGroupNotFound
	}
	s := g.scr
	s.Items = slices.Clone(s.Items)
	s.Approvable = slices.Clone(s.Approvable)
	return s, nil
}

func (g *fakeGroups) ScreenGroup(_ context.Context, changeRef, kind string) (*readmodel.ApprovalScreenGroup, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.band, nil
}

func (g *fakeGroups) write(what string, rev int) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, what)
	if err := g.err; err != nil {
		g.err = nil
		return err
	}
	if rev != g.scr.Rev {
		return review.ErrGroupChanged
	}
	g.scr.Rev++
	return nil
}

func (g *fakeGroups) Exclude(_ context.Context, by actor.Actor, id string, rev, n int) error {
	return g.write(fmt.Sprintf("exclude %s %d by %s", id, n, by), rev)
}

func (g *fakeGroups) Restore(_ context.Context, by actor.Actor, id string, rev, n int) error {
	return g.write(fmt.Sprintf("restore %s %d by %s", id, n, by), rev)
}

func (g *fakeGroups) Discard(_ context.Context, by actor.Actor, id string, rev int) error {
	return g.write(fmt.Sprintf("discard %s by %s", id, by), rev)
}

func (g *fakeGroups) got() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.calls)
}

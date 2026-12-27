package ghsync

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// Importer reads pull requests from GitHub for the sync (openspec/changes/archive/2026-12-04-review-response
// design.md 2.2-2.3): it only reads. Every value GitHub gives is checked for its form
// before it is handed on; what is not of its form is left out and counted. It has no
// function that writes to GitHub: the MCP server is given an Importer, never a Sender.
type Importer struct {
	acct        *account // the client of gh's token and its account, as the Sender's (#229)
	beforeQuery func(context.Context) error

	mu   sync.Mutex
	date time.Time
	at   time.Time
	last time.Time // the latest time Now gave
}

// ImporterOption changes an Importer.
type ImporterOption func(*Importer)

// ImportWith makes the GitHub client with newClient (the tests, with a fake GitHub).
func ImportWith(newClient func(ctx context.Context) (*github.Client, error)) ImporterOption {
	return func(i *Importer) { i.acct = newAccount(newClient) }
}

// ImportWithBeforeQuery runs fn before each GraphQL query sent by the Importer. If fn
// returns an error, the query is not sent and that error is returned.
func ImportWithBeforeQuery(fn func(context.Context) error) ImporterOption {
	return func(i *Importer) { i.beforeQuery = fn }
}

// NewImporter is an Importer whose GitHub client ImportWith gives (the wiring's gh auth
// token and api.github.com). Without one, each read fails with errNoClient.
func NewImporter(opts ...ImporterOption) *Importer {
	i := &Importer{acct: newAccount(nil)}
	for _, o := range opts {
		o(i)
	}
	return i
}

// gh is the client of gh's token now (account.current): after `gh auth switch`, the new
// account's, with the login OthersPRs asked for the old one forgotten (#229).
func (i *Importer) gh(ctx context.Context) (*github.Client, error) {
	c, _, err := i.acct.current(ctx)
	return c, err
}

// Ready gets the GitHub client (gh's token) without asking GitHub: outbox.ErrNoGH or
// ErrNotLoggedIn when there is none.
func (i *Importer) Ready(ctx context.Context) error {
	_, err := i.gh(ctx)
	return err
}

func (i *Importer) queryOK(ctx context.Context) error {
	if i.beforeQuery == nil {
		return nil
	}
	return i.beforeQuery(ctx)
}

func (i *Importer) failed(err error) error {
	i.acct.forget(err)
	var rl *github.RateLimitedError
	if errors.As(err, &rl) {
		return &review.RateLimitedError{Until: rl.Until}
	}
	if errors.Is(err, github.ErrNoPullRequest) {
		return review.ErrNoPR
	}
	err = loginErr(err)
	var ae *github.APIError
	if errors.As(err, &ae) {
		// GitHub's text is made safe and cut before it is given to the pair (the prefix is
		// written in the language of whoever shows it, so the whole is not cut here).
		return &readFailedError{i18n.Errorf(tReadFailed, clip(ae.Error())), ae.LogCause()}
	}
	return err
}

// readFailedError is an answer of GitHub's that is not a success, in words that have its text.
type readFailedError struct {
	error
	cause string
}

func (e *readFailedError) Unwrap() error               { return e.error }
func (e *readFailedError) Localize(l i18n.Lang) string { return i18n.Message(l, e.error) }

// LogCause is e for a log, without GitHub's text (github.APIError.LogCause).
func (e *readFailedError) LogCause() string { return e.cause }

// saw takes GitHub's time from an answer's Date, when it is ahead of the time kept. A
// Date is in whole seconds, up to a second behind GitHub's time, so a later answer's may be
// behind what was kept: taken, it would put the clock back, and a sync's read_at after an
// earlier one's would look older, its reading dropped (#41).
func (i *Importer) saw(date time.Time) {
	if date.IsZero() {
		return
	}
	now := time.Now()
	i.mu.Lock()
	if i.date.IsZero() || date.After(i.date.Add(now.Sub(i.at))) {
		i.date, i.at = date, now
	}
	i.mu.Unlock()
}

// Now is GitHub's time now (its answers' Date and the monotonic time since), this
// computer's before any answer: the read_at of a sync (2.4 の 1). It never goes back from
// a time it gave: the first reading's (this computer's, with fractions of a second) may be
// ahead of the Date of its answer (whole seconds), and a sync's read_at behind the stored
// reading's is dropped as older (#41).
func (i *Importer) Now() time.Time {
	now := time.Now()
	i.mu.Lock()
	defer i.mu.Unlock()
	t := now.UTC()
	if !i.date.IsZero() {
		t = i.date.Add(now.Sub(i.at)).UTC()
	}
	if t.Before(i.last) {
		t = i.last
	}
	i.last = t
	return t
}

// The bounds of the values kept (2.3).
const (
	maxLine       = 10_000_000
	maxCheckName  = 200
	maxChecks     = 100
	maxReviewers  = 100
	maxEnumLength = 40
)

// Rate is GitHub's points left as the last reading saw them.
type Rate = review.GitHubRate

// ReadPR reads the pull request of link (whose signature the caller checked) and checks
// it is still that one: its node id, its head and base of link's repository, its head
// branch link's (2.3). The base's name may be another than link's (GitHub moved it, #367):
// it is given as read. readAt is GitHub's time just before the reading began. It returns the
// rate limit seen too.
func (i *Importer) ReadPR(ctx context.Context, link review.PRLink) (review.PRRead, Rate, error) {
	c, err := i.gh(ctx)
	if err != nil {
		return review.PRRead{}, Rate{}, err
	}
	readAt := i.Now()
	got, err := c.PullRequestReview(ctx, link.Owner, link.Name, link.Number)
	i.saw(got.Date)
	rate := Rate{Limit: got.Rate.Limit, Remaining: got.Rate.Remaining, ResetAt: got.Rate.ResetAt, Known: got.Rate.Known}
	if err != nil {
		return review.PRRead{}, rate, i.failed(err)
	}
	out, err := checkRead(got, link)
	if err != nil {
		return review.PRRead{}, rate, err
	}
	out.ReadAt = readAt
	return out, rate, nil
}

// checkRead checks what GitHub gave for link's pull request and makes it the domain's.
func checkRead(got github.PRReview, link review.PRLink) (review.PRRead, error) {
	pr := got.PR
	repo := link.Owner + "/" + link.Name
	switch {
	case pr.ID != link.NodeID || pr.Number != link.Number:
		return review.PRRead{}, &review.BranchChangedError{Reason: review.ErrOtherPR}
	case !link.Theirs && !strings.EqualFold(pr.HeadRepository, repo):
		// Another person's pull request may come from a fork: it is fetched from the base
		// repository's refs/pull/<n>/head.
		return review.PRRead{}, &review.BranchChangedError{Reason: i18n.Errorf(tHeadOfRepo, clip(termsafe.Visible(pr.HeadRepository)))}
	case !strings.EqualFold(pr.BaseRepository, repo):
		return review.PRRead{}, &review.BranchChangedError{Reason: i18n.Errorf(tBaseIsRepo, clip(termsafe.Visible(pr.BaseRepository)))}
	case pr.HeadRefName != link.Head:
		return review.PRRead{}, &review.BranchChangedError{Reason: i18n.Errorf(tHeadIs, clip(termsafe.Visible(pr.HeadRefName)))}
	case pr.BaseRefName != link.Base && !theirsRef(pr.BaseRefName):
		// GitHub changed the base (#367, openspec/changes/archive/2026-12-25-stacked-prs design-base.md 3 章): the
		// reading goes on, with GitHub's base in the snapshot (review.RemoteBase finds it
		// moved; nothing is sent meanwhile). Its name is kept and shown, so one not of a
		// branch's form is refused as a pull request read badly.
		return review.PRRead{}, i18n.Errorf(tBadPR)
	}
	if pr.State != review.PROpen && pr.State != review.PRClosed && pr.State != review.PRMerged {
		return review.PRRead{}, i18n.Errorf(tBadPRState)
	}
	if !review.ValidOID(pr.HeadRefOID) {
		return review.PRRead{}, i18n.Errorf(tBadPRHead)
	}
	if !github.ValidNodeID(got.Viewer.ID) || !review.ValidLogin(got.Viewer.Login) {
		return review.PRRead{}, i18n.Errorf(tBadViewer)
	}
	// The title and body as GitHub gave them (#166): the sync copies them, the rewrite's
	// screen compares them; nothing shows them (archtest).
	out := review.PRRead{Complete: got.Complete, RawTitle: pr.Title, RawBody: pr.Body, MergeCommit: pr.MergeCommit,
		ViewerDBID: got.Viewer.DatabaseID, Stack: stackOf(pr.Stack)}
	s := &out.Snapshot
	s.Number, s.NodeID, s.State, s.IsDraft, s.HeadOID, s.BaseBranch = pr.Number, pr.ID, pr.State, pr.IsDraft, pr.HeadRefOID, pr.BaseRefName
	s.ReviewDecision = enum(pr.ReviewDecision, "APPROVED", "CHANGES_REQUESTED", "REVIEW_REQUIRED")
	s.Mergeable, s.MergeState = word(pr.Mergeable), word(pr.MergeStateStatus)
	s.ViewerID, s.ViewerLogin = got.Viewer.ID, got.Viewer.Login
	s.Complete = got.Complete
	for _, m := range []struct {
		ok   bool
		name string
	}{{got.MergeCommitAllowed, "MERGE"}, {got.SquashMergeAllowed, "SQUASH"}, {got.RebaseMergeAllowed, "REBASE"}} {
		if m.ok {
			s.MergeMethods = append(s.MergeMethods, m.name)
		}
	}
	s.Checks = checksOf(pr)
	s.Reviewers = reviewersOf(pr)
	out.RequestedTeams = teamsOf(pr)
	out.OwnerIsUser = got.OwnerType == "User"
	if link.Theirs {
		t, err := theirsOf(pr, got.Viewer.Login)
		if err != nil {
			return review.PRRead{}, err
		}
		out.Theirs = t
		a := t.Author
		s.Author = &a
	}
	if p := got.Pending; p != nil && github.ValidNodeID(p.ID) {
		out.Pending = &review.PendingReview{NodeID: p.ID, CommitOID: p.CommitOID, Comments: min(p.Comments, 1_000_000),
			HasBody: strings.TrimSpace(p.Body) != "", CommentIDs: p.CommentIDs}
	}

	// An id GitHub gives twice is kept once (the store keeps one row per id).
	seenThread := map[string]bool{}
	for _, th := range got.Threads {
		t, ok, dropped := threadOf(th, link)
		out.Dropped += dropped
		if ok && seenThread[t.NodeID] {
			out.Dropped++
			continue
		}
		if ok {
			seenThread[t.NodeID] = true
			out.Threads = append(out.Threads, t)
		}
	}
	seenConv := map[string]bool{}
	for _, c := range got.Comments {
		cm, ok, dropped := commentOf(c.ID, c.URL, c.Body, c.AuthorAssociation, c.Author, c.CreatedAt, c.LastEditedAt, link)
		out.Dropped += dropped
		if ok && seenConv[cm.NodeID] {
			out.Dropped++
			continue
		}
		if ok {
			seenConv[cm.NodeID] = true
			cm.Kind = review.KindPRComment
			out.Conversation = append(out.Conversation, cm)
		}
	}
	for _, r := range got.Reviews {
		// A review sent without a body has yugao's marker alone: nothing to show (#42).
		if r.State == "PENDING" || strings.TrimSpace(outbox.StripOwnMarkers(r.Body)) == "" {
			continue
		}
		cm, ok, dropped := commentOf(r.ID, r.URL, r.Body, r.AuthorAssociation, r.Author, r.SubmittedAt, time.Time{}, link)
		out.Dropped += dropped
		if ok && seenConv[cm.NodeID] {
			out.Dropped++
			continue
		}
		if ok {
			seenConv[cm.NodeID] = true
			cm.Kind = review.KindReviewBody
			cm.ReviewState = enum(r.State, "APPROVED", "CHANGES_REQUESTED", "COMMENTED", "DISMISSED")
			out.Conversation = append(out.Conversation, cm)
		}
	}
	sort.SliceStable(out.Conversation, func(a, b int) bool {
		return out.Conversation[a].CreatedAt.Before(out.Conversation[b].CreatedAt)
	})
	return out, nil
}

// theirsOf checks what another person's pull request is reviewed with
// (openspec/changes/archive/2026-12-06-review-others design-theirs.md 2 の 1): the base branch's head, the author (a
// login of its form, else none), the title (at most review.MaxPRTitle characters) and the
// body (cut at review.MaxImportedBody), the counts. viewer is the viewer's login.
func theirsOf(pr github.PRDetail, viewer string) (*review.TheirsRead, error) {
	// The base is the base branch's head now (#191): the fetch takes refs/heads/<base> and
	// compares it with this, and the diff is against its merge-base with the head, as on
	// GitHub's page. baseRefOid is the base when the pull request was last pushed to; it is
	// taken only when the branch is gone (a closed pull request's), where nothing is fetched.
	base := pr.BaseHeadOID
	if base == "" {
		base = pr.BaseRefOID
	}
	if !review.ValidOID(base) {
		return nil, i18n.Errorf(tBadPRBase)
	}
	t := &review.TheirsRead{BaseOID: base, HeadRef: pr.HeadRefName, HeadRepo: clip(termsafe.Visible(pr.HeadRepository)),
		ViewerDidAuthor: pr.ViewerDidAuthor, ChangedFiles: bound(pr.ChangedFiles), Additions: bound(pr.Additions),
		Deletions: bound(pr.Deletions), Commits: bound(pr.Commits)}
	if a := pr.Author; a != nil {
		if review.ValidLogin(a.Login) {
			t.Author.Login = a.Login
		}
		t.Author.Bot = a.Typename == "Bot"
	}
	t.Author.Insider = review.Insider(pr.AuthorAssociation)
	// The viewer's own pull request is never another person's, whatever viewerDidAuthor
	// says.
	if t.Author.Login != "" && strings.EqualFold(t.Author.Login, viewer) {
		t.ViewerDidAuthor = true
	}
	// One line: a newline or a tab in the title would make a line of its own in a list.
	t.Title = textfit.Clip(strings.Join(strings.Fields(strings.ToValidUTF8(pr.Title, "�")), " "), review.MaxPRTitle)
	body := strings.ToValidUTF8(pr.Body, "�")
	if len(body) > review.MaxImportedBody {
		cut := review.MaxImportedBody
		for cut > 0 && !utf8.RuneStart(body[cut]) {
			cut--
		}
		body, t.BodyTruncated = body[:cut], true
	}
	t.Body = body
	return t, nil
}

// bound is a count GitHub gave, between 0 and a billion.
func bound(n int) int { return min(max(n, 0), 1_000_000_000) }

// ReadTheirs reads pull request number of owner/name to review it as another person's
// (design-theirs.md 2 の 1): it must be of that repository, with values of their forms;
// whether it is open and the viewer's is the caller's to check. The link it is read with
// (no change yet) is made from what was read.
func (i *Importer) ReadTheirs(ctx context.Context, owner, name string, number int) (review.PRRead, Rate, error) {
	if !review.ValidPRNumber(number) {
		return review.PRRead{}, Rate{}, review.ErrBadPRNumber
	}
	c, err := i.gh(ctx)
	if err != nil {
		return review.PRRead{}, Rate{}, err
	}
	readAt := i.Now()
	got, err := c.PullRequestReview(ctx, owner, name, number)
	i.saw(got.Date)
	rate := Rate{Limit: got.Rate.Limit, Remaining: got.Rate.Remaining, ResetAt: got.Rate.ResetAt, Known: got.Rate.Known}
	if err != nil {
		return review.PRRead{}, rate, i.failed(err)
	}
	pr := got.PR
	if !github.ValidNodeID(pr.ID) || pr.Number != number || !theirsRef(pr.HeadRefName) || !theirsRef(pr.BaseRefName) {
		return review.PRRead{}, rate, i18n.Errorf(tBadPR)
	}
	link := review.PRLink{Owner: owner, Name: name, Number: number, NodeID: pr.ID, Head: pr.HeadRefName, Base: pr.BaseRefName,
		ChangeID: "-", Theirs: true}
	out, err := checkRead(got, link)
	if err != nil {
		return review.PRRead{}, rate, err
	}
	out.ReadAt = readAt
	return out, rate, nil
}

// theirsRef: a branch's name kept for another person's pull request (shown, signed in the
// link, the base's given to git after gitrepo checks it again): 1-255 bytes of valid UTF-8,
// terminal-safe, no NUL, not starting with '-'.
func theirsRef(s string) bool {
	return s != "" && len(s) <= 255 && s[0] != '-' && utf8.ValidString(s) && termsafe.Safe(s) && !strings.ContainsAny(s, "\x00 \t\n")
}

// threadOf checks one review thread. A thread whose id is not of its form, or that has no
// comment left (those of a pending review are not copied), is left out (ok false).
// dropped counts the values not kept.
func threadOf(th github.ReviewThread, link review.PRLink) (review.GHThreadRead, bool, int) {
	dropped := 0
	if !github.ValidNodeID(th.ID) {
		return review.GHThreadRead{}, false, 1
	}
	t := review.GHThreadRead{NodeID: th.ID, Resolved: th.IsResolved, Outdated: th.IsOutdated, CanReply: th.ViewerCanReply,
		CanResolve: th.ViewerCanResolve, Subject: review.SubjectLine}
	if by := th.ResolvedBy; th.IsResolved && by != nil && review.ValidLogin(by.Login) {
		t.ResolvedBy = by.Login
	}
	if th.SubjectType == "FILE" {
		t.Subject = review.SubjectFile
	}
	seen := map[string]bool{}
	for i, c := range th.Comments {
		if c.Pending() {
			continue
		}
		cm, ok, d := commentOf(c.ID, c.URL, c.Body, c.AuthorAssociation, c.Author, c.CreatedAt, c.LastEditedAt, link)
		dropped += d
		if !ok {
			continue
		}
		if i == 0 {
			// Who started the thread: GitHub's first comment, only when it was kept (else
			// nobody, and the viewer may not resolve it, design.md 5.3).
			t.Starter, t.FirstCommentID = cm.Author, cm.NodeID
		}
		if seen[cm.NodeID] {
			dropped++
			continue
		}
		seen[cm.NodeID] = true
		cm.Kind = review.KindReviewComment
		t.Comments = append(t.Comments, cm)
	}
	if len(t.Comments) == 0 {
		return review.GHThreadRead{}, false, dropped
	}
	// The position: a path git's diff can have, and lines in bounds.
	pathOK := th.Path != "" && len(th.Path) <= review.MaxPathBytes && utf8.ValidString(th.Path) && termsafe.Safe(th.Path) &&
		!termsafe.Marked(th.Path) && review.ValidRepoPath(th.Path)
	if !pathOK {
		dropped++
		t.Path = clipPath(termsafe.Path(strings.ToValidUTF8(th.Path, "�")))
		return t, true, dropped
	}
	if t.Subject == review.SubjectFile {
		t.Path = th.Path
		return t, true, dropped
	}
	side := anchor.Side(th.DiffSide)
	line, lok := lineOf(th.OriginalLine)
	if (side != anchor.Left && side != anchor.Right) || !lok {
		dropped++
		t.Path = th.Path
		return t, true, dropped
	}
	start, sok := lineOf(th.OriginalStartLine)
	if !sok || start > line || (th.StartDiffSide != "" && th.StartDiffSide != th.DiffSide) {
		start = line
	}
	a := &anchor.Anchor{Path: th.Path, Side: side, StartLine: start, Line: line}
	if oid := strings.ToLower(th.Comments[0].OriginalCommitOID()); review.ValidOID(oid) {
		a.CommitOID = oid
	}
	t.Anchor = a
	if hl, ok := lineOf(th.Line); ok && !th.IsOutdated {
		t.HeadLine = hl
		t.HeadStart = hl
		if hs, ok := lineOf(th.StartLine); ok && hs <= hl && (th.StartDiffSide == "" || th.StartDiffSide == th.DiffSide) {
			t.HeadStart = hs
		}
	}
	return t, true, dropped
}

func lineOf(p *int) (int, bool) {
	if p == nil || *p < 1 || *p > maxLine {
		return 0, false
	}
	return *p, true
}

// commentOf checks one comment: its id (left out when not of its form), its writer (a
// login of its form, else github:ghost), its body (cut at MaxImportedBody, on a
// character's edge) and its URL (made again, or none).
func commentOf(id, url, body, association string, author *github.Author, created, edited time.Time,
	link review.PRLink) (review.GHCommentRead, bool, int) {
	if !github.ValidNodeID(id) {
		return review.GHCommentRead{}, false, 1
	}
	dropped := 0
	c := review.GHCommentRead{NodeID: id, Insider: review.Insider(association), CreatedAt: created.UTC()}
	if !edited.IsZero() {
		c.EditedAt = edited.UTC()
	}
	login, typ := "", ""
	if author != nil {
		login, typ = author.Login, author.Typename
	}
	if login != "" && !review.ValidLogin(login) {
		dropped++
	}
	c.Author = review.GitHubActor(login)
	c.AuthorType = word(typ)
	if c.AuthorType == "" {
		c.AuthorType = "User"
	}
	body = strings.ToValidUTF8(body, "�")
	if len(body) > review.MaxImportedBody {
		cut := review.MaxImportedBody
		for cut > 0 && !utf8.RuneStart(body[cut]) {
			cut--
		}
		body, c.Truncated = body[:cut], true
	}
	c.Body = body
	// yugao's own marker is not a part GitHub hides from the reader (#42).
	c.HiddenHTML = strings.Contains(outbox.StripOwnMarkers(body), "<!--")
	if url != "" {
		c.URL = review.CheckCommentURL(url, link.Owner, link.Name, link.Number)
		if c.URL == "" {
			dropped++
		}
	}
	return c, true, dropped
}

// checksOf is the summary of the head's checks: the rollup's state, how many succeeded (not
// the neutral and the skipped ones) and the checks that did not succeed (names
// terminal-safe, at most maxCheckName characters and maxChecks).
func checksOf(pr github.PRDetail) review.Checks {
	out := review.Checks{State: enum(pr.ChecksState, "SUCCESS", "FAILURE", "ERROR", "PENDING", "EXPECTED")}
	for _, ch := range pr.Checks {
		if ch.Typename == "CheckRun" && ch.Status == "COMPLETED" && ch.Conclusion == "SUCCESS" ||
			ch.Typename == "StatusContext" && ch.State == "SUCCESS" {
			out.Passed++
			continue
		}
		if len(out.Items) >= maxChecks {
			continue
		}
		var name, state string
		switch ch.Typename {
		case "CheckRun":
			name = ch.Name
			switch {
			case ch.Status != "COMPLETED":
				state = word(ch.Status)
			case ch.Conclusion == "NEUTRAL" || ch.Conclusion == "SKIPPED":
				continue
			default:
				state = word(ch.Conclusion)
			}
		case "StatusContext":
			name, state = ch.Context, word(ch.State)
		default:
			continue
		}
		out.Items = append(out.Items, review.CheckItem{Name: textfit.Clip(termsafe.String(name), maxCheckName), State: state})
	}
	return out
}

// reviewersOf are the Users who reviewed (their latest review) or are asked to.
func reviewersOf(pr github.PRDetail) []review.Reviewer {
	var out []review.Reviewer
	idx := map[string]int{}
	add := func(a *github.Author, association string) *review.Reviewer {
		if a == nil || a.Typename != "User" || !github.ValidNodeID(a.ID) || !review.ValidLogin(a.Login) || len(out) >= maxReviewers {
			return nil
		}
		if i, ok := idx[a.ID]; ok {
			return &out[i]
		}
		idx[a.ID] = len(out)
		out = append(out, review.Reviewer{ID: a.ID, Login: a.Login, Insider: review.Insider(association)})
		return &out[len(out)-1]
	}
	for _, r := range pr.LatestReviews {
		if p := add(r.Author, r.AuthorAssociation); p != nil {
			p.State = enum(r.State, "APPROVED", "CHANGES_REQUESTED", "COMMENTED", "DISMISSED")
			p.SubmittedAt = r.SubmittedAt.UTC()
		}
	}
	for i := range pr.ReviewRequests {
		if p := add(&pr.ReviewRequests[i], ""); p != nil {
			p.Requested = true
		}
	}
	return out
}

// teamsOf are the Teams asked to review, of their form (openspec/changes/archive/2026-12-05-request-reviewers
// design.md 2.2): an id and "<org>/<slug>", each once. They are kept in memory only.
func teamsOf(pr github.PRDetail) []review.RequestedTeam {
	var out []review.RequestedTeam
	seen := map[string]bool{}
	for _, t := range pr.TeamRequests {
		if t.Typename != "Team" || !github.ValidNodeID(t.ID) || !review.ValidTeamName(t.Slug) || seen[t.ID] || len(out) >= maxReviewers {
			continue
		}
		seen[t.ID] = true
		out = append(out, review.RequestedTeam{ID: t.ID, Slug: t.Slug})
	}
	return out
}

// enum is s when it is one of allowed, else "".
func enum(s string, allowed ...string) string {
	for _, a := range allowed {
		if s == a {
			return s
		}
	}
	return ""
}

// word is s when it is an upper-case word of GitHub's enums ([A-Z_], at most 40), else "".
func word(s string) string {
	if s == "" || len(s) > maxEnumLength {
		return ""
	}
	for i := 0; i < len(s); i++ {
		if !(s[i] >= 'A' && s[i] <= 'Z' || s[i] == '_' || s[i] >= 'a' && s[i] <= 'z') {
			return ""
		}
	}
	return s
}

func clipPath(s string) string { return textfit.Clip(s, 300) }

// FindOpenPRs are the open pull requests from branch head into branch base of owner/name,
// from the repository's own branch (L, design.md 2.5).
func (i *Importer) FindOpenPRs(ctx context.Context, owner, name, head, base string) ([]review.OpenPR, error) {
	c, err := i.gh(ctx)
	if err != nil {
		return nil, err
	}
	got, err := c.FindPullRequests(ctx, owner, name, head, base)
	if err != nil {
		return nil, i.failed(err)
	}
	i.saw(got.Date)
	var out []review.OpenPR
	for _, p := range got.Pulls {
		// The node id goes into the signed link: of its form, like OpenPRs's.
		if p.State != review.PROpen || !github.ValidNodeID(p.ID) || p.Number <= 0 {
			continue
		}
		o := review.OpenPR{NodeID: p.ID, Number: p.Number, URL: review.PullURL(owner, name, p.Number), Title: termsafe.String(p.Title),
			Head: p.Head, Base: p.Base, ByViewer: p.AuthorID != "" && p.AuthorID == got.Viewer.ID, Stack: stackOf(p.Stack)}
		if review.ValidLogin(p.AuthorLogin) {
			o.AuthorLogin = p.AuthorLogin
		}
		out = append(out, o)
	}
	return out, nil
}

// OpenPRs are the open pull requests of owner/name from its own branches (N, design.md
// 2.5), checked for their form; those whose values are not are left out.
func (i *Importer) OpenPRs(ctx context.Context, owner, name string) ([]review.OpenPR, error) {
	c, err := i.gh(ctx)
	if err != nil {
		return nil, err
	}
	got, err := c.OpenPullRequests(ctx, owner, name)
	if err != nil {
		return nil, i.failed(err)
	}
	i.saw(got.Date)
	var out []review.OpenPR
	for _, p := range got.Pulls {
		if p.Cross || !github.ValidNodeID(p.ID) || p.Number <= 0 || !github.ValidRef(p.Head) || !github.ValidRef(p.Base) {
			continue
		}
		o := review.OpenPR{NodeID: p.ID, Number: p.Number, URL: review.PullURL(owner, name, p.Number),
			Title: textfit.Clip(termsafe.String(p.Title), 256), Head: p.Head, Base: p.Base,
			ByViewer: p.AuthorID != "" && p.AuthorID == got.Viewer.ID, Stack: stackOf(p.Stack)}
		if review.ValidLogin(p.AuthorLogin) {
			o.AuthorLogin = p.AuthorLogin
		}
		out = append(out, o)
	}
	return out, nil
}

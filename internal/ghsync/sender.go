// Package ghsync does what an approved outbox operation asks (design.md 7.3): the push of
// the approved commit and the making of the pull request, and the look for a pull request
// whose making is not known to have happened. It is the only caller of GitHub's writing
// functions and of gitrepo's push (archtest). Which operation to send, and whether what
// was approved is still what is there, the use case (app.Publish) decides; this package
// talks to GitHub and the remote and tells what came of it (outbox.Report).
//
// The token comes from `gh auth token` and goes to api.github.com only (internal/github).
// Every text from GitHub or git is terminal-safe and at most 200 characters by the time
// it is in a Report.
package ghsync

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/termsafe"
)

// Sender sends the outbox's operations of one repository.
type Sender struct {
	repo   *gitrepo.Repo
	client func(ctx context.Context) (*github.Client, error)

	mu     sync.Mutex
	cached *github.Client
	date   time.Time // GitHub's time of the last answer that had one
	at     time.Time // this computer's (monotonic) time of that answer
	gap    time.Duration
	wrote  time.Time // when GitHub was last written to (respond.go)
}

// Option changes a Sender.
type Option func(*Sender)

// WithClient makes the GitHub client with newClient instead of `gh auth token` and
// api.github.com (the tests, with a fake GitHub).
func WithClient(newClient func(ctx context.Context) (*github.Client, error)) Option {
	return func(s *Sender) { s.client = newClient }
}

// New is a Sender for repo.
func New(repo *gitrepo.Repo, opts ...Option) *Sender {
	s := &Sender{repo: repo, client: ghClient, gap: time.Second}
	for _, o := range opts {
		o(s)
	}
	return s
}

func ghClient(ctx context.Context) (*github.Client, error) {
	token, err := github.GHToken(ctx)
	if err != nil {
		return nil, err
	}
	return github.New(token)
}

// gh is the client, made on first use. A client that failed (no gh, not logged in) is
// made again next time: the user may have logged in meanwhile.
func (s *Sender) gh(ctx context.Context) (*github.Client, error) {
	s.mu.Lock()
	c := s.cached
	s.mu.Unlock()
	if c != nil {
		return c, nil
	}
	c, err := s.client(ctx)
	if err != nil {
		return nil, loginErr(err)
	}
	s.mu.Lock()
	s.cached = c
	s.mu.Unlock()
	return c, nil
}

// loginErr is err of getting a client or of a call as the user is to read it.
func loginErr(err error) error {
	var ghe *github.GHError
	var te *github.TransportError
	switch {
	case errors.Is(err, github.ErrGHNotFound):
		return outbox.ErrNoGH
	case errors.As(err, &ghe), errors.Is(err, github.ErrGHOutput), errors.Is(err, github.ErrBadToken),
		errors.Is(err, github.ErrUnauthorized):
		return outbox.ErrNotLoggedIn
	case errors.As(err, &te) && !te.Sent:
		return fmt.Errorf("%w: %s", outbox.ErrOffline, clip(err.Error()))
	}
	return err
}

// forget drops the client after GitHub refused its token, so that the next call asks gh
// again.
func (s *Sender) forget(err error) {
	if errors.Is(err, github.ErrUnauthorized) {
		s.mu.Lock()
		s.cached = nil
		s.mu.Unlock()
	}
}

func (s *Sender) saw(date time.Time) {
	if date.IsZero() {
		return
	}
	s.mu.Lock()
	s.date, s.at = date, time.Now()
	s.mu.Unlock()
}

// Now is GitHub's time now: the time of its last answer (its Date header) and how long
// ago that was by this computer's monotonic clock, so that a computer whose clock is wrong
// still counts first_sent_at as GitHub does. Before any answer, this computer's time.
func (s *Sender) Now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.date.IsZero() {
		return time.Now().UTC()
	}
	return s.date.Add(time.Since(s.at)).UTC()
}

// Viewer is the account of the token. The errors are outbox.ErrNoGH, ErrNotLoggedIn and
// ErrOffline (wrapped), or GitHub's. The token is asked of gh again first (#43): the
// account is checked when a screen opens and before each send, and one switched with
// `gh auth switch` meanwhile must be the one compared with the approval's, and the one
// what follows is written as.
func (s *Sender) Viewer(ctx context.Context) (outbox.Viewer, error) {
	s.mu.Lock()
	s.cached = nil
	s.mu.Unlock()
	c, err := s.gh(ctx)
	if err != nil {
		return outbox.Viewer{}, err
	}
	v, date, err := c.ViewerAt(ctx)
	if err != nil {
		s.forget(err)
		return outbox.Viewer{}, loginErr(err)
	}
	s.saw(date)
	return outbox.Viewer{ID: v.ID, Login: v.Login}, nil
}

// RepositoryID is the node id of repository owner/name.
func (s *Sender) RepositoryID(ctx context.Context, owner, name string) (string, error) {
	c, err := s.gh(ctx)
	if err != nil {
		return "", err
	}
	id, err := c.RepositoryID(ctx, owner, name)
	if err != nil {
		s.forget(err)
		return "", loginErr(err)
	}
	return id, nil
}

// RemoteBranch is the commit branch points at on the remote at url (ls-remote), and
// whether it is there. Not reaching the remote is outbox.ErrOffline (wrapped).
func (s *Sender) RemoteBranch(ctx context.Context, url, branch string) (string, bool, error) {
	oid, found, err := s.repo.LsRemote(ctx, url, branch)
	var re *gitrepo.RemoteError
	if errors.As(err, &re) && re.NotReached {
		return "", false, fmt.Errorf("%w: %s", outbox.ErrOffline, re.Message)
	}
	return oid, found, err
}

const rejectedHelp = "リモートのブランチに手元にないコミットがあります。他の人のコミットなら取り込んでから、自分で rebase したなら手で `git push --force-with-lease` してから、もう一度承認してください"

// Push sends the approved commit (design.md 7.3 の 5): nothing when the remote branch is
// at it already; else a push, never forced; then the remote branch is read again, and the
// local branch set to track it.
func (s *Sender) Push(ctx context.Context, p outbox.PushPayload) outbox.Report {
	oid, found, err := s.repo.LsRemote(ctx, p.PushURL, p.Branch)
	if err != nil {
		return gitReport(err)
	}
	if !found || oid != p.OID {
		// What runs on push is read again right before it (after the remote's round trip):
		// a hook or setting slipped in since the use case checked it stops the push.
		pins, r, moved := s.runsMoved(ctx, p)
		if moved {
			return r
		}
		if err := s.repo.Push(ctx, p.PushURL, p.OID, p.Branch, pins...); err != nil {
			var pe *gitrepo.PushError
			if errors.As(err, &pe) && pe.Rejected {
				return outbox.Report{Outcome: outbox.Refused, Message: clip(rejectedHelp + " (" + pe.Message + ")")}
			}
			return gitReport(err)
		}
		oid, found, err = s.repo.LsRemote(ctx, p.PushURL, p.Branch)
		if err != nil {
			return gitReport(err)
		}
		if !found || oid != p.OID {
			return outbox.Report{Outcome: outbox.Retryable, Message: "push したのに、リモートのブランチが承認したコミットになっていません"}
		}
	}
	r := outbox.Report{Outcome: outbox.Sent}
	if p.Remote != "" {
		// update-ref runs the reference-transaction hook: the same check first.
		if pins, _, moved := s.runsMoved(ctx, p); moved {
			r.Result.Warning = "push のときに動くものが変わったので、手元のブランチの upstream は設定しませんでした"
		} else if err := s.repo.SetUpstream(ctx, p.Remote, p.Branch, p.OID, pins...); err != nil {
			r.Result.Warning = clip("手元のブランチの upstream を設定できませんでした: " + err.Error())
		}
	}
	return r
}

// runsMoved reports whether what runs on push differs from what p's approval saw (held).
// When it does not, pins are the approved settings of one value, to give git with -c so
// that one written to the repository from now on does not win (design.md 7.5).
func (s *Sender) runsMoved(ctx context.Context, p outbox.PushPayload) ([]string, outbox.Report, bool) {
	runs, err := s.repo.PushRuns(ctx, p.Remote)
	if err != nil {
		return nil, outbox.Report{Outcome: outbox.Moved, Message: clip("push のときに動くものを読めません: " + err.Error())}, true
	}
	if outbox.PushRunsDigest(runs) != p.PushRuns {
		return nil, outbox.Report{Outcome: outbox.Moved, Message: "承認したあとに内容が変わりました: push のときに動くもの"}, true
	}
	pins, err := s.repo.PushPins(ctx, runs)
	if err != nil {
		return nil, outbox.Report{Outcome: outbox.Moved, Message: clip("push のときに動くものを読めません: " + err.Error())}, true
	}
	return pins, outbox.Report{}, false
}

// gitReport is a failure of git as an outcome: not reaching the remote is not counted; a
// remote that is not the repository's (rewritten since) is refused.
func gitReport(err error) outbox.Report {
	var re *gitrepo.RemoteError
	var pe *gitrepo.PushError
	switch {
	case errors.As(err, &re) && re.NotReached, errors.As(err, &pe) && pe.NotReached:
		return outbox.Report{Outcome: outbox.NotSent, Message: clip("リモートにつながりません: " + err.Error())}
	case errors.Is(err, gitrepo.ErrNotTheRepository), errors.Is(err, gitrepo.ErrInvalid):
		return outbox.Report{Outcome: outbox.Refused, Message: clip(err.Error())}
	}
	return outbox.Report{Outcome: outbox.Retryable, Message: clip(err.Error())}
}

// Create makes the pull request of create operation o (design.md 7.3 の 6): when the remote
// branch is still the approved commit, with o's marker at the end of the body. tokens are
// the markers of every create of the change (discarded ones too): a pull request GitHub
// says already exists is looked for among them.
func (s *Sender) Create(ctx context.Context, o outbox.Op, tokens []string) outbox.Report {
	c := o.Create
	if c == nil {
		return outbox.Report{Outcome: outbox.Refused, Message: "PR の作成の中身がありません"}
	}
	url := c.PushURL
	if url == "" {
		return outbox.Report{Outcome: outbox.Refused, Message: "push 先が分かりません"}
	}
	oid, found, err := s.repo.LsRemote(ctx, url, c.Head)
	if err != nil {
		return gitReport(err)
	}
	if !found || oid != c.HeadOID {
		return outbox.Report{Outcome: outbox.Moved, Message: "push のあとにブランチが進みました (リモートは " + outbox.Short(oid) + ")"}
	}
	gh, err := s.gh(ctx)
	if err != nil {
		return clientReport(err)
	}
	made, err := gh.CreatePullRequest(ctx, github.NewPullRequest{Owner: c.Owner, Name: c.Name, RepositoryID: c.RepoID,
		Base: c.Base, Head: c.Head, Title: c.Title, Body: outbox.WithMarker(outbox.WithTaskLink(c.Body, c.TaskLink), o.Marker), Draft: c.Draft})
	if err == nil {
		s.saw(made.Date)
		return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{Number: made.Number, NodeID: made.ID, URL: made.URL}}
	}
	s.forget(err)
	switch {
	case github.IsDraftUnsupported(err):
		return outbox.Report{Outcome: outbox.Refused, Message: "このリポジトリでは draft の PR を作れません。draft を外して承認し直してください"}
	case github.IsPullRequestExists(err):
		f := s.Find(ctx, o, tokens, time.Time{})
		switch {
		case f.Found != nil:
			return outbox.Report{Outcome: outbox.Sent, Result: *f.Found, Found: true}
		case f.Other > 0:
			return outbox.Report{Outcome: outbox.Refused, Message: fmt.Sprintf("既に PR #%d があります", f.Other)}
		}
		return outbox.Report{Outcome: outbox.Refused, Message: clip("GitHub に断られました: " + err.Error())}
	}
	switch github.DeliveryOf(err) {
	case github.NotReached:
		return outbox.Report{Outcome: outbox.NotSent, Message: clip("GitHub につながりません: " + err.Error())}
	case github.Unknown:
		return outbox.Report{Outcome: outbox.Unsure, Message: "送れたか分からないので確かめています"}
	}
	return outbox.Report{Outcome: outbox.Refused, Message: clip("GitHub に断られました: " + err.Error())}
}

// clientReport is a failure to get a client (gh) as an outcome: nothing was sent.
func clientReport(err error) outbox.Report {
	return outbox.Report{Outcome: outbox.NotSent, Message: clip(err.Error())}
}

// Find looks for the pull request a create of the change made (design.md 7.3 の 7): from
// o's head into its base, made by the approval's viewer, whose body ends with the marker of
// one of tokens. firstSent is when o was first sent (zero: not known), to tell that a
// look that did not read every pull request still read all those made since.
func (s *Sender) Find(ctx context.Context, o outbox.Op, tokens []string, firstSent time.Time) outbox.Lookup {
	c := o.Create
	gh, err := s.gh(ctx)
	if err != nil {
		r := clientReport(err)
		return outbox.Lookup{Failed: &r}
	}
	got, err := gh.FindPullRequests(ctx, c.Owner, c.Name, c.Head, c.Base)
	if err != nil {
		s.forget(err)
		r := outbox.Report{Outcome: outbox.Retryable, Message: clip("PR を探せませんでした: " + err.Error())}
		if github.DeliveryOf(err) == github.NotReached {
			r.Outcome = outbox.NotSent
		}
		return outbox.Lookup{Failed: &r}
	}
	s.saw(got.Date)
	if c.RepoID != "" && got.RepositoryID != c.RepoID {
		return outbox.Lookup{Moved: true}
	}
	ours := map[string]bool{}
	for _, t := range tokens {
		ours[t] = true
	}
	var out outbox.Lookup
	var mine []github.PullRequest
	for _, pr := range got.Pulls {
		tok, marked := outbox.MarkerAtEnd(pr.Body)
		if marked && ours[tok] && pr.AuthorID != "" && pr.AuthorID == o.Viewer.ID {
			mine = append(mine, pr)
			continue
		}
		if pr.State == "OPEN" && out.Other == 0 {
			out.Other = pr.Number
		}
	}
	if len(mine) > 0 {
		first := mine[0] // the oldest: the pulls come oldest first
		res := &outbox.Result{Number: first.Number, NodeID: first.ID, URL: first.URL}
		if len(mine) > 1 {
			nums := make([]string, 0, len(mine))
			for _, pr := range mine {
				nums = append(nums, fmt.Sprintf("#%d", pr.Number))
			}
			res.Warning = clip("yugao の作った PR が 2 つ以上あります (" + strings.Join(nums, ", ") + ")。いちばん古い #" +
				fmt.Sprint(first.Number) + " に結びました")
		}
		out.Found = res
		return out
	}
	out.Complete = got.Complete
	if !got.Complete && !firstSent.IsZero() && !got.Oldest.IsZero() && got.Oldest.Before(firstSent.Add(-time.Minute)) {
		// The oldest one read (of the head's name, from forks too) is older than the first
		// send: everything made since was read.
		out.Complete = true
	}
	return out
}

// clip is s terminal-safe, on one line, at most 200 characters.
func clip(s string) string {
	s = strings.Join(strings.Fields(termsafe.String(s)), " ")
	if utf8.RuneCountInString(s) <= outbox.MaxMessage {
		return s
	}
	return string([]rune(s)[:outbox.MaxMessage-1]) + "…"
}

package ghsync

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strings"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// The other people's open pull requests of the cross-repo view's registered repositories
// (openspec/changes/archive/2026-12-05-cross-repo-view design.md 6 章): read only, with queries, checked for
// their form, and kept in memory only.

// The bounds of a reading (6.4).
const (
	maxOthers     = 500 // pull requests in one reading
	maxMine       = 100 // viewer's own pull requests in one reading
	maxOtherTitle = 256
)

var teamSlug = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]{1,100}$`)

// viewerLogin is the account of c's token, asked once and kept with c (#229).
func (i *Importer) viewerLogin(ctx context.Context, c *github.Client) (string, review.GitHubRate, error) {
	if v := i.acct.viewerOf(c); v.Login != "" {
		return v.Login, review.GitHubRate{}, nil
	}
	if err := i.queryOK(ctx); err != nil {
		return "", review.GitHubRate{}, err
	}
	got, rate, err := c.Viewer(ctx)
	if err != nil {
		return "", rateOf(rate), i.failed(err)
	}
	i.acct.setViewer(c, outbox.Viewer{ID: got.ID, Login: got.Login})
	return got.Login, rateOf(rate), nil
}

func rateOf(r github.RateLimit) review.GitHubRate {
	return review.GitHubRate{Limit: r.Limit, Remaining: r.Remaining, ResetAt: r.ResetAt, Known: r.Known}
}

// newer is the rate of the later reading: b when it is known.
func newer(a, b review.GitHubRate) review.GitHubRate {
	if b.Known {
		return b
	}
	return a
}

// prKey is a pull request of a registered repository.
type prKey struct {
	repo   string // the registered owner/name
	number int
}

// OthersPRs reads the other people's open pull requests of repos (registered owner/name,
// of their form) and sorts them by how the viewer was asked to review them (6.1): the
// repositories ten to a query, the searches of the review requests one query per owner
// (with the viewer's organization teams when withOrg is true; tried once more without org
// only on a whole-query INSUFFICIENT_SCOPES or FORBIDDEN). A repository whose answer is
// null, or whose name is not the registered one, fails alone; a search that fails leaves
// the requests to the repositories' lists, marked as not told. A rate limit stops the
// reading (*review.RateLimitedError).
func (i *Importer) OthersPRs(ctx context.Context, repos []string, withOrg bool) (review.OthersRead, review.GitHubRate, error) {
	rd := newOthersReading(othersQueryOf(repos))
	c, err := i.gh(ctx)
	if err != nil {
		return rd.out, rd.rate, err
	}
	viewer, r, err := i.viewerLogin(ctx, c)
	rd.rate = newer(rd.rate, r)
	if r.Known {
		rd.out.Spent++ // the viewer's query (a kept login asks nothing)
	}
	if err != nil {
		return rd.out, rd.rate, err
	}
	rd.viewer = viewer
	if github.ValidLogin(viewer) {
		rd.out.Viewer = viewer // openspec/changes/archive/2026-12-10-cross-organize/design-read.md 3 章
	}
	if err := i.readLists(ctx, c, rd); err != nil {
		return rd.out, rd.rate, err
	}
	if err := i.readSearches(ctx, c, rd, withOrg); err != nil {
		return rd.out, rd.rate, err
	}
	rd.finish()
	return rd.out, rd.rate, nil
}

// othersQuery is what OthersPRs asks GitHub of: the registered repositories, once each
// (case aside), and their owners in the order first registered.
type othersQuery struct {
	registered map[string]string // lower case → as registered
	names      []github.RepoName
	owners     []string // as registered first
}

// othersQueryOf is the query of repos (owner/name; one not of that form is left out).
func othersQueryOf(repos []string) othersQuery {
	q := othersQuery{registered: map[string]string{}}
	owners := map[string]string{} // lower case → as registered first
	for _, repo := range repos {
		owner, name, ok := strings.Cut(repo, "/")
		k := strings.ToLower(repo)
		if !ok || q.registered[k] != "" {
			continue
		}
		q.registered[k] = repo
		q.names = append(q.names, github.RepoName{Owner: owner, Name: name})
		if owners[strings.ToLower(owner)] == "" {
			owners[strings.ToLower(owner)] = owner
			q.owners = append(q.owners, owner)
		}
	}
	return q
}

// othersReading is a reading of OthersPRs as it goes: what the pages gave so far, and the
// result (out) filled in as they come and finished by finish.
type othersReading struct {
	q      othersQuery
	viewer string
	out    review.OthersRead
	rate   review.GitHubRate

	// The repositories' lists.
	listed    map[prKey]review.OtherPR
	order     []prKey
	userAsked map[prKey]bool // the viewer among the requests of the lists
	teamAsked map[prKey]bool
	mine      map[prKey]review.MinePR
	mineSeen  map[prKey]bool

	// The searches of the review requests.
	direct     map[prKey]review.OtherPR
	anyAsked   map[prKey]review.OtherPR
	directOK   bool
	anyOK      bool
	ownerTeams map[string]map[string]bool // lower-case owner → the viewer's teams (lower case)
	ownerKnown map[string]bool
	orgRefused bool
}

func newOthersReading(q othersQuery) *othersReading {
	return &othersReading{q: q,
		out:    review.OthersRead{RepoErrs: map[string]string{}, RepoMore: map[string]int{}},
		listed: map[prKey]review.OtherPR{}, userAsked: map[prKey]bool{}, teamAsked: map[prKey]bool{},
		mine: map[prKey]review.MinePR{}, mineSeen: map[prKey]bool{},
		direct: map[prKey]review.OtherPR{}, anyAsked: map[prKey]review.OtherPR{}, directOK: true, anyOK: true,
		ownerTeams: map[string]map[string]bool{}, ownerKnown: map[string]bool{}}
}

// stops reports whether err (as i.failed made it) ends the reading: a rate limit, or ctx
// done.
func stops(ctx context.Context, err error) bool {
	var rl *review.RateLimitedError
	return errors.As(err, &rl) || ctx.Err() != nil
}

// readLists reads the repositories' lists, ten to a query. A query that fails marks its
// repositories unread, unless it stops the reading.
func (i *Importer) readLists(ctx context.Context, c *github.Client, rd *othersReading) error {
	names := rd.q.names
	for start := 0; start < len(names); start += github.MaxRepoBatch {
		batch := names[start:min(start+github.MaxRepoBatch, len(names))]
		if err := i.queryOK(ctx); err != nil {
			return err
		}
		got, err := c.OpenPullsOf(ctx, batch)
		rd.rate = newer(rd.rate, rateOf(got.Rate))
		rd.out.Spent += github.Cost(got.Rate)
		if err != nil {
			err = i.failed(err)
			if stops(ctx, err) {
				return err
			}
			for _, n := range batch {
				rd.out.RepoErrs[n.Owner+"/"+n.Name] = tRepoUnread.F(i18n.Default(), termsafe.ErrorText(err).Clip(200))
			}
			continue
		}
		rd.takeLists(batch, got)
	}
	return nil
}

// readSearches reads the review requests, one search per owner (with the viewer's
// organization teams when withOrg; once refused, the rest without). A search that fails
// leaves its parts not told, unless it stops the reading.
func (i *Importer) readSearches(ctx context.Context, c *github.Client, rd *othersReading, withOrg bool) error {
	viewer := rd.viewer
	canOrg := withOrg && github.ValidLogin(viewer) && !strings.HasSuffix(viewer, "[bot]")
	for _, owner := range rd.q.owners {
		useOrg := canOrg && !rd.orgRefused
		if err := i.queryOK(ctx); err != nil {
			return err
		}
		d, a, m, org, r, err := c.ReviewSearch(ctx, owner, viewer, useOrg)
		rd.rate = newer(rd.rate, rateOf(r))
		rd.out.Spent += github.Cost(r)
		if err != nil && useOrg && isOrgRefusal(err) {
			rd.orgRefused = true
			useOrg = false
			if qerr := i.queryOK(ctx); qerr != nil {
				return qerr
			}
			d, a, m, org, r, err = c.ReviewSearch(ctx, owner, viewer, false)
			rd.rate = newer(rd.rate, rateOf(r))
			rd.out.Spent += github.Cost(r)
		}
		if err != nil {
			err = i.failed(err)
			if stops(ctx, err) {
				return err
			}
			why := termsafe.ErrorText(err).Clip(200).String()
			d, a, m = github.SearchResult{Err: why}, github.SearchResult{Err: why}, github.SearchResult{Err: why}
		} else if useOrg && a.Err == "" {
			rd.takeOrg(owner, org)
		}
		rd.takeSearch(d, rd.direct, &rd.directOK, &rd.out.DirectErr, &rd.out.DirectScopes, &rd.out.DirectMore)
		rd.takeSearch(a, rd.anyAsked, &rd.anyOK, &rd.out.TeamErr, &rd.out.TeamScopes, &rd.out.TeamMore)
		rd.takeMineSearch(m)
		lo := strings.ToLower(owner)
		if d.Err != "" || a.Err != "" || d.Count > len(d.Pulls) || a.Count > len(a.Pulls) {
			if rd.out.SearchPartial == nil {
				rd.out.SearchPartial = map[string]bool{}
			}
			rd.out.SearchPartial[lo] = true
		}
		if m.Err != "" || m.Count > len(m.Pulls) {
			if rd.out.MinePartialOf == nil {
				rd.out.MinePartialOf = map[string]bool{}
			}
			rd.out.MinePartialOf[lo] = true
		}
	}
	return nil
}

// addMine keeps p of repo as one of the viewer's own pull requests (once; a fork's only
// counted), when the viewer wrote it and its branches are of their form.
func (rd *othersReading) addMine(repo string, p github.OtherPull) {
	viewer := rd.viewer
	if viewer == "" || p.Author == nil || !strings.EqualFold(p.Author.Login, viewer) {
		return
	}
	if p.Number < 1 || p.Number > 1<<31-1 {
		return
	}
	k := prKey{repo, p.Number}
	if rd.mineSeen[k] {
		// The repository's list has no counts: the search's (read after it) are kept.
		if m, ok := rd.mine[k]; ok {
			m.Reviews, m.Comments = max(m.Reviews, p.Reviews), max(m.Comments, p.Comments)
			rd.mine[k] = m
		}
		return
	}
	rd.mineSeen[k] = true
	if p.IsCrossRepository {
		if rd.out.MineFork == nil {
			rd.out.MineFork = map[string]int{}
		}
		rd.out.MineFork[repo]++
		return
	}
	if !github.ValidRef(p.HeadRefName) || !github.ValidRef(p.BaseRefName) || p.HeadRefName == p.BaseRefName {
		return
	}
	rd.mine[k] = review.MinePR{
		Repo:      repo,
		Number:    p.Number,
		Title:     cleanTitle(p.Title),
		Head:      termsafe.Visible(p.HeadRefName),
		Base:      termsafe.Visible(p.BaseRefName),
		Draft:     p.IsDraft,
		UpdatedAt: p.UpdatedAt,
		Reviews:   p.Reviews,
		Comments:  p.Comments,
		HeadOID:   oidOf(p.HeadRefOID),
		Stack:     stackOf(p.Stack),
	}
}

// stackOf is GitHub's stack s checked: none when its numbers are not of their form
// (openspec/changes/archive/2026-12-25-stacked-prs design.md 6.1). Only the numbers are taken.
func stackOf(s github.PullStack) review.StackRef {
	return review.StackRefOf(s.Number, s.Position, s.Size)
}

// oidOf is s when it is a commit's id, else "".
func oidOf(s string) string {
	if review.ValidOID(s) {
		return s
	}
	return ""
}

// takeLists copies the lists got of the repositories batch: a repository whose answer is
// null, or whose name is not the registered one, fails alone.
func (rd *othersReading) takeLists(batch []github.RepoName, got github.RepoBatch) {
	viewer := rd.viewer
	for j, n := range batch {
		repo := n.Owner + "/" + n.Name
		rp := got.Repos[j]
		if rp == nil {
			rd.out.RepoErrs[repo] = tRepoUnread.F(i18n.Default(), textfit.Clip(termsafe.String(got.Errs[j]), 200))
			continue
		}
		if !strings.EqualFold(rp.NameWithOwner, repo) {
			rd.out.RepoErrs[repo] = say(tRepoRenamed)
			continue
		}
		if rp.Total > len(rp.Pulls) {
			rd.out.RepoMore[repo] = rp.Total - len(rp.Pulls)
		}
		for _, p := range rp.Pulls {
			if viewer != "" && p.Author != nil && strings.EqualFold(p.Author.Login, viewer) {
				rd.addMine(repo, p)
				continue
			}
			pr, ok := otherOf(repo, p)
			if !ok || strings.EqualFold(pr.Author, viewer) {
				continue
			}
			k := prKey{repo, pr.Number}
			if _, dup := rd.listed[k]; dup {
				continue
			}
			for _, rq := range p.Requests {
				switch rq.Typename {
				case "User":
					if strings.EqualFold(rq.Login, viewer) {
						rd.userAsked[k] = true
					}
				case "Team":
					rd.teamAsked[k] = true
				}
			}
			rd.listed[k] = pr
			rd.order = append(rd.order, k)
		}
	}
}

// takeOrg keeps the viewer's teams of owner's organization as the search found them (none
// when owner is not an organization).
func (rd *othersReading) takeOrg(owner string, org github.OrgResult) {
	lo := strings.ToLower(owner)
	switch {
	case org.Found:
		teams := map[string]bool{}
		for k, slug := range org.Teams {
			if k >= github.SearchFirst {
				break
			}
			if teamSlug.MatchString(slug) {
				teams[strings.ToLower(slug)] = true
			}
		}
		rd.ownerTeams[lo] = teams
		rd.ownerKnown[lo] = true
	case org.ErrType == "NOT_FOUND":
		rd.ownerTeams[lo] = map[string]bool{}
		rd.ownerKnown[lo] = true
	}
}

// takeSearch copies the pull requests of one search into into (of the registered
// repositories only); a search that failed sets ok false and its first error.
func (rd *othersReading) takeSearch(s github.SearchResult, into map[prKey]review.OtherPR, ok *bool, errText *string, scopes *bool, more *int) {
	if s.Err != "" {
		*ok = false
		if *errText == "" {
			*errText = textfit.Clip(termsafe.String(s.Err), 200)
			if s.Scopes {
				*errText = say(tScopesNote)
				*scopes = true
			}
		}
		return
	}
	for _, p := range s.Pulls {
		repo := rd.q.registered[strings.ToLower(p.Repo)]
		if repo == "" {
			continue // not a registered repository
		}
		pr, ok := otherOf(repo, p)
		if !ok || strings.EqualFold(pr.Author, rd.viewer) {
			continue
		}
		into[prKey{repo, pr.Number}] = pr
	}
	if s.Count > len(s.Pulls) {
		*more += s.Count - len(s.Pulls)
	}
}

// takeMineSearch copies the search of the viewer's own pull requests.
func (rd *othersReading) takeMineSearch(m github.SearchResult) {
	if m.Err != "" {
		if rd.out.MineErr == "" {
			rd.out.MineErr = textfit.Clip(termsafe.String(m.Err), 200)
		}
		return
	}
	for _, p := range m.Pulls {
		repo := rd.q.registered[strings.ToLower(p.Repo)]
		if repo == "" {
			continue
		}
		rd.addMine(repo, p)
	}
	if m.Count > len(m.Pulls) {
		rd.out.MinePartial = true
	}
}

// finish sorts what was read into out (6.1): asked of the viewer, of a team, of neither,
// each newest first, at most maxOthers; and the viewer's own, at most maxMine.
func (rd *othersReading) finish() {
	out := &rd.out
	if !rd.anyOK && out.TeamErr == "" {
		out.TeamErr = say(tSearchFailed)
	}
	teamUnsure := !rd.anyOK || out.TeamMore > 0

	fill := func(k prKey, pr review.OtherPR) review.OtherPR {
		if l, ok := rd.listed[k]; ok {
			pr.Teams = l.Teams
		} else if a, ok := rd.anyAsked[k]; ok && len(pr.Teams) == 0 {
			pr.Teams = a.Teams
		}
		return pr
	}
	var first, second, third []review.OtherPR
	seen := map[prKey]bool{}
	if rd.directOK {
		for k, pr := range rd.direct {
			pr = fill(k, pr)
			pr.Ask = review.AskDirect
			first = append(first, pr)
			seen[k] = true
		}
	} else {
		for _, k := range rd.order {
			if rd.userAsked[k] {
				pr := rd.listed[k]
				pr.Ask = review.AskDirect
				first = append(first, pr)
				seen[k] = true
			}
		}
	}
	if rd.anyOK {
		for k, pr := range rd.anyAsked {
			if seen[k] {
				continue
			}
			pr = fill(k, pr)
			pr.Ask = review.AskTeam
			second = append(second, pr)
			seen[k] = true
		}
	}
	for _, k := range rd.order {
		if seen[k] {
			continue
		}
		pr := rd.listed[k]
		pr.Ask = review.AskNone
		pr.TeamUnsure = teamUnsure && rd.teamAsked[k]
		third = append(third, pr)
	}
	// Empty org teams alongside a team-asked PR (e.g. a fine-grained token): unknown.
	for _, pr := range second {
		lo := ownerOfRepo(pr.Repo)
		if len(rd.ownerTeams[lo]) == 0 {
			rd.ownerKnown[lo] = false
		}
	}
	attachTeams := func(pr *review.OtherPR) {
		lo := ownerOfRepo(pr.Repo)
		if !rd.ownerKnown[lo] {
			return
		}
		pr.TeamsKnown = true
		vt := rd.ownerTeams[lo]
		seenTeam := map[string]bool{}
		for _, t := range pr.Teams {
			lt := strings.ToLower(t)
			if vt[lt] && !seenTeam[lt] {
				seenTeam[lt] = true
				pr.ViewerTeams = append(pr.ViewerTeams, t)
			}
		}
	}
	out.OrgRefused = rd.orgRefused
	if len(rd.q.owners) > 0 {
		out.TeamsKnown = true
		for _, owner := range rd.q.owners {
			if !rd.ownerKnown[strings.ToLower(owner)] {
				out.TeamsKnown = false
				break
			}
		}
	}
	for _, part := range [][]review.OtherPR{first, second, third} {
		for idx := range part {
			attachTeams(&part[idx])
		}
		sort.SliceStable(part, func(a, b int) bool {
			if !part[a].UpdatedAt.Equal(part[b].UpdatedAt) {
				return part[a].UpdatedAt.After(part[b].UpdatedAt)
			}
			if part[a].Repo != part[b].Repo {
				return part[a].Repo < part[b].Repo
			}
			return part[a].Number > part[b].Number
		})
		for _, pr := range part {
			if len(out.PRs) >= maxOthers {
				out.PRsCut = true
				break
			}
			out.PRs = append(out.PRs, pr)
		}
	}
	if len(rd.mine) > 0 {
		mineList := make([]review.MinePR, 0, len(rd.mine))
		for _, pr := range rd.mine {
			mineList = append(mineList, pr)
		}
		sort.SliceStable(mineList, func(a, b int) bool {
			if !mineList[a].UpdatedAt.Equal(mineList[b].UpdatedAt) {
				return mineList[a].UpdatedAt.After(mineList[b].UpdatedAt)
			}
			if mineList[a].Repo != mineList[b].Repo {
				return mineList[a].Repo < mineList[b].Repo
			}
			return mineList[a].Number > mineList[b].Number
		})
		if len(mineList) > maxMine {
			mineList = mineList[:maxMine]
			out.MinePartial, out.MineCut = true, true
		}
		out.Mine = mineList
	}
}

func ownerOfRepo(repo string) string {
	owner, _, _ := strings.Cut(repo, "/")
	return strings.ToLower(owner)
}

func isOrgRefusal(err error) bool {
	var ae *github.APIError
	if !errors.As(err, &ae) {
		return false
	}
	return ae.Refused && ae.Status < 500 && (ae.Type == "INSUFFICIENT_SCOPES" || ae.Type == "FORBIDDEN")
}

func cleanTitle(s string) string {
	return textfit.Clip(strings.Join(strings.Fields(termsafe.Visible(termsafe.String(s))), " "), maxOtherTitle)
}

// otherOf is p of the registered repository repo, checked (6.4): false when its number
// is not one; a login or team not of its form is "?"; the title made safe and cut.
func otherOf(repo string, p github.OtherPull) (review.OtherPR, bool) {
	if p.Number < 1 || p.Number > 1<<31-1 {
		return review.OtherPR{}, false
	}
	pr := review.OtherPR{Repo: repo, Number: p.Number, Draft: p.IsDraft, UpdatedAt: p.UpdatedAt,
		Title: cleanTitle(p.Title), Author: "?",
		Fork: p.IsCrossRepository, HeadOID: oidOf(p.HeadRefOID), Stack: stackOf(p.Stack)}
	// The branches join it to a stack only: one not of a branch's form joins nothing.
	if github.ValidRef(p.HeadRefName) && review.ValidRef(p.HeadRefName) && github.ValidRef(p.BaseRefName) && review.ValidRef(p.BaseRefName) {
		pr.Head, pr.Base = p.HeadRefName, p.BaseRefName
	}
	if p.Author != nil && github.ValidLogin(p.Author.Login) {
		pr.Author = p.Author.Login
	}
	for _, rq := range p.Requests {
		if rq.Typename != "Team" {
			continue
		}
		slug := "?"
		if teamSlug.MatchString(rq.Slug) {
			slug = rq.Slug
		}
		pr.Teams = append(pr.Teams, slug)
	}
	return pr, true
}

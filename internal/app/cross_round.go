package app

import (
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// The round of the others' pull requests (openspec/changes/archive/2026-12-14-ghq-anywhere/design.md 7 章): a
// reading reads at most othersRound repositories (othersRound/10 queries of their lists);
// with more registered, those read longest ago (never read first) are read, and the
// others keep what their last reading gave, in memory only.
const (
	othersRound    = 100
	maxCrossOthers = 500 // pull requests given
	maxCrossMine   = 100
)

// othersPart is what a reading gave of one repository.
type othersPart struct {
	prs    []review.OtherPR
	mine   []review.MinePR
	err    string
	hasErr bool
	more   int
	fork   int
}

// round is the repositories (registered owner/name, once each) the next reading reads:
// all when they are othersRound or fewer, else the othersRound read longest ago, in the
// order registered.
func (c *Cross) round(repos []string) []string {
	if len(repos) <= othersRound {
		return repos
	}
	c.mu.Lock()
	at := make([]time.Time, len(repos))
	for i, r := range repos {
		at[i] = c.othersReadAt[strings.ToLower(r)]
	}
	c.mu.Unlock()
	idx := make([]int, len(repos))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return at[idx[a]].Before(at[idx[b]]) })
	idx = idx[:othersRound]
	slices.Sort(idx)
	out := make([]string, 0, othersRound)
	for _, i := range idx {
		out = append(out, repos[i])
	}
	return out
}

// mergeRound keeps what read (of round, read at now) gave of each repository and, when
// the round is not all of repos, gives read with what the last readings gave of the rest.
// What is kept of a repository no longer registered is dropped.
func (c *Cross) mergeRound(read review.OthersRead, round, repos []string, now time.Time) review.OthersRead {
	inRound, carried := map[string]bool{}, map[string]bool{}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, r := range round {
		k := strings.ToLower(r)
		inRound[k] = true
		p := othersPart{more: read.RepoMore[r], fork: read.MineFork[r]}
		p.err, p.hasErr = read.RepoErrs[r]
		for _, pr := range read.PRs {
			if strings.EqualFold(pr.Repo, r) {
				p.prs = append(p.prs, pr)
			}
		}
		for _, m := range read.Mine {
			if strings.EqualFold(m.Repo, r) {
				p.mine = append(p.mine, m)
			}
		}
		// A repository whose list could not be read now keeps the pull requests its last
		// reading gave (with the note of why), until it is read again.
		if old, ok := c.othersParts[k]; ok && p.hasErr && len(p.prs) == 0 && len(p.mine) == 0 {
			p.prs, p.mine = old.prs, old.mine
			carried[k] = true
		}
		c.othersParts[k], c.othersReadAt[k] = p, now
	}
	registered := map[string]bool{}
	for _, r := range repos {
		registered[strings.ToLower(r)] = true
	}
	for k := range c.othersParts {
		if !registered[k] {
			delete(c.othersParts, k)
		}
	}
	for k := range c.othersReadAt {
		if !registered[k] {
			delete(c.othersReadAt, k)
		}
	}
	if len(round) == len(repos) && len(carried) == 0 {
		return read
	}
	out := read
	out.PRs = slices.Clone(read.PRs)
	out.Mine = slices.Clone(read.Mine)
	out.RepoErrs, out.RepoMore, out.MineFork = cloneMap(read.RepoErrs), cloneMap(read.RepoMore), cloneMap(read.MineFork)
	for _, r := range repos {
		k := strings.ToLower(r)
		p, ok := c.othersParts[k]
		if carried[k] {
			out.PRs = append(out.PRs, p.prs...)
			out.Mine = append(out.Mine, p.mine...)
			continue
		}
		if inRound[k] || !ok {
			continue
		}
		out.PRs = append(out.PRs, p.prs...)
		out.Mine = append(out.Mine, p.mine...)
		if p.hasErr {
			out.RepoErrs[r] = p.err
		}
		if p.more > 0 {
			out.RepoMore[r] = p.more
		}
		if p.fork > 0 {
			out.MineFork[r] = p.fork
		}
	}
	rank := map[review.Ask]int{review.AskDirect: 0, review.AskTeam: 1, review.AskNone: 2}
	sort.SliceStable(out.PRs, func(a, b int) bool {
		pa, pb := out.PRs[a], out.PRs[b]
		if rank[pa.Ask] != rank[pb.Ask] {
			return rank[pa.Ask] < rank[pb.Ask]
		}
		if !pa.UpdatedAt.Equal(pb.UpdatedAt) {
			return pa.UpdatedAt.After(pb.UpdatedAt)
		}
		if pa.Repo != pb.Repo {
			return pa.Repo < pb.Repo
		}
		return pa.Number > pb.Number
	})
	if len(out.PRs) > maxCrossOthers {
		out.PRs = out.PRs[:maxCrossOthers]
		out.PRsCut = true
	}
	sort.SliceStable(out.Mine, func(a, b int) bool {
		ma, mb := out.Mine[a], out.Mine[b]
		if !ma.UpdatedAt.Equal(mb.UpdatedAt) {
			return ma.UpdatedAt.After(mb.UpdatedAt)
		}
		if ma.Repo != mb.Repo {
			return ma.Repo < mb.Repo
		}
		return ma.Number > mb.Number
	})
	if len(out.Mine) > maxCrossMine {
		out.Mine = out.Mine[:maxCrossMine]
		out.MinePartial, out.MineCut = true, true
	}
	return out
}

func cloneMap[V any](m map[string]V) map[string]V {
	out := make(map[string]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

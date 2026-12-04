package ghsync

import (
	"context"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// PRHead reads pull request number of owner/name again for the fast-forward's screen
// (design.md 5.7 の 1): read only.
func (s *Sender) PRHead(ctx context.Context, owner, name string, number int) (outbox.FFHead, error) {
	c, err := s.gh(ctx)
	if err != nil {
		return outbox.FFHead{}, err
	}
	h, err := c.PullRequestHead(ctx, owner, name, number)
	if err != nil {
		s.forget(err)
		return outbox.FFHead{}, loginErr(err)
	}
	out := outbox.FFHead{Open: h.State == "OPEN", HeadBranch: h.HeadBranch, HeadOID: h.HeadOID, Total: h.Total,
		Commits: make([]outbox.FFCommit, 0, len(h.Commits))}
	for _, x := range h.Commits {
		out.Commits = append(out.Commits, outbox.FFCommit{OID: x.OID, Headline: x.Headline, Author: x.Author})
	}
	return out, nil
}

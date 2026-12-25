package github

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// The making of a stack (openspec/changes/archive/2026-12-25-stacked-prs design-github.md 1.2・4.3): GraphQL has
// no mutation for it. Only internal/ghsync calls MakeStack and AddToStack (archtest). What
// came of either is not taken from its answer: the caller reads the stack (StackPulls).

// MaxStackMade is how many pull requests one call puts in a stack.
const MaxStackMade = 100

// MakeStack puts the pull requests numbers of owner/repo, from the bottom, in a new stack,
// once. The errors are restPut's. The time is GitHub's.
func (c *Client) MakeStack(ctx context.Context, owner, repo string, numbers []int) (time.Time, error) {
	return c.postStack(ctx, owner, repo, "", numbers, 2)
}

// AddToStack puts the pull requests numbers, from the one right on the stack's top now, on
// top of stack, once. The errors are restPut's.
func (c *Client) AddToStack(ctx context.Context, owner, repo string, stack int, numbers []int) (time.Time, error) {
	if stack <= 0 {
		return time.Time{}, fmt.Errorf("%w: a stack", ErrInvalid)
	}
	return c.postStack(ctx, owner, repo, "/"+strconv.Itoa(stack)+"/add", numbers, 1)
}

func (c *Client) postStack(ctx context.Context, owner, repo, rest string, numbers []int, least int) (time.Time, error) {
	if !ValidRepo(owner, repo) || len(numbers) < least || len(numbers) > MaxStackMade {
		return time.Time{}, fmt.Errorf("%w: a stack", ErrInvalid)
	}
	seen := map[int]bool{}
	for _, n := range numbers {
		if n <= 0 || seen[n] {
			return time.Time{}, fmt.Errorf("%w: a stack", ErrInvalid)
		}
		seen[n] = true
	}
	got, err := c.restPost(ctx, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/stacks"+rest, map[string]any{"pull_requests": numbers})
	return got.Date, err
}

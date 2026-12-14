package wire

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/mcpserver"
)

// Attacks on #53: a diff over the limit reaches every entry point as the same sentence.

const tooLargeSentence = "差分が大きすぎるので読みません (16 MiB・20 万行まで)。git diff で見てください"

// bigDiffRepo is a repository whose feat/x adds 200,001 lines, so its diff is over the limit.
func bigDiffRepo(t *testing.T) *Services {
	t.Helper()
	r := newBigRepo(t)
	return open(t, r)
}

func newBigRepo(t *testing.T) string {
	t.Helper()
	r, _ := setup(t)
	r.Feature("feat/big", "big.txt", strings.Repeat("x\n", 200_001))
	return r.Dir
}

func cliRunAll(t *testing.T, s *Services, args ...string) (string, error) {
	t.Helper()
	root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(cli.Commands(func(context.Context) (*cli.Services, error) {
		return &cli.Services{Review: s.Review, Query: s.Query, Close: func() error { return nil }}, nil
	})...)
	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetErr(io.Discard)
	root.SetArgs(args)
	err := root.ExecuteContext(ctx)
	return buf.String(), err
}

func TestAttackBigDiffReachesCLIAndMCP(t *testing.T) {
	t.Parallel()
	s := bigDiffRepo(t)
	c, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/big", Title: "big"})
	if err != nil {
		t.Fatalf("start_review on a big diff: %v", err)
	}

	for _, args := range [][]string{
		{"diff", string(c.ID)},
		{"diff", string(c.ID), "--json"},
		{"review", "show", string(c.ID)},
		{"review", "show", string(c.ID), "--json"},
	} {
		_, err := cliRunAll(t, s, args...)
		if err == nil || !strings.Contains(err.Error(), tooLargeSentence) {
			t.Errorf("yugao %v: err = %v, want the sentence", args, err)
		}
	}

	cs := connectMCP(t, &mcpserver.Server{Agent: s.Agent(), Version: "test"})
	for _, tool := range []string{"get_diff", "get_review"} {
		res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: tool, Arguments: map[string]any{"change": c.ID}})
		var msg string
		if err != nil {
			msg = err.Error()
		} else {
			if !res.IsError {
				t.Errorf("%s: not an error", tool)
			}
			for _, x := range res.Content {
				if tc, ok := x.(*mcpsdk.TextContent); ok {
					msg += tc.Text
				}
			}
		}
		if !strings.Contains(msg, tooLargeSentence) {
			t.Errorf("%s: message = %q, want the sentence", tool, msg)
		}
	}
}

// The sentence is the error's own, so errors.Is still sees it through the use cases.
func TestAttackBigDiffErrorIs(t *testing.T) {
	t.Parallel()
	s := bigDiffRepo(t)
	c, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/big", Title: "big"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Query.DiffRange(ctx, agent, app.DiffInput{Change: string(c.ID)})
	if err == nil || !strings.Contains(err.Error(), gitrepo.ErrDiffTooLarge.Error()) {
		t.Fatalf("err = %v", err)
	}
}

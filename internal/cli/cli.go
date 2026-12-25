// Package cli is the command line for agents and scripts (design.md 5 章; docs/cli.md):
// review, thread, diff, wait, openspec, agent (the talk and the requests), draft list,
// approval group (it groups approvals waiting, and approves none) and repos (the
// registration). Whoever runs it, it writes as agent:cli (ADR 0101): there is no
// flag, argument or environment variable that makes it write as the user, and it has no
// command to hand off, take back, resolve, close or approve.
//
// status, approval show, approval list and events have no writer: the wiring opens the
// stores for them to read only (internal/wire's status.go, approval.go, approval_list.go and
// events.go say what each may touch). The root's --lane is taken only by the commands marked
// for it; any other refuses it with exit code 2 (lane.go).
//
// --json prints the same shapes as the MCP tools of the same names (readmodel). Every
// output goes through termsafe.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/spf13/cobra"
)

// by is the CLI's writer, always.
const by = actor.AgentCLI

// Services are the use cases the commands run, and how to let go of them.
type Services struct {
	// Review and Query are the agents' side of the use cases (wire.Services.Agent, #143),
	// never the use cases whole.
	Review app.AgentReview
	Query  app.AgentQuery
	Close  func() error
}

// Opener opens the use cases of the repository the command runs in.
type Opener func(ctx context.Context) (*Services, error)

// Commands are the CLI's commands (review, thread, diff), to add to the root.
func Commands(open Opener) []*cobra.Command {
	c := &commands{open: open}
	return []*cobra.Command{c.review(), c.thread(), c.diff(), c.openspec(), c.artifact(), c.agent(), c.draft()}
}

type commands struct{ open Opener }

// run opens the services, runs fn, closes them, and words fn's error for the command line.
func (c *commands) run(cmd *cobra.Command, fn func(s *Services) error) error {
	s, err := c.open(cmd.Context())
	if err != nil {
		return err
	}
	defer s.Close()
	return flagError(fn(s))
}

// flagError words an input error with the flag or argument it is about.
func flagError(err error) error {
	var ie *app.InputError
	if !errors.As(err, &ie) {
		return err
	}
	switch ie.Field {
	case "change", "thread", "comment":
		return fmt.Errorf("<%s>: %w", ie.Field, ie.Err)
	case "reviewers": // the MCP argument's name; the flag is given once a name
		return fmt.Errorf("--reviewer: %w", ie.Err)
	case "refs": // the MCP argument's name; the flags are --set and --unset
		return fmt.Errorf("--set/--unset: %w", ie.Err)
	}
	return fmt.Errorf("--%s: %w", strings.ReplaceAll(ie.Field, "_", "-"), ie.Err)
}

// out is where a command writes, terminal-safe.
func out(cmd *cobra.Command) io.Writer { return termsafe.Writer(cmd.OutOrStdout()) }

// writeJSON writes v as indented JSON whose strings are terminal-safe (their values kept).
func writeJSON(cmd *cobra.Command, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	safe, ok := termsafe.JSON(b, "  ")
	if !ok {
		return i18n.Errorf(tJSONFailed)
	}
	w := cmd.OutOrStdout()
	if _, err := w.Write(safe); err != nil {
		return err
	}
	_, err = io.WriteString(w, "\n")
	return err
}

// maxBodyInput is the most read from --body-file (the use cases have the exact limits).
const maxBodyInput = 1 << 20

var errBodyTooLong = i18n.Errorf(tBodyTooLong)

// bodyFlags are --body and --body-file of a command.
type bodyFlags struct {
	body string
	file string
}

// add adds --body and --body-file to cmd; what names the text (e.g. "the description")
// and limit is its most, in bytes.
func (b *bodyFlags) add(cmd *cobra.Command, what i18n.Text, limit int) {
	l := helpLang()
	cmd.Flags().StringVar(&b.body, "body", "", hBody.F(l, what.In(l), limit))
	cmd.Flags().StringVar(&b.file, "body-file", "", hBodyFile.F(l, what.In(l), limit))
}

// read is the body given, and whether one was.
func (b *bodyFlags) read(cmd *cobra.Command) (string, bool, error) {
	bodySet, fileSet := cmd.Flags().Changed("body"), cmd.Flags().Changed("body-file")
	switch {
	case bodySet && fileSet:
		return "", false, i18n.Errorf(tBodyBoth)
	case bodySet:
		return b.body, true, nil
	case !fileSet:
		return "", false, nil
	}
	s, err := readTextFile(cmd, "--body-file", b.file)
	return s, err == nil, err
}

// readTextFile reads the text of flag (e.g. --body-file) from file path ("-": the standard
// input), at most maxBodyInput bytes.
func readTextFile(cmd *cobra.Command, flag, path string) (string, error) {
	var r io.Reader
	if path == "-" {
		r = cmd.InOrStdin()
	} else {
		f, err := os.Open(path)
		if err != nil {
			return "", fmt.Errorf("%s: %w", flag, err)
		}
		defer f.Close()
		r = f
	}
	data, err := io.ReadAll(io.LimitReader(r, maxBodyInput+1))
	if err != nil {
		return "", fmt.Errorf("%s: %w", flag, err)
	}
	if len(data) > maxBodyInput {
		return "", fmt.Errorf("%s: %w", flag, errBodyTooLong)
	}
	return string(data), nil
}

// argOr is args[0], or "" when there is none.
func argOr(args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	return ""
}

func turnText(l i18n.Lang, turn string) string {
	if turn == "agent" {
		return tTurnAgent.In(l)
	}
	return tTurnUser.In(l)
}

func stateText(l i18n.Lang, state string) string {
	switch state {
	case "published":
		return tStatePublished.In(l)
	case "closed":
		return tStateClosed.In(l)
	}
	return tStateOpen.In(l)
}

func threadStateText(l i18n.Lang, state string) string {
	switch state {
	case "addressed":
		return tThreadAddressed.In(l)
	case "resolved":
		return tThreadResolved.In(l)
	}
	return tThreadOpen.In(l)
}

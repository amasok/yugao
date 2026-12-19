package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The lane of an approval waiting (#221, openspec/changes/archive/2026-12-19-approval-lane design.md 3.3): one
// persistent --lane on the root, which only the commands marked with laneAnnotation take.
// Its meaning is the command's (the lane put on what it makes wait, a filter, the server's
// lane); a command not marked refuses it with exit code 2 and does nothing.

// laneAnnotation marks a command that takes --lane: LaneFlag (the flag only) or LaneEnv
// (the flag, else YUGAO_LANE).
const laneAnnotation = "yugao.lane"

// How a marked command takes its lane.
const (
	LaneFlag = "flag"
	LaneEnv  = "env"
)

// laneEnvName is the environment variable a LaneEnv command reads when --lane is not
// given (a git hook gets no flag).
const laneEnvName = "YUGAO_LANE"

var (
	tLaneBadFlag = i18n.New("--lane の形が違います: %s (英数字で始まり、英数字と - _ . の 64 字まで)",
		"--lane is not in its form: %s (a letter or digit first, then letters, digits and - _ . up to 64)")
	tLaneBadEnv = i18n.New("YUGAO_LANE の形が違います: %s (英数字で始まり、英数字と - _ . の 64 字まで)",
		"YUGAO_LANE is not in its form: %s (a letter or digit first, then letters, digits and - _ . up to 64)")
	tLaneNotHere = i18n.New("--lane はこのコマンドでは使えません", "--lane cannot be used with this command")
)

// MarkLane marks cmd as taking --lane, how being LaneFlag or LaneEnv.
func MarkLane(cmd *cobra.Command, how string) *cobra.Command {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[laneAnnotation] = how
	return cmd
}

type laneKey struct{}

// AddLaneFlag puts the persistent --lane on root and the check that runs before every
// command (root's PersistentPreRunE; no command below has its own): a command not marked
// refuses --lane given; a marked one decides its lane (the flag, else YUGAO_LANE of e for a
// LaneEnv command; one not of its form is refused) and keeps it for LaneOf. A command that
// does not read YUGAO_LANE never looks at it. Every refusal is exit code 2, before the
// command does anything.
func AddLaneFlag(root *cobra.Command, e env.Env) {
	root.PersistentFlags().String("lane", "", "the lane of an approval waiting, a mark to narrow the list by (a letter or digit first, then letters, digits and - _ . up to 64); only review request|describe|propose, approval group|list, mcp, tui (and yugao alone), tui open and web open take it")
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		lane, err := laneFor(cmd, e)
		if err != nil {
			if cmd.SilenceErrors {
				// A command that says its own errors (yugao tui open) would say nothing.
				fmt.Fprintln(cmd.ErrOrStderr(), termsafe.String(i18n.Message(Lang(cmd), err)))
			}
			return &ExitError{Code: 2, Err: err}
		}
		if lane != "" {
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			cmd.SetContext(context.WithValue(ctx, laneKey{}, lane))
		}
		return nil
	}
}

// laneFor is cmd's lane as AddLaneFlag decides it.
func laneFor(cmd *cobra.Command, e env.Env) (review.Lane, error) {
	how := cmd.Annotations[laneAnnotation]
	f := cmd.Flags().Lookup("lane")
	given := f != nil && f.Changed
	if how == "" {
		if given {
			return "", i18n.Errorf(tLaneNotHere)
		}
		return "", nil
	}
	if given {
		v := f.Value.String()
		if v == "" {
			return "", nil // --lane "": no lane (YUGAO_LANE not read either)
		}
		if !review.ValidLane(v) {
			return "", i18n.Errorf(tLaneBadFlag, termsafe.Clip(v, 80))
		}
		return review.Lane(v), nil
	}
	if how != LaneEnv || e == nil {
		return "", nil
	}
	v := env.Get(e, laneEnvName)
	if v == "" {
		return "", nil
	}
	if !review.ValidLane(v) {
		return "", i18n.Errorf(tLaneBadEnv, termsafe.Clip(v, 80))
	}
	return review.Lane(v), nil
}

// LaneOf is the lane AddLaneFlag decided for cmd ("" for none).
func LaneOf(cmd *cobra.Command) review.Lane {
	if cmd == nil || cmd.Context() == nil {
		return ""
	}
	l, _ := cmd.Context().Value(laneKey{}).(review.Lane)
	return l
}

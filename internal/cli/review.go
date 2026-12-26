package cli

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/spf13/cobra"
)

func nextAction(s readmodel.ChangeSummary) string {
	return readmodel.NextActionOfCLI(s)
}

// waitNextAction is the CLI's next action after a wait of an open change, by how it ended
// (the result's next_action names the MCP tools).
func waitNextAction(status string) string {
	switch status {
	case readmodel.WaitPublished:
		return readmodel.NextActionCLI(review.StatePublished, review.TurnUser, "")
	case readmodel.WaitClosed:
		return readmodel.NextActionCLI(review.StateClosed, review.TurnUser, "")
	case readmodel.WaitYourTurn:
		return readmodel.NextActionCLI(review.StateOpen, review.TurnAgent, "")
	}
	return readmodel.NextActionCLI(review.StateOpen, review.TurnUser, "")
}

// waitNextActionOf is the CLI's next action after the wait res, by the change's state when
// it ended.
func waitNextActionOf(res readmodel.WaitResult) string {
	if res.Status == readmodel.WaitRequest {
		return tWaitRequestNext.In(i18n.Default())
	}
	if res.External && res.ChangeState != string(review.StateClosed) {
		return readmodel.NextActionOfCLI(readmodel.ChangeSummary{Role: string(review.RoleTheirs), State: res.ChangeState, Turn: res.Turn})
	}
	if res.ChangeState == "" || res.ChangeState == string(review.StateOpen) {
		return waitNextAction(res.Status)
	}
	return readmodel.NextActionCLI(review.State(res.ChangeState), review.Turn(res.Turn), res.ClosedBy)
}

func (c *commands) review() *cobra.Command {
	cmd := hReview.set(&cobra.Command{
		Use: "review",
		Example: `  yugao review start --title "Retry the upload" --json
  yugao review wait --json
  yugao review request --message "Fixed both threads" --json`,
	})
	cmd.AddCommand(c.reviewStart(), c.reviewList(), c.reviewShow(), c.reviewDescribe(), c.reviewRequest(), c.reviewWait(),
		c.reviewReviewers(), c.reviewPropose(), c.reviewAsk(), c.reviewRefs(), c.reviewRestack(), c.reviewBase())
	return cmd
}

// The words of review refs (#216, openspec/changes/archive/2026-12-18-change-refs design.md 7.2). None quotes
// a value given, nor a key whose form is not checked yet.
var (
	tRefsSaved      = i18n.New("参照を保存しました: %s", "the references are saved: %s")
	tRefsLine       = i18n.New("  %s=%s", "  %s=%s")
	tRefsCleared    = i18n.New("  %s (ユーザーが空にしています)", "  %s (cleared by the user)")
	tRefsNone       = i18n.New("  (参照はありません)", "  (no references)")
	tRefsNoEdit     = i18n.New("--set <キー>=<値> か --unset <キー> を指定してください", "give --set <key>=<value> or --unset <key>")
	tRefsNoEqual    = i18n.New("--set は <キー>=<値> の形です", "--set takes <key>=<value>")
	tRefsEmptyKey   = i18n.New("キーが空です", "a key is empty")
	tRefsEmptyValue = i18n.New("--set の値が空です。外すときは --unset <キー> を使ってください", "a value of --set is empty; to take a key away, use --unset <key>")
	tRefsDupKey     = i18n.New("同じキーを 2 回指定しています", "a key is given twice")
)

// refsFlags are review refs' --set and --unset as the use case takes them: "" takes a key
// away (as the MCP tool's refs). Every error is a usage error, and none quotes what was
// given.
func refsFlags(sets, unsets []string) (map[string]string, error) {
	usage := func(t i18n.Text) error { return &ExitError{Code: ExitUsage, Err: i18n.Errorf(t)} }
	if len(sets) == 0 && len(unsets) == 0 {
		return nil, usage(tRefsNoEdit)
	}
	m := map[string]string{}
	put := func(k, v string) error {
		if k == "" {
			return usage(tRefsEmptyKey)
		}
		if _, ok := m[k]; ok {
			return usage(tRefsDupKey)
		}
		m[k] = v
		return nil
	}
	for _, s := range sets {
		k, v, ok := strings.Cut(s, "=")
		switch {
		case !ok:
			return nil, usage(tRefsNoEqual)
		case k != "" && v == "":
			return nil, usage(tRefsEmptyValue)
		}
		if err := put(k, v); err != nil {
			return nil, err
		}
	}
	for _, k := range unsets {
		if err := put(k, ""); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// reviewRefs puts or takes away the change's references outside (#216,
// openspec/changes/archive/2026-12-18-change-refs design.md 7.2), as agent:cli. Nothing is sent to GitHub.
func (c *commands) reviewRefs() *cobra.Command {
	var sets, unsets []string
	var asJSON bool
	cmd := hReviewRefs.set(&cobra.Command{
		Use: "refs [<change>] [--set <key>=<value>]... [--unset <key>]...",
		Example: `  yugao review refs --set prj=prj-security --set asana=https://app.asana.com/0/1/2
  yugao review refs feature/retry --unset asana --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := refsFlags(sets, unsets)
			if err != nil {
				return err
			}
			return c.run(cmd, func(s *Services) error {
				ch, err := s.Review.SetRefs(cmd.Context(), by, argOr(args), app.RefsInputOf(m))
				if err != nil {
					return err
				}
				sum, err := s.Query.Summary(cmd.Context(), by, string(ch.ID))
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, readmodel.RefsResult{Change: sum})
				}
				w, l := out(cmd), Lang(cmd)
				fmt.Fprintln(w, tRefsSaved.F(l, sum.ID))
				keys := slices.Sorted(maps.Keys(sum.RefsBy))
				if len(keys) == 0 {
					fmt.Fprintln(w, tRefsNone.In(l))
				}
				for _, k := range keys {
					if v, ok := sum.Refs[k]; ok {
						fmt.Fprintln(w, tRefsLine.F(l, k, v))
					} else {
						fmt.Fprintln(w, tRefsCleared.F(l, k))
					}
				}
				return nil
			})
		},
	})
	cmd.Flags().StringArrayVar(&sets, "set", nil, hl(hfRefsSet))
	cmd.Flags().StringArrayVar(&unsets, "unset", nil, hl(hfRefsUnset))
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}

// The words of review propose without --json (#168, openspec/changes/archive/2026-12-15-review-proposal-web-picks
// design.md 5.3).
var (
	tProposalPut        = i18n.New("レビューの案を置きました: %s (%s)", "the review's proposal is put: %s (%s)")
	tProposalPutNext    = i18n.New("ユーザーが TUI の S (送るもの) か yugao web で選んで承認すると送られます。", "It is sent when the user picks and approves it in what to send (S in the TUI) or in yugao web.")
	tProposalDiscarded  = i18n.New("レビューの案を消しました: %s", "the review's proposal is taken away: %s")
	tDiscardWithPropose = i18n.New("--discard と --event・--send-mode・--reason・--body は一緒に使えません", "--discard cannot be used with --event, --send-mode, --reason or --body")
	tProposalBody       = i18n.New("レビューの本文の案を会話のスレッドの下書きにしました (ユーザーの受け入れ待ち): %s", "the review's body is put as the conversation's draft (waiting for the user to accept it): %s")
)

// reviewPropose puts the agent's proposal of the kind and the way of sending the review of
// another person's pull request (#168, design.md 7 章): nothing is sent or asked of GitHub.
func (c *commands) reviewPropose() *cobra.Command {
	var event, sendMode, reason, body, request string
	var discard, asJSON bool
	cmd := hReviewPropose.set(&cobra.Command{
		Use:         "propose [<change>] [--event <kind>] [--send-mode <way>] [--reason R] [--body B] | --discard",
		Annotations: map[string]string{laneAnnotation: LaneEnv}, // --lane, else YUGAO_LANE (#221)
		Example: `  yugao review propose pr:42 --event REQUEST_CHANGES --send-mode pending --reason "fails on the boundary"
  yugao review propose pr:42 --discard --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if discard && (event != "" || sendMode != "" || reason != "" || body != "" || request != "") {
				return &ExitError{Code: ExitUsage, Err: i18n.Errorf(tDiscardWithPropose)}
			}
			return c.run(cmd, func(s *Services) error {
				ref := argOr(args)
				var res readmodel.ReviewProposalResult
				if discard {
					id, err := s.Review.DiscardReviewProposal(cmd.Context(), by, ref)
					if err != nil {
						return err
					}
					res = readmodel.ReviewProposalDiscarded(string(id))
				} else {
					p, err := s.Review.ProposeReview(cmd.Context(), by, LaneOf(cmd), ref,
						app.ProposeReviewInput{Event: event, SendMode: sendMode, Reason: reason, Body: body, Request: request})

					if err != nil {
						return err
					}
					if p.ProposedBy == "" { // only a body
						res = readmodel.ReviewProposalResult{ChangeID: string(p.ChangeID)}
					} else {
						res = readmodel.ReviewProposalResultOf(p)
					}
					res.BodyDrafted = body != ""
				}
				if asJSON {
					return writeJSON(cmd, res)
				}
				w, l := out(cmd), Lang(cmd)
				if res.BodyDrafted {
					fmt.Fprintln(w, tProposalBody.F(l, res.ChangeID))
					if res.Proposal == nil {
						return nil
					}
				}
				if res.Proposal == nil {
					fmt.Fprintln(w, tProposalDiscarded.F(l, res.ChangeID))
					return nil
				}
				var what []string
				for _, v := range []string{res.Proposal.Event, res.Proposal.SendMode} {
					if v != "" {
						what = append(what, v)
					}
				}
				fmt.Fprintln(w, tProposalPut.F(l, res.ChangeID, strings.Join(what, ", ")))
				fmt.Fprintln(w, tProposalPutNext.In(l))
				return nil
			})
		},
	})
	cmd.Flags().StringVar(&event, "event", "", hl(hfProposeEvent))
	cmd.Flags().StringVar(&sendMode, "send-mode", "", hl(hfProposeSendMode))
	cmd.Flags().StringVar(&reason, "reason", "", hl(hfProposeReason))
	cmd.Flags().StringVar(&request, "request", "", hl(hfProposeRequest))
	cmd.Flags().StringVar(&body, "body", "", hl(hfProposeBody))
	cmd.Flags().BoolVar(&discard, "discard", false, hl(hfProposeDiscard))
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}

// reviewReviewers puts the agent's proposals of who to ask to review on GitHub
// (openspec/changes/archive/2026-12-05-request-reviewers design.md 7 章): nothing is sent or asked of GitHub.
func (c *commands) reviewReviewers() *cobra.Command {
	var names []string
	var clear, asJSON bool
	cmd := hReviewReviewers.set(&cobra.Command{
		Use: "reviewers [<change>] (--reviewer <name>... | --clear)",
		Example: `  yugao review reviewers --reviewer octocat --reviewer my-org/backend
  yugao review reviewers chg_01JF3Q8Z5X6Y7W8V9T0S1R2P3N --clear --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			switch {
			case clear && len(names) > 0:
				return i18n.Errorf(tReviewerBoth)
			case !clear && len(names) == 0:
				return i18n.Errorf(tReviewerNone)
			}
			if names == nil {
				names = []string{}
			}
			return c.run(cmd, func(s *Services) error {
				ch, err := s.Review.ProposeReviewers(cmd.Context(), by, argOr(args), names)
				if err != nil {
					return err
				}
				d, err := s.Query.Detail(cmd.Context(), by, string(ch.ID))
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, readmodel.ProposeResult{Change: d})
				}
				w, l := out(cmd), Lang(cmd)
				if len(d.ProposedReviewers) == 0 {
					fmt.Fprintln(w, tReviewersCleared.F(l, d.ID))
					return nil
				}
				fmt.Fprintln(w, tReviewersSet.F(l, d.ID, strings.Join(d.ProposedReviewers, ", ")))
				fmt.Fprintln(w, tReviewersNotSent.In(l))
				return nil
			})
		},
	})
	cmd.Flags().StringArrayVar(&names, "reviewer", nil, hl(hfReviewersReviewer))
	cmd.Flags().BoolVar(&clear, "clear", false, hl(hfReviewersClear))
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}

func (c *commands) reviewStart() *cobra.Command {
	var in app.StartInput
	var body bodyFlags
	var asJSON bool
	cmd := hReviewStart.set(&cobra.Command{
		Use: "start --title <title> [--head <branch>] [--base <branch>] [--body B | --body-file F]",
		Example: `  yugao review start --title "Retry the upload"
  yugao review start --title "Retry the upload" --base develop --body-file notes.md --json
  git log -1 --format=%b | yugao review start --title "Retry the upload" --body-file -`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("pr") {
				// The CLI runs in the sandbox, with no way to GitHub
				// (openspec/changes/archive/2026-12-06-review-others design-theirs.md 3.3).
				return errPRFromCLI
			}
			if in.Title == "" {
				return i18n.Errorf(tTitleNeeded)
			}
			b, _, err := body.read(cmd)
			if err != nil {
				return err
			}
			in.Body = b
			return c.run(cmd, func(s *Services) error {
				ch, err := s.Review.StartReview(cmd.Context(), by, in)
				if err != nil {
					return err
				}
				sum, err := s.Query.Summary(cmd.Context(), by, string(ch.ID))
				if err != nil {
					return err
				}
				// (The review is started: what git cannot tell of the bases is no failure.)
				bases, _ := s.Query.BaseChoices(cmd.Context(), by, string(ch.ID), false)
				if asJSON {
					return writeJSON(cmd, readmodel.ChangeResult{Change: sum, NextAction: nextAction(sum), BaseCandidates: bases.Near()})
				}
				w, l := out(cmd), Lang(cmd)
				fmt.Fprintln(w, tReviewStarted.F(l, sum.ID, sum.Head, sum.Base))
				if near, ok := bases.Nearer(); ok {
					fmt.Fprintln(w, tBaseNearer.N(l, near.Commits, near.Branch, near.Commits, sum.ID))
				}
				fmt.Fprintln(w, turnText(l, sum.Turn))
				fmt.Fprintln(w, tNext.F(l, nextAction(sum)))
				return nil
			})
		},
	})
	cmd.Flags().StringVar(&in.Title, "title", "", hl(hfStartTitle))
	cmd.Flags().StringVar(&in.Head, "head", "", hl(hfStartHead))
	cmd.Flags().StringVar(&in.Base, "base", "", hl(hfStartBase))
	body.add(cmd, hbStartBody, review.MaxDescriptionBytes)
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	var pr int
	cmd.Flags().IntVar(&pr, "pr", 0, hl(hfStartPR))
	return cmd
}

var errPRFromCLI = i18n.Errorf(tPRFromCLI)

func (c *commands) reviewList() *cobra.Command {
	var asJSON bool
	cmd := hReviewList.set(&cobra.Command{
		Use: "list",
		Example: `  yugao review list
  yugao review list --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return c.run(cmd, func(s *Services) error {
				cs, err := s.Query.Changes(cmd.Context(), by)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, readmodel.ChangesResult{Changes: cs})
				}
				w, l := out(cmd), Lang(cmd)
				if len(cs) == 0 {
					fmt.Fprintln(w, tNoChanges.In(l))
				}
				for _, ch := range cs {
					fmt.Fprintln(w, tChangeLine.F(l, ch.ID, stateText(l, ch.State), turnText(l, ch.Turn), ch.Head, ch.Base, ch.Title,
						ch.Threads.Open, ch.Threads.Addressed, ch.Threads.Resolved))
				}
				return nil
			})
		},
	})
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hfListJSON))
	return cmd
}

func (c *commands) reviewShow() *cobra.Command {
	var asJSON bool
	cmd := hReviewShow.set(&cobra.Command{
		Use: "show [<change>]",
		Example: `  yugao review show
  yugao review show feature/retry --json
  yugao review show pr:123 --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				d, err := s.Query.Detail(cmd.Context(), by, argOr(args))
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, readmodel.DetailResult{Change: d, NextAction: nextAction(d.ChangeSummary)})
				}
				w, l := out(cmd), Lang(cmd)
				fmt.Fprintf(w, "%s  %s\n", d.ID, d.Title)
				fmt.Fprintln(w, tChangeHead.F(l, d.Head, d.Base, stateText(l, d.State), turnText(l, d.Turn), d.Round))
				if bm := d.BaseMoved; bm != nil {
					fmt.Fprintln(w, tChangeBaseMoved.F(l, oneLine(bm.From), oneLine(bm.To)))
				}
				if st := d.Stack; st != nil {
					fmt.Fprintln(w, stackPosition(l, st))
					if next := stackNext(l, st); next != "" {
						fmt.Fprintln(w, next)
					}
				}
				fmt.Fprintf(w, "head %s  merge-base %s\n", short(d.HeadOID), short(d.BaseOID))
				fmt.Fprintln(w, tChangeThreads.F(l, d.Threads.Open, d.Threads.Addressed, d.Threads.Resolved))
				if d.Body != "" {
					fmt.Fprintf(w, "\n%s\n", strings.TrimRight(d.Body.String(), "\n"))
				}
				if d.LastRoundMessage != "" {
					fmt.Fprintln(w)
					fmt.Fprintln(w, tAgentSummary.F(l, d.LastRoundMessage))
				}
				fmt.Fprintln(w)
				fmt.Fprintln(w, tCommitsHead.F(l, len(d.Commits)))
				for _, cm := range d.Commits {
					fmt.Fprintf(w, "  %s %s\n", short(cm.OID), cm.Subject)
				}
				fmt.Fprintln(w)
				fmt.Fprintln(w, tFilesHead.F(l, len(d.Files)))
				for _, f := range d.Files {
					name := f.Path.String()
					if f.OldPath != "" {
						name = f.OldPath.String() + " → " + name
					}
					fmt.Fprintf(w, "  %-8s +%d -%d  %s\n", f.Status, f.Additions, f.Deletions, name)
				}
				fmt.Fprintln(w)
				fmt.Fprintln(w, tNext.F(l, nextAction(d.ChangeSummary)))
				return nil
			})
		},
	})
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}

func (c *commands) reviewDescribe() *cobra.Command {
	var title, stack string
	var body bodyFlags
	var asJSON, discard bool
	cmd := hReviewDescribe.set(&cobra.Command{
		Use:         "describe [<change>] [--title <title>] [--body B | --body-file F] [--stack add|new|none|clear] [--discard]",
		Annotations: map[string]string{laneAnnotation: LaneEnv}, // --lane, else YUGAO_LANE (#221)
		Example: `  yugao review describe --title "Retry the upload on a 503"
  yugao review describe --body-file description.md --json
  printf 'Why and how\n' | yugao review describe feature/retry --body-file -
  yugao review describe feature/retry --stack new
  yugao review describe feature/retry --discard`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, bodySet, err := body.read(cmd)
			if err != nil {
				return err
			}
			var tp, bp *string
			if cmd.Flags().Changed("title") {
				tp = &title
			}
			if bodySet {
				bp = &b
			}
			stackSet := cmd.Flags().Changed("stack")
			if discard && (tp != nil || bp != nil || stackSet) {
				return &ExitError{Code: ExitUsage, Err: i18n.Errorf(tDiscardWithText)}
			}
			return c.run(cmd, func(s *Services) error {
				ref := argOr(args)
				switch {
				case discard:
					if err := s.Review.DiscardEdit(cmd.Context(), by, ref); err != nil {
						return err
					}
				case stackSet:
					ch, err := s.Review.ProposeStack(cmd.Context(), by, LaneOf(cmd), ref, app.ProposeStackInput{Choice: stack, Title: tp, Body: bp})
					if err != nil {
						return err
					}
					ref = string(ch.ID)
				default:
					ch, err := s.Review.UpdateDescription(cmd.Context(), by, LaneOf(cmd), ref, tp, bp)
					if err != nil {
						return err
					}
					ref = string(ch.ID)
				}
				res, err := s.Query.Describe(cmd.Context(), by, ref)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, res)
				}
				if !stackSet || tp != nil || bp != nil {
					writeDescribed(out(cmd), Lang(cmd), res, discard)
				}
				if stackSet {
					writeStackProposed(out(cmd), Lang(cmd), res.ProposedStack)
				}
				return nil
			})
		},
	})
	cmd.Flags().StringVar(&title, "title", "", hl(hfDescribeTitle))
	body.add(cmd, hbDescribeBody, review.MaxDescriptionBytes)
	cmd.Flags().StringVar(&stack, "stack", "", hl(hfDescribeStack))
	cmd.Flags().BoolVar(&discard, "discard", false, hl(hfDescribeDiscard))
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}

// The words of review describe without --json (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 6 章).
var (
	tDescribed        = i18n.New("題と説明を直しました: %s  %s", "the title and description are changed: %s  %s")
	tEditPut          = i18n.New("書き換えの案を置きました (%s、%s)。GitHub にはまだ送っていません。", "the proposal of the rewrite is put (%s, %s). Nothing is sent to GitHub yet.")
	tEditPutNext      = i18n.New("ユーザーが TUI の S (送るもの) か yugao web で承認すると送られます。", "It is sent when the user approves it in what to send (S in the TUI) or in yugao web.")
	tEditNone         = i18n.New("書き換えの案はありません (GitHub の題と本文のまま)", "there is no proposal of a rewrite (GitHub's title and body stay)")
	tEditDiscarded    = i18n.New("書き換えの案を消しました", "the proposal of the rewrite is taken away")
	tEditFieldTitle   = i18n.New("題", "title")
	tEditFieldBody    = i18n.New("本文", "body")
	tEditFieldBoth    = i18n.New("題と本文", "title and body")
	tDiscardWithText  = i18n.New("--discard と --title・--body・--stack は一緒に使えません", "--discard cannot be used with --title, --body or --stack")
	tStackPutAdd      = i18n.New("stack の案を置きました: 下の PR が入っている stack に足す (base %s)。", "the proposal of the stack is put: add to the stack the pull request below is in (base %s).")
	tStackPutNew      = i18n.New("stack の案を置きました: 下の PR と新しい stack を作る (base %s)。", "the proposal of the stack is put: make a new stack with the pull request below (base %s).")
	tStackPutNone     = i18n.New("stack の案を置きました: stack にしない (base %s)。", "the proposal of the stack is put: no stack (base %s).")
	tStackPutNext     = i18n.New("GitHub には何も送っていません。ユーザーが承認する画面の初めのチェックになり、決めるのはユーザーです。", "Nothing is sent to GitHub: it is only the initial check on the user's approval screen, and the user decides.")
	tStackCleared     = i18n.New("stack の案はありません", "there is no proposal of the stack")
	tSchemaVersionArg = i18n.New("--schema-version は 1・2・3 のどれかです", "--schema-version is 1, 2 or 3")
)

// writeStackProposed writes the proposal of the stack there is after --stack, in l.
func writeStackProposed(w io.Writer, l i18n.Lang, p *readmodel.ProposedStack) {
	if p == nil {
		fmt.Fprintln(w, tStackCleared.In(l))
		return
	}
	t := tStackPutNone
	switch p.Choice {
	case review.StackAdd:
		t = tStackPutAdd
	case review.StackNew:
		t = tStackPutNew
	}
	fmt.Fprintln(w, t.F(l, p.Base))
	fmt.Fprintln(w, tStackPutNext.In(l))
}

// writeDescribed writes what review describe did, in l.
func writeDescribed(w io.Writer, l i18n.Lang, res readmodel.DescribeResult, discarded bool) {
	e := res.Edit
	switch {
	case discarded && e == nil:
		fmt.Fprintln(w, tEditDiscarded.In(l))
	case e != nil:
		field := tEditFieldBoth
		switch {
		case !e.SetBody:
			field = tEditFieldTitle
		case !e.SetTitle:
			field = tEditFieldBody
		}
		fmt.Fprintln(w, tEditPut.F(l, res.Change.Repo, field.In(l)))
		fmt.Fprintln(w, tEditPutNext.In(l))
	case res.Change.State == string(review.StatePublished) && res.Change.Role == string(review.RoleMine):
		fmt.Fprintln(w, tEditNone.In(l))
	default:
		fmt.Fprintln(w, tDescribed.F(l, res.Change.ID, res.Change.Title))
	}
}

func (c *commands) reviewRequest() *cobra.Command {
	var message string
	var asJSON bool
	cmd := hReviewRequest.set(&cobra.Command{
		Use:         "request [<change>] [--message <summary>]",
		Annotations: map[string]string{laneAnnotation: LaneEnv}, // --lane, else YUGAO_LANE (#221)
		Example: `  yugao review request --message "Retry on 503 only; added a test"
  yugao review request feature/retry --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				ch, warnings, err := s.Review.RequestReview(cmd.Context(), by, LaneOf(cmd), argOr(args), message)
				if err != nil {
					return err
				}
				sum, err := s.Query.Summary(cmd.Context(), by, string(ch.ID))
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, readmodel.RequestResult{Change: sum, Warnings: readmodel.FromWarnings(warnings), NextAction: nextAction(sum)})
				}
				w, l := out(cmd), Lang(cmd)
				if ch.Turn == review.TurnAgent {
					fmt.Fprintln(w, tReviewAskedLate.In(l))
				} else {
					fmt.Fprintln(w, tReviewAsked.F(l, sum.ID, sum.Round))
				}
				for _, s := range readmodel.FromWarnings(warnings) {
					fmt.Fprintln(w, tWarning.F(l, s))
				}
				fmt.Fprintln(w, tNext.F(l, nextAction(sum)))
				return nil
			})
		},
	})
	cmd.Flags().StringVar(&message, "message", "", hl(hfRequestMessage))
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}

// short is the first 7 characters of an oid.
func short(oid string) string {
	if len(oid) > 7 {
		return oid[:7]
	}
	return oid
}

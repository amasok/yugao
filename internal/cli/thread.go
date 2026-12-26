package cli

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/spf13/cobra"
)

func (c *commands) thread() *cobra.Command {
	cmd := hThread.set(&cobra.Command{
		Use: "thread",
		Example: `  yugao thread list --needs-agent --json
  yugao thread addressed th_01JF3Q8Z5X6Y7W8V9T0S1R2P3N --body "Retry only on 503 now"
  yugao thread draft-reply K7W2QX --body-file reply.md`,
	})
	cmd.AddCommand(c.threadList(), c.threadComment(), c.threadReply(), c.threadAddressed(), c.threadDraftReply())
	return cmd
}

func shortOID(oid string) string {
	if len(oid) > 7 {
		return oid[:7]
	}
	return oid
}

func (c *commands) threadAddressed() *cobra.Command {
	var commits []string
	var body bodyFlags
	var asJSON bool
	cmd := hThreadAddressed.set(&cobra.Command{
		Use: "addressed <thread> [--commit <oid>]... [--body B | --body-file F]",
		Example: `  yugao thread addressed th_01JF3Q8Z5X6Y7W8V9T0S1R2P3N --commit 3c9e1f2
  yugao thread addressed K7W2QX --body "Not a bug: the caller checks the size first" --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, _, err := body.read(cmd)
			if err != nil {
				return err
			}
			return c.run(cmd, func(s *Services) error {
				th, err := s.Review.MarkAddressed(cmd.Context(), by, args[0], commits, b)
				if err != nil {
					return err
				}
				view, err := s.Query.Thread(cmd.Context(), by, string(th.ID))
				if err != nil {
					return err
				}
				sum, err := s.Query.Summary(cmd.Context(), by, string(th.ChangeID))
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, readmodel.AddressedResult{Thread: view, NextAction: nextAction(sum)})
				}
				w, l := out(cmd), Lang(cmd)
				fmt.Fprintln(w, tAddressedDone.F(l, view.ID))
				for _, f := range view.FixCommits {
					fmt.Fprintln(w, tFixCommit.F(l, shortOID(f.OID), f.Subject, f.Source, ""))
				}
				fmt.Fprintln(w, tNext.F(l, nextAction(sum)))
				return nil
			})
		},
	})
	cmd.Flags().StringArrayVar(&commits, "commit", nil, hl(hfAddressedCommit))
	body.add(cmd, hbAddressedBody, review.MaxCommentBytes)
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}

func (c *commands) threadList() *cobra.Command {
	var f app.ThreadFilter
	var needsAgent bool
	var asJSON bool
	cmd := hThreadList.set(&cobra.Command{
		Use: "list [<change>] [--state open|addressed|resolved|all|new,unreplied,waiting,fixed,resolved,others] [--needs-agent] [--origin all|local|github] [--thread <thread>]",
		Example: `  yugao thread list --needs-agent --json
  yugao thread list feature/retry --state all
  yugao thread list pr:123 --state new,unreplied --json
  yugao thread list pr:123 --origin github --json
  yugao thread list --thread K7W2QX --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("thread") {
				if f.Thread == "" {
					return fmt.Errorf("--thread: %w", app.ErrThreadNotFound)
				}
				// One thread is read whatever its state, unless --state is given.
				if !cmd.Flags().Changed("state") {
					f.State = ""
				}
			}
			if cmd.Flags().Changed("needs-agent") {
				f.NeedsAgent = &needsAgent
			}
			return c.run(cmd, func(s *Services) error {
				ths, err := s.Query.Threads(cmd.Context(), by, argOr(args), f)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, readmodel.ThreadsResult{Threads: ths})
				}
				w, l := out(cmd), Lang(cmd)
				if len(ths) == 0 {
					fmt.Fprintln(w, tNoThreads.In(l))
				}
				for _, th := range ths {
					writeThread(w, l, th)
				}
				return nil
			})
		},
	})
	cmd.Flags().StringVar(&f.State, "state", "open", hl(hfListState))
	cmd.Flags().BoolVar(&needsAgent, "needs-agent", false, hl(hfListNeedsAgent))
	cmd.Flags().StringVar(&f.Origin, "origin", "all", hl(hfListOrigin))
	cmd.Flags().StringVar(&f.Thread, "thread", "", hl(hfListOnlyThread))
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}

// writeThread writes a thread and its comments. The writer's mark comes from the store's
// column, never from the body.
func writeThread(w io.Writer, l i18n.Lang, th readmodel.Thread) {
	where := tWhereWhole.In(l)
	if a := th.Anchor; a != nil {
		if a.StartLine == a.Line {
			where = fmt.Sprintf("%s:%d (%s)", a.Path, a.Line, a.Side)
		} else {
			where = fmt.Sprintf("%s:%d-%d (%s)", a.Path, a.StartLine, a.Line, a.Side)
		}
		switch cur := a.Current; {
		case a.Outdated:
			where += tWhereOutdated.F(l, shortOID(a.CommitOID))
		case cur != nil && (cur.Path != a.Path || cur.StartLine != a.StartLine || cur.Line != a.Line):
			if cur.StartLine == cur.Line {
				where += tWhereNow.F(l, cur.Path, cur.Line)
			} else {
				where += tWhereNowRange.F(l, cur.Path, cur.StartLine, cur.Line)
			}
		}
	}
	if a := th.About; a != nil {
		switch {
		case a.Part == string(review.PartTitle):
			where = tWhereTitle.In(l)
		case a.Line == 0:
			where = tWhereBody.In(l)
		case a.StartLine == a.Line:
			where = tWhereBodyLine.F(l, a.Line)
		default:
			where = tWhereBodyLines.F(l, a.StartLine, a.Line)
		}
		if a.Changed {
			where += tWhereRewritten.In(l)
		}
	}
	if g := th.GitHub; g != nil {
		switch {
		case g.Subject == "conversation":
			where = tWhereGitHubTalk.In(l)
		case th.Anchor == nil:
			where = "GitHub " + g.Path.String()
		default:
			where = "GitHub " + where
		}
	}
	mark := ""
	if th.Question {
		mark = tQuestionMark.In(l)
	}
	if th.NeedsAgent {
		mark += tNeedsAgentMark.In(l)
	}
	fmt.Fprintf(w, "%s  [%s]  %s%s\n", th.ID, threadStateText(l, th.State), where, mark)
	// Those linked after the plan was accepted are under it (writePlanFixes).
	for _, f := range th.OtherFixes() {
		fmt.Fprintln(w, tFixCommit.F(l, shortOID(f.OID), f.Subject, f.Source, fixLost(l, f)))
	}
	for _, cm := range th.Comments {
		who := cm.Author.String()
		if cm.AuthorKind == "user" {
			who = tWhoUser.F(l, who)
		}
		if cm.Draft {
			who += tWhoDraft.In(l)
		}
		if cm.External {
			who += tWhoExternal.In(l)
		}
		fmt.Fprintf(w, "  ── %s  %s\n", who, cm.ID)
		for _, line := range strings.Split(strings.TrimRight(cm.Body.String(), "\n"), "\n") {
			fmt.Fprintf(w, "     %s\n", line)
		}
	}
	if r := th.ReplyDraft; r != nil {
		picked := ""
		if r.Picked {
			picked = tReplyPicked.In(l)
		}
		what := tReplyDraft.In(l)
		if th.Stacked() != nil {
			what = tReplyStacked.In(l)
		}
		if th.Lost() != nil {
			what = tReplyLost.In(l)
		}
		fmt.Fprintf(w, "  ── %s (%s)%s\n", what, r.WrittenBy, picked)
		for _, line := range strings.Split(strings.TrimRight(r.Body.String(), "\n"), "\n") {
			fmt.Fprintf(w, "     %s\n", line)
		}
	}
	if p := th.Plan; p != nil {
		head := tPlanWaiting
		if p.State == string(review.PlanAccepted) {
			head = tPlanAccepted
		}
		if p.Rewrite != nil {
			head = rewriteHead(*p)
		}
		fmt.Fprintf(w, "  ── %s\n", head.F(l, p.Version, p.WrittenBy))
		for _, line := range strings.Split(strings.TrimRight(p.Body.String(), "\n"), "\n") {
			fmt.Fprintf(w, "     %s\n", line)
		}
		if rw := p.Rewrite; rw != nil {
			writeRewritten(w, tRewriteTitle.In(l), rw.Title, rw.NewTitle)
			writeRewritten(w, tRewriteBody.In(l), rw.Body, rw.NewBody)
		}
		writePlanFixes(w, l, p.Fixes)
	}
}

// rewriteHead is the head of plan p, a rewrite of the title and body (#253).
func rewriteHead(p readmodel.Plan) i18n.Text {
	switch {
	case p.State == string(review.PlanAccepted):
		return tRewriteAccepted
	case p.Rewrite.Stale:
		return tRewriteStale
	}
	return tRewriteWaiting
}

// writeRewritten writes that a rewrite changes the text what names, when it does (changed),
// and the text it puts, when it is there (a thread read alone).
func writeRewritten(w io.Writer, what string, changed bool, text termsafe.Text) {
	if !changed {
		return
	}
	fmt.Fprintf(w, "     ── %s\n", what)
	if text == "" {
		return
	}
	for _, line := range strings.Split(text.String(), "\n") {
		fmt.Fprintf(w, "     │ %s\n", line)
	}
}

// writePlanFixes writes the fix commits linked after a plan was accepted, under the plan.
func writePlanFixes(w io.Writer, l i18n.Lang, fixes []readmodel.FixCommit) {
	for _, f := range fixes {
		fmt.Fprintln(w, tPlanFix.F(l, shortOID(f.OID), f.Subject, f.Source, fixLost(l, f)))
	}
}

// fixLost is the mark of a fix commit no longer in the change ("" for one that is).
func fixLost(l i18n.Lang, f readmodel.FixCommit) string {
	if f.Lost {
		return tFixLost.In(l)
	}
	return ""
}

func (c *commands) threadDraftReply() *cobra.Command {
	var body bodyFlags
	var planFile, newTitle, newBodyFile, base, reason, reasonFile string
	var asJSON, discard bool
	var at app.DraftAtInput
	cmd := hThreadDraftReply.set(&cobra.Command{
		Use: "draft-reply <thread> [--body-file F] [--plan-file P]\n  yugao thread draft-reply <thread> --plan-file P [--new-title T] [--new-body-file F] --base B\n  yugao thread draft-reply pr:<number> --path P --line N [--start-line M] [--side LEFT|RIGHT] --body-file F\n  yugao thread draft-reply <thread> --discard (--reason R | --reason-file F) --request <id>",
		Example: `  yugao thread draft-reply K7W2QX --body "Fixed in 3c9e1f2: it retries only on 503 now."
  yugao thread draft-reply K7W2QX --plan-file plan.md
  yugao thread draft-reply K7W2QX --plan-file note.md --new-body-file body.md --base <about.base>
  yugao thread draft-reply pr:123 --path internal/app/wait.go --line 42 --body-file comment.md
  yugao thread draft-reply pr:123 --path README.md --start-line 3 --line 5 --side LEFT --body "Why remove this?"
  yugao thread draft-reply K7W2QX --discard --reason "The new version returns the error" --request req_01J00000000000000000000000`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if discard || cmd.Flags().Changed("reason") || cmd.Flags().Changed("reason-file") {
				why, err := withdrawReason(cmd, args, discard, reason, reasonFile, at.Request)
				if err != nil {
					return err
				}
				return c.run(cmd, func(s *Services) error {
					suggested, err := s.Review.WithdrawDraft(cmd.Context(), by, app.WithdrawInput{Thread: args[0], Reason: why, Request: at.Request})
					if err != nil {
						return err
					}
					view, err := s.Query.Thread(cmd.Context(), by, args[0])
					if err != nil {
						return err
					}
					if asJSON {
						return writeJSON(cmd, readmodel.ThreadResult{Thread: view})
					}
					done := tDraftWithdrawn
					if suggested {
						done = tDraftSuggested
					}
					fmt.Fprintln(out(cmd), done.F(Lang(cmd), view.ID))
					return nil
				})
			}
			b, set, err := body.read(cmd)
			if err != nil {
				return err
			}
			plan := ""
			if cmd.Flags().Changed("plan-file") {
				if plan, err = readTextFile(cmd, "--plan-file", planFile); err != nil {
					return err
				}
				if plan == "" {
					return fmt.Errorf("--plan-file: %w", review.ErrBodyEmpty)
				}
			}
			placed := at.Path != "" || at.Line != 0 || at.StartLine != 0 || at.Side != ""
			use, no := app.DraftUseOf(app.DraftGiven{Thread: len(args) == 1 && !placed, // (with a place, the change)
				Body: set, Plan: plan != "", Place: placed, Rewrite: anyChanged(cmd, "new-title", "new-body-file", "base"),
				Request: at.Request != ""})
			if no != app.DraftTaken {
				return draftRefused(no)
			}
			rw := app.RewriteInput{Plan: plan, Base: base, Request: at.Request}
			rewrite := use == app.DraftUseRewrite
			switch {
			case rewrite && (plan == "" || base == "" || len(args) == 0 || !cmd.Flags().Changed("new-title") && !cmd.Flags().Changed("new-body-file")):
				return i18n.Errorf(tRewriteNeeds)
			case planFile == "-" && newBodyFile == "-":
				return i18n.Errorf(tRewriteStdin) // (the second would read as empty)
			}
			if cmd.Flags().Changed("new-title") {
				rw.NewTitle = &newTitle
			}
			if cmd.Flags().Changed("new-body-file") {
				s, err := readTextFile(cmd, "--new-body-file", newBodyFile)
				if err != nil {
					return err
				}
				rw.NewBody = &s
			}
			switch {
			case !set && plan == "":
				return i18n.Errorf(tBodyOrPlanNeeded)
			case !placed && len(args) == 0:
				return i18n.Errorf(tThreadOrPlace)
			}
			return c.run(cmd, func(s *Services) error {
				thread := ""
				switch use {
				case app.DraftUsePlace:
					in := at
					in.Body = b
					if len(args) == 1 {
						in.Change = args[0]
					}
					th, _, err := s.Review.DraftReplyAt(cmd.Context(), by, in)
					if err != nil {
						return err
					}
					thread = string(th.ID)
				case app.DraftUseRewrite:
					thread = args[0]
					rw.Thread = thread
					if err := s.Review.DraftRewrite(cmd.Context(), by, rw); err != nil {
						return err
					}
				default:
					thread = args[0]
					if _, err := s.Review.DraftReplyFor(cmd.Context(), by, thread, b, plan, at.Request); err != nil {
						return err
					}
				}
				view, err := s.Query.Thread(cmd.Context(), by, thread)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, readmodel.ThreadResult{Thread: view})
				}
				done := tReplyDrafted
				if rewrite {
					done = tRewritePut
				}
				fmt.Fprintln(out(cmd), done.F(Lang(cmd), view.ID))
				return nil
			})
		},
	})
	body.add(cmd, hbDraftReplyBody, review.MaxReplyBytes)
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	cmd.Flags().StringVar(&at.Path, "path", "", hl(hfDraftReplyPath))
	cmd.Flags().IntVar(&at.Line, "line", 0, hl(hfRangeLine))
	cmd.Flags().IntVar(&at.StartLine, "start-line", 0, hl(hfRangeStart))
	cmd.Flags().StringVar(&at.Side, "side", "", hl(hfDraftReplySide))
	cmd.Flags().StringVar(&at.Request, "request", "", hl(hfDraftReplyRequest))
	cmd.Flags().StringVar(&planFile, "plan-file", "", hl(hfDraftReplyPlanFile))
	cmd.Flags().StringVar(&newTitle, "new-title", "", hl(hfDraftReplyNewTitle))
	cmd.Flags().StringVar(&newBodyFile, "new-body-file", "", hl(hfDraftReplyNewBody))
	cmd.Flags().StringVar(&base, "base", "", hl(hfDraftReplyBase))
	cmd.Flags().BoolVar(&discard, "discard", false, hl(hfDraftReplyDiscard))
	cmd.Flags().StringVar(&reason, "reason", "", hl(hfDraftReplyReason))
	cmd.Flags().StringVar(&reasonFile, "reason-file", "", hl(hfDraftReplyReasonFile))
	return cmd
}

// draftRefusals are draft-reply's words for each refusal of app.DraftUseOf.
var draftRefusals = map[app.DraftRefusal]i18n.Text{
	app.DraftReasonAlone:    tReasonAlone,
	app.DraftDiscardAlone:   tDiscardAlone,
	app.DraftDiscardNeeds:   tDiscardNeeds,
	app.DraftRewriteAlone:   tRewriteAlone,
	app.DraftThreadAndPlace: tThreadOrPlace, // (not reached: with a place, the argument is the change)
	app.DraftPlanAndPlace:   tPlanAndPlace,
}

// draftRefused is the error of a refusal (not app.DraftTaken), never without words: one
// not in draftRefusals is app.ErrDraftRefused.
func draftRefused(no app.DraftRefusal) error {
	if t, ok := draftRefusals[no]; ok {
		return i18n.Errorf(t)
	}
	return app.ErrDraftRefused
}

// anyChanged reports whether one of the flags was given, empty or not.
func anyChanged(cmd *cobra.Command, flags ...string) bool {
	return slices.ContainsFunc(flags, cmd.Flags().Changed)
}

// withdrawReason checks the flags of draft-reply --discard (#316: a thread, a reason, the
// request and nothing else, as the MCP tool's discard) and returns the reason.
func withdrawReason(cmd *cobra.Command, args []string, discard bool, reason, file, request string) (string, error) {
	byText, byFile := cmd.Flags().Changed("reason"), cmd.Flags().Changed("reason-file")
	_, no := app.DraftUseOf(app.DraftGiven{Thread: len(args) == 1, Body: anyChanged(cmd, "body", "body-file"),
		Plan: anyChanged(cmd, "plan-file"), Place: anyChanged(cmd, "path", "line", "start-line", "side"),
		Rewrite: anyChanged(cmd, "new-title", "new-body-file", "base"),
		Discard: discard, Reason: byText || byFile, Request: request != ""})
	switch {
	case byText && byFile && (no == app.DraftTaken || no == app.DraftDiscardNeeds):
		return "", i18n.Errorf(tReasonBoth)
	case no != app.DraftTaken:
		return "", draftRefused(no)
	case byText:
		return reason, nil
	}
	s, err := readTextFile(cmd, "--reason-file", file)
	// (the end of the file's last line is no part of the reason)
	return strings.TrimRight(s, "\r\n"), err
}

func (c *commands) threadComment() *cobra.Command {
	var in app.CommentInput
	var body bodyFlags
	var asJSON bool
	cmd := hThreadComment.set(&cobra.Command{
		Use: "comment [<change>] [--path P --line N [--start-line M] [--side LEFT|RIGHT]] --body-file F",
		Example: `  yugao thread comment --path internal/app/wait.go --line 42 --body "This can wait forever"
  yugao thread comment --path go.mod --start-line 5 --line 8 --side LEFT --body-file note.md --json
  yugao thread comment feature/retry --body "The tests do not cover a timeout"`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, set, err := body.read(cmd)
			if err != nil {
				return err
			}
			if !set {
				return i18n.Errorf(tBodyNeeded)
			}
			in.Body, in.Change = b, argOr(args)
			return c.run(cmd, func(s *Services) error {
				th, err := s.Review.AddComment(cmd.Context(), by, in)
				if err != nil {
					return err
				}
				view, err := s.Query.Thread(cmd.Context(), by, string(th.ID))
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, readmodel.ThreadResult{Thread: view})
				}
				fmt.Fprintln(out(cmd), tThreadMade.F(Lang(cmd), view.ID))
				return nil
			})
		},
	})
	cmd.Flags().StringVar(&in.Path, "path", "", hl(hfCommentPath))
	cmd.Flags().IntVar(&in.Line, "line", 0, hl(hfCommentLine))
	cmd.Flags().IntVar(&in.StartLine, "start-line", 0, hl(hfRangeStart))
	cmd.Flags().StringVar(&in.Side, "side", "", hl(hfRangeSideRev))
	body.add(cmd, hbCommentBody, review.MaxCommentBytes)
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}

func (c *commands) threadReply() *cobra.Command {
	var body bodyFlags
	var asJSON bool
	cmd := hThreadReply.set(&cobra.Command{
		Use: "reply <thread> --body-file F",
		Example: `  yugao thread reply K7W2QX --body "It is on purpose: see the comment above the loop"
  yugao thread reply th_01JF3Q8Z5X6Y7W8V9T0S1R2P3N --body-file answer.md --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, set, err := body.read(cmd)
			if err != nil {
				return err
			}
			if !set {
				return i18n.Errorf(tBodyNeeded)
			}
			return c.run(cmd, func(s *Services) error {
				cm, err := s.Review.Reply(cmd.Context(), by, args[0], b)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, readmodel.CommentResult{Comment: readmodel.FromComment(cm)})
				}
				fmt.Fprintln(out(cmd), tReplied.F(Lang(cmd), cm.ID))
				return nil
			})
		},
	})
	body.add(cmd, hbReplyBody, review.MaxCommentBytes)
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}

func (c *commands) diff() *cobra.Command {
	var in app.DiffInput
	var asJSON bool
	cmd := hDiff.set(&cobra.Command{
		Use: "diff [<change>] [--range all|since_review|sent|thread|trunk] [--thread <id>] [--path P]",
		Example: `  yugao diff
  yugao diff --range since_review --json
  yugao diff --range thread --thread K7W2QX
  yugao diff feature/retry --path internal/app/wait.go`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in.Change = argOr(args)
			return c.run(cmd, func(s *Services) error {
				d, err := s.Query.DiffRange(cmd.Context(), by, in)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, d)
				}
				w, l := out(cmd), Lang(cmd)
				if d.Note != "" {
					fmt.Fprintf(w, "# %s\n", d.Note)
				}
				if d.Range == app.RangeThread && len(d.Files) > 0 {
					fmt.Fprintln(w, tDiffFixCommits.F(l, d.BaseOID, d.HeadOID))
				}
				for _, f := range d.Files {
					old := f.Path
					if f.OldPath != "" {
						old = f.OldPath
					}
					fmt.Fprintf(w, "--- %s\n+++ %s  (%s)\n", old, f.Path, f.Status)
					if f.Binary {
						fmt.Fprintln(w, tDiffBinary.In(l))
					}
					for _, h := range f.Hunks {
						fmt.Fprintf(w, "@@ -%d,%d +%d,%d @@\n", h.OldStart, h.OldLines, h.NewStart, h.NewLines)
						for _, l := range h.Lines {
							mark := " "
							switch l.Kind {
							case "add":
								mark = "+"
							case "del":
								mark = "-"
							}
							fmt.Fprintf(w, "%s%s\n", mark, l.Text)
						}
					}
				}
				return nil
			})
		},
	})
	cmd.Flags().StringVar(&in.Range, "range", "all", hl(hfDiffRange))
	cmd.Flags().StringVar(&in.Thread, "thread", "", hl(hfDiffThread))
	cmd.Flags().StringVar(&in.Path, "path", "", hl(hfDiffPath))
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}

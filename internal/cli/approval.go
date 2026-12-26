package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
)

// ApprovalOpener builds the approval reader of where the command runs, opening nothing to
// write (openspec/changes/archive/2026-12-07-approval-show design.md 1・2 章).
type ApprovalOpener func(ctx context.Context) (*app.ApprovalShow, error)

// ApprovalCommand is `yugao approval show [<change>] [--json]`: what the TUI's
// confirmation screens would show, only read. It has no writer and no way to approve.
func ApprovalCommand(open ApprovalOpener) *cobra.Command {
	root := &cobra.Command{
		Use:   "approval",
		Short: hl(hApprovalShort),
		Args:  cobra.NoArgs,
	}
	var asJSON bool
	var version int
	show := hApprovalShow.set(&cobra.Command{
		Use: "show [<change>]",
		Example: `  yugao approval show
  yugao approval show feat/login --json
  yugao approval show feat/login --json --schema-version 1
  yugao approval show pr:42`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if readmodel.CheckSchemaVersion(version) != nil {
				return &ExitError{Code: ExitUsage, Err: i18n.Errorf(tSchemaVersionArg)}
			}
			s, err := open(cmd.Context())
			if err != nil {
				return err
			}
			ref := ""
			if len(args) == 1 {
				ref = args[0]
			}
			a, err := s.ShowAt(cmd.Context(), ref, version)
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd, a)
			}
			writeApproval(out(cmd), Lang(cmd), a)
			return nil
		},
	})
	show.Flags().BoolVar(&asJSON, "json", false, hl(hfApprovalShowJSON))
	show.Flags().IntVar(&version, "schema-version", readmodel.ApprovalSchemaVersion, hl(hfSchemaVersion))
	root.AddCommand(show)
	return root
}

// AddApprovalList adds `approval list` (ApprovalListCommand) under root's approval
// command (ApprovalCommand), when root has one.
func AddApprovalList(root *cobra.Command, open ApprovalListOpener) {
	for _, c := range root.Commands() {
		if c.Name() == "approval" {
			c.AddCommand(ApprovalListCommand(open))
			return
		}
	}
}

// ApprovalListOpener builds the list of approvals of where the command runs, opening
// nothing to write (openspec/changes/archive/2026-12-14-approval-list design.md 1 章).
type ApprovalListOpener func(ctx context.Context) (*app.ApprovalList, error)

// ApprovalListCommand is `yugao approval list [--json] [--repo <key>]`: the confirmation
// screens waiting for the user's approval, across the registration or in one repository,
// read from the stores only. It has no writer and no way to approve.
func ApprovalListCommand(open ApprovalListOpener) *cobra.Command {
	var asJSON bool
	var repo string
	var version int
	cmd := hApprovalList.set(&cobra.Command{
		Use:         "list",
		Annotations: map[string]string{laneAnnotation: LaneFlag}, // --lane narrows; YUGAO_LANE is not read (#221)
		Example: `  yugao approval list
  cd ~/src && yugao approval list --json
  cd ~/src && yugao approval list --repo acme/api`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if readmodel.CheckSchemaVersion(version) != nil {
				return &ExitError{Code: ExitUsage, Err: i18n.Errorf(tSchemaVersionArg)}
			}
			l, err := open(cmd.Context())
			if err != nil {
				return err
			}
			list, err := l.ListAt(cmd.Context(), repo, version, LaneOf(cmd))
			if errors.Is(err, app.ErrStatusRepoInRepo) || errors.Is(err, app.ErrStatusRepoUnknown) ||
				errors.Is(err, app.ErrStatusRepoAmbiguous) || errors.Is(err, app.ErrScopeDuplicated) {
				return &ExitError{Code: ExitUsage, Err: err}
			}
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd, list)
			}
			writeApprovalList(out(cmd), Lang(cmd), list, LaneOf(cmd))
			return nil
		},
	})
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hfApprovalListJSON))
	cmd.Flags().IntVar(&version, "schema-version", readmodel.ApprovalListSchemaVersion, hl(hfSchemaVersion))
	cmd.Flags().StringVar(&repo, "repo", "", hl(hfApprovalListRepo))
	return cmd
}

// The words of approval list without --json (design-output.md 4 章).
var (
	tListHead       = i18n.New("承認待ち %d 件・開けないもの %d 件 (登録 %d 件。git と GitHub は開くときに確かめます)", "%d awaiting approval, %d that do not open (%d registered; git and GitHub are checked when a screen opens)")
	tListNone       = i18n.New("承認待ちはありません (登録 %d 件)", "nothing awaits approval (%d registered)")
	tListHeadRepo   = i18n.New("承認待ち %d 件・開けないもの %d 件 (git と GitHub は開くときに確かめます)", "%d awaiting approval, %d that do not open (git and GitHub are checked when a screen opens)")
	tListNoneRepo   = i18n.New("承認待ちはありません", "nothing awaits approval")
	tListLane       = i18n.New("レーン %s で絞っています (--lane)", "narrowed to lane %s (--lane)")
	tListThisRepo   = i18n.New("このリポジトリ", "this repository")
	tListBare       = i18n.New("(bare)", "(bare)")
	tListRepoMore   = i18n.New("(ほかに %d 変更を読んでいません)", "(%d more changes not read)")
	tListWhyNot     = i18n.New("開けません: %s", "does not open: %s")
	tListMore       = i18n.New("ほか %d 件 (出力の上限)", "%d more (the output's bound)")
	tListNotRead    = i18n.New("読まなかった登録", "Registrations not read")
	tListUnscoped   = i18n.New("owner/name のない登録 %d 件", "%d registrations without owner/name")
	tListFoot       = i18n.New("TUI で行に入り、S で送るものを開きます (マージは M、PR をつなぐのは B)。中身は yugao approval show <change_id> で読めます", "Open a row in the TUI and press S, what to send (M to merge, B to connect a PR); yugao approval show <change_id> reads what is in it")
	tScreenArtifact = i18n.New("artifact を付ける", "put artifacts")
	tScreenLink     = i18n.New("PR をつなぐ", "connect PR")
	tScreenPublish  = i18n.New("PR を出す", "publish PR")
	tScreenRespond  = i18n.New("返信を送る", "send replies")
	tScreenMerge    = i18n.New("merge", "merge")
	tScreenReview   = i18n.New("レビューを送る", "send review")
	tScreenEdit     = i18n.New("題と本文の書き換え", "rewrite title and body")
	tScreenUnknownK = i18n.New("?", "?")
)

// laneTag is a lane as the text lines show it: [lane], "" for none. A lane is of its form
// (letters, digits and . _ -), so it needs no washing.
func laneTag(lane string) string {
	if lane == "" {
		return ""
	}
	return "[" + lane + "]"
}

// numberTag is a pull request's number as the text lines show it, "" for none.
func numberTag(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprintf("#%d", n)
}

// reviewMarksLine is the second line of a review_pr item
// (openspec/changes/archive/2026-12-23-approval-marks design.md 5.2), with when the kind was
// proposed and when a draft counted was last changed, in the form and zone of the item's
// own time (openspec/changes/archive/2026-12-25-approval-times design.md 4.1). No proposal takes no time: a
// proposal with no kind reads as none here.
func reviewMarksLine(l i18n.Lang, m readmodel.ReviewMarks) string {
	proposed := readmodel.ProposedText(l, m.ProposedEvent)
	if m.ProposedEvent != "" && !m.ProposedAt.IsZero() {
		proposed += readmodel.TextProposedAt.F(l, m.ProposedAt.Local().Format(listTimeLayout))
	}
	parts := []string{proposed, readmodel.TextToAccept.F(l, m.Drafts.Waiting), readmodel.TextReady.F(l, m.Drafts.Accepted)}
	if !m.DraftsUpdatedAt.IsZero() {
		parts = append(parts, readmodel.TextDraftsAt.F(l, m.DraftsUpdatedAt.Local().Format(listTimeLayout)))
	}
	if m.Drafts.Hidden > 0 {
		parts = append(parts, tListOtherDrafts.N(l, m.Drafts.Hidden, m.Drafts.Hidden))
	}
	if m.ProposalOld {
		parts = append(parts, readmodel.TextProposalOld.In(l))
	}
	return strings.Join(parts, readmodel.TextMarkSep.In(l))
}

// listTimeLayout is the form of the times on approval list's text lines.
const listTimeLayout = "01/02 15:04"

var tListOtherDrafts = i18n.NewN("ほかの下書き %d", "%d other draft", "%d other drafts")

var tShowLane = i18n.New("レーン %s", "lane %s")

// listScreenName is the name of screen kind in l.
func listScreenName(l i18n.Lang, kind string) string {
	switch kind {
	case readmodel.ScreenPublish:
		return tScreenPublish.In(l)
	case readmodel.ScreenRespond:
		return tScreenRespond.In(l)
	case readmodel.ScreenMerge:
		return tScreenMerge.In(l)
	case readmodel.ScreenReview:
		return tScreenReview.In(l)
	case readmodel.ScreenEdit:
		return tScreenEdit.In(l)
	case readmodel.ScreenLink:
		return tScreenLink.In(l)
	case readmodel.ScreenArtifact:
		return tScreenArtifact.In(l)
	}
	return tScreenUnknownK.In(l)
}

// writeApprovalList writes list as short lines (design-output.md 4 章): by repository,
// those with items only, then the registrations not read.
// lane is the --lane narrowing it ("" none), said on its own line even with nothing
// listed (#224), so an empty list narrowed is not read as an empty list.
func writeApprovalList(w io.Writer, l i18n.Lang, list readmodel.ApprovalList, lane review.Lane) {
	if list.Note != "" {
		fmt.Fprintln(w, oneLine(list.Note))
	}
	if lane != "" && review.ValidLane(string(lane)) {
		fmt.Fprintln(w, tListLane.F(l, string(lane)))
	}
	awaiting, blocked := 0, 0
	for _, it := range list.Approvals {
		if it.Opens {
			awaiting++
		} else {
			blocked++
		}
	}
	registered := len(list.Repos) + list.Unscoped
	folder := list.Mode == readmodel.StatusFolder
	switch {
	case len(list.Approvals) == 0 && folder:
		fmt.Fprintln(w, tListNone.F(l, registered))
	case len(list.Approvals) == 0:
		fmt.Fprintln(w, tListNoneRepo.In(l))
	case folder:
		fmt.Fprintln(w, tListHead.F(l, awaiting, blocked, registered))
	default:
		fmt.Fprintln(w, tListHeadRepo.F(l, awaiting, blocked))
	}
	nameW, byW, laneW, numW := 0, 0, 0, 0
	for _, it := range list.Approvals {
		numW = max(numW, len(numberTag(it.PRNumber)))
		nameW = max(nameW, ansi.StringWidth(listScreenName(l, it.Kind)))
		byW = max(byW, ansi.StringWidth(oneLine(it.CreatedBy)))
		laneW = max(laneW, ansi.StringWidth(laneTag(it.Lane)))
	}
	for _, r := range list.Repos {
		if r.Status != readmodel.CrossOK || r.Approvals == 0 {
			continue
		}
		var its []readmodel.ApprovalItem
		for _, it := range list.Approvals {
			if it.Scope == r.Scope {
				its = append(its, it)
			}
		}
		if len(its) == 0 && r.More == 0 {
			continue
		}
		fmt.Fprintln(w)
		head := r.Scope
		if head == "" {
			head = tListThisRepo.In(l)
		}
		if r.Bare {
			head += "  " + tListBare.In(l)
		}
		if r.More > 0 {
			head += "  " + tListRepoMore.F(l, r.More)
		}
		fmt.Fprintln(w, head)
		titleW := 0
		for _, it := range its {
			titleW = max(titleW, ansi.StringWidth(oneLine(it.Summary)))
		}
		line := func(indent string, it readmodel.ApprovalItem) {
			if laneW > 0 {
				// The lane first (#221 design.md 5.2), only when an item has one.
				indent += pad(laneTag(it.Lane), laneW) + "  "
			}
			number := ""
			if numW > 0 {
				// Only when an item has one.
				number = pad(numberTag(it.PRNumber), numW) + "  "
			}
			s := fmt.Sprintf("%s%s  %s  %s%s  %s  %s", indent, readmodel.ScreenKey(it.Kind), pad(listScreenName(l, it.Kind), nameW),
				number, pad(oneLine(it.Summary), titleW), pad(oneLine(it.CreatedBy), byW), it.CreatedAt.Local().Format(listTimeLayout))
			if it.GroupID != "" && it.Group != "" {
				s += "  (" + it.Group + ")"
			}
			fmt.Fprintln(w, s)
			if it.Review != nil {
				fmt.Fprintln(w, strings.Repeat(" ", ansi.StringWidth(indent))+"   "+reviewMarksLine(l, *it.Review))
			}
			if !it.Opens && len(it.WhyNot) > 0 {
				fmt.Fprintln(w, indent+"   "+tListWhyNot.F(l, oneLine(it.WhyNot[0])))
			}
		}
		// The agents' groups first, each with its items (design-ui.md 3.2: no rationale,
		// only whether there is one); then the items in no group listed.
		inGroup := map[string]bool{}
		for _, g := range list.Groups {
			if g.Scope != r.Scope {
				continue
			}
			inGroup[g.ID] = true
			fmt.Fprintln(w, "  "+groupListLine(l, g))
			for _, it := range its {
				if it.GroupID == g.ID {
					line("    ", it)
				}
			}
		}
		for _, it := range its {
			if !inGroup[it.GroupID] {
				line("  ", it)
			}
		}
	}
	if list.More > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, tListMore.F(l, list.More))
	}
	var notRead []readmodel.ApprovalListRepo
	for _, r := range list.Repos {
		if r.Status != readmodel.CrossOK {
			notRead = append(notRead, r)
		}
	}
	if len(notRead) > 0 || list.Unscoped > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, tListNotRead.In(l))
		scopeW := 0
		for _, r := range notRead {
			scopeW = max(scopeW, ansi.StringWidth(r.Scope))
		}
		for _, r := range notRead {
			scope := r.Scope
			if scope == "" {
				scope = tListThisRepo.In(l)
			}
			fmt.Fprintf(w, "  %s  %s\n", pad(scope, scopeW), oneLine(r.Reason))
		}
		if list.Unscoped > 0 {
			fmt.Fprintln(w, "  "+tListUnscoped.F(l, list.Unscoped))
		}
	}
	if len(list.Approvals) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, tListFoot.In(l))
	}
}

// The places of the record's operations (openspec/changes/archive/2026-12-18-hub-feed design.md 1.4).
var (
	tPlaceReply    = i18n.New("返信", "replied")
	tPlaceComment  = i18n.New("コメント", "comment")
	tPlaceReview   = i18n.New("レビュー", "review")
	tPlaceLine     = i18n.New("行のコメント", "line comment")
	tPlaceBody     = i18n.New("レビューの本文", "review body")
	tPlaceOther    = i18n.New("?", "?")
	tPlaceMore     = i18n.New("ほか %d 件", "%d more")
	tPlaceStackedN = i18n.NewN("保留中のレビューに積んだもの %d 件 (提出すると URL が出ます)",
		"%d item stacked on the pending review (submit it to get its URL)",
		"%d items stacked on the pending review (submit it to get their URLs)")
	placeOpNames = map[string]i18n.Text{"reply_thread": tPlaceReply, "comment_pr": tPlaceComment,
		"submit_review": tPlaceReview, "review_thread": tPlaceLine, "review_body": tPlaceBody}
)

// maxPlaceLines is how many operations' URLs approval show's text lists.
const maxPlaceLines = 10

// writeRecordedPlaces writes, under the record's line, the operations with a url one a
// line (at most maxPlaceLines, then how many more) and how many are stacked.
func writeRecordedPlaces(w io.Writer, l i18n.Lang, r *readmodel.ApprovalRecorded) {
	shown, more, stacked := 0, 0, 0
	for _, o := range r.Ops {
		if o.Pending {
			stacked++
		}
		if o.URL == "" {
			continue
		}
		if shown == maxPlaceLines {
			more++
			continue
		}
		name, ok := placeOpNames[o.Op]
		if !ok {
			name = tPlaceOther
		}
		fmt.Fprintln(w, "  "+name.In(l)+" "+o.URL)
		shown++
	}
	if more > 0 {
		fmt.Fprintln(w, "  "+tPlaceMore.F(l, more))
	}
	if stacked > 0 {
		fmt.Fprintln(w, "  "+tPlaceStackedN.N(l, stacked, stacked))
	}
}

// writeApproval writes a as short lines (design-output.md 3 章).
func writeApproval(w io.Writer, l i18n.Lang, a readmodel.Approval) {
	if a.Status != readmodel.ApprovalOK {
		fmt.Fprintln(w, a.Reason)
		return
	}
	c := a.Change
	head := fmt.Sprintf("%s → %s", c.Head, c.Base)
	if a.Lane != "" {
		// The change's lane first (#221), as approval list and the TUI put it (#224).
		head = tShowLane.F(l, a.Lane) + "  " + head
	}
	for _, s := range a.Screens {
		if s.Opens && s.Repo != "" {
			head += fmt.Sprintf(" (%s)", s.Repo)
			break
		}
	}
	if c.PRNumber > 0 {
		head += fmt.Sprintf("  PR #%d", c.PRNumber)
	}
	fmt.Fprintln(w, head)
	fmt.Fprintln(w)
	if len(a.Screens) == 0 {
		fmt.Fprintln(w, tShowNoScreens.In(l))
	}
	for _, s := range a.Screens {
		name := screenName(l, s.Kind)
		if !s.Opens {
			fmt.Fprintln(w, tShowNotOpen.F(l, s.TUIKey, name, joinTexts(s.WhyNot, tShowWhySep.In(l))))
			writeScreenGroup(w, l, c.ChangeID, s)
			continue
		}
		var notes []string
		if s.Reapprove != nil && *s.Reapprove {
			notes = append(notes, tShowReapprove.In(l))
		}
		switch {
		case s.Link != nil && s.AsOf != nil:
			notes = append(notes, tShowProposalAt.F(l, s.AsOf.Local().Format("15:04")))
		case s.AsOf != nil:
			notes = append(notes, tShowSyncedAt.F(l, s.AsOf.Local().Format("15:04")))
		}
		line := s.TUIKey + " " + name
		if len(notes) > 0 {
			line += " (" + strings.Join(notes, tShowWhySep.In(l)) + ")"
		}
		fmt.Fprintln(w, line)
		if k := s.Link; k != nil {
			// The proposal's row: nothing is sent; the TUI reads GitHub again when it opens.
			fmt.Fprintln(w, tShowLink.F(l, s.PRNumber, k.Head, k.Base, firstLine(k.Title, 80), k.Author, k.ProposedBy))
		}
		for _, x := range s.Sends {
			fmt.Fprintln(w, "  "+sendLine(l, x))
		}
		if s.MoreItems > 0 {
			fmt.Fprintln(w, "  "+tRowMore.F(l, s.MoreItems))
		}
		if s.HiddenItems != nil && *s.HiddenItems > 0 {
			fmt.Fprintln(w, tShowHidden.F(l, *s.HiddenItems))
		}
		for _, n := range s.Warnings {
			fmt.Fprintln(w, "  ⚠ "+firstLine(n, 120))
		}
		writeScreenGroup(w, l, c.ChangeID, s)
	}
	if r := a.Recorded; r != nil {
		fmt.Fprintln(w)
		line := tShowLast.F(l, screenName(l, r.Kind), r.ApprovedAt.Local().Format("15:04"))
		for _, sn := range stateNames {
			n := 0
			for _, o := range r.Ops {
				if o.State == sn.state {
					n++
				}
			}
			if n > 0 {
				line += fmt.Sprintf("  %s %d", sn.name.In(l), n)
			}
		}
		fp := r.Fingerprint
		if len(fp) > 12 {
			fp = fp[:12]
		}
		fmt.Fprintln(w, line+tShowPrint.F(l, fp))
		writeRecordedPlaces(w, l, r)
	}
	fmt.Fprintln(w, tShowFoot.In(l))
}

// screenName is the name of screen kind on approval show's lines ("" for a kind it does
// not know).
func screenName(l i18n.Lang, kind string) string {
	switch kind {
	case readmodel.ScreenPublish, readmodel.ScreenRespond, readmodel.ScreenMerge, readmodel.ScreenReview,
		readmodel.ScreenEdit, readmodel.ScreenLink, readmodel.ScreenArtifact:
		return listScreenName(l, kind)
	}
	return ""
}

// sendLine is one send: its name, label, writer and the first line of its text.
func sendLine(l i18n.Lang, x readmodel.ApprovalSend) string {
	name := "?"
	if t, ok := sendNames[x.Op]; ok {
		name = t.In(l)
	}
	parts := []string{name}
	if x.Label != "" {
		parts = append(parts, x.Label.String())
	}
	if x.Author != "" {
		parts = append(parts, fmt.Sprintf("[%s]", x.Author))
	}
	if t := x.Text; t != nil {
		switch {
		case t.Title != "":
			parts = append(parts, firstLine(t.Title, 60))
		case t.BodyOmitted:
			parts = append(parts, tShowBodyInTUI.In(l))
		case t.Body != "":
			parts = append(parts, firstLine(t.Body, 60))
		}
	}
	for _, r := range x.Reviewers {
		if r.Selected {
			parts = append(parts, r.Name.String())
		}
	}
	if x.Method != "" {
		parts = append(parts, x.Method)
	}
	if x.CanSend != nil && !*x.CanSend && x.Why != "" {
		parts = append(parts, tShowCannotSend.F(l, firstLine(x.Why, 60)))
	} else if x.Selected != nil && !*x.Selected {
		parts = append(parts, tShowNotPicked.In(l))
	}
	return strings.Join(parts, "  ")
}

// joinTexts is ts joined with sep.
func joinTexts(ts []termsafe.Text, sep string) string {
	ss := make([]string, len(ts))
	for i, t := range ts {
		ss[i] = t.String()
	}
	return strings.Join(ss, sep)
}

// firstLine is t's first line, at most n characters.
func firstLine(t termsafe.Text, n int) string {
	s, _, _ := strings.Cut(t.String(), "\n")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

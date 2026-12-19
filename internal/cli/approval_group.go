package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/safefile"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/spf13/cobra"
)

// An agent's groups of approvals on the command line (#213, openspec/changes/
// approval-groups design-store.md 3 章, design-ui.md 3 章): `approval group` makes one as
// agent:cli from the same JSON as the MCP tool group_approvals; `approval list` and
// `approval show` print the groups.

// maxGroupFile is the most read of --file (design-store.md 3.1).
const maxGroupFile = 64 << 10

var (
	tGroupFileNone    = i18n.New("--file <path|-> を渡してください", "pass --file <path|->")
	tGroupFileLarge   = i18n.New("--file: %d バイトを超えています", "--file: more than %d bytes")
	tGroupFileKind    = i18n.New("--file: 通常のファイルではありません (シンボリックリンク・FIFO・フォルダは読みません)", "--file: not a regular file (a symbolic link, a FIFO or a folder is not read)")
	tGroupFileChanged = i18n.New("--file: 開くあいだにファイルが変わりました", "--file: the file changed while it was opened")
	tGroupFileRead    = i18n.New("--file: 読めません: %w", "--file: cannot be read: %w")
	tGroupFileJSON    = i18n.New("--file: JSON の形が違います (items と reason だけの 1 つのオブジェクト): %w", "--file: not the JSON expected (one object of items and reason only): %w")
	tJSONSyntax       = i18n.New("%d バイト目の書き方の誤り", "a syntax error at byte %d")
	tJSONType         = i18n.New("%s の型が違います", "%s is not of its type")
	tJSONCut          = i18n.New("空か、途中で切れています", "empty or cut short")
	tJSONUnknown      = i18n.New("知らないキーがあります", "an unknown key")
	tJSONTrailing     = i18n.New("オブジェクトのあとに続きがあります", "something follows the object")
	tJSONBadUTF8      = i18n.New("正しくない UTF-8 があります", "invalid UTF-8")
	tJSONOther        = i18n.New("読めません", "not decoded")
	tGroupFieldErr    = i18n.New("%s: %s", "%s: %s")
	tGroupMade        = i18n.New("組 %s を作りました (%d 件、%s)。", "Made group %s (%d items, %s).")
	tGroupReasonKept  = i18n.New("理由あり", "with a reason")
	tGroupNoReason    = i18n.New("理由なし", "no reason")
	tGroupMadeNext    = i18n.New("人が TUI のダッシュボード (4 承認待ち) か yugao web で承認します。", "The user approves it in the TUI's dashboard (4 awaiting approval) or in yugao web.")
)

// groupFile is the JSON of --file: group_approvals' arguments but repo.
type groupFile struct {
	Items []struct {
		Change string `json:"change"`
		Kind   string `json:"kind"`
		Group  string `json:"group"`
	} `json:"items"`
	Reason string `json:"reason"`
}

// groupFieldError is the use case's refusal of a field of the JSON (items[2].kind, reason),
// worded as the MCP tool words it: "<field>: <why>".
type groupFieldError struct {
	field string
	err   error
}

func (e *groupFieldError) Error() string { return e.Localize(i18n.Default()) }
func (e *groupFieldError) Unwrap() error { return e.err }
func (e *groupFieldError) Localize(l i18n.Lang) string {
	return tGroupFieldErr.F(l, termsafe.Visible(e.field), i18n.Message(l, e.err))
}

// formErrors are the refusals of the input's form: exit code 2 (design-ui.md 3.1). A
// screen that does not open, a change not found, an overlap and the like are 1.
var formErrors = []error{review.ErrGroupTooMany, review.ErrBadGroupKind, review.ErrBadGroupLabel, review.ErrBadRationale,
	review.ErrGroupDupChange}

// AddApprovalGroup adds `approval group` (ApprovalGroupCommand) under root's approval
// command, when root has one.
func AddApprovalGroup(root *cobra.Command, open Opener) {
	for _, c := range root.Commands() {
		if c.Name() == "approval" {
			c.AddCommand(ApprovalGroupCommand(open))
			return
		}
	}
}

// ApprovalGroupCommand is `yugao approval group --file <path|-> [--json]`: an agent's group
// of the screens waiting for approval, with the reason it asks for them, made as
// agent:cli. It approves nothing.
func ApprovalGroupCommand(open Opener) *cobra.Command {
	c := &commands{open: open}
	var file string
	var asJSON bool
	cmd := &cobra.Command{
		Use:         "group --file <path|->",
		Annotations: map[string]string{laneAnnotation: LaneEnv}, // the group's lane: --lane, else YUGAO_LANE (#221)
		Short:       "Group screens waiting for approval with the reason you ask for them (approves nothing)",
		Long: `Group 1 to 10 screens waiting for approval (the items of approval list) and attach
the reason you ask the user to approve them. Nothing is approved: the user sees the
group in the TUI's dashboard or in yugao web, may exclude items, and approves them
together. The group is bound to each screen's current contents: an item whose contents
change afterwards leaves the group. Items with the same "group" label are excluded
together.

--file reads JSON (up to 64 KiB; - for standard input; a symbolic link, a FIFO or a
folder is refused):

  {"items": [{"change": "chg_ab12", "kind": "respond_pr", "group": "req-7"},
             {"change": "chg_cd34", "kind": "respond_pr", "group": "req-7"}],
   "reason": "Both answer the test review; please send them together."}

change is read as approval show's <change>; kind is one of publish_pr, respond_pr,
merge_pr, review_pr, edit_pr and link_pr; group is optional (A-Z a-z 0-9 . _ -, up to
64). reason is optional: up to 500 characters and 20 lines, only why you ask for this
approval (not an approval of a plan). Control characters are refused; invisible ones
are kept in a visible form (⟨U+202E⟩). The writer is agent:cli. Nothing reaches GitHub.

When any item is refused (its screen does not open, a change twice, the same contents
waiting in another group), the whole call is refused naming which item, and nothing is
written. The exit code is 2 for the input's form (the file, the JSON, the items' kind or
group, the reason), 1 otherwise.

--json prints {"group_id", "items": [{"n", "change_id", "kind", "group", "web_path"}],
"reason_kept", "next_action"}: the same as the MCP tool group_approvals.`,
		Example: `  yugao approval group --file group.json
  yugao approval group --file - --json < group.json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !cmd.Flags().Changed("file") || file == "" {
				return &ExitError{Code: ExitUsage, Err: i18n.Errorf(tGroupFileNone)}
			}
			in, err := readGroupFile(cmd, file)
			if err != nil {
				return &ExitError{Code: ExitUsage, Err: err}
			}
			in.Lane = LaneOf(cmd)
			return c.run(cmd, func(s *Services) error {
				made, err := s.Review.GroupApprovals(cmd.Context(), by, in)
				if err != nil {
					return groupError(err)
				}
				if asJSON {
					return writeJSON(cmd, made)
				}
				writeGroupCreated(out(cmd), Lang(cmd), made)
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "the group's JSON (- for standard input; up to 64 KiB)")
	cmd.Flags().BoolVar(&asJSON, "json", false, jsonHelp)
	return cmd
}

// readGroupFile reads --file (a regular file not followed through a link, or standard
// input), at most maxGroupFile bytes, and decodes it strictly.
func readGroupFile(cmd *cobra.Command, file string) (app.GroupInput, error) {
	var data []byte
	if file == "-" {
		b, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), maxGroupFile+1))
		if err != nil {
			return app.GroupInput{}, i18n.Errorf(tGroupFileRead, err)
		}
		if len(b) > maxGroupFile {
			return app.GroupInput{}, i18n.Errorf(tGroupFileLarge, maxGroupFile)
		}
		data = b
	} else {
		large, kind, changed := i18n.Errorf(tGroupFileLarge, maxGroupFile), i18n.Errorf(tGroupFileKind), i18n.Errorf(tGroupFileChanged)
		b, _, err := safefile.Read(file, safefile.Policy{Max: maxGroupFile,
			Errors: safefile.Errors{Link: kind, NotRegular: kind, Swapped: changed, TooLarge: large}})
		switch {
		case errors.Is(err, large) || errors.Is(err, kind) || errors.Is(err, changed):
			return app.GroupInput{}, err
		case err != nil:
			// The system's words (no such file, no permission) without the path given.
			var pe *fs.PathError
			if errors.As(err, &pe) {
				err = pe.Err
			}
			return app.GroupInput{}, i18n.Errorf(tGroupFileRead, err)
		}
		data = b
	}
	// Invalid UTF-8 is refused before JSON would make it U+FFFD (design-store.md 4 章).
	if !utf8.Valid(data) {
		return app.GroupInput{}, i18n.Errorf(tGroupFileJSON, i18n.Errorf(tJSONBadUTF8))
	}
	var g groupFile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&g); err != nil {
		return app.GroupInput{}, i18n.Errorf(tGroupFileJSON, jsonWhy(err))
	}
	// Nothing but space after the object: not another value, nor a ] or } that More
	// would not see.
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return app.GroupInput{}, i18n.Errorf(tGroupFileJSON, i18n.Errorf(tJSONTrailing))
	}
	in := app.GroupInput{Items: make([]review.GroupItemIn, len(g.Items)), Reason: g.Reason}
	for i, it := range g.Items {
		in.Items[i] = review.GroupItemIn{Change: it.Change, Kind: it.Kind, Label: it.Group}
	}
	return in, nil
}

// jsonWhy is why the JSON was refused, without quoting the file's strings: the kind of
// error and where.
func jsonWhy(err error) error {
	var se *json.SyntaxError
	var te *json.UnmarshalTypeError
	switch {
	case errors.As(err, &se):
		return i18n.Errorf(tJSONSyntax, se.Offset)
	case errors.As(err, &te):
		return i18n.Errorf(tJSONType, termsafe.Clip(te.Field, 64))
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return i18n.Errorf(tJSONCut)
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		return i18n.Errorf(tJSONUnknown)
	}
	return i18n.Errorf(tJSONOther)
}

// groupError words the use case's refusal: a field of the JSON as the MCP tool names it,
// the input's form with exit code 2.
func groupError(err error) error {
	var ie *app.InputError
	if !errors.As(err, &ie) {
		return err
	}
	fe := &groupFieldError{field: ie.Field, err: ie.Err}
	for _, f := range formErrors {
		if errors.Is(err, f) {
			return &ExitError{Code: ExitUsage, Err: fe}
		}
	}
	return fe
}

var (
	tGroupListHead   = i18n.New("◆ 組 %s  %s  %s  %d 件", "◆ group %s  %s  %s  %d items")
	tGroupListHasWhy = i18n.New("(理由あり)", "(with a reason)")
	tGroupShowHead   = i18n.New("組 %s の [%d]", "item [%[2]d] of group %[1]s")
	tGroupShowWhy    = i18n.New("承認してほしい理由 (%s が書いた文):", "Why it asks for approval (written by %s):")
	tGroupCountWait  = i18n.New("承認待ち %d", "waiting %d")
	tGroupCountExcl  = i18n.New("外した %d", "excluded %d")
	tGroupCountSent  = i18n.New("送った %d", "sent %d")
	tGroupCountFail  = i18n.New("失敗 %d", "failed %d")
	tGroupCountAppr  = i18n.New("送っている %d", "sending %d")
	tGroupStWaiting  = i18n.New("承認待ち", "waiting")
	tGroupStExcluded = i18n.New("外した", "excluded")
	tGroupStChanged  = i18n.New("中身が変わった", "changed")
	tGroupStBlocked  = i18n.New("開かない", "blocked")
	tGroupStSending  = i18n.New("送っている", "sending")
	tGroupStSent     = i18n.New("送った", "sent")
	tGroupStHeld     = i18n.New("保留", "held")
	tGroupStFailed   = i18n.New("失敗", "failed")
	tGroupStGone     = i18n.New("なくなった", "gone")
)

// tGroupStateNames are the items' states' names.
var tGroupStateNames = map[string]i18n.Text{
	string(review.GroupWaiting): tGroupStWaiting, string(review.GroupExcluded): tGroupStExcluded,
	string(review.GroupChanged): tGroupStChanged, string(review.GroupBlocked): tGroupStBlocked,
	string(review.GroupSending): tGroupStSending, string(review.GroupSent): tGroupStSent,
	string(review.GroupHeld): tGroupStHeld, string(review.GroupFailed): tGroupStFailed, string(review.GroupGone): tGroupStGone,
}

// shortGroupID is a group's id as the lines show it (design-ui.md 3.2): grp_ and 4.
func shortGroupID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// groupStateName is an item's state in l ("?" for one not known).
func groupStateName(l i18n.Lang, state string) string {
	if t, ok := tGroupStateNames[state]; ok {
		return t.In(l)
	}
	return "?"
}

// groupListLine is a group's line of approval list (design-ui.md 3.2): its writer, when,
// its items counted by state, and whether it has a reason, never the reason.
func groupListLine(l i18n.Lang, g readmodel.ApprovalGroupSummary) string {
	s := tGroupListHead.F(l, shortGroupID(g.ID), oneLine(g.CreatedBy), g.CreatedAt.Local().Format("01/02 15:04"), g.Items)
	if g.Lane != "" {
		s = laneTag(g.Lane) + " " + s // the group's lane (#221)
	}
	for _, c := range []struct {
		n int
		t i18n.Text
	}{{g.Waiting, tGroupCountWait}, {g.Excluded, tGroupCountExcl}, {g.Approved - g.Sent - g.Failed, tGroupCountAppr},
		{g.Sent, tGroupCountSent}, {g.Failed, tGroupCountFail}} {
		if c.n > 0 {
			s += "  " + c.t.F(l, c.n)
		}
	}
	if g.HasRationale {
		s += "  " + tGroupListHasWhy.In(l)
	}
	return s
}

// writeScreenGroup writes the group screen s of change waits in (design-ui.md 3.2): which
// item it is, its state, the writer and when, the reason whole with │ at each line's
// head under the writer's name, and the other items.
func writeScreenGroup(w io.Writer, l i18n.Lang, change string, s readmodel.ApprovalScreen) {
	g := s.ApprovalGroup
	if g == nil {
		return
	}
	n := 0
	for _, it := range g.Items {
		if it.ChangeID == change && it.Kind == s.Kind {
			n = it.N
		}
	}
	head := tGroupShowHead.F(l, shortGroupID(g.ID), n)
	if g.Label != "" {
		head += " (" + g.Label + ")"
	}
	by := oneLine(g.CreatedBy)
	fmt.Fprintf(w, "  %s  %s  %s  %s\n", head, groupStateName(l, g.State), by, g.CreatedAt.Local().Format("2006-01-02 15:04"))
	if g.Rationale != "" {
		fmt.Fprintln(w, "  "+tGroupShowWhy.F(l, by))
		for ln := range strings.SplitSeq(g.Rationale.String(), "\n") {
			fmt.Fprintln(w, "    │ "+ln)
		}
	}
	for _, it := range g.Items {
		if it.N == n {
			continue
		}
		line := fmt.Sprintf("    [%d] %s %s", it.N, it.ChangeID, it.Kind)
		if it.Group != "" {
			line += " (" + it.Group + ")"
		}
		fmt.Fprintln(w, line+" "+groupStateName(l, it.State))
	}
}

// writeGroupCreated writes the group made as short lines (design-ui.md 3.1).
func writeGroupCreated(w io.Writer, l i18n.Lang, g readmodel.GroupCreated) {
	reason := tGroupNoReason.In(l)
	if g.ReasonKept {
		reason = tGroupReasonKept.In(l)
	}
	fmt.Fprintln(w, tGroupMade.F(l, g.GroupID, len(g.Items), reason))
	for _, it := range g.Items {
		line := fmt.Sprintf("  [%d] %s %s", it.N, it.ChangeID, it.Kind)
		if it.Group != "" {
			line += " (" + it.Group + ")"
		}
		fmt.Fprintln(w, line)
	}
	fmt.Fprintln(w, tGroupMadeNext.In(l))
}

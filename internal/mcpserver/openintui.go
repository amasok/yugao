package mcpserver

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// open_in_tui (Issue #217, openspec/changes/archive/2026-12-18-tui-open design.md 6 章): a place of the
// server's repository given to the user's running `yugao tui` through its socket, as
// `yugao tui open` gives it. The TUI only keeps it (an agent's place never moves the
// screen): the user goes there with ctrl+o. Nothing is written to a store, nothing is
// approved, and it is not counted as a write. approvals (#221, approval-lane design-ui.md
// 2.2) gives the TUI's section 4 instead, narrowed to approvals_lane (else the server's
// lane): it names no repository, and shows only what the TUI shows the user anyway.

// OpenInTUIInput is open_in_tui's input: the place (target, or approvals), whether its
// confirmation screen is opened, and which TUI (lane or to_pid, at most one). It takes no
// path or folder.
type OpenInTUIInput struct {
	RepoArg
	Target        string `json:"target,omitempty" jsonschema:"開く先: <owner/name>:<変更の id かブランチ> か <owner/name>#<PR の番号>。owner/name はこのサーバーのリポジトリ (repo を渡したときはそのリポジトリ) だけ。300 バイトまで。approvals とどちらか 1 つ"`
	Approval      bool   `json:"approval,omitempty" jsonschema:"true: その変更の承認の確認画面を開く (承認はしない。承認するのは利用者)。target とだけ使える"`
	Approvals     bool   `json:"approvals,omitempty" jsonschema:"true: TUI の 4 承認待ちを開く (target の代わり。リポジトリは選ばない)"`
	ApprovalsLane string `json:"approvals_lane,omitempty" jsonschema:"approvals のときの 4 承認待ちの絞り (レーン)。省くと起動のレーン (yugao mcp --lane・YUGAO_LANE)、それも無ければ絞りを変えない。approvals とだけ使える"`
	Lane          string `json:"lane,omitempty" jsonschema:"yugao tui --lane でレーンを付けた TUI に渡す (ほかの TUI にはつながない)。利用者に言われたときだけ渡す。to_pid と一緒には使えない"`
	ToPID         int    `json:"to_pid,omitempty" jsonschema:"この pid の TUI か、親がこの pid の TUI に渡す (多重化ツールのペインのシェル)。lane と一緒には使えない"`
}

// TUIOpenRequest is a place given to a running TUI by open_in_tui (Server.OpenInTUI): a
// target, or section 4 (Approvals) narrowed to ApprovalsLane ("" as it is).
type TUIOpenRequest struct {
	Target        string
	Approval      bool
	Approvals     bool
	ApprovalsLane string
	Lane          string
	ToPID         int
	// From is mcp:<the client's name>.
	From string
}

var (
	tOpenLaneAndTo = i18n.New("lane と to_pid は一緒に使えません", "Pass lane or to_pid, not both")
	tOpenBadLane   = i18n.New("lane は英数字で始まり、英数字と - _ . の 64 字までです",
		"lane is a letter or digit first, then letters, digits and - _ . up to 64")
	tOpenBadTo         = i18n.New("to_pid は正の数で渡してください", "Pass to_pid as a positive number")
	tOpenOneOf         = i18n.New("target と approvals のどちらか 1 つを渡してください", "Pass one of target and approvals")
	tOpenApprovalsWith = i18n.New("approvals は approval・repo と一緒には使えません (4 承認待ちはリポジトリを選びません)",
		"approvals cannot be used with approval or repo (section 4 chooses no repository)")
	tOpenLaneOnlyWith = i18n.New("approvals_lane は approvals とだけ使えます", "approvals_lane goes with approvals only")
	tOpenBadApprLane  = i18n.New("approvals_lane は英数字で始まり、英数字と - _ . の 64 字までです",
		"approvals_lane is a letter or digit first, then letters, digits and - _ . up to 64")
)

func (s *Server) addOpenInTUI(srv *mcp.Server) {
	addTool(s, srv, &mcp.Tool{Name: "open_in_tui",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: new(false), IdempotentHint: true, OpenWorldHint: new(false)},
		Description: "利用者の yugao tui に開く先を知らせる。画面は利用者が ctrl+o を押したときだけ移る。承認はできない。" +
			"このリポジトリの変更か PR だけ (target の owner/name が違えば reason: refused・detail: not_allowed)。" +
			"approvals: true なら変更の代わりに 4 承認待ちを、approvals_lane (省くと起動のレーン) で絞って開く。store に書かず、書き込みに数えない。" +
			"答えは yugao tui open --json と同じ形: 届けば delivered: true・state (held など)、届かなければ delivered: false と reason (not_running・not_answering・refused) と detail。" +
			"届かなくてもエラーにはしない。TUI が動いていなければ、利用者に yugao tui を起動してもらう。"},
		false, s.openInTUI)
}

// openInTUI checks the place is of the server's repository (or of repo's: the scope the
// approval list reads), then gives it to the running TUI as `yugao tui open` does.
// Section 4 (approvals) is given with no such check: it names no repository.
func (s *Server) openInTUI(ctx context.Context, by actor.Actor, in OpenInTUIInput) (readmodel.TUIOpened, error) {
	switch {
	case in.Lane != "" && in.ToPID != 0:
		return readmodel.TUIOpened{}, i18n.Errorf(tOpenLaneAndTo)
	case in.Lane != "" && !review.ValidLane(in.Lane):
		return readmodel.TUIOpened{}, i18n.Errorf(tOpenBadLane)
	case in.ToPID < 0:
		return readmodel.TUIOpened{}, i18n.Errorf(tOpenBadTo)
	case (in.Target == "") == !in.Approvals:
		return readmodel.TUIOpened{}, i18n.Errorf(tOpenOneOf)
	case in.Approvals && (in.Approval || in.Repo != ""):
		return readmodel.TUIOpened{}, i18n.Errorf(tOpenApprovalsWith)
	case in.ApprovalsLane != "" && !in.Approvals:
		return readmodel.TUIOpened{}, i18n.Errorf(tOpenLaneOnlyWith)
	case in.ApprovalsLane != "" && !review.ValidLane(in.ApprovalsLane):
		return readmodel.TUIOpened{}, i18n.Errorf(tOpenBadApprLane)
	}
	from := "mcp:" + strings.TrimPrefix(string(by), "agent:mcp:")
	if in.Approvals {
		lane := in.ApprovalsLane
		if lane == "" {
			lane = string(s.Lane) // the server's lane (checked when it started)
		}
		if s.OpenInTUI == nil {
			return readmodel.TUIOpened{V: 1, Reason: "not_running", Lane: in.Lane}, nil
		}
		out, err := s.OpenInTUI(ctx, TUIOpenRequest{Approvals: true, ApprovalsLane: lane, Lane: in.Lane, ToPID: in.ToPID, From: from})
		return s.narrowOpened(ctx, out, err)
	}
	t, err := readmodel.ParseRemoteTarget(in.Target)
	if err != nil {
		return readmodel.TUIOpened{}, err
	}
	notAllowed := readmodel.TUIOpened{V: 1, Reason: "refused", Detail: "not_allowed", Lane: in.Lane}
	f, err := s.readFace(ctx, in.Repo)
	if err != nil {
		return readmodel.TUIOpened{}, err
	}
	if f.ApprovalList == nil {
		return notAllowed, nil
	}
	list, err := f.ApprovalList.List(ctx, "")
	if err != nil {
		return readmodel.TUIOpened{}, err
	}
	if len(list.Repos) == 0 || list.Unscoped > 0 || list.Repos[0].Scope == "" || !strings.EqualFold(list.Repos[0].Scope, t.Scope) {
		return notAllowed, nil
	}
	if s.OpenInTUI == nil {
		return readmodel.TUIOpened{V: 1, Reason: "not_running", Lane: in.Lane}, nil
	}
	out, err := s.OpenInTUI(ctx, TUIOpenRequest{Target: in.Target, Approval: in.Approval, Lane: in.Lane, ToPID: in.ToPID,
		From: from})
	return s.narrowOpened(ctx, out, err)
}

// narrowOpened keeps an agent from reading more than the server reads (approval-lane
// design-ui.md 2.2): the TUI chosen (by approvals, which names no repository, or by
// to_pid) may run in a repository outside the server's (its own and [mcp] repos'). Then
// its scope and folder are left out, and only whether it was given, its state, its pid
// and its lane (and why not) are told.
func (s *Server) narrowOpened(ctx context.Context, out readmodel.TUIOpened, err error) (readmodel.TUIOpened, error) {
	if err != nil || (out.Scope == nil && out.TUI == nil) {
		return out, err
	}
	reach := out.Scope == nil || s.inReach(ctx, *out.Scope)
	if out.TUI != nil {
		reach = reach && s.inReach(ctx, out.TUI.Scope)
	}
	if reach {
		return out, nil
	}
	return readmodel.TUIOpened{V: out.V, Delivered: out.Delivered, State: out.State, Reason: out.Reason,
		Detail: out.Detail, PID: out.PID, Lane: out.Lane}, nil
}

// inReach reports whether scope (owner/name) is a repository the server reads: its own,
// or one of [mcp] repos. "" (no repository) is not.
func (s *Server) inReach(ctx context.Context, scope string) bool {
	if scope == "" {
		return false
	}
	if f, err := s.readFace(ctx, ""); err == nil && f.ApprovalList != nil {
		list, err := f.ApprovalList.List(ctx, "")
		if err == nil && len(list.Repos) > 0 && list.Unscoped == 0 && strings.EqualFold(list.Repos[0].Scope, scope) {
			return true
		}
	}
	if s.reposOn() {
		list, err := s.Repos.List(ctx)
		if err != nil {
			return false
		}
		for _, r := range list.Repos {
			if r.Scope != "" && strings.EqualFold(r.Scope, scope) {
				return true
			}
		}
	}
	return false
}

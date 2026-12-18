package mcpserver

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// open_in_tui (Issue #217, openspec/changes/archive/2026-12-18-tui-open design.md 6 章): a place of the
// server's repository given to the user's running `yugao tui` through its socket, as
// `yugao tui open` gives it. The TUI only keeps it (an agent's place never moves the
// screen): the user goes there with ctrl+o. Nothing is written to a store, nothing is
// approved, and it is not counted as a write.

// OpenInTUIInput is open_in_tui's input: the place, whether its confirmation screen is
// opened, and which TUI (name or to_pid, at most one). It takes no path or folder.
type OpenInTUIInput struct {
	RepoArg
	Target   string `json:"target" jsonschema:"開く先: <owner/name>:<変更の id かブランチ> か <owner/name>#<PR の番号>。owner/name はこのサーバーのリポジトリ (repo を渡したときはそのリポジトリ) だけ。300 バイトまで"`
	Approval bool   `json:"approval,omitempty" jsonschema:"true: その変更の承認の確認画面を開く (承認はしない。承認するのは利用者)"`
	Name     string `json:"name,omitempty" jsonschema:"yugao tui --name で名前を付けた TUI に渡す (ほかの TUI にはつながない)。to_pid と一緒には使えない"`
	ToPID    int    `json:"to_pid,omitempty" jsonschema:"この pid の TUI か、親がこの pid の TUI に渡す (多重化ツールのペインのシェル)。name と一緒には使えない"`
}

// TUIOpenRequest is a place given to a running TUI by open_in_tui (Server.OpenInTUI).
type TUIOpenRequest struct {
	Target   string
	Approval bool
	Name     string
	ToPID    int
	// From is mcp:<the client's name>.
	From string
}

var (
	tOpenNameAndTo = i18n.New("name と to_pid は一緒に使えません", "Pass name or to_pid, not both")
	tOpenBadName   = i18n.New("name は英数字と . _ - の 64 字までです", "name is letters, digits, '.', '_' and '-', at most 64")
	tOpenBadTo     = i18n.New("to_pid は正の数で渡してください", "Pass to_pid as a positive number")
)

func (s *Server) addOpenInTUI(srv *mcp.Server) {
	addTool(s, srv, &mcp.Tool{Name: "open_in_tui",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: new(false), IdempotentHint: true, OpenWorldHint: new(false)},
		Description: "利用者の yugao tui に開く先を知らせる。画面は利用者が ctrl+o を押したときだけ移る。承認はできない。" +
			"このリポジトリの変更か PR だけ (target の owner/name が違えば reason: refused・detail: not_allowed)。store に書かず、書き込みに数えない。" +
			"答えは yugao tui open --json と同じ形: 届けば delivered: true・state (held など)、届かなければ delivered: false と reason (not_running・not_answering・refused) と detail。" +
			"届かなくてもエラーにはしない。TUI が動いていなければ、利用者に yugao tui を起動してもらう。"},
		false, s.openInTUI)
}

// openInTUI checks the place is of the server's repository (or of repo's: the scope the
// approval list reads), then gives it to the running TUI as `yugao tui open` does.
func (s *Server) openInTUI(ctx context.Context, by actor.Actor, in OpenInTUIInput) (readmodel.TUIOpened, error) {
	switch {
	case in.Name != "" && in.ToPID != 0:
		return readmodel.TUIOpened{}, i18n.Errorf(tOpenNameAndTo)
	case in.Name != "" && !readmodel.ValidTUIName(in.Name):
		return readmodel.TUIOpened{}, i18n.Errorf(tOpenBadName)
	case in.ToPID < 0:
		return readmodel.TUIOpened{}, i18n.Errorf(tOpenBadTo)
	}
	t, err := readmodel.ParseRemoteTarget(in.Target)
	if err != nil {
		return readmodel.TUIOpened{}, err
	}
	notAllowed := readmodel.TUIOpened{V: 1, Reason: "refused", Detail: "not_allowed", Name: in.Name}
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
		return readmodel.TUIOpened{V: 1, Reason: "not_running", Name: in.Name}, nil
	}
	return s.OpenInTUI(ctx, TUIOpenRequest{Target: in.Target, Approval: in.Approval, Name: in.Name, ToPID: in.ToPID,
		From: "mcp:" + strings.TrimPrefix(string(by), "agent:mcp:")})
}

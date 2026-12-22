package mcpserver

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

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
	Target        string `json:"target,omitempty" jsonschema:"target"`
	Approval      bool   `json:"approval,omitempty" jsonschema:"approval"`
	Approvals     bool   `json:"approvals,omitempty" jsonschema:"approvals"`
	ApprovalsLane string `json:"approvals_lane,omitempty" jsonschema:"approvals_lane"`
	Lane          string `json:"lane,omitempty" jsonschema:"tui_lane"`
	ToPID         int    `json:"to_pid,omitempty" jsonschema:"to_pid"`
	// Tab opens target on that tab of the TUI (agent only: agent-watch design-status.md
	// 12 章); not with approval, approvals nor web.
	Tab string `json:"tab,omitempty" jsonschema:"tui_tab"`
	// Web opens target's approval screen in the user's browser through the running
	// cross-repo `yugao web` instead (openspec/changes/archive/2026-12-21-mcp-tool-groups design-text.md 1 章).
	Web bool `json:"web,omitempty" jsonschema:"web"`
}

// With web: true (design-text.md 1 章, formerly open_approval_page): the screen of a
// change waiting for approval of the server's repository (or repo's), opened in the
// user's browser by the running cross-repo `yugao web` itself, through its socket. The
// server never gets the URL or its token; the agent cannot approve (the user's Touch ID
// is needed). It does not start a web, and is not counted as a write.

// tabAgent is the one tab open_in_tui's tab takes (tuiopen.TabAgent).
const tabAgent = "agent"

// OpenPageGap is the least time between two pages opened by one server.
const OpenPageGap = time.Minute

// ErrWebNotRunning is what Server.OpenPage returns when no cross-repo web runs:
// open_in_tui answers it as reason: not_running (design-text.md 1.2), not as an error.
var ErrWebNotRunning = i18n.Errorf(tWebNotRunning)

// pageGate is the time of the last page opened (across the server's repositories).
type pageGate struct {
	mu         sync.Mutex
	last, prev time.Time
}

// take counts a page opened now: false within OpenPageGap of the last.
func (g *pageGate) take(now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if d := now.Sub(g.last); !g.last.IsZero() && d >= 0 && d < OpenPageGap {
		return false
	}
	g.prev, g.last = g.last, now
	return true
}

// giveBack undoes the take of now (the web was not running: design.md D13), so that the
// agent may ask again as soon as the user starts yugao web.
func (g *pageGate) giveBack(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.last.Equal(now) {
		g.last = g.prev
	}
}

// TUIOpenRequest is a place given to a running TUI by open_in_tui (Server.OpenInTUI): a
// target, or section 4 (Approvals) narrowed to ApprovalsLane ("" as it is).
type TUIOpenRequest struct {
	Target        string
	Approval      bool
	Approvals     bool
	ApprovalsLane string
	// Tab is the tab target is opened on ("" its overview, or agent).
	Tab   string
	Lane  string
	ToPID int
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
	tOpenWebWith = i18n.New("web は target・repo とだけ使えます", "web goes with target and repo only")
	tOpenBadTab  = i18n.New("tab は agent だけです", "tab takes agent only")
	tOpenTabWith = i18n.New("tab は target とだけ使えます (approval・approvals とは使えません)",
		"tab goes with target only (not with approval or approvals)")
	tOpenWebTarget = i18n.New("web: true の target は <owner/name>:<change> です",
		"web: true takes a target of <owner/name>:<change>")
	tOpenPageSoon = i18n.New("承認の画面を開くのは 1 分に 1 回までです。少し待ってください",
		"An approval screen can be opened at most once a minute. Wait a little")
	tNotWaiting = i18n.New("その変更は、このリポジトリで承認を待っていません (list_approvals の change_id で、web_path のあるものを渡してください)",
		"That change is not waiting for approval in this repository (pass a change_id of list_approvals that has a web_path)")
	tWaitingUnread = i18n.New("このリポジトリの承認待ちを読めませんでした: %s", "The approvals waiting in this repository could not be read: %s")
	tWebNotRunning = i18n.New("yugao web が動いていません", "yugao web is not running")

	errOpenPageSoon = i18n.Errorf(tOpenPageSoon)
	errNotWaiting   = i18n.Errorf(tNotWaiting)
)

func (s *Server) addOpenInTUI(srv *mcp.Server) {
	addTool(s, srv, &mcp.Tool{Name: "open_in_tui",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: new(false), IdempotentHint: true, OpenWorldHint: new(false)},
		Description: dOpenInTUI.F(s.Lang)},
		false, s.openInTUI)
}

// openInTUI checks the place is of the server's repository (or of repo's: the scope the
// approval list reads), then gives it to the running TUI as `yugao tui open` does.
// Section 4 (approvals) is given with no such check: it names no repository.
func (s *Server) openInTUI(ctx context.Context, by actor.Actor, in OpenInTUIInput) (readmodel.TUIOpened, error) {
	if in.Web {
		return s.openInWeb(ctx, in)
	}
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
	case in.Tab != "" && (in.Approval || in.Approvals):
		return readmodel.TUIOpened{}, i18n.Errorf(tOpenTabWith)
	case in.Tab != "" && in.Tab != tabAgent:
		return readmodel.TUIOpened{}, i18n.Errorf(tOpenBadTab)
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
	out, err := s.OpenInTUI(ctx, TUIOpenRequest{Target: in.Target, Approval: in.Approval, Tab: in.Tab, Lane: in.Lane,
		ToPID: in.ToPID, From: from})
	return s.narrowOpened(ctx, out, err)
}

// openInWeb is open_in_tui with web: true (design-text.md 1.2): it looks the change up
// among the approvals waiting of the server's repository, or of the one the user allowed
// that repo names (its web_path, of the registration's scope), then asks the running web
// to open it. Not running is an answer, not an error, and gives the minute back.
func (s *Server) openInWeb(ctx context.Context, in OpenInTUIInput) (readmodel.TUIOpened, error) {
	if in.Approval || in.Approvals || in.ApprovalsLane != "" || in.Lane != "" || in.ToPID != 0 || in.Tab != "" {
		return readmodel.TUIOpened{}, i18n.Errorf(tOpenWebWith)
	}
	t, err := readmodel.ParseRemoteTarget(in.Target)
	if err != nil {
		return readmodel.TUIOpened{}, err
	}
	if t.Change == "" {
		return readmodel.TUIOpened{}, i18n.Errorf(tOpenWebTarget)
	}
	refused := func(detail string) (readmodel.TUIOpened, error) {
		return readmodel.TUIOpened{V: 1, Reason: "refused", Detail: detail, Via: "web"}, nil
	}
	f, err := s.readFace(ctx, in.Repo)
	if err != nil {
		return readmodel.TUIOpened{}, err
	}
	if f.ApprovalList == nil {
		return refused("not_allowed")
	}
	list, err := f.ApprovalList.List(ctx, "")
	if err != nil {
		return readmodel.TUIOpened{}, err
	}
	if len(list.Repos) == 0 || list.Unscoped > 0 || list.Repos[0].Scope == "" || !strings.EqualFold(list.Repos[0].Scope, t.Scope) {
		return refused("not_allowed")
	}
	// A store not read (busy, out of time) lists nothing: whether the change waits is not known.
	if r := list.Repos[0]; r.Status != readmodel.CrossOK {
		return readmodel.TUIOpened{}, i18n.Errorf(tWaitingUnread, r.Reason)
	}
	found, path := false, ""
	for _, it := range list.Approvals {
		if it.ChangeID == t.Change {
			found = true
			if it.WebPath != "" {
				path = it.WebPath
				break
			}
		}
	}
	switch {
	case !found:
		return readmodel.TUIOpened{}, errNotWaiting
	case path == "":
		return refused("no_web_path")
	case s.OpenPage == nil:
		return refused("off")
	}
	now := s.Now()
	if !s.pages.take(now) {
		return readmodel.TUIOpened{}, errOpenPageSoon
	}
	if err := s.OpenPage(ctx, path); err != nil {
		if errors.Is(err, ErrWebNotRunning) {
			s.pages.giveBack(now)
			return readmodel.TUIOpened{V: 1, Reason: "not_running", Via: "web"}, nil
		}
		return readmodel.TUIOpened{}, err
	}
	return readmodel.TUIOpened{V: 1, Delivered: true, State: "opened", Via: "web"}, nil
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

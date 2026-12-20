package mcpserver

import (
	"context"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// open_approval_page (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 5 章): the screen of a
// change of the server's repository, opened in the user's browser by the running
// cross-repo `yugao web` itself, through its socket. The server never gets the URL or its
// token; the agent cannot approve (the user's Touch ID is needed). It does not start a
// web, and is not counted as a write.

// OpenPageInput is open_approval_page's input: the change, and the repository the user
// allowed (repo). It takes no path, scope or URL.
type OpenPageInput struct {
	RepoArg
	Change string `json:"change" jsonschema:"change_page"`
}

// OpenPageResult is open_approval_page's result: whether it opened, nothing else.
type OpenPageResult struct {
	Opened bool `json:"opened"`
}

// OpenPageGap is the least time between two pages opened by one server.
const OpenPageGap = time.Minute

var (
	tNoOpenPage = i18n.New("このサーバーでは承認の画面を開けません ([web_approval] enabled が無効です)",
		"This server cannot open approval screens ([web_approval] enabled is off)")
	tOpenPageSoon = i18n.New("承認の画面を開くのは 1 分に 1 回までです。少し待ってください",
		"An approval screen can be opened at most once a minute. Wait a little")
	tNotWaiting = i18n.New("その変更は、このリポジトリで承認を待っていません (list_approvals の change_id で、web_path のあるものを渡してください)",
		"That change is not waiting for approval in this repository (pass a change_id of list_approvals that has a web_path)")

	errNoOpenPage   = i18n.Errorf(tNoOpenPage)
	errOpenPageSoon = i18n.Errorf(tOpenPageSoon)
	errNotWaiting   = i18n.Errorf(tNotWaiting)
)

// pageGate is the time of the last page opened.
type pageGate struct {
	mu   sync.Mutex
	last time.Time
}

// take counts a page opened now: false within OpenPageGap of the last.
func (g *pageGate) take(now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if d := now.Sub(g.last); !g.last.IsZero() && d >= 0 && d < OpenPageGap {
		return false
	}
	g.last = now
	return true
}

func (s *Server) addOpenPage(srv *mcp.Server) {
	addTool(s, srv, &mcp.Tool{Name: "open_approval_page",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: new(false), IdempotentHint: true, OpenWorldHint: new(false)},
		Description: dOpenApprovalPage.F(s.Lang)},
		false, s.openApprovalPage)
}

// openApprovalPage looks the change up among the approvals waiting of the server's
// repository, or of the one the user allowed that repo names (its web_path, of the
// registration's scope: openspec/changes/archive/2026-12-15-mcp-repos design.md 9 章), then asks the web to
// open it.
func (s *Server) openApprovalPage(ctx context.Context, _ actor.Actor, in OpenPageInput) (OpenPageResult, error) {
	if s.OpenPage == nil {
		return OpenPageResult{}, errNoOpenPage
	}
	f, err := s.readFace(ctx, in.Repo)
	if err != nil {
		return OpenPageResult{}, err
	}
	if f.ApprovalList == nil {
		return OpenPageResult{}, errNoOpenPage
	}
	list, err := f.ApprovalList.List(ctx, "")
	if err != nil {
		return OpenPageResult{}, err
	}
	path := ""
	for _, it := range list.Approvals {
		if it.ChangeID == in.Change && it.WebPath != "" {
			path = it.WebPath
			break
		}
	}
	if in.Change == "" || path == "" {
		return OpenPageResult{}, errNotWaiting
	}
	if !s.pages.take(s.Now()) {
		return OpenPageResult{}, errOpenPageSoon
	}
	if err := s.OpenPage(ctx, path); err != nil {
		return OpenPageResult{}, err
	}
	return OpenPageResult{Opened: true}, nil
}

package mcpserver

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/domain/actor"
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
	Change string `json:"change" jsonschema:"変更の id (list_approvals の change_id)。このリポジトリの承認を待っている変更だけ"`
}

// OpenPageResult is open_approval_page's result: whether it opened, nothing else.
type OpenPageResult struct {
	Opened bool `json:"opened"`
}

// OpenPageGap is the least time between two pages opened by one server.
const OpenPageGap = time.Minute

var (
	errNoOpenPage   = errors.New("このサーバーでは承認の画面を開けません ([web_approval] enabled が無効です)")
	errOpenPageSoon = errors.New("承認の画面を開くのは 1 分に 1 回までです。少し待ってください")
	errNotWaiting   = errors.New("その変更は、このリポジトリで承認を待っていません (list_approvals の change_id で、web_path のあるものを渡してください)")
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
		Description: "利用者のブラウザで、このリポジトリの変更の承認の画面を開くだけ (動いている yugao web に頼む。web を起こさない)。承認はできない: 利用者が画面で押して Touch ID を通す。" +
			"開いたことを利用者に伝え、承認を待つ (wait_for_review)。URL は返さない。承認を待っている変更 (list_approvals に web_path があるもの) だけ。1 分に 1 回まで。" +
			"yugao web が動いていなければ、利用者に yugao web を起動してもらう。"},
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

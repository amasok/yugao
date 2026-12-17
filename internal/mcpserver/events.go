package mcpserver

import (
	"context"
	"errors"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// list_events (#197, openspec/changes/archive/2026-12-17-external-tools design.md 4 章): the stores' events
// with the cursor of `yugao events`, read only. It writes nothing and is counted in no
// write limit; a wait is counted as wait_for_review's.

// ListEventsInput is list_events's input. It takes no path: a store is named by the
// cursor's key and epoch only.
type ListEventsInput struct {
	RepoArg
	Since   string `json:"since,omitempty" jsonschema:"前に返った cursor (yugao events の行の cursor と同じ形)。省くと今から: wait_sec が 0 なら今の cursor だけを返す"`
	WaitSec *int   `json:"wait_sec,omitempty" jsonschema:"0〜600 (既定 0)。0 より大きければ、出来事が 1 つ来るまでその秒数まで待つ"`
	Limit   *int   `json:"limit,omitempty" jsonschema:"返す行の数の上限 (1〜500、既定 200)"`
}

// The bounds of list_events's input.
const (
	maxEventLines     = 500
	defaultEventLines = 200
)

var (
	errEventsWait   = errors.New("wait_sec は 0〜600 です")
	errEventsLimit  = errors.New("limit は 1〜500 です")
	errEventsSince  = errors.New("since はカーソルの形ではありません (前に返った cursor を渡してください)")
	errNoEventsRead = errors.New("このサーバーでは出来事を読めません")
)

func (s *Server) addEvents(srv *mcp.Server) {
	addTool(s, srv, &mcp.Tool{Name: "list_events", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)},
		Description: "読むだけ。store の出来事 (thread_handed: ユーザーがスレッドを渡した・approval_queued: 承認待ちになった・approval_sent: 送った・approval_rejected: 捨てた・approval_failed: 送れなかった・agent_request: ユーザーが agent に頼んだ) を、cursor の続きから返す。" +
			"since を省くと今の cursor だけを返す (wait_sec を渡すと今より後を待つ)。返った cursor を残して次の since に渡すと、取りこぼさず 2 度も返さない。" +
			"events の 1 つは yugao events --jsonl の 1 行と同じ形 ({v, cursor, at, kind, repo, change, number, approval, reason, request, request_kind, count, by, summary}。無い欄は出さない)。kind: gap は出来事が消えた (store を作り直した・古いものを消した) ことで、get_status を読み直す。" +
			"more: true なら cursor から続きを読む。中身 (本文・頼みごとの一言・エラーの文) は出さない: 頼みごとは wait_for_request と take_request で、スレッドは list_threads で読む。" +
			"範囲はこのサーバーのリポジトリ ([mcp] repos では repo。省くとサーバーのリポジトリ、リポジトリの外では許したもの全部)。GitHub の新着は出さない (get_status の reviews)。"},
		false, s.listEvents)
}

// listEvents reads the events after in.Since. The input is checked before any store is
// read.
func (s *Server) listEvents(ctx context.Context, _ actor.Actor, in ListEventsInput) (readmodel.EventList, error) {
	wait := 0
	if in.WaitSec != nil {
		wait = *in.WaitSec
		if wait < 0 || wait > int(app.MaxEventWait/time.Second) {
			return readmodel.EventList{}, &app.InputError{Field: "wait_sec", Err: errEventsWait}
		}
	}
	limit := defaultEventLines
	if in.Limit != nil {
		limit = *in.Limit
		if limit < 1 || limit > maxEventLines {
			return readmodel.EventList{}, &app.InputError{Field: "limit", Err: errEventsLimit}
		}
	}
	if in.Since != "" {
		if _, err := readmodel.ParseCursor(in.Since); err != nil {
			return readmodel.EventList{}, &app.InputError{Field: "since", Err: errEventsSince}
		}
	}
	ev, err := s.events(ctx, in.Repo)
	if err != nil {
		return readmodel.EventList{}, err
	}
	if wait > 0 {
		leave, ok := s.busy.enter("wait_for_review", maxWaits)
		if !ok {
			return readmodel.EventList{}, errTooManyWaits
		}
		defer leave()
	}
	p, err := ev.Wait(ctx, in.Since, limit, time.Duration(wait)*time.Second)
	if err != nil {
		return readmodel.EventList{}, err
	}
	return fitEvents(p), nil
}

// events is the reader of the repository repo names, or with repo "" the server's own
// (outside one, every repository allowed, as get_status).
func (s *Server) events(ctx context.Context, repo string) (*app.Events, error) {
	if repo == "" {
		if s.reposOn() && !s.hasHome() {
			return s.Repos.Events(ctx, "")
		}
		if s.Events == nil {
			return nil, errNoEventsRead
		}
		return s.Events, nil
	}
	if !s.reposOn() {
		return nil, ErrRepoArg
	}
	return s.Repos.Events(ctx, repo)
}

// fitEvents is p as a result that fits in maxOutput: the lines that do not fit are left
// for the next call (more, the cursor of the last line kept).
func fitEvents(p app.EventPage) readmodel.EventList {
	of := func(n int) readmodel.EventList {
		out := readmodel.EventList{Events: p.Lines[:n], Cursor: p.Start, More: p.More || n < len(p.Lines)}
		if n > 0 {
			out.Cursor = p.Lines[n-1].Cursor
		}
		if n == len(p.Lines) {
			out.Cursor = p.Cursor
		}
		if out.Events == nil {
			out.Events = []readmodel.EventLine{}
		}
		return out
	}
	fits := func(n int) bool { _, err := result(of(n), maxOutput); return err == nil }
	if fits(len(p.Lines)) {
		return of(len(p.Lines))
	}
	lo, hi := 0, len(p.Lines) // fits(lo); !fits(hi)
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if fits(mid) {
			lo = mid
		} else {
			hi = mid
		}
	}
	return of(lo)
}

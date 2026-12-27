package webui

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The merge of a GitHub stack approved in the browser (openspec/changes/archive/2026-12-25-stacked-prs
// design.md 12 章の C, design-github.md 3.3・3.5): GitHub merges in its own time, so the
// approval's result says it is at it, the server looks again behind (each look is a send),
// and the page reads the result again until it ended. What is left after that (the topmost
// branch GitHub has not let go of, a merge that takes longer) is the look's of each minute
// (cleanAgain).

// A merge is looked at after mergeLookFirst, twice as long each time up to mergeLookMost,
// for mergeLookFor in all.
const (
	mergeLookFirst = time.Second
	mergeLookMost  = 10 * time.Second
	mergeLookFor   = 2 * time.Minute
)

// The results of the merge of a stack.
var (
	tMerging = i18n.New("承認しました → GitHub が merge しています… (この画面を閉じても、結果は裏で見続けます)",
		"approved → GitHub is merging… (the result is still waited for if this page is closed)")
	tMergingStill = i18n.New("承認しました → GitHub がまだ merge しています。yugao web か TUI を開いている間、続きを見ます",
		"approved → GitHub is still merging; it is looked at again while yugao web or the TUI is open")
	tMergedLayers     = i18n.New("承認しました → %s を merge しました", "approved → merged %s")
	tMergedLayersLeft = i18n.New("承認しました → %s を merge しました ・ 残り %d 枚: %s (GitHub が base を変えたら、TUI の b で合わせます)",
		"approved → merged %s · %d left: %s (once GitHub changed the base, align it with b in the TUI)")
	tMergedSome = i18n.New("承認しました → %s だけが merge されました (片付けはしません): %s", "approved → only %s merged (nothing is cleaned up): %s")
	tMergeEnded = i18n.New("承認しました → GitHub の答えが出ました。一覧を読み直して確かめてください", "approved → GitHub answered; read the list again to see what came of it")
	tLogLayers  = i18n.New("yugao web: 残った段を取り込めません: %v", "yugao web: cannot sync the layers left: %v")
)

// stackOf is the stack it merges layers of, nil when it is no such merge.
func stackOf(it sessionItem) *readmodel.MergeStack {
	pv, ok := it.preview.(readmodel.MergePreview)
	if !ok || pv.Stack == nil || pv.Stack.Merging < 1 || pv.Stack.Merging > len(pv.Stack.Layers) {
		return nil
	}
	return pv.Stack
}

// changesOf are the changes the approval of it is of: every layer's that goes in, of a stack,
// and every one's whose pull request it makes.
func changesOf(it sessionItem) []string {
	if pv, ok := it.preview.(readmodel.PublishPreview); ok && pv.Stack != nil && len(pv.Stack.Layers) > 0 {
		var out []string
		for _, x := range pv.Stack.Layers {
			out = append(out, x.ChangeID)
		}
		return out
	}
	s := stackOf(it)
	if s == nil {
		return []string{it.change}
	}
	var out []string
	for _, x := range s.Layers[:s.Merging] {
		out = append(out, x.ChangeID)
	}
	return out
}

func layerNumbers(xs []readmodel.MergeStackLayer) string {
	var out []string
	for _, x := range xs {
		out = append(out, "#"+strconv.Itoa(x.Number))
	}
	return strings.Join(out, ", ")
}

// stackWords is what res says of the merge of the stack of it, and whether GitHub is at it
// still. "": nothing.
func stackWords(l i18n.Lang, it sessionItem, res readmodel.SendResult) (msg string, waits bool) {
	s := stackOf(it)
	if s == nil {
		return "", false
	}
	var in []readmodel.MergeStackLayer
	for _, x := range s.Layers[:s.Merging] {
		if slices.Contains(res.Waiting, x.ChangeID) {
			return tMerging.In(l), true
		}
		if slices.Contains(res.Merged, x.ChangeID) {
			in = append(in, x)
		}
	}
	switch left := s.Layers[s.Merging:]; {
	case len(in) == 0:
		return "", false
	case len(in) < s.Merging:
		return tMergedSome.F(l, layerNumbers(in), res.StopOf(changesOf(it))), false // (it says which did not go in)
	case len(left) > 0:
		return tMergedLayersLeft.F(l, layerNumbers(s.Layers[:s.Merging]), len(left), layerNumbers(left)), false
	}
	return tMergedLayers.F(l, layerNumbers(s.Layers)), false
}

// tidyStack goes on after a stack's merge in repo: the pull requests above are read again,
// and the branches they are no longer on are deleted (the next send). What still waits is
// left to the look of each minute.
func (s *Server) tidyStack(ctx context.Context, repo Repo) []readmodel.CleanupChange {
	release, ok := repo.Use()
	if !ok {
		return nil
	}
	err := repo.Publisher().SyncAbove(ctx, web)
	release()
	if err != nil && ctx.Err() == nil {
		s.logT(tLogLayers, err)
	}
	res, went := s.send(ctx, repo)
	state, _ := went(nil)
	s.lookLater(repo, state == "queued" || res.BranchWaits || len(res.Waiting) > 0)
	return res.Branches
}

// mergesLeft reports whether repo has a stack's merge to go on with that this server did not
// see begin: approved before it was started, or in the TUI.
func (s *Server) mergesLeft(repo Repo) bool {
	release, ok := repo.Use()
	if !ok {
		return false
	}
	defer release()
	left, err := repo.Publisher().MergesLeft(s.ctx)
	if err != nil && s.ctx.Err() == nil {
		s.logT(tLogLayers, err)
	}
	return left
}

// lookLater has the look of each minute send in repo, or no longer.
func (s *Server) lookLater(repo Repo, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !on {
		delete(s.looks, repo)
		return
	}
	if s.looks == nil {
		s.looks = map[Repo]bool{}
	}
	s.looks[repo] = true
}

// follow has the merges idx of items, which GitHub is at, looked at behind, and their
// results in out told as they end. It is called while work is held.
func (s *Server) follow(ctx context.Context, repo Repo, items []sessionItem, idx []int, out *outcome) {
	s.mu.Lock()
	if s.following == nil {
		s.following = map[Repo]int{}
	}
	s.following[repo]++
	s.mu.Unlock()
	unpin := repo.Pin()
	s.work.Add(1)
	go func() {
		defer s.work.Done()
		defer func() {
			if f := s.opt.mergeFollowed; f != nil {
				f()
			}
		}()
		defer unpin()
		defer func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.following[repo]--; s.following[repo] == 0 {
				delete(s.following, repo)
			}
		}()
		wait := s.opt.mergeWait
		if wait == nil {
			wait = waitFor
		}
		every := mergeLookFirst
		for waited := time.Duration(0); waited < mergeLookFor && len(idx) > 0; {
			if wait(ctx, every) != nil {
				return
			}
			waited += every
			every = min(2*every, mergeLookMost)
			idx = s.lookAtMerges(ctx, repo, items, idx, out)
		}
		if len(idx) > 0 {
			s.lookLater(repo, true)
			s.tell(out, func(rs []result) {
				for _, i := range idx {
					rs[i].Waiting, rs[i].Message = false, tMergingStill.In(s.opt.Lang)
				}
			})
		}
	}()
}

// waitFor waits d, or until ctx is done (its error).
func waitFor(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// lookAtMerges sends in repo, which looks at what GitHub was asked to merge, cleans up
// after those of idx that ended and tells how they went: those that did not are given.
func (s *Server) lookAtMerges(ctx context.Context, repo Repo, items []sessionItem, idx []int, out *outcome) (left []int) {
	l := s.opt.Lang
	s.cleanMu.Lock()
	defer s.cleanMu.Unlock()
	res, went := s.send(ctx, repo)
	words, states := map[int]string{}, map[int]string{}
	for _, i := range idx {
		state, msg := went(changesOf(items[i]))
		if states[i] = state; state == "queued" {
			states[i] = "sent"
		}
		w, waits := stackWords(l, items[i], res)
		switch {
		case waits, w == "" && state == "queued": // (or not looked at)
			left = append(left, i)
		case w != "":
			words[i] = w
		case state == "stopped":
			words[i] = tApprovedThen.F(l, msg)
		default: // another send saw it end
			words[i] = tMergeEnded.In(l)
		}
	}
	if len(words) == 0 {
		return left
	}
	branches := append(slices.Clone(res.Branches), s.tidyStack(ctx, repo)...)
	lines := s.cleanedUp(ctx, repo, items, branches)
	s.tell(out, func(rs []result) {
		for i, w := range words {
			rs[i].Waiting, rs[i].Message, rs[i].Cleanup = false, w, lines(i)
			rs[i].SentState = states[i]
		}
	})
	s.stale()
	return left
}

// tell changes out's results by f: a copy of them, as a reader may hold the ones before.
func (s *Server) tell(out *outcome, f func([]result)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rs := slices.Clone(out.results)
	f(rs)
	out.results = rs
}

// resultsOf are out's results as they are now (once out.done is closed).
func (s *Server) resultsOf(out *outcome) []result {
	s.mu.Lock()
	defer s.mu.Unlock()
	return out.results
}

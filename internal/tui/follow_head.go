package tui

import (
	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
)

// Bringing the local branch to GitHub's head after "Update branch" (#419,
// openspec/changes/send-all design-follow.md 3・4 章): only for a change the user has opened,
// or read again with ctrl+r (touch), when its sync ended (followCmd, app.Sync.FollowHeads).
// What stopped it is said in one line, and kept on the head's line of the overview.

var (
	tHeadFollowed = i18n.NewN("GitHub で %s を取り込んだので、手元も進めました (%d コミット)",
		"GitHub took %s in, and the branch here was moved too (%d commit)",
		"GitHub took %s in, and the branch here was moved too (%d commits)")
	tHeadStayAgent = i18n.New("GitHub に新しいコミットがあります。agent の作業が終わったあと、ctrl+r で手元も進めます",
		"GitHub has new commits; once the agent's work is done, ctrl+r moves the branch here too")
	tHeadStayFix = i18n.New("GitHub に新しいコミットがあります。agent の修正 (@f) の結果が残っているので、手元は動かしていません (捨ててから ctrl+r ・ F で見て取り込む)",
		"GitHub has new commits; the agent's fix (@f) is still here, so nothing was moved (discard it and press ctrl+r, or F shows them and takes them in)")
	tHeadStaySending = i18n.New("GitHub に新しいコミットがあります。送り終わっていないものがあるので、手元は動かしていません (片付いてから ctrl+r)",
		"GitHub has new commits; something approved is not sent to the end, so nothing was moved (ctrl+r once it is settled)")
	tHeadStayDirty = i18n.NewN("GitHub に新しいコミットがあります。コミットしていない変更が %d ファイルあるので、手元は動かしていません (F で見る)",
		"GitHub has new commits; %d file here is not committed, so nothing was moved (F shows it)",
		"GitHub has new commits; %d files here are not committed, so nothing was moved (F shows them)")
	tHeadStayDirtyU = i18n.New("GitHub に新しいコミットがあります。コミットしていない変更があるので、手元は動かしていません (F で見る)",
		"GitHub has new commits; there are changes here not committed, so nothing was moved (F shows them)")
	tHeadStayDiverged = i18n.New("GitHub に新しいコミットがあります。手元と分かれているので積み直しが要ります (@ で agent に頼む)",
		"GitHub has new commits, and the branch here diverged from it: it is to be stacked again (@ asks the agent)")
	tHeadStayOthers = i18n.NewN("GitHub に @%s のコミットが %d つ増えています (F で見て取り込む)",
		"GitHub has %[2]d new commit of @%[1]s (F shows it and takes it in)",
		"GitHub has %[2]d new commits of @%[1]s (F shows them and takes them in)")
	tHeadStayOthersN = i18n.NewN("GitHub に新しいコミットが %d つあります (F で見て取り込む)",
		"GitHub has %d new commit (F shows it and takes it in)",
		"GitHub has %d new commits (F shows them and takes them in)")
	tHeadStayLook = i18n.New("GitHub に新しいコミットがあります (F で見て取り込む)", "GitHub has new commits (F shows them and takes them in)")
	tHeadStayHalf = i18n.New("PR #%d の手元を進める途中で止まり、ファイルが残っています (F で見る)",
		"moving the branch of PR #%d stopped on the way, and files are left (F shows them)")

	tFollowedApart = i18n.New("%d つの PR を GitHub に合わせました ・ %d つは手元と分かれています (開いて見る)",
		"pull requests aligned with GitHub: %d · diverged from here: %d (open one to see)")
	tFollowedSome = i18n.New("%d つの PR を GitHub に合わせました ・ %d つは合わせていません (開いて見る)",
		"pull requests aligned with GitHub: %d · not aligned: %d (open one to see)")
	tFollowNoneMany = i18n.New("%d つの PR が GitHub で変わりましたが、合わせていません (開いて見る)",
		"%d pull requests changed on GitHub, but were not aligned (open one to see)")

	tFollowHead = i18n.NewN("head を %s から %s に (%d コミット)", "head %s → %s (%d commit)", "head %s → %s (%d commits)")

	// The request put in the note of @ while the branch is apart from GitHub's.
	tAskStackAgain = i18n.New("手元の push していないコミットを、GitHub の head (%s) の上に載せ直してください。コミットの中身と trailer は残し、push はしないでください。",
		"Please put the commits here that are not pushed on top of GitHub's head (%s). Keep what they do and their trailers, and do not push.")
)

// touch has the branch of change id brought to GitHub's head after the sync under way: the
// user has just opened it, or asked to read it again. The list need not be read yet.
func (m *Model) touch(id string) {
	if id == "" || m.opt.Sync == nil || m.peeking {
		return
	}
	f := &m.gh.follow
	if f.heads == nil {
		f.heads = map[string]bool{}
	}
	f.heads[id] = true
}

// touched takes the changes to look at out of those touched, once the list says which are
// the user's published ones; one not on the list yet stays.
func (m *Model) touched() (ids []string) {
	f := &m.gh.follow
	if len(f.heads) == 0 || m.unlooked || !m.boardOK {
		return nil
	}
	for _, it := range m.board {
		if f.heads[it.ID] {
			delete(f.heads, it.ID)
			if syncable(it) && !isTheirs(it) {
				ids = append(ids, it.ID)
			}
		}
	}
	return ids
}

// gotHeads keeps what was found of the branches of the changes asked, for their overview.
func (m *Model) gotHeads(asked []string, got []app.HeadFollowed) {
	f := &m.gh.follow
	for _, id := range asked {
		delete(f.stays, id)
	}
	for _, x := range got {
		if x.Moved {
			continue
		}
		if f.stays == nil {
			f.stays = map[string]app.HeadFollowed{}
		}
		f.stays[x.ChangeID] = x
	}
}

// openHalf shows F's screen of a move that left files (nil: none, or the user is at
// another change or a screen of its own by now: F names them).
func (m *Model) openHalf(got []app.HeadFollowed) {
	for _, x := range got {
		if x.Half == nil || x.ChangeID != m.changeID || m.opt.FastForward == nil || m.stopped(stopsOutside) || m.approvalOpen(true) ||
			m.restackOpen() || m.lateScr != nil {
			continue
		}
		m.pushView(&ffView{pv: *x.Half})
	}
}

// headStays is why the open change's branch was left, while the heads are those it was
// left at (ok false: it was not, or they moved since).
func (m *Model) headStays() (x app.HeadFollowed, ok bool) {
	h := m.gh.head
	if m.ov == nil || h == nil {
		return x, false
	}
	x, ok = m.gh.follow.stays[m.ov.ID]
	return x, ok && x.From == h.LocalOID && x.To == h.GitHubOID
}

// headApart reports whether the open change's branch has commits GitHub has not, and
// GitHub's others: it is to be stacked again.
func (m *Model) headApart() bool {
	if x, ok := m.headStays(); ok && x.Stay == app.StayDiverged {
		return true
	}
	h := m.gh.head
	return m.ov != nil && h != nil && m.gh.headKey == m.headWant() && h.GitHubOnly() && h.Ahead > 0
}

// headStayWords are why a branch was left, in one line.
func headStayWords(l i18n.Lang, x app.HeadFollowed) string {
	switch x.Stay {
	case app.StayAgent:
		return tHeadStayAgent.In(l)
	case app.StayFix:
		return tHeadStayFix.In(l)
	case app.StaySending:
		return tHeadStaySending.In(l)
	case app.StayDirty:
		if x.Files > 0 {
			return tHeadStayDirty.N(l, x.Files, x.Files)
		}
		return tHeadStayDirtyU.In(l)
	case app.StayDiverged:
		return tHeadStayDiverged.In(l)
	case app.StayOthers:
		switch {
		case x.Commits > 0 && x.Author != "":
			return tHeadStayOthers.N(l, x.Commits, oneLine(x.Author), x.Commits)
		case x.Commits > 0:
			return tHeadStayOthersN.N(l, x.Commits, x.Commits)
		}
	case app.StayHalf:
		return tHeadStayHalf.F(l, x.Number)
	}
	return tHeadStayLook.In(l)
}

// headFollowWords are what FollowHeads did for one change, on one line.
func headFollowWords(l i18n.Lang, x app.HeadFollowed) string {
	if !x.Moved {
		return headStayWords(l, x)
	}
	s := tHeadFollowed.N(l, x.Commits, oneLine(x.Base), x.Commits)
	for _, w := range x.Warnings {
		s += " " + gl().Rule + " " + oneLine(w)
	}
	return s
}

// followedWords are what was done for the bases and the heads, on one line. A change whose
// head was looked at is told by that: its base is among what the overview lists.
func followedWords(l i18n.Lang, bases []app.AutoFollowed, heads []app.HeadFollowed) string {
	if len(heads) == 0 {
		return followWords(l, bases)
	}
	ok := map[string]bool{} // by change: GitHub's, base and head
	for _, x := range bases {
		ok[x.ChangeID] = x.Aligned
	}
	apart := 0
	for _, x := range heads {
		ok[x.ChangeID] = x.Moved
		if x.Stay == app.StayDiverged {
			apart++
		}
	}
	if len(ok) == 1 {
		return headFollowWords(l, heads[0])
	}
	n := 0
	for _, done := range ok {
		if done {
			n++
		}
	}
	switch left := len(ok) - n; {
	case left == 0:
		return tFollowedMany.N(l, n, n)
	case n == 0:
		return tFollowNoneMany.F(l, left)
	case left == apart:
		return tFollowedApart.F(l, n, left)
	default:
		return tFollowedSome.F(l, n, left)
	}
}

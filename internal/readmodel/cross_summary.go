package readmodel

import (
	"sort"
	"strings"
)

// The counts of a registered repository that screen 1 of the cross-repo view shows on
// its row (openspec/changes/archive/2026-12-15-cross-repo-first design.md 2.1), and later the status's
// summary (tasks 5). They are made of what the cross-repo view already reads (the stores
// read only to read, one reading of GitHub, the planned worktrees): nothing more is
// asked of GitHub for them.

// RepoLoading is a RepoSummary's State while its repository's store has not been read
// yet (a CrossRepo with no Status): 読んでいます….
const RepoLoading = "loading"

// The attention groups of screen 1, in the order the rows are shown (design.md 2.1).
const (
	AttentionAct     = 1 // a failed, held or sending operation
	AttentionYou     = 2 // the user's turn, a closed pull request, asked of the user, answered, a new push, awaiting an answer
	AttentionLater   = 3 // the agent's turn, asked of a team, one's own pull request, a planned branch
	AttentionState   = 4 // only the status row (no data, missing, another version, unreadable, loading)
	AttentionNothing = 5 // nothing to do
)

// RepoSummary is one registered repository's counts for screen 1. A count read from
// GitHub or from the planned worktrees is nil when it is not known: GitHub was not read
// at all, or not for this repository (registered since, not yet come to its round,
// unreadable, beyond the bounds), or the planned worktrees were not. Both are nil alike:
// whether GitHub was read at all is whether there is an Others.
type RepoSummary struct {
	Key   string `json:"-"`
	Name  string `json:"-"`
	State string `json:"state"` // CrossOK, CrossMissing, …, or RepoLoading

	// One's own changes by their marks (as the rows' MarkOf decides them), and the
	// threads on GitHub waiting for the user's answer (返事がまだ).
	Failed   int `json:"failed"`
	Held     int `json:"held"`
	Sending  int `json:"sending"`
	User     int `json:"user"`
	Agent    int `json:"agent"`
	PRClosed int `json:"pr_closed"`
	Awaiting int `json:"awaiting"`

	// Other people's pull requests under review here: those of the user's turn, the
	// threads of the user's someone answered (返事あり) and those GitHub has a newer head
	// of (新しい push).
	TheirsUser int `json:"theirs_user"`
	Answered   int `json:"answered"`
	NewPush    int `json:"new_push"`

	// Asks are the other people's pull requests asked of the user or of a team (a pull
	// request once), AsksYou those asked of the user; Mine the user's own pull requests
	// not yet in yugao; Planned the planned branches. nil: not known.
	Asks    *int `json:"asks,omitempty"`
	AsksYou *int `json:"asks_you,omitempty"`
	Mine    *int `json:"mine,omitempty"`
	Planned *int `json:"planned,omitempty"`

	// Attention is the group (AttentionAct … AttentionNothing) the rows are ordered by;
	// Group is its name, the value of status's attention (act, you, later, state, nothing).
	Attention int    `json:"-"`
	Group     string `json:"attention"`
}

var attentionNames = map[int]string{AttentionAct: "act", AttentionYou: "you", AttentionLater: "later", AttentionState: "state", AttentionNothing: "nothing"}

// SummarizeRepos are the summaries of repos, in the order of screen 1: by their attention
// groups, then by their registered names. others is the last reading of GitHub (nil: not
// read), mine the user's own pull requests not yet in yugao (UnlinkedMine's rows), planned
// the planned branches (nil: not read).
func SummarizeRepos(repos []CrossRepo, others *Others, mine []MinePR, planned *StatusPlanned) []RepoSummary {
	asks := asksByRepo(others)
	unknownAsks := unknownAsksOf(others)
	// One's own pull requests are known when the search worked and was not cut, of the
	// repositories whose store could tell which are in yugao (UnlinkedMine's notes).
	var mineBy map[string]int
	mineUnknown := map[string]bool{}
	if others != nil && others.MineNote == "" && !others.MinePartial {
		mineBy = map[string]int{}
		for _, p := range mine {
			mineBy[p.RepoKey()]++
		}
		_, notes := UnlinkedMine(*others, repos)
		for _, n := range notes {
			if n.Kind == NoteUnconfirmed {
				mineUnknown[n.RepoKey()] = true
			}
		}
	}
	// The planned branches are known when none was beyond the bound, of the repositories
	// whose worktrees could be read.
	var plannedBy map[string]int
	plannedUnknown := map[string]bool{}
	if planned != nil && planned.State == PlannedOK && planned.More == 0 {
		plannedBy = map[string]int{}
		for _, r := range planned.Rows {
			plannedBy[r.RepoKey()]++
		}
		for _, n := range planned.Notes {
			if n.Text != "" || n.More > 0 {
				plannedUnknown[n.RepoKey()] = true
			}
		}
	}

	out := make([]RepoSummary, 0, len(repos))
	for _, r := range repos {
		key := r.RepoKey()
		s := RepoSummary{Key: key, Name: r.Name, State: r.Status}
		if s.State == "" {
			s.State = RepoLoading
		}
		for _, row := range r.Rows {
			switch row.Mark {
			case MarkFailed:
				s.Failed++
			case MarkHeld:
				s.Held++
			case MarkSending:
				s.Sending++
			case MarkUser:
				s.User++
			case MarkAgent:
				s.Agent++
			case MarkPRClosed:
				s.PRClosed++
			}
			s.Awaiting = addCount(s.Awaiting, row.Awaiting)
		}
		for _, t := range r.TheirsOpen {
			if t.Turn == "user" {
				s.TheirsUser++
			}
			if r.TheirsFetch[t.Number] {
				s.NewPush++
			}
			s.Answered = addCount(s.Answered, r.TheirsAwaiting[t.Number])
		}
		unread := notRead(others, r)
		if others != nil && !unread && !unknownAsks(r) {
			a := asks[key]
			s.Asks, s.AsksYou = ptr(a.all), ptr(a.you)
		}
		if mineBy != nil && !unread && !mineUnknown[key] {
			s.Mine = ptr(mineBy[key])
		}
		if plannedBy != nil && !plannedUnknown[key] {
			s.Planned = ptr(plannedBy[key])
		}
		s.Attention = attentionOf(s)
		s.Group = attentionNames[s.Attention]
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Attention != b.Attention {
			return a.Attention < b.Attention
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Key < b.Key
	})
	return out
}

// Regroup sets s's Attention and Group again from its counts (after one was made not known).
func (s *RepoSummary) Regroup() {
	s.Attention = attentionOf(*s)
	s.Group = attentionNames[s.Attention]
}

// attentionOf is s's attention group (design.md 2.1).
func attentionOf(s RepoSummary) int {
	you, all := deref(s.AsksYou), deref(s.Asks)
	switch {
	case s.Failed+s.Held+s.Sending > 0:
		return AttentionAct
	case s.User+s.TheirsUser+s.PRClosed+you+s.Answered+s.NewPush+s.Awaiting > 0:
		return AttentionYou
	case s.Agent+(all-you)+deref(s.Mine)+deref(s.Planned) > 0:
		return AttentionLater
	case s.State != CrossOK:
		return AttentionState
	}
	return AttentionNothing
}

type askCount struct{ all, you int }

// asksByRepo counts the pull requests of others asked of the user or of a team by their
// repositories' keys, a pull request once (asked of the user when it is so in any of its
// rows).
func asksByRepo(others *Others) map[string]askCount {
	if others == nil {
		return nil
	}
	type pr struct {
		key string
		n   int
	}
	asked := map[pr]bool{} // true: asked of the user
	for _, p := range others.PRs {
		if p.Ask != "direct" && p.Ask != "team" {
			continue
		}
		k := pr{p.RepoKey(), p.Number}
		asked[k] = asked[k] || p.Ask == "direct"
	}
	out := map[string]askCount{}
	for k, you := range asked {
		c := out[k.key]
		c.all++
		if you {
			c.you++
		}
		out[k.key] = c
	}
	return out
}

// notRead reports whether r's GitHub repository was not read by others (registered since,
// or not yet come to its round): its counts of GitHub are not known.
func notRead(others *Others, r CrossRepo) bool {
	return others != nil && others.ReadRepos != nil && r.GitHub != "" && !others.ReadRepos[strings.ToLower(r.GitHub)]
}

// unknownAsksOf tells the repositories whose asks are not known though GitHub was read:
// those that could not be read, those with more open pull requests than were read, and
// those of an owner whose repositories were cut (design.md 2.1: 依頼 ?).
func unknownAsksOf(others *Others) func(CrossRepo) bool {
	keys := map[string]bool{}
	owners := map[string]bool{}
	if others != nil {
		for _, n := range others.Notes {
			switch n.Kind {
			case NoteUnreadable, NoteMore:
				keys[n.RepoKey()] = true
			case NoteOwnerCut:
				owners[strings.ToLower(n.Repo)] = true
			}
		}
	}
	return func(r CrossRepo) bool {
		if keys[r.RepoKey()] {
			return true
		}
		owner, _, ok := strings.Cut(r.GitHub, "/")
		return ok && owners[strings.ToLower(owner)]
	}
}

// addCount is a+b within MaxCount+1.
func addCount(a, b int) int { return min(a+max(b, 0), MaxCount+1) }

func ptr(n int) *int { return &n }

func deref(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

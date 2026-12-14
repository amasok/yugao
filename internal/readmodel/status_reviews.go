package readmodel

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// The pull requests asked of the viewer and the other people's open ones, read only, of
// `yugao status --reviews` and get_status {reviews: true} (openspec/changes/archive/2026-12-08-status-reviews
// design.md 4・7 章). The keys and the sets of their values are a promise as the status's
// are, for as long as StatusSchemaVersion stays.

// The states of a status's reviews.
const (
	ReviewsOK          = "ok"          // read
	ReviewsWait        = "wait"        // not read: the gap, GitHub's pause or points (RetryAfterSec)
	ReviewsUnavailable = "unavailable" // not read: nothing to read, no token, no gap's file
	ReviewsFailed      = "failed"      // read, and it failed (a time out, the network, GitHub)
)

// The bounds of a status's reviews (design.md 7 章).
const (
	MaxReviewPRs      = 200
	MaxReviewMine     = 100
	MaxReviewsJSON    = 192 << 10
	MaxReviewTeams    = 10
	MaxReviewAnswered = 10000
)

// StatusReviews are the other people's open pull requests of the repositories read,
// those asked of the viewer first, and the viewer's own open pull requests not yet in
// yugao. Titles, branches and logins are External text.
type StatusReviews struct {
	State            string        `json:"state"`
	Reason           string        `json:"reason"`
	RetryAfterSec    int           `json:"retry_after_sec"`
	ReadAt           time.Time     `json:"read_at,omitzero"`
	External         bool          `json:"external"`
	ViewerTeamsKnown bool          `json:"viewer_teams_known"`
	Counts           ReviewCounts  `json:"counts"`
	Mine             []MinePR      `json:"mine"`
	MineNotes        []RepoNote    `json:"mine_notes"`
	PRs              []ReviewPR    `json:"prs"`
	More             int           `json:"more"`
	MoreRepos        int           `json:"more_repos,omitempty"`
	DirectNote       termsafe.Text `json:"direct_note"`
	TeamNote         termsafe.Text `json:"team_note"`
	// DirectNoteKind and TeamNoteKind are why DirectNote and TeamNote are there: scopes
	// (the token lacks read:org) or failed; "" when the note is "" (#103).
	DirectNoteKind string     `json:"direct_note_kind"`
	TeamNoteKind   string     `json:"team_note_kind"`
	DirectMore     int        `json:"direct_more"`
	TeamMore       int        `json:"team_more"`
	Notes          []RepoNote `json:"notes"`
}

// The kinds a note of each list may have, the first being the one given to a note
// of no known kind (#103).
var (
	repoNoteKinds   = []string{NoteUnreadable, NoteMore, NoteOwnerCut}
	mineNoteKinds   = []string{NoteFailed, NoteUnconfirmed, NoteFork, NotePartial}
	searchNoteKinds = []string{NoteFailed, NoteScopes}
)

// noteKind is k when it is one of kinds, kinds[0] when not.
func noteKind(k string, kinds []string) string {
	if slices.Contains(kinds, k) {
		return k
	}
	return kinds[0]
}

// searchNoteKind is the kind of a direct or team note.
func searchNoteKind(k string) string { return noteKind(k, searchNoteKinds) }

// ReviewCounts are the rows of PRs by their ask, and Mine.
type ReviewCounts struct {
	Direct int `json:"direct"`
	Team   int `json:"team"`
	None   int `json:"none"`
	Mine   int `json:"mine"`
}

// ReviewPR is another person's open pull request, with the change of the viewer's that
// reviews it in the repository's store, when there is one (the TUI's ▸ レビュー中).
type ReviewPR struct {
	OtherPR
	ReviewingChange string `json:"reviewing_change,omitempty"`
	// Answered are the viewer's threads of that change someone answered (返事あり n).
	Answered int `json:"answered,omitempty"`
}

// ReviewsNotRead are reviews in state (not ok), saying why, to be tried again after
// retryAfter (wait only: at least a second).
func ReviewsNotRead(state, reason string, retryAfter time.Duration) StatusReviews {
	r := StatusReviews{State: state, Reason: reason, External: true, Mine: []MinePR{}, MineNotes: []RepoNote{},
		PRs: []ReviewPR{}, Notes: []RepoNote{}}
	if state == ReviewsWait {
		r.RetryAfterSec = max(int((retryAfter+time.Second-1)/time.Second), 1)
	}
	return r
}

// ReviewsOf is others read, each row given the change reviewing it of repos (the status's
// repositories, by their names): at most MaxReviewPRs rows in total (at most
// MaxReviewMine in Mine) within MaxReviewsJSON bytes, Mine first then PRs in others'
// order (asked of the viewer, of a team, of neither), the rest counted in More.
func ReviewsOf(others Others, repos []CrossRepo) StatusReviews {
	mine, mineNotes := UnlinkedMine(others, repos)
	return ReviewsWithMine(others, repos, mine, mineNotes)
}

// ReviewsWithMine is ReviewsOf using the already computed unlinked mine PRs and notes.
func ReviewsWithMine(others Others, repos []CrossRepo, mine []MinePR, mineNotes []RepoNote) StatusReviews {
	out := ReviewsNotRead(ReviewsOK, "", 0)
	out.ReadAt = others.ReadAt.UTC()
	out.ViewerTeamsKnown = others.TeamsKnown
	out.DirectNote = termsafe.VisibleText(others.DirectNote).Clip(512)
	out.TeamNote = termsafe.VisibleText(others.TeamNote).Clip(512)
	if out.DirectNote != "" {
		out.DirectNoteKind = searchNoteKind(others.DirectNoteKind)
	}
	if out.TeamNote != "" {
		out.TeamNoteKind = searchNoteKind(others.TeamNoteKind)
	}
	out.DirectMore, out.TeamMore = max(others.DirectMore, 0), max(others.TeamMore, 0)
	out.MoreRepos = max(others.MoreRepos, 0)
	for _, n := range others.Notes {
		out.Notes = append(out.Notes, RepoNote{Key: n.Key, Repo: textfit.Clip(termsafe.Visible(n.Repo), 256), Kind: noteKind(n.Kind, repoNoteKinds),
			Text: termsafe.VisibleText(n.Text.String()).Clip(256)})
	}
	for _, n := range mineNotes {
		out.MineNotes = append(out.MineNotes, RepoNote{Key: n.Key, Repo: textfit.Clip(termsafe.Visible(n.Repo), 256), Kind: noteKind(n.Kind, mineNoteKinds),
			Text: termsafe.VisibleText(n.Text.String()).Clip(512)})
	}
	byKey := map[string]*CrossRepo{}
	for i := range repos {
		rk := repos[i].RepoKey()
		if _, ok := byKey[rk]; !ok {
			byKey[rk] = &repos[i]
		}
	}
	size := reviewsSize(out)
	for i, m := range mine {
		row := safeMinePR(m)
		b, _ := json.Marshal(row)
		if len(out.Mine) >= MaxReviewMine || len(out.Mine) >= MaxReviewPRs || size+len(b)+1 > MaxReviewsJSON {
			out.More += len(mine) - i
			break
		}
		size += len(b) + 1
		out.Mine = append(out.Mine, row)
		out.Counts.Mine++
	}
	for i, p := range others.PRs {
		if !p.TeamsKnown {
			out.ViewerTeamsKnown = false
		}
		row := reviewPROf(p, byKey[p.RepoKey()])
		b, _ := json.Marshal(row)
		if len(out.Mine)+len(out.PRs) >= MaxReviewPRs || size+len(b)+1 > MaxReviewsJSON {
			out.More += len(others.PRs) - i
			break
		}
		size += len(b) + 1
		out.PRs = append(out.PRs, row)
		switch row.Ask {
		case "direct":
			out.Counts.Direct++
		case "team":
			out.Counts.Team++
		default:
			out.Counts.None++
		}
	}
	return out
}

// reviewPROf is p made safe again (it may not have come through OtherPROf), with the
// change of repo reviewing it.
func reviewPROf(p OtherPR, repo *CrossRepo) ReviewPR {
	p.Repo = textfit.Clip(termsafe.Visible(p.Repo), 256)
	p.Title = termsafe.VisibleText(string(p.Title)).Clip(256)
	p.Author = termsafe.VisibleText(string(p.Author)).Clip(64)
	switch p.Ask {
	case "direct", "team", "none":
	default:
		p.Ask = "none"
	}
	p.UpdatedAt = p.UpdatedAt.UTC()
	p.Teams = safeTeams(p.Teams, MaxReviewTeams)
	if p.TeamsKnown {
		p.ViewerTeams = safeTeams(p.ViewerTeams, MaxReviewTeams)
	} else {
		p.ViewerTeams = nil
	}
	row := ReviewPR{OtherPR: p}
	if repo != nil {
		if id, ok := repo.Theirs[p.Number]; ok && id != "" {
			row.ReviewingChange = textfit.Clip(termsafe.Visible(id), 64)
			row.Answered = min(max(repo.TheirsAwaiting[p.Number], 0), MaxReviewAnswered)
		}
	}
	return row
}

func safeTeams(src []termsafe.Text, limit int) []termsafe.Text {
	var out []termsafe.Text
	for _, t := range src {
		if len(out) == limit {
			break
		}
		out = append(out, termsafe.VisibleText(string(t)).Clip(256))
	}
	return out
}

// reviewsSize is the JSON size of r without its rows.
func reviewsSize(r StatusReviews) int {
	b, _ := json.Marshal(r)
	return len(b)
}

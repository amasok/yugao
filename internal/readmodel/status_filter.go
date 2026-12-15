package readmodel

// The filters of `yugao status --repo/--author` and get_status {author}
// (openspec/changes/archive/2026-12-10-cross-organize/design.md 6 章): the cross-repo view's (FilterCross),
// applied to what was read before it is cut to its bounds. They change nothing that is
// read: GitHub is asked as without them.

// StatusFilter is a status's filters, there only while one is on. Before are the
// reviews' rows read before they were filtered (there only when the reviews were read).
type StatusFilter struct {
	Repo   string        `json:"repo"`
	Author string        `json:"author"`
	Before *ReviewCounts `json:"before,omitempty"`
}

// FilterStatusRepos are the repositories of repos m passes, each with the rows m passes
// (a new slice; repos is not changed). While filtering by author, a repository with no
// row left is not one (its status row has no author: design.md 2.3).
func FilterStatusRepos(repos []CrossRepo, m CrossMatch) []CrossRepo {
	out := []CrossRepo{}
	for _, r := range repos {
		if m.repo != "" && r.RepoKey() != m.repo {
			continue
		}
		rows := []CrossRow{}
		for _, row := range r.Rows {
			if m.Change(row) {
				rows = append(rows, row)
			}
		}
		if m.byAuthor() && len(rows) == 0 {
			continue
		}
		if len(rows) < len(r.Rows) {
			r.More = 0 // the rows beyond are not known to pass
		}
		r.Rows = rows
		if m.byAuthor() {
			// The other people's pull requests under review here are not the viewer's: no
			// author filter that leaves a repository (its own rows) passes them.
			r.TheirsOpen, r.TheirsAwaiting, r.TheirsFetch = nil, nil, nil
		}
		out = append(out, r)
	}
	return out
}

// FilterOthers is others with the other people's pull requests m passes and, while
// filtering by repository, the notes of that repository (others is not changed).
func FilterOthers(others Others, m CrossMatch) Others {
	prs := []OtherPR{}
	for _, p := range others.PRs {
		if m.Other(p) {
			prs = append(prs, p)
		}
	}
	others.PRs = prs
	if m.repo != "" {
		var notes []RepoNote
		for _, n := range others.Notes {
			if n.RepoKey() == m.repo {
				notes = append(notes, n)
			}
		}
		others.Notes = notes
	}
	return others
}

// FilterMine are the viewer's own pull requests of mine m passes.
func FilterMine(mine []MinePR, m CrossMatch) []MinePR {
	var out []MinePR
	for _, p := range mine {
		if m.Mine(p) {
			out = append(out, p)
		}
	}
	return out
}

// FilterPlanned is p with the rows m passes, and the notes of the repositories m passes.
// Made by StatusPlannedOf, it is bounded again from what was read (a row beyond
// MaxPlannedRows may pass).
func FilterPlanned(p StatusPlanned, m CrossMatch) StatusPlanned {
	if p.State != PlannedOK {
		return p
	}
	if p.src != nil {
		var repos []PlannedRepo
		for _, r := range p.src {
			// The planned branches are the viewer's own: another's author has none.
			if m.repo != "" && r.RepoKey() != m.repo || !m.own() {
				continue
			}
			var rows []PlannedRow
			for _, row := range r.Rows {
				if m.Planned(PlannedRow{Key: r.Key, Repo: r.Name, Branch: row.Branch}) {
					rows = append(rows, row)
				}
			}
			r.Rows = rows
			repos = append(repos, r)
		}
		return StatusPlannedOf(repos)
	}
	out := StatusPlanned{State: p.State, Reason: p.Reason, Rows: []PlannedRow{}, More: p.More, Notes: []PlannedNote{}}
	for _, row := range p.Rows {
		if m.Planned(row) {
			out.Rows = append(out.Rows, row)
		}
	}
	for _, n := range p.Notes {
		if m.Planned(PlannedRow{Key: n.Key, Repo: n.Repo}) {
			out.Notes = append(out.Notes, n)
		}
	}
	if len(out.Rows) < len(p.Rows) {
		out.More = 0
	}
	return out
}

// ReviewsFiltered is ReviewsOf of the rows of others m passes, those of the repositories
// m passes noted, and the rows of others counted by their ask (and mine) before they were
// filtered.
func ReviewsFiltered(others Others, repos []CrossRepo, m CrossMatch) (StatusReviews, ReviewCounts) {
	mine, mineNotes := UnlinkedMine(others, repos)
	return ReviewsFilteredWithMine(others, repos, mine, mineNotes, m)
}

// ReviewsFilteredWithMine is ReviewsFiltered using the already computed unlinked mine PRs
// and notes.
func ReviewsFilteredWithMine(others Others, repos []CrossRepo, mine []MinePR, mineNotes []RepoNote, m CrossMatch) (StatusReviews, ReviewCounts) {
	var before ReviewCounts
	before.Mine = len(mine)
	for _, p := range others.PRs {
		switch p.Ask {
		case "direct":
			before.Direct++
		case "team":
			before.Team++
		default:
			before.None++
		}
	}
	others = FilterOthers(others, m)
	keptMine := FilterMine(mine, m)
	var keptMineNotes []RepoNote
	if m.own() {
		for _, n := range mineNotes {
			if m.repo == "" || (n.Repo == "" && n.Key == "") || n.RepoKey() == m.repo {
				keptMineNotes = append(keptMineNotes, n)
			}
		}
	}
	return ReviewsWithMine(others, repos, keptMine, keptMineNotes), before
}

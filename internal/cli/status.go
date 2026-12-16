package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
)

// StatusOpener builds the status of where the command runs, opening nothing to write
// (openspec/changes/archive/2026-12-05-status-jsondesign.md 1・6 章). With reviews, the status is given
// the reader of the reviews (openspec/changes/archive/2026-12-08-status-reviews design.md 9 章); without it,
// no GitHub client and no gap's file are made. With ask.Planned, it is given the reader of
// the planned branches (openspec/changes/cross-planned design.md 5 章).
type StatusOpener func(ctx context.Context, ask app.StatusAsk) (*app.Status, error)

// StatusCommand is `yugao status [--json]`: the state of the changes and their
// operations, only read. It has no writer: it writes nothing, so it is not agent:cli's.
func StatusCommand(open StatusOpener) *cobra.Command {
	var asJSON, reviews, planned bool
	var repo, author string
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show the state of the changes and what is being sent (read only)",
		Long: `Show the changes and the state of what is being sent to GitHub, one per line,
for dashboards and shell prompts. It writes nothing: it does not create or migrate a
store, does not query GitHub (without --reviews), and has no writer. Approving is done in the TUI (yugao).

Inside a repository it shows that repository (mode "repo"); in a folder that is not a
repository, every repository in the global registration (repos.toml, or folders.toml
while repos.toml does not exist; mode "folder").

The exit code is 0 when it could print, even when a repository could not be read (its
status says so); 1 only when git fails; 2 when --repo or --author is refused (nothing
is read).

--json prints {"schema_version": 1, "mode", "read_at", "note", "totals": {...},
"repos": [{name, status, reason, version, bare, rows: [...], more, threads}]}.
totals.needs_you counts the changes waiting for the user (user + held + failed). threads
(a repository read only) counts the threads of its changes and of the other people's pull
requests under review there by their state as the user sees them: {new, unreplied,
waiting, fixed, resolved, others} (a thread may count in several); a repository with
too many threads to count has no threads (not 0). Each row has repo,
change_id, head, base, title, turn, state, round, pr_number, unresolved, awaiting,
pr_state, checks and mark, among others. bare is true (omitted otherwise) when the
registered repository is bare; status is "missing" when a registered GitHub repository
has not been cloned locally yet. While schema_version stays 1, no key is removed or
renamed and no meaning changes; keys may be added (ignore the ones you do not know).

--reviews adds the pull requests asked of you, the other people's open ones, and your
open pull requests not yet linked to an unclosed yugao change of the repositories
registered with a GitHub owner/name (only those: not the remote of .git/config; up to
100 unique repositories per read outside a repository, the owners that come last cut
so that a read takes at most 30 GitHub queries, with more_repos counting the rest). It only reads GitHub (gh auth token), at most once a minute for the same scope
(the time and, for 24 hours when organization teams are refused, the entry point's time
are kept in $XDG_STATE_HOME/yugao/others-read.json), and not while GitHub's limit is
waited out; each GraphQL query also counts toward the hourly agent read limit in
$XDG_STATE_HOME/yugao/agent-sync.json. With --json it is the key "reviews": {state
(ok, wait, unavailable, failed), reason, retry_after_sec, read_at, external,
viewer_teams_known, counts ({direct, team, none, mine}), mine: [{repo, number, title,
head, base, draft, updated_at, worktree}], mine_notes: [{repo, kind (unconfirmed, fork,
partial, failed), text}], prs: [...], more, more_repos, direct_note, team_note,
direct_note_kind and team_note_kind (scopes, failed, or "" when the note is ""),
direct_more, team_more, notes: [{repo, kind (unreadable, more, owner_cut), text}]}.
Each row of prs has
viewer_teams when the viewer's teams are known; mine has at most 100 PRs (excluding
forks). Starting a review of your PR is done in the TUI with enter (or N). Titles,
branches, logins and teams are other people's or external text (external: true). Without
--reviews, GitHub is not asked and nothing is written.

--planned adds the planned branches: the worktrees, under the place set with p in the
cross-repo view (or yugao repos set-worktrees, in repos.toml or folders.toml), of the
registered repositories whose branch has no yugao change yet. It reads only small files
of the worktrees and the stores, runs no git and does not ask GitHub; inside a
repository (or one of its worktrees) the repository's own, in a folder every registered
one. With --reviews, a planned branch matching an unlinked PR in reviews.mine is moved
into mine[].worktree. With --json it is the key "planned": {state (ok, unavailable),
reason, rows: [{repo, branch, worktree}], more, notes: [{repo, excluded, no_branch,
more, text}]}; worktree is relative to the repository. A review of one is started with
yugao review start --head <branch>.

--repo <key|name> and --author <login|@me> filter what was read, as r and u of the
cross-repo view do; GitHub is read as without them. --repo is a registration key
(path or owner/name) or an unambiguous registered name, in a folder only (inside a
repository it stops at once). --author @me keeps your changes, planned branches and
your PRs (reviews.mine) only; --author <login> keeps that person's pull requests only
(no change of yours and no repository's line). With --json the key "filter": {repo,
author, before} is added; repos, totals, reviews (counts and more) and planned are then
of what passes, before cutting to their bounds, and filter.before: {direct, team, none,
mine} counts the reviews' rows read before filtering.`,
		Example: `  yugao status
  yugao status --json
  yugao status --reviews
  yugao status --planned
  cd ~/src && yugao status --json --reviews --planned
  cd ~/src && yugao status --reviews --repo api --author alice`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ask := app.StatusAsk{Reviews: reviews, Planned: planned, Repo: repo, Author: author}
			s, err := open(cmd.Context(), ask)
			if err != nil {
				return err
			}
			st, err := s.ReadWith(cmd.Context(), ask)
			if errors.Is(err, app.ErrStatusRepoInRepo) || errors.Is(err, app.ErrStatusRepoUnknown) ||
				errors.Is(err, app.ErrStatusRepoAmbiguous) || errors.Is(err, app.ErrStatusBadAuthor) {
				return &ExitError{Code: ExitUsage, Err: err}
			}
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd, st)
			}
			writeStatus(cmd, st)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the status as JSON (the same shape as the MCP tool get_status)")
	cmd.Flags().BoolVar(&reviews, "reviews", false, "also read the pull requests asked of you, the other people's open ones, and your unlinked open PRs from GitHub (read only, once a minute)")
	cmd.Flags().BoolVar(&planned, "planned", false, "also read the planned branches: the registered repositories' worktrees with no yugao change yet (read only, no GitHub)")
	cmd.Flags().StringVar(&repo, "repo", "", "show only the registered repository of this registration key or unambiguous name (in a folder only; read as without it)")
	cmd.Flags().StringVar(&author, "author", "", "show only the rows of this author: @me (your changes, planned branches and your PRs) or a GitHub login (their pull requests)")
	return cmd
}

// ExitUsage is the exit code of a status whose --repo or --author is refused: nothing
// was read.
const ExitUsage = 2

// The words of the filter's line and reviews' team subheadings
// (openspec/changes/archive/2026-12-10-cross-organize/design.md 2.1・5・7 章).
var (
	tFilterLine          = i18n.New("絞り込み: %s", "filter: %s")
	tFilterRepo          = i18n.New("リポジトリ %s", "repository %s")
	tFilterMe            = i18n.New("作者 自分", "author you")
	tFilterAuthor        = i18n.New("作者 @%s", "author @%s")
	tFilterSep           = i18n.New(" ・ ", " · ")
	tReviewTeamUnknown   = i18n.New("どのチームか分かりません", "team unknown")
	tReviewTeamsAllShown = i18n.New("入っているチームを確かめられないので、依頼されたチームをすべて出しています", "cannot confirm your teams, so showing all requested teams")
	tMineSection         = i18n.New("自分の PR (まだ yugao にない) (%s に読みました)", "Your PRs (not in yugao yet) (read at %s)")
	tMineSectionAt       = i18n.New("自分の PR (まだ yugao にない)", "Your PRs (not in yugao yet)")
	tMineDraft           = i18n.New("下書き", "draft")
	tMineStartHint       = i18n.New("始めるには TUI で enter (または N)", "to start one, press enter (or N) in the TUI")
	tStatusMissing       = i18n.New("手元にありません", "not found locally")
	tStatusBare          = i18n.New("bare", "bare")
	tStatusNoChanges     = i18n.New("変更はありません", "no changes")
	tStatusMoreRepos     = i18n.NewN("  ほか %d リポジトリ (1 回で 100 リポジトリ・GitHub の問い合わせ 30 回まで)", "  %d more repository (up to 100 repositories and 30 GitHub queries per read)", "  %d more repositories (up to 100 repositories and 30 GitHub queries per read)")
)

// writeFilter writes the filter of st in l, when there is one, as the cross-repo view's
// line.
func writeFilter(w io.Writer, l i18n.Lang, st readmodel.Status) {
	f := st.Filter
	if f == nil {
		return
	}
	var s []string
	if f.Repo != "" {
		s = append(s, tFilterRepo.F(l, oneLine(f.Repo)))
	}
	switch f.Author {
	case "":
	case readmodel.AuthorMe:
		s = append(s, tFilterMe.In(l))
	default:
		s = append(s, tFilterAuthor.F(l, oneLine(f.Author)))
	}
	fmt.Fprintln(w, tFilterLine.F(l, strings.Join(s, tFilterSep.In(l))))
	fmt.Fprintln(w)
}

// markText is how a row's mark is shown (as the cross-repo view shows it).
var markText = map[string]string{
	readmodel.MarkFailed:   "✗ 失敗",
	readmodel.MarkHeld:     "⏸ 保留",
	readmodel.MarkSending:  "⇡ 送り出し中",
	readmodel.MarkUser:     "● あなたの番",
	readmodel.MarkAgent:    "◆ エージェント",
	readmodel.MarkPRClosed: "✗ PR 閉じた",
}

// writeStatus writes st as short lines (design.md 5 章), its reviews after them.
func writeStatus(cmd *cobra.Command, st readmodel.Status) {
	w := out(cmd)
	l := Lang(cmd)
	writeFilter(w, l, st)
	writeChanges(w, l, st)
	if st.Reviews != nil && st.Reviews.State == readmodel.ReviewsOK && (len(st.Reviews.Mine) > 0 || len(st.Reviews.MineNotes) > 0) {
		writeMinePRs(w, l, *st.Reviews, st.Mode == readmodel.StatusFolder)
	}
	if st.Planned != nil {
		writePlanned(w, *st.Planned)
	}
	if st.Reviews != nil {
		writeReviews(w, l, *st.Reviews, st.Mode == readmodel.StatusFolder)
	}
}

func writeMinePRs(w io.Writer, l i18n.Lang, r readmodel.StatusReviews, folder bool) {
	fmt.Fprintln(w)
	if r.ReadAt.IsZero() {
		fmt.Fprintln(w, tMineSectionAt.In(l))
	} else {
		fmt.Fprintln(w, tMineSection.F(l, r.ReadAt.Local().Format("15:04")))
	}
	repoWidth, numWidth, titleWidth := 0, 0, 0
	for _, p := range r.Mine {
		repoWidth = max(repoWidth, ansi.StringWidth(oneLine(p.Repo)))
		numWidth = max(numWidth, len(fmt.Sprintf("#%d", p.Number)))
		titleWidth = max(titleWidth, min(ansi.StringWidth(oneLine(p.Title)), maxTitlePad))
	}
	for _, n := range r.MineNotes {
		if n.Repo != "" {
			repoWidth = max(repoWidth, ansi.StringWidth(oneLine(n.Repo)))
		}
	}
	for _, p := range r.Mine {
		line := "  "
		if folder {
			line += pad(oneLine(p.Repo), repoWidth) + "  "
		}
		line += pad(fmt.Sprintf("#%d", p.Number), numWidth) + "  " + pad(oneLine(p.Title), titleWidth) + "  " +
			oneLine(p.Head) + " → " + oneLine(p.Base)
		var notes []string
		if p.Draft {
			notes = append(notes, tMineDraft.In(l))
		}
		if p.Worktree != "" {
			notes = append(notes, oneLine(p.Worktree))
		}
		if len(notes) > 0 {
			line += "  " + strings.Join(notes, "  ")
		}
		fmt.Fprintln(w, line)
	}
	for _, n := range r.MineNotes {
		if folder && n.Repo != "" {
			fmt.Fprintf(w, "  %s  %s\n", pad(oneLine(n.Repo), repoWidth), oneLine(n.Text))
		} else {
			fmt.Fprintf(w, "  %s\n", oneLine(n.Text))
		}
	}
	if len(r.Mine) > 0 {
		fmt.Fprintln(w, "  "+tMineStartHint.In(l))
	}
}

// writeChanges writes the changes of st.
func writeChanges(w io.Writer, l i18n.Lang, st readmodel.Status) {
	folder := st.Mode == readmodel.StatusFolder
	if st.Note != "" {
		fmt.Fprintln(w, oneLine(st.Note))
	}
	lines := 0
	for _, r := range st.Repos {
		prefix := ""
		if folder {
			prefix = oneLine(termsafe.Visible(r.Name)) + "  "
		}
		bareTag := ""
		if r.Bare {
			bareTag = tStatusBare.In(l) + "  "
		}
		if r.Status == readmodel.CrossMissing {
			fmt.Fprintln(w, prefix+tStatusMissing.In(l))
			lines++
			continue
		}
		if r.Status != readmodel.CrossOK {
			fmt.Fprintln(w, prefix+bareTag+oneLine(r.Reason))
			lines++
			continue
		}
		if r.Bare && len(r.Rows) == 0 && r.More == 0 {
			fmt.Fprintln(w, prefix+bareTag+tStatusNoChanges.In(l))
			lines++
			continue
		}
		for _, row := range r.Rows {
			var notes []string
			if row.Awaiting > 0 {
				notes = append(notes, fmt.Sprintf("返事がまだ %d", row.Awaiting))
			}
			if row.Unresolved > 0 {
				notes = append(notes, fmt.Sprintf("未解決 %d", row.Unresolved))
			}
			mark := markText[row.Mark]
			if mark == "" {
				mark = "?"
			}
			fmt.Fprintf(w, "%s%s%s  %s  %s", prefix, bareTag, mark, oneLine(row.Head), oneLine(row.Title))
			if len(notes) > 0 {
				fmt.Fprint(w, "  "+strings.Join(notes, "・"))
			}
			fmt.Fprintln(w)
			lines++
		}
		if r.More > 0 {
			fmt.Fprintf(w, "%s%sほか %d 件\n", prefix, bareTag, r.More)
			lines++
		}
	}
	if lines == 0 && st.Note == "" {
		fmt.Fprintln(w, tStatusNoChanges.In(l))
		return
	}
	t := st.Totals
	fmt.Fprintf(w, "\nあなたの番・保留・失敗 %d 件 (エージェント %d・送り出し中 %d)。承認は yugao (TUI) で開きます\n",
		t.NeedsYou, t.Agent, t.Sending)
}

// writePlanned writes the planned branches p after the changes
// (openspec/changes/cross-planned design.md 5 章): one line when they were not read, else
// "api  add-cache  .worktrees/add-cache" a row, and each repository's counts. The
// repository's column is written in a repository too (its registered name), as the line
// of a folder reads.
func writePlanned(w io.Writer, p readmodel.StatusPlanned) {
	fmt.Fprintln(w)
	if p.State != readmodel.PlannedOK {
		fmt.Fprintln(w, "PR 予定: "+oneLine(p.Reason))
		return
	}
	fmt.Fprintln(w, "PR 予定 (worktree・yugao の変更なし)")
	repoWidth, branchWidth := 0, 0
	for _, r := range p.Rows {
		repoWidth = max(repoWidth, ansi.StringWidth(oneLine(r.Repo)))
		branchWidth = max(branchWidth, min(ansi.StringWidth(oneLine(r.Branch)), maxTitlePad))
	}
	for _, n := range p.Notes {
		repoWidth = max(repoWidth, ansi.StringWidth(oneLine(n.Repo)))
	}
	repo := func(name string) string { return pad(oneLine(name), repoWidth) + "  " }
	for _, r := range p.Rows {
		fmt.Fprintln(w, "  "+repo(r.Repo)+pad(oneLine(r.Branch), branchWidth)+"  "+oneLine(r.Worktree))
	}
	if len(p.Rows) == 0 {
		fmt.Fprintln(w, "  PR 予定のブランチはありません")
	}
	if p.More > 0 {
		fmt.Fprintf(w, "  ほか %d 件\n", p.More)
	}
	for _, n := range p.Notes {
		if s := plannedNote(n); s != "" {
			fmt.Fprintln(w, "  "+repo(n.Repo)+s)
		}
	}
}

// plannedNote is a repository's note of the planned branches: why it was not read, or
// what of it is not a row ("" nothing).
func plannedNote(n readmodel.PlannedNote) string {
	if n.Text != "" {
		return oneLine(n.Text)
	}
	var s []string
	if n.Excluded > 0 {
		s = append(s, fmt.Sprintf("対象外 %d", n.Excluded))
	}
	if n.NoBranch > 0 {
		s = append(s, fmt.Sprintf("ブランチなし %d", n.NoBranch))
	}
	if n.More > 0 {
		s = append(s, fmt.Sprintf("ほか %d 件", n.More))
	}
	return strings.Join(s, "・")
}

// reviewSections are the sections of the reviews, as the cross-repo view's three.
var reviewSections = []struct{ ask, title string }{
	{"direct", "あなたに依頼"},
	{"team", "チームに依頼"},
	{"none", "指定なし・見るだけ"},
}

// maxTeamSubheadings is the most team subheadings shown in one reading
// (openspec/changes/archive/2026-12-10-cross-organize/design-read.md 6 章).
const maxTeamSubheadings = 50

// writeReviews writes the reviews r after the changes (openspec/changes/archive/2026-12-08-status-reviews
// design.md 5 章, openspec/changes/archive/2026-12-10-cross-organize/design.md 5・6 章): one line when they
// were not read, else the three sections with team subheadings under "チームに依頼". In a
// repository (not folder) the repository's column is left out.
func writeReviews(w io.Writer, l i18n.Lang, r readmodel.StatusReviews, folder bool) {
	fmt.Fprintln(w)
	if r.State != readmodel.ReviewsOK {
		line := "レビューを頼まれた PR: " + oneLine(r.Reason)
		if r.State == readmodel.ReviewsWait && r.RetryAfterSec > 0 {
			line += fmt.Sprintf(" (%d 秒後に読めます)", r.RetryAfterSec)
		}
		fmt.Fprintln(w, line)
		return
	}
	fmt.Fprintf(w, "レビューを頼まれた PR (%s に読みました)\n", r.ReadAt.Local().Format("15:04"))
	repoWidth, numWidth, titleWidth := 0, 0, 0
	for _, p := range r.PRs {
		repoWidth = max(repoWidth, ansi.StringWidth(oneLine(p.Repo)))
		numWidth = max(numWidth, len(fmt.Sprintf("#%d", p.Number)))
		titleWidth = max(titleWidth, min(ansi.StringWidth(oneLine(p.Title)), maxTitlePad))
	}
	for _, n := range r.Notes {
		repoWidth = max(repoWidth, ansi.StringWidth(oneLine(n.Repo)))
	}
	more := map[string]int{"direct": r.DirectMore, "team": r.TeamMore}
	for _, sec := range reviewSections {
		if sec.ask == "team" {
			writeTeamReviews(w, l, sec.title, r.PRs, folder, repoWidth, numWidth, titleWidth)
			if more[sec.ask] > 0 {
				fmt.Fprintf(w, "  ほか %d 件 (検索の件数を超えました)\n", more[sec.ask])
			}
			continue
		}
		fmt.Fprintln(w, sec.title)
		n := 0
		for _, p := range r.PRs {
			if p.Ask != sec.ask {
				continue
			}
			n++
			writeReviewRow(w, p, folder, repoWidth, numWidth, titleWidth, "  ", reviewNotes(p, true, nil))
		}
		if n == 0 {
			fmt.Fprintln(w, "  なし")
		}
		if more[sec.ask] > 0 {
			fmt.Fprintf(w, "  ほか %d 件 (検索の件数を超えました)\n", more[sec.ask])
		}
	}
	if r.More > 0 {
		fmt.Fprintf(w, "  ほか %d 件\n", r.More)
	}
	if r.MoreRepos > 0 {
		fmt.Fprintln(w, tStatusMoreRepos.N(l, r.MoreRepos, r.MoreRepos))
	}
	for _, n := range r.Notes {
		if folder {
			fmt.Fprintf(w, "  %s  %s\n", pad(oneLine(n.Repo), repoWidth), oneLine(n.Text))
		} else {
			fmt.Fprintf(w, "  %s\n", oneLine(n.Text))
		}
	}
	for _, note := range []termsafe.Text{r.DirectNote, r.TeamNote} {
		if note != "" {
			fmt.Fprintln(w, oneLine(note))
		}
	}
}

func writeTeamReviews(w io.Writer, l i18n.Lang, title string, prs []readmodel.ReviewPR, folder bool, repoWidth, numWidth, titleWidth int) {
	var teamPRs []readmodel.ReviewPR
	unknownOwner := false
	for _, p := range prs {
		if p.Ask != "team" {
			continue
		}
		teamPRs = append(teamPRs, p)
		if !p.TeamsKnown {
			unknownOwner = true
		}
	}
	if len(teamPRs) == 0 {
		fmt.Fprintln(w, title)
		fmt.Fprintln(w, "  なし")
		return
	}
	if unknownOwner {
		fmt.Fprintf(w, "%s (%s)\n", title, tReviewTeamsAllShown.In(l))
	} else {
		fmt.Fprintln(w, title)
	}
	teamSet := map[string]bool{}
	cands := make([][]string, len(teamPRs))
	for i, p := range teamPRs {
		src := p.Teams
		if p.TeamsKnown {
			src = p.ViewerTeams
		}
		seen := map[string]bool{}
		for _, x := range src {
			t := x.String()
			if !validTeamHeading(t) || seen[t] {
				continue
			}
			seen[t] = true
			cands[i] = append(cands[i], t)
			teamSet[t] = true
		}
	}
	teams := make([]string, 0, len(teamSet))
	for t := range teamSet {
		teams = append(teams, t)
	}
	sort.Strings(teams)
	if len(teams) > maxTeamSubheadings {
		teams = teams[:maxTeamSubheadings]
	}
	allowed := map[string]bool{}
	for _, t := range teams {
		allowed[t] = true
	}
	type teamRow struct {
		pr     readmodel.ReviewPR
		others []string
	}
	byTeam := map[string][]teamRow{}
	var unknownTeam []readmodel.ReviewPR
	for i, p := range teamPRs {
		var matched []string
		for _, t := range cands[i] {
			if allowed[t] {
				matched = append(matched, t)
			}
		}
		if len(matched) == 0 {
			unknownTeam = append(unknownTeam, p)
			continue
		}
		sort.Strings(matched)
		for idx, t := range matched {
			var extra []string
			for j, o := range matched {
				if j != idx {
					extra = append(extra, plusSlug(o))
				}
			}
			byTeam[t] = append(byTeam[t], teamRow{pr: p, others: extra})
		}
	}
	for _, t := range teams {
		rows := byTeam[t]
		if len(rows) == 0 {
			continue
		}
		fmt.Fprintf(w, "  %s\n", oneLine(t))
		for _, row := range rows {
			writeReviewRow(w, row.pr, folder, repoWidth, numWidth, titleWidth, "    ", reviewNotes(row.pr, false, row.others))
		}
	}
	if len(unknownTeam) > 0 {
		fmt.Fprintf(w, "  %s\n", tReviewTeamUnknown.In(l))
		for _, p := range unknownTeam {
			writeReviewRow(w, p, folder, repoWidth, numWidth, titleWidth, "    ", reviewNotes(p, false, nil))
		}
	}
}

func validTeamHeading(s string) bool {
	if s == "" || s == "?" || oneLine(s) != s || termsafe.Visible(s) != s || strings.ContainsRune(s, ' ') {
		return false
	}
	owner, slug, ok := strings.Cut(s, "/")
	return ok && owner != "" && slug != ""
}

func plusSlug(team string) string {
	if _, slug, ok := strings.Cut(team, "/"); ok {
		return "+" + slug
	}
	return "+" + team
}

func writeReviewRow(w io.Writer, p readmodel.ReviewPR, folder bool, repoWidth, numWidth, titleWidth int, indent, notes string) {
	line := indent
	if folder {
		line += pad(oneLine(p.Repo), repoWidth) + "  "
	}
	line += pad(fmt.Sprintf("#%d", p.Number), numWidth) + "  " + pad(oneLine(p.Title), titleWidth) + "  @" + oneLine(p.Author)
	if notes != "" {
		line += "  " + oneLine(notes)
	}
	fmt.Fprintln(w, line)
}

// reviewNotes are what is said after a row: the change reviewing it, its teams or other
// viewer teams (+slug).
func reviewNotes(p readmodel.ReviewPR, includeTeams bool, extraTeams []string) string {
	var notes []string
	if p.Draft {
		notes = append(notes, "下書き")
	}
	if p.ReviewingChange != "" {
		s := "▸ レビュー中"
		if p.Answered > 0 {
			s += fmt.Sprintf("・返事あり %d", p.Answered)
		}
		notes = append(notes, s)
	}
	if includeTeams && len(p.Teams) > 0 {
		var ts []string
		for _, t := range p.Teams {
			ts = append(ts, t.String())
		}
		notes = append(notes, strings.Join(ts, ", "))
	}
	if len(extraTeams) > 0 {
		notes = append(notes, strings.Join(extraTeams, " "))
	}
	if p.TeamUnsure {
		notes = append(notes, "チーム?")
	}
	return strings.Join(notes, "  ")
}

// maxTitlePad is the widest the titles' column is padded to: a longer title is written
// whole, and pushes only its own row's login along.
const maxTitlePad = 48

// oneLine is s with its line breaks and tabs as spaces (textfit.OneLine, as the TUI's): a
// title or a name from GitHub with a newline would make a line of its own, a fake row, and
// a tab is wider than ansi.StringWidth counts.
// It takes a termsafe.Text as it is (#155).
func oneLine[S ~string](s S) string { return textfit.OneLine(string(s)) }

// pad is s with spaces after it up to width columns of a terminal (a wide character, as
// of CJK, is two).
func pad(s string, width int) string {
	return s + strings.Repeat(" ", max(width-ansi.StringWidth(s), 0))
}

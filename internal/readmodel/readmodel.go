// Package readmodel holds the shapes the entry points show: the CLI's --json, the MCP
// tools' results (design.md 6 章) and, later, the TUI. One shape for all, so that an agent
// reads the same thing whichever entry point it uses.
//
// Every string here is terminal-safe: text goes through termsafe.String; code and paths
// go through termsafe.Visible, so that a direction control in them is shown, not hidden.
package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// Comment is one comment. The writer comes from the store's column, never from the body.
type Comment struct {
	ID         string `json:"id"`
	Author     string `json:"author"`
	AuthorKind string `json:"author_kind"`
	Body       string `json:"body"`
	Round      *int   `json:"round"`
	Draft      bool   `json:"draft,omitempty"` // only the user sees drafts (their own)
	CreatedAt  string `json:"created_at"`
}

// Position is where a thread points now.
type Position struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line"`
	Line      int    `json:"line"`
}

// Anchor is a line thread's position (null for a thread on the whole change).
type Anchor struct {
	Path      string    `json:"path"`
	Side      string    `json:"side"`
	StartLine int       `json:"start_line"`
	Line      int       `json:"line"`
	CommitOID string    `json:"commit_oid"`
	Current   *Position `json:"current"` // null when outdated
	Outdated  bool      `json:"outdated"`
}

// FixCommit is a commit linked to a thread as its fix.
type FixCommit struct {
	OID     string `json:"oid"`
	Subject string `json:"subject"`
	Source  string `json:"source"`
	Lost    bool   `json:"lost"`
}

// Thread is a thread with the comments the viewer may read.
type Thread struct {
	ID         string      `json:"id"`
	State      string      `json:"state"`
	Anchor     *Anchor     `json:"anchor"`
	Comments   []Comment   `json:"comments"`
	FixCommits []FixCommit `json:"fix_commits"`
	NeedsAgent bool        `json:"needs_agent"` // open, and its last sent comment is the user's
}

// ThreadCounts are a change's threads by state.
type ThreadCounts struct {
	Open      int `json:"open"`
	Addressed int `json:"addressed"`
	Resolved  int `json:"resolved"`
}

// ChangeSummary is a change in a list.
type ChangeSummary struct {
	ID          string       `json:"id"`
	Repo        string       `json:"repo"`
	Base        string       `json:"base"`
	Head        string       `json:"head"`
	BaseOID     string       `json:"base_oid"`
	HeadOID     string       `json:"head_oid"`
	ReviewedOID string       `json:"reviewed_oid"`
	Turn        string       `json:"turn"`
	Round       int          `json:"round"`
	State       string       `json:"state"`
	Title       string       `json:"title"`
	Threads     ThreadCounts `json:"threads"`
}

// Commit is one commit of a change.
type Commit struct {
	OID     string `json:"oid"`
	Subject string `json:"subject"`
}

// FileSummary is one file of a change's diff.
type FileSummary struct {
	Path      string `json:"path"`
	OldPath   string `json:"old_path,omitempty"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

// ChangeDetail is a change with its description, commits and files (get_review).
type ChangeDetail struct {
	ChangeSummary
	Body             string        `json:"body"`
	Commits          []Commit      `json:"commits"`
	Files            []FileSummary `json:"files"`
	LastRoundMessage string        `json:"last_round_message,omitempty"`
}

// DiffLine is one line of a hunk. Old and New are 0 (left out) on the side the line is not on.
type DiffLine struct {
	Kind string `json:"kind"`
	Old  int    `json:"old,omitempty"`
	New  int    `json:"new,omitempty"`
	Text string `json:"text"`
}

// DiffHunk is one hunk.
type DiffHunk struct {
	OldStart int        `json:"old_start"`
	OldLines int        `json:"old_lines"`
	NewStart int        `json:"new_start"`
	NewLines int        `json:"new_lines"`
	Lines    []DiffLine `json:"lines"`
}

// DiffFile is one file of a diff.
type DiffFile struct {
	Path    string     `json:"path"`
	OldPath string     `json:"old_path,omitempty"`
	Status  string     `json:"status"`
	Binary  bool       `json:"binary"`
	Hunks   []DiffHunk `json:"hunks"`
	// Marked is whether the path, the old path or a line has a direction control or a tag
	// character, shown as ⟨U+XXXX⟩ (judged on the text itself, not on what is shown).
	Marked bool `json:"marked,omitempty"`
	// PathAltered is whether the path or the old path is shown other than it is (termsafe
	// changed it: a control, a direction control, invalid UTF-8): the path shown is not the
	// file's, so it takes no comment and no preview.
	PathAltered bool `json:"path_altered,omitempty"`
}

// Diff is a change's diff (get_diff). With the range since_review, BaseOID is the head the
// user last saw; with thread, the diff is of the thread's fix commits as one, BaseOID the
// first parent of the oldest and HeadOID the newest. Note says what was shown instead of
// what was asked (the whole diff when the head last seen is not in the history, …).
type Diff struct {
	BaseOID string `json:"base_oid"`
	HeadOID string `json:"head_oid"`
	Range   string `json:"range,omitempty"`
	Note    string `json:"note,omitempty"`
	// FixCommits are, with the range thread, the fix commits the diff has (oldest first).
	FixCommits []string   `json:"fix_commits,omitempty"`
	Files      []DiffFile `json:"files"`
	Truncated  bool       `json:"truncated"`
	Cursor     string     `json:"cursor,omitempty"`
}

// timeText is a time as the outputs write it.
func timeText(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// FromComment shows c.
func FromComment(c review.Comment) Comment {
	out := Comment{
		ID:         c.ID,
		Author:     termsafe.String(string(c.Author)),
		AuthorKind: string(c.Author.Kind()),
		Body:       termsafe.String(c.Body),
		Draft:      c.State == review.Draft,
		CreatedAt:  timeText(c.CreatedAt),
	}
	if c.Round > 0 {
		r := c.Round
		out.Round = &r
	}
	return out
}

// FromThread shows th with the comments of it viewer may read (oldest first). comments
// are all of the thread's: needs_agent is decided on the sent ones, whoever looks.
func FromThread(th review.Thread, comments []review.Comment, viewer actor.Actor) Thread {
	out := Thread{ID: th.ID, State: string(th.State), Comments: []Comment{}, FixCommits: []FixCommit{}}
	for _, c := range comments {
		if c.VisibleTo(viewer) {
			out.Comments = append(out.Comments, FromComment(c))
		}
	}
	out.NeedsAgent = review.NeedsAgent(th, comments)
	if a := th.Anchor; a != nil {
		out.Anchor = &Anchor{Path: termsafe.Visible(a.Path), Side: string(a.Side), StartLine: a.StartLine, Line: a.Line,
			CommitOID: a.CommitOID, Outdated: th.Outdated}
		if c := th.Current; c != nil && !th.Outdated {
			out.Anchor.Current = &Position{Path: termsafe.Visible(c.Path), StartLine: c.StartLine, Line: c.Line}
		}
	}
	return out
}

// FromFixLinks shows a thread's fix commits, with their subjects by oid (a commit that is
// gone has none).
func FromFixLinks(links []review.FixLink, subjects map[string]string) []FixCommit {
	out := make([]FixCommit, 0, len(links))
	for _, l := range links {
		out = append(out, FixCommit{OID: l.OID, Subject: termsafe.String(subjects[l.OID]), Source: string(l.Source), Lost: l.Lost})
	}
	return out
}

// FromChange shows c in a list. repo is "owner/name" ("" when not known).
func FromChange(c review.Change, repo string, counts ThreadCounts) ChangeSummary {
	return ChangeSummary{
		ID: c.ID, Repo: termsafe.String(repo), Base: termsafe.Visible(c.BaseBranch), Head: termsafe.Visible(c.HeadBranch),
		BaseOID: c.BaseOID, HeadOID: c.HeadOID, ReviewedOID: c.ReviewedOID, Turn: string(c.Turn), Round: c.Round,
		State: string(c.State), Title: termsafe.String(c.Title), Threads: counts,
	}
}

// FromCommits shows commits.
func FromCommits(cs []review.Commit) []Commit {
	out := make([]Commit, 0, len(cs))
	for _, c := range cs {
		out = append(out, Commit{OID: c.OID, Subject: termsafe.String(c.Subject)})
	}
	return out
}

// FromFiles shows the files of a diff without their hunks.
func FromFiles(files []anchor.File) []FileSummary {
	out := make([]FileSummary, 0, len(files))
	for _, f := range files {
		out = append(out, FileSummary{Path: termsafe.Visible(f.Path), OldPath: termsafe.Visible(f.OldPath), Status: string(f.Status),
			Additions: f.Additions, Deletions: f.Deletions})
	}
	return out
}

// FromDiff shows the files of a diff with their hunks.
func FromDiff(files []anchor.File) []DiffFile {
	out := make([]DiffFile, 0, len(files))
	for _, f := range files {
		df := DiffFile{Path: termsafe.Visible(f.Path), OldPath: termsafe.Visible(f.OldPath), Status: string(f.Status),
			Binary: f.Binary, Hunks: make([]DiffHunk, 0, len(f.Hunks)), Marked: termsafe.Marked(f.Path) || termsafe.Marked(f.OldPath)}
		df.PathAltered = df.Path != f.Path || df.OldPath != f.OldPath
		for _, h := range f.Hunks {
			dh := DiffHunk{OldStart: h.OldStart, OldLines: h.OldLines, NewStart: h.NewStart, NewLines: h.NewLines,
				Lines: make([]DiffLine, 0, len(h.Lines))}
			for _, l := range h.Lines {
				df.Marked = df.Marked || termsafe.Marked(l.Text)
				dh.Lines = append(dh.Lines, DiffLine{Kind: string(l.Kind), Old: l.Old, New: l.New, Text: termsafe.Visible(l.Text)})
			}
			df.Hunks = append(df.Hunks, dh)
		}
		out = append(out, df)
	}
	return out
}

// NextAction is what the agent does next, by the change's state and turn (design.md 6 章).
func NextAction(state review.State, turn review.Turn) string {
	switch state {
	case review.StatePublished:
		return "PR を出しました。この変更のローカルのレビューは終わりです"
	case review.StateClosed:
		return "この変更は閉じられました"
	}
	if turn == review.TurnAgent {
		return "needs_agent のスレッドを 1 指摘 1 コミットで直し (trailer Yugao-Thread:)、mark_addressed か reply をしてから request_review を呼んでください"
	}
	return "ユーザーがレビューしています。wait_for_review で待ってください。PR を出すのはユーザーが TUI で承認したときで、あなたは push も PR の作成もしません"
}

// NextActionCLI is NextAction with the CLI's commands in place of the MCP tools' names.
func NextActionCLI(state review.State, turn review.Turn) string {
	switch {
	case state == review.StatePublished || state == review.StateClosed:
		return NextAction(state, turn)
	case turn == review.TurnAgent:
		return "needs_agent のスレッド (yugao thread list --needs-agent) を 1 指摘 1 コミットで直し (trailer Yugao-Thread:)、yugao thread addressed か yugao thread reply をしてから yugao review request を実行してください"
	}
	return "ユーザーがレビューしています。yugao review wait で待ってください。PR を出すのはユーザーが TUI で承認したときで、あなたは push も PR の作成もしません"
}

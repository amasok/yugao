package review

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// goodFacts hold every condition of design-link.md 1 章.
func goodFacts() AutoLinkFacts {
	oid := strings.Repeat("a", 40)
	r := LinkRead{Repo: "Octo/Hello", Number: 3, NodeID: "PR_3", State: PROpen, HeadBranch: "feat/x", BaseBranch: "main", HeadOID: oid,
		ViewerDidAuthor: true, Commits: 1}
	return AutoLinkFacts{Target: "octo/hello", Meta: RepoMeta{Owner: "octo", Name: "hello"},
		Change:   Change{ID: "chg_1", Role: RoleMine, State: StateOpen, HeadBranch: "feat/x", BaseBranch: "main"},
		LocalOID: oid, Read: r, Heads: HeadPRs{PRs: []LinkRead{r}, Complete: true}}
}

// Each condition not held alone is told alone, and in words of both languages; with every
// one held nothing is.
func TestAutoLinkMisses(t *testing.T) {
	t.Parallel()
	if got := AutoLinkMisses(goodFacts()); len(got) != 0 {
		t.Fatalf("every condition holds: %v", got)
	}
	withProposal := goodFacts()
	withProposal.Proposal = &LinkProposal{Repo: "octo/hello", Number: 3, NodeID: "PR_3"}
	if got := AutoLinkMisses(withProposal); len(got) != 0 {
		t.Errorf("a proposal of the same pull request: %v", got)
	}
	for _, tc := range []struct {
		name string
		edit func(f *AutoLinkFacts)
		want AutoLinkMiss
	}{
		{"nothing registered", func(f *AutoLinkFacts) { f.Target = "" }, MissRepo},
		{"another repo_meta", func(f *AutoLinkFacts) { f.Meta.Name = "other" }, MissRepo},
		{"read of another repository", func(f *AutoLinkFacts) { f.Read.Repo = "octo/other" }, MissRepo},
		{"closed", func(f *AutoLinkFacts) { f.Read.State = "CLOSED" }, MissNotOpen},
		{"merged", func(f *AutoLinkFacts) { f.Read.State = "MERGED" }, MissNotOpen},
		{"no state", func(f *AutoLinkFacts) { f.Read.State = "" }, MissNotOpen},
		{"a fork's", func(f *AutoLinkFacts) { f.Read.CrossRepository = true }, MissFork},
		{"too many commits", func(f *AutoLinkFacts) { f.Read.Commits = MaxPRCommits + 1 }, MissTooLarge},
		{"another person's", func(f *AutoLinkFacts) { f.Read.ViewerDidAuthor = false }, MissNotYours},
		{"another head", func(f *AutoLinkFacts) { f.Read.HeadBranch = "feat/X" }, MissHead},
		{"another base", func(f *AutoLinkFacts) { f.Read.BaseBranch = "dev" }, MissBase},
		{"another commit here", func(f *AutoLinkFacts) { f.LocalOID = strings.Repeat("b", 40) }, MissCommit},
		{"no branch here", func(f *AutoLinkFacts) { f.LocalOID = "" }, MissCommit},
		{"no commit at all", func(f *AutoLinkFacts) { f.LocalOID, f.Read.HeadOID = "", "" }, MissCommit},
		{"another open one of the head", func(f *AutoLinkFacts) {
			f.Heads.PRs = append(f.Heads.PRs, LinkRead{Number: 4, NodeID: "PR_4", BaseBranch: "dev"})
		}, MissMany},
		{"not all read", func(f *AutoLinkFacts) { f.Heads.Complete = false }, MissUnread},
		{"not in the list read", func(f *AutoLinkFacts) { f.Heads.PRs = nil }, MissUnread},
		{"linked elsewhere", func(f *AutoLinkFacts) { f.LinkedElsewhere = true }, MissLinkedElsewhere},
		{"proposed elsewhere", func(f *AutoLinkFacts) { f.ProposedElsewhere = true }, MissProposedElsewhere},
		{"the proposal of another number", func(f *AutoLinkFacts) {
			f.Proposal = &LinkProposal{Repo: "octo/hello", Number: 4, NodeID: "PR_3"}
		}, MissProposal},
		{"the proposal of another node", func(f *AutoLinkFacts) {
			f.Proposal = &LinkProposal{Repo: "octo/hello", Number: 3, NodeID: "PR_4"}
		}, MissProposal},
		{"the proposal of another repository", func(f *AutoLinkFacts) {
			f.Proposal = &LinkProposal{Repo: "octo/other", Number: 3, NodeID: "PR_3"}
		}, MissProposal},
		{"published", func(f *AutoLinkFacts) { f.Change.State = StatePublished }, MissChange},
		{"closed change", func(f *AutoLinkFacts) { f.Change.State = StateClosed }, MissChange},
		{"a number already", func(f *AutoLinkFacts) { f.Change.PRNumber = 3 }, MissChange},
		{"another person's change", func(f *AutoLinkFacts) { f.Change.Role = RoleTheirs }, MissChange},
		{"a send not finished", func(f *AutoLinkFacts) { f.Unfinished = true }, MissUnfinished},
		{"taken off", func(f *AutoLinkFacts) { f.Undone = true }, MissUndone},
	} {
		f := goodFacts()
		tc.edit(&f)
		if got := AutoLinkMisses(f); !slices.Equal(got, []AutoLinkMiss{tc.want}) {
			t.Errorf("%s: %v, want %s", tc.name, got, tc.want)
		}
		if ja, en := tc.want.In(i18n.Ja), tc.want.In(i18n.En); ja == string(tc.want) || en == string(tc.want) || ja == en {
			t.Errorf("%s is not said: %q %q", tc.want, ja, en)
		}
	}
	// Several are all told, in their order.
	f := goodFacts()
	f.Undone, f.Read.BaseBranch, f.LocalOID = true, "dev", ""
	if got := AutoLinkMisses(f); !slices.Equal(got, []AutoLinkMiss{MissBase, MissCommit, MissUndone}) {
		t.Errorf("several: %v", got)
	}
	// A pull request into its own head is of no base.
	f = goodFacts()
	f.Change.BaseBranch, f.Read.BaseBranch = "feat/x", "feat/x"
	if got := AutoLinkMisses(f); !slices.Contains(got, MissBase) {
		t.Errorf("into itself: %v", got)
	}
}

func TestHeadPRsPick(t *testing.T) {
	t.Parallel()
	pr := func(n int, base string, mine bool) LinkRead {
		return LinkRead{Number: n, BaseBranch: base, ViewerDidAuthor: mine}
	}
	for _, tc := range []struct {
		name string
		prs  []LinkRead
		want int
	}{
		{"none", nil, 0},
		{"of the base before another's", []LinkRead{pr(1, "dev", true), pr(2, "main", false)}, 2},
		{"the viewer's of the base", []LinkRead{pr(1, "main", false), pr(2, "main", true)}, 2},
		{"the first of equals", []LinkRead{pr(5, "main", true), pr(4, "main", true)}, 5},
		{"another base when there is no other", []LinkRead{pr(1, "dev", false)}, 1},
	} {
		got, ok := HeadPRs{PRs: tc.prs}.Pick("main")
		if got.Number != tc.want || ok != (tc.want > 0) {
			t.Errorf("%s: #%d %v, want #%d", tc.name, got.Number, ok, tc.want)
		}
	}
}

func TestAutoLinkUndoneAndCounts(t *testing.T) {
	t.Parallel()
	if (AutoLink{}).Undone() || !(AutoLink{UndoneAt: time.Unix(0, 0)}).Undone() {
		t.Error("Undone")
	}
	if (UnlinkCounts{}).Any() || !(UnlinkCounts{Reviewers: 1}).Any() {
		t.Error("Any")
	}
	seen := map[string]bool{}
	for _, w := range []UnlinkBlock{UnlinkNotAuto, UnlinkUnfinished, UnlinkSent} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			s := (&UnlinkBlockedError{Why: w}).Localize(l)
			if s == "" || seen[s] {
				t.Errorf("%s: %q", w, s)
			}
			seen[s] = true
		}
	}
}

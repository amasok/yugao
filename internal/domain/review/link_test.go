package review

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

const linkChange ChangeID = "chg_01HZZZZZZZZZZZZZZZZZZZZZZZ"

func linkIn() LinkProposalIn {
	return LinkProposalIn{
		Repo: "octo/app", Number: 42, NodeID: "PR_kwDOabc", HeadBranch: "fix-cache", BaseBranch: "main",
		HeadOID: strings.Repeat("a", 40), Author: "octocat", Title: "Fix the cache",
		By: actor.AgentMCP("claude-code"), At: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
	}
}

func TestNewLinkProposal(t *testing.T) {
	p, err := NewLinkProposal(linkChange, linkIn())
	if err != nil {
		t.Fatal(err)
	}
	if p.ChangeID != linkChange || p.Number != 42 || p.Approved() {
		t.Fatalf("%+v", p)
	}
	in := linkIn()
	in.HeadOID = strings.Repeat("b", 64)
	if _, err := NewLinkProposal(linkChange, in); err != nil {
		t.Errorf("a SHA-256 oid: %v", err)
	}
}

// Every value not of its form is refused before it can reach git (design.md 3.2 の 1 行目).
func TestNewLinkProposalRefusesForms(t *testing.T) {
	for name, edit := range map[string]func(*LinkProposalIn){
		"repo no slash":   func(in *LinkProposalIn) { in.Repo = "octoapp" },
		"repo dotdot":     func(in *LinkProposalIn) { in.Repo = "octo/.." },
		"number 0":        func(in *LinkProposalIn) { in.Number = 0 },
		"number too big":  func(in *LinkProposalIn) { in.Number = MaxPRNumber + 1 },
		"node id empty":   func(in *LinkProposalIn) { in.NodeID = "" },
		"node id space":   func(in *LinkProposalIn) { in.NodeID = "PR x" },
		"head option":     func(in *LinkProposalIn) { in.HeadBranch = "--upload-pack=x" },
		"head dotdot":     func(in *LinkProposalIn) { in.HeadBranch = "a..b" },
		"head control":    func(in *LinkProposalIn) { in.HeadBranch = "a\x1b[31m" },
		"head bidi":       func(in *LinkProposalIn) { in.HeadBranch = "a‮b" },
		"head lock":       func(in *LinkProposalIn) { in.HeadBranch = "a/b.lock" },
		"head too long":   func(in *LinkProposalIn) { in.HeadBranch = strings.Repeat("a", 256) },
		"base empty":      func(in *LinkProposalIn) { in.BaseBranch = "" },
		"base colon":      func(in *LinkProposalIn) { in.BaseBranch = "a:b" },
		"oid short":       func(in *LinkProposalIn) { in.HeadOID = "abc" },
		"oid upper":       func(in *LinkProposalIn) { in.HeadOID = strings.Repeat("A", 40) },
		"author empty":    func(in *LinkProposalIn) { in.Author = "" },
		"author bot":      func(in *LinkProposalIn) { in.Author = "app[bot]" },
		"author too long": func(in *LinkProposalIn) { in.Author = strings.Repeat("a", 40) },
		"no time":         func(in *LinkProposalIn) { in.At = time.Time{} },
	} {
		in := linkIn()
		edit(&in)
		if _, err := NewLinkProposal(linkChange, in); !errors.Is(err, ErrLinkBadValue) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := NewLinkProposal("chg_1", linkIn()); !errors.Is(err, ErrLinkBadValue) {
		t.Errorf("a change id not of its form: %v", err)
	}
}

// Only an agent proposes (OpProposeLink).
func TestNewLinkProposalWriter(t *testing.T) {
	for _, by := range []actor.Actor{actor.UserTUI, actor.UserWeb, "github:octocat", ""} {
		in := linkIn()
		in.By = by
		if _, err := NewLinkProposal(linkChange, in); err == nil {
			t.Errorf("%q may propose", by)
		}
	}
	in := linkIn()
	in.By = actor.AgentCLI
	if _, err := NewLinkProposal(linkChange, in); err != nil {
		t.Errorf("agent:cli: %v", err)
	}
}

func TestNewLinkProposalTitle(t *testing.T) {
	in := linkIn()
	in.Title = strings.Repeat("あ", MaxPRTitle+10) + "\n"
	p, err := NewLinkProposal(linkChange, in)
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(p.Title)); n != MaxPRTitle {
		t.Errorf("the title has %d characters", n)
	}
	in.Title = "a\nb\tc\xff"
	p, _ = NewLinkProposal(linkChange, in)
	if p.Title != "a b c�" {
		t.Errorf("title %q", p.Title)
	}
	in.Title = ""
	if _, err := NewLinkProposal(linkChange, in); err != nil {
		t.Errorf("an empty title: %v", err)
	}
}

func TestLinkProposalLive(t *testing.T) {
	p, _ := NewLinkProposal(linkChange, linkIn())
	c := Change{ID: linkChange, State: StateOpen}
	if !p.Live(c) {
		t.Error("an open change's proposal is not live")
	}
	for _, s := range []State{StatePublished, StateClosed} {
		if p.Live(Change{ID: linkChange, State: s}) {
			t.Errorf("live on a %s change", s)
		}
	}
	if p.Live(Change{ID: "chg_01HAAAAAAAAAAAAAAAAAAAAAAA", State: StateOpen}) {
		t.Error("live on another change")
	}
	p.ApprovalID, p.ApprovedBy, p.ApprovedAt, p.Fingerprint = "ap_x", actor.UserTUI, time.Now(), strings.Repeat("0", 64)
	if p.Live(c) {
		t.Error("an approved proposal is live")
	}
}

func linkSeen() LinkSeen {
	return LinkSeen{
		Repo: "Octo/App", Number: 42, NodeID: "PR_kwDOabc", HeadBranch: "fix-cache", BaseBranch: "main",
		HeadOID: strings.Repeat("a", 40), ViewerDidAuthor: true, ViewerID: "U_1", ChangeID: linkChange,
	}
}

// The fingerprint changes when any of its 9 values changes; the repository's case does not
// count (design.md 4.3).
func TestLinkFingerprint(t *testing.T) {
	base := LinkFingerprint(linkSeen())
	if !ValidFingerprint(base) {
		t.Fatalf("fingerprint %q", base)
	}
	if base != LinkFingerprint(linkSeen()) {
		t.Fatal("not stable")
	}
	lower := linkSeen()
	lower.Repo = "octo/app"
	if LinkFingerprint(lower) != base {
		t.Error("the repository's case changes the fingerprint")
	}
	for name, edit := range map[string]func(*LinkSeen){
		"repo":     func(s *LinkSeen) { s.Repo = "octo/app2" },
		"number":   func(s *LinkSeen) { s.Number = 43 },
		"node id":  func(s *LinkSeen) { s.NodeID = "PR_other" },
		"head":     func(s *LinkSeen) { s.HeadBranch = "fix-cache2" },
		"base":     func(s *LinkSeen) { s.BaseBranch = "develop" },
		"head oid": func(s *LinkSeen) { s.HeadOID = strings.Repeat("b", 40) },
		"author":   func(s *LinkSeen) { s.ViewerDidAuthor = false },
		"viewer":   func(s *LinkSeen) { s.ViewerID = "U_2" },
		"change":   func(s *LinkSeen) { s.ChangeID = "chg_01HAAAAAAAAAAAAAAAAAAAAAAA" },
	} {
		s := linkSeen()
		edit(&s)
		if LinkFingerprint(s) == base {
			t.Errorf("%s does not change the fingerprint", name)
		}
	}
	// Values are not run together: moving a character from one to the next changes it.
	a, b := linkSeen(), linkSeen()
	a.HeadBranch, a.BaseBranch = "ab", "c"
	b.HeadBranch, b.BaseBranch = "a", "bc"
	if LinkFingerprint(a) == LinkFingerprint(b) {
		t.Error("head and base run together")
	}
}

func TestLinkReadSeen(t *testing.T) {
	r := LinkRead{
		ViewerID: "U_1", ViewerLogin: "octocat", Repo: "Octo/App", Number: 42, NodeID: "PR_kwDOabc",
		State: PROpen, Title: "t", HeadBranch: "fix-cache", BaseBranch: "main", HeadOID: strings.Repeat("a", 40),
		ViewerDidAuthor: true, AuthorLogin: "octocat", Commits: 3,
	}
	if got := r.Seen(linkChange); got != linkSeen() {
		t.Errorf("%+v", got)
	}
}

func TestLinkErrors(t *testing.T) {
	err := LinkBaseDiffers("develop", "main")
	if !errors.Is(err, ErrLinkBaseDiffers) {
		t.Error("not ErrLinkBaseDiffers")
	}
	if got := i18n.Message(i18n.Ja, err); !strings.Contains(got, "develop") || !strings.Contains(got, "main") {
		t.Errorf("ja %q", got)
	}
	err = LinkCannotStart(42, "fix-cache", ErrNoCommits)
	if !errors.Is(err, ErrLinkCannotStart) || !errors.Is(err, ErrNoCommits) {
		t.Errorf("%v does not wrap both", err)
	}
	if got := i18n.Message(i18n.En, err); !strings.Contains(got, "#42") || !strings.Contains(got, "fix-cache") ||
		i18n.HasJapanese(got) {
		t.Errorf("en %q", got)
	}
}

func TestValidRef(t *testing.T) {
	for _, s := range []string{"main", "fix/cache-1", "feature/日本語", "v1.2"} {
		if !ValidRef(s) {
			t.Errorf("%q refused", s)
		}
	}
	for _, s := range []string{"", "-x", "@", "a..b", "a@{1}", "a//b", "a/", "a.", "/a", ".a", "a/.b",
		"a.lock", "a b", "a~1", "a^", "a?", "a*", "a[", "a\\b", "a\x7f", "a​b", "a ", "\xff",
		// What a terminal would not show (internal/termsafe drops them; the reviewer's L1).
		"aㅤb", "a︀b", "a͏b", "️x", "a\U000E0100b", "a‍b", "a�b", "a\u0085b",
		"aᅟb", "a឴b", "a᠋b", "a⁥b", "a￰b", "ab", "a﷐b", "a\U0001fffeb"} {
		if ValidRef(s) {
			t.Errorf("%q kept", s)
		}
	}
}

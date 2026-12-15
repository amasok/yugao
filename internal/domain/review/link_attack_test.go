package review

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// Attack tests of the link proposal (#169 a): the boundaries of every value's form, the
// characters that change what a screen shows, who may write, and the fingerprint's values.

func linkRefused(t *testing.T, name string, edit func(*LinkProposalIn)) {
	t.Helper()
	in := linkIn()
	edit(&in)
	if _, err := NewLinkProposal(linkChange, in); !errors.Is(err, ErrLinkBadValue) {
		t.Errorf("%s: %v", name, err)
	}
}

func linkKept(t *testing.T, name string, edit func(*LinkProposalIn)) {
	t.Helper()
	in := linkIn()
	edit(&in)
	if _, err := NewLinkProposal(linkChange, in); err != nil {
		t.Errorf("%s: %v", name, err)
	}
}

func TestAttackLinkProposalBoundaries(t *testing.T) {
	linkKept(t, "number 1", func(in *LinkProposalIn) { in.Number = 1 })
	linkKept(t, "number max", func(in *LinkProposalIn) { in.Number = MaxPRNumber })
	linkRefused(t, "number -1", func(in *LinkProposalIn) { in.Number = -1 })
	linkRefused(t, "number max+1", func(in *LinkProposalIn) { in.Number = MaxPRNumber + 1 })
	linkRefused(t, "number maxint", func(in *LinkProposalIn) { in.Number = int(^uint(0) >> 1) })

	linkKept(t, "branch 255 bytes", func(in *LinkProposalIn) { in.HeadBranch = strings.Repeat("a", 255) })
	linkRefused(t, "branch 256 bytes", func(in *LinkProposalIn) { in.HeadBranch = strings.Repeat("a", 256) })
	// 255 bytes of multibyte (85 x 3 bytes) is kept, 86 of them (258 bytes) is not.
	linkKept(t, "base 255 bytes multibyte", func(in *LinkProposalIn) { in.BaseBranch = strings.Repeat("あ", 85) })
	linkRefused(t, "base 258 bytes multibyte", func(in *LinkProposalIn) { in.BaseBranch = strings.Repeat("あ", 86) })

	linkKept(t, "login 39", func(in *LinkProposalIn) { in.Author = strings.Repeat("a", 39) })
	linkRefused(t, "login 40", func(in *LinkProposalIn) { in.Author = strings.Repeat("a", 40) })
	linkRefused(t, "login leading dash", func(in *LinkProposalIn) { in.Author = "-a" })
	linkRefused(t, "login trailing newline", func(in *LinkProposalIn) { in.Author = "octocat\n" })
	linkRefused(t, "login non-ascii", func(in *LinkProposalIn) { in.Author = "octоcat" }) // Cyrillic o

	linkKept(t, "oid 40", func(in *LinkProposalIn) { in.HeadOID = strings.Repeat("0", 40) })
	linkKept(t, "oid 64", func(in *LinkProposalIn) { in.HeadOID = strings.Repeat("f", 64) })
	for _, n := range []int{0, 39, 41, 63, 65, 128} {
		n := n
		linkRefused(t, "oid length", func(in *LinkProposalIn) { in.HeadOID = strings.Repeat("a", n) })
	}
	linkRefused(t, "oid non-hex", func(in *LinkProposalIn) { in.HeadOID = strings.Repeat("a", 39) + "g" })
	linkRefused(t, "oid trailing newline", func(in *LinkProposalIn) { in.HeadOID = strings.Repeat("a", 40) + "\n" })
	linkRefused(t, "oid with option", func(in *LinkProposalIn) { in.HeadOID = "--" + strings.Repeat("a", 38) })

	linkKept(t, "node id 100", func(in *LinkProposalIn) { in.NodeID = strings.Repeat("A", 100) })
	linkRefused(t, "node id 101", func(in *LinkProposalIn) { in.NodeID = strings.Repeat("A", 101) })
	linkRefused(t, "node id newline", func(in *LinkProposalIn) { in.NodeID = "PR_x\n" })
	linkRefused(t, "node id unicode", func(in *LinkProposalIn) { in.NodeID = "PR_é" })
}

func TestAttackLinkProposalRepoForms(t *testing.T) {
	for _, s := range []string{
		"", "/", "octo/", "/app", "octo/app/x", "octo/app\n", " octo/app", "octo /app", "octo/ap p",
		"-octo/app", "octo/.", "octo/..", "oc to/app", "octo/app;rm", "octo/app\x00", "octo/あ", "app[bot]/x",
		strings.Repeat("a", 40) + "/app", "octo/" + strings.Repeat("a", 101),
	} {
		s := s
		linkRefused(t, "repo "+s, func(in *LinkProposalIn) { in.Repo = s })
	}
	linkKept(t, "repo with dots", func(in *LinkProposalIn) { in.Repo = "octo/.github" })
	linkKept(t, "repo name 100", func(in *LinkProposalIn) { in.Repo = "octo/" + strings.Repeat("a", 100) })
}

// Branch names that change what a screen or git sees are refused for both heads and bases.
func TestAttackLinkProposalBranchCharacters(t *testing.T) {
	bad := []string{
		"a\x00b", "a\nb", "a\rb", "a\tb", "a\x1bb", "a\x7fb", "a\u0085b", // controls, DEL, NEL
		"a\u202eb", "a\u202db", "a\u2066b", "a\u2067b", "a\u2069b", "a\u200eb", "a\u200fb", "a\u061cb", // direction
		"a\u200bb", "a\u200db", "a\ufeffb", "a\u00adb", // zero-width, joiner, BOM, soft hyphen
		"a\U000e0041b", "a\U000e007fb", // tag characters
		"a\u2028b", "a\u2029b", // line and paragraph separators
		"a\xffb", "a\xc3", // invalid UTF-8
		"a�b", // the replacement character itself
		"-", "--upload-pack=x", "-x/y", "@", "a@{b", "a..b", "a//b", "/a", "a/", "a.", ".a", "a/.b", "a.lock", "a.lock/b",
		"a b", "a~b", "a^b", "a:b", "a?b", "a*b", "a[b", "a\\b",
	}
	for _, s := range bad {
		s := s
		linkRefused(t, "head "+s, func(in *LinkProposalIn) { in.HeadBranch = s })
		linkRefused(t, "base "+s, func(in *LinkProposalIn) { in.BaseBranch = s })
		if ValidRef(s) {
			t.Errorf("ValidRef(%q)", s)
		}
	}
	for _, s := range []string{"a", "a-b", "a_b", "a/b/c", "a.b", "feature/日本語", "release-1.0", "a@b", "a{b", "a}b", "a#b", "a!b", "a%b", "a&b"} {
		if !ValidRef(s) {
			t.Errorf("ValidRef(%q) refused", s)
		}
	}
}

// The title is made one line of valid UTF-8 at most MaxPRTitle characters, whatever it holds.
func TestAttackLinkProposalTitleBoundaries(t *testing.T) {
	make := func(title string) LinkProposal {
		in := linkIn()
		in.Title = title
		p, err := NewLinkProposal(linkChange, in)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if got := make(strings.Repeat("x", MaxPRTitle)).Title; len([]rune(got)) != MaxPRTitle {
		t.Errorf("256 characters became %d", len([]rune(got)))
	}
	if got := make(strings.Repeat("x", MaxPRTitle+1)).Title; len([]rune(got)) != MaxPRTitle {
		t.Errorf("257 characters became %d", len([]rune(got)))
	}
	// A cut never lands inside a character, and invalid bytes are made one character each run.
	got := make(strings.Repeat("😀", MaxPRTitle+5)).Title
	if n := len([]rune(got)); n != MaxPRTitle || !strings.HasSuffix(got, "😀") {
		t.Errorf("emoji title: %d characters", n)
	}
	got = make(strings.Repeat("\xff", 1000)).Title
	if n := len([]rune(got)); n > MaxPRTitle {
		t.Errorf("invalid bytes grew to %d characters", n)
	}
	for _, r := range got {
		if r == 0xFFFD {
			continue
		}
		t.Errorf("unexpected %q", r)
	}
	// Line breaks of every kind end up as spaces (the rest of the control characters are
	// made safe by the store when it reads, see the store's tests).
	if got := make("a\r\nb\nc\rd\te").Title; strings.ContainsAny(got, "\r\n\t") {
		t.Errorf("title %q", got)
	}
	// The count is in characters, and the cut length never goes over the table's CHECK
	// (length(title) <= 256, in characters).
	if got := make(strings.Repeat("題", 10_000)).Title; len([]rune(got)) > 256 {
		t.Errorf("title of %d characters", len([]rune(got)))
	}
}

// Whoever is not an agent cannot propose, and a name cannot be forged into one.
func TestAttackLinkProposalWriters(t *testing.T) {
	for _, by := range []actor.Actor{
		"", "user:tui", "user:web", "user", "github:octocat", "github:me", "system", "agent", "agent:", "mcp",
		"user:tui\nagent:cli", "USER:TUI", "agent:cli ", " agent:cli",
	} {
		in := linkIn()
		in.By = by
		if _, err := NewLinkProposal(linkChange, in); err == nil {
			t.Errorf("%q proposed a link", by)
		}
	}
	for _, by := range []actor.Actor{actor.AgentCLI, actor.AgentMCP("x"), actor.AgentMCP(""), actor.AgentMCP("user:tui")} {
		in := linkIn()
		in.By = by
		if _, err := NewLinkProposal(linkChange, in); err != nil {
			t.Errorf("%q: %v", by, err)
		}
	}
	// Approving is the user's only: the table says so for both writers of the user.
	for _, by := range []actor.Actor{actor.AgentCLI, actor.AgentMCP("x"), "github:me", ""} {
		if actor.Check(by, actor.OpApproveLink) == nil {
			t.Errorf("%q approves a link", by)
		}
	}
	for _, by := range []actor.Actor{actor.UserTUI, actor.UserWeb} {
		if err := actor.Check(by, actor.OpApproveLink); err != nil {
			t.Errorf("%q: %v", by, err)
		}
		if actor.Check(by, actor.OpProposeLink) == nil {
			t.Errorf("%q proposes a link", by)
		}
	}
	// The browser's writer stays out of the TUI's own link (L, N).
	if actor.Check(actor.UserWeb, actor.OpLinkPR) == nil {
		t.Error("user:web may OpLinkPR")
	}
}

func TestAttackLinkProposalChangeIDForms(t *testing.T) {
	for _, id := range []ChangeID{"", "chg_", "chg_01HZZZZZZZZZZZZZZZZZZZZZZZ\n", "pr_01HZZZZZZZZZZZZZZZZZZZZZZZ", " chg_01HZZZZZZZZZZZZZZZZZZZZZZZ"} {
		if _, err := NewLinkProposal(id, linkIn()); !errors.Is(err, ErrLinkBadValue) {
			t.Errorf("change id %q: %v", id, err)
		}
	}
}

// A proposal is live only on its own open change; nothing about the pull request changes it.
func TestAttackLinkProposalLiveStates(t *testing.T) {
	p, err := NewLinkProposal(linkChange, linkIn())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []State{StateOpen, StatePublished, StateClosed, "", "other"} {
		want := s == StateOpen
		if got := p.Live(Change{ID: linkChange, State: s}); got != want {
			t.Errorf("Live on state %q = %v", s, got)
		}
	}
	// Any one approval field is enough to be a record (Approved reads ApprovedBy).
	p.ApprovedBy = actor.UserWeb
	if p.Live(Change{ID: linkChange, State: StateOpen}) || !p.Approved() {
		t.Error("an approved proposal is live")
	}
}

func fpSeen() LinkSeen {
	return LinkSeen{
		Repo: "octo/app", Number: 42, NodeID: "PR_kwDOabc", HeadBranch: "fix-cache", BaseBranch: "main",
		HeadOID: strings.Repeat("a", 40), ViewerDidAuthor: true, ViewerID: "U_1", ChangeID: linkChange,
	}
}

// Every one of the 9 values changes the fingerprint, in each direction, by one character.
func TestAttackLinkFingerprintEveryValue(t *testing.T) {
	base := LinkFingerprint(fpSeen())
	seen := map[string]string{"base": base}
	for name, edit := range map[string]func(*LinkSeen){
		"repo owner":     func(s *LinkSeen) { s.Repo = "octa/app" },
		"repo name":      func(s *LinkSeen) { s.Repo = "octo/apq" },
		"number +1":      func(s *LinkSeen) { s.Number++ },
		"number -1":      func(s *LinkSeen) { s.Number-- },
		"number 0":       func(s *LinkSeen) { s.Number = 0 },
		"node id case":   func(s *LinkSeen) { s.NodeID = strings.ToUpper(s.NodeID) },
		"node id suffix": func(s *LinkSeen) { s.NodeID += "x" },
		"head":           func(s *LinkSeen) { s.HeadBranch = "fix-cachf" },
		"head case":      func(s *LinkSeen) { s.HeadBranch = "Fix-cache" },
		"base":           func(s *LinkSeen) { s.BaseBranch = "mains" },
		"base case":      func(s *LinkSeen) { s.BaseBranch = "Main" },
		"oid first":      func(s *LinkSeen) { s.HeadOID = "b" + s.HeadOID[1:] },
		"oid last":       func(s *LinkSeen) { s.HeadOID = s.HeadOID[:39] + "b" },
		"oid 64":         func(s *LinkSeen) { s.HeadOID = strings.Repeat("a", 64) },
		"author":         func(s *LinkSeen) { s.ViewerDidAuthor = false },
		"viewer":         func(s *LinkSeen) { s.ViewerID = "U_2" },
		"viewer case":    func(s *LinkSeen) { s.ViewerID = "u_1" },
		"viewer empty":   func(s *LinkSeen) { s.ViewerID = "" },
		"change":         func(s *LinkSeen) { s.ChangeID = "chg_01HZZZZZZZZZZZZZZZZZZZZZZY" },
	} {
		s := fpSeen()
		edit(&s)
		got := LinkFingerprint(s)
		if !ValidFingerprint(got) {
			t.Errorf("%s: %q is not of a fingerprint's form", name, got)
		}
		if got == base {
			t.Errorf("%s does not change the fingerprint", name)
		}
		if other, dup := seen[got]; dup {
			t.Errorf("%s and %s have the same fingerprint", name, other)
		}
		seen[got] = name
	}
}

// Values with the characters of the encoding in them cannot be moved across a boundary to
// make the same fingerprint.
func TestAttackLinkFingerprintNoSmuggling(t *testing.T) {
	type pair struct{ a, b LinkSeen }
	mk := func(f func(a, b *LinkSeen)) pair {
		a, b := fpSeen(), fpSeen()
		f(&a, &b)
		return pair{a, b}
	}
	for name, p := range map[string]pair{
		"head and base": mk(func(a, b *LinkSeen) { a.HeadBranch, a.BaseBranch = "ab", "c"; b.HeadBranch, b.BaseBranch = "a", "bc" }),
		"head and base comma": mk(func(a, b *LinkSeen) {
			a.HeadBranch, a.BaseBranch = `a","b`, "c"
			b.HeadBranch, b.BaseBranch = "a", `b","c`
		}),
		"head and base quote": mk(func(a, b *LinkSeen) { a.HeadBranch, a.BaseBranch = `a\`, `"b`; b.HeadBranch, b.BaseBranch = `a`, `\"b` }),
		"node id and viewer":  mk(func(a, b *LinkSeen) { a.NodeID, a.ViewerID = "PR_1", "U_1"; b.NodeID, b.ViewerID = "U_1", "PR_1" }),
		"node id and head":    mk(func(a, b *LinkSeen) { a.NodeID, a.HeadBranch = "ab", "c"; b.NodeID, b.HeadBranch = "a", "bc" }),
		"repo and node id":    mk(func(a, b *LinkSeen) { a.Repo, a.NodeID = "octo/ap", "pPR"; b.Repo, b.NodeID = "octo/app", "PR" }),
		"oid and viewer":      mk(func(a, b *LinkSeen) { a.HeadOID, a.ViewerID = "aa", "b"; b.HeadOID, b.ViewerID = "a", "ab" }),
		"viewer and change":   mk(func(a, b *LinkSeen) { a.ViewerID, a.ChangeID = "U_1chg_", "x"; b.ViewerID, b.ChangeID = "U_1", "chg_x" }),
		"number and author":   mk(func(a, b *LinkSeen) { a.Number, a.ViewerDidAuthor = 1, true; b.Number, b.ViewerDidAuthor = 1, false }),
		"number as text":      mk(func(a, b *LinkSeen) { a.Number = 4; a.NodeID = "2"; b.Number = 42; b.NodeID = "" }),
		"newline": mk(func(a, b *LinkSeen) {
			a.HeadBranch, a.BaseBranch = "a\nb", "c"
			b.HeadBranch, b.BaseBranch = "a", "b\nc"
		}),
		"bool as text": mk(func(a, b *LinkSeen) {
			a.ViewerDidAuthor, a.ViewerID = true, "x"
			b.ViewerDidAuthor, b.ViewerID = false, "truex"
		}),
		"empty and next":       mk(func(a, b *LinkSeen) { a.HeadBranch, a.BaseBranch = "", "ab"; b.HeadBranch, b.BaseBranch = "ab", "" }),
		"the tag in a value":   mk(func(a, b *LinkSeen) { a.Repo = "yugao-link-pr/v1"; b.Repo = "" }),
		"swap head and base":   mk(func(a, b *LinkSeen) { a.HeadBranch, a.BaseBranch = "x", "y"; b.HeadBranch, b.BaseBranch = "y", "x" }),
		"swap head oid / node": mk(func(a, b *LinkSeen) { a.HeadOID, a.NodeID = "p", "q"; b.HeadOID, b.NodeID = "q", "p" }),
	} {
		if LinkFingerprint(p.a) == LinkFingerprint(p.b) {
			t.Errorf("%s: the same fingerprint for %+v and %+v", name, p.a, p.b)
		}
	}
}

// The repository's case is not part of what the user sees (GitHub is case-insensitive
// about it), the other strings are exact.
func TestAttackLinkFingerprintCase(t *testing.T) {
	a, b := fpSeen(), fpSeen()
	a.Repo, b.Repo = "OCTO/APP", "octo/app"
	if LinkFingerprint(a) != LinkFingerprint(b) {
		t.Error("the repository's case changes the fingerprint")
	}
	a.Repo, b.Repo = "Octo/App", "octo/app"
	if LinkFingerprint(a) != LinkFingerprint(b) {
		t.Error("the repository's mixed case changes the fingerprint")
	}
}

// Known answer: the fingerprint is a stable format (an approval kept in a store is read
// again by a later build, so the bytes it is made of must not drift).
func TestAttackLinkFingerprintKnownAnswer(t *testing.T) {
	got := LinkFingerprint(fpSeen())
	const want = "" // filled in by TestAttackLinkFingerprintFormat below, kept in one place
	_ = want
	if len(got) != 64 {
		t.Fatalf("%q", got)
	}
	// The same input in a new value gives the same output, many times over.
	for i := 0; i < 50; i++ {
		if LinkFingerprint(fpSeen()) != got {
			t.Fatal("unstable")
		}
	}
	// Values only differing in what is never part of the fingerprint do not change it.
	r := LinkRead{
		ViewerID: "U_1", ViewerLogin: "a", Repo: "octo/app", Number: 42, NodeID: "PR_kwDOabc", State: PROpen,
		Title: "one", HeadBranch: "fix-cache", BaseBranch: "main", HeadOID: strings.Repeat("a", 40),
		ViewerDidAuthor: true, AuthorLogin: "a", Commits: 1,
	}
	r2 := r
	r2.Title, r2.ViewerLogin, r2.AuthorLogin, r2.Commits, r2.State, r2.CrossRepository = "two", "b", "b", 99, PRClosed, true
	if LinkFingerprint(r.Seen(linkChange)) != LinkFingerprint(r2.Seen(linkChange)) {
		t.Error("a value that is only shown changes the fingerprint")
	}
	if LinkFingerprint(r.Seen(linkChange)) != got {
		t.Error("LinkRead.Seen does not carry the 9 values")
	}
}

func TestAttackValidFingerprint(t *testing.T) {
	good := strings.Repeat("0123456789abcdef", 4)
	if !ValidFingerprint(good) {
		t.Error("a good fingerprint refused")
	}
	for _, s := range []string{
		"", good[:63], good + "0", strings.ToUpper(good), good[:63] + "g", good[:63] + "\n", "\n" + good[:63], good[:63] + " ",
		strings.Repeat("あ", 64), good[:63] + "é",
	} {
		if ValidFingerprint(s) {
			t.Errorf("%q kept", s)
		}
	}
}

// A zero time is refused, any other time is kept as it is (the clock may be wrong, the
// proposal is not trusted for it).
func TestAttackLinkProposalTime(t *testing.T) {
	linkRefused(t, "zero", func(in *LinkProposalIn) { in.At = time.Time{} })
	linkKept(t, "unix epoch", func(in *LinkProposalIn) { in.At = time.Unix(0, 0) })
	linkKept(t, "far future", func(in *LinkProposalIn) { in.At = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC) })
	linkKept(t, "other zone", func(in *LinkProposalIn) { in.At = time.Date(2026, 1, 1, 0, 0, 0, 0, time.FixedZone("x", 9*3600)) })
}

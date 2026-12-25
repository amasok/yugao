package readmodel

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"unicode"

	"github.com/amasok/yugao/internal/domain/review"
)

// Values a sandbox or GitHub may have written: StacksOf neither panics nor puts a control
// character into the JSON.
func TestStacksOfHostileAttack(t *testing.T) {
	t.Parallel()
	const bad = "\x1b[2J\x07\r\n\u202e\u0085"
	e := []StackEntry{mineLayer(1, "a", "main", oidA, ""), mineLayer(2, "b", "a", oidB, oidA)}
	for i := range e {
		e[i].Title, e[i].PRState, e[i].Decision, e[i].CI, e[i].MergeState = bad, bad, bad, bad, bad
		e[i].HeadOID, e[i].BaseOID, e[i].UnderOID = bad, bad, bad
		e[i].Awaiting = math.MaxInt
		e[i].Node.Number = math.MaxInt
		e[i].Node.Stack = review.StackRef{Number: math.MaxInt, Position: math.MinInt, Size: math.MaxInt}
	}
	s := StacksOf(e, func(string, string) bool { t.Error("git was asked about values that are no commit"); return true })[chgID(2)]
	if s == nil {
		t.Fatal("no stack")
	}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var back any
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case string:
			// Line breaks stay (termsafe.Visible): the lines without --json are made one.
			if i := strings.IndexFunc(v, func(r rune) bool { return r != '\n' && (unicode.IsControl(r) || r == '\u202e') }); i >= 0 {
				t.Errorf("a control character in %q", v)
			}
		case map[string]any:
			for _, x := range v {
				walk(x)
			}
		case []any:
			for _, x := range v {
				walk(x)
			}
		}
	}
	walk(back)
	if s.Next.Count < 0 || s.Next.Count > MaxCount+1 {
		t.Errorf("count %d", s.Next.Count)
	}
}

func approvedOnGitHubStack() []StackEntry {
	e := []StackEntry{mineLayer(1, "a", "main", oidA, ""), mineLayer(2, "b", "a", oidB, oidA)}
	e[0].Node.Stack = review.StackRef{Number: 9, Position: 1, Size: 2}
	e[1].Node.Stack = review.StackRef{Number: 9, Position: 2, Size: 2}
	return e
}

// A lower pull request GitHub's list gave (not taken in) carries no approval nor checks:
// it is not known to be ready, so merging the layer above is not what is next.
func TestStackNextNotTakenInLowerAttack(t *testing.T) {
	t.Parallel()
	top := approvedOnGitHubStack()[1]
	repos := []CrossRepo{{Name: "api", Key: "k1", Status: CrossOK, Rows: []CrossRow{{ChangeID: chgID(2)}},
		StackEntries: []StackEntry{top}}}
	StackRepos(repos, &Others{Mine: []MinePR{{Key: "k1", Repo: "api", Number: 1, Title: "lower", Head: "a", Base: "main",
		Stack: review.StackRef{Number: 9, Position: 1, Size: 2}}}})
	s := repos[0].Rows[0].Stack
	if s == nil {
		t.Fatal("no stack")
	}
	if s.Next.Kind == NextMerge {
		t.Errorf("merge is next though nothing says the lower pull request is approved: %+v", s.Next)
	}
}

// A pull request with conflicts, blocked, or still a draft cannot be merged.
func TestStackNextUnmergeableAttack(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"DIRTY", "BLOCKED", "DRAFT"} {
		for i := range 2 {
			e := approvedOnGitHubStack()
			e[i].MergeState = state
			if got := nextOf(t, e, 2); got.Kind == NextMerge {
				t.Errorf("layer %d is %s: next %+v", i+1, state, got)
			}
		}
	}
}

// A lower pull request closed without merging: merging the layer above would put it into
// the abandoned branch.
func TestStackNextClosedLowerAttack(t *testing.T) {
	t.Parallel()
	e := []StackEntry{mineLayer(1, "a", "main", oidA, ""), mineLayer(2, "b", "a", oidB, oidA)}
	e[0].PRState = review.PRClosed
	if got := nextOf(t, e, 2); got.Kind == NextMerge {
		t.Errorf("merge is next on a closed lower layer: %+v", got)
	}
}

// A branch name used again: the live layer of it stays on the line, not the merged one of
// the same head that lingers for a day.
func TestStackReusedBranchAttack(t *testing.T) {
	t.Parallel()
	old := mineLayer(2, "b", "a", oidB, oidA)
	old.PRState = review.PRMerged
	live := mineLayer(5, "b", "a", oidC, oidA)
	// The live ones come first, as app.stackEntries gives them.
	e := []StackEntry{mineLayer(1, "a", "main", oidA, ""), live, old}
	s := StacksOf(e, nil)[chgID(1)]
	if s == nil {
		t.Fatal("no stack")
	}
	if got := s.Layers[0].ChangeID; got != chgID(5) {
		t.Errorf("above the bottom layer is %s, want the live change %s: %+v", got, chgID(5), s.Layers)
	}
}

// The 21st layer has a lower one though its chain starts at it: a lower layer rewritten
// there is not one that went into the trunk.
func TestStackBeyondBoundStaleAttack(t *testing.T) {
	t.Parallel()
	var e []StackEntry
	for i := range 22 {
		base := fmt.Sprintf("l%d", i-1)
		if i == 0 {
			base = "main"
		}
		l := mineLayer(i+1, fmt.Sprintf("l%d", i), base, oidA, oidA)
		l.Node.ChangeID = fmt.Sprintf("chg_01HZZZZZZZZZZZZZZZZZZZZZ%02d", i)
		if i == 0 {
			l.UnderOID = ""
		}
		e = append(e, l)
	}
	// Layer 21 was on oidC; the lower layer was rewritten since.
	e[20].UnderOID, e[20].BaseOID = oidC, oidD
	s := StacksOf(e, nil)[e[20].Node.ChangeID]
	if s == nil {
		t.Fatal("no stack")
	}
	if got := s.Layers[len(s.Layers)-1].Stale; got == review.StaleLowerLanded {
		t.Errorf("layer 21 says its lower layer went into the trunk")
	}
}

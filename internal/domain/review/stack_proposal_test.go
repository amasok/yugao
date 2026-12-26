package review

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// The proposal of the stack (#413, openspec/changes/archive/2026-12-26-stack-add-one design-agent.md 2 章).

const (
	stackChange = ChangeID("chg_01J0000000000000000000AAAA")
	stackBelow  = ChangeID("chg_01J0000000000000000000BBBB")
)

func stackMine() Change {
	return Change{ID: stackChange, Role: RoleMine, State: StateOpen, BaseBranch: "feat/a", HeadBranch: "feat/b"}
}

func TestNewStackProposal(t *testing.T) {
	by := actor.AgentMCP("claude")
	for _, tc := range []struct {
		name, choice string
		under        ChangeID
		edit         func(*Change)
		want         error
	}{
		{"add", StackAdd, stackBelow, nil, nil},
		{"new", StackNew, stackBelow, nil, nil},
		{"none", StackNone, stackBelow, nil, nil},
		{"none on the trunk", StackNone, "", func(c *Change) { c.BaseBranch = "main" }, nil},
		{"add on the trunk", StackAdd, "", func(c *Change) { c.BaseBranch = "main" }, ErrStackNoUnder},
		{"new on the trunk", StackNew, "", func(c *Change) { c.BaseBranch = "main" }, ErrStackNoUnder},
		{"clear is no proposal", StackClear, stackBelow, nil, ErrStackChoice},
		{"a number", "#364", stackBelow, nil, ErrStackChoice},
		{"empty", "", stackBelow, nil, ErrStackChoice},
		{"upper", "ADD", stackBelow, nil, ErrStackChoice},
		{"space", "add ", stackBelow, nil, ErrStackChoice},
		{"theirs", StackAdd, stackBelow, func(c *Change) { c.Role = RoleTheirs }, ErrTheirs},
		{"closed", StackNone, stackBelow, func(c *Change) { c.State = StateClosed }, ErrChangeClosed},
		{"published", StackNone, stackBelow, func(c *Change) { c.State = StatePublished }, ErrStackPublished},
		{"a pull request", StackNone, stackBelow, func(c *Change) { c.PRNumber = 3 }, ErrStackPublished},
		{"a base of another form", StackNone, "", func(c *Change) { c.BaseBranch = "a b" }, errStackBase},
	} {
		c := stackMine()
		if tc.edit != nil {
			tc.edit(&c)
		}
		p, err := NewStackProposal(c, by, tc.choice, tc.under, proposalAt)
		if !errors.Is(err, tc.want) || (tc.want == nil) != (err == nil) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
			continue
		}
		if err == nil && (!p.Valid() || p != StackProposal{ChangeID: c.ID, Choice: tc.choice, BaseBranch: c.BaseBranch, Under: tc.under,
			ProposedBy: by, ProposedAt: proposalAt}) {
			t.Errorf("%s: %+v", tc.name, p)
		}
	}
	for s, want := range map[string]bool{StackAdd: true, StackNew: true, StackNone: true, StackClear: true, "": false, "Add": false, "keep": false} {
		if got := ValidStackChoice(s); got != want {
			t.Errorf("ValidStackChoice(%q) = %v", s, got)
		}
	}
}

// A row read back is not trusted.
func TestStackProposalValid(t *testing.T) {
	ok := StackProposal{ChangeID: stackChange, Choice: StackAdd, BaseBranch: "feat/a", Under: stackBelow,
		ProposedBy: actor.AgentCLI, ProposedAt: proposalAt}
	if !ok.Valid() {
		t.Fatal("not valid")
	}
	for name, edit := range map[string]func(*StackProposal){
		"choice":      func(p *StackProposal) { p.Choice = "send it now" },
		"clear":       func(p *StackProposal) { p.Choice = StackClear },
		"base":        func(p *StackProposal) { p.BaseBranch = "a\x1b[2J" },
		"long base":   func(p *StackProposal) { p.BaseBranch = strings.Repeat("a", maxRef+1) },
		"no base":     func(p *StackProposal) { p.BaseBranch = "" },
		"under":       func(p *StackProposal) { p.Under = "chg_x" },
		"add on none": func(p *StackProposal) { p.Under = "" },
		"the user":    func(p *StackProposal) { p.ProposedBy = actor.UserTUI },
		"a writer":    func(p *StackProposal) { p.ProposedBy = "agent:mcp:a b\n" },
		"no time":     func(p *StackProposal) { p.ProposedAt = time.Time{} },
		"change":      func(p *StackProposal) { p.ChangeID = "x" },
	} {
		p := ok
		if edit(&p); p.Valid() {
			t.Errorf("%s: valid: %+v", name, p)
		}
	}
}

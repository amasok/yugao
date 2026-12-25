package fakegithub

// GitHub's stacks of pull requests (openspec/changes/stacked-prs design-github.md 1.1):
// the read-only fields stack and stackEntry of a PullRequest. The values are given as they
// are set, so that a test can give what is not of a stack's form.

// Stack is the stack a pull request is in: the stack's number, how many pull requests it
// has, the pull request's position in it (1 is the bottom) and the branch under its bottom.
type Stack struct {
	Number, Size, Position int
	Base                   string
}

// stackInto puts the fields stack and stackEntry of s into the pull request's node n
// (both null when s is nil).
func stackInto(n map[string]any, s *Stack) {
	if s == nil {
		n["stack"], n["stackEntry"] = nil, nil
		return
	}
	n["stack"] = map[string]any{"number": s.Number, "size": s.Size, "baseRefName": s.Base}
	n["stackEntry"] = map[string]any{"position": s.Position}
}

// SetStack puts pull request number into the stack s (nil: out of any).
func (p *Pulls) SetStack(number int, s *Stack) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.prs {
		if p.prs[i].Number == number {
			p.prs[i].Stack = s
		}
	}
}

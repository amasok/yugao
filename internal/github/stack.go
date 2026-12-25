package github

// GitHub's stack a pull request is in (openspec/changes/archive/2026-12-25-stacked-prs design-github.md 1.1):
// read only, with the queries that read a pull request. The values are handed on as
// GitHub gave them; the caller checks their form.

// stackFields are the fields of a PullRequest that say its stack.
const stackFields = `stack { number size baseRefName } stackEntry { position }`

// PullStack is the stack of a pull request as GitHub gave it: the stack's number, how
// many pull requests it has, the branch under its bottom, and the pull request's position
// in it. The zero value is no stack.
type PullStack struct {
	Number, Position, Size int
	Base                   string
}

// stackJSON is stackFields as answered (embedded in a pull request's JSON).
type stackJSON struct {
	Stack *struct {
		Number      int    `json:"number"`
		Size        int    `json:"size"`
		BaseRefName string `json:"baseRefName"`
	} `json:"stack"`
	StackEntry *struct {
		Position int `json:"position"`
	} `json:"stackEntry"`
}

// pullStack is the stack answered: none unless both the stack and the entry are there.
func (s stackJSON) pullStack() PullStack {
	if s.Stack == nil || s.StackEntry == nil {
		return PullStack{}
	}
	return PullStack{Number: s.Stack.Number, Position: s.StackEntry.Position, Size: s.Stack.Size, Base: s.Stack.BaseRefName}
}

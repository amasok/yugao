package readmodel

// MergePreview is what the confirmation screen to merge shows (openspec/changes/archive/
// 2026-12-04-review-response design.md 5.5): GitHub's values as the sync made when it opened read
// them (kept in memory: the store's copy is not what is approved, 6.2). The screen changes
// only Method; the rest is what the approval is checked against.
type MergePreview struct {
	ChangeID string `json:"change_id"`
	Repo     string `json:"repo"` // owner/name
	Owner    string `json:"owner"`
	Name     string `json:"name"`
	Number   int    `json:"number"`
	PRNodeID string `json:"pr_node_id"`
	Viewer   string `json:"viewer"`
	ViewerID string `json:"viewer_id"`
	Head     string `json:"head"`     // the head branch
	HeadOID  string `json:"head_oid"` // the same on GitHub and here
	Base     string `json:"base"`     // the base branch
	BaseRepo string `json:"base_repo"`
	// Approvers are the logins whose latest review approves.
	Approvers      []string `json:"approvers"`
	ReviewDecision string   `json:"review_decision,omitempty"`
	ChecksState    string   `json:"checks_state,omitempty"` // "" when the head has no checks
	FailedChecks   []string `json:"failed_checks,omitempty"`
	MergeState     string   `json:"merge_state,omitempty"` // GitHub's mergeStateStatus ("" when not given)
	Mergeable      string   `json:"mergeable,omitempty"`
	// Methods are the methods the repository allows (MERGE, SQUASH, REBASE, in that order);
	// Method is the one chosen.
	Methods   []string `json:"methods"`
	Method    string   `json:"method"`
	Warnings  []string `json:"warnings"`
	Notes     []string `json:"notes"` // what to know (the local threads, the branch kept)
	Reapprove bool     `json:"reapprove"`
	// Cleanup is what is removed on this computer after the merge (the TUI's, #258; nil:
	// nothing is). Never in JSON: it has local paths.
	Cleanup *CleanupPlan `json:"-"`
}

// Allows reports whether the repository allows merge method m.
func (p MergePreview) Allows(m string) bool {
	for _, x := range p.Methods {
		if x == m {
			return true
		}
	}
	return false
}

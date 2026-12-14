package workspace

import (
	"sort"
	"strings"
)

// ScopeKey is the form two scopes (GitHub owner/name) are compared in: GitHub's names do
// not tell the case apart (approval-list design.md 2.1).
func ScopeKey(github string) string { return strings.ToLower(github) }

// Scopes is the registration seen by the key shown outside, the scope (owner/name; spec
// repo-scope). An entry is used only when no other entry has the same scope.
type Scopes struct {
	// ByKey are the entries whose scope is theirs alone, by ScopeKey.
	ByKey map[string]Entry
	// Duplicated are the scopes (as the first entry spells it, in ScopeKey's order) of two
	// or more entries, or of an entry whose path is the same repository as another's
	// (Entry.Duplicate). None of their entries is used.
	Duplicated []string
	// Unscoped is how many entries have no (valid) owner/name.
	Unscoped int
}

// Scopes is es's registration by scope (approval-list design.md 2.1).
func (es Entries) Scopes() Scopes {
	type seen struct {
		e     Entry
		n     int
		twice bool
	}
	by := map[string]*seen{}
	var order []string
	out := Scopes{ByKey: map[string]Entry{}}
	for _, e := range es.Repos {
		if e.GitHub == "" || !ValidRepoGitHub(e.GitHub) {
			out.Unscoped++
			continue
		}
		k := ScopeKey(e.GitHub)
		s, ok := by[k]
		if !ok {
			s = &seen{e: e}
			by[k] = s
			order = append(order, k)
		}
		s.n++
		if e.Duplicate {
			s.twice = true
		}
	}
	sort.Strings(order)
	for _, k := range order {
		s := by[k]
		if s.n > 1 || s.twice {
			out.Duplicated = append(out.Duplicated, s.e.GitHub)
			continue
		}
		out.ByKey[k] = s.e
	}
	return out
}

// IsDuplicated reports whether the scope github is one of s.Duplicated.
func (s Scopes) IsDuplicated(github string) bool {
	k := ScopeKey(github)
	for _, d := range s.Duplicated {
		if ScopeKey(d) == k {
			return true
		}
	}
	return false
}

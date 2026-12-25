package review

import (
	"strings"
	"testing"
)

func alignSeen() AlignSeen {
	return AlignSeen{Repo: "Acme/TaskNote", ChangeID: "chg_01HAAAAAAAAAAAAAAAAAAAAAAA", Number: 368, NodeID: "PR_368",
		HeadBranch: "feat/due-list", LocalOID: strings.Repeat("5e0c2aa", 6)[:40], GitHubOID: strings.Repeat("b21f0aa", 6)[:40],
		From: "feat/due-sort", To: "main", ViewerID: "U_1"}
}

// The fingerprint of aligning a base (#367, openspec/changes/archive/2026-12-25-stacked-prs design-base.md 4
// 章の 3): its value is fixed (computed apart, with shasum, from the JSON array written in
// AlignFingerprint's comment), and every value the user approves on changes it.
func TestAlignFingerprint(t *testing.T) {
	t.Parallel()
	const want = "c4b69d9629c2c9b1865a86a609873dd8824545a3ab1e3d84d58ecc95d6dc67ab"
	base := AlignFingerprint(alignSeen())
	if base != want || !ValidFingerprint(base) {
		t.Fatalf("fingerprint = %s, want %s", base, want)
	}
	lower := alignSeen()
	lower.Repo = "acme/tasknote"
	if AlignFingerprint(lower) != base {
		t.Error("the repository's case changes the fingerprint")
	}
	for name, edit := range map[string]func(*AlignSeen){
		"repo":       func(s *AlignSeen) { s.Repo = "acme/tasknote2" },
		"change":     func(s *AlignSeen) { s.ChangeID = "chg_01HBBBBBBBBBBBBBBBBBBBBBBB" },
		"number":     func(s *AlignSeen) { s.Number = 369 },
		"node id":    func(s *AlignSeen) { s.NodeID = "PR_369" },
		"head":       func(s *AlignSeen) { s.HeadBranch = "feat/due-list2" },
		"local oid":  func(s *AlignSeen) { s.LocalOID = strings.Repeat("c", 40) },
		"github oid": func(s *AlignSeen) { s.GitHubOID = strings.Repeat("c", 40) },
		"from":       func(s *AlignSeen) { s.From = "main" },
		"to":         func(s *AlignSeen) { s.To = "release" },
		"viewer":     func(s *AlignSeen) { s.ViewerID = "U_2" },
	} {
		s := alignSeen()
		edit(&s)
		if AlignFingerprint(s) == base {
			t.Errorf("%s does not change the fingerprint", name)
		}
	}
	// Values are not run together: moving a character from one to the next changes it, and
	// so does swapping two.
	moved := alignSeen()
	moved.From, moved.To = "feat/due-sortm", "ain"
	swapped := alignSeen()
	swapped.From, swapped.To = swapped.To, swapped.From
	oids := alignSeen()
	oids.LocalOID, oids.GitHubOID = oids.GitHubOID, oids.LocalOID
	for name, s := range map[string]AlignSeen{"moved": moved, "swapped": swapped, "oids swapped": oids} {
		if AlignFingerprint(s) == base {
			t.Errorf("%s: the same fingerprint", name)
		}
	}
}

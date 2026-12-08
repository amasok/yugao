package review

import "testing"

func TestForkHead(t *testing.T) {
	for _, tc := range []struct{ head, base, want string }{
		{"alice/hello", "octo/hello", "alice/hello"},
		{"octo/hello", "octo/hello", ""},
		{"Octo/HELLO", "octo/hello", ""},
		{"", "octo/hello", ""},
		{"alice", "octo/hello", ""},
		{"alice/", "octo/hello", ""},
		{"a/b/c", "octo/hello", ""},
		{"-a/hello", "octo/hello", ""},
		{"al\x1bice/hello", "octo/hello", ""},
		{"alice/..", "octo/hello", ""},
		{"alice/he llo", "octo/hello", ""},
	} {
		if got := ForkHead(tc.head, tc.base); got != tc.want {
			t.Errorf("ForkHead(%q, %q) = %q, want %q", tc.head, tc.base, got, tc.want)
		}
	}
}

func TestHeadLabel(t *testing.T) {
	for _, tc := range []struct{ repo, want string }{
		{"", "fix/x"},
		{"alice/hello", "alice:fix/x"},
		{"al\x1bice/hello", "fix/x"}, // not of the form (a store written outside yugao)
		{"alice", "fix/x"},
	} {
		c := Change{Role: RoleTheirs, HeadBranch: "fix/x", HeadRepo: tc.repo}
		if got := c.HeadLabel(); got != tc.want {
			t.Errorf("HeadLabel(%q) = %q, want %q", tc.repo, got, tc.want)
		}
	}
	// One's own change's head is the repository's, whatever the store says.
	mine := Change{Role: RoleMine, HeadBranch: "fix/x", HeadRepo: "alice/hello"}
	if got := mine.HeadLabel(); got != "fix/x" {
		t.Errorf("mine: HeadLabel = %q", got)
	}
}

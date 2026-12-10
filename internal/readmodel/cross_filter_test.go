package readmodel

import "testing"

// The cross-repo view's filters (openspec/changes/archive/2026-12-10-cross-organize/design.md 2 章).
func TestFilterCross(t *testing.T) {
	change := CrossRow{Repo: "api", Head: "feat/login", Base: "main", Title: "Login"}
	plan := PlannedRow{Repo: "web", Branch: "add-cache"}
	mine := MinePR{Repo: "api", Number: 9, Head: "docs-9", Base: "main", Title: "Docs"}
	alice := OtherPR{Repo: "api", Title: "Alias handling", Author: "alice"}
	bob := OtherPR{Repo: "web", Title: "alice's fix", Author: "bob"}
	gone := OtherPR{Repo: "api", Title: "old", Author: "?"}

	type want struct{ change, plan, mine, repoAPI, alice, bob, gone bool }
	for _, tc := range []struct {
		name   string
		f      CrossFilter
		viewer string
		want   want
	}{
		{"none", CrossFilter{}, "", want{true, true, true, true, true, true, true}},
		{"repo", CrossFilter{Repo: "api"}, "", want{true, false, true, true, true, false, true}},
		{"author", CrossFilter{Author: "ALICE"}, "", want{false, false, false, false, true, false, false}},
		{"author me", CrossFilter{Author: AuthorMe}, "", want{true, true, true, false, false, false, false}},
		{"author is the viewer", CrossFilter{Author: "Me"}, "me", want{true, true, true, false, false, false, false}},
		{"text", CrossFilter{Text: "ALI"}, "", want{false, false, false, false, true, true, false}},
		{"text of a name", CrossFilter{Text: "web"}, "", want{false, true, false, false, false, true, false}},
		{"login prefix", CrossFilter{Text: "@ALI"}, "", want{false, false, false, false, true, false, false}},
		{"login prefix and the viewer", CrossFilter{Text: "@m"}, "me", want{true, true, true, false, false, false, false}},
		{"login prefix, viewer not known", CrossFilter{Text: "@m"}, "", want{false, false, false, false, false, false, false}},
		{"@me", CrossFilter{Text: "@me"}, "", want{true, true, true, false, false, false, false}},
		{"@<the viewer> is the own rows, not a prefix", CrossFilter{Text: "@BO"}, "bo", want{true, true, true, false, false, false, false}},
		{"@ with a space is text", CrossFilter{Text: "@ali x"}, "", want{false, false, false, false, false, false, false}},
		{"repo and author", CrossFilter{Repo: "web", Author: "bob"}, "", want{false, false, false, false, false, true, false}},
		{"author and @me", CrossFilter{Author: "alice", Text: "@me"}, "", want{false, false, false, false, false, false, false}},
		{"viewer not a login", CrossFilter{Author: "x"}, "\x1bx", want{false, false, false, false, false, false, false}},
	} {
		m := FilterCross(tc.f, tc.viewer)
		got := want{m.Change(change), m.Planned(plan), m.Mine(mine), m.Repo("api"), m.Other(alice), m.Other(bob), m.Other(gone)}
		if got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
	if (CrossFilter{}).Active() || !(CrossFilter{Text: "x"}).Active() || !(CrossFilter{Repo: "a"}).Active() || !(CrossFilter{Author: "a"}).Active() {
		t.Error("Active")
	}
}

func TestViewerLogin(t *testing.T) {
	for in, want := range map[string]string{"me": "me", "A-1": "A-1", "": "", "-a": "", "a b": "", "renovate[bot]": "",
		"abcdefghijabcdefghijabcdefghijabcdefghi": "abcdefghijabcdefghijabcdefghijabcdefghi", "abcdefghijabcdefghijabcdefghijabcdefghij": ""} {
		if got := ViewerLogin(in); got != want {
			t.Errorf("ViewerLogin(%q) = %q, want %q", in, got, want)
		}
	}
}

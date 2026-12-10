package readmodel

import (
	"strings"
	"testing"
)

// Attacks on FilterCross (openspec/changes/archive/2026-12-10-cross-organize/design.md 2.3).
func TestFilterCrossAttackBoundaries(t *testing.T) {
	change := CrossRow{Repo: "api", Head: "feat/login", Base: "main", Title: "Login"}
	plan := PlannedRow{Repo: "web", Branch: "add-cache"}
	alice := OtherPR{Repo: "api", Title: "x", Author: "alice"}
	gone := OtherPR{Repo: "api", Title: "x", Author: "?"}
	noAuthor := OtherPR{Repo: "api", Title: "x", Author: ""}
	viewerPR := OtherPR{Repo: "api", Title: "x", Author: "Kai"}

	type want struct{ change, plan, repoRow, alice, gone, noAuthor, viewerPR bool }
	for _, tc := range []struct {
		name   string
		f      CrossFilter
		viewer string
		want   want
	}{
		// "/@" alone: every row that has a known author; the repository rows have none.
		{"@ alone, viewer known", CrossFilter{Text: "@"}, "kai", want{true, true, false, true, false, false, true}},
		{"@ alone, viewer unknown", CrossFilter{Text: "@"}, "", want{false, false, false, true, false, false, true}},
		// upper-case @ME is still the viewer's own rows.
		{"@ME", CrossFilter{Text: "@ME"}, "kai", want{true, true, false, false, false, false, false}},
		{"@Me with a space after is text", CrossFilter{Text: "@me "}, "kai", want{false, false, false, false, false, false, false}},
		{"tab inside is text", CrossFilter{Text: "@a\tb"}, "kai", want{false, false, false, false, false, false, false}},
		// the viewer's own login typed in other case is the own rows, as @me (design.md 2.3)
		{"@KAI", CrossFilter{Text: "@KAI"}, "kai", want{true, true, false, false, false, false, false}},
		{"@ka prefix of viewer", CrossFilter{Text: "@ka"}, "kai", want{true, true, false, false, false, false, true}},
		{"@kaix longer than viewer", CrossFilter{Text: "@kaix"}, "kai", want{false, false, false, false, false, false, false}},
		// the "?" author passes no author filter, even a /@ of nothing or "?"
		{"author ?", CrossFilter{Author: "?"}, "kai", want{false, false, false, false, false, false, false}},
		{"@?", CrossFilter{Text: "@?"}, "kai", want{false, false, false, false, false, false, false}},
		// author + /@ : both must hold
		{"author alice and @AL", CrossFilter{Author: "alice", Text: "@AL"}, "kai", want{false, false, false, true, false, false, false}},
		{"author alice and @bob", CrossFilter{Author: "alice", Text: "@bob"}, "kai", want{false, false, false, false, false, false, false}},
		{"author viewer and @me", CrossFilter{Author: "KAI", Text: "@me"}, "kai", want{true, true, false, false, false, false, false}},
		{"author viewer and @ka", CrossFilter{Author: "kai", Text: "@ka"}, "kai", want{true, true, false, false, false, false, false}},
		{"author viewer and @zz", CrossFilter{Author: "kai", Text: "@zz"}, "kai", want{false, false, false, false, false, false, false}},
		{"author alice and @me", CrossFilter{Author: "alice", Text: "@me"}, "kai", want{false, false, false, false, false, false, false}},
		{"author @me and @me", CrossFilter{Author: AuthorMe, Text: "@me"}, "", want{true, true, false, false, false, false, false}},
		// repo
		{"repo and @", CrossFilter{Repo: "web", Text: "@"}, "kai", want{false, true, false, false, false, false, false}},
		{"repo that nothing has", CrossFilter{Repo: "zzz"}, "kai", want{false, false, false, false, false, false, false}},
		// a very long /@ is not a panic
		{"long prefix", CrossFilter{Text: "@" + strings.Repeat("é", 200)}, "kai", want{false, false, false, false, false, false, false}},
	} {
		m := FilterCross(tc.f, tc.viewer)
		got := want{m.Change(change), m.Planned(plan), m.Repo("api"), m.Other(alice), m.Other(gone), m.Other(noAuthor), m.Other(viewerPR)}
		if got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// Repo rows (a repository's status line, no author) pass the repo and text filters only.
func TestFilterCrossAttackRepoRows(t *testing.T) {
	m := FilterCross(CrossFilter{Repo: "api", Text: "AP"}, "")
	if !m.Repo("api") || m.Repo("web") {
		t.Error("repo + text")
	}
	if FilterCross(CrossFilter{Text: "@a"}, "").Repo("api") {
		t.Error("a login prefix passed a repository row")
	}
	if FilterCross(CrossFilter{Author: "a"}, "").Repo("api") {
		t.Error("an author passed a repository row")
	}
}

// A viewer that is not a login is treated as unknown, not matched by a control sequence.
func TestFilterCrossAttackViewerNotALogin(t *testing.T) {
	for _, v := range []string{"\x1b[31mkai", "kai bot", "ka[bot]", strings.Repeat("a", 40)} {
		m := FilterCross(CrossFilter{Text: "@me"}, v)
		// /@me still means the own rows (the token's own), whatever the viewer.
		if !m.Change(CrossRow{Repo: "a"}) {
			t.Errorf("viewer %q: /@me lost the own rows", v)
		}
		m = FilterCross(CrossFilter{Text: "@" + v}, v)
		if m.Change(CrossRow{Repo: "a"}) {
			t.Errorf("viewer %q: /@<viewer> passed the own rows with an invalid viewer", v)
		}
	}
}

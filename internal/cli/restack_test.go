package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// restackLines are the lines writeRestack writes of r in l.
func restackLines(l i18n.Lang, r readmodel.Restack) []string {
	var b bytes.Buffer
	writeRestack(&b, l, r)
	return strings.Split(strings.TrimRight(b.String(), "\n"), "\n")
}

// `yugao review restack` for people (openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 7 章, tasks
// 6.3): the commands on lines of their own, in their order, and every other line a
// comment of the shell, so that the output is a script of the commands only. The push is
// behind a # too: the script run as it is stops after the rebases.
func TestWriteRestack(t *testing.T) {
	t.Parallel()
	under := strings.Repeat("a", 40)
	r := readmodel.Restack{
		Reason: review.StaleLowerLanded, Stack: &readmodel.Stack{Trunk: "main"}, Fetch: true, Remote: "origin",
		Steps: []readmodel.RestackStep{
			{RestackLayer: readmodel.RestackLayer{Position: 1, Number: 366, Head: "feat/due-sort", Onto: "origin/main", UnderOID: under},
				Command: "git rebase --onto 'origin/main' '" + under + "' 'feat/due-sort'"},
			{RestackLayer: readmodel.RestackLayer{Position: 2, Head: "feat/due-list\n# rm -rf", Onto: "feat/due-sort"},
				Command: "git rebase 'feat/due-sort' 'feat/due-list'"},
		},
		Push: "git push '--force-with-lease=refs/heads/feat/due-sort:" + under + "' 'origin' 'refs/heads/feat/due-sort:refs/heads/feat/due-sort'",
	}
	r.Commands = []string{"git fetch 'origin'", r.Steps[0].Command, r.Steps[1].Command, r.Push}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		var cmds []string
		held := 0
		for _, line := range restackLines(l, r) {
			switch {
			case line == "# "+r.Push:
				held++
			case !strings.HasPrefix(line, "#"):
				cmds = append(cmds, line)
			}
		}
		if want := strings.Join(r.Commands[:3], "\n"); strings.Join(cmds, "\n") != want || held != 1 {
			t.Errorf("%v: the lines that are not comments:\n%s\nwant\n%s\nand the push held back once (%d)", l, strings.Join(cmds, "\n"), want, held)
		}
	}
	all := strings.Join(restackLines(i18n.Ja, r), "\n")
	for _, want := range []string{
		"# 積み直し: 下の段が土台に入りました",
		"# yugao は rebase も push もしません",
		"# 1. 1 段目 #366 を載せ直す",
		"# 2. 2 段目を載せ直す",
		"#    前の下の段の記録がないので",
		"# 確かめてから、次の行の先頭の # を外して GitHub に送る",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in:\n%s", want, all)
		}
	}
	// The other reasons, by the lower layer's number or its position.
	for reason, want := range map[string]string{
		review.StaleLowerAdded: "下の段 #364 にコミットが入りました", review.StaleLowerRewritten: "下の段 #364 が rebase か amend で書き換えられました",
		review.StaleUnknownLower: "下の段 #364 の先頭から始まっていません", review.StaleTrunkMoved: "土台が進んで",
	} {
		r.Reason, r.Lower = reason, &readmodel.RestackLower{Position: 1, Number: 364, Head: "feat/due-type"}
		if got := restackWhy(i18n.Ja, r); !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q in it", reason, got, want)
		}
	}
	r.Reason, r.Lower.Number = review.StaleLowerAdded, 0
	if got := restackWhy(i18n.Ja, r); got != "下の 1 段目 にコミットが入りました" {
		t.Errorf("no number: %q", got)
	}
	// Nothing to stack again, no command that could be made, and GitHub ahead: comments
	// only, and GitHub ahead says which layer.
	for name, tc := range map[string]struct {
		r    readmodel.Restack
		want string
	}{
		"nothing": {readmodel.Restack{}, "積み直すものはありません"},
		"no commands": {readmodel.Restack{Reason: review.StaleLowerAdded, Lower: &readmodel.RestackLower{Head: "feat/x"},
			Steps: []readmodel.RestackStep{{RestackLayer: readmodel.RestackLayer{Position: 2, Head: "feat/y z"}}}}, "コマンドを作れません"},
		"GitHub ahead": {readmodel.Restack{Reason: review.StaleLowerAdded, GitHubAhead: []int{2, 3},
			Steps: []readmodel.RestackStep{{RestackLayer: readmodel.RestackLayer{Position: 2, Head: "feat/y"}}}}, "コマンドを出しません: 2, 3 段目の GitHub の head"},
	} {
		lines := restackLines(i18n.Ja, tc.r)
		for _, line := range lines {
			if !strings.HasPrefix(line, "#") {
				t.Errorf("%s: a line that is no comment: %q", name, line)
			}
		}
		if !strings.Contains(strings.Join(lines, "\n"), tc.want) {
			t.Errorf("%s: no %q in %q", name, tc.want, lines)
		}
	}
}

// A shell typed at may not take # as a comment (zsh by default): it reads the rest of
// the line. So in every line for people, in both languages and for every reason, there
// is no name of a branch and none of the shell's characters, and the push held back is
// all quoted words.
func TestRestackCommentLinesHoldNoShellCharacters(t *testing.T) {
	t.Parallel()
	const odd = "y;$(id)`id`'&|z"
	under := strings.Repeat("a", 40)
	push := "git push '--force-with-lease=refs/heads/y:" + under + "' 'origin' 'refs/heads/y:refs/heads/y'"
	for _, reason := range []string{review.StaleLowerAdded, review.StaleLowerRewritten, review.StaleLowerLanded, review.StaleUnknownLower, review.StaleTrunkMoved} {
		for _, lower := range []*readmodel.RestackLower{nil, {Head: odd}, {Position: 1, Head: odd}, {Position: 1, Number: 364, Head: odd}} {
			full := readmodel.Restack{
				Reason: reason, Stack: &readmodel.Stack{Trunk: odd}, Remote: "origin", Fetch: true, Lower: lower, Head: odd, Base: odd,
				Steps: []readmodel.RestackStep{
					{RestackLayer: readmodel.RestackLayer{Position: 2, Number: 366, Head: odd, Onto: odd, UnderOID: under}, Command: "git rebase 'x' 'y'"},
					{RestackLayer: readmodel.RestackLayer{Position: 3, Head: odd, Onto: odd}, Command: "git rebase 'y' 'z'"},
				},
				Push: push, Commands: []string{"git fetch 'origin'", "git rebase 'x' 'y'", "git rebase 'y' 'z'", push},
			}
			none, ahead := full, full
			none.Commands, none.Push = nil, ""
			ahead.GitHubAhead = []int{2, 3}
			for _, r := range []readmodel.Restack{full, none, ahead, {}} {
				for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
					for _, line := range restackLines(l, r) {
						if !strings.HasPrefix(line, "#") || line == "# "+push {
							continue
						}
						if strings.ContainsAny(line, "'\"`$;&|()<>*?[]{}~!\\=") || strings.Contains(line, "id") && strings.Contains(line, odd) {
							t.Errorf("%s %v: the shell's characters in %q", reason, l, line)
						}
					}
				}
			}
		}
	}
}

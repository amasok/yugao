package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// `yugao review restack` for people (openspec/changes/stacked-prs design-tui.md 7 章, tasks
// 6.3): the commands on lines of their own, in their order, and every other line a
// comment of the shell, so that the output is a script of the commands only.
func TestWriteRestack(t *testing.T) {
	t.Parallel()
	under := strings.Repeat("a", 40)
	r := readmodel.Restack{
		Reason: review.StaleLowerLanded, Stack: &readmodel.Stack{Trunk: "main"}, Fetch: true, Remote: "origin",
		Steps: []readmodel.RestackStep{
			{RestackLayer: readmodel.RestackLayer{Position: 1, Number: 366, Head: "feat/due-sort", Onto: "origin/main", UnderOID: under},
				Command: "git rebase --onto 'origin/main' '" + under + "' 'feat/due-sort'"},
			{RestackLayer: readmodel.RestackLayer{Position: 2, Number: 368, Head: "feat/due-list\n# rm -rf", Onto: "feat/due-sort"},
				Command: "git rebase 'feat/due-sort' 'feat/due-list'"},
		},
		Push: "git push '--force-with-lease=refs/heads/feat/due-sort:" + under + "' 'origin' 'feat/due-sort'",
	}
	r.Commands = []string{"git fetch 'origin'", r.Steps[0].Command, r.Steps[1].Command, r.Push}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		var b bytes.Buffer
		writeRestack(&b, l, r)
		var cmds []string
		for _, line := range strings.Split(strings.TrimRight(b.String(), "\n"), "\n") {
			if !strings.HasPrefix(line, "#") {
				cmds = append(cmds, line)
			}
		}
		if strings.Join(cmds, "\n") != strings.Join(r.Commands, "\n") {
			t.Errorf("%v: the lines that are not comments:\n%s\nwant\n%s\nall:\n%s", l, strings.Join(cmds, "\n"), strings.Join(r.Commands, "\n"), b.String())
		}
	}
	var b bytes.Buffer
	writeRestack(&b, i18n.Ja, r)
	for _, want := range []string{
		"# 積み直し: 下の段が土台 main に入りました",
		"# yugao は rebase も push もしません",
		"# 1. feat/due-sort (1 段目) を origin/main に載せ直す",
		"#    前の下の段の記録がないので",
		"# 確かめてから、GitHub に送る",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q in:\n%s", want, b.String())
		}
	}
	// The other reasons, by the lower layer's number or its branch.
	for reason, want := range map[string]string{
		review.StaleLowerAdded: "下の段 (#364) にコミットが入りました", review.StaleLowerRewritten: "下の段 (#364) が書き換えられました",
		review.StaleUnknownLower: "下の段 (#364) の先頭から始まっていません", review.StaleTrunkMoved: "土台 main が進んで",
	} {
		r.Reason, r.Lower = reason, &readmodel.RestackLower{Number: 364, Head: "feat/due-type"}
		if got := restackWhy(i18n.Ja, r); !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q in it", reason, got, want)
		}
	}
	r.Reason, r.Lower.Number = review.StaleLowerAdded, 0
	if got := restackWhy(i18n.Ja, r); !strings.Contains(got, "下の段 (feat/due-type) にコミット") {
		t.Errorf("no number: %q", got)
	}
	// Nothing to stack again, and no command that could be made: comments only.
	for name, r := range map[string]readmodel.Restack{
		"nothing":     {},
		"no commands": {Reason: review.StaleLowerAdded, Lower: &readmodel.RestackLower{Head: "feat/x"}, Steps: []readmodel.RestackStep{{RestackLayer: readmodel.RestackLayer{Position: 2, Head: "feat/y z"}}}},
	} {
		var b bytes.Buffer
		writeRestack(&b, i18n.Ja, r)
		for _, line := range strings.Split(strings.TrimRight(b.String(), "\n"), "\n") {
			if !strings.HasPrefix(line, "#") {
				t.Errorf("%s: a line that is no comment: %q", name, line)
			}
		}
		if b.Len() == 0 {
			t.Errorf("%s: nothing is said", name)
		}
	}
}

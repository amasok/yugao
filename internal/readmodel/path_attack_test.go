package readmodel

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

// A file name with a newline or a tab (from another person's pull request) is shown on one
// line, marked, and taken as altered, in the diff, the file list and a thread's position
// (#52).
func TestAttackPathLineBreaks(t *testing.T) {
	const evil = "a.go\nM  evil.go\t+1 -0"
	const shown = "a.go⟨U+000A⟩M  evil.go⟨U+0009⟩+1 -0"
	d := FromDiff([]anchor.File{{Path: evil, OldPath: "old\r.go"}})[0]
	if d.Path != shown || d.OldPath != "old⟨U+000D⟩.go" || !d.PathAltered || !d.Marked {
		t.Errorf("FromDiff = %+q %+q altered %v marked %v", d.Path, d.OldPath, d.PathAltered, d.Marked)
	}
	s := FromFiles([]anchor.File{{Path: evil, OldPath: "b\n.go"}})[0]
	if s.Path != shown || s.OldPath != "b⟨U+000A⟩.go" {
		t.Errorf("FromFiles = %+q %+q", s.Path, s.OldPath)
	}
	th := FromThread(review.Thread{Anchor: &anchor.Anchor{Path: evil, Side: anchor.Right, Line: 1}}, nil, actor.Actor(""), review.GHSide{})
	if th.Anchor == nil || th.Anchor.Path != shown {
		t.Errorf("thread anchor = %+v", th.Anchor)
	}
	for _, p := range []string{string(d.Path), string(d.OldPath), string(s.Path), string(s.OldPath)} {
		if strings.ContainsAny(p, "\n\r\t") {
			t.Errorf("a line break is left: %+q", p)
		}
	}
	// A plain path is as it is, and not marked.
	if d := FromDiff([]anchor.File{{Path: "dir/a.go"}})[0]; d.Path != "dir/a.go" || d.Marked || d.PathAltered {
		t.Errorf("plain path: %+v", d)
	}
}

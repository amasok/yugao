package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The comment lines c copies are pasted into a shell that may not take # as a comment
// (zsh when typed at): a branch's name must not stand unquoted in them.
func TestAttackRestackCopiedCommentsAreInert(t *testing.T) {
	t.Parallel()
	m, v := restackModel(t, 120, ovStackOpt{}, func(r *readmodel.Restack) {
		r.Steps[0].Head = termsafe.PathText("y;$(id)")
	})
	for _, line := range v.script(m.lang, true) {
		if !strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "# git push") {
			continue
		}
		parts := strings.Split(line, "'")
		for i := 0; i < len(parts); i += 2 {
			if strings.Contains(parts[i], "$(") || strings.Contains(parts[i], ";") {
				t.Errorf("unquoted in a copied line: %q", line)
				break
			}
		}
	}
}

// Long names, titles and subjects, and names with line breaks, stay inside the screen at
// every width.
func TestAttackRestackWidths(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("長いブランチ/", 20) + "x"
	for _, w := range []int{60, 80, 99, 100, 120} {
		m, _ := restackModel(t, w, ovStackOpt{}, func(r *readmodel.Restack) {
			r.Repo = termsafe.PathText(long)
			r.Head = termsafe.PathText(long)
			r.Lower.Head, r.Lower.Number = termsafe.PathText(long+"\nz"), 0
			r.Steps[0].Head, r.Steps[0].Number = termsafe.PathText(long+"\ny"), 0
			r.Commits[0].Subject = termsafe.VisibleText(long + "\nnext\tcol")
			r.Conflicts[0].Path = termsafe.PathText(long)
			r.MoreCommits = 1 << 20
		})
		s := screenOf(m)
		noLinePast(t, s, w)
		if n := strings.Count(s, "\n") + 1; n > 44 {
			t.Errorf("width %d: %d lines", w, n)
		}
	}
}

// The screen is left while its request is on the way: the answer neither closes nor
// breaks what is shown then, and a failure is still told.
func TestAttackRestackAnswerAfterLeaving(t *testing.T) {
	t.Parallel()
	m, v := restackModel(t, 120, ovStackOpt{}, nil)
	m.opt.Review = &askWrites{err: errors.New("the store is busy")}
	v.busy = true
	navPump(m, v.key(m, "@"))
	if m.confirm != nil {
		t.Fatal("@ asks again while busy")
	}
	if cmd := v.key(m, "c"); cmd != nil {
		t.Error("c works while busy")
	}
	navPump(m, v.key(m, "esc"))
	under := m.top()
	navPump(m, m.gotRestackAsked(restackAskedMsg{v: v, err: errors.New("the store is busy")}))
	if m.top() != under || !m.isErr {
		t.Errorf("a failure: top %T, status %q", m.top(), m.status)
	}
	navPump(m, m.gotRestackAsked(restackAskedMsg{v: v}))
	if m.top() != under {
		t.Errorf("a late success closed %T", under)
	}
}

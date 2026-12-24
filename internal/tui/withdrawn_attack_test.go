package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// Every row of the section, folded and open, fits narrow and low screens, in both languages.
func TestWithdrawnAttackSmallScreens(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, size := range [][2]int{{20, 8}, {39, 12}, {60, 10}, {99, 16}, {100, 7}} {
			t.Run(fmt.Sprint(l, size), func(t *testing.T) {
				t.Parallel()
				m, _ := wdModel(t, l, size[0], size[1], func(c *fakeChange) {
					c.withdrawn[1].Body = termsafe.TextOf(strings.Repeat("とても長い一行", 40))
					c.withdrawn[1].WrittenBy = termsafe.TextOf("agent:mcp:" + strings.Repeat("name", 30))
					c.withdrawn[1].WithdrawnBy = c.withdrawn[1].WrittenBy
					for i := range 110 {
						c.withdrawn = append(c.withdrawn, wdDraft(fmt.Sprintf("rp_%03d", i), "th_gone", "古い案", "理由", time.Now().Add(-time.Hour)))
					}
				})
				wdScreen(t, m)
				wdKeys(m, "j", "enter")
				for range 5 {
					wdScreen(t, m)
					wdKeys(m, "j")
				}
				wdKeys(m, "G", "ctrl+d")
				wdScreen(t, m)
				wdKeys(m, "z")
				wdScreen(t, m)
			})
		}
	}
}

// The keys of a proposal write nothing on the section's rows.
func TestWithdrawnAttackNoWritesFromTheSection(t *testing.T) {
	t.Parallel()
	m, w := wdModel(t, i18n.Ja, 146, 40)
	tab := viewOf[*agentTab](m)
	keys := []string{"a", "e", "x", "X", "r", "tab"}
	wdKeys(m, "j")
	wdKeys(m, keys...)
	wdKeys(m, "enter", "j")
	if tab.sel != wdPrefix+"rp_st" {
		t.Fatalf("picked %q", tab.sel)
	}
	for _, k := range keys {
		m.setStatus("")
		wdKeys(m, k)
		if m.status != "u で戻してから選びます" {
			t.Errorf("%s on a withdrawn draft: %q", k, m.status)
		}
	}
	if got := w.got(); got != "" || m.input != nil {
		t.Errorf("wrote %q, input %v", got, m.input != nil)
	}
}

// u on a screen read before: the second u, and the u of a draft put back elsewhere, only
// tell so, and the section goes once the screen is read again.
func TestWithdrawnAttackRestoreOnAStaleScreen(t *testing.T) {
	t.Parallel()
	m, w := wdModel(t, i18n.Ja, 146, 40)
	tab := viewOf[*agentTab](m)
	wdKeys(m, "j", "enter", "j")
	first, second := keyCmd(m, "u"), keyCmd(m, "u")
	navPump(m, first)
	navPump(m, second)
	if n := strings.Count(w.got(), "restore user:tui rp_st"); n != 2 {
		t.Fatalf("wrote %q", w.got())
	}
	if !m.isErr {
		t.Errorf("the second u: %q", m.status)
	}
	out := wdScreen(t, m)
	wdHas(t, "after two", out, []string{"取り下げた案 1 件"}, nil)

	m, w = wdModel(t, i18n.Ja, 146, 40)
	tab = viewOf[*agentTab](m)
	wdKeys(m, "j", "enter", "j")
	w.c.withdrawn = nil
	wdKeys(m, "u")
	if !m.isErr {
		t.Errorf("gone since: %q", m.status)
	}
	navPump(m, m.reload())
	navPump(m, m.loadConv())
	wdKeys(m, "j", "u", "k", "enter", "z")
	wdHas(t, "gone", wdScreen(t, m), nil, []string{"見直しで取り下げた"})
	es, at := tab.current(m)
	if at < 0 || !slices.ContainsFunc(es, func(e agentEntry) bool { return e.id == es[at].id }) {
		t.Errorf("picked nothing of %d", len(es))
	}
}

package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// refsModel is the fake change's overview with references set as given.
func refsModel(t *testing.T, set func(c *fakeChange)) *Model {
	t.Helper()
	q, c := fakeFixture()
	if set != nil {
		set(c)
	}
	opt := q.options()
	opt.Poll, opt.SyncPoll, opt.Review = -1, -1, q.writes()
	m := New(context.Background(), opt)
	m.width, m.height = 240, 30 // (the left half holds the line on one)
	m.changeID = c.ov.ID
	ov, _ := q.Overview(context.Background(), me, m.changeID)
	m.ov = &ov
	m.pushView(m.oview)
	return m
}

// The overview's line of the references (design.md 6.1): in the order of the keys,
// key=value, the user's marked, the keys the user cleared; none is no line.
func TestRefsOverviewLine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		refs, by  map[string]string
		want, not []string
	}{
		{name: "values and cleared",
			refs: map[string]string{"prj": "prj-sec", "asana": "https://x/2"},
			by:   map[string]string{"prj": "user", "asana": "agent", "jira": "user"},
			want: []string{"参照 asana=https://x/2 ・ jira なし (あなたが空にした) ・ prj=prj-sec (あなた)"},
			not:  []string{"https://x/2 (", "(エージェント)"}},
		{name: "none", not: []string{"参照 "}},
		{name: "bad form", refs: map[string]string{"prj": "Bad Value", "Up": "v"}, by: map[string]string{"prj": "agent", "Up": "agent"},
			not: []string{"Bad Value", "参照 "}},
		{name: "cleared by an agent is nothing", by: map[string]string{"jira": "agent"}, not: []string{"参照 ", "jira"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := refsModel(t, func(c *fakeChange) { c.ov.Refs, c.ov.RefsBy = tc.refs, tc.by })
			s := screenOf(m)
			for _, w := range tc.want {
				if !strings.Contains(s, w) {
					t.Errorf("overview lacks %q:\n%s", w, s)
				}
			}
			for _, n := range tc.not {
				if strings.Contains(s, n) {
					t.Errorf("overview has %q:\n%s", n, s)
				}
			}
		})
	}
}

// The line is cut to the width, with an ellipsis at its end.
func TestRefsLineCut(t *testing.T) {
	t.Parallel()
	s := readmodel.ChangeSummary{Refs: map[string]string{"a": strings.Repeat("x", 200)}, RefsBy: map[string]string{"a": "agent"}}
	got := refsLine(i18n.En, s, 30)
	if cellWidth(got) > 30 || !strings.HasPrefix(got, " refs a=xxx") || !strings.HasSuffix(got, gl().Ellipsis) {
		t.Errorf("%q", got)
	}
	if got := refsLine(i18n.En, readmodel.ChangeSummary{}, 30); got != "" {
		t.Errorf("none: %q", got)
	}
}

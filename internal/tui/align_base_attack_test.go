package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// The dashboard's b (#367): a row whose base moved opens its change with the screen to
// align it asked for; any other row says there is nothing to do, and opens nothing.
func TestAttackAlignBaseKeyOnTheDashboard(t *testing.T) {
	t.Parallel()
	for name, moved := range map[string]*readmodel.BaseMoved{
		"moved": {From: "feat/lower", To: "main"}, "not moved": nil,
	} {
		row := xrow("api", "chg_pub000000000000000000001", "user")
		row.State, row.PRNumber, row.PRState, row.Title, row.BaseMoved = "published", 7, "OPEN", "Mine published", moved
		opt := reposOpts()
		opt.Enter = func(context.Context, string, bool, int) (Options, func() error, error) { return Options{}, nil, nil }
		c := reposModel(t, opt, 120, 30, regOf("api"), map[string]readmodel.CrossRepo{"api": okRepo("api", row)})
		rpress(c, "d", "2")
		if rows := c.dashRows(); len(rows) != 1 {
			t.Fatalf("%s: rows = %+v", name, rows)
		}
		cmd := c.dashKey("b")
		said := strings.Contains(c.status, "b: することはありません")
		if moved == nil {
			if cmd != nil || c.want.then != nil || !said || c.isErr {
				t.Errorf("%s: cmd %v, then %v, status %q", name, cmd != nil, c.want.then != nil, c.status)
			}
			continue
		}
		if cmd == nil || said {
			t.Errorf("%s: cmd %v, status %q", name, cmd != nil, c.status)
		}
	}
	// An empty section: nothing.
	c := reposModel(t, reposOpts(), 120, 30, regOf("api"), map[string]readmodel.CrossRepo{"api": okRepo("api")})
	rpress(c, "d", "4")
	if cmd := c.dashKey("b"); cmd != nil {
		t.Error("b on an empty section opened something")
	}
}

// A screen being approved takes no key: y again, and again, approves once.
func TestAttackAlignBaseBusyTakesNoKey(t *testing.T) {
	t.Parallel()
	var opened []string
	m := publishedModel(t, "", &opened)
	m.opt.Publish = &anyPrep{err: app.ErrChanged}
	av := &alignView{pv: readmodel.AlignBasePreview{ChangeID: "chg_1", Commands: []string{"git fetch 'origin'"}}}
	av.busy = true
	m.stack = append(m.stack, av)
	depth := len(m.stack)
	for _, k := range []string{"y", "y", "c", "esc", "q", "j"} {
		if cmd := av.key(m, k); cmd != nil {
			t.Errorf("%s while busy gave a command", k)
		}
	}
	if len(m.stack) != depth || av.off != 0 {
		t.Errorf("stack %d (was %d), off %d", len(m.stack), depth, av.off)
	}
}

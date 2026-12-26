package wire

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// What an agent asked for together, through the real store, git and the fake GitHub
// (openspec/changes/archive/2026-12-26-send-all design-approve.md 5 章, design-entry.md 3 章).

// The other change's list is not opened to make a second pull request of a head that has
// one, as P and S refuse it: no row of it is there to approve, and why is.
func TestSendTogetherHeadHasPR(t *testing.T) {
	t.Parallel()
	w, id, _, _, _ := webGroup(t)
	w.register(t, "octo/hello")
	w.repo.Git("branch", "feat/z", "main")
	w.own(t, 3, "feat/x", "feat/z", nil) // (of another base: not linked without asking)
	got, err := w.s.Publish.SendTogether(ctx, user, id, "")
	if err != nil || got.Group == nil || len(got.Lists) != 2 {
		t.Fatalf("the lists: %+v, %v", got, err)
	}
	for _, l := range got.Lists {
		var has *app.HeadHasPRError
		if mine := l.ChangeID == w.change; errors.As(l.Why, &has) != mine || mine && (has.Number != 3 || len(l.Rows)+len(l.Screens()) != 0) {
			t.Errorf("%s: %v, %d rows", l.ChangeID, l.Why, len(l.Rows))
		}
	}
	noMutation(t, w.fake)
}

// Layers asked for together are published on their own screen, which writes their items
// approved: not that of a layer whose text changed since it was asked for, and none when one
// asked for as a pair with a layer is left out, which the user is told the way out of.
func TestPublishLayersInAGroup(t *testing.T) {
	t.Parallel()
	const approved = `SELECT count(*) FROM approval_group_items WHERE approved_at IS NOT NULL`
	grouped := func(label string, layers ...int) *layersFixture {
		f := newLayers(t)
		var in app.GroupInput
		for _, n := range layers {
			in.Items = append(in.Items, review.GroupItemIn{Change: f.ids[n-1], Kind: readmodel.ScreenPublish, Label: label})
		}
		if _, err := f.s.Review.GroupApprovals(ctx, agent, in); err != nil {
			t.Fatal(err)
		}
		return f
	}
	f := grouped("", 1, 2)
	f.approveLayers(t, 2, nil)
	if n := f.count(t, approved); n != 2 {
		t.Errorf("%d items approved, want 2", n)
	}
	f = grouped("", 1, 2)
	f.exec(t, `UPDATE changes SET title = 'another title' WHERE id = '`+f.ids[1]+`'`)
	f.approveLayers(t, 2, nil)
	if n := f.count(t, approved+` AND change_id = '`+f.ids[0]+`'`); n != 1 || f.count(t, approved) != 1 {
		t.Errorf("%d items approved, want the one as it was asked for", f.count(t, approved))
	}
	f = grouped("a", 1, 3)
	_, err := f.s.approvePublish(ctx, user, app.ApproveInputOf(f.screenOf(t, 2, false)))
	if !errors.Is(err, app.ErrLabelSplit) || !strings.Contains(err.Error(), "X でまとめての依頼を捨てる") {
		t.Errorf("one of a pair: %v", err)
	}
	f.nothingApproved(t, "one of a pair")
}

// The dashboard's section 4 as the store has it: a row for each change of the group, with
// how much it has to send and how much was not seen, following what the user reads; the
// readings yugao status makes count nothing.
func TestDashRowsCountWhatToSend(t *testing.T) {
	t.Parallel()
	w, id, _, _, _ := webGroup(t)
	common := foundCommon(filepath.Join(w.repo.Dir, ".git"))
	rows := func() map[string]readmodel.DashRow {
		t.Helper()
		out, _, err := peekStoreWith(ctx, readmodel.CrossRepo{Name: "app", Scope: "acme/app"}, common, peekOpt{reviews: true})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]readmodel.DashRow{}
		for _, r := range readmodel.DashRows([]readmodel.CrossRepo{out}, nil, nil, nil)[readmodel.DashApprovals] {
			if _, twice := got[r.ChangeID]; twice || r.Request != nil && r.Kind != readmodel.DashRequest {
				t.Errorf("a second row of %s", r.ChangeID)
			}
			if r.Kind != readmodel.DashRequest {
				got[r.ChangeID] = r
			}
		}
		return got
	}
	before := rows()
	for _, c := range []string{w.change, id} {
		if r, ok := before[c]; !ok || r.Together != 2 || r.ToSend == nil || r.ToSend.Rows == 0 || r.ToSend.Unseen == 0 || len(r.ToSend.Kinds) == 0 {
			t.Fatalf("%s: %+v (%+v)", c, r, r.ToSend)
		}
	}
	l, err := w.s.Publish.SendList(ctx, user, id)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := before[id].ToSend.Rows, l.Count().Rows; got != want {
		t.Errorf("%d to send, the list has %d", got, want)
	}
	for _, r := range l.Rows {
		if r.Item != "" {
			if err := w.s.Review.MarkSendSeen(ctx, user, id, r.Item, r.Digest); err != nil {
				t.Fatal(err)
			}
		}
	}
	after := rows()
	if after[id].ToSend.Unseen != 0 || after[w.change].ToSend.Unseen != before[w.change].ToSend.Unseen {
		t.Errorf("seen: %+v and %+v", after[id].ToSend, after[w.change].ToSend)
	}
	if out, err := peekStore(ctx, readmodel.CrossRepo{Name: "app", Scope: "acme/app"}, common); err != nil || out.ToSend != nil {
		t.Errorf("the other readings count: %+v, %v", out.ToSend, err)
	}
}

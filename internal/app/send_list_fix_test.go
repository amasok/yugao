package app

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// takeOut takes the rows of kinds out of l, as the user does with space.
func takeOut(l *readmodel.SendList, kinds ...readmodel.SendKind) {
	for i := range l.Rows {
		if slices.Contains(kinds, l.Rows[i].Kind) {
			l.Rows[i].Picked, l.Rows[i].TakenOut = false, true
		}
	}
}

func (f *sendFix) approveList(l readmodel.SendList) ([]outbox.Op, error) {
	sel := SendSelection{Screens: screensOf(l).Screens}
	if out := l.TakenOut(); out != nil {
		sel.TakenOut = append(sel.TakenOut, *out)
	}
	return f.publish.ApproveAll(context.Background(), pubUser, sel)
}

// Of the drafts nothing goes and the user took one out: it is a local memo after the y, as
// when others of them went, and is not in what the next y sends.
func TestSendAllTakenOutAlone(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.propose(t, pubUser, ptr("another title"), nil)
	for _, r := range f.sendList(t).Rows {
		f.sawRow(t, r)
	}
	l := f.sendList(t)
	if !rowOf(t, l, readmodel.SendRowReply).Picked {
		t.Fatalf("at first: %s", listRows(l))
	}
	takeOut(&l, readmodel.SendRowPush, readmodel.SendRowReply, readmodel.SendRowResolve, readmodel.SendRowRequest)
	if l.TakenOut() == nil {
		t.Fatal("no screen of what was taken out")
	}
	ops, err := f.approveList(l)
	if err != nil || len(ops) != 1 || ops[0].Kind != outbox.KindUpdatePR {
		t.Fatalf("approved %+v, %v", ops, err)
	}
	f.send(t)
	l = f.sendList(t)
	if r := rowOf(t, l, readmodel.SendRowReply); !r.Memo || r.Picked {
		t.Errorf("after: %+v", r)
	}
	// The resolve that went with it is there to be put in, and is not picked by itself.
	if r := rowOf(t, l, readmodel.SendRowResolve); r.Picked {
		t.Errorf("resolved without its answer: %+v", r)
	}
	ops, err = f.approveList(l)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range ops {
		if o.Kind == outbox.KindResolve {
			t.Errorf("the next y resolves: %+v", o)
		}
	}
}

// Given up, what failed is out, and stays so till the user puts it in or writes it again.
func TestSendListGivenUpIsOut(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := oneY(t)
	no := refused("422")
	f.hub.fail("AddThreadReply", &no)
	f.send(t)
	f.sawRow(t, rowOf(t, f.sendList(t), readmodel.SendRowReply))
	r := rowOf(t, f.sendList(t), readmodel.SendRowReply)
	if r.Op == nil || !r.Picked {
		t.Fatalf("refused = %+v", r)
	}
	if _, err := f.publish.StopSending(ctx, pubUser, f.change, r.Op.ID); err != nil {
		t.Fatal(err)
	}
	if r = rowOf(t, f.sendList(t), readmodel.SendRowReply); r.Picked || r.Op != nil || r.Memo || !r.AllSeen() {
		t.Errorf("given up = %+v", r)
	}
	if _, err := f.review.DraftReply(ctx, pubUser, r.Thread, "書き直した返信"); err != nil {
		t.Fatal(err)
	}
	f.sawRow(t, rowOf(t, f.sendList(t), readmodel.SendRowReply))
	if r = rowOf(t, f.sendList(t), readmodel.SendRowReply); !r.Picked {
		t.Errorf("written again = %+v", r)
	}
}

// All that waits given up is out too.
func TestSendListWaitingGivenUpIsOut(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := oneY(t)
	l := f.sendList(t)
	if _, err := f.publish.StopSending(ctx, pubUser, f.change, l.Sending.Ops[0].ID); err != nil {
		t.Fatal(err)
	}
	for _, r := range f.sendList(t).Rows {
		f.sawRow(t, r)
	}
	for _, r := range f.sendList(t).Rows {
		if r.Picked {
			t.Errorf("%s is picked still", r.Key)
		}
	}
}

// A thread about the body opened after the list was: y approves nothing.
func TestSendAllBodyThreadSince(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.proposeAdding(t, pubUser, "one more")
	f.sawRow(t, rowOf(t, f.sendList(t), readmodel.SendRowEdit))
	l := f.sendList(t)
	f.aboutBody(t, 0, 1)
	if ops, err := f.approveList(l); !errors.Is(err, ErrChanged) || len(ops) != 0 {
		t.Fatalf("approved %d, %v", len(ops), err)
	}
	if r := rowOf(t, f.sendList(t), readmodel.SendRowEdit); r.Threads != 1 || r.Picked {
		t.Errorf("now %+v", r)
	}
}

// The resolve chosen on a thread with a proposed reply not taken yet goes with the reply,
// and not without it; the tabs count it once.
func TestSendListResolveWithProposal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := handedOff(t, true)
	line := f.lineThread(t)
	if _, err := f.review.DraftReply(ctx, respMCP, line.ID, "done"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.review.RequestReview(ctx, respMCP, "", f.change, "ok"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.SetResolveOnSend(ctx, pubUser, line.ID, true); err != nil {
		t.Fatal(err)
	}
	for _, r := range f.sendList(t).Rows {
		f.sawRow(t, r)
	}
	l := f.sendList(t)
	r := rowOf(t, l, readmodel.SendRowReply)
	if !l.Respond.Replies[r.At].Resolve || len(l.Respond.Resolves) != 0 {
		t.Fatalf("resolve apart from its reply: %s", listRows(l))
	}
	if ov, err := f.query.Overview(ctx, pubUser, f.change); err != nil || ov.ToSend.Rows != l.Count().Rows {
		t.Errorf("counted %+v, rows %s (%v)", ov.ToSend, listRows(l), err)
	}
	out := l
	out.Rows = slices.Clone(l.Rows)
	takeOut(&out, readmodel.SendRowReply)
	if pv := out.TakenOut(); pv == nil && len(out.Screens()) == 0 {
		t.Fatal("nothing taken out")
	}
	for _, s := range out.Screens() {
		if pv, ok := s.(readmodel.RespondPreview); ok && (len(pv.Resolves) > 0 || pv.Replies[r.At].Selected) {
			t.Errorf("the thread would be resolved without its answer: %+v", pv.Resolves)
		}
	}
	ops, err := f.approveList(l)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, o := range ops {
		if o.Kind == outbox.KindResolve && review.ThreadID(o.Target) == review.ThreadID(line.ID) {
			n++
		}
	}
	if n != 1 {
		t.Errorf("resolved %d times in %+v", n, ops)
	}
}

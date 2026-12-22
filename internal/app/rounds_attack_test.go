package app

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// A sending that stopped halfway is no round; what came since the one before is counted in
// the round of the sending that finally finishes, once.
func TestAttackRoundsWaitForTheWholeSending(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.hub.edit(1, func(p *hubPR) { p.locked = true })
	f.send(t)
	if rs := f.rounds(t); len(rs) != 0 {
		t.Fatalf("a sending that stopped is a round: %+v (%s)", rs, f.states(t))
	}
	if ov := f.overview(t); ov.LastSent == nil || len(ov.LastSent.Ops) != 2 {
		t.Errorf("the last sending is not the publish: %+v", ov.LastSent)
	}
	f.hub.edit(1, func(p *hubPR) { p.locked = false })
	f.clock.add(time.Minute)
	if err := f.publish.Retry(context.Background(), pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if rs := f.rounds(t); len(rs) != 1 || rs[0].N != 1 || rs[0].Comments != 3 || rs[0].Replies != 1 {
		t.Errorf("rounds after the retry = %+v (%s)", rs, f.states(t))
	}
}

// A clock that went back between two sendings does not lose or double a round.
func TestAttackRoundsWithAClockGoneBack(t *testing.T) {
	t.Parallel()
	one := sending{at: minuteAt(20), ops: []outbox.Op{{Kind: outbox.KindReply}}}
	two := sending{at: minuteAt(5), ops: []outbox.Op{{Kind: outbox.KindReply}}}
	got := sendingsOf([]outbox.Op{
		op("a", outbox.ApprovalRespond, outbox.KindReply, outbox.Done, 20),
		op("b", outbox.ApprovalRespond, outbox.KindReply, outbox.Done, 5),
	})
	if len(got) != 2 || !got[0].at.Equal(minuteAt(5)) {
		t.Fatalf("sendings = %+v", got)
	}
	rs := planRounds(roundsIn{sends: []sending{two, one}})
	if len(rs) != 2 || rs[0].N != 1 || rs[1].N != 2 {
		t.Errorf("rounds = %+v", rs)
	}
}

// A store row that someone rewrote does not break the reading, and what is not of its form
// does not come out.
func TestAttackRoundsFromRewrittenRows(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.send(t)
	f.exec(t, `UPDATE outbox SET payload = replace(payload, '"head_oid":"', '"head_oid":"--upload-pack=x') WHERE kind = 'push_branch'`)
	ov := f.overview(t)
	if strings.Contains(ov.SentOID, "--") {
		t.Errorf("the head sent = %q", ov.SentOID)
	}
	for _, r := range f.rounds(t) {
		if len(r.Fixes) != 0 {
			t.Errorf("fixes of a range not of its form: %+v", r)
		}
	}

	big := `{"state":"SUCCESS","items":[],"resolved_by":{"a":"evil\u001b[31m","b":"` + strings.Repeat("x", 5000) + `"`
	for i := range 3000 {
		big += `,"n` + strings.Repeat("k", i%7) + review.Short(strings.Repeat("0", 40)) + `":"ok"`
	}
	for _, checks := range []string{big + `}}`, `{"resolved_by":[1,2]}`, `{"resolved_by":`, `null`} {
		f.exec(t, `UPDATE pr_snapshots SET checks = '`+checks+`'`)
		ov := f.overview(t)
		for _, th := range ov.Threads {
			if th.GitHub != nil && strings.ContainsRune(th.GitHub.ResolvedBy.String(), 0x1b) {
				t.Errorf("a control character in who resolved: %q", th.GitHub.ResolvedBy)
			}
		}
	}
}

// The range since the last sending when the branch went back under what was sent, when the
// object of what was sent is gone, and for a path the range does not have.
func TestAttackDiffRangeSentGoneBack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.published(t)
	sent := f.git.oid("feat/x")
	f.git.setBranch("feat/x", f.git.oid("main"))
	if _, err := f.review.Refresh(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	d, err := f.query.DiffRange(ctx, pubUser, DiffInput{Change: f.change, Range: RangeSent})
	if err != nil || d.BaseOID == sent || !strings.Contains(d.Note.String(), sent[:7]) {
		t.Errorf("reset under what was sent: %+v, %v", d, err)
	}
	gone := strings.Repeat("d", 40)
	f.exec(t, `UPDATE outbox SET payload = replace(payload, '`+sent+`', '`+gone+`') WHERE kind IN ('push_branch', 'create_pr')`)
	d, err = f.query.DiffRange(ctx, pubUser, DiffInput{Change: f.change, Range: RangeSent})
	if err != nil || !strings.Contains(d.Note.String(), gone[:7]) {
		t.Errorf("the object is gone: %+v, %v", d, err)
	}
	if _, err := f.query.DiffRange(ctx, pubUser, DiffInput{Change: f.change, Range: RangeSent, Path: "nothing.go"}); err == nil {
		t.Error("a path not in the diff is read")
	}
}

// The overview, the rounds and get_review read at once share the kept commits of the pushes.
func TestAttackRoundsReadAtOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, fix := fixed(t)
	f.approveRespond(t, false)
	f.send(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			ov, err := f.query.Overview(ctx, pubUser, f.change)
			if err != nil || len(ov.Rounds) != 1 || len(ov.Rounds[0].Fixes) != 1 || ov.Rounds[0].Fixes[0] != fix[:7] {
				t.Errorf("overview: %+v, %v", ov.Rounds, err)
			}
			if d, err := f.query.Detail(ctx, pubMCP, f.change); err != nil || len(d.Rounds) != 1 {
				t.Errorf("detail: %+v, %v", d.Rounds, err)
			}
		})
	}
	wg.Wait()
}

func TestAttackPushMemoIsBounded(t *testing.T) {
	t.Parallel()
	m := &pushMemo{}
	for i := range 10 * maxPushMemo {
		m.put(strings.Repeat("a", i+1), "b", nil)
		if len(m.oids) > maxPushMemo {
			t.Fatalf("%d kept", len(m.oids))
		}
	}
}

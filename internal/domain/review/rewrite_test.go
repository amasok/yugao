package review

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

var rwNow = BodyTexts{Title: "題", Body: "一\n二\n三"}

func rwSafe(s string) bool { return !strings.ContainsRune(s, '\x1b') }

func strp(s string) *string { return &s }

func rwThread() Thread {
	return Thread{ID: "th_1", ChangeID: "chg_1", State: ThreadOpen, About: &BodyPlace{Part: PartBody, StartLine: 2, Line: 2}}
}

// What may be put as a rewrite, and what each refusal is.
func TestWriteRewrite(t *testing.T) {
	t.Parallel()
	const agent = actor.AgentCLI
	at := time.Unix(100, 0)
	base := TextsDigest(rwNow)
	good := Rewrite{Body: strp("一\n二"), Base: base}
	for name, c := range map[string]struct {
		by   actor.Actor
		th   func(*Thread)
		note string
		rw   Rewrite
		want error
	}{
		"the user":           {actor.UserTUI, nil, "説明", good, actor.ErrAgentOnly},
		"another thread":     {agent, func(th *Thread) { th.About = nil }, "説明", good, ErrRewriteElsewhere},
		"a resolved thread":  {agent, func(th *Thread) { th.State = ThreadResolved }, "説明", good, ErrRewriteResolved},
		"no note":            {agent, nil, " ", good, ErrBodyEmpty},
		"a note too long":    {agent, nil, strings.Repeat("a", MaxPlanBytes+1), good, ErrPlanTooLong},
		"an older base":      {agent, nil, "説明", Rewrite{Body: good.Body, Base: TextsDigest(BodyTexts{Title: "題"})}, ErrBodyMoved},
		"no base":            {agent, nil, "説明", Rewrite{Body: good.Body}, ErrBodyMoved},
		"neither text":       {agent, nil, "説明", Rewrite{Base: base}, ErrRewriteSame},
		"the same texts":     {agent, nil, "説明", Rewrite{Title: strp("題"), Body: strp("一\r\n二\r\n三\n"), Base: base}, ErrRewriteSame},
		"an escape":          {agent, nil, "説明", Rewrite{Body: strp("一\x1b[2J"), Base: base}, ErrEditUnsafe},
		"an escape in title": {agent, nil, "説明", Rewrite{Title: strp("\x1b[2J"), Base: base}, ErrTitle},
		"a title of 2 lines": {agent, nil, "説明", Rewrite{Title: strp("a\nb"), Base: base}, ErrTitle},
		"a body too long":    {agent, nil, "説明", Rewrite{Body: strp(strings.Repeat("a", 65001)), Base: base}, ErrDescription},
	} {
		th := rwThread()
		if c.th != nil {
			c.th(&th)
		}
		if p, kept, err := WriteRewrite(th, nil, c.by, c.note, c.rw, rwNow, 1, at, rwSafe); !errors.Is(err, c.want) || kept != nil || !reflect.DeepEqual(p, ThreadPlan{}) {
			t.Errorf("%s: %+v, %v, want %v", name, p, err, c.want)
		}
	}

	// A text the same as now's is not in it, and a body is as a proposal of the pull request.
	p, kept, err := WriteRewrite(rwThread(), nil, agent, "説明", Rewrite{Title: strp("題"), Body: strp("一\r\n二 <!-- yugao:op=x --> \n"), Base: base},
		rwNow, 3, at, rwSafe)
	if err != nil || kept != nil || p.Rewrite.Title != nil || *p.Rewrite.Body != "一\n二" || p.Rewrite.Base != base ||
		p.Version != 3 || !p.Waiting() || p.WrittenBy != agent || p.ChangeID != "chg_1" {
		t.Fatalf("put %+v, %v", p, err)
	}
	if _, _, err := WriteRewrite(rwThread(), nil, agent, "説明", Rewrite{Body: strp(strings.Repeat("a", 65000)), Base: base}, rwNow, 1, at, rwSafe); err != nil {
		t.Errorf("a body at the limit: %v", err)
	}
	if _, _, err := WriteRewrite(rwThread(), nil, agent, "説明", Rewrite{Body: strp(""), Base: base}, rwNow, 1, at, rwSafe); err != nil {
		t.Errorf("an empty body: %v", err)
	}
}

// Another rewrite makes a version; the same one does not; one accepted may be followed.
func TestWriteRewriteAgain(t *testing.T) {
	t.Parallel()
	at, later := time.Unix(100, 0), time.Unix(200, 0)
	base := TextsDigest(rwNow)
	put := func(cur *ThreadPlan, note, body string) (ThreadPlan, *ProposalVersion) {
		t.Helper()
		p, kept, err := WriteRewrite(rwThread(), cur, actor.AgentCLI, note, Rewrite{Body: &body, Base: base}, rwNow, 9, later, rwSafe)
		if err != nil {
			t.Fatal(err)
		}
		return p, kept
	}
	cur := ThreadPlan{ThreadID: "th_1", ChangeID: "chg_1", Body: "説明", Rewrite: &Rewrite{Body: strp("前"), Base: base}, WrittenBy: actor.AgentCLI,
		Version: 2, State: PlanWaiting, RequestID: "req", CreatedAt: at, UpdatedAt: at}
	if p, kept := put(&cur, "説明", "前"); kept != nil || p != cur {
		t.Errorf("the same: %+v, %+v", p, kept)
	}
	for _, c := range [][2]string{{"別の説明", "前"}, {"説明", "後"}} {
		p, kept := put(&cur, c[0], c[1])
		if kept == nil || kept.Version != 2 || kept.Body != "説明" || *kept.Rewrite.Body != "前" || p.Version != 9 || p.Body != c[0] ||
			*p.Rewrite.Body != c[1] || !p.CreatedAt.Equal(at) || !p.UpdatedAt.Equal(later) || p.RequestID != "" {
			t.Errorf("%v: %+v, kept %+v", c, p, kept)
		}
	}
	cur.State, cur.AcceptedAt, cur.AcceptedBy, cur.WrittenBy = PlanAccepted, at, actor.UserTUI, actor.UserTUI
	if p, kept := put(&cur, "説明", "前"); kept == nil || !p.Waiting() || !p.AcceptedAt.IsZero() || p.AcceptedBy != "" || p.WrittenBy != actor.AgentCLI {
		t.Errorf("after one accepted: %+v, %+v", p, kept)
	}
}

// Only what was shown is accepted, on the texts it was made on; a refusal changes nothing.
func TestAcceptRewriteSeen(t *testing.T) {
	t.Parallel()
	at := time.Unix(300, 0)
	base := TextsDigest(rwNow)
	plan := func() ThreadPlan {
		return ThreadPlan{ThreadID: "th_1", ChangeID: "chg_1", Body: "説明", Rewrite: &Rewrite{Title: strp("新"), Body: strp("一"), Base: base},
			WrittenBy: actor.AgentCLI, Version: 2, State: PlanWaiting}
	}
	seen := func() RewriteSeen {
		return RewriteSeen{Version: 2, Note: "説明", Rewrite: Rewrite{Title: strp("新"), Body: strp("一"), Base: base}}
	}
	for name, c := range map[string]struct {
		plan func(*ThreadPlan)
		seen func(*RewriteSeen)
		now  BodyTexts
		want error
	}{
		"another version":       {nil, func(s *RewriteSeen) { s.Version = 1 }, rwNow, ErrProposalMoved},
		"another note":          {nil, func(s *RewriteSeen) { s.Note = "x" }, rwNow, ErrProposalChanged},
		"another title":         {nil, func(s *RewriteSeen) { s.Rewrite.Title = strp("x") }, rwNow, ErrProposalChanged},
		"the title not told":    {nil, func(s *RewriteSeen) { s.Rewrite.Title = nil }, rwNow, ErrProposalChanged},
		"another body":          {nil, func(s *RewriteSeen) { s.Rewrite.Body = strp("x") }, rwNow, ErrProposalChanged},
		"another base":          {nil, func(s *RewriteSeen) { s.Rewrite.Base = "x" }, rwNow, ErrProposalChanged},
		"the texts changed":     {nil, nil, BodyTexts{Title: "題", Body: "一\n二"}, ErrBodyMoved},
		"accepted already":      {func(p *ThreadPlan) { p.State = PlanAccepted }, nil, rwNow, ErrNotProposal},
		"a plan of a note only": {func(p *ThreadPlan) { p.Rewrite = nil }, nil, rwNow, ErrProposalChanged},
	} {
		p, s := plan(), seen()
		if c.plan != nil {
			c.plan(&p)
		}
		if c.seen != nil {
			c.seen(&s)
		}
		was := p
		if err := p.AcceptRewrite(actor.UserTUI, s, c.now, at, rwSafe); !errors.Is(err, c.want) || p != was {
			t.Errorf("accept, %s: %v, want %v", name, err, c.want)
		}
		if _, err := p.EditRewrite(actor.UserTUI, s, "直", "直", c.now, 3, at, rwSafe); !errors.Is(err, c.want) || p != was {
			t.Errorf("edit, %s: %v, want %v", name, err, c.want)
		}
	}

	// Rows written by hand that would not be written as shown.
	for name, rw := range map[string]Rewrite{
		"an escape": {Body: strp("\x1b[2J"), Base: base}, "a marker": {Body: strp("一<!-- yugao:op=x -->"), Base: base},
		"no text": {Base: base},
	} {
		p := plan()
		p.Rewrite = &rw
		if err := p.AcceptRewrite(actor.UserTUI, RewriteSeen{Version: 2, Note: "説明", Rewrite: rw}, rwNow, at, rwSafe); err == nil || !p.Waiting() {
			t.Errorf("%s was accepted", name)
		}
	}

	p := plan()
	if err := p.AcceptRewrite(actor.UserTUI, seen(), rwNow, at, rwSafe); err != nil || p.State != PlanAccepted || p.AcceptedBy != actor.UserTUI || p.WrittenBy != actor.AgentCLI {
		t.Errorf("accepted: %+v, %v", p, err)
	}
	p = plan()
	if _, err := p.EditRewrite(actor.UserTUI, seen(), "題", "一\n二\n三\n", rwNow, 3, at, rwSafe); !errors.Is(err, ErrRewriteSame) || !p.Waiting() {
		t.Errorf("edited back to the texts now: %v", err)
	}
	kept, err := p.EditRewrite(actor.UserTUI, seen(), "題", "人", rwNow, 3, at, rwSafe)
	if err != nil || kept.Version != 2 || *kept.Rewrite.Title != "新" || kept.WrittenBy != actor.AgentCLI || p.Version != 3 ||
		p.Rewrite.Title != nil || *p.Rewrite.Body != "人" || p.WrittenBy != actor.UserTUI || p.State != PlanAccepted || p.Body != "説明" {
		t.Errorf("edited: %+v, kept %+v, %v", p, kept, err)
	}
}

// The plans of a note and the rewrites do not take each other's ways.
func TestRewriteAndPlainPlans(t *testing.T) {
	t.Parallel()
	at := time.Unix(1, 0)
	if _, _, err := WritePlan(rwThread(), nil, actor.AgentCLI, "説明だけ", 1, at); !errors.Is(err, ErrRewriteOnly) {
		t.Errorf("a note alone: %v", err)
	}
	p := ThreadPlan{Body: "説明", Rewrite: &Rewrite{Body: strp("x")}, Version: 1, State: PlanWaiting}
	if err := p.AcceptPlan(actor.UserTUI, "説明", 1, at); !errors.Is(err, ErrNotPlainPlan) || !p.Waiting() {
		t.Errorf("accepted as a note: %v", err)
	}
	if err := p.EditPlan(actor.UserTUI, 1, "x", at); !errors.Is(err, ErrNotPlainPlan) || !p.Waiting() {
		t.Errorf("edited as a note: %v", err)
	}
	if v, err := p.DiscardPlan(1, false); err != nil || v.Rewrite == nil || *v.Rewrite.Body != "x" {
		t.Errorf("thrown away waiting: %+v, %v", v, err)
	}
	p.State = PlanAccepted
	for _, accepted := range []bool{false, true} {
		if _, err := p.DiscardPlan(1, accepted); !errors.Is(err, ErrRewriteIn) {
			t.Errorf("thrown away accepted (%v): %v", accepted, err)
		}
	}
}

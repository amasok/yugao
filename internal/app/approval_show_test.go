package app

import (
	"reflect"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

// What every agent may read, whoever it is (openspec/changes/archive/2026-12-07-approval-show design.md 4.1).
func TestVisibleToAnyAgent(t *testing.T) {
	t.Parallel()
	gh := review.Thread{ID: "t_gh", Origin: review.OriginGitHub, GH: review.GHThread{Subject: review.SubjectLine}}
	ghHanded := review.Thread{ID: "t_gh_handed", Origin: review.OriginGitHub, GH: review.GHThread{Subject: review.SubjectLine}}
	v := &changeView{
		threads: []review.Thread{
			{ID: "t_sent"}, {ID: "t_user_draft"}, {ID: "t_agent_draft"}, gh, ghHanded,
			{ID: "t_line_draft", Anchor: &anchor.Anchor{Path: "a.go", Line: 1}},
		},
		comments: map[review.ThreadID][]review.Comment{
			"t_sent":        {{Author: actor.UserTUI, State: review.SentLocal}},
			"t_user_draft":  {{Author: actor.UserTUI, State: review.Draft}},
			"t_agent_draft": {{Author: actor.AgentMCP("x"), State: review.Draft}},
			"t_gh":          {{Author: "github:rev", State: review.SentLocal, Origin: review.OriginGitHub}},
			"t_gh_handed":   {{Author: "github:rev", State: review.SentLocal, Origin: review.OriginGitHub, AgentVisible: true}},
		},
	}
	want := map[string]bool{"t_sent": true, "t_agent_draft": true, "t_gh_handed": true, "t_line_draft": true}
	if got := v.visibleToAnyAgent(); !reflect.DeepEqual(got, want) {
		t.Errorf("visible = %v, want %v", got, want)
	}
}

// The plan of the links, laid over the links read: what it deletes is gone, what it marks
// lost is lost, what it makes is added after them (design.md 3.1).
func TestLinkPlanOverlay(t *testing.T) {
	t.Parallel()
	links := []review.FixLink{
		{ThreadID: "t", OID: "a", Source: review.LinkTrailer},
		{ThreadID: "t", OID: "b", Source: review.LinkExplicit},
	}
	lp := &linkPlan{del: map[review.TrailerRef]bool{{ThreadID: "t", OID: "a"}: true},
		lost: map[review.TrailerRef]bool{{ThreadID: "t", OID: "b"}: true},
		add:  []review.TrailerRef{{ThreadID: "u", OID: "c"}, {ThreadID: "t", OID: "d"}}}
	got := lp.overlay("t", links)
	if len(got) != 2 || got[0].OID != "b" || !got[0].Lost || got[1].OID != "d" || got[1].Source != review.LinkTrailer {
		t.Errorf("overlay = %+v", got)
	}
	if links[1].Lost {
		t.Error("the links read were changed")
	}
	var none *linkPlan
	if got := none.overlay("t", links); len(got) != 2 || got[0].OID != "a" {
		t.Errorf("no plan = %+v", got)
	}
	// A plan that writes nothing (the head did not move) lays nothing over.
	hp := &headPlan{links: lp}
	if got := hp.linksOf("t", links); len(got) != 2 || got[0].OID != "a" {
		t.Errorf("a plan not writing = %+v", got)
	}
}

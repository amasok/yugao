package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Who sees which thread (#346): every shape of a thread, with everything that may be on it,
// for every reader. A cell that changes is a change of what an agent may read.

// visibleShapes are the shapes of threads, in the order of visibleTable's columns.
var visibleShapes = []struct {
	name   string
	theirs bool
	th     review.Thread
	talk   bool // it is a talk with the agent (ThreadTalk.Local)
	noPlan bool // its talk reads no plan
}{
	{"own line", false, review.Thread{Anchor: &anchor.Anchor{Path: "a.go", Line: 1}}, true, false},
	{"own whole", false, review.Thread{}, true, false},
	{"own body", false, review.Thread{About: &review.BodyPlace{}}, true, false},
	{"their line draft", true, review.Thread{Anchor: &anchor.Anchor{Path: "a.go", Line: 1}}, false, false},
	{"their whole", true, review.Thread{}, false, false},
	{"question", true, review.Thread{Anchor: &anchor.Anchor{Path: "a.go", Line: 1}, Question: true}, true, true},
	{"question on one's own", false, review.Thread{Anchor: &anchor.Anchor{Path: "a.go", Line: 1}, Question: true}, true, true},
	{"GitHub line, own", false, review.Thread{Origin: review.OriginGitHub, GH: review.GHThread{Subject: review.SubjectLine}}, false, false},
	{"GitHub line, theirs", true, review.Thread{Origin: review.OriginGitHub, GH: review.GHThread{Subject: review.SubjectLine}}, false, false},
	{"conversation, own", false, review.Thread{Origin: review.OriginGitHub, GH: review.GHThread{Subject: review.SubjectConversation}}, false, false},
	{"conversation, theirs", true, review.Thread{Origin: review.OriginGitHub, GH: review.GHThread{Subject: review.SubjectConversation}}, false, false},
}

// visibleReaders are the readers by the letter visibleTable writes them with. "*" is every
// agent, whoever it is (visibleToAnyAgent).
var visibleReaders = []struct {
	letter string
	by     actor.Actor
}{
	{"t", actor.UserTUI}, {"w", actor.UserWeb}, {"c", actor.UserChrome}, {"u", actor.UserAuto},
	{"a", actor.AgentCLI}, {"m", actor.AgentMCP("claude")}, {"o", actor.AgentMCP("other")},
	{"g", "github:octocat"}, {"*", ""},
}

// visibleTable is who sees a thread: a row for what is on it, a column for each of
// visibleShapes. "all" is every reader and "-" none.
const visibleTable = `
nothing                    all  -    -    all  -    -    -    -    -    all  all
user draft                 t    t    t    t    t    t    t    t    t    t    t
web draft                  w    w    w    w    w    w    w    w    w    w    w
cli draft                  a*   a*   a*   a*   a*   a*   a*   a*   a*   a*   a*
mcp draft                  m*   m*   m*   m*   m*   m*   m*   m*   m*   m*   m*
user sent                  all  all  all  all  all  all  all  all  all  all  all
agent sent                 all  all  all  all  all  all  all  all  all  all  all
user draft,agent sent      all  all  all  all  all  all  all  all  all  all  all
github hidden              twc  twc  twc  twc  twc  twc  twc  twc  twc  twc  twc
github hidden by cli       twc  twc  twc  twc  twc  twc  twc  twc  twc  twc  twc
github handed              all all  all  all  all  all  all  all  all  all  all
github hidden,handed       all  all  all  all  all  all  all  all  all  all  all
github hidden,user draft   twc  twc  twc  twc  twc  twc  twc  twc  twc  twc  twc
user say                   all  all  all  all  -    all  all  -    -    all  all
agent say                  all  twc  twc  all  -    twc  twc  -    -    all  all
user draft,user say        all  all  all  t    t    all  all  t    t    t    t
user draft,agent say       twc  twc  twc  t    t    twc  twc  t    t    t    t
mcp draft,agent say        twcm* twcm* twcm* m* m*  twcm* twcm* m*  m*   m*   m*
github hidden,user say     all  all  all  twc  twc  all  all  twc  twc  twc  twc
github hidden,agent say    twc  twc  twc  twc  twc  twc  twc  twc  twc  twc  twc
`

// visibleParts are what the rows' names put on the thread: comments, and says.
var visibleParts = map[string]struct {
	cm   review.Comment
	talk review.ThreadTalk
}{
	"nothing":       {},
	"user draft":    {cm: review.Comment{Author: actor.UserTUI, State: review.Draft}},
	"web draft":     {cm: review.Comment{Author: actor.UserWeb, State: review.Draft}},
	"cli draft":     {cm: review.Comment{Author: actor.AgentCLI, State: review.Draft}},
	"mcp draft":     {cm: review.Comment{Author: actor.AgentMCP("claude"), State: review.Draft}},
	"user sent":     {cm: review.Comment{Author: actor.UserTUI, State: review.SentLocal}},
	"agent sent":    {cm: review.Comment{Author: actor.AgentMCP("claude"), State: review.SentLocal}},
	"github hidden": {cm: review.Comment{Author: "github:rev", State: review.SentLocal, Origin: review.OriginGitHub}},
	// (A row rewritten: yugao copies no comment of GitHub's as an agent's.)
	"github hidden by cli": {cm: review.Comment{Author: actor.AgentCLI, State: review.SentLocal, Origin: review.OriginGitHub}},
	"handed":               {cm: review.Comment{Author: "github:rev", State: review.SentLocal, Origin: review.OriginGitHub, AgentVisible: true}},
	"github handed":        {cm: review.Comment{Author: "github:rev", State: review.SentLocal, Origin: review.OriginGitHub, AgentVisible: true}},
	"user say":             {talk: review.ThreadTalk{UserSays: 1, UserAt: time.Unix(5, 0)}},
	"agent say":            {talk: review.ThreadTalk{AgentSays: 1, AgentAt: time.Unix(5, 0)}},
}

func TestThreadsVisibleTable(t *testing.T) {
	t.Parallel()
	const nameWidth = 27
	for _, row := range strings.Split(strings.Trim(visibleTable, "\n"), "\n") {
		name, wants := strings.TrimSpace(row[:nameWidth]), strings.Fields(row[nameWidth:])
		if len(wants) != len(visibleShapes) {
			t.Fatalf("%s: %d columns, want %d", name, len(wants), len(visibleShapes))
		}
		var cms []review.Comment
		var talk review.ThreadTalk
		for _, p := range strings.Split(name, ",") {
			part, ok := visibleParts[p]
			if !ok {
				t.Fatalf("no part %q", p)
			}
			if part.cm.Author != "" {
				cms = append(cms, part.cm)
			}
			talk.UserSays, talk.AgentSays = talk.UserSays+part.talk.UserSays, talk.AgentSays+part.talk.AgentSays
		}
		for i, shape := range visibleShapes {
			for _, state := range []review.ThreadState{review.ThreadOpen, review.ThreadAddressed, review.ThreadResolved} {
				t.Run(fmt.Sprintf("%s/%s/%s", name, shape.name, state), func(t *testing.T) {
					checkVisible(t, shape.th, shape.theirs, state, cms, talk, wants[i])
				})
			}
		}
	}
}

// checkVisible checks that the readers of want, and no other, see and count the thread.
func checkVisible(t *testing.T, th review.Thread, theirs bool, state review.ThreadState, cms []review.Comment, talk review.ThreadTalk, want string) {
	c := review.Change{ID: "chg_1", State: review.StatePublished}
	if theirs {
		c.State, c.Role = review.StateOpen, review.RoleTheirs
	}
	th.ID, th.ChangeID, th.State = "th_1", c.ID, state
	v := &changeView{change: c, threads: []review.Thread{th}, comments: map[review.ThreadID][]review.Comment{th.ID: cms},
		talks: map[review.ThreadID]review.ThreadTalk{th.ID: talkOf(map[review.ThreadID]review.ThreadTalk{th.ID: talk}, th, c)}}
	for _, r := range visibleReaders {
		see := want == "all" || strings.Contains(want, r.letter)
		if r.letter == "*" {
			if got := v.visibleToAnyAgent()["th_1"]; got != see {
				t.Errorf("every agent sees it: %v, want %v", got, see)
			}
			continue
		}
		if got := len(v.visible(r.by)) == 1; got != see {
			t.Errorf("%s sees it: %v, want %v", r.by, got, see)
		}
		var counted readmodel.ThreadCounts
		if see && !th.IsGitHub() {
			switch state {
			case review.ThreadOpen:
				counted.Open = 1
			case review.ThreadAddressed:
				counted.Addressed = 1
			case review.ThreadResolved:
				counted.Resolved = 1
			}
		}
		if got := v.counts(r.by); got != counted {
			t.Errorf("%s counts %+v, want %+v", r.by, got, counted)
		}
		if got := v.states(r.by); !see && got != (readmodel.ThreadStateCounts{}) {
			t.Errorf("%s counts the states of a thread it does not see: %+v", r.by, got)
		}
	}
}

// Which shapes are talks with the agent, and which read a plan.
func TestTalkOfShapes(t *testing.T) {
	t.Parallel()
	at := time.Unix(9, 0)
	for _, shape := range visibleShapes {
		c := review.Change{ID: "chg_1"}
		if shape.theirs {
			c.Role = review.RoleTheirs
		}
		th := shape.th
		th.ID, th.ChangeID = "th_1", c.ID
		in := review.ThreadTalk{UserSays: 2, UserAt: at, PlanWaitingAt: at, PlanAcceptedAt: at, ProposedAt: at}
		want := in
		want.Local = shape.talk
		if shape.noPlan {
			want.PlanWaitingAt, want.PlanAcceptedAt = time.Time{}, time.Time{}
		}
		if got := talkOf(map[review.ThreadID]review.ThreadTalk{th.ID: in}, th, c); got != want {
			t.Errorf("%s: %+v, want %+v", shape.name, got, want)
		}
		if got := talkOf(nil, th, c); got != (review.ThreadTalk{Local: shape.talk}) {
			t.Errorf("%s with no talk: %+v", shape.name, got)
		}
	}
}
